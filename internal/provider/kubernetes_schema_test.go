package provider

import (
	"context"
	"slices"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/path"
	rschema "github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
)

// kubernetesRaw renders a model into the schema's raw value, the shape the
// framework hands to validators and plan modifiers.
func kubernetesRaw(ctx context.Context, t *testing.T, model kubernetesModel) tftypes.Value {
	t.Helper()

	schema := kubernetesSchema()

	state := tfsdk.State{
		Schema: schema,
		Raw:    tftypes.NewValue(schema.Type().TerraformType(ctx), nil),
	}

	resourceModel := kubernetesResourceModel{
		kubernetesModel: model,
		WaitForReady:    types.BoolValue(false),
		WaitTimeout:     types.StringValue("10m"),
	}

	if diags := state.Set(ctx, &resourceModel); diags.HasError() {
		t.Fatalf("state.Set: %v", diags)
	}

	return state.Raw
}

// kubernetesConfig renders a model into a tfsdk.Config against the resource
// schema, so attribute validators can be exercised against a real config value.
func kubernetesConfig(ctx context.Context, t *testing.T, model kubernetesModel) tfsdk.Config {
	t.Helper()

	return tfsdk.Config{Schema: kubernetesSchema(), Raw: kubernetesRaw(ctx, t, model)}
}

func TestKubernetesResourceModelRoundTrip(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	schema := kubernetesSchema()

	state := tfsdk.State{
		Schema: schema,
		Raw:    tftypes.NewValue(schema.Type().TerraformType(ctx), nil),
	}

	in := kubernetesResourceModel{
		kubernetesModel: fullKubernetesModel(),
		WaitForReady:    types.BoolValue(true),
		WaitTimeout:     types.StringValue("15m"),
	}

	in.ID = types.StringValue("tenant-root/cluster")
	in.Ready = types.BoolValue(true)
	in.ChartVersion = types.StringValue("1.6.1")
	in.UID = types.StringValue("6f0b1f9c-0000-4000-8000-000000000000")
	in.Kubeconfig = types.StringNull()

	if diags := state.Set(ctx, &in); diags.HasError() {
		t.Fatalf("state.Set: %v", diags)
	}

	var out kubernetesResourceModel

	if diags := state.Get(ctx, &out); diags.HasError() {
		t.Fatalf("state.Get: %v", diags)
	}

	if out.OIDC.IsNull() || out.ControlPlane.IsNull() {
		t.Errorf("nested blocks lost in the round trip: oidc=%v control_plane=%v", out.OIDC, out.ControlPlane)
	}
}

// The 1.6 servers reject v1.30; advertising it would let a config plan cleanly
// and fail at apply.
func TestKubernetesVersionValidatorRejectsRetiredReleases(t *testing.T) {
	t.Parallel()

	ctx := context.Background()

	attribute, ok := kubernetesSchema().Attributes[attrVersion].(rschema.StringAttribute)
	if !ok {
		t.Fatalf("version attribute is not a string attribute")
	}

	for value, wantError := range map[string]bool{"v1.35": false, "v1.31": false, "v1.30": true} {
		failed := false

		for _, check := range attribute.Validators {
			response := &validator.StringResponse{}
			check.ValidateString(ctx, validator.StringRequest{
				Path:        path.Root(attrVersion),
				ConfigValue: types.StringValue(value),
			}, response)

			if response.Diagnostics.HasError() {
				failed = true
			}
		}

		if failed != wantError {
			t.Errorf("version %q rejected = %v, want %v", value, failed, wantError)
		}
	}
}

