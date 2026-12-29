package provider

import (
	"context"
	"encoding/json"
	"reflect"
	"slices"
	"testing"

	"github.com/cozystack/cozystack/api/apps/v1alpha1/qdrant"
	"github.com/cozystack/terraform-provider-cozystack/internal/client"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
)

func qdrantBlock(name string, values map[string]attr.Value) types.Object {
	return schemaBlock(qdrantSchema(), values, name)
}

func fullQdrantModel() qdrantModel {
	str := types.StringValue

	return qdrantModel{
		Name:            str("vectors"),
		Namespace:       str("tenant-root"),
		SchedulingClass: str("gpu-west"),
		qdrantSpec: qdrantSpec{
			Replicas:        types.Int64Value(3),
			Size:            str("20Gi"),
			StorageClass:    str("replicated"),
			External:        types.BoolValue(true),
			ResourcesPreset: str("t1.medium"),
			Resources:       qdrantBlock("resources", map[string]attr.Value{"cpu": str("500m"), "memory": str("512Mi")}),
			TLS:             qdrantBlock("tls", map[string]attr.Value{"enabled": types.BoolValue(false)}),
		},
	}
}

func fullQdrantSpec() map[string]any {
	return map[string]any{
		"replicas":        int64(3),
		"size":            "20Gi",
		"storageClass":    "replicated",
		"external":        true,
		"resourcesPreset": "t1.medium",
		"resources":       map[string]any{"cpu": "500m", "memory": "512Mi"},
		"tls":             map[string]any{"enabled": false},
		"schedulingClass": "gpu-west",
	}
}

func TestQdrantExpand(t *testing.T) {
	t.Parallel()

	model := fullQdrantModel()

	got, diags := model.expand(context.Background())
	if diags.HasError() {
		t.Fatalf("expand diagnostics: %v", diags)
	}

	if want := fullQdrantSpec(); !reflect.DeepEqual(got.Spec, want) {
		t.Errorf("spec = %#v, want %#v", got.Spec, want)
	}
}

func TestQdrantFlatten_RoundTrip(t *testing.T) {
	t.Parallel()

	var model qdrantModel

	app := &client.Application{Name: "vectors", Namespace: "tenant-root", Spec: fullQdrantSpec()}
	if diags := model.flatten(app); diags.HasError() {
		t.Fatalf("flatten diagnostics: %v", diags)
	}

	want := fullQdrantModel()
	if !reflect.DeepEqual(model.qdrantSpec, want.qdrantSpec) || !model.SchedulingClass.Equal(want.SchedulingClass) {
		t.Errorf("model = %v, want %v", model, want)
	}
}

func TestQdrantFlattenReportsAValueOfAnotherType(t *testing.T) {
	t.Parallel()

	var model qdrantModel

	if diags := model.flatten(&client.Application{Spec: map[string]any{"replicas": "two"}}); !diags.HasError() {
		t.Error("no error for replicas that are not a number")
	}
}

func TestQdrantExpandKeysMatchConfigSpec(t *testing.T) {
	t.Parallel()

	model := fullQdrantModel()

	got, diags := model.expand(context.Background())
	if diags.HasError() {
		t.Fatalf("expand diagnostics: %v", diags)
	}

	assertManagedKeys(t, got.Spec, client.QdrantResource())
	assertSpecCoverage(t, got.Spec, qdrant.ConfigSpec{})
}

func TestQdrantModelFitsBothSchemas(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	model := fullQdrantModel()

	dataSource := qdrantDataSourceSchema()
	dataSourceState := tfsdk.State{Schema: dataSource, Raw: tftypes.NewValue(dataSource.Type().TerraformType(ctx), nil)}

	if diags := dataSourceState.Set(ctx, &model); diags.HasError() {
		t.Fatalf("data source state.Set: %v", diags)
	}

	resource := qdrantSchema()
	resourceState := tfsdk.State{Schema: resource, Raw: tftypes.NewValue(resource.Type().TerraformType(ctx), nil)}

	if diags := resourceState.Set(ctx, &qdrantResourceModel{qdrantModel: model}); diags.HasError() {
		t.Fatalf("resource state.Set: %v", diags)
	}
}

