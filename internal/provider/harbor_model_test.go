package provider

import (
	"context"
	"maps"
	"reflect"
	"testing"

	"github.com/cozystack/cozystack/api/apps/v1alpha1/harbor"
	"github.com/cozystack/terraform-provider-cozystack/internal/client"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
)

func harborBlock(values map[string]attr.Value, names ...string) types.Object {
	return schemaBlock(harborSchema(), values, names...)
}

// harborSized is the component name with its resources, their preset and extra.
func harborSized(name string, extra map[string]attr.Value) types.Object {
	values := map[string]attr.Value{
		"resources": harborBlock(map[string]attr.Value{
			"cpu": types.StringValue("500m"), "memory": types.StringValue("512Mi"),
		}, name, "resources"),
		"resources_preset": types.StringValue("t1.medium"),
	}
	maps.Copy(values, extra)

	return harborBlock(values, name)
}

func fullHarborModel() harborModel {
	str, number := types.StringValue, types.Int64Value

	return harborModel{
		Name:            str("registry"),
		Namespace:       str("tenant-root"),
		SchedulingClass: str("gpu-west"),
		harborSpec: harborSpec{
			Core:                harborSized("core", map[string]attr.Value{"replicas": number(2)}),
			Database:            harborBlock(map[string]attr.Value{"replicas": number(3), "size": str("10Gi")}, "database"),
			Host:                str("registry.example.com"),
			Jobservice:          harborSized("jobservice", nil),
			ManagementWhitelist: types.ListValueMust(types.StringType, []attr.Value{str("192.0.2.0/24"), str("2001:db8::/32")}),
			Nginx:               harborBlock(map[string]attr.Value{"replicas": number(3)}, "nginx"),
			Portal:              harborBlock(map[string]attr.Value{"replicas": number(4)}, "portal"),
			Redis:               harborBlock(map[string]attr.Value{"replicas": number(5), "size": str("2Gi")}, "redis"),
			Registry:            harborSized("registry", map[string]attr.Value{"replicas": number(6)}),
			StorageClass:        str("local"),
			Trivy:               harborSized("trivy", map[string]attr.Value{"enabled": types.BoolValue(false), "size": str("7Gi")}),
		},
	}
}

func fullHarborSpec() map[string]any {
	sized := func(extra map[string]any) map[string]any {
		out := map[string]any{"resources": map[string]any{"cpu": "500m", "memory": "512Mi"}, "resourcesPreset": "t1.medium"}
		maps.Copy(out, extra)

		return out
	}

	return map[string]any{
		"core":                sized(map[string]any{"replicas": int64(2)}),
		"database":            map[string]any{"replicas": int64(3), "size": "10Gi"},
		"host":                "registry.example.com",
		"jobservice":          sized(nil),
		"managementWhitelist": []any{"192.0.2.0/24", "2001:db8::/32"},
		"nginx":               map[string]any{"replicas": int64(3)},
		"portal":              map[string]any{"replicas": int64(4)},
		"redis":               map[string]any{"replicas": int64(5), "size": "2Gi"},
		"registry":            sized(map[string]any{"replicas": int64(6)}),
		"storageClass":        "local",
		"trivy":               sized(map[string]any{"enabled": false, "size": "7Gi"}),
		"schedulingClass":     "gpu-west",
	}
}

func TestHarborExpand(t *testing.T) {
	t.Parallel()

	model := fullHarborModel()

	got, diags := model.expand(context.Background())
	if diags.HasError() {
		t.Fatalf("expand diagnostics: %v", diags)
	}

	if want := fullHarborSpec(); !reflect.DeepEqual(got.Spec, want) {
		t.Errorf("spec = %#v, want %#v", got.Spec, want)
	}
}

func TestHarborFlatten_RoundTrip(t *testing.T) {
	t.Parallel()

	var model harborModel

	app := &client.Application{Name: "registry", Namespace: "tenant-root", Spec: fullHarborSpec()}
	if diags := model.flatten(app); diags.HasError() {
		t.Fatalf("flatten diagnostics: %v", diags)
	}

	want := fullHarborModel()
	if !reflect.DeepEqual(model.harborSpec, want.harborSpec) || !model.SchedulingClass.Equal(want.SchedulingClass) {
		t.Errorf("model = %v, want %v", model, want)
	}
}

