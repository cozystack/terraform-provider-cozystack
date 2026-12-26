package provider

import (
	"context"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework-jsontypes/jsontypes"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/providerserver"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	rschema "github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tfprotov6"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
)

func modelRaw(ctx context.Context, t *testing.T, schema rschema.Schema, model any) tftypes.Value {
	t.Helper()

	state := tfsdk.State{Schema: schema, Raw: tftypes.NewValue(schema.Type().TerraformType(ctx), nil)}
	if diags := state.Set(ctx, model); diags.HasError() {
		t.Fatalf("state.Set: %v", diags)
	}

	return state.Raw
}

// proposedNewState builds the proposed new state the way Terraform core does
// before it asks the provider for a plan: the configuration, with every
// computed attribute the configuration leaves null taken from prior state.
// The exception is an optional nested attribute whose prior value holds a
// non-null non-computed attribute: core takes that as proof the configuration
// once set it and proposes the configuration's null. Source:
// proposedNewAttributes and optionalValueNotComputable in OpenTofu's
// internal/plans/objchange/objchange.go at
// 1bab9aff469bdbcd8189079cd393167192b9c537.
func proposedNewState(ctx context.Context, t *testing.T, schema rschema.Schema, prior, config tftypes.Value) tftypes.Value {
	t.Helper()

	proposed, err := tftypes.Transform(config, func(path *tftypes.AttributePath, value tftypes.Value) (tftypes.Value, error) {
		if !value.IsNull() {
			return value, nil
		}

		attribute, err := schema.AttributeAtTerraformPath(ctx, path)
		if err == nil && attribute.IsComputed() {
			stored, ok := valueAt(prior, path)
			if ok && (!attribute.IsOptional() || !holdsNonComputed(ctx, schema, path, attribute, stored)) {
				return stored, nil
			}
		}

		return value, nil
	})
	if err != nil {
		t.Fatalf("proposed new state: %v", err)
	}

	return proposed
}

// holdsNonComputed reports whether the nested attribute at path holds, in
// value, a non-null value of a non-computed attribute at any depth.
func holdsNonComputed(ctx context.Context, schema rschema.Schema, path *tftypes.AttributePath, attribute any, value tftypes.Value) bool {
	if nestedObjectAttributes(attribute) == nil {
		return false
	}

	found := false

	_ = tftypes.Walk(value, func(inner *tftypes.AttributePath, v tftypes.Value) (bool, error) {
		if v.IsNull() {
			return true, nil
		}

		steps := append(path.Steps(), inner.Steps()...)

		child, err := schema.AttributeAtTerraformPath(ctx, tftypes.NewAttributePathWithSteps(steps))
		if err == nil && !child.IsComputed() {
			found = true
		}

		return !found, nil
	})

	return found
}

// nestedObjectAttributes returns the attributes of a nested attribute's object,
// nil for any other attribute.
func nestedObjectAttributes(attribute any) map[string]rschema.Attribute {
	switch nested := attribute.(type) {
	case rschema.SingleNestedAttribute:
		return nested.Attributes
	case rschema.ListNestedAttribute:
		return nested.NestedObject.Attributes
	case rschema.MapNestedAttribute:
		return nested.NestedObject.Attributes
	case rschema.SetNestedAttribute:
		return nested.NestedObject.Attributes
	}

	return nil
}

