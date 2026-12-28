package provider

import (
	"context"
	"reflect"
	"testing"

	"github.com/cozystack/cozystack/api/apps/v1alpha1/vpn"
	"github.com/cozystack/terraform-provider-cozystack/internal/client"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
)

func fullVPNUsers() map[string]map[string]attr.Value {
	return map[string]map[string]attr.Value{
		"alice": {"password": types.StringValue("secret")},
		"bob":   {"password": types.StringValue("hunter2")},
	}
}

func vpnUsers(entries map[string]map[string]attr.Value) types.Map {
	return schemaEntries(vpnSchema(), "users", entries)
}

func vpnResources(values map[string]attr.Value) types.Object {
	return schemaBlock(vpnSchema(), values, "resources")
}

func fullVPNModel() vpnModel {
	str := types.StringValue

	return vpnModel{
		Name:            str("gw"),
		Namespace:       str("tenant-root"),
		SchedulingClass: str("gpu-west"),
		vpnSpec: vpnSpec{
			Replicas:        types.Int64Value(3),
			Resources:       vpnResources(map[string]attr.Value{"cpu": str("500m"), "memory": str("512Mi")}),
			ResourcesPreset: str("t1.small"),
			External:        types.BoolValue(true),
			Host:            str("vpn.example.test"),
			Users:           vpnUsers(fullVPNUsers()),
			ExternalIps:     types.ListValueMust(types.StringType, []attr.Value{str("203.0.113.7"), str("203.0.113.9")}),
		},
	}
}

func fullVPNSpec() map[string]any {
	return map[string]any{
		"replicas":        int64(3),
		"resources":       map[string]any{"cpu": "500m", "memory": "512Mi"},
		"resourcesPreset": "t1.small",
		"external":        true,
		"host":            "vpn.example.test",
		"users": map[string]any{
			"alice": map[string]any{"password": "secret"},
			"bob":   map[string]any{"password": "hunter2"},
		},
		"externalIPs":     []any{"203.0.113.7", "203.0.113.9"},
		"schedulingClass": "gpu-west",
	}
}

func TestVPNExpand(t *testing.T) {
	t.Parallel()

	model := fullVPNModel()

	got, diags := model.expand(context.Background())
	if diags.HasError() {
		t.Fatalf("expand diagnostics: %v", diags)
	}

	if want := fullVPNSpec(); !reflect.DeepEqual(got.Spec, want) {
		t.Errorf("spec = %#v, want %#v", got.Spec, want)
	}
}

func TestVPNFlatten_RoundTrip(t *testing.T) {
	t.Parallel()

	var model vpnModel

	app := &client.Application{Name: "gw", Namespace: "tenant-root", Spec: fullVPNSpec()}
	if diags := model.flatten(app); diags.HasError() {
		t.Fatalf("flatten diagnostics: %v", diags)
	}

	want := fullVPNModel()
	if !reflect.DeepEqual(model.vpnSpec, want.vpnSpec) || !model.SchedulingClass.Equal(want.SchedulingClass) {
		t.Errorf("model = %v, want %v", model, want)
	}
}

func TestVPNFlattenReportsAValueOfAnotherType(t *testing.T) {
	t.Parallel()

	var model vpnModel

	if diags := model.flatten(&client.Application{Spec: map[string]any{"replicas": "two"}}); !diags.HasError() {
		t.Error("no error for replicas that are not a number")
	}
}

