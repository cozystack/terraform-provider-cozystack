package provider

import (
	"context"
	"reflect"
	"strings"
	"testing"

	"github.com/cozystack/cozystack/api/apps/v1alpha1/vpc"
	"github.com/cozystack/terraform-provider-cozystack/internal/client"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/path"
	rschema "github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
)

func vpcObjects(name string, elements ...map[string]attr.Value) types.List {
	return schemaObjects(vpcSchema(), name, elements...)
}

func vpcCIDRs(values ...string) types.List {
	elements := make([]attr.Value, 0, len(values))
	for _, value := range values {
		elements = append(elements, types.StringValue(value))
	}

	return types.ListValueMust(types.StringType, elements)
}

func fullVPCModel() vpcModel {
	str := types.StringValue

	return vpcModel{
		Name:      str("net"),
		Namespace: str("tenant-root"),
		vpcSpec: vpcSpec{
			Subnets: vpcObjects("subnets",
				map[string]attr.Value{
					"name": str("web"), "cidr": str("10.0.0.0/24"), "allow_subnets": vpcCIDRs("192.0.2.0/24", "198.51.100.0/24"),
				},
				map[string]attr.Value{"name": str("db"), "cidr": str("10.0.1.0/24"), "allow_subnets": vpcCIDRs()},
			),
			Peers: vpcObjects("peers",
				map[string]attr.Value{"tenant_namespace": str("tenant-foo"), "vpc_name": str("net")},
				map[string]attr.Value{"tenant_namespace": str("tenant-foo"), "vpc_name": str("other")},
			),
			Routes: vpcObjects("routes",
				map[string]attr.Value{"cidr": str("0.0.0.0/0"), "next_hop_ip": str("10.0.0.1")},
				map[string]attr.Value{"cidr": str("192.0.2.0/24"), "next_hop_ip": str("10.0.0.2")},
			),
		},
	}
}

func fullVPCSpec() map[string]any {
	return map[string]any{
		"subnets": []any{
			map[string]any{"name": "web", "cidr": "10.0.0.0/24", "allowSubnets": []any{"192.0.2.0/24", "198.51.100.0/24"}},
			map[string]any{"name": "db", "cidr": "10.0.1.0/24", "allowSubnets": []any{}},
		},
		"peers": []any{
			map[string]any{"tenantNamespace": "tenant-foo", "vpcName": "net"},
			map[string]any{"tenantNamespace": "tenant-foo", "vpcName": "other"},
		},
		"routes": []any{
			map[string]any{"cidr": "0.0.0.0/0", "nextHopIP": "10.0.0.1"},
			map[string]any{"cidr": "192.0.2.0/24", "nextHopIP": "10.0.0.2"},
		},
	}
}

func TestVPCExpand(t *testing.T) {
	t.Parallel()

	model := fullVPCModel()

	got, diags := model.expand(context.Background())
	if diags.HasError() {
		t.Fatalf("expand diagnostics: %v", diags)
	}

	if want := fullVPCSpec(); !reflect.DeepEqual(got.Spec, want) {
		t.Errorf("spec = %#v, want %#v", got.Spec, want)
	}
}

func TestVPCFlatten_RoundTrip(t *testing.T) {
	t.Parallel()

	var model vpcModel

	app := &client.Application{Name: "net", Namespace: "tenant-root", Spec: fullVPCSpec()}
	if diags := model.flatten(app); diags.HasError() {
		t.Fatalf("flatten diagnostics: %v", diags)
	}

	if want := fullVPCModel(); !reflect.DeepEqual(model.vpcSpec, want.vpcSpec) {
		t.Errorf("model = %v, want %v", model.vpcSpec, want.vpcSpec)
	}
}

func TestVPCFlattenReportsAValueOfAnotherType(t *testing.T) {
	t.Parallel()

	var model vpcModel

	app := &client.Application{Name: "net", Namespace: "tenant-root", Spec: map[string]any{"subnets": "web"}}
	if diags := model.flatten(app); !diags.HasError() {
		t.Error("no error for subnets that are not a list")
	}
}

func TestVPCFlattenReadsEmptyLists(t *testing.T) {
	t.Parallel()

	var model vpcModel

	spec := emptyCollectionsSpec(vpcSchema(), vpcSpecKeys, &model.vpcSpec)
	if diags := model.flatten(&client.Application{Name: "net", Namespace: "tenant-root", Spec: spec}); diags.HasError() {
		t.Fatalf("flatten diagnostics: %v", diags)
	}

	for name, field := range specFields(&model.vpcSpec) {
		list, ok := field.Interface().(types.List)
		if ok && (list.IsNull() || list.IsUnknown() || len(list.Elements()) != 0) {
			t.Errorf("%s = %v, want an empty list", name, list)
		}
	}
}