// storage_class is marked immutable upstream, but the aggregated apiserver does
// not evaluate that rule: it accepts the write, the release records the new
// class, and the PVCs keep the old one forever, because Kubernetes fixes a
// PVC's storageClassName at creation and editing volumeClaimTemplates never
// migrates existing data. A silent, permanent divergence between state and
// reality is worse than a rejection, so the provider makes the intent explicit
// and plans a replacement.
func TestKubernetesStorageClassRequiresReplace(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	schema := kubernetesSchema()

	attribute, ok := schema.Attributes[attrStorageClass].(rschema.StringAttribute)
	if !ok {
		t.Fatalf("storage_class is not a string attribute")
	}

	before := fullKubernetesModel()

	after := fullKubernetesModel()
	after.StorageClass = types.StringValue("local")

	tests := []struct {
		name        string
		plan        kubernetesModel
		value       types.String
		configValue types.String
		want        bool
	}{
		{
			name:        "unchanged class plans in place",
			plan:        before,
			value:       before.StorageClass,
			configValue: before.StorageClass,
		},
		{
			name:        "changed class requires replacement",
			plan:        after,
			value:       after.StorageClass,
			configValue: after.StorageClass,
			want:        true,
		},
		{
			// An imported cluster on a non-default class with a configuration that
			// never mentions storage_class: nothing may plan a change here at all,
			// and an unconditional modifier would turn one into a destroy nobody
			// asked for. The attribute carries no default and its state modifier
			// keeps the prior value in the plan, so this path stays theoretical.
			name:        "unconfigured change is not a replacement",
			plan:        after,
			value:       after.StorageClass,
			configValue: types.StringNull(),
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			request := planmodifier.StringRequest{
				Path:           path.Root(attrStorageClass),
				PathExpression: path.Root(attrStorageClass).Expression(),
				State:          tfsdk.State{Schema: schema, Raw: kubernetesRaw(ctx, t, before)},
				StateValue:     before.StorageClass,
				Plan:           tfsdk.Plan{Schema: schema, Raw: kubernetesRaw(ctx, t, tt.plan)},
				PlanValue:      tt.value,
				Config:         kubernetesConfig(ctx, t, tt.plan),
				ConfigValue:    tt.configValue,
			}

			response := &planmodifier.StringResponse{PlanValue: request.PlanValue}

			for _, modifier := range attribute.PlanModifiers {
				modifier.PlanModifyString(ctx, request, response)
			}

			if response.RequiresReplace != tt.want {
				t.Errorf("RequiresReplace = %v, want %v", response.RequiresReplace, tt.want)
			}
		})
	}
}

// The data source binds the same model to a different schema, and it is the
// surface the documented `data.cozystack_kubernetes.….oidc.mode` output reads.
// A tfsdk tag that names no attribute there fails at runtime, and no
// expand/flatten test would reach it.
func TestKubernetesDataSourceModelRoundTrip(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	schema := kubernetesDataSourceSchema()

	state := tfsdk.State{
		Schema: schema,
		Raw:    tftypes.NewValue(schema.Type().TerraformType(ctx), nil),
	}

	in := fullKubernetesModel()
	in.ID = types.StringValue("tenant-root/cluster")
	in.Ready = types.BoolValue(true)
	in.ChartVersion = types.StringValue("1.6.1")
	in.UID = types.StringValue("6f0b1f9c-0000-4000-8000-000000000000")
	in.Kubeconfig = types.StringNull()

	if diags := state.Set(ctx, &in); diags.HasError() {
		t.Fatalf("state.Set: %v", diags)
	}

	var out kubernetesModel

	if diags := state.Get(ctx, &out); diags.HasError() {
		t.Fatalf("state.Get: %v", diags)
	}

	// The attribute the data-source example publishes as an output.
	oidc, _ := out.OIDC.Attributes()["mode"].(types.String)
	if oidc.ValueString() != "System" {
		t.Errorf("oidc.mode = %q, want System", oidc.ValueString())
	}

	if out.ControlPlane.IsNull() {
		t.Errorf("control_plane lost through the data-source schema: %v", out.ControlPlane)
	}
}