func TestHarborExpandRefusesANullWhitelistEntry(t *testing.T) {
	t.Parallel()

	model := fullHarborModel()
	model.ManagementWhitelist = types.ListValueMust(types.StringType, []attr.Value{types.StringValue("192.0.2.0/24"), types.StringNull()})

	if _, diags := model.expand(context.Background()); !diags.HasError() {
		t.Error("no error for a null entry")
	}
}

func TestHarborFlattenReportsAValueOfAnotherType(t *testing.T) {
	t.Parallel()

	var model harborModel

	if diags := model.flatten(&client.Application{Spec: map[string]any{"core": "two"}}); !diags.HasError() {
		t.Error("no error for a core that is not an object")
	}
}

func TestHarborExpandKeysMatchConfigSpec(t *testing.T) {
	t.Parallel()

	model := fullHarborModel()

	got, diags := model.expand(context.Background())
	if diags.HasError() {
		t.Fatalf("expand diagnostics: %v", diags)
	}

	assertManagedKeys(t, got.Spec, client.HarborResource())
	assertSpecCoverage(t, got.Spec, harbor.ConfigSpec{})
}

func TestHarborModelFitsBothSchemas(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	model := fullHarborModel()

	dataSource := harborDataSourceSchema()
	dataSourceState := tfsdk.State{Schema: dataSource, Raw: tftypes.NewValue(dataSource.Type().TerraformType(ctx), nil)}

	if diags := dataSourceState.Set(ctx, &model); diags.HasError() {
		t.Fatalf("data source state.Set: %v", diags)
	}

	resource := harborSchema()
	resourceState := tfsdk.State{Schema: resource, Raw: tftypes.NewValue(resource.Type().TerraformType(ctx), nil)}

	if diags := resourceState.Set(ctx, &harborResourceModel{harborModel: model}); diags.HasError() {
		t.Fatalf("resource state.Set: %v", diags)
	}
}

func storedHarbor() *harborResourceModel {
	prior := &harborResourceModel{
		harborModel:  fullHarborModel(),
		WaitForReady: types.BoolValue(false),
		WaitTimeout:  types.StringValue("10m"),
	}
	prior.ID = types.StringValue("tenant-root/registry")
	prior.Ready = types.BoolValue(true)
	prior.ChartVersion = types.StringValue("1.0.0")
	prior.UID = types.StringValue("uid-1")

	return prior
}

func withoutHarborSpec(model *harborResourceModel) {
	withoutComputedValues(harborSchema(), &model.harborSpec)
	withTypedNullsIn(context.Background(), harborSchema(), &model.harborModel)
}

// withoutHarborSpecValues is the stored object's configuration after every
// computed generated spec attribute is removed from it.
func withoutHarborSpecValues(prior *harborResourceModel) *harborResourceModel {
	config := *prior
	config.ID, config.UID, config.ChartVersion = types.StringNull(), types.StringNull(), types.StringNull()
	config.Ready = types.BoolNull()
	withoutHarborSpec(&config)

	return &config
}

func TestHarborRemovedValuesPlanNoChange(t *testing.T) {
	t.Parallel()

	prior := storedHarbor()

	plan, replace := planUpdateReplacing(t, "cozystack_harbor", harborSchema(), prior, withoutHarborSpecValues(prior))
	if want := modelRaw(context.Background(), t, harborSchema(), prior); !plan.Raw.Equal(want) {
		t.Errorf("planned %v, want the stored object %v", plan.Raw, want)
	}

	if len(replace) > 0 {
		t.Errorf("replacement planned for %v", replace)
	}
}