// TestVPCExpandKeysMatchConfigSpec guards the list elements too, because
// ConfigSpec checks only collection names.
func TestVPCExpandKeysMatchConfigSpec(t *testing.T) {
	t.Parallel()

	model := fullVPCModel()

	got, diags := model.expand(context.Background())
	if diags.HasError() {
		t.Fatalf("expand diagnostics: %v", diags)
	}

	assertManagedKeys(t, got.Spec, client.VPCResource())
	assertSpecCoverage(t, got.Spec, vpc.ConfigSpec{})

	for key, element := range map[string]any{"subnets": vpc.Subnet{}, "peers": vpc.Peer{}, "routes": vpc.Route{}} {
		entries, _ := got.Spec[key].([]any)
		first, _ := entries[0].(map[string]any)
		assertSpecCoverage(t, first, element)
	}
}

// The coverage guard treats a slice as a leaf.
func TestVPCAllowSubnetsElementType(t *testing.T) {
	t.Parallel()

	if got, want := reflect.TypeOf(vpc.Subnet{}.AllowSubnets), reflect.TypeFor[[]string](); got != want {
		t.Errorf("Subnet.AllowSubnets is %v, want %v", got, want)
	}
}

func TestVPCSubnetOptionalValuesRoundTrip(t *testing.T) {
	t.Parallel()

	for name, tt := range map[string]struct {
		subnet map[string]attr.Value
		want   map[string]any
	}{
		"unset": {map[string]attr.Value{}, map[string]any{}},
		"empty": {
			map[string]attr.Value{"cidr": types.StringValue(""), "allow_subnets": vpcCIDRs()},
			map[string]any{"cidr": "", "allowSubnets": []any{}},
		},
		"set": {
			map[string]attr.Value{"cidr": types.StringValue("10.0.0.0/24"), "allow_subnets": vpcCIDRs("2001:db8::/32")},
			map[string]any{"cidr": "10.0.0.0/24", "allowSubnets": []any{"2001:db8::/32"}},
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			tt.subnet["name"], tt.want["name"] = types.StringValue("web"), "web"

			model := fullVPCModel()
			model.Subnets = vpcObjects("subnets", tt.subnet)

			app, diags := model.expand(context.Background())
			if diags.HasError() {
				t.Fatalf("expand diagnostics: %v", diags)
			}

			if want := []any{tt.want}; !reflect.DeepEqual(app.Spec["subnets"], want) {
				t.Errorf("subnets = %#v, want %#v", app.Spec["subnets"], want)
			}

			var read vpcModel
			if diags := read.flatten(app); diags.HasError() {
				t.Fatalf("flatten diagnostics: %v", diags)
			}

			if !read.Subnets.Equal(model.Subnets) {
				t.Errorf("subnets = %v after flatten, want %v", read.Subnets, model.Subnets)
			}
		})
	}
}

func TestVPCAllowSubnetsRefuseNull(t *testing.T) {
	t.Parallel()

	subnets, _ := vpcSchema().Attributes["subnets"].(rschema.ListNestedAttribute)

	list, ok := subnets.NestedObject.Attributes["allow_subnets"].(rschema.ListAttribute)
	if !ok {
		t.Fatal("subnets.allow_subnets is not a list attribute")
	}

	for name, tt := range map[string]struct {
		value types.List
		valid bool
	}{
		"strings":    {vpcCIDRs("192.0.2.0/24"), true},
		"null entry": {types.ListValueMust(types.StringType, []attr.Value{types.StringNull()}), false},
	} {
		var resp validator.ListResponse

		for _, check := range list.Validators {
			check.ValidateList(context.Background(), validator.ListRequest{
				Path: path.Root("subnets").AtListIndex(0).AtName("allow_subnets"), ConfigValue: tt.value,
			}, &resp)
		}

		if resp.Diagnostics.HasError() == tt.valid {
			t.Errorf("%s: accepted %v, want %v", name, !resp.Diagnostics.HasError(), tt.valid)
		}
	}
}

