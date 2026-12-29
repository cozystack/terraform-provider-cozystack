package provider

import (
	"context"
	"encoding/json"
	"reflect"
	"strings"
	"testing"

	"github.com/cozystack/cozystack/api/apps/v1alpha1/nats"
	"github.com/cozystack/terraform-provider-cozystack/internal/client"
	"github.com/hashicorp/terraform-plugin-framework-jsontypes/jsontypes"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tfprotov6"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
)

func fullNatsUsers() map[string]map[string]attr.Value {
	return map[string]map[string]attr.Value{
		"alice": {"password": types.StringValue("secret")},
		"bob":   {"password": types.StringValue("hunter2")},
	}
}

func natsUsers(entries map[string]map[string]attr.Value) types.Map {
	return schemaEntries(natsSchema(), "users", entries)
}

func natsBlock(name string, values map[string]attr.Value) types.Object {
	return schemaBlock(natsSchema(), values, name)
}

func fullNatsModel() natsModel {
	str := types.StringValue

	return natsModel{
		Name:            str("bus"),
		Namespace:       str("tenant-root"),
		SchedulingClass: str("gpu-west"),
		natsSpec: natsSpec{
			Replicas:        types.Int64Value(3),
			Resources:       natsBlock("resources", map[string]attr.Value{"cpu": str("500m"), "memory": str("512Mi")}),
			ResourcesPreset: str("t1.small"),
			StorageClass:    str("replicated"),
			External:        types.BoolValue(true),
			TLS:             natsBlock("tls", map[string]attr.Value{"enabled": types.BoolValue(false)}),
			Jetstream:       natsBlock("jetstream", map[string]attr.Value{"enabled": types.BoolValue(false), "size": str("20Gi")}),
			Config: natsBlock("config", map[string]attr.Value{
				"merge":    sensitiveJSON{jsontypes.NewNormalizedValue(`{"max_payload":2097152,"tags":["a","b"]}`)},
				"resolver": jsontypes.NewNormalizedValue(`{"enabled":true}`),
			}),
			Users: natsUsers(fullNatsUsers()),
		},
	}
}

func fullNatsSpec() map[string]any {
	return map[string]any{
		"replicas":        int64(3),
		"resources":       map[string]any{"cpu": "500m", "memory": "512Mi"},
		"resourcesPreset": "t1.small",
		"storageClass":    "replicated",
		"external":        true,
		"tls":             map[string]any{"enabled": false},
		"jetstream":       map[string]any{"enabled": false, "size": "20Gi"},
		"config": map[string]any{
			"merge":    map[string]any{"max_payload": int64(2097152), "tags": []any{"a", "b"}},
			"resolver": map[string]any{"enabled": true},
		},
		"users": map[string]any{
			"alice": map[string]any{"password": "secret"},
			"bob":   map[string]any{"password": "hunter2"},
		},
		"schedulingClass": "gpu-west",
	}
}

func TestNatsExpand(t *testing.T) {
	t.Parallel()

	model := fullNatsModel()

	got, diags := model.expand(context.Background())
	if diags.HasError() {
		t.Fatalf("expand diagnostics: %v", diags)
	}

	if want := fullNatsSpec(); !reflect.DeepEqual(got.Spec, want) {
		t.Errorf("spec = %#v, want %#v", got.Spec, want)
	}
}

func TestNatsFlatten_RoundTrip(t *testing.T) {
	t.Parallel()

	var model natsModel

	app := &client.Application{Name: "bus", Namespace: "tenant-root", Spec: fullNatsSpec()}
	if diags := model.flatten(app); diags.HasError() {
		t.Fatalf("flatten diagnostics: %v", diags)
	}

	want := fullNatsModel()
	if !reflect.DeepEqual(model.natsSpec, want.natsSpec) || !model.SchedulingClass.Equal(want.SchedulingClass) {
		t.Errorf("model = %v, want %v", model, want)
	}
}

func TestNatsFlattenReportsAValueOfAnotherType(t *testing.T) {
	t.Parallel()

	var model natsModel

	if diags := model.flatten(&client.Application{Spec: map[string]any{"replicas": "two"}}); !diags.HasError() {
		t.Error("no error for replicas that are not a number")
	}
}