func storedQdrant() *qdrantResourceModel {
	prior := &qdrantResourceModel{
		qdrantModel:  fullQdrantModel(),
		WaitForReady: types.BoolValue(false),
		WaitTimeout:  types.StringValue("10m"),
	}
	prior.ID = types.StringValue("tenant-root/vectors")
	prior.Ready = types.BoolValue(true)
	prior.ChartVersion = types.StringValue("1.0.0")
	prior.UID = types.StringValue("uid-1")

	return prior
}

func withoutQdrantSpec(model *qdrantResourceModel) {
	withoutComputedValues(qdrantSchema(), &model.qdrantSpec)
	withTypedNullsIn(context.Background(), qdrantSchema(), &model.qdrantModel)
}

// withoutQdrantSpecValues is the stored object's configuration after every
// computed generated spec attribute is removed from it.
func withoutQdrantSpecValues(prior *qdrantResourceModel) *qdrantResourceModel {
	config := *prior
	config.ID, config.UID, config.ChartVersion = types.StringNull(), types.StringNull(), types.StringNull()
	config.Ready = types.BoolNull()
	withoutQdrantSpec(&config)

	return &config
}

func TestQdrantRemovedValuesPlanNoChange(t *testing.T) {
	t.Parallel()

	prior := storedQdrant()

	plan, replace := planUpdateReplacing(t, "cozystack_qdrant", qdrantSchema(), prior, withoutQdrantSpecValues(prior))
	if want := modelRaw(context.Background(), t, qdrantSchema(), prior); !plan.Raw.Equal(want) {
		t.Errorf("planned %v, want the stored object %v", plan.Raw, want)
	}

	if len(replace) > 0 {
		t.Errorf("replacement planned for %v", replace)
	}
}

func TestQdrantUpdateWritesTheLiveSpec(t *testing.T) {
	t.Parallel()

	unchanged := func(*qdrantResourceModel) {}
	otherChange := func(config *qdrantResourceModel) { config.WaitTimeout = types.StringValue("20m") }
	for name, tt := range map[string]struct {
		prior, config func(*qdrantResourceModel)
		want          func(spec map[string]any)
	}{
		"the configuration leaves everything out":     {unchanged, otherChange, func(map[string]any) {}},
		"state lacks the spec, the configuration too": {withoutQdrantSpec, otherChange, func(map[string]any) {}},
		"the configuration drops cpu from resources": {
			unchanged,
			func(config *qdrantResourceModel) {
				config.Resources = storedBlockWithout(qdrantSchema(), storedQdrant().Resources, "resources", "cpu")
			},
			func(spec map[string]any) { delete(spec["resources"].(map[string]any), "cpu") },
		},
		"the configuration empties resources and tls": {
			unchanged,
			func(config *qdrantResourceModel) {
				config.Resources = storedBlockWithout(qdrantSchema(), storedQdrant().Resources, "resources", "cpu", "memory")
				config.TLS = storedBlockWithout(qdrantSchema(), storedQdrant().TLS, "tls", "enabled")
			},
			func(spec map[string]any) {
				delete(spec["resources"].(map[string]any), "cpu")
				delete(spec["resources"].(map[string]any), "memory")
				delete(spec["tls"].(map[string]any), "enabled")
			},
		},
		"the configuration turns TLS on": {
			unchanged,
			func(config *qdrantResourceModel) {
				config.TLS = qdrantBlock("tls", map[string]attr.Value{"enabled": types.BoolValue(true)})
			},
			func(spec map[string]any) { spec["tls"].(map[string]any)["enabled"] = true },
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			ctx := context.Background()
			res := client.QdrantResource()
			api := applicationClient(res, "vectors", fullQdrantSpec())
			h := newKindServer(t, "cozystack_qdrant", qdrantSchema(), api,
				newAppResource[qdrantResourceModel, *qdrantResourceModel](res, "qdrant", qdrantSchema))

			prior := storedQdrant()
			private := recordedConfiguration(t, qdrantSchema(), prior)
			config := withoutQdrantSpecValues(prior)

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

			got, err := api.Get(ctx, res, "tenant-root", "vectors")
			if err != nil {
				t.Fatal(err)
			}

			want := fullQdrantSpec()
			tt.want(want)

			if !reflect.DeepEqual(got.Spec, want) {
				t.Errorf("spec after update = %v, want %v", got.Spec, want)
			}
		})
	}
}

