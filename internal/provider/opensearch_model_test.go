package provider

import (
	"context"
	"reflect"
	"testing"

	"github.com/cozystack/cozystack/api/apps/v1alpha1/opensearch"
	"github.com/cozystack/terraform-provider-cozystack/internal/client"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/providerserver"
	rschema "github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tfprotov6"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
)

func fullOpensearchModel() opensearchModel {
	usersType := types.ObjectType{AttrTypes: opensearchUserObjectType()}

	return opensearchModel{
		Name:                 types.StringValue("search"),
		Namespace:            types.StringValue("tenant-root"),
		Replicas:             types.Int64Value(3),
		Resources:            resourcesBlock(),
		ResourcesPreset:      types.StringValue("c1.medium"),
		Size:                 types.StringValue("10Gi"),
		StorageClass:         types.StringValue(""),
		External:             types.BoolValue(false),
		TopologySpreadPolicy: types.StringValue("soft"),
		Version:              types.StringValue("v2"),
		Users: types.MapValueMust(usersType, map[string]attr.Value{
			"app": types.ObjectValueMust(opensearchUserObjectType(), map[string]attr.Value{
				"password": types.StringValue("pw"),
				"roles":    types.ListValueMust(types.StringType, []attr.Value{types.StringValue("admin")}),
			}),
		}),

		SchedulingClass: types.StringValue("gpu-west"),

		TLS: opensearchTLSBlock("cert-manager"),
	}
}

func TestOpensearchExpand_Users(t *testing.T) {
	t.Parallel()

	model := fullOpensearchModel()

	got, diags := model.expand(context.Background())
	if diags.HasError() {
		t.Fatalf("expand diagnostics: %v", diags)
	}

	users, _ := got.Spec["users"].(map[string]any)
	app, _ := users["app"].(map[string]any)
	roles, ok := app["roles"].([]any)
	if !ok || len(roles) != 1 || roles[0] != "admin" {
		t.Errorf("users.app.roles = %v, want [admin]", app["roles"])
	}
}

func TestOpensearchFlatten_RoundTrip(t *testing.T) {
	t.Parallel()

	app := &client.Application{
		Name:      "search",
		Namespace: "tenant-root",
		Spec: map[string]any{
			"replicas":             int64(3),
			"resourcesPreset":      "c1.medium",
			"size":                 "10Gi",
			"storageClass":         "",
			"external":             false,
			"topologySpreadPolicy": "hard",
			"version":              "v3",
			"resources":            map[string]any{},
			"users":                map[string]any{"app": map[string]any{"password": "x", "roles": []any{"reader"}}},
		},
		Status: client.ApplicationStatus{Version: "1.0.0", Ready: true},
	}

	var model opensearchModel

	if diags := model.flatten(app); diags.HasError() {
		t.Fatalf("flatten diagnostics: %v", diags)
	}

	if model.TopologySpreadPolicy.ValueString() != "hard" {
		t.Errorf("topology_spread_policy = %q, want hard", model.TopologySpreadPolicy.ValueString())
	}
	if model.Version.ValueString() != "v3" {
		t.Errorf("version = %q, want v3", model.Version.ValueString())
	}
}

// TestOpensearchExpandKeysMatchConfigSpec checks modelled fields while
// nodeRoles and dashboards remain outside the provider's surface.
func TestOpensearchExpandKeysMatchConfigSpec(t *testing.T) {
	t.Parallel()

	model := fullOpensearchModel()

	got, diags := model.expand(context.Background())
	if diags.HasError() {
		t.Fatalf("expand diagnostics: %v", diags)
	}

	assertManagedKeys(t, got.Spec, client.OpenSearchResource())
	assertSpecCoverage(t, got.Spec, opensearch.ConfigSpec{}, "nodeRoles", "dashboards")
}

// opensearchRaw encodes a resource model as a value of the real schema type; a
// nil model encodes an absent object.
func opensearchRaw(ctx context.Context, t *testing.T, model *opensearchResourceModel) tftypes.Value {
	t.Helper()

	resourceSchema := opensearchSchema()

	state := tfsdk.State{Schema: resourceSchema, Raw: tftypes.NewValue(resourceSchema.Type().TerraformType(ctx), nil)}
	if model == nil {
		return state.Raw
	}

	if diags := state.Set(ctx, model); diags.HasError() {
		t.Fatalf("encoding an opensearch value: %v", diags)
	}

	return state.Raw
}

