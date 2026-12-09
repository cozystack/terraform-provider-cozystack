package provider

import (
	"context"
	"maps"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/providerserver"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	rschema "github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/objectplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringdefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tfprotov6"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
)

// unknownWhenLeftOut plans unknown for a stored value the configuration leaves
// null, so it makes an update without a change in the configuration.
type unknownWhenLeftOut struct{}

func (unknownWhenLeftOut) Description(context.Context) string { return "unknownWhenLeftOut" }

func (unknownWhenLeftOut) MarkdownDescription(context.Context) string { return "unknownWhenLeftOut" }

func (unknownWhenLeftOut) PlanModifyString(_ context.Context, req planmodifier.StringRequest, resp *planmodifier.StringResponse) {
	if req.ConfigValue.IsNull() && !req.StateValue.IsNull() {
		resp.PlanValue = types.StringUnknown()
	}
}

type modifyPlanProvider struct{ requiredInConfigProvider }

func (modifyPlanProvider) Resources(context.Context) []func() resource.Resource {
	return []func() resource.Resource{func() resource.Resource { return modifyPlanResource{} }}
}

type modifyPlanResource struct{ requiredInConfigResource }

func (modifyPlanResource) Metadata(_ context.Context, _ resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = "test_update"
}

func (modifyPlanResource) ModifyPlan(ctx context.Context, req resource.ModifyPlanRequest, resp *resource.ModifyPlanResponse) {
	markComputedUnknownOnUpdate(ctx, req, resp)
}

func (modifyPlanResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	keep := []planmodifier.String{stringplanmodifier.UseNonNullStateForUnknown()}

	resp.Schema = rschema.Schema{Attributes: map[string]rschema.Attribute{
		"other": rschema.StringAttribute{Optional: true},
		"ready": rschema.BoolAttribute{Computed: true},
		"empty": rschema.StringAttribute{Computed: true, PlanModifiers: []planmodifier.String{}},
		"id":    rschema.StringAttribute{Computed: true, PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()}},
		"size":  rschema.StringAttribute{Optional: true, Computed: true, PlanModifiers: keep},
		"mode":  rschema.StringAttribute{Optional: true, Computed: true, Default: stringdefault.StaticString("fast")},
		"note":  rschema.StringAttribute{Optional: true, Computed: true, PlanModifiers: []planmodifier.String{unknownWhenLeftOut{}}},
		"settings": rschema.SingleNestedAttribute{
			Optional: true, Computed: true,
			PlanModifiers: []planmodifier.Object{objectplanmodifier.UseNonNullStateForUnknown()},
			Attributes: map[string]rschema.Attribute{
				"preset": rschema.StringAttribute{Optional: true, Computed: true, PlanModifiers: keep},
				"label":  rschema.StringAttribute{Optional: true, Computed: true},
			},
		},
	}}
}