// An update that changes another attribute must not let the platform default
// replace a storage class the configuration never names, as on an imported
// cluster: the spec on the wire carries the class last read.
func TestKubernetesStorageClassKeptOnUnrelatedUpdate(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	schema := kubernetesSchema()

	attribute, ok := schema.Attributes[attrStorageClass].(rschema.StringAttribute)
	if !ok {
		t.Fatalf("storage_class is not a string attribute")
	}

	before := fullKubernetesModel()
	before.StorageClass = types.StringValue("local")

	plan := before
	plan.Version = types.StringValue("v1.34")
	plan.StorageClass = types.StringUnknown()

	config := plan
	config.StorageClass = types.StringNull()

	request := planmodifier.StringRequest{
		Path:           path.Root(attrStorageClass),
		PathExpression: path.Root(attrStorageClass).Expression(),
		State:          tfsdk.State{Schema: schema, Raw: kubernetesRaw(ctx, t, before)},
		StateValue:     before.StorageClass,
		Plan:           tfsdk.Plan{Schema: schema, Raw: kubernetesRaw(ctx, t, plan)},
		PlanValue:      plan.StorageClass,
		Config:         kubernetesConfig(ctx, t, config),
		ConfigValue:    config.StorageClass,
	}

	response := &planmodifier.StringResponse{PlanValue: request.PlanValue}

	for _, modifier := range attribute.PlanModifiers {
		modifier.PlanModifyString(ctx, request, response)
		request.PlanValue = response.PlanValue
	}

	if response.RequiresReplace {
		t.Errorf("an unconfigured storage_class planned a replacement")
	}

	plan.StorageClass = response.PlanValue

	app, diags := plan.expand(ctx)
	if diags.HasError() {
		t.Fatalf("expand diagnostics: %v", diags)
	}

	if got := app.Spec[specStorageClass]; got != "local" {
		t.Errorf("storageClass on the wire = %#v, want the stored local", got)
	}
}

func TestKubernetesNetworkNameValidator(t *testing.T) {
	t.Parallel()

	ctx := context.Background()

	network, ok := kubernetesSchema().Attributes[attrNetwork].(rschema.SingleNestedAttribute)
	if !ok {
		t.Fatalf("network is not a single nested attribute")
	}

	attribute, ok := network.Attributes[attrName].(rschema.StringAttribute)
	if !ok {
		t.Fatalf("network.name is not a string attribute")
	}

	for value, wantError := range map[string]bool{
		"vpc-a":                 false,
		"a":                     false,
		strings.Repeat("a", 63): false,
		strings.Repeat("a", 64): true,
		"":                      true,
		"Vpc":                   true,
		"-vpc":                  true,
		"vpc-":                  true,
		"vpc.a":                 true,
	} {
		failed := false

		for _, check := range attribute.Validators {
			response := &validator.StringResponse{}
			check.ValidateString(ctx, validator.StringRequest{
				Path:        path.Root(attrNetwork).AtName(attrName),
				ConfigValue: types.StringValue(value),
			}, response)

			if response.Diagnostics.HasError() {
				failed = true
			}
		}

		if failed != wantError {
			t.Errorf("network.name %q rejected = %v, want %v", value, failed, wantError)
		}
	}
}

