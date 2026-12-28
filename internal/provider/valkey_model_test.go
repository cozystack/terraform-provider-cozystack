package provider

import (
	"context"
	"reflect"
	"testing"

	"github.com/cozystack/cozystack/api/apps/v1alpha1/valkey"
	"github.com/cozystack/terraform-provider-cozystack/internal/client"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

func valkeyBlock(name string, values map[string]attr.Value) types.Object {
	return schemaBlock(valkeySchema(), values, name)
}

func fullValkeyModel() valkeyModel {
	str := types.StringValue

	return valkeyModel{
		Name:            str("cache"),
		Namespace:       str("tenant-root"),
		SchedulingClass: str("gpu-west"),
		valkeySpec: valkeySpec{
			Replicas:        types.Int64Value(3),
			Size:            str("20Gi"),
			StorageClass:    str("replicated"),
			External:        types.BoolValue(true),
			ResourcesPreset: str("t1.medium"),
			Resources:       valkeyBlock("resources", map[string]attr.Value{"cpu": str("500m"), "memory": str("512Mi")}),
			Version:         str("v7"),
			AuthEnabled:     types.BoolValue(false),
		},
	}
}

func fullValkeySpec() map[string]any {
	return map[string]any{
		"replicas":        int64(3),
		"size":            "20Gi",
		"storageClass":    "replicated",
		"external":        true,
		"resourcesPreset": "t1.medium",
		"resources":       map[string]any{"cpu": "500m", "memory": "512Mi"},
		"version":         "v7",
		"authEnabled":     false,
		"schedulingClass": "gpu-west",
	}
}

func TestValkeyExpand(t *testing.T) {
	t.Parallel()

	model := fullValkeyModel()

	got, diags := model.expand(context.Background())
	if diags.HasError() {
		t.Fatalf("expand diagnostics: %v", diags)
	}

	if want := fullValkeySpec(); !reflect.DeepEqual(got.Spec, want) {
		t.Errorf("spec = %#v, want %#v", got.Spec, want)
	}
}

func TestValkeyFlatten_RoundTrip(t *testing.T) {
	t.Parallel()

	var model valkeyModel

	app := &client.Application{Name: "cache", Namespace: "tenant-root", Spec: fullValkeySpec()}
	if diags := model.flatten(app); diags.HasError() {
		t.Fatalf("flatten diagnostics: %v", diags)
	}

	want := fullValkeyModel()
	if !reflect.DeepEqual(model.valkeySpec, want.valkeySpec) || !model.SchedulingClass.Equal(want.SchedulingClass) {
		t.Errorf("model = %v, want %v", model, want)
	}
}

func TestValkeyFlattenReportsAValueOfAnotherType(t *testing.T) {
	t.Parallel()

	var model valkeyModel

	if diags := model.flatten(&client.Application{Spec: map[string]any{"replicas": "two"}}); !diags.HasError() {
		t.Error("no error for replicas that are not a number")
	}
}

func TestValkeyExpandKeysMatchConfigSpec(t *testing.T) {
	t.Parallel()

	model := fullValkeyModel()

	got, diags := model.expand(context.Background())
	if diags.HasError() {
		t.Fatalf("expand diagnostics: %v", diags)
	}

	assertManagedKeys(t, got.Spec, client.ValkeyResource())
	assertSpecCoverage(t, got.Spec, valkey.ConfigSpec{})
}

func storedValkey() *valkeyResourceModel {
	prior := &valkeyResourceModel{
		valkeyModel:  fullValkeyModel(),
		WaitForReady: types.BoolValue(false),
		WaitTimeout:  types.StringValue("10m"),
	}
	prior.ID = types.StringValue("tenant-root/cache")
	prior.Ready = types.BoolValue(true)
	prior.ChartVersion = types.StringValue("1.0.0")
	prior.UID = types.StringValue("uid-1")

	return prior
}

func withoutValkeySpec(model *valkeyResourceModel) {
	withoutComputedValues(valkeySchema(), &model.valkeySpec)
	withTypedNullsIn(context.Background(), valkeySchema(), &model.valkeyModel)
}

// withoutValkeySpecValues is the stored object's configuration after every
// computed generated spec attribute is removed from it.
func withoutValkeySpecValues(prior *valkeyResourceModel) *valkeyResourceModel {
	config := *prior
	config.ID, config.UID, config.ChartVersion = types.StringNull(), types.StringNull(), types.StringNull()
	config.Ready = types.BoolNull()
	withoutValkeySpec(&config)

	return &config
}

func TestValkeyRemovedValuesPlanNoChange(t *testing.T) {
	t.Parallel()

	prior := storedValkey()

	plan, replace := planUpdateReplacing(t, "cozystack_valkey", valkeySchema(), prior, withoutValkeySpecValues(prior))
	if want := modelRaw(context.Background(), t, valkeySchema(), prior); !plan.Raw.Equal(want) {
		t.Errorf("planned %v, want the stored object %v", plan.Raw, want)
	}

	if len(replace) > 0 {
		t.Errorf("replacement planned for %v", replace)
	}
}

func TestValkeyUpdateWritesTheLiveSpec(t *testing.T) {
	t.Parallel()

	unchanged := func(*valkeyResourceModel) {}
	otherChange := func(config *valkeyResourceModel) { config.WaitTimeout = types.StringValue("20m") }
	for name, tt := range map[string]struct {
		prior, config func(*valkeyResourceModel)
		want          func(spec map[string]any)
	}{
		"the configuration leaves everything out":     {unchanged, otherChange, func(map[string]any) {}},
		"state lacks the spec, the configuration too": {withoutValkeySpec, otherChange, func(map[string]any) {}},
		"the configuration drops cpu from resources": {
			unchanged,
			func(config *valkeyResourceModel) {
				config.Resources = storedBlockWithout(valkeySchema(), storedValkey().Resources, "resources", "cpu")
			},
			func(spec map[string]any) { delete(spec["resources"].(map[string]any), "cpu") },
		},
		"the configuration empties resources": {
			unchanged,
			func(config *valkeyResourceModel) {
				config.Resources = storedBlockWithout(valkeySchema(), storedValkey().Resources, "resources", "cpu", "memory")
			},
			func(spec map[string]any) { spec["resources"] = map[string]any{} },
		},
		"the configuration changes the values that have a default": {
			unchanged,
			func(config *valkeyResourceModel) {
				config.AuthEnabled, config.External = types.BoolValue(true), types.BoolValue(false)
				config.Version, config.Size, config.Replicas = types.StringValue("v8"), types.StringValue("30Gi"), types.Int64Value(1)
			},
			func(spec map[string]any) {
				spec["authEnabled"], spec["external"], spec["version"], spec["size"], spec["replicas"] = true, false, "v8", "30Gi", int64(1)
			},
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			ctx := context.Background()
			res := client.ValkeyResource()
			api := applicationClient(res, "cache", fullValkeySpec())
			h := newKindServer(t, "cozystack_valkey", valkeySchema(), api,
				newAppResource[valkeyResourceModel, *valkeyResourceModel](res, "valkey", valkeySchema))

			prior := storedValkey()
			private := recordedConfiguration(t, valkeySchema(), prior)
			config := withoutValkeySpecValues(prior)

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

			got, err := api.Get(ctx, res, "tenant-root", "cache")
			if err != nil {
				t.Fatal(err)
			}

			want := fullValkeySpec()
			tt.want(want)

			if !reflect.DeepEqual(got.Spec, want) {
				t.Errorf("spec after update = %v, want %v", got.Spec, want)
			}
		})
	}
}

func TestValkeyStorageClassReplaces(t *testing.T) {
	t.Parallel()

	for name, tt := range map[string]struct {
		configured types.String
		replaces   bool
	}{
		"another class": {types.StringValue("local"), true},
		"empty":         {types.StringValue(""), true},
		"the same":      {types.StringValue("replicated"), false},
		"left out":      {types.StringNull(), false},
	} {
		prior := storedValkey()
		config := withoutValkeySpecValues(prior)
		config.StorageClass = tt.configured

		if _, replace := planUpdateReplacing(t, "cozystack_valkey", valkeySchema(), prior, config); (len(replace) > 0) != tt.replaces {
			t.Errorf("%s: replacement planned for %v, want %v", name, replace, tt.replaces)
		}
	}
}
