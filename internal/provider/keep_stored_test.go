package provider

import (
	"context"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/providerserver"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	rschema "github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/objectplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tfprotov6"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
)

var (
	diskResourcesType = types.ObjectType{AttrTypes: map[string]attr.Type{"cpu": types.StringType, "memory": types.StringType}}
	diskType          = types.ObjectType{AttrTypes: map[string]attr.Type{
		"name": types.StringType, "size": types.StringType, "mode": types.StringType, "resources": diskResourcesType,
	}}
)

func diskResources(cpu, memory types.String) types.Object {
	return types.ObjectValueMust(diskResourcesType.AttrTypes, map[string]attr.Value{"cpu": cpu, "memory": memory})
}

func disk(name, size, mode types.String, resources types.Object) attr.Value {
	return types.ObjectValueMust(diskType.AttrTypes, map[string]attr.Value{
		"name": name, "size": size, "mode": mode, "resources": resources,
	})
}

func disks(elements ...attr.Value) types.List { return types.ListValueMust(diskType, elements) }

func TestKeepStoredElementsByKey(t *testing.T) {
	t.Parallel()

	str, unknown, null := types.StringValue, types.StringUnknown(), types.StringNull()
	noResources := types.ObjectNull(diskResourcesType.AttrTypes)
	stored := disks(
		disk(str("a"), str("10Gi"), str("x"), diskResources(str("2"), str("512Mi"))),
		disk(str("b"), str("20Gi"), str("y"), noResources),
	)

	tests := map[string]struct {
		config, plan, state, want types.List
	}{
		"removed element": {
			config: disks(disk(str("b"), null, null, noResources)),
			plan:   disks(disk(str("b"), unknown, unknown, noResources)),
			state:  stored,
			want:   disks(disk(str("b"), str("20Gi"), unknown, noResources)),
		},
		"reordered elements": {
			config: disks(disk(str("b"), null, null, noResources), disk(str("a"), null, str("z"), noResources)),
			plan:   disks(disk(str("b"), unknown, unknown, noResources), disk(str("a"), unknown, str("z"), noResources)),
			state:  stored,
			want:   disks(disk(str("b"), str("20Gi"), unknown, noResources), disk(str("a"), str("10Gi"), str("z"), noResources)),
		},
		"new element": {
			config: disks(disk(str("c"), null, null, noResources)),
			plan:   disks(disk(str("c"), unknown, unknown, noResources)),
			state:  stored,
			want:   disks(disk(str("c"), unknown, unknown, noResources)),
		},
		"value known after apply": {
			config: disks(disk(str("b"), unknown, null, noResources)),
			plan:   disks(disk(str("b"), unknown, unknown, noResources)),
			state:  stored,
			want:   disks(disk(str("b"), unknown, unknown, noResources)),
		},
		"nested object": {
			config: disks(disk(str("a"), str("10Gi"), str("x"), diskResources(null, str("1Gi")))),
			plan:   disks(disk(str("a"), str("10Gi"), str("x"), diskResources(unknown, str("1Gi")))),
			state:  stored,
			want:   disks(disk(str("a"), str("10Gi"), str("x"), diskResources(str("2"), str("1Gi")))),
		},
		"nested value known after apply": {
			config: disks(disk(str("a"), str("10Gi"), str("x"), diskResources(unknown, str("1Gi")))),
			plan:   disks(disk(str("a"), str("10Gi"), str("x"), diskResources(unknown, str("1Gi")))),
			state:  stored,
			want:   disks(disk(str("a"), str("10Gi"), str("x"), diskResources(unknown, str("1Gi")))),
		},
		"unknown nested object": {
			config: disks(disk(str("a"), str("10Gi"), str("x"), noResources)),
			plan:   disks(disk(str("a"), str("10Gi"), str("x"), types.ObjectUnknown(diskResourcesType.AttrTypes))),
			state:  stored,
			want:   disks(disk(str("a"), str("10Gi"), str("x"), diskResources(str("2"), str("512Mi")))),
		},
		"null stored child stays unknown": {
			config: disks(disk(str("a"), null, str("x"), noResources)),
			plan:   disks(disk(str("a"), unknown, str("x"), noResources)),
			state:  disks(disk(str("a"), null, str("w"), noResources)),
			want:   disks(disk(str("a"), unknown, str("x"), noResources)),
		},
		"child without a default stays unknown": {
			config: disks(disk(str("a"), str("10Gi"), null, noResources)),
			plan:   disks(disk(str("a"), str("10Gi"), unknown, noResources)),
			state:  stored,
			want:   disks(disk(str("a"), str("10Gi"), unknown, noResources)),
		},
		"key matching several stored elements": {
			config: disks(disk(str("a"), null, null, noResources)),
			plan:   disks(disk(str("a"), unknown, unknown, noResources)),
			state:  disks(disk(str("a"), str("1Gi"), str("x"), noResources), disk(str("a"), str("2Gi"), str("y"), noResources)),
			want:   disks(disk(str("a"), unknown, unknown, noResources)),
		},
		"unknown key": {
			config: disks(disk(unknown, null, null, noResources)),
			plan:   disks(disk(unknown, unknown, unknown, noResources)),
			state:  stored,
			want:   disks(disk(unknown, unknown, unknown, noResources)),
		},
		"list left out of the configuration": {
			config: types.ListNull(diskType),
			plan:   types.ListUnknown(diskType),
			state:  stored,
			want:   stored,
		},
		"unknown configuration": {
			config: types.ListUnknown(diskType),
			plan:   types.ListUnknown(diskType),
			state:  stored,
			want:   types.ListUnknown(diskType),
		},
		"nothing stored": {
			config: disks(disk(str("a"), null, null, noResources)),
			plan:   disks(disk(str("a"), unknown, unknown, noResources)),
			state:  types.ListNull(diskType),
			want:   disks(disk(str("a"), unknown, unknown, noResources)),
		},
	}

	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			resp := planmodifier.ListResponse{PlanValue: tt.plan}
			keepStoredElementsByKey([]string{"name"}, "resources", "resources.cpu", "resources.memory", "size").PlanModifyList(context.Background(),
				planmodifier.ListRequest{ConfigValue: tt.config, PlanValue: tt.plan, StateValue: tt.state}, &resp)

			if resp.Diagnostics.HasError() {
				t.Fatalf("diagnostics: %v", resp.Diagnostics)
			}

			if !resp.PlanValue.Equal(tt.want) {
				t.Errorf("plan = %v, want %v", resp.PlanValue, tt.want)
			}
		})
	}
}