// The chart refuses to move an existing cluster into, out of, or between VPCs,
// so a configured change plans a replacement, while a block removed from the
// configuration keeps the stored VPC on the wire of an in-place update.
func TestKubernetesNetworkPlan(t *testing.T) {
	t.Parallel()

	network := func(name string) types.Object {
		if name == "" {
			return types.ObjectNull(k8sNetworkObjectType())
		}

		return types.ObjectValueMust(k8sNetworkObjectType(), map[string]attr.Value{attrName: types.StringValue(name)})
	}

	tests := []struct {
		name        string
		prior, conf string
		wantReplace bool
		wantWire    any
		sameRest    bool
	}{
		{name: "changed name replaces", prior: "vpc-a", conf: "vpc-b", wantReplace: true, wantWire: "vpc-b"},
		{name: "name set on a cluster stored without a VPC replaces", prior: "", conf: "vpc-a", wantReplace: true, wantWire: "vpc-a"},
		{name: "configured stored name plans no replacement", prior: "vpc-a", conf: "vpc-a", wantWire: "vpc-a"},
		{name: "removed block keeps the stored name", prior: "vpc-a", conf: "", wantWire: "vpc-a"},
		{name: "removed block with nothing else changed plans no change", prior: "vpc-a", conf: "", wantWire: "vpc-a", sameRest: true},
		{name: "unset block on a cluster outside a VPC sends none", prior: "", conf: "", wantWire: nil},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			ctx := context.Background()

			prior := &kubernetesResourceModel{
				kubernetesModel: fullKubernetesModel(),
				WaitForReady:    types.BoolValue(false),
				WaitTimeout:     types.StringValue("10m"),
			}
			prior.ID = types.StringValue("tenant-root/cluster")
			prior.Network = network(tt.prior)

			config := *prior
			config.ID = types.StringNull()
			config.Network = network(tt.conf)

			if !tt.sameRest {
				config.WaitTimeout = types.StringValue("20m")
			}

			plan, replace := planUpdateReplacing(t, "cozystack_kubernetes", kubernetesSchema(), prior, &config)

			if tt.sameRest {
				if priorRaw := modelRaw(ctx, t, kubernetesSchema(), prior); !plan.Raw.Equal(priorRaw) {
					t.Errorf("plan differs from the prior state although only the block was removed")
				}
			}

			replaced := slices.ContainsFunc(replace, func(p *tftypes.AttributePath) bool {
				return p.Equal(tftypes.NewAttributePath().WithAttributeName(attrNetwork))
			})
			if replaced != tt.wantReplace {
				t.Errorf("network forces replacement = %v, want %v (paths %v)", replaced, tt.wantReplace, replace)
			}

			var planned kubernetesResourceModel
			if diags := plan.Get(ctx, &planned); diags.HasError() {
				t.Fatalf("plan.Get: %v", diags)
			}

			// A null stored block plans null, not unknown, which is what the
			// platform's empty default reads back as.
			if tt.prior == "" && tt.conf == "" && !planned.Network.IsNull() {
				t.Errorf("planned network = %v, want null", planned.Network)
			}

			app, diags := planned.expand(ctx)
			if diags.HasError() {
				t.Fatalf("expand: %v", diags)
			}

			sent, _ := app.Spec[attrNetwork].(map[string]any)
			if got := sent[attrName]; got != tt.wantWire {
				t.Errorf("spec.network.name = %v, want %v", got, tt.wantWire)
			}
		})
	}
}

// Terraform core (objchange.optionalValueNotComputable) proposes the
// configuration's null for an optional computed block whose prior holds a
// non-computed child, so a stored VPC with the block left out would plan an
// update on every run. Every attribute under network must therefore be
// computed for the prior to be proposed and the plan to converge.
func TestKubernetesNetworkAttributesAreComputed(t *testing.T) {
	t.Parallel()

	network, ok := kubernetesSchema().Attributes[attrNetwork].(rschema.SingleNestedAttribute)
	if !ok {
		t.Fatalf("network is not a single nested attribute")
	}

	if len(network.Attributes) == 0 {
		t.Fatalf("network has no attributes")
	}

	for name, attribute := range network.Attributes {
		if !attribute.IsComputed() {
			t.Errorf("network.%s is not computed", name)
		}
	}
}