func TestVPCModelFitsBothSchemas(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	model := fullVPCModel()

	dataSource := vpcDataSourceSchema()
	dataSourceState := tfsdk.State{Schema: dataSource, Raw: tftypes.NewValue(dataSource.Type().TerraformType(ctx), nil)}

	if diags := dataSourceState.Set(ctx, &model); diags.HasError() {
		t.Fatalf("data source state.Set: %v", diags)
	}

	resource := vpcSchema()
	resourceState := tfsdk.State{Schema: resource, Raw: tftypes.NewValue(resource.Type().TerraformType(ctx), nil)}

	if diags := resourceState.Set(ctx, &vpcResourceModel{vpcModel: model}); diags.HasError() {
		t.Fatalf("resource state.Set: %v", diags)
	}
}

func storedVPC() *vpcResourceModel {
	prior := &vpcResourceModel{
		vpcModel:     fullVPCModel(),
		WaitForReady: types.BoolValue(false),
		WaitTimeout:  types.StringValue("10m"),
	}
	prior.ID = types.StringValue("tenant-root/net")
	prior.Ready = types.BoolValue(true)
	prior.ChartVersion = types.StringValue("1.0.0")
	prior.UID = types.StringValue("uid-1")

	return prior
}

// withoutVPCSpecValues is the stored object's configuration after every
// computed generated spec attribute is removed from it.
func withoutVPCSpecValues(prior *vpcResourceModel) *vpcResourceModel {
	config := *prior
	config.ID, config.UID, config.ChartVersion = types.StringNull(), types.StringNull(), types.StringNull()
	config.Ready = types.BoolNull()

	withoutComputedValues(vpcSchema(), &config.vpcSpec)
	withTypedNullsIn(context.Background(), vpcSchema(), &config.vpcModel)

	return &config
}

func TestVPCRemovedValuesPlanNoChange(t *testing.T) {
	t.Parallel()

	prior := storedVPC()

	plan, replace := planUpdateReplacing(t, "cozystack_vpc", vpcSchema(), prior, withoutVPCSpecValues(prior))
	if want := modelRaw(context.Background(), t, vpcSchema(), prior); !plan.Raw.Equal(want) {
		t.Errorf("planned %v, want the stored object %v", plan.Raw, want)
	}

	if len(replace) > 0 {
		t.Errorf("replacement planned for %v", replace)
	}
}

// updatedVPCSubnets is the subnets an update for another reason writes for
// configured entries: each with the values the list modifier keeps from the
// stored one.
func updatedVPCSubnets(entries ...map[string]any) []any {
	configured := make([]any, 0, len(entries))
	for _, entry := range entries {
		configured = append(configured, entry)
	}

	stored, _ := fullVPCSpec()["subnets"].([]any)
	withKeptElementValues(vpcSchema(), vpcSpecKeys, "subnets", configured, stored)

	return configured
}

func TestVPCValuesRemovedFromASubnet(t *testing.T) {
	t.Parallel()

	closed, _ := fullVPCSpec()["subnets"].([]any)
	delete(closed[0].(map[string]any), "allowSubnets")

	for name, tt := range map[string]struct {
		change func(*vpcResourceModel)
		want   []any
	}{
		"nothing else changes": {func(*vpcResourceModel) {}, closed},
		"the peers go too": {
			func(config *vpcResourceModel) {
				config.Peers = types.ListNull(config.Peers.ElementType(context.Background()))
			}, closed,
		},
		"another attribute changes": {
			func(config *vpcResourceModel) { config.WaitTimeout = types.StringValue("20m") },
			updatedVPCSubnets(map[string]any{"name": "web"}, map[string]any{"name": "db"}),
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			ctx := context.Background()
			prior := storedVPC()
			config := withoutVPCSpecValues(prior)
			config.Subnets = vpcObjects("subnets",
				map[string]attr.Value{"name": types.StringValue("web")}, map[string]attr.Value{"name": types.StringValue("db")})
			tt.change(config)

			var planned vpcResourceModel
			if diags := planUpdate(t, "cozystack_vpc", vpcSchema(), prior, config).Get(ctx, &planned); diags.HasError() {
				t.Fatalf("plan.Get: %v", diags)
			}

			app, diags := planned.expand(ctx)
			if diags.HasError() {
				t.Fatalf("expand: %v", diags)
			}

			if !reflect.DeepEqual(app.Spec["subnets"], tt.want) {
				t.Errorf("subnets = %#v, want %#v", app.Spec["subnets"], tt.want)
			}
		})
	}
}