func TestKeepStoredElementsByACompositeKey(t *testing.T) {
	t.Parallel()

	routeType := types.ObjectType{AttrTypes: map[string]attr.Type{
		"cidr": types.StringType, "next_hop_ip": types.StringType, "metric": types.Int64Type,
	}}
	route := func(cidr, hop string, metric types.Int64) attr.Value {
		return types.ObjectValueMust(routeType.AttrTypes, map[string]attr.Value{
			"cidr": types.StringValue(cidr), "next_hop_ip": types.StringValue(hop), "metric": metric,
		})
	}

	state := types.ListValueMust(routeType, []attr.Value{
		route("10.0.0.0/8", "192.0.2.1", types.Int64Value(10)),
		route("10.0.0.0/8", "192.0.2.2", types.Int64Value(20)),
	})
	config := types.ListValueMust(routeType, []attr.Value{route("10.0.0.0/8", "192.0.2.2", types.Int64Null())})
	plan := types.ListValueMust(routeType, []attr.Value{route("10.0.0.0/8", "192.0.2.2", types.Int64Unknown())})
	want := types.ListValueMust(routeType, []attr.Value{route("10.0.0.0/8", "192.0.2.2", types.Int64Value(20))})

	resp := planmodifier.ListResponse{PlanValue: plan}
	keepStoredElementsByKey([]string{"cidr", "next_hop_ip"}, "metric").PlanModifyList(context.Background(),
		planmodifier.ListRequest{ConfigValue: config, PlanValue: plan, StateValue: state}, &resp)

	if !resp.PlanValue.Equal(want) {
		t.Errorf("plan = %v, want %v", resp.PlanValue, want)
	}
}