func TestModifierMadeUpdateMarksServerAttributesAndKnownNulls(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	settings := tftypes.Object{AttributeTypes: map[string]tftypes.Type{"preset": tftypes.String, "label": tftypes.String}}
	root := tftypes.Object{AttributeTypes: map[string]tftypes.Type{
		"other": tftypes.String, "ready": tftypes.Bool, "empty": tftypes.String, "id": tftypes.String, "size": tftypes.String,
		"mode": tftypes.String, "note": tftypes.String, "settings": settings,
	}}
	str := func(value any) tftypes.Value { return tftypes.NewValue(tftypes.String, value) }
	unknown := str(tftypes.UnknownValue)
	block := func(preset, label tftypes.Value) tftypes.Value {
		return tftypes.NewValue(settings, map[string]tftypes.Value{"preset": preset, "label": label})
	}
	object := func(set map[string]tftypes.Value) tftypes.Value {
		values := map[string]tftypes.Value{}
		for name, typ := range root.AttributeTypes {
			values[name] = tftypes.NewValue(typ, nil)
		}

		maps.Copy(values, set)

		return tftypes.NewValue(root, values)
	}
	stored := func(set map[string]tftypes.Value) tftypes.Value {
		values := map[string]tftypes.Value{
			"ready": tftypes.NewValue(tftypes.Bool, false), "empty": str("e1"), "id": str("w1"), "size": str("10Gi"), "mode": str("fast"),
			"note": str("n1"), "settings": block(str("s1"), str(nil)),
		}
		maps.Copy(values, set)

		return object(values)
	}
	dynamic := func(value tftypes.Value) *tfprotov6.DynamicValue {
		encoded, err := tfprotov6.NewDynamicValue(root, value)
		if err != nil {
			t.Fatal(err)
		}

		return &encoded
	}

	var schemaResp resource.SchemaResponse
	modifyPlanResource{}.Schema(ctx, resource.SchemaRequest{}, &schemaResp)

	readyUnknown := map[string]tftypes.Value{"ready": tftypes.NewValue(tftypes.Bool, tftypes.UnknownValue), "empty": unknown, "note": unknown}

	tests := map[string]struct{ prior, config, want tftypes.Value }{
		"an update a plan modifier makes": {
			prior: stored(nil), config: object(nil), want: stored(readyUnknown),
		},
		"an update the configuration makes": {
			prior:  stored(nil),
			config: object(map[string]tftypes.Value{"other": str("x")}),
			want: stored(map[string]tftypes.Value{
				"other": str("x"), "ready": tftypes.NewValue(tftypes.Bool, tftypes.UnknownValue), "empty": unknown, "note": unknown,
			}),
		},
		"stored nulls in configured objects on an update a plan modifier makes": {
			prior:  stored(map[string]tftypes.Value{"size": str(nil), "settings": block(str(nil), str(nil))}),
			config: object(map[string]tftypes.Value{"settings": block(str(nil), str(nil))}),
			want: stored(map[string]tftypes.Value{
				"ready": tftypes.NewValue(tftypes.Bool, tftypes.UnknownValue), "empty": unknown, "note": unknown, "size": unknown,
				"settings": block(unknown, unknown),
			}),
		},
		"no update": {
			prior: stored(map[string]tftypes.Value{"note": str(nil)}), config: object(nil),
			want: stored(map[string]tftypes.Value{"note": str(nil)}),
		},
		"destroy": {
			prior: stored(nil), config: tftypes.NewValue(root, nil), want: tftypes.NewValue(root, nil),
		},
	}

	t.Run("appResource", func(t *testing.T) {
		t.Parallel()

		schema := schemaResp.Schema
		req := resource.ModifyPlanRequest{
			Config: tfsdk.Config{Schema: schema, Raw: object(nil)},
			Plan:   tfsdk.Plan{Schema: schema, Raw: stored(map[string]tftypes.Value{"note": unknown})},
			State:  tfsdk.State{Schema: schema, Raw: stored(nil)},
		}
		resp := resource.ModifyPlanResponse{Plan: req.Plan}

		(&appResource[rawSpecNsResourceModel, *rawSpecNsResourceModel]{}).ModifyPlan(ctx, req, &resp)

		if want := stored(readyUnknown); !resp.Plan.Raw.Equal(want) || resp.Diagnostics.HasError() {
			t.Errorf("planned %v (%v), want %v", resp.Plan.Raw, resp.Diagnostics, want)
		}
	})

	server := providerserver.NewProtocol6(modifyPlanProvider{})()

	for name, tt := range tests {
		proposed := tt.config
		if !tt.config.IsNull() {
			proposed = proposedNewState(ctx, t, schemaResp.Schema, tt.prior, tt.config)
		}

		response, err := server.PlanResourceChange(ctx, &tfprotov6.PlanResourceChangeRequest{
			TypeName: "test_update", PriorState: dynamic(tt.prior), Config: dynamic(tt.config), ProposedNewState: dynamic(proposed),
		})
		if err != nil {
			t.Fatalf("%s: PlanResourceChange: %v", name, err)
		}

		for _, diagnostic := range response.Diagnostics {
			t.Errorf("%s: %s: %s", name, diagnostic.Summary, diagnostic.Detail)
		}

		got, err := response.PlannedState.Unmarshal(root)
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}

		if !got.Equal(tt.want) {
			t.Errorf("%s: planned %v, want %v", name, got, tt.want)
		}
	}
}
