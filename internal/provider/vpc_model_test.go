package provider

import (
	"context"
	"reflect"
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

func fullVPCModel() vpcModel {
	subnet := types.ObjectValueMust(vpcSubnetObjectType(), map[string]attr.Value{
		"name":          types.StringValue("web"),
		"cidr":          types.StringValue("10.0.0.0/24"),
		"allow_subnets": types.ListValueMust(types.StringType, []attr.Value{types.StringValue("192.0.2.0/24")}),
	})
	peer := types.ObjectValueMust(vpcPeerObjectType(), map[string]attr.Value{
		"tenant_namespace": types.StringValue("tenant-foo"),
		"vpc_name":         types.StringValue("net"),
	})
	route := types.ObjectValueMust(vpcRouteObjectType(), map[string]attr.Value{
		"cidr":        types.StringValue("0.0.0.0/0"),
		"next_hop_ip": types.StringValue("10.0.0.1"),
	})

	return vpcModel{
		Name:      types.StringValue("net"),
		Namespace: types.StringValue("tenant-root"),
		Subnets:   types.ListValueMust(types.ObjectType{AttrTypes: vpcSubnetObjectType()}, []attr.Value{subnet}),
		Peers:     types.ListValueMust(types.ObjectType{AttrTypes: vpcPeerObjectType()}, []attr.Value{peer}),
		Routes:    types.ListValueMust(types.ObjectType{AttrTypes: vpcRouteObjectType()}, []attr.Value{route}),
	}
}

func TestVPCExpand_Subnets(t *testing.T) {
	t.Parallel()

	model := fullVPCModel()

	got, diags := model.expand(context.Background())
	if diags.HasError() {
		t.Fatalf("expand diagnostics: %v", diags)
	}

	subnets, _ := got.Spec["subnets"].([]any)
	if len(subnets) != 1 {
		t.Fatalf("subnets = %v, want one element", subnets)
	}

	subnet, _ := subnets[0].(map[string]any)
	if subnet["name"] != "web" || subnet["cidr"] != "10.0.0.0/24" {
		t.Errorf("subnet = %v, want {name:web, cidr:10.0.0.0/24}", subnet)
	}
}

func TestVPCFlatten_RoundTrip(t *testing.T) {
	t.Parallel()

	app := &client.Application{
		Name:      "net",
		Namespace: "tenant-root",
		Spec: map[string]any{
			"subnets": []any{map[string]any{"name": "web", "cidr": "10.0.0.0/24"}},
			"peers":   []any{map[string]any{"tenantNamespace": "tenant-foo", "vpcName": "net"}},
			"routes":  []any{map[string]any{"cidr": "0.0.0.0/0", "nextHopIP": "10.0.0.1"}},
		},
		Status: client.ApplicationStatus{Version: "1.0.0", Ready: true},
	}

	var model vpcModel

	if diags := model.flatten(app); diags.HasError() {
		t.Fatalf("flatten diagnostics: %v", diags)
	}

	if len(model.Subnets.Elements()) != 1 {
		t.Errorf("subnets = %v, want one element", model.Subnets.Elements())
	}

	if len(model.Peers.Elements()) != 1 {
		t.Errorf("peers = %v, want one element", model.Peers.Elements())
	}

	if len(model.Routes.Elements()) != 1 {
		t.Errorf("routes = %v, want one element", model.Routes.Elements())
	}
}

// TestVPCExpandKeysMatchConfigSpec guards representative slice elements because
// ConfigSpec checks only collection names.
func TestVPCExpandKeysMatchConfigSpec(t *testing.T) {
	t.Parallel()

	model := fullVPCModel()

	got, diags := model.expand(context.Background())
	if diags.HasError() {
		t.Fatalf("expand diagnostics: %v", diags)
	}

	assertSpecCoverage(t, got.Spec, vpc.ConfigSpec{})

	subnets, _ := got.Spec["subnets"].([]any)
	if len(subnets) != 1 {
		t.Fatalf("subnets = %v, want one element", subnets)
	}
	subnet, _ := subnets[0].(map[string]any)
	assertSpecCoverage(t, subnet, vpc.Subnet{})

	peers, _ := got.Spec["peers"].([]any)
	if len(peers) != 1 {
		t.Fatalf("peers = %v, want one element", peers)
	}
	peer, _ := peers[0].(map[string]any)
	assertSpecCoverage(t, peer, vpc.Peer{})

	routes, _ := got.Spec["routes"].([]any)
	if len(routes) != 1 {
		t.Fatalf("routes = %v, want one element", routes)
	}
	route, _ := routes[0].(map[string]any)
	assertSpecCoverage(t, route, vpc.Route{})
}

func vpcModelWithSubnetCidr(cidr types.String) vpcModel {
	model := fullVPCModel()
	subnet := types.ObjectValueMust(vpcSubnetObjectType(), map[string]attr.Value{
		"name": types.StringValue("web"), "cidr": cidr, "allow_subnets": types.ListNull(types.StringType),
	})
	model.Subnets = types.ListValueMust(types.ObjectType{AttrTypes: vpcSubnetObjectType()}, []attr.Value{subnet})

	return model
}

// cidr has no API default: an unset value stays out of the subnet and reads
// back as null, so a subnet planned without one matches what the apply stores.
func TestVPCSubnetCidr_NullStaysNull(t *testing.T) {
	t.Parallel()

	tests := map[string]struct {
		cidr types.String
		want any
	}{
		"null":  {cidr: types.StringNull()},
		"empty": {cidr: types.StringValue(""), want: ""},
		"set":   {cidr: types.StringValue("10.0.0.0/24"), want: "10.0.0.0/24"},
	}

	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			model := vpcModelWithSubnetCidr(tt.cidr)

			app, diags := model.expand(context.Background())
			if diags.HasError() {
				t.Fatalf("expand diagnostics: %v", diags)
			}

			subnets, _ := app.Spec["subnets"].([]any)
			subnet, _ := subnets[0].(map[string]any)

			value, ok := subnet["cidr"]
			if ok != (tt.want != nil) || (ok && !reflect.DeepEqual(value, tt.want)) {
				t.Errorf("cidr = %#v (present %v), want %#v", value, ok, tt.want)
			}

			var read vpcModel

			if diags := read.flatten(app); diags.HasError() {
				t.Fatalf("flatten diagnostics: %v", diags)
			}

			if !read.Subnets.Equal(model.Subnets) {
				t.Errorf("subnets = %v after flatten, want the planned %v", read.Subnets, model.Subnets)
			}
		})
	}
}