// plannedOpensearch runs the provider's real PlanResourceChange and returns the
// planned model. A nil prior plans a create. Like Terraform core, it proposes
// the prior value for every computed top-level attribute the configuration
// leaves null.
func plannedOpensearch(
	ctx context.Context,
	t *testing.T,
	prior *opensearchResourceModel,
	config opensearchResourceModel,
) opensearchResourceModel {
	t.Helper()

	resourceSchema := opensearchSchema()
	objectType := resourceSchema.Type().TerraformType(ctx)

	priorRaw, configRaw := opensearchRaw(ctx, t, prior), opensearchRaw(ctx, t, &config)
	proposedRaw := configRaw

	if prior != nil {
		priorValues, configValues := map[string]tftypes.Value{}, map[string]tftypes.Value{}
		if err := priorRaw.As(&priorValues); err != nil {
			t.Fatalf("decoding the prior state: %v", err)
		}

		if err := configRaw.As(&configValues); err != nil {
			t.Fatalf("decoding the configuration: %v", err)
		}

		// As shares the decoded map with the value, so the proposal gets its own.
		proposedValues := make(map[string]tftypes.Value, len(configValues))

		for name, value := range configValues {
			proposedValues[name] = value
			if value.IsNull() && resourceSchema.Attributes[name].IsComputed() {
				proposedValues[name] = priorValues[name]
			}
		}

		proposedRaw = tftypes.NewValue(objectType, proposedValues)
	}

	encode := func(value tftypes.Value) *tfprotov6.DynamicValue {
		dynamic, err := tfprotov6.NewDynamicValue(objectType, value)
		if err != nil {
			t.Fatalf("encoding a dynamic value: %v", err)
		}

		return &dynamic
	}

	server := providerserver.NewProtocol6(New("test")())()

	response, err := server.PlanResourceChange(ctx, &tfprotov6.PlanResourceChangeRequest{
		TypeName:         "cozystack_opensearch",
		PriorState:       encode(priorRaw),
		ProposedNewState: encode(proposedRaw),
		Config:           encode(configRaw),
	})
	if err != nil {
		t.Fatalf("PlanResourceChange: %v", err)
	}

	for _, diagnostic := range response.Diagnostics {
		if diagnostic.Severity == tfprotov6.DiagnosticSeverityError {
			t.Fatalf("PlanResourceChange: %s: %s", diagnostic.Summary, diagnostic.Detail)
		}
	}

	planned, err := response.PlannedState.Unmarshal(objectType)
	if err != nil {
		t.Fatalf("decoding the planned state: %v", err)
	}

	var model opensearchResourceModel
	if diags := (tfsdk.Plan{Schema: resourceSchema, Raw: planned}).Get(ctx, &model); diags.HasError() {
		t.Fatalf("reading the planned state: %v", diags)
	}

	return model
}

func existingOpensearch() opensearchResourceModel {
	model := opensearchResourceModel{opensearchModel: fullOpensearchModel()}
	model.ID = types.StringValue("tenant-root/search")
	model.Ready = types.BoolValue(true)
	model.ChartVersion = types.StringValue("1.0.0")
	model.UID = types.StringValue("uid")
	model.WaitForReady = types.BoolValue(false)
	model.WaitTimeout = types.StringValue("10m")

	return model
}

// opensearchConfig is the configuration of existingOpensearch with replicas
// raised, so a plan against that state always carries a change.
func opensearchConfig() opensearchResourceModel {
	config := existingOpensearch()
	config.ID, config.Ready = types.StringNull(), types.BoolNull()
	config.ChartVersion, config.UID = types.StringNull(), types.StringNull()
	config.Replicas = types.Int64Value(5)

	return config
}

