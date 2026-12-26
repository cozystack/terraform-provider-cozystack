package provider

import (
	"context"
	"testing"

	"github.com/cozystack/terraform-provider-cozystack/internal/client"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	rschema "github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
)

type gatedModel struct {
	Name  types.String `tfsdk:"name"`
	Table types.String `tfsdk:"table"`
}

func (m *gatedModel) identity() (string, string) { return "", m.Name.ValueString() }

func (m *gatedModel) flatten(*client.Application) diag.Diagnostics { return nil }

func (m *gatedModel) expand(context.Context) (*client.Application, diag.Diagnostics) {
	return &client.Application{}, nil
}

func (m *gatedModel) waitConfig() (types.Bool, types.String) {
	return types.BoolValue(false), types.StringNull()
}

func (m *gatedModel) validatePlan(ctx context.Context, config tfsdk.Config, _ tfsdk.State) diag.Diagnostics {
	table := m.Table

	diags := diag.Diagnostics{}
	if table.IsUnknown() {
		diags.Append(config.GetAttribute(ctx, path.Root("table"), &table)...)
	}

	if table.ValueString() == "refused" {
		diags.AddAttributeError(path.Root("table"), "Refused table", "The planned table is refused.")
	}

	return diags
}

func TestPlanValidatorChecksThePlannedValues(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	schema := rschema.Schema{Attributes: map[string]rschema.Attribute{
		"name":  rschema.StringAttribute{Required: true},
		"table": rschema.StringAttribute{Optional: true, Computed: true},
	}}
	root := schema.Type().TerraformType(ctx)
	object := func(table any) tftypes.Value {
		return tftypes.NewValue(root, map[string]tftypes.Value{
			"name": tftypes.NewValue(tftypes.String, "gate"), "table": tftypes.NewValue(tftypes.String, table),
		})
	}

	tests := map[string]struct {
		state, config, plan tftypes.Value
		wantError           bool
	}{
		"a refused planned value the configuration leaves out": {
			state: tftypes.NewValue(root, nil), config: object(nil), plan: object("refused"), wantError: true,
		},
		"a refused configured value the plan does not hold": {
			state: tftypes.NewValue(root, nil), config: object("refused"), plan: object("kept"),
		},
		"a refused configured value behind an unknown planned value": {
			state: tftypes.NewValue(root, nil), config: object("refused"), plan: object(tftypes.UnknownValue), wantError: true,
		},
		"destroy": {
			state: object("refused"), config: tftypes.NewValue(root, nil), plan: tftypes.NewValue(root, nil),
		},
	}

	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			req := resource.ModifyPlanRequest{
				Config: tfsdk.Config{Schema: schema, Raw: tt.config},
				Plan:   tfsdk.Plan{Schema: schema, Raw: tt.plan},
				State:  tfsdk.State{Schema: schema, Raw: tt.state},
			}
			resp := resource.ModifyPlanResponse{Plan: req.Plan}

			(&appResource[gatedModel, *gatedModel]{}).ModifyPlan(ctx, req, &resp)

			if resp.Diagnostics.HasError() != tt.wantError {
				t.Errorf("error = %v, want %v: %v", resp.Diagnostics.HasError(), tt.wantError, resp.Diagnostics)
			}
		})
	}
}