func TestNatsFlattenReadsEmptyCollections(t *testing.T) {
	t.Parallel()

	var model natsModel

	spec := emptyCollectionsSpec(natsSchema(), natsSpecKeys, &model.natsSpec)
	if diags := model.flatten(&client.Application{Spec: spec}); diags.HasError() {
		t.Fatalf("flatten diagnostics: %v", diags)
	}

	for name, field := range specFields(&model.natsSpec) {
		switch value := field.Interface().(type) {
		case types.List:
			if value.IsNull() || len(value.Elements()) != 0 {
				t.Errorf("%s = %v, want an empty list", name, value)
			}
		case types.Map:
			if value.IsNull() || len(value.Elements()) != 0 {
				t.Errorf("%s = %v, want an empty map", name, value)
			}
		case types.Object:
			if value.IsNull() {
				t.Errorf("%s is null, want an object of nulls", name)
			}
		}
	}
}

// A password the chart generates is not in the spec.
func TestNatsFlattenReadsAnAbsentPasswordAsNull(t *testing.T) {
	t.Parallel()

	var model natsModel

	spec := map[string]any{"users": map[string]any{"alice": map[string]any{}}}
	if diags := model.flatten(&client.Application{Spec: spec}); diags.HasError() {
		t.Fatalf("flatten diagnostics: %v", diags)
	}

	if want := natsUsers(map[string]map[string]attr.Value{"alice": nil}); !model.Users.Equal(want) {
		t.Errorf("users = %v, want %v", model.Users, want)
	}
}

// TestNatsExpandKeysMatchConfigSpec guards a user's keys too, because
// ConfigSpec checks only collection names.
func TestNatsExpandKeysMatchConfigSpec(t *testing.T) {
	t.Parallel()

	model := fullNatsModel()

	got, diags := model.expand(context.Background())
	if diags.HasError() {
		t.Fatalf("expand diagnostics: %v", diags)
	}

	assertManagedKeys(t, got.Spec, client.NATSResource())
	assertSpecCoverage(t, got.Spec, nats.ConfigSpec{})

	users, _ := got.Spec["users"].(map[string]any)
	alice, _ := users["alice"].(map[string]any)
	assertSpecCoverage(t, alice, nats.User{})
}

func TestNatsModelFitsBothSchemas(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	model := fullNatsModel()

	dataSource := natsDataSourceSchema()
	dataSourceState := tfsdk.State{Schema: dataSource, Raw: tftypes.NewValue(dataSource.Type().TerraformType(ctx), nil)}

	if diags := dataSourceState.Set(ctx, &model); diags.HasError() {
		t.Fatalf("data source state.Set: %v", diags)
	}

	resource := natsSchema()
	resourceState := tfsdk.State{Schema: resource, Raw: tftypes.NewValue(resource.Type().TerraformType(ctx), nil)}

	if diags := resourceState.Set(ctx, &natsResourceModel{natsModel: model}); diags.HasError() {
		t.Fatalf("resource state.Set: %v", diags)
	}
}

func storedNats() *natsResourceModel {
	prior := &natsResourceModel{
		natsModel:    fullNatsModel(),
		WaitForReady: types.BoolValue(false),
		WaitTimeout:  types.StringValue("10m"),
	}
	prior.ID = types.StringValue("tenant-root/bus")
	prior.Ready = types.BoolValue(true)
	prior.ChartVersion = types.StringValue("1.0.0")
	prior.UID = types.StringValue("uid-1")

	return prior
}

func withoutNatsSpec(model *natsResourceModel) {
	withoutComputedValues(natsSchema(), &model.natsSpec)
	withTypedNullsIn(context.Background(), natsSchema(), &model.natsModel)
}

// withoutNatsSpecValues is the stored object's configuration after every
// computed generated spec attribute is removed from it.
func withoutNatsSpecValues(prior *natsResourceModel) *natsResourceModel {
	config := *prior
	config.ID, config.UID, config.ChartVersion = types.StringNull(), types.StringNull(), types.StringNull()
	config.Ready = types.BoolNull()
	withoutNatsSpec(&config)

	return &config
}

func TestNatsRemovedValuesPlanNoChange(t *testing.T) {
	t.Parallel()

	prior := storedNats()
	config := withoutNatsSpecValues(prior)
	config.Users = prior.Users

	plan, replace := planUpdateReplacing(t, "cozystack_nats", natsSchema(), prior, config)
	if want := modelRaw(context.Background(), t, natsSchema(), prior); !plan.Raw.Equal(want) {
		t.Errorf("planned %v, want the stored object %v", plan.Raw, want)
	}

	if len(replace) > 0 {
		t.Errorf("replacement planned for %v", replace)
	}
}