// An unset version writes the one in state; on create it is left to the
// server.
func TestOpensearchVersionPlannedIntoSpec(t *testing.T) {
	t.Parallel()

	ctx := context.Background()

	upgraded := existingOpensearch()
	upgraded.Version = types.StringValue("v3")

	unread := existingOpensearch()
	unread.Version = types.StringNull()

	tests := []struct {
		name    string
		prior   *opensearchResourceModel
		version types.String
		planned types.String
	}{
		{name: "unset on create is left to the server", version: types.StringNull(), planned: types.StringUnknown()},
		{
			name: "unset on update keeps the version in state", prior: &upgraded,
			version: types.StringNull(), planned: types.StringValue("v3"),
		},
		{
			name: "unset on update without a version in state is left to the server", prior: &unread,
			version: types.StringNull(), planned: types.StringUnknown(),
		},
		{
			name: "explicit value wins over state", prior: &upgraded,
			version: types.StringValue("v2"), planned: types.StringValue("v2"),
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			config := opensearchConfig()
			config.Version = tt.version

			plan := plannedOpensearch(ctx, t, tt.prior, config)
			if !plan.Version.Equal(tt.planned) {
				t.Fatalf("planned version = %v, want %v", plan.Version, tt.planned)
			}

			app, diags := plan.expand(ctx)
			if diags.HasError() {
				t.Fatalf("expand diagnostics: %v", diags)
			}

			value, present := app.Spec[attrVersion]

			switch {
			case tt.planned.IsUnknown() && present:
				t.Errorf("spec.version = %v, want the key left out", value)
			case !tt.planned.IsUnknown() && value != tt.planned.ValueString():
				t.Errorf("spec.version = %v, want %s", value, tt.planned.ValueString())
			}
		})
	}
}

func TestOpensearchFlatten_Version(t *testing.T) {
	t.Parallel()

	for name, tt := range map[string]struct {
		spec map[string]any
		want types.String
	}{
		"absent key is null": {spec: map[string]any{}, want: types.StringNull()},
		"stored value kept":  {spec: map[string]any{attrVersion: "v3"}, want: types.StringValue("v3")},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			var model opensearchModel

			flattenSpec(t, &model, tt.spec)

			if !model.Version.Equal(tt.want) {
				t.Errorf("version = %v, want %v", model.Version, tt.want)
			}
		})
	}
}

func TestOpensearchVersionIsOptionalAndComputed(t *testing.T) {
	t.Parallel()

	if version := opensearchSchema().Attributes[attrVersion]; !version.IsOptional() || !version.IsComputed() {
		t.Errorf("version optional=%v computed=%v, want optional and computed", version.IsOptional(), version.IsComputed())
	}
}

func TestOpensearchVersionValidator(t *testing.T) {
	t.Parallel()

	ctx := context.Background()

	attribute, ok := opensearchSchema().Attributes[attrVersion].(rschema.StringAttribute)
	if !ok {
		t.Fatalf("version is not a string attribute")
	}

	for value, wantError := range map[string]bool{"v3": false, "v2": false, "v1": false, "3": true, "v4": true} {
		failed := false

		for _, check := range attribute.Validators {
			response := &validator.StringResponse{}
			check.ValidateString(ctx, validator.StringRequest{
				Path:        path.Root(attrVersion),
				ConfigValue: types.StringValue(value),
			}, response)

			failed = failed || response.Diagnostics.HasError()
		}

		if failed != wantError {
			t.Errorf("version %q rejected = %v, want %v", value, failed, wantError)
		}
	}
}

func opensearchTLSBlock(issuer string) types.Object {
	return types.ObjectValueMust(opensearchTLSObjectType(), map[string]attr.Value{attrIssuer: types.StringValue(issuer)})
}

func TestOpensearchExpand_TLS(t *testing.T) {
	t.Parallel()

	for name, tt := range map[string]struct {
		block types.Object
		want  any
	}{
		"null block leaves the key out":    {block: types.ObjectNull(opensearchTLSObjectType()), want: nil},
		"unknown block leaves the key out": {block: types.ObjectUnknown(opensearchTLSObjectType()), want: nil},
		"issuer is written":                {block: opensearchTLSBlock("operator"), want: map[string]any{attrIssuer: "operator"}},
		"cert-manager is written": {
			block: opensearchTLSBlock("cert-manager"), want: map[string]any{attrIssuer: "cert-manager"},
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			model := fullOpensearchModel()
			model.TLS = tt.block

			got := expandSpec(t, &model)[specTLS]
			if tt.want == nil {
				if got != nil {
					t.Errorf("spec.tls = %v, want the key left out", got)
				}

				return
			}

			if !reflect.DeepEqual(got, tt.want) {
				t.Errorf("spec.tls = %v, want %v", got, tt.want)
			}
		})
	}
}

