package provider

import (
	"context"
	"reflect"
	"testing"

	"github.com/cozystack/cozystack/api/apps/v1alpha1/foundationdb"
	"github.com/cozystack/terraform-provider-cozystack/internal/client"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/path"
	rschema "github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
)

func foundationdbBlock(values map[string]attr.Value, names ...string) types.Object {
	return schemaBlock(foundationdbSchema(), values, names...)
}

func fullFoundationDBModel() foundationdbModel {
	str, number := types.StringValue, types.Int64Value

	return foundationdbModel{
		Name:            str("fdb"),
		Namespace:       str("tenant-root"),
		SchedulingClass: str("gpu-west"),
		foundationdbSpec: foundationdbSpec{
			AutomaticReplacements: types.BoolValue(false),
			Backup: foundationdbBlock(map[string]attr.Value{
				"enabled":          types.BoolValue(true),
				"retention_policy": str("14d"),
				"s3": foundationdbBlock(map[string]attr.Value{
					"bucket":   str("fdb-backups"),
					"endpoint": str("https://s3.example.com"),
					"region":   str("eu-west-1"),
					"credentials": foundationdbBlock(map[string]attr.Value{
						"access_key_id": str("key"), "secret_access_key": str("secret"),
					}, "backup", "s3", "credentials"),
				}, "backup", "s3"),
			}, "backup"),
			Cluster: foundationdbBlock(map[string]attr.Value{
				"fault_domain": foundationdbBlock(map[string]attr.Value{
					"key": str("topology.kubernetes.io/zone"), "value_from": str("spec.zone"),
				}, "cluster", "fault_domain"),
				"process_counts": foundationdbBlock(map[string]attr.Value{
					"cluster_controller": number(2), "stateless": number(4), "storage": number(5),
				}, "cluster", "process_counts"),
				"redundancy_mode": str("triple"),
				"storage_engine":  str("ssd-redwood-1"),
			}, "cluster"),
			CustomParameters: types.ListValueMust(types.StringType, []attr.Value{str("knob_a=1"), str("knob_b=2")}),
			ImageType:        str("unified"),
			Monitoring:       foundationdbBlock(map[string]attr.Value{"enabled": types.BoolValue(false)}, "monitoring"),
			Resources:        foundationdbBlock(map[string]attr.Value{"cpu": str("500m"), "memory": str("512Mi")}, "resources"),
			ResourcesPreset:  str("c1.medium"),
			SecurityContext:  foundationdbBlock(map[string]attr.Value{"run_as_group": number(1000), "run_as_user": number(1001)}, "security_context"),
			Storage:          foundationdbBlock(map[string]attr.Value{"size": str("32Gi"), "storage_class": str("local")}, "storage"),
			Version:          str("v7.4"),
		},
	}
}

func fullFoundationDBSpec() map[string]any {
	return map[string]any{
		"automaticReplacements": false,
		"backup": map[string]any{
			"enabled": true, "retentionPolicy": "14d",
			"s3": map[string]any{
				"bucket": "fdb-backups", "endpoint": "https://s3.example.com", "region": "eu-west-1",
				"credentials": map[string]any{"accessKeyId": "key", "secretAccessKey": "secret"},
			},
		},
		"cluster": map[string]any{
			"faultDomain":    map[string]any{"key": "topology.kubernetes.io/zone", "valueFrom": "spec.zone"},
			"processCounts":  map[string]any{"cluster_controller": int64(2), "stateless": int64(4), "storage": int64(5)},
			"redundancyMode": "triple", "storageEngine": "ssd-redwood-1",
		},
		"customParameters": []any{"knob_a=1", "knob_b=2"},
		"imageType":        "unified",
		"monitoring":       map[string]any{"enabled": false},
		"resources":        map[string]any{"cpu": "500m", "memory": "512Mi"},
		"resourcesPreset":  "c1.medium",
		"securityContext":  map[string]any{"runAsGroup": int64(1000), "runAsUser": int64(1001)},
		"storage":          map[string]any{"size": "32Gi", "storageClass": "local"},
		"version":          "v7.4",
		"schedulingClass":  "gpu-west",
	}
}

func TestFoundationDBExpand(t *testing.T) {
	t.Parallel()

	model := fullFoundationDBModel()

	got, diags := model.expand(context.Background())
	if diags.HasError() {
		t.Fatalf("expand diagnostics: %v", diags)
	}

	if want := fullFoundationDBSpec(); !reflect.DeepEqual(got.Spec, want) {
		t.Errorf("spec = %#v, want %#v", got.Spec, want)
	}
}