func TestNatsUpdateWritesTheLiveSpec(t *testing.T) {
	t.Parallel()

	unchanged := func(*natsResourceModel) {}
	otherChange := func(config *natsResourceModel) { config.WaitTimeout = types.StringValue("20m") }
	users := func(change func(map[string]map[string]attr.Value)) func(*natsResourceModel) {
		return func(config *natsResourceModel) {
			entries := fullNatsUsers()
			change(entries)
			config.Users = natsUsers(entries)
		}
	}

	for name, tt := range map[string]struct {
		prior, config func(*natsResourceModel)
		want          func(spec map[string]any)
	}{
		"the configuration leaves everything out": {
			unchanged, unchanged, func(spec map[string]any) { spec["users"] = map[string]any{} },
		},
		"the configuration leaves everything but the users out": {
			unchanged,
			func(config *natsResourceModel) {
				users(func(map[string]map[string]attr.Value) {})(config)
				otherChange(config)
			},
			func(map[string]any) {},
		},
		"state lacks the spec, the configuration has only the users": {
			withoutNatsSpec, users(func(map[string]map[string]attr.Value) {}), func(map[string]any) {},
		},
		"the configuration removes one user": {
			unchanged,
			users(func(entries map[string]map[string]attr.Value) { delete(entries, "bob") }),
			func(spec map[string]any) { delete(spec["users"].(map[string]any), "bob") },
		},
		"the configuration adds a user without a password": {
			unchanged,
			users(func(entries map[string]map[string]attr.Value) { entries["carol"] = nil }),
			func(spec map[string]any) { spec["users"].(map[string]any)["carol"] = map[string]any{} },
		},
		"the configuration sets an empty password on a user stored without one": {
			users(func(entries map[string]map[string]attr.Value) { entries["carol"] = nil }),
			users(func(entries map[string]map[string]attr.Value) {
				entries["carol"] = map[string]attr.Value{"password": types.StringValue("")}
			}),
			func(spec map[string]any) { spec["users"].(map[string]any)["carol"] = map[string]any{"password": ""} },
		},
		"the configuration drops the passwords": {
			unchanged,
			func(config *natsResourceModel) {
				users(func(entries map[string]map[string]attr.Value) {
					delete(entries["alice"], "password")
					delete(entries["bob"], "password")
				})(config)
				otherChange(config)
			},
			func(map[string]any) {},
		},
		"the configuration empties resources and tls": {
			unchanged,
			func(config *natsResourceModel) {
				config.Users = storedNats().Users
				config.Resources = storedBlockWithout(natsSchema(), storedNats().Resources, "resources", "cpu", "memory")
				config.TLS = storedBlockWithout(natsSchema(), storedNats().TLS, "tls", "enabled")
			},
			func(spec map[string]any) {
				delete(spec["resources"].(map[string]any), "cpu")
				delete(spec["resources"].(map[string]any), "memory")
				delete(spec["tls"].(map[string]any), "enabled")
			},
		},
		"the configuration drops cpu from resources": {
			unchanged,
			func(config *natsResourceModel) {
				config.Users = storedNats().Users
				config.Resources = storedBlockWithout(natsSchema(), storedNats().Resources, "resources", "cpu")
			},
			func(spec map[string]any) { delete(spec["resources"].(map[string]any), "cpu") },
		},
		"the configuration sets one key of config and of jetstream": {
			unchanged,
			func(config *natsResourceModel) {
				config.Users = storedNats().Users
				config.Jetstream = natsBlock("jetstream", map[string]attr.Value{"size": types.StringValue("30Gi")})
				config.Config = natsBlock("config", map[string]attr.Value{"merge": sensitiveJSON{jsontypes.NewNormalizedValue("{}")}})
			},
			func(spec map[string]any) {
				spec["jetstream"].(map[string]any)["size"] = "30Gi"
				spec["config"].(map[string]any)["merge"] = map[string]any{}
			},
		},
		"state lacks config and jetstream, the configuration sets one key of each": {
			func(prior *natsResourceModel) {
				prior.Jetstream = types.ObjectNull(prior.Jetstream.AttributeTypes(context.Background()))
				prior.Config = types.ObjectNull(prior.Config.AttributeTypes(context.Background()))
			},
			func(config *natsResourceModel) {
				config.Users = storedNats().Users
				config.Jetstream = natsBlock("jetstream", map[string]attr.Value{"enabled": types.BoolValue(true)})
				config.Config = natsBlock("config", map[string]attr.Value{"resolver": jsontypes.NewNormalizedValue("{}")})
			},
			func(spec map[string]any) {
				spec["jetstream"].(map[string]any)["enabled"] = true
				spec["config"].(map[string]any)["resolver"] = map[string]any{}
			},
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			ctx := context.Background()
			res := client.NATSResource()
			api := applicationClient(res, "bus", fullNatsSpec())
			h := newKindServer(t, "cozystack_nats", natsSchema(), api,
				newAppResource[natsResourceModel, *natsResourceModel](res, "nats", natsSchema))

			prior := storedNats()
			private := recordedConfiguration(t, natsSchema(), prior)
			config := withoutNatsSpecValues(prior)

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

			got, err := api.Get(ctx, res, "tenant-root", "bus")
			if err != nil {
				t.Fatal(err)
			}

			want := fullNatsSpec()
			tt.want(want)

			if !reflect.DeepEqual(got.Spec, want) {
				t.Errorf("spec after update = %v, want %v", got.Spec, want)
			}
		})
	}
}