// With name computed, a set block still has to name the VPC.
func TestKubernetesNetworkRequiresName(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	schema := kubernetesSchema()

	network, ok := schema.Attributes[attrNetwork].(rschema.SingleNestedAttribute)
	if !ok {
		t.Fatalf("network is not a single nested attribute")
	}

	for value, wantError := range map[string]bool{"": true, "vpc-a": false} {
		model := fullKubernetesModel()

		name := types.StringNull()
		if value != "" {
			name = types.StringValue(value)
		}

		model.Network = types.ObjectValueMust(k8sNetworkObjectType(), map[string]attr.Value{attrName: name})
		config := tfsdk.Config{Schema: schema, Raw: kubernetesRaw(ctx, t, model)}

		failed := false

		for _, check := range network.Validators {
			response := &validator.ObjectResponse{}
			check.ValidateObject(ctx, validator.ObjectRequest{
				Path:           path.Root(attrNetwork),
				PathExpression: path.MatchRoot(attrNetwork),
				ConfigValue:    model.Network,
				Config:         config,
			}, response)

			failed = failed || response.Diagnostics.HasError()
		}

		if failed != wantError {
			t.Errorf("network with name %q rejected = %v, want %v", value, failed, wantError)
		}
	}
}

func TestKubernetesEtcdReplicasValidator(t *testing.T) {
	t.Parallel()

	ctx := context.Background()

	etcd, ok := kubernetesSchema().Attributes[attrEtcd].(rschema.SingleNestedAttribute)
	if !ok {
		t.Fatalf("etcd is not a single nested attribute")
	}

	attribute, ok := etcd.Attributes[attrReplicas].(rschema.Int64Attribute)
	if !ok {
		t.Fatalf("etcd.replicas is not an int64 attribute")
	}

	// The server returns the block on every read, so a create that leaves it
	// unset needs the block computed. The count must be computed too, or core
	// proposes the configuration's null for a block whose prior holds a
	// non-computed child and the plan never converges.
	if !etcd.Computed || !attribute.Computed {
		t.Errorf("etcd computed = %v, etcd.replicas computed = %v, want both", etcd.Computed, attribute.Computed)
	}

	if attribute.Default != nil {
		t.Errorf("etcd.replicas carries a provider default, want the server's read back")
	}

	for value, wantError := range map[int64]bool{0: true, 1: false, 2: true, 3: false, 4: true} {
		failed := false

		for _, check := range attribute.Validators {
			response := &validator.Int64Response{}
			check.ValidateInt64(ctx, validator.Int64Request{
				Path:        path.Root(attrEtcd).AtName(attrReplicas),
				ConfigValue: types.Int64Value(value),
			}, response)

			if response.Diagnostics.HasError() {
				failed = true
			}
		}

		if failed != wantError {
			t.Errorf("etcd.replicas %d rejected = %v, want %v", value, failed, wantError)
		}
	}
}

func TestKubernetesEtcdUnsetLeftOutOnUnrelatedUpdate(t *testing.T) {
	t.Parallel()

	for name, tt := range map[string]struct {
		configured types.Object
		want       any
	}{
		"unset block": {configured: types.ObjectNull(k8sEtcdObjectType())},
		"unset count": {configured: types.ObjectValueMust(k8sEtcdObjectType(), map[string]attr.Value{attrReplicas: types.Int64Null()})},
		"configured count": {
			configured: types.ObjectValueMust(k8sEtcdObjectType(), map[string]attr.Value{attrReplicas: types.Int64Value(3)}),
			want:       int64(3),
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			ctx := context.Background()

			prior := &kubernetesResourceModel{
				kubernetesModel: fullKubernetesModel(),
				WaitForReady:    types.BoolValue(false),
				WaitTimeout:     types.StringValue("10m"),
			}
			prior.ID = types.StringValue("tenant-root/cluster")
			prior.Etcd = types.ObjectValueMust(k8sEtcdObjectType(), map[string]attr.Value{attrReplicas: types.Int64Value(1)})

			config := *prior
			config.ID = types.StringNull()
			config.Etcd = tt.configured
			config.WaitTimeout = types.StringValue("20m")

			var planned kubernetesResourceModel
			if diags := planUpdate(t, "cozystack_kubernetes", kubernetesSchema(), prior, &config).Get(ctx, &planned); diags.HasError() {
				t.Fatalf("plan.Get: %v", diags)
			}

			app, diags := planned.expand(ctx)
			if diags.HasError() {
				t.Fatalf("expand: %v", diags)
			}

			sent, _ := app.Spec[attrEtcd].(map[string]any)
			if got := sent[attrReplicas]; got != tt.want {
				t.Errorf("spec.etcd.replicas = %v, want %v (planned etcd %v)", got, tt.want, planned.Etcd)
			}
		})
	}
}