// The server reads an untouched instance back as `tls: {}`, which has to stay
// null for a configuration without the block.
func TestOpensearchFlatten_TLS(t *testing.T) {
	t.Parallel()

	for name, tt := range map[string]struct {
		spec map[string]any
		want types.Object
	}{
		"absent block is null": {spec: map[string]any{}, want: types.ObjectNull(opensearchTLSObjectType())},
		"empty block is null": {
			spec: map[string]any{specTLS: map[string]any{}},
			want: types.ObjectNull(opensearchTLSObjectType()),
		},
		"issuer is kept": {
			spec: map[string]any{specTLS: map[string]any{attrIssuer: "cert-manager"}},
			want: opensearchTLSBlock("cert-manager"),
		},
		"operator is kept": {
			spec: map[string]any{specTLS: map[string]any{attrIssuer: "operator"}},
			want: opensearchTLSBlock("operator"),
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			var model opensearchModel

			flattenSpec(t, &model, tt.spec)

			if !model.TLS.Equal(tt.want) {
				t.Errorf("tls = %v, want %v", model.TLS, tt.want)
			}
		})
	}
}

func TestOpensearchTLSIssuerValidator(t *testing.T) {
	t.Parallel()

	ctx := context.Background()

	block, ok := opensearchSchema().Attributes[specTLS].(rschema.SingleNestedAttribute)
	if !ok {
		t.Fatalf("tls is not a single nested attribute")
	}

	if !block.Optional || block.Computed || block.Required {
		t.Errorf("tls optional=%v computed=%v required=%v, want optional only", block.Optional, block.Computed, block.Required)
	}

	attribute, ok := block.Attributes[attrIssuer].(rschema.StringAttribute)
	if !ok || !attribute.Required {
		t.Fatalf("tls.issuer is not a required string attribute")
	}

	for value, wantError := range map[string]bool{
		"operator": false, "cert-manager": false, "certmanager": true, "": true,
	} {
		failed := false

		for _, check := range attribute.Validators {
			response := &validator.StringResponse{}
			check.ValidateString(ctx, validator.StringRequest{
				Path:        path.Root(specTLS).AtName(attrIssuer),
				ConfigValue: types.StringValue(value),
			}, response)

			failed = failed || response.Diagnostics.HasError()
		}

		if failed != wantError {
			t.Errorf("tls.issuer %q rejected = %v, want %v", value, failed, wantError)
		}
	}
}

// The block carries no default: removing it from the configuration plans its
// removal at once and leaves the key out.
func TestOpensearchTLSRemovalPlanned(t *testing.T) {
	t.Parallel()

	ctx := context.Background()

	existing := existingOpensearch()
	existing.TLS = opensearchTLSBlock("cert-manager")

	config := opensearchConfig()
	config.Replicas = existing.Replicas
	config.TLS = types.ObjectNull(opensearchTLSObjectType())

	plan := plannedOpensearch(ctx, t, &existing, config)
	if !plan.TLS.IsNull() {
		t.Fatalf("planned tls = %v, want null", plan.TLS)
	}

	app, diags := plan.expand(ctx)
	if diags.HasError() {
		t.Fatalf("expand diagnostics: %v", diags)
	}

	if got, present := app.Spec[specTLS]; present {
		t.Errorf("spec.tls = %v, want the key left out", got)
	}
}

// The model must fit both schemas: the data source shares flatten.
func TestOpensearchModelFitsBothSchemas(t *testing.T) {
	t.Parallel()

	ctx := context.Background()

	model := existingOpensearch()

	resourceState := tfsdk.State{Schema: opensearchSchema(), Raw: opensearchRaw(ctx, t, &model)}

	var decoded opensearchResourceModel
	if diags := resourceState.Get(ctx, &decoded); diags.HasError() {
		t.Fatalf("resource schema: %v", diags)
	}

	dataSourceSchema := opensearchDataSourceSchema()
	dataSourceState := tfsdk.State{
		Schema: dataSourceSchema,
		Raw:    tftypes.NewValue(dataSourceSchema.Type().TerraformType(ctx), nil),
	}

	if diags := dataSourceState.Set(ctx, &model.opensearchModel); diags.HasError() {
		t.Fatalf("data source schema: %v", diags)
	}
}