func TestNatsStorageClassReplaces(t *testing.T) {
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
		prior := storedNats()
		config := withoutNatsSpecValues(prior)
		config.StorageClass = tt.configured

		if _, replace := planUpdateReplacing(t, "cozystack_nats", natsSchema(), prior, config); (len(replace) > 0) != tt.replaces {
			t.Errorf("%s: replacement planned for %v, want %v", name, replace, tt.replaces)
		}
	}
}

// TestNatsConfigErrorsKeepTheValueOut pins the text of the errors, because
// Terraform prints a diagnostic of a sensitive attribute as it is.
func TestNatsConfigErrorsKeepTheValueOut(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	h := newKindServer(t, "cozystack_nats", natsSchema(), nil,
		newAppResource[natsResourceModel, *natsResourceModel](client.NATSResource(), "nats", natsSchema))

	for name, merge := range map[string]string{
		"not JSON":       `{"password":"hunter"2"}`,
		"not an object":  `"hunter2"`,
		"another number": `{"password":"hunter2","n":1e6}`,
	} {
		config := withoutNatsSpecValues(storedNats())
		config.Config = natsBlock("config", map[string]attr.Value{"merge": sensitiveJSON{jsontypes.NewNormalizedValue(merge)}})

		resp, err := h.server.ValidateResourceConfig(ctx, &tfprotov6.ValidateResourceConfigRequest{
			TypeName: h.typeName, Config: h.dynamic(modelRaw(ctx, t, h.schema, config)),
		})
		if err != nil {
			t.Fatal(err)
		}

		if len(resp.Diagnostics) == 0 {
			t.Errorf("%s: no error", name)
		}

		for _, diagnostic := range resp.Diagnostics {
			if strings.Contains(diagnostic.Summary+diagnostic.Detail, "hunter") {
				t.Errorf("%s: the error holds the value: %s: %s", name, diagnostic.Summary, diagnostic.Detail)
			}
		}
	}
}

func TestNatsConfigKeepsWhatTheServerReturns(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	merge := `{ "big": 9007199254740991, "ratio": 0.5, "accounts": { "a": null } }`

	model := fullNatsModel()
	model.Config = natsBlock("config", map[string]attr.Value{"merge": sensitiveJSON{jsontypes.NewNormalizedValue(merge)}})

	app, diags := model.expand(ctx)
	if diags.HasError() {
		t.Fatalf("expand diagnostics: %v", diags)
	}

	want := map[string]any{"big": int64(9007199254740991), "ratio": 0.5, "accounts": map[string]any{"a": nil}}
	if got := app.Spec["config"].(map[string]any)["merge"]; !reflect.DeepEqual(got, want) {
		t.Errorf("config.merge = %v, want %v", got, want)
	}

	// The server decodes and encodes the spec it returns with encoding/json.
	encoded, err := json.Marshal(app.Spec)
	if err != nil {
		t.Fatal(err)
	}

	app.Spec = nil
	if err := json.Unmarshal(encoded, &app.Spec); err != nil {
		t.Fatal(err)
	}

	var read natsModel
	if diags := read.flatten(app); diags.HasError() {
		t.Fatalf("flatten diagnostics: %v", diags)
	}

	stored, _ := read.Config.Attributes()["merge"].(sensitiveJSON)
	configured, _ := model.Config.Attributes()["merge"].(sensitiveJSON)

	if same, diags := configured.StringSemanticEquals(ctx, stored); !same || diags.HasError() {
		t.Errorf("read back %s, want the equal of %s: %v", stored, configured, diags)
	}
}