// Pinned against a schema built here, so the check does not depend on which of
// the provider's schemas have the shape core treats specially.
func TestProposedNewStateFollowsCore(t *testing.T) {
	t.Parallel()

	ctx := context.Background()

	children := func() map[string]rschema.Attribute {
		return map[string]rschema.Attribute{
			"plain":    rschema.StringAttribute{Optional: true},
			"computed": rschema.StringAttribute{Optional: true, Computed: true},
		}
	}
	schema := rschema.Schema{Attributes: map[string]rschema.Attribute{
		"block":  rschema.SingleNestedAttribute{Optional: true, Computed: true, Attributes: children()},
		"status": rschema.SingleNestedAttribute{Computed: true, Attributes: children()},
	}}

	blockType := map[string]attr.Type{"plain": types.StringType, "computed": types.StringType}
	block := func(plain, computed types.String) types.Object {
		return types.ObjectValueMust(blockType, map[string]attr.Value{"plain": plain, "computed": computed})
	}

	type model struct {
		Block  types.Object `tfsdk:"block"`
		Status types.Object `tfsdk:"status"`
	}

	unset := model{Block: types.ObjectNull(blockType), Status: types.ObjectNull(blockType)}

	tests := []struct {
		name                string
		config, prior, want model
	}{
		{
			name:   "optional block holding a non-computed value proposes null",
			config: unset,
			prior:  model{Block: block(types.StringValue("a"), types.StringNull()), Status: types.ObjectNull(blockType)},
			want:   model{Block: types.ObjectNull(blockType), Status: types.ObjectNull(blockType)},
		},
		{
			name:   "optional block holding computed values only proposes the prior",
			config: unset,
			prior:  model{Block: block(types.StringNull(), types.StringValue("b")), Status: types.ObjectNull(blockType)},
			want:   model{Block: block(types.StringNull(), types.StringValue("b")), Status: types.ObjectNull(blockType)},
		},
		{
			name:   "computed-only block proposes the prior",
			config: unset,
			prior:  model{Block: types.ObjectNull(blockType), Status: block(types.StringValue("a"), types.StringNull())},
			want:   model{Block: types.ObjectNull(blockType), Status: block(types.StringValue("a"), types.StringNull())},
		},
		{
			name:   "configured block proposes null for a non-computed attribute it leaves null",
			config: model{Block: block(types.StringNull(), types.StringNull()), Status: types.ObjectNull(blockType)},
			prior:  model{Block: block(types.StringValue("a"), types.StringValue("b")), Status: types.ObjectNull(blockType)},
			want:   model{Block: block(types.StringNull(), types.StringValue("b")), Status: types.ObjectNull(blockType)},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			got := proposedNewState(ctx, t, schema, modelRaw(ctx, t, schema, &tt.prior), modelRaw(ctx, t, schema, &tt.config))
			if want := modelRaw(ctx, t, schema, &tt.want); !got.Equal(want) {
				t.Errorf("proposed = %v, want %v", got, want)
			}
		})
	}
}

func valueAt(root tftypes.Value, path *tftypes.AttributePath) (tftypes.Value, bool) {
	found, _, err := tftypes.WalkAttributePath(root, path)
	if err != nil {
		return tftypes.Value{}, false
	}

	value, ok := found.(tftypes.Value)

	return value, ok
}

// planUpdate plans an update through the provider's protocol server, the path
// a real plan takes: schema defaults, unknown-marking of computed attributes and
// every plan modifier run as they do under Terraform.
func planUpdate(t *testing.T, typeName string, schema rschema.Schema, prior, config any) tfsdk.Plan {
	t.Helper()

	plan, _ := planUpdateReplacing(t, typeName, schema, prior, config)

	return plan
}

// planUpdateReplacing is planUpdate that also returns the attribute paths
// whose change makes Terraform replace the object.
func planUpdateReplacing(
	t *testing.T,
	typeName string,
	schema rschema.Schema,
	prior, config any,
) (tfsdk.Plan, []*tftypes.AttributePath) {
	t.Helper()

	return planUpdateWithPrivate(t, typeName, schema, prior, config, nil)
}

func planUpdateWithPrivate(
	t *testing.T,
	typeName string,
	schema rschema.Schema,
	prior, config any,
	private []byte,
) (tfsdk.Plan, []*tftypes.AttributePath) {
	t.Helper()

	ctx := context.Background()
	objectType := schema.Type().TerraformType(ctx)

	resp := planResourceChange(t, typeName, schema, prior, config, private)

	for _, diagnostic := range resp.Diagnostics {
		if diagnostic.Severity == tfprotov6.DiagnosticSeverityError {
			t.Fatalf("plan %s: %s: %s", typeName, diagnostic.Summary, diagnostic.Detail)
		}
	}

	planned, err := resp.PlannedState.Unmarshal(objectType)
	if err != nil {
		t.Fatalf("decode planned %s: %v", typeName, err)
	}

	return tfsdk.Plan{Schema: schema, Raw: planned}, resp.RequiresReplace
}

// planErrors plans an update like planUpdate and returns the summaries of the
// errors it reports.
func planErrors(t *testing.T, typeName string, schema rschema.Schema, prior, config any) []string {
	t.Helper()

	var summaries []string

	for _, diagnostic := range planResourceChange(t, typeName, schema, prior, config, nil).Diagnostics {
		if diagnostic.Severity == tfprotov6.DiagnosticSeverityError {
			summaries = append(summaries, diagnostic.Summary)
		}
	}

	return summaries
}