func TestVPNFlattenReadsEmptyCollections(t *testing.T) {
	t.Parallel()

	var model vpnModel

	spec := emptyCollectionsSpec(vpnSchema(), vpnSpecKeys, &model.vpnSpec)
	if diags := model.flatten(&client.Application{Spec: spec}); diags.HasError() {
		t.Fatalf("flatten diagnostics: %v", diags)
	}

	for name, field := range specFields(&model.vpnSpec) {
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

// The chart generates a password the spec does not hold, and that password is
// not in the spec either.
func TestVPNFlattenReadsAnAbsentPasswordAsNull(t *testing.T) {
	t.Parallel()

	var model vpnModel

	spec := map[string]any{"users": map[string]any{"alice": map[string]any{}}}
	if diags := model.flatten(&client.Application{Spec: spec}); diags.HasError() {
		t.Fatalf("flatten diagnostics: %v", diags)
	}

	if want := vpnUsers(map[string]map[string]attr.Value{"alice": nil}); !model.Users.Equal(want) {
		t.Errorf("users = %v, want %v", model.Users, want)
	}
}

// TestVPNExpandKeysMatchConfigSpec guards a user's keys too, because
// ConfigSpec checks only collection names.
func TestVPNExpandKeysMatchConfigSpec(t *testing.T) {
	t.Parallel()

	model := fullVPNModel()

	got, diags := model.expand(context.Background())
	if diags.HasError() {
		t.Fatalf("expand diagnostics: %v", diags)
	}

	assertManagedKeys(t, got.Spec, client.VPNResource())
	assertSpecCoverage(t, got.Spec, vpn.ConfigSpec{})

	users, _ := got.Spec["users"].(map[string]any)
	alice, _ := users["alice"].(map[string]any)
	assertSpecCoverage(t, alice, vpn.User{})
}

func TestVPNModelFitsBothSchemas(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	model := fullVPNModel()

	dataSource := vpnDataSourceSchema()
	dataSourceState := tfsdk.State{Schema: dataSource, Raw: tftypes.NewValue(dataSource.Type().TerraformType(ctx), nil)}

	if diags := dataSourceState.Set(ctx, &model); diags.HasError() {
		t.Fatalf("data source state.Set: %v", diags)
	}

	resource := vpnSchema()
	resourceState := tfsdk.State{Schema: resource, Raw: tftypes.NewValue(resource.Type().TerraformType(ctx), nil)}

	if diags := resourceState.Set(ctx, &vpnResourceModel{vpnModel: model}); diags.HasError() {
		t.Fatalf("resource state.Set: %v", diags)
	}
}

func storedVPN() *vpnResourceModel {
	prior := &vpnResourceModel{
		vpnModel:     fullVPNModel(),
		WaitForReady: types.BoolValue(false),
		WaitTimeout:  types.StringValue("10m"),
	}
	prior.ID = types.StringValue("tenant-root/gw")
	prior.Ready = types.BoolValue(true)
	prior.ChartVersion = types.StringValue("1.0.0")
	prior.UID = types.StringValue("uid-1")

	return prior
}

func withoutVPNSpec(model *vpnResourceModel) {
	withoutComputedValues(vpnSchema(), &model.vpnSpec)
	withTypedNullsIn(context.Background(), vpnSchema(), &model.vpnModel)
}

// withoutVPNSpecValues is the stored object's configuration after every
// computed generated spec attribute is removed from it.
func withoutVPNSpecValues(prior *vpnResourceModel) *vpnResourceModel {
	config := *prior
	config.ID, config.UID, config.ChartVersion = types.StringNull(), types.StringNull(), types.StringNull()
	config.Ready = types.BoolNull()
	withoutVPNSpec(&config)

	return &config
}

func TestVPNRemovedValuesPlanNoChange(t *testing.T) {
	t.Parallel()

	prior := storedVPN()
	config := withoutVPNSpecValues(prior)
	config.Users = prior.Users

	plan, replace := planUpdateReplacing(t, "cozystack_vpn", vpnSchema(), prior, config)
	if want := modelRaw(context.Background(), t, vpnSchema(), prior); !plan.Raw.Equal(want) {
		t.Errorf("planned %v, want the stored object %v", plan.Raw, want)
	}

	if len(replace) > 0 {
		t.Errorf("replacement planned for %v", replace)
	}
}

func TestVPNUpdateWritesTheLiveSpec(t *testing.T) {
	t.Parallel()

	unchanged := func(*vpnResourceModel) {}
	otherChange := func(config *vpnResourceModel) { config.WaitTimeout = types.StringValue("20m") }
	users := func(change func(map[string]map[string]attr.Value)) func(*vpnResourceModel) {
		return func(config *vpnResourceModel) {
			entries := fullVPNUsers()
			change(entries)
			config.Users = vpnUsers(entries)
		}
	}

	for name, tt := range map[string]struct {
		prior, config func(*vpnResourceModel)
		want          func(spec map[string]any)
	}{
		"the configuration leaves everything out": {
			unchanged, unchanged, func(spec map[string]any) { spec["users"] = map[string]any{} },
		},
		"the configuration leaves everything but the users out": {
			unchanged,
			func(config *vpnResourceModel) {
				users(func(map[string]map[string]attr.Value) {})(config)
				otherChange(config)
			},
			func(map[string]any) {},
		},
		"state lacks the spec, the configuration has only the users": {
			withoutVPNSpec, users(func(map[string]map[string]attr.Value) {}), func(map[string]any) {},
		},
		"the configuration removes one user": {
			unchanged,
			users(func(entries map[string]map[string]attr.Value) { delete(entries, "bob") }),
			func(spec map[string]any) { delete(spec["users"].(map[string]any), "bob") },
		},
		"the configuration adds a user that only the live object holds": {
			users(func(entries map[string]map[string]attr.Value) { delete(entries, "bob") }),
			users(func(entries map[string]map[string]attr.Value) { delete(entries["bob"], "password") }),
			func(map[string]any) {},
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
			func(config *vpnResourceModel) {
				users(func(entries map[string]map[string]attr.Value) {
					delete(entries["alice"], "password")
					delete(entries["bob"], "password")
				})(config)
				otherChange(config)
			},
			func(map[string]any) {},
		},
		"the configuration empties the collections": {
			unchanged,
			func(config *vpnResourceModel) {
				config.Users = vpnUsers(nil)
				config.ExternalIps = types.ListValueMust(types.StringType, nil)
			},
			func(spec map[string]any) { spec["users"], spec["externalIPs"] = map[string]any{}, []any{} },
		},
		"the configuration drops cpu from resources": {
			unchanged,
			func(config *vpnResourceModel) {
				config.Users = storedVPN().Users
				config.Resources = storedBlockWithout(vpnSchema(), storedVPN().Resources, "resources", "cpu")
			},
			func(spec map[string]any) { delete(spec["resources"].(map[string]any), "cpu") },
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			ctx := context.Background()
			res := client.VPNResource()
			api := applicationClient(res, "gw", fullVPNSpec())
			h := newKindServer(t, "cozystack_vpn", vpnSchema(), api,
				newAppResource[vpnResourceModel, *vpnResourceModel](res, "vpn", vpnSchema))

			prior := storedVPN()
			private := recordedConfiguration(t, vpnSchema(), prior)
			config := withoutVPNSpecValues(prior)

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

			got, err := api.Get(ctx, res, "tenant-root", "gw")
			if err != nil {
				t.Fatal(err)
			}

			want := fullVPNSpec()
			tt.want(want)

			if !reflect.DeepEqual(got.Spec, want) {
				t.Errorf("spec after update = %v, want %v", got.Spec, want)
			}
		})
	}
}