func vpcSubnetWithAllowSubnets(allowSubnets types.List) vpcModel {
	model := fullVPCModel()
	subnet := types.ObjectValueMust(vpcSubnetObjectType(), map[string]attr.Value{
		"name": types.StringValue("web"), "cidr": types.StringValue("10.0.0.0/24"), "allow_subnets": allowSubnets,
	})
	model.Subnets = types.ListValueMust(types.ObjectType{AttrTypes: vpcSubnetObjectType()}, []attr.Value{subnet})

	return model
}

// allowSubnets has no API default: an unset list stays out of the subnet, and
// an empty one is written as configured.
func TestVPCExpand_AllowSubnets(t *testing.T) {
	t.Parallel()

	tests := map[string]struct {
		value types.List
		want  any
	}{
		"null":  {value: types.ListNull(types.StringType)},
		"empty": {value: types.ListValueMust(types.StringType, []attr.Value{}), want: []any{}},
		"populated": {
			value: types.ListValueMust(types.StringType, []attr.Value{
				types.StringValue("192.0.2.0/24"), types.StringValue("2001:db8::/32"),
			}),
			want: []any{"192.0.2.0/24", "2001:db8::/32"},
		},
	}

	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			model := vpcSubnetWithAllowSubnets(tt.value)

			got, diags := model.expand(context.Background())
			if diags.HasError() {
				t.Fatalf("expand diagnostics: %v", diags)
			}

			subnets, _ := got.Spec["subnets"].([]any)
			subnet, _ := subnets[0].(map[string]any)

			value, ok := subnet["allowSubnets"]
			if ok != (tt.want != nil) || (ok && !reflect.DeepEqual(value, tt.want)) {
				t.Errorf("allowSubnets = %#v (present %v), want %#v", value, ok, tt.want)
			}
		})
	}
}