func TestFoundationDBFlatten_RoundTrip(t *testing.T) {
	t.Parallel()

	var model foundationdbModel

	app := &client.Application{Name: "fdb", Namespace: "tenant-root", Spec: fullFoundationDBSpec()}
	if diags := model.flatten(app); diags.HasError() {
		t.Fatalf("flatten diagnostics: %v", diags)
	}

	want := fullFoundationDBModel()
	if !reflect.DeepEqual(model.foundationdbSpec, want.foundationdbSpec) || !model.SchedulingClass.Equal(want.SchedulingClass) {
		t.Errorf("model = %v, want %v", model, want)
	}
}

func TestFoundationDBFlattenReportsAValueOfAnotherType(t *testing.T) {
	t.Parallel()

	var model foundationdbModel

	if diags := model.flatten(&client.Application{Spec: map[string]any{"cluster": "two"}}); !diags.HasError() {
		t.Error("no error for a cluster that is not an object")
	}
}

func TestFoundationDBExpandKeysMatchConfigSpec(t *testing.T) {
	t.Parallel()

	model := fullFoundationDBModel()

	got, diags := model.expand(context.Background())
	if diags.HasError() {
		t.Fatalf("expand diagnostics: %v", diags)
	}

	assertManagedKeys(t, got.Spec, client.FoundationDBResource())
	assertSpecCoverage(t, got.Spec, foundationdb.ConfigSpec{})
}

func TestFoundationDBModelFitsBothSchemas(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	model := fullFoundationDBModel()

	dataSource := foundationdbDataSourceSchema()
	dataSourceState := tfsdk.State{Schema: dataSource, Raw: tftypes.NewValue(dataSource.Type().TerraformType(ctx), nil)}

	if diags := dataSourceState.Set(ctx, &model); diags.HasError() {
		t.Fatalf("data source state.Set: %v", diags)
	}

	resource := foundationdbSchema()
	resourceState := tfsdk.State{Schema: resource, Raw: tftypes.NewValue(resource.Type().TerraformType(ctx), nil)}

	if diags := resourceState.Set(ctx, &foundationdbResourceModel{foundationdbModel: model}); diags.HasError() {
		t.Fatalf("resource state.Set: %v", diags)
	}
}

func storedFoundationDB() *foundationdbResourceModel {
	prior := &foundationdbResourceModel{
		foundationdbModel: fullFoundationDBModel(),
		WaitForReady:      types.BoolValue(false),
		WaitTimeout:       types.StringValue("10m"),
	}
	prior.ID = types.StringValue("tenant-root/fdb")
	prior.Ready = types.BoolValue(true)
	prior.ChartVersion = types.StringValue("1.0.0")
	prior.UID = types.StringValue("uid-1")

	return prior
}

func withoutFoundationDBSpec(model *foundationdbResourceModel) {
	withoutComputedValues(foundationdbSchema(), &model.foundationdbSpec)
	withTypedNullsIn(context.Background(), foundationdbSchema(), &model.foundationdbModel)
}

// withoutFoundationDBSpecValues is the stored object's configuration after every
// computed generated spec attribute is removed from it.
func withoutFoundationDBSpecValues(prior *foundationdbResourceModel) *foundationdbResourceModel {
	config := *prior
	config.ID, config.UID, config.ChartVersion = types.StringNull(), types.StringNull(), types.StringNull()
	config.Ready = types.BoolNull()
	withoutFoundationDBSpec(&config)

	return &config
}

func TestFoundationDBRemovedValuesPlanNoChange(t *testing.T) {
	t.Parallel()

	prior := storedFoundationDB()

	plan, replace := planUpdateReplacing(t, "cozystack_foundationdb", foundationdbSchema(), prior, withoutFoundationDBSpecValues(prior))
	if want := modelRaw(context.Background(), t, foundationdbSchema(), prior); !plan.Raw.Equal(want) {
		t.Errorf("planned %v, want the stored object %v", plan.Raw, want)
	}

	if len(replace) > 0 {
		t.Errorf("replacement planned for %v", replace)
	}
}