func TestKeepStoredDescendsIntoMapsButNotLists(t *testing.T) {
	t.Parallel()

	str, unknown, null := types.StringValue, types.StringUnknown(), types.StringNull()
	resourceMap := func(entries map[string]attr.Value) types.Map { return types.MapValueMust(diskResourcesType, entries) }
	tests := map[string]struct{ planned, configured, stored, want attr.Value }{
		"map entries match by key": {
			planned:    resourceMap(map[string]attr.Value{"a": diskResources(unknown, str("1Gi")), "b": diskResources(unknown, str("2Gi"))}),
			configured: resourceMap(map[string]attr.Value{"a": diskResources(null, str("1Gi")), "b": diskResources(null, str("2Gi"))}),
			stored:     resourceMap(map[string]attr.Value{"a": diskResources(str("2"), str("512Mi")), "c": diskResources(str("4"), str("1Gi"))}),
			want:       resourceMap(map[string]attr.Value{"a": diskResources(str("2"), str("1Gi")), "b": diskResources(unknown, str("2Gi"))}),
		},
		"map entry known after apply": {
			planned:    types.MapValueMust(types.StringType, map[string]attr.Value{"a": unknown}),
			configured: types.MapValueMust(types.StringType, map[string]attr.Value{"a": unknown}),
			stored:     types.MapValueMust(types.StringType, map[string]attr.Value{"a": str("1")}),
			want:       types.MapValueMust(types.StringType, map[string]attr.Value{"a": unknown}),
		},
		"list elements are left as planned": {
			planned:    types.ListValueMust(diskResourcesType, []attr.Value{diskResources(unknown, str("1Gi"))}),
			configured: types.ListValueMust(diskResourcesType, []attr.Value{diskResources(null, str("1Gi"))}),
			stored:     types.ListValueMust(diskResourcesType, []attr.Value{diskResources(str("2"), str("1Gi"))}),
			want:       types.ListValueMust(diskResourcesType, []attr.Value{diskResources(unknown, str("1Gi"))}),
		},
		"null planned object": {
			planned:    types.ObjectNull(diskResourcesType.AttrTypes),
			configured: types.ObjectNull(diskResourcesType.AttrTypes),
			stored:     diskResources(str("2"), str("1Gi")),
			want:       types.ObjectNull(diskResourcesType.AttrTypes),
		},
	}

	for name, tt := range tests {
		var diags diag.Diagnostics
		if got := keepStoredElementsByKey(nil, "cpu").keepStored(context.Background(), tt.planned, tt.configured, tt.stored, "", &diags); !got.Equal(tt.want) || diags.HasError() {
			t.Errorf("%s: keepStored = %v (%v), want %v", name, got, diags, tt.want)
		}
	}
}

type keepStoredProvider struct{ requiredInConfigProvider }

func (keepStoredProvider) Resources(context.Context) []func() resource.Resource {
	return []func() resource.Resource{
		func() resource.Resource { return keepStoredResource{} },
		func() resource.Resource { return keepStoredBlockResource{} },
	}
}

// keepStoredBlockResource carries a block with the modifiers keepStored emits:
// preset has a schema default, cpu is computed only below the block.
type keepStoredBlockResource struct{ requiredInConfigResource }

func (keepStoredBlockResource) Metadata(_ context.Context, _ resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = "test_block"
}

func (keepStoredBlockResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = rschema.Schema{Attributes: map[string]rschema.Attribute{
		"other": rschema.StringAttribute{Optional: true},
		"resources": rschema.SingleNestedAttribute{
			Optional: true, Computed: true,
			PlanModifiers: []planmodifier.Object{objectplanmodifier.UseNonNullStateForUnknown()},
			Attributes: map[string]rschema.Attribute{
				"cpu": rschema.StringAttribute{Optional: true, Computed: true},
				"preset": rschema.StringAttribute{
					Optional: true, Computed: true,
					PlanModifiers: []planmodifier.String{stringplanmodifier.UseNonNullStateForUnknown()},
				},
			},
		},
	}}
}

func TestKeepStoredBlocksInThePlan(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	block := tftypes.Object{AttributeTypes: map[string]tftypes.Type{"cpu": tftypes.String, "preset": tftypes.String}}
	root := tftypes.Object{AttributeTypes: map[string]tftypes.Type{"other": tftypes.String, "resources": block}}
	resources := func(cpu, preset any) tftypes.Value {
		return tftypes.NewValue(block, map[string]tftypes.Value{
			"cpu": tftypes.NewValue(tftypes.String, cpu), "preset": tftypes.NewValue(tftypes.String, preset),
		})
	}
	object := func(other any, resources tftypes.Value) tftypes.Value {
		return tftypes.NewValue(root, map[string]tftypes.Value{"other": tftypes.NewValue(tftypes.String, other), "resources": resources})
	}
	dynamic := func(value tftypes.Value) *tfprotov6.DynamicValue {
		encoded, err := tfprotov6.NewDynamicValue(root, value)
		if err != nil {
			t.Fatal(err)
		}

		return &encoded
	}

	var schemaResp resource.SchemaResponse
	keepStoredBlockResource{}.Schema(ctx, resource.SchemaRequest{}, &schemaResp)

	prior := object(nil, resources("500m", "s1"))

	tests := map[string]struct{ config, want tftypes.Value }{
		"child without a default left out of a configured block": {
			config: object("x", resources(nil, "s1")),
			want:   object("x", resources(tftypes.UnknownValue, "s1")),
		},
		"child with a default left out of a configured block": {
			config: object("x", resources("500m", nil)),
			want:   object("x", resources("500m", "s1")),
		},
		"block left out": {
			config: object("x", tftypes.NewValue(block, nil)),
			want:   object("x", resources("500m", "s1")),
		},
		"child without a default left out, nothing else changes": {
			config: object(nil, resources(nil, "s1")),
			want:   prior,
		},
	}

	server := providerserver.NewProtocol6(keepStoredProvider{})()

	for name, tt := range tests {
		response, err := server.PlanResourceChange(ctx, &tfprotov6.PlanResourceChangeRequest{
			TypeName: "test_block", PriorState: dynamic(prior), Config: dynamic(tt.config),
			ProposedNewState: dynamic(proposedNewState(ctx, t, schemaResp.Schema, prior, tt.config)),
		})
		if err != nil {
			t.Fatalf("%s: PlanResourceChange: %v", name, err)
		}

		for _, diagnostic := range response.Diagnostics {
			t.Errorf("%s: %s: %s", name, diagnostic.Summary, diagnostic.Detail)
		}

		got, err := response.PlannedState.Unmarshal(root)
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}

		if !got.Equal(tt.want) {
			t.Errorf("%s: planned %v, want %v", name, got, tt.want)
		}
	}
}

