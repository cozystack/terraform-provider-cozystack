package provider

import (
	"context"
	"testing"

	"github.com/cozystack/terraform-provider-cozystack/internal/client"
	"github.com/hashicorp/terraform-plugin-framework-jsontypes/jsontypes"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

// packageSpecGuard mirrors the json tags of cozystack.io/v1alpha1 PackageSpec.
// It is vendored (not imported) because that type lives in the heavy root module.
type packageSpecGuard struct {
	Variant            string         `json:"variant,omitempty"`
	IgnoreDependencies []string       `json:"ignoreDependencies,omitempty"`
	Components         map[string]any `json:"components,omitempty"`
}

func fullPackageModel() packageModel {
	return packageModel{
		Name:    types.StringValue("cozystack.bucket-application"),
		Variant: types.StringValue("default"),
		IgnoreDependencies: types.ListValueMust(types.StringType, []attr.Value{
			types.StringValue("cozystack.networking"),
		}),
		Components: jsontypes.NewNormalizedValue(`{"bucket-app":{"enabled":false,"values":{"replicas":2}}}`),
	}
}

func TestPackageExpand_VariantAndComponents(t *testing.T) {
	t.Parallel()

	model := fullPackageModel()

	got, diags := model.expand(context.Background())
	if diags.HasError() {
		t.Fatalf("expand diagnostics: %v", diags)
	}

	if got.Spec["variant"] != "default" {
		t.Errorf("variant = %v, want default", got.Spec["variant"])
	}

	components, _ := got.Spec["components"].(map[string]any)

	app, _ := components["bucket-app"].(map[string]any)
	if app["enabled"] != false {
		t.Errorf("components.bucket-app.enabled = %v, want false", app["enabled"])
	}
}

func TestPackageFlatten_RoundTrip(t *testing.T) {
	t.Parallel()

	app := &client.Application{
		Name: "cozystack.bucket-application",
		Spec: map[string]any{
			"variant":            "default",
			"ignoreDependencies": []any{"cozystack.networking"},
			"components":         map[string]any{"bucket-app": map[string]any{"enabled": false}},
		},
		UID:    "abc-123",
		Status: client.ApplicationStatus{Version: "1.0.0", Ready: true},
	}

	var model packageModel

	if diags := model.flatten(app); diags.HasError() {
		t.Fatalf("flatten diagnostics: %v", diags)
	}

	if model.ID.ValueString() != "cozystack.bucket-application" {
		t.Errorf("id = %q, want the name (cluster-scoped)", model.ID.ValueString())
	}

	if model.UID.ValueString() != "abc-123" {
		t.Errorf("uid = %q, want abc-123", model.UID.ValueString())
	}

	if model.Components.IsNull() {
		t.Errorf("components is null, want populated JSON")
	}
}

// TestPackageExpandKeysMatchConfigSpec relies on packageSpecGuard tracking
// upstream PackageSpec changes; component values remain an opaque passthrough.
func TestPackageExpandKeysMatchConfigSpec(t *testing.T) {
	t.Parallel()

	model := fullPackageModel()

	got, diags := model.expand(context.Background())
	if diags.HasError() {
		t.Fatalf("expand diagnostics: %v", diags)
	}

	assertManagedKeys(t, got.Spec, client.PackageResource())
	assertSpecCoverage(t, got.Spec, packageSpecGuard{})
}

// A configured empty object reads back as the {} that the plan holds, not as
// null, which fails the apply.
func TestEmptyJSONObjectsReadBackAsConfigured(t *testing.T) {
	t.Parallel()

	app := func(spec map[string]any) *client.Application {
		return &client.Application{Name: "object", Namespace: "tenant-root", Spec: spec}
	}

	for name, tt := range map[string]struct {
		stored any
		want   jsontypes.Normalized
	}{
		"absent":    {want: jsontypes.NewNormalizedNull()},
		"empty":     {stored: map[string]any{}, want: jsontypes.NewNormalizedValue(`{}`)},
		"populated": {stored: map[string]any{"a": "b"}, want: jsontypes.NewNormalizedValue(`{"a":"b"}`)},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			pkg, job := map[string]any{}, map[string]any{}
			if tt.stored != nil {
				pkg["components"], job["options"] = tt.stored, tt.stored
			}

			var packages packageModel
			if diags := packages.flatten(app(pkg)); diags.HasError() {
				t.Fatalf("flatten: %v", diags)
			}

			var jobs restoreJobModel
			if diags := jobs.flatten(app(job)); diags.HasError() {
				t.Fatalf("flatten: %v", diags)
			}

			if !packages.Components.Equal(tt.want) {
				t.Errorf("components = %s, want %s", packages.Components, tt.want)
			}

			if !jobs.Options.Equal(tt.want) {
				t.Errorf("options = %s, want %s", jobs.Options, tt.want)
			}
		})
	}
}

func TestPackageIgnoreDependenciesRoundTrip(t *testing.T) {
	t.Parallel()

	for name, list := range map[string]types.List{
		"left out": types.ListNull(types.StringType), "empty": stringList(), "filled": stringList("cozystack.networking"),
	} {
		model := fullPackageModel()
		model.IgnoreDependencies = list

		app, diags := model.expand(context.Background())
		if diags.HasError() {
			t.Fatalf("%s: expand: %v", name, diags)
		}

		if _, sent := app.Spec["ignoreDependencies"]; sent == list.IsNull() {
			t.Errorf("%s: ignoreDependencies sent = %v", name, sent)
		}

		var got packageModel
		if diags := got.flatten(app); diags.HasError() {
			t.Fatalf("%s: flatten: %v", name, diags)
		}

		if !got.IgnoreDependencies.Equal(list) {
			t.Errorf("%s: ignore_dependencies = %s, want %s", name, got.IgnoreDependencies, list)
		}
	}
}