func TestHarborUpdateWritesTheLiveSpec(t *testing.T) {
	t.Parallel()

	unchanged := func(*harborResourceModel) {}
	otherChange := func(config *harborResourceModel) { config.WaitTimeout = types.StringValue("20m") }

	for name, tt := range map[string]struct {
		prior, config func(*harborResourceModel)
		want          func(spec map[string]any)
	}{
		"the configuration leaves everything out": {unchanged, otherChange, func(map[string]any) {}},
		"state lacks the spec":                    {withoutHarborSpec, otherChange, func(map[string]any) {}},
		"state lacks a block, the configuration sets one value of it": {
			func(prior *harborResourceModel) {
				prior.Trivy = types.ObjectNull(prior.Trivy.AttributeTypes(context.Background()))
			},
			func(config *harborResourceModel) {
				config.Trivy = harborBlock(map[string]attr.Value{"enabled": types.BoolValue(true)}, "trivy")
			},
			func(spec map[string]any) { spec["trivy"].(map[string]any)["enabled"] = true },
		},
		"the configuration sets one value of a block": {
			unchanged,
			func(config *harborResourceModel) {
				config.Core = harborBlock(map[string]attr.Value{"replicas": types.Int64Value(9)}, "core")
			},
			func(spec map[string]any) { spec["core"].(map[string]any)["replicas"] = int64(9) },
		},
		"the configuration empties the host, the list and the blocks": {
			unchanged,
			func(config *harborResourceModel) {
				config.Host = types.StringValue("")
				config.ManagementWhitelist = types.ListValueMust(types.StringType, []attr.Value{})
				config.Database, config.Trivy = harborBlock(nil, "database"), harborBlock(nil, "trivy")
			},
			func(spec map[string]any) {
				spec["host"] = ""
				spec["managementWhitelist"] = []any{}
			},
		},
		"the configuration empties the resources of a block": {
			unchanged,
			func(config *harborResourceModel) {
				config.Core = harborBlock(map[string]attr.Value{"resources": harborBlock(nil, "core", "resources")}, "core")
			},
			func(spec map[string]any) { spec["core"].(map[string]any)["resources"] = map[string]any{} },
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			ctx := context.Background()
			res := client.HarborResource()

			api := applicationClient(res, "registry", fullHarborSpec())
			h := newKindServer(t, "cozystack_harbor", harborSchema(), api,
				newAppResource[harborResourceModel, *harborResourceModel](res, "harbor", harborSchema))

			prior := storedHarbor()
			private := recordedConfiguration(t, harborSchema(), prior)
			config := withoutHarborSpecValues(prior)

			tt.prior(prior)
			tt.config(config)

			priorRaw, configRaw := modelRaw(ctx, t, h.schema, prior), modelRaw(ctx, t, h.schema, config)

			applied, state := h.apply(h.writing(priorRaw), configRaw, h.plan("plan", priorRaw, configRaw, private))
			h.failOn("apply", applied.Diagnostics)

			again, err := h.plan("plan again", state, configRaw, applied.Private).PlannedState.Unmarshal(h.objectType)
			if err != nil {
				t.Fatal(err)
			}

			if !again.Equal(state) {
				t.Errorf("the plan after the update changes %v to %v", state, again)
			}

			got, err := api.Get(ctx, res, "tenant-root", "registry")
			if err != nil {
				t.Fatal(err)
			}

			want := fullHarborSpec()
			tt.want(want)

			if !reflect.DeepEqual(got.Spec, want) {
				t.Errorf("spec after update = %v, want %v", got.Spec, want)
			}
		})
	}
}

func TestHarborStorageClassReplaces(t *testing.T) {
	t.Parallel()

	for name, tt := range map[string]struct {
		configured types.String
		replaces   bool
	}{
		"another class": {types.StringValue("replicated"), true},
		"empty":         {types.StringValue(""), true},
		"the same":      {types.StringValue("local"), false},
		"left out":      {types.StringNull(), false},
	} {
		prior := storedHarbor()
		config := withoutHarborSpecValues(prior)
		config.StorageClass = tt.configured

		if _, replace := planUpdateReplacing(t, "cozystack_harbor", harborSchema(), prior, config); (len(replace) > 0) != tt.replaces {
			t.Errorf("%s: replacement planned for %v, want %v", name, replace, tt.replaces)
		}
	}
}
