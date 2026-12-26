package provider

import (
	"context"
	"testing"

	"github.com/cozystack/terraform-provider-cozystack/internal/client"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

// stringListOrNull is the collapsing counterpart: it is correct for keys whose
// empty and unset forms mean the same thing, and this pins the difference so the
// two helpers do not drift into each other.
func TestStringListOrNull_CollapsesEmptyToNull(t *testing.T) {
	t.Parallel()

	if got := stringListOrNull([]any{}); !got.IsNull() {
		t.Errorf("stored empty list = %v, want null for the collapsing helper", got)
	}
}

func TestSetOptionalString_ThreeStates(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		value   types.String
		present bool
		want    string
	}{
		{name: "null omits the key", value: types.StringNull()},
		{name: "unknown omits the key", value: types.StringUnknown()},
		{name: "empty writes an empty string", value: types.StringValue(""), present: true},
		{name: "set writes the value", value: types.StringValue("gpu/nvidia-open"), present: true, want: "gpu/nvidia-open"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			spec := map[string]any{}
			setOptionalString(spec, "schematicID", tt.value)

			raw, ok := spec["schematicID"]
			if ok != tt.present {
				t.Fatalf("schematicID present = %v, want %v", ok, tt.present)
			}

			if tt.present && raw != tt.want {
				t.Errorf("schematicID = %v, want %q", raw, tt.want)
			}
		})
	}
}

func TestSpecStringOrNull_DistinguishesAbsentFromEmpty(t *testing.T) {
	t.Parallel()

	if got := specStringOrNull(map[string]any{}, "schematicID"); !got.IsNull() {
		t.Errorf("absent key = %v, want null", got)
	}

	got := specStringOrNull(map[string]any{"schematicID": ""}, "schematicID")
	if got.IsNull() || got.ValueString() != "" {
		t.Errorf("stored empty string = %v, want an empty string value", got)
	}
}

// specModel is the expand/flatten pair every application model implements. It
// lets the shared-block tests below drive each kind through the same checks.
type specModel interface {
	expand(ctx context.Context) (*client.Application, diag.Diagnostics)
	flatten(app *client.Application) diag.Diagnostics
}

func expandSpec(t *testing.T, model specModel) map[string]any {
	t.Helper()

	app, diags := model.expand(context.Background())
	if diags.HasError() {
		t.Fatalf("expand diagnostics: %v", diags)
	}

	return app.Spec
}

func flattenSpec(t *testing.T, model specModel, spec map[string]any) {
	t.Helper()

	app := &client.Application{Name: "instance", Namespace: "tenant-root", Spec: spec}
	if diags := model.flatten(app); diags.HasError() {
		t.Fatalf("flatten diagnostics: %v", diags)
	}
}