func TestVPCUpdateWritesTheLiveSpec(t *testing.T) {
	t.Parallel()

	// State the previous provider wrote for unset lists, planned without a
	// refresh.
	withoutLists := func(prior *vpcResourceModel) {
		*prior = *withoutVPCSpecValues(prior)
		prior.ID, prior.UID = types.StringValue("tenant-root/net"), types.StringValue("uid-1")
		prior.Ready, prior.ChartVersion = types.BoolValue(true), types.StringValue("1.0.0")
	}
	otherChange := func(config *vpcResourceModel) { config.WaitTimeout = types.StringValue("20m") }

	for name, tt := range map[string]struct {
		prior, config func(*vpcResourceModel)
		want          func(spec map[string]any)
	}{
		"the configuration leaves the lists out": {
			func(*vpcResourceModel) {}, otherChange, func(map[string]any) {},
		},
		"state lacks the lists, the configuration sets another": {
			withoutLists,
			func(config *vpcResourceModel) {
				config.Peers = vpcObjects("peers", map[string]attr.Value{
					"tenant_namespace": types.StringValue("tenant-bar"), "vpc_name": types.StringValue("net"),
				})
			},
			func(spec map[string]any) {
				spec["peers"] = []any{map[string]any{"tenantNamespace": "tenant-bar", "vpcName": "net"}}
			},
		},
		"state lacks the lists, the configuration sets one": {
			withoutLists,
			func(config *vpcResourceModel) {
				config.Routes = vpcObjects("routes", map[string]attr.Value{
					"cidr": types.StringValue("0.0.0.0/0"), "next_hop_ip": types.StringValue("10.0.0.9"),
				})
			},
			func(spec map[string]any) {
				spec["routes"] = []any{map[string]any{"cidr": "0.0.0.0/0", "nextHopIP": "10.0.0.9"}}
			},
		},
		"the configuration empties the lists": {
			func(*vpcResourceModel) {},
			func(config *vpcResourceModel) {
				config.Subnets, config.Peers, config.Routes = vpcObjects("subnets"), vpcObjects("peers"), vpcObjects("routes")
			},
			func(spec map[string]any) { spec["subnets"], spec["peers"], spec["routes"] = []any{}, []any{}, []any{} },
		},
		"the configuration drops the first subnet": {
			func(*vpcResourceModel) {},
			func(config *vpcResourceModel) {
				config.Subnets = vpcObjects("subnets", map[string]attr.Value{
					"name": types.StringValue("db"), "cidr": types.StringValue("10.0.1.0/24"),
				})
			},
			func(spec map[string]any) {
				spec["subnets"] = updatedVPCSubnets(map[string]any{"name": "db", "cidr": "10.0.1.0/24"})
			},
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			ctx := context.Background()
			res := client.VPCResource()
			api := applicationClient(res, "net", fullVPCSpec())
			h := newKindServer(t, "cozystack_vpc", vpcSchema(), api,
				newAppResource[vpcResourceModel, *vpcResourceModel](res, "vpc", vpcSchema))

			prior := storedVPC()
			tt.prior(prior)

			config := withoutVPCSpecValues(prior)
			tt.config(config)

			priorRaw, configRaw := modelRaw(ctx, t, h.schema, prior), modelRaw(ctx, t, h.schema, config)

			applied, state := h.apply(h.writing(priorRaw), configRaw, h.plan("plan", priorRaw, configRaw, nil))
			h.failOn("apply", applied.Diagnostics)

			again, err := h.plan("plan again", state, configRaw, applied.Private).PlannedState.Unmarshal(h.objectType)
			if err != nil {
				t.Fatal(err)
			}

			if !again.Equal(state) {
				t.Errorf("the plan after the update changes %v to %v", state, again)
			}

			got, err := api.Get(ctx, res, "tenant-root", "net")
			if err != nil {
				t.Fatal(err)
			}

			want := fullVPCSpec()
			tt.want(want)

			if !reflect.DeepEqual(got.Spec, want) {
				t.Errorf("spec after update = %v, want %v", got.Spec, want)
			}
		})
	}
}

func TestVPCListsAreMatchedByWhatIdentifiesAnEntry(t *testing.T) {
	t.Parallel()

	for name, want := range map[string]string{
		"subnets": "name", "routes": "cidr, next_hop_ip",
	} {
		list, _ := vpcSchema().Attributes[name].(rschema.ListNestedAttribute)
		if len(list.PlanModifiers) != 1 {
			t.Errorf("%s has %d plan modifiers, want one", name, len(list.PlanModifiers))

			continue
		}

		if got := list.PlanModifiers[0].Description(context.Background()); !strings.HasSuffix(got, "by "+want) {
			t.Errorf("%s: %s, want by %s", name, got, want)
		}
	}
}