func TestFoundationDBUpdateWritesTheLiveSpec(t *testing.T) {
	t.Parallel()

	unchanged := func(*foundationdbResourceModel) {}

	for name, tt := range map[string]struct {
		prior, config func(*foundationdbResourceModel)
		want          func(spec map[string]any)
	}{
		"the configuration leaves everything out": {
			unchanged,
			func(config *foundationdbResourceModel) { config.WaitTimeout = types.StringValue("20m") },
			func(map[string]any) {},
		},
		"state lacks the spec": {
			withoutFoundationDBSpec,
			func(config *foundationdbResourceModel) { config.WaitTimeout = types.StringValue("20m") },
			func(map[string]any) {},
		},
		"state lacks the blocks, the configuration sets one nested value": {
			func(prior *foundationdbResourceModel) {
				prior.Cluster = types.ObjectNull(prior.Cluster.AttributeTypes(context.Background()))
				prior.Backup = types.ObjectNull(prior.Backup.AttributeTypes(context.Background()))
			},
			func(config *foundationdbResourceModel) {
				config.Cluster = foundationdbBlock(map[string]attr.Value{
					"process_counts": foundationdbBlock(map[string]attr.Value{"storage": types.Int64Value(7)}, "cluster", "process_counts"),
				}, "cluster")
			},
			func(spec map[string]any) {
				spec["cluster"].(map[string]any)["processCounts"].(map[string]any)["storage"] = int64(7)
			},
		},
		"the configuration sets one value of a nested block": {
			unchanged,
			func(config *foundationdbResourceModel) {
				config.Cluster = foundationdbBlock(map[string]attr.Value{
					"process_counts": foundationdbBlock(map[string]attr.Value{"storage": types.Int64Value(7)}, "cluster", "process_counts"),
				}, "cluster")
				config.Backup = foundationdbBlock(map[string]attr.Value{"enabled": types.BoolValue(false)}, "backup")
			},
			func(spec map[string]any) {
				spec["cluster"].(map[string]any)["processCounts"].(map[string]any)["storage"] = int64(7)
				spec["backup"].(map[string]any)["enabled"] = false
			},
		},
		"the configuration empties the blocks and the list": {
			unchanged,
			func(config *foundationdbResourceModel) {
				for block, name := range map[*types.Object]string{
					&config.Cluster: "cluster", &config.Backup: "backup", &config.Monitoring: "monitoring",
					&config.SecurityContext: "security_context", &config.Storage: "storage", &config.Resources: "resources",
				} {
					*block = foundationdbBlock(nil, name)
				}

				config.CustomParameters = types.ListValueMust(types.StringType, []attr.Value{})
			},
			func(spec map[string]any) {
				spec["resources"] = map[string]any{}
				spec["customParameters"] = []any{}
			},
		},
		"the configuration moves the version": {
			unchanged,
			func(config *foundationdbResourceModel) { config.Version = types.StringValue("v7.3") },
			func(spec map[string]any) {
				spec["version"] = "v7.3"
				delete(spec["cluster"].(map[string]any), "version")
			},
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			ctx := context.Background()
			res := client.FoundationDBResource()

			live := fullFoundationDBSpec()
			live["cluster"].(map[string]any)["version"] = "7.4.1"

			api := applicationClient(res, "fdb", live)
			h := newKindServer(t, "cozystack_foundationdb", foundationdbSchema(), api,
				newAppResource[foundationdbResourceModel, *foundationdbResourceModel](res, "foundationdb", foundationdbSchema))

			prior := storedFoundationDB()
			private := recordedConfiguration(t, foundationdbSchema(), prior)
			config := withoutFoundationDBSpecValues(prior)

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

			got, err := api.Get(ctx, res, "tenant-root", "fdb")
			if err != nil {
				t.Fatal(err)
			}

			want := fullFoundationDBSpec()
			want["cluster"].(map[string]any)["version"] = "7.4.1"
			tt.want(want)

			if !reflect.DeepEqual(got.Spec, want) {
				t.Errorf("spec after update = %v, want %v", got.Spec, want)
			}
		})
	}
}

func TestFoundationDBStorageClassReplaces(t *testing.T) {
	t.Parallel()

	for name, tt := range map[string]struct {
		configured types.String
		replaces   bool
	}{
		"another class":           {types.StringValue("replicated"), true},
		"empty":                   {types.StringValue(""), true},
		"the same":                {types.StringValue("local"), false},
		"left out of the storage": {types.StringNull(), false},
	} {
		prior := storedFoundationDB()
		config := withoutFoundationDBSpecValues(prior)
		config.Storage = foundationdbBlock(map[string]attr.Value{
			"size": types.StringValue("64Gi"), "storage_class": tt.configured,
		}, "storage")

		if _, replace := planUpdateReplacing(t, "cozystack_foundationdb", foundationdbSchema(), prior, config); (len(replace) > 0) != tt.replaces {
			t.Errorf("%s: replacement planned for %v, want %v", name, replace, tt.replaces)
		}
	}
}

func TestFoundationDBVersionValidator(t *testing.T) {
	t.Parallel()

	ctx := context.Background()

	attribute, ok := foundationdbSchema().Attributes[attrVersion].(rschema.StringAttribute)
	if !ok {
		t.Fatalf("version is not a string attribute")
	}

	for value, wantError := range map[string]bool{"v7.4": false, "v7.3": false, "7.4": true, "v7.1": true} {
		failed := false

		for _, check := range attribute.Validators {
			response := &validator.StringResponse{}
			check.ValidateString(ctx, validator.StringRequest{
				Path:        path.Root(attrVersion),
				ConfigValue: types.StringValue(value),
			}, response)

			if response.Diagnostics.HasError() {
				failed = true
			}
		}

		if failed != wantError {
			t.Errorf("version %q rejected = %v, want %v", value, failed, wantError)
		}
	}
}