func TestKubernetesHostEmptyConfigLeavesKeyOut(t *testing.T) {
	t.Parallel()

	ctx := context.Background()

	prior := &kubernetesResourceModel{
		kubernetesModel: fullKubernetesModel(),
		WaitForReady:    types.BoolValue(false),
		WaitTimeout:     types.StringValue("10m"),
	}
	prior.ID = types.StringValue("tenant-root/cluster")
	prior.Host = types.StringValue("api.example.com")

	config := *prior
	config.ID = types.StringNull()
	config.Host = types.StringValue("")

	var planned kubernetesResourceModel
	if diags := planUpdate(t, "cozystack_kubernetes", kubernetesSchema(), prior, &config).Get(ctx, &planned); diags.HasError() {
		t.Fatalf("plan.Get: %v", diags)
	}

	if !planned.Host.Equal(types.StringValue("")) {
		t.Errorf("planned host = %v, want the configured empty string", planned.Host)
	}

	app, diags := planned.expand(ctx)
	if diags.HasError() {
		t.Fatalf("expand: %v", diags)
	}

	if got, ok := app.Spec[attrHost]; ok {
		t.Errorf("host on the wire = %#v, want the key left out", got)
	}
}

func TestKubernetesHostKeptOnUnrelatedUpdate(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	schema := kubernetesSchema()

	attribute, ok := schema.Attributes[attrHost].(rschema.StringAttribute)
	if !ok {
		t.Fatalf("host is not a string attribute")
	}

	tests := []struct {
		name     string
		stored   types.String
		creating bool
		wantHost any
	}{
		{name: "custom host is written back", stored: types.StringValue("api.example.com"), wantHost: "api.example.com"},
		{name: "empty host stays out of the spec", stored: types.StringValue("")},
		{name: "create leaves the key out", stored: types.StringNull(), creating: true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			before := fullKubernetesModel()
			before.Host = tt.stored

			plan := before
			plan.Version = types.StringValue("v1.34")
			plan.Host = types.StringUnknown()

			config := plan
			config.Host = types.StringNull()

			state := tfsdk.State{Schema: schema, Raw: kubernetesRaw(ctx, t, before)}
			if tt.creating {
				state = tfsdk.State{Schema: schema, Raw: tftypes.NewValue(schema.Type().TerraformType(ctx), nil)}
			}

			request := planmodifier.StringRequest{
				Path:           path.Root(attrHost),
				PathExpression: path.Root(attrHost).Expression(),
				State:          state,
				StateValue:     before.Host,
				Plan:           tfsdk.Plan{Schema: schema, Raw: kubernetesRaw(ctx, t, plan)},
				PlanValue:      plan.Host,
				Config:         kubernetesConfig(ctx, t, config),
				ConfigValue:    config.Host,
			}

			response := &planmodifier.StringResponse{PlanValue: request.PlanValue}

			for _, modifier := range attribute.PlanModifiers {
				modifier.PlanModifyString(ctx, request, response)
				request.PlanValue = response.PlanValue
			}

			plan.Host = response.PlanValue

			app, diags := plan.expand(ctx)
			if diags.HasError() {
				t.Fatalf("expand diagnostics: %v", diags)
			}

			if got := app.Spec[attrHost]; got != tt.wantHost {
				t.Errorf("host on the wire = %#v, want %#v", got, tt.wantHost)
			}
		})
	}
}
