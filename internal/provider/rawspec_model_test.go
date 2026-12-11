package provider

import (
	"context"
	"testing"

	"github.com/cozystack/terraform-provider-cozystack/internal/client"
	"github.com/hashicorp/terraform-plugin-framework-jsontypes/jsontypes"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

func TestRawSpecExpand_ParsesJSON(t *testing.T) {
	t.Parallel()

	model := rawSpecModel{
		Name: types.StringValue("custom-source"),
		Spec: jsontypes.NewNormalizedValue(`{"sourceRef":{"kind":"OCIRepository","name":"repo","namespace":"cozy-system"}}`),
	}

	got, diags := model.expand(context.Background())
	if diags.HasError() {
		t.Fatalf("expand diagnostics: %v", diags)
	}

	sourceRef, _ := got.Spec["sourceRef"].(map[string]any)
	if sourceRef["kind"] != "OCIRepository" {
		t.Errorf("sourceRef.kind = %v, want OCIRepository", sourceRef["kind"])
	}
}

func TestRawSpecFlatten_RoundTrip(t *testing.T) {
	t.Parallel()

	app := &client.Application{
		Name:   "custom-source",
		Spec:   map[string]any{"sourceRef": map[string]any{"kind": "GitRepository", "name": "r"}},
		UID:    "uid-9",
		Status: client.ApplicationStatus{Version: "2.0.0", Ready: true},
	}

	var model rawSpecModel

	if diags := model.flatten(app); diags.HasError() {
		t.Fatalf("flatten diagnostics: %v", diags)
	}

	if model.ID.ValueString() != "custom-source" {
		t.Errorf("id = %q, want custom-source", model.ID.ValueString())
	}

	if model.Spec.IsNull() {
		t.Errorf("spec is null, want populated JSON")
	}

	if model.UID.ValueString() != "uid-9" {
		t.Errorf("uid = %q, want uid-9", model.UID.ValueString())
	}
}

// An absent spec reads back as null, while a present one reads back as JSON
// even when it is empty, so a configured empty spec matches what was planned.
func TestRawSpecFlatten_EmptyAndAbsentSpec(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		spec map[string]any
		want jsontypes.Normalized
	}{
		{name: "absent", spec: nil, want: jsontypes.NewNormalizedNull()},
		{name: "empty", spec: map[string]any{}, want: jsontypes.NewNormalizedValue(`{}`)},
		{name: "populated", spec: map[string]any{"apex": "example.org"}, want: jsontypes.NewNormalizedValue(`{"apex":"example.org"}`)},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			var cluster rawSpecModel
			if diags := cluster.flatten(&client.Application{Name: "object", Spec: tt.spec}); diags.HasError() {
				t.Fatalf("flatten: %v", diags)
			}

			var namespaced rawSpecNsModel
			if diags := namespaced.flatten(&client.Application{Name: "object", Namespace: "tenant-root", Spec: tt.spec}); diags.HasError() {
				t.Fatalf("flatten: %v", diags)
			}

			for kind, got := range map[string]jsontypes.Normalized{"cluster": cluster.Spec, "namespaced": namespaced.Spec} {
				if !got.Equal(tt.want) {
					t.Errorf("%s spec = %v, want %v", kind, got, tt.want)
				}
			}
		})
	}
}