func TestQdrantStorageClassReplaces(t *testing.T) {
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
		prior := storedQdrant()
		config := withoutQdrantSpecValues(prior)
		config.StorageClass = tt.configured

		if _, replace := planUpdateReplacing(t, "cozystack_qdrant", qdrantSchema(), prior, config); (len(replace) > 0) != tt.replaces {
			t.Errorf("%s: replacement planned for %v, want %v", name, replace, tt.replaces)
		}
	}
}

// A setting the provider did not record stays, because it can have been set
// outside Terraform or by a release that recorded nothing.
func TestQdrantUnrecordedTLSIsKept(t *testing.T) {
	t.Parallel()

	prior := storedQdrant()
	config := withoutQdrantSpecValues(prior)
	config.TLS = storedBlockWithout(qdrantSchema(), prior.TLS, "tls", "enabled")

	plan := planUpdate(t, "cozystack_qdrant", qdrantSchema(), prior, config)
	if want := modelRaw(context.Background(), t, qdrantSchema(), prior); !plan.Raw.Equal(want) {
		t.Errorf("planned %v, want the stored object %v", plan.Raw, want)
	}
}

// Clearing a value is an update that only a plan modifier makes, so the
// framework itself leaves the server-set attributes known.
func TestQdrantClearedTLSPlansServerAttributesUnknown(t *testing.T) {
	t.Parallel()

	prior := storedQdrant()
	config := withoutQdrantSpecValues(prior)
	config.TLS = storedBlockWithout(qdrantSchema(), prior.TLS, "tls", "enabled")

	plan, _ := planUpdateWithPrivate(t, "cozystack_qdrant", qdrantSchema(), prior, config,
		recordedConfiguration(t, qdrantSchema(), prior))

	var planned qdrantResourceModel
	if diags := plan.Get(context.Background(), &planned); diags.HasError() {
		t.Fatalf("plan.Get: %v", diags)
	}

	if got := planned.TLS.Attributes()["enabled"]; !got.IsUnknown() {
		t.Errorf("planned tls.enabled = %v, want unknown", got)
	}

	if !planned.Ready.IsUnknown() || !planned.ChartVersion.IsUnknown() {
		t.Errorf("planned ready %v and chart_version %v, want both unknown", planned.Ready, planned.ChartVersion)
	}
}

// Create and Update both record the values the configuration sets, so a later
// plan can tell them from ones set outside Terraform.
func TestQdrantRecordsTheConfiguredValues(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	res := client.QdrantResource()
	h := newKindServer(t, "cozystack_qdrant", qdrantSchema(), applicationClient(res, "other", map[string]any{}),
		newAppResource[qdrantResourceModel, *qdrantResourceModel](res, "qdrant", qdrantSchema))

	first := withoutQdrantSpecValues(storedQdrant())
	first.TLS = storedQdrant().TLS
	second := withoutQdrantSpecValues(storedQdrant())
	second.Resources = qdrantBlock("resources", map[string]attr.Value{"cpu": types.StringValue("1")})

	state := tftypes.NewValue(h.objectType, nil)

	var private []byte

	for _, step := range []struct {
		name   string
		config *qdrantResourceModel
		set    string
		unset  string
	}{
		{"create", first, "tls.enabled", "resources.cpu"},
		{"update", second, "resources.cpu", "tls.enabled"},
	} {
		config := modelRaw(ctx, t, h.schema, step.config)
		applied, next := h.apply(state, config, h.plan("plan "+step.name, state, config, private))
		h.failOn("apply "+step.name, applied.Diagnostics)

		state, private = next, applied.Private

		var (
			entries  map[string][]byte
			recorded []string
		)

		if err := json.Unmarshal(private, &entries); err != nil {
			t.Fatal(err)
		}

		if err := json.Unmarshal(entries[configuredPathsKey], &recorded); err != nil {
			t.Fatal(err)
		}

		if !slices.Contains(recorded, step.set) || slices.Contains(recorded, step.unset) {
			t.Errorf("%s recorded %v, want %s in it and %s not", step.name, recorded, step.set, step.unset)
		}
	}
}