// planResourceChange runs the provider's PlanResourceChange and returns the
// raw response, diagnostics included. A nil prior plans a create.
func planResourceChange(
	t *testing.T,
	typeName string,
	schema rschema.Schema,
	prior, config any,
	private []byte,
) *tfprotov6.PlanResourceChangeResponse {
	t.Helper()

	ctx := context.Background()
	objectType := schema.Type().TerraformType(ctx)

	priorRaw := tftypes.NewValue(objectType, nil)
	if prior != nil {
		priorRaw = modelRaw(ctx, t, schema, prior)
	}

	configRaw := modelRaw(ctx, t, schema, config)

	proposedRaw := proposedNewState(ctx, t, schema, priorRaw, configRaw)

	dynamic := func(value tftypes.Value) *tfprotov6.DynamicValue {
		encoded, encodeErr := tfprotov6.NewDynamicValue(objectType, value)
		if encodeErr != nil {
			t.Fatalf("encode %s: %v", typeName, encodeErr)
		}

		return &encoded
	}

	server, err := providerserver.NewProtocol6WithError(New("test")())()
	if err != nil {
		t.Fatalf("provider server: %v", err)
	}

	resp, err := server.PlanResourceChange(ctx, &tfprotov6.PlanResourceChangeRequest{
		TypeName:         typeName,
		PriorState:       dynamic(priorRaw),
		ProposedNewState: dynamic(proposedRaw),
		Config:           dynamic(configRaw),
		PriorPrivate:     private,
	})
	if err != nil {
		t.Fatalf("plan %s: %v", typeName, err)
	}

	return resp
}

func tenantSecretSchema() rschema.Schema {
	var resp resource.SchemaResponse

	NewTenantSecretResource().Schema(context.Background(), resource.SchemaRequest{}, &resp)

	return resp.Schema
}

// A Secret's type cannot change after creation, so an update that sends an
// empty type for a non-Opaque Secret is rejected by the API server.
func TestTenantSecretTypeKeptWhenUnconfigured(t *testing.T) {
	t.Parallel()

	ctx := context.Background()

	data := func(value string) types.Map {
		return types.MapValueMust(types.StringType, map[string]attr.Value{"config": types.StringValue(value)})
	}

	prior := &tenantSecretResourceModel{
		tenantSecretModel: tenantSecretModel{
			ID:        types.StringValue("tenant-root/pull"),
			Name:      types.StringValue("pull"),
			Namespace: types.StringValue("tenant-root"),
			Type:      types.StringValue("kubernetes.io/dockerconfigjson"),
			Data:      data("old"),
			UID:       types.StringValue("uid-1"),
		},
		DataWo:        types.MapNull(types.StringType),
		DataWoVersion: types.StringNull(),
	}

	config := *prior
	config.ID = types.StringNull()
	config.UID = types.StringNull()
	config.Type = types.StringNull()
	config.Data = data("new")

	plan := planUpdate(t, "cozystack_tenant_secret", tenantSecretSchema(), prior, &config)

	var planned tenantSecretResourceModel
	if diags := plan.Get(ctx, &planned); diags.HasError() {
		t.Fatalf("plan.Get: %v", diags)
	}

	if got := planned.toSecretObject(nil).Type; got != "kubernetes.io/dockerconfigjson" {
		t.Errorf("type = %q, want kubernetes.io/dockerconfigjson", got)
	}
}