type keepStoredResource struct{ requiredInConfigResource }

func (keepStoredResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = rschema.Schema{Attributes: map[string]rschema.Attribute{
		"other": rschema.StringAttribute{Optional: true},
		"disks": rschema.ListNestedAttribute{
			Optional: true, Computed: true,
			PlanModifiers: []planmodifier.List{keepStoredElementsByKey([]string{"name"}, "size")},
			NestedObject: rschema.NestedAttributeObject{Attributes: map[string]rschema.Attribute{
				"name":  rschema.StringAttribute{Required: true},
				"size":  rschema.StringAttribute{Optional: true, Computed: true},
				"label": rschema.StringAttribute{Optional: true, Computed: true},
			}},
		},
	}}
}

func TestKeepStoredElementsInThePlan(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	element := tftypes.Object{AttributeTypes: map[string]tftypes.Type{"name": tftypes.String, "size": tftypes.String, "label": tftypes.String}}
	list := tftypes.List{ElementType: element}
	root := tftypes.Object{AttributeTypes: map[string]tftypes.Type{"other": tftypes.String, "disks": list}}

	disk := func(name string, size, label any) tftypes.Value {
		return tftypes.NewValue(element, map[string]tftypes.Value{
			"name": tftypes.NewValue(tftypes.String, name), "size": tftypes.NewValue(tftypes.String, size),
			"label": tftypes.NewValue(tftypes.String, label),
		})
	}
	object := func(other any, disks tftypes.Value) tftypes.Value {
		return tftypes.NewValue(root, map[string]tftypes.Value{"other": tftypes.NewValue(tftypes.String, other), "disks": disks})
	}
	dynamic := func(value tftypes.Value) *tfprotov6.DynamicValue {
		encoded, err := tfprotov6.NewDynamicValue(root, value)
		if err != nil {
			t.Fatal(err)
		}

		return &encoded
	}

	unknown := tftypes.UnknownValue
	prior := object(nil, tftypes.NewValue(list, []tftypes.Value{disk("a", "10Gi", "l1"), disk("b", "20Gi", "l2")}))

	tests := map[string]struct{ config, want tftypes.Value }{
		"first element removed": {
			config: object("x", tftypes.NewValue(list, []tftypes.Value{disk("b", nil, nil)})),
			want:   object("x", tftypes.NewValue(list, []tftypes.Value{disk("b", "20Gi", unknown)})),
		},
		"elements reordered and one added": {
			config: object("x", tftypes.NewValue(list, []tftypes.Value{disk("b", nil, nil), disk("c", nil, nil), disk("a", nil, nil)})),
			want: object("x", tftypes.NewValue(list, []tftypes.Value{
				disk("b", "20Gi", unknown), disk("c", unknown, unknown), disk("a", "10Gi", unknown),
			})),
		},
		"value known after apply": {
			config: object("x", tftypes.NewValue(list, []tftypes.Value{disk("b", unknown, nil)})),
			want:   object("x", tftypes.NewValue(list, []tftypes.Value{disk("b", unknown, unknown)})),
		},
		"list left out": {
			config: object("x", tftypes.NewValue(list, nil)),
			want:   object("x", tftypes.NewValue(list, []tftypes.Value{disk("a", "10Gi", "l1"), disk("b", "20Gi", "l2")})),
		},
	}

	server := providerserver.NewProtocol6(keepStoredProvider{})()

	for name, tt := range tests {
		response, err := server.PlanResourceChange(ctx, &tfprotov6.PlanResourceChangeRequest{
			TypeName: "test_widget", PriorState: dynamic(prior), ProposedNewState: dynamic(tt.config), Config: dynamic(tt.config),
		})
		if err != nil {
			t.Fatalf("%s: PlanResourceChange: %v", name, err)
		}

		for _, diagnostic := range response.Diagnostics {
			t.Errorf("%s: %s: %s", name, diagnostic.Summary, diagnostic.Detail)
		}

		got, err := response.PlannedState.Unmarshal(root)
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}

		if !got.Equal(tt.want) {
			t.Errorf("%s: planned %v, want %v", name, got, tt.want)
		}
	}
}
