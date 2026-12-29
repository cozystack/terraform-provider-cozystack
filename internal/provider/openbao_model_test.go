package provider

import (
	"context"
	"reflect"
	"testing"

	"github.com/cozystack/cozystack/api/apps/v1alpha1/openbao"
	"github.com/cozystack/terraform-provider-cozystack/internal/client"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
)

func openbaoBlock(name string, values map[string]attr.Value) types.Object {
	return schemaBlock(openbaoSchema(), values, name)
}

func fullOpenbaoModel() openbaoModel {
	str := types.StringValue

	return openbaoModel{
		Name:            str("vault"),
		Namespace:       str("tenant-root"),
		SchedulingClass: str("gpu-west"),
		openbaoSpec: openbaoSpec{
			Replicas:        types.Int64Value(3),
			Size:            str("20Gi"),
			StorageClass:    str("replicated"),
			External:        types.BoolValue(true),
			UI:              types.BoolValue(false),
			ResourcesPreset: str("t1.medium"),
			Resources:       openbaoBlock("resources", map[string]attr.Value{"cpu": str("500m"), "memory": str("512Mi")}),
			Seal: openbaoBlock("seal", map[string]attr.Value{
				"type": str("static"), "secret_name": str("seal-2"), "key_id": str("k2"),
				"previous_secret_name": str("seal-1"), "previous_key_id": str("k1"),
				"allow_migration": types.BoolValue(true),
			}),
		},
	}
}

func fullOpenbaoSpec() map[string]any {
	return map[string]any{
		"replicas":        int64(3),
		"size":            "20Gi",
		"storageClass":    "replicated",
		"external":        true,
		"ui":              false,
		"resourcesPreset": "t1.medium",
		"resources":       map[string]any{"cpu": "500m", "memory": "512Mi"},
		"seal": map[string]any{
			"type": "static", "secretName": "seal-2", "keyId": "k2",
			"previousSecretName": "seal-1", "previousKeyId": "k1", "allowMigration": true,
		},
		"schedulingClass": "gpu-west",
	}
}

func TestOpenbaoExpand(t *testing.T) {
	t.Parallel()

	model := fullOpenbaoModel()

	got, diags := model.expand(context.Background())
	if diags.HasError() {
		t.Fatalf("expand diagnostics: %v", diags)
	}

	if want := fullOpenbaoSpec(); !reflect.DeepEqual(got.Spec, want) {
		t.Errorf("spec = %#v, want %#v", got.Spec, want)
	}
}

func TestOpenbaoFlatten_RoundTrip(t *testing.T) {
	t.Parallel()

	var model openbaoModel

	app := &client.Application{Name: "vault", Namespace: "tenant-root", Spec: fullOpenbaoSpec()}
	if diags := model.flatten(app); diags.HasError() {
		t.Fatalf("flatten diagnostics: %v", diags)
	}

	want := fullOpenbaoModel()
	if !reflect.DeepEqual(model.openbaoSpec, want.openbaoSpec) || !model.SchedulingClass.Equal(want.SchedulingClass) {
		t.Errorf("model = %v, want %v", model, want)
	}
}

func TestOpenbaoFlattenReportsAValueOfAnotherType(t *testing.T) {
	t.Parallel()

	var model openbaoModel

	if diags := model.flatten(&client.Application{Spec: map[string]any{"replicas": "two"}}); !diags.HasError() {
		t.Error("no error for replicas that are not a number")
	}
}

func TestOpenbaoExpandKeysMatchConfigSpec(t *testing.T) {
	t.Parallel()

	model := fullOpenbaoModel()

	got, diags := model.expand(context.Background())
	if diags.HasError() {
		t.Fatalf("expand diagnostics: %v", diags)
	}

	assertManagedKeys(t, got.Spec, client.OpenBaoResource())
	assertSpecCoverage(t, got.Spec, openbao.ConfigSpec{})
}

func TestOpenbaoModelFitsBothSchemas(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	model := fullOpenbaoModel()

	dataSource := openbaoDataSourceSchema()
	dataSourceState := tfsdk.State{Schema: dataSource, Raw: tftypes.NewValue(dataSource.Type().TerraformType(ctx), nil)}

	if diags := dataSourceState.Set(ctx, &model); diags.HasError() {
		t.Fatalf("data source state.Set: %v", diags)
	}

	resource := openbaoSchema()
	resourceState := tfsdk.State{Schema: resource, Raw: tftypes.NewValue(resource.Type().TerraformType(ctx), nil)}

	if diags := resourceState.Set(ctx, &openbaoResourceModel{openbaoModel: model}); diags.HasError() {
		t.Fatalf("resource state.Set: %v", diags)
	}
}

func storedOpenbao() *openbaoResourceModel {
	prior := &openbaoResourceModel{
		openbaoModel: fullOpenbaoModel(),
		WaitForReady: types.BoolValue(false),
		WaitTimeout:  types.StringValue("10m"),
	}
	prior.ID = types.StringValue("tenant-root/vault")
	prior.Ready = types.BoolValue(true)
	prior.ChartVersion = types.StringValue("1.0.0")
	prior.UID = types.StringValue("uid-1")

	return prior
}

func withoutOpenbaoSpec(model *openbaoResourceModel) {
	withoutComputedValues(openbaoSchema(), &model.openbaoSpec)
	withTypedNullsIn(context.Background(), openbaoSchema(), &model.openbaoModel)
}