// A spec left out of the configuration would otherwise be sent as an empty
// object, wiping the stored spec or failing the update on a required field.
func TestRawSpecKeptWhenUnconfigured(t *testing.T) {
	t.Parallel()

	const stored = `{"sourceRef":{"kind":"OCIRepository","name":"repo"}}`

	t.Run("cluster-scoped", func(t *testing.T) {
		t.Parallel()

		ctx := context.Background()

		prior := &rawSpecResourceModel{
			rawSpecModel: rawSpecModel{
				ID:           types.StringValue("source"),
				Name:         types.StringValue("source"),
				Spec:         jsontypes.NewNormalizedValue(stored),
				Ready:        types.BoolValue(true),
				UID:          types.StringValue("uid-1"),
				ChartVersion: types.StringValue("1.0.0"),
			},
			WaitForReady: types.BoolValue(false),
			WaitTimeout:  types.StringValue("10m"),
		}

		config := *prior
		config.ID, config.UID, config.ChartVersion = types.StringNull(), types.StringNull(), types.StringNull()
		config.Ready = types.BoolNull()
		config.Spec = jsontypes.NewNormalizedNull()
		config.WaitTimeout = types.StringValue("20m")

		plan := planUpdate(t, "cozystack_package_source", packageSourceSchema(), prior, &config)

		var planned rawSpecResourceModel
		if diags := plan.Get(ctx, &planned); diags.HasError() {
			t.Fatalf("plan.Get: %v", diags)
		}

		app, diags := planned.expand(ctx)
		if diags.HasError() {
			t.Fatalf("expand: %v", diags)
		}

		if _, ok := app.Spec["sourceRef"]; !ok {
			t.Errorf("spec = %v, want the stored spec", app.Spec)
		}
	})

	t.Run("namespaced", func(t *testing.T) {
		t.Parallel()

		ctx := context.Background()

		prior := &rawSpecNsResourceModel{
			rawSpecNsModel: rawSpecNsModel{
				ID:           types.StringValue("tenant-root/backup"),
				Name:         types.StringValue("backup"),
				Namespace:    types.StringValue("tenant-root"),
				Spec:         jsontypes.NewNormalizedValue(stored),
				Ready:        types.BoolValue(true),
				UID:          types.StringValue("uid-1"),
				ChartVersion: types.StringValue("1.0.0"),
			},
			WaitForReady: types.BoolValue(false),
			WaitTimeout:  types.StringValue("10m"),
		}

		config := *prior
		config.ID, config.UID, config.ChartVersion = types.StringNull(), types.StringNull(), types.StringNull()
		config.Ready = types.BoolNull()
		config.Spec = jsontypes.NewNormalizedNull()
		config.WaitTimeout = types.StringValue("20m")

		plan := planUpdate(t, "cozystack_backup", backupSchema(), prior, &config)

		var planned rawSpecNsResourceModel
		if diags := plan.Get(ctx, &planned); diags.HasError() {
			t.Fatalf("plan.Get: %v", diags)
		}

		app, diags := planned.expand(ctx)
		if diags.HasError() {
			t.Fatalf("expand: %v", diags)
		}

		if _, ok := app.Spec["sourceRef"]; !ok {
			t.Errorf("spec = %v, want the stored spec", app.Spec)
		}
	})

	// An object imported without a spec holds null in state. Planning that null
	// would send an empty spec that reads back as {}, an inconsistent result.
	t.Run("nothing stored", func(t *testing.T) {
		t.Parallel()

		ctx := context.Background()

		prior := &rawSpecResourceModel{
			rawSpecModel: rawSpecModel{
				ID:           types.StringValue("placement"),
				Name:         types.StringValue("placement"),
				Spec:         jsontypes.NewNormalizedNull(),
				Ready:        types.BoolValue(true),
				UID:          types.StringValue("uid-1"),
				ChartVersion: types.StringValue("1.0.0"),
			},
			WaitForReady: types.BoolValue(false),
			WaitTimeout:  types.StringValue("10m"),
		}

		config := *prior
		config.ID, config.UID, config.ChartVersion = types.StringNull(), types.StringNull(), types.StringNull()
		config.Ready = types.BoolNull()
		config.WaitTimeout = types.StringValue("20m")

		plan := planUpdate(t, "cozystack_scheduling_class", schedulingClassSchema(), prior, &config)

		var planned rawSpecResourceModel
		if diags := plan.Get(ctx, &planned); diags.HasError() {
			t.Fatalf("plan.Get: %v", diags)
		}

		if !planned.Spec.IsUnknown() {
			t.Errorf("planned spec = %v, want unknown", planned.Spec)
		}
	})
}

// With the stored spec kept when the attribute is unset, an explicit empty
// object is the remaining way to empty a spec in place, so it has to read back
// as planned.
func TestRawSpecExplicitEmptySpecReadsBackAsPlanned(t *testing.T) {
	t.Parallel()

	ctx := context.Background()

	prior := &rawSpecResourceModel{
		rawSpecModel: rawSpecModel{
			ID:           types.StringValue("placement"),
			Name:         types.StringValue("placement"),
			Spec:         jsontypes.NewNormalizedValue(`{"nodeSelector":{"zone":"a"}}`),
			Ready:        types.BoolValue(true),
			UID:          types.StringValue("uid-1"),
			ChartVersion: types.StringValue("1.0.0"),
		},
		WaitForReady: types.BoolValue(false),
		WaitTimeout:  types.StringValue("10m"),
	}

	config := *prior
	config.ID, config.UID, config.ChartVersion = types.StringNull(), types.StringNull(), types.StringNull()
	config.Ready = types.BoolNull()
	config.Spec = jsontypes.NewNormalizedValue(`{}`)

	plan := planUpdate(t, "cozystack_scheduling_class", schedulingClassSchema(), prior, &config)

	var planned rawSpecResourceModel
	if diags := plan.Get(ctx, &planned); diags.HasError() {
		t.Fatalf("plan.Get: %v", diags)
	}

	app, diags := planned.expand(ctx)
	if diags.HasError() {
		t.Fatalf("expand: %v", diags)
	}

	if len(app.Spec) != 0 {
		t.Errorf("spec = %v, want it emptied", app.Spec)
	}

	var readBack rawSpecModel
	if diags := readBack.flatten(app); diags.HasError() {
		t.Fatalf("flatten: %v", diags)
	}

	equal, diags := planned.Spec.StringSemanticEquals(ctx, readBack.Spec)
	if diags.HasError() || !equal {
		t.Errorf("spec read back as %v, planned %v", readBack.Spec, planned.Spec)
	}
}