func TestVPCFlatten_AllowSubnets(t *testing.T) {
	t.Parallel()

	tests := map[string]struct {
		subnet map[string]any
		want   types.List
	}{
		"absent": {subnet: map[string]any{}, want: types.ListNull(types.StringType)},
		"empty": {
			subnet: map[string]any{"allowSubnets": []any{}},
			want:   types.ListValueMust(types.StringType, []attr.Value{}),
		},
		"populated": {
			subnet: map[string]any{"allowSubnets": []any{"192.0.2.0/24"}},
			want:   types.ListValueMust(types.StringType, []attr.Value{types.StringValue("192.0.2.0/24")}),
		},
	}

	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			tt.subnet["name"] = "web"

			var model vpcModel

			if diags := model.flatten(&client.Application{Spec: map[string]any{"subnets": []any{tt.subnet}}}); diags.HasError() {
				t.Fatalf("flatten diagnostics: %v", diags)
			}

			subnet, _ := model.Subnets.Elements()[0].(types.Object)
			if got := subnet.Attributes()["allow_subnets"]; !got.Equal(tt.want) {
				t.Errorf("allow_subnets = %v, want %v", got, tt.want)
			}
		})
	}
}

// The coverage guard treats a slice as a leaf, so the element type is pinned
// here: a structured element would need its own fields modelled.
func TestVPCAllowSubnetsElementType(t *testing.T) {
	t.Parallel()

	if got, want := reflect.TypeOf(vpc.Subnet{}.AllowSubnets), reflect.TypeFor[[]string](); got != want {
		t.Errorf("Subnet.AllowSubnets is %v, want %v", got, want)
	}
}

// allowSubnets has no API default, so the attribute is plain Optional and is
// never filled in by the provider.
func TestVPCSchema_AllowSubnets(t *testing.T) {
	t.Parallel()

	subnets, ok := vpcSchema().Attributes["subnets"].(rschema.ListNestedAttribute)
	if !ok {
		t.Fatalf("subnets is %T, want a list nested attribute", vpcSchema().Attributes["subnets"])
	}

	list, ok := subnets.NestedObject.Attributes["allow_subnets"].(rschema.ListAttribute)
	if !ok {
		t.Fatalf("subnets.allow_subnets is %T, want a list attribute", subnets.NestedObject.Attributes["allow_subnets"])
	}

	if !list.Optional || list.Computed || list.Default != nil || len(list.PlanModifiers) != 0 ||
		list.ElementType != types.StringType {
		t.Errorf("subnets.allow_subnets optional=%v computed=%v default=%v modifiers=%d element=%v, "+
			"want plain optional strings", list.Optional, list.Computed, list.Default, len(list.PlanModifiers), list.ElementType)
	}

	// The API declares the entries as strings, so a null entry is refused at
	// plan time instead of failing the expand at apply.
	for name, tt := range map[string]struct {
		value types.List
		valid bool
	}{
		"strings":    {value: types.ListValueMust(types.StringType, []attr.Value{types.StringValue("192.0.2.0/24")}), valid: true},
		"null entry": {value: types.ListValueMust(types.StringType, []attr.Value{types.StringNull()})},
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

// The data source binds vpcModel to its own schema; a nested type that differs
// from the resource fails only at runtime.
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