// withoutOpenbaoSpecValues is the stored object's configuration after every
// computed generated spec attribute is removed from it.
func withoutOpenbaoSpecValues(prior *openbaoResourceModel) *openbaoResourceModel {
	config := *prior
	config.ID, config.UID, config.ChartVersion = types.StringNull(), types.StringNull(), types.StringNull()
	config.Ready = types.BoolNull()
	withoutOpenbaoSpec(&config)

	return &config
}

func TestOpenbaoRemovedValuesPlanNoChange(t *testing.T) {
	t.Parallel()

	prior := storedOpenbao()

	plan, replace := planUpdateReplacing(t, "cozystack_openbao", openbaoSchema(), prior, withoutOpenbaoSpecValues(prior))
	if want := modelRaw(context.Background(), t, openbaoSchema(), prior); !plan.Raw.Equal(want) {
		t.Errorf("planned %v, want the stored object %v", plan.Raw, want)
	}

	if len(replace) > 0 {
		t.Errorf("replacement planned for %v", replace)
	}
}

func TestOpenbaoUpdateWritesTheLiveSpec(t *testing.T) {
	t.Parallel()

	unchanged := func(*openbaoResourceModel) {}
	otherChange := func(config *openbaoResourceModel) { config.WaitTimeout = types.StringValue("20m") }
	seal := func(left ...string) func(*openbaoResourceModel) {
		return func(config *openbaoResourceModel) {
			config.Seal = storedBlockWithout(openbaoSchema(), storedOpenbao().Seal, "seal", left...)
		}
	}

	for name, tt := range map[string]struct {
		prior, config func(*openbaoResourceModel)
		want          func(spec map[string]any)
	}{
		"the configuration leaves everything out":     {unchanged, otherChange, func(map[string]any) {}},
		"state lacks the spec, the configuration too": {withoutOpenbaoSpec, otherChange, func(map[string]any) {}},
		"the configuration drops cpu from resources": {
			unchanged,
			func(config *openbaoResourceModel) {
				config.Resources = storedBlockWithout(openbaoSchema(), storedOpenbao().Resources, "resources", "cpu")
			},
			func(spec map[string]any) { delete(spec["resources"].(map[string]any), "cpu") },
		},
		"the configuration drops the migration acknowledgement": {
			unchanged,
			seal("allow_migration"),
			func(spec map[string]any) { delete(spec["seal"].(map[string]any), "allowMigration") },
		},
		"the configuration drops the keys and changes something else": {
			unchanged,
			func(config *openbaoResourceModel) {
				seal("type", "secret_name", "key_id", "previous_secret_name", "previous_key_id")(config)
				otherChange(config)
			},
			func(map[string]any) {},
		},
		"the configuration empties the previous pair": {
			unchanged,
			func(config *openbaoResourceModel) {
				config.Seal = openbaoBlock("seal", map[string]attr.Value{
					"previous_secret_name": types.StringValue(""), "previous_key_id": types.StringValue(""),
					"allow_migration": types.BoolValue(false),
				})
			},
			func(spec map[string]any) {
				for key, value := range map[string]any{"previousSecretName": "", "previousKeyId": "", "allowMigration": false} {
					spec["seal"].(map[string]any)[key] = value
				}
			},
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			ctx := context.Background()
			res := client.OpenBaoResource()
			api := applicationClient(res, "vault", fullOpenbaoSpec())
			h := newKindServer(t, "cozystack_openbao", openbaoSchema(), api,
				newAppResource[openbaoResourceModel, *openbaoResourceModel](res, "openbao", openbaoSchema))

			prior := storedOpenbao()
			private := recordedConfiguration(t, openbaoSchema(), prior)
			config := withoutOpenbaoSpecValues(prior)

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

			got, err := api.Get(ctx, res, "tenant-root", "vault")
			if err != nil {
				t.Fatal(err)
			}

			want := fullOpenbaoSpec()
			tt.want(want)

			if !reflect.DeepEqual(got.Spec, want) {
				t.Errorf("spec after update = %v, want %v", got.Spec, want)
			}
		})
	}
}

func TestOpenbaoStorageClassReplaces(t *testing.T) {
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
		prior := storedOpenbao()
		config := withoutOpenbaoSpecValues(prior)
		config.StorageClass = tt.configured

		if _, replace := planUpdateReplacing(t, "cozystack_openbao", openbaoSchema(), prior, config); (len(replace) > 0) != tt.replaces {
			t.Errorf("%s: replacement planned for %v, want %v", name, replace, tt.replaces)
		}
	}
}

// An acknowledgement the provider did not record stays, because it can have
// been set outside Terraform for a migration that still runs.
func TestOpenbaoUnrecordedMigrationAcknowledgementIsKept(t *testing.T) {
	t.Parallel()

	prior := storedOpenbao()
	config := withoutOpenbaoSpecValues(prior)
	config.Seal = storedBlockWithout(openbaoSchema(), prior.Seal, "seal", "allow_migration")

	plan := planUpdate(t, "cozystack_openbao", openbaoSchema(), prior, config)
	if want := modelRaw(context.Background(), t, openbaoSchema(), prior); !plan.Raw.Equal(want) {
		t.Errorf("planned %v, want the stored object %v", plan.Raw, want)
	}
}
