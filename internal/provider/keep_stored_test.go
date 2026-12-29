package provider

import (
	"context"
	"encoding/json"
	"maps"
	"testing"

	"github.com/cockroachdb/errors"
	"github.com/cozystack/terraform-provider-cozystack/internal/client"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/providerserver"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	rschema "github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/objectplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringdefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tfprotov6"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	"k8s.io/apimachinery/pkg/runtime"
	k8sschema "k8s.io/apimachinery/pkg/runtime/schema"
	dynamicfake "k8s.io/client-go/dynamic/fake"
	k8stesting "k8s.io/client-go/testing"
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
		"list left out with nothing stored": {
			config: types.ListNull(diskType),
			plan:   types.ListUnknown(diskType),
			state:  types.ListNull(diskType),
			want:   types.ListUnknown(diskType),
		},
		"list planned null": {
			config: types.ListNull(diskType),
			plan:   types.ListNull(diskType),
			state:  stored,
			want:   types.ListNull(diskType),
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

type keepStoredBlockResource struct{ requiredInConfigResource }

func (keepStoredBlockResource) Metadata(_ context.Context, _ resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = "test_block"
}

func (keepStoredBlockResource) ModifyPlan(ctx context.Context, req resource.ModifyPlanRequest, resp *resource.ModifyPlanResponse) {
	markComputedUnknownOnUpdate(ctx, req, resp)
}

func (keepStoredBlockResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = rschema.Schema{Attributes: map[string]rschema.Attribute{
		"other": rschema.StringAttribute{Optional: true},
		"ready": rschema.BoolAttribute{Computed: true},
		"id": rschema.StringAttribute{
			Computed: true, PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
		},
		"size": rschema.StringAttribute{
			Optional: true, Computed: true,
			PlanModifiers: []planmodifier.String{stringplanmodifier.UseNonNullStateForUnknown()},
		},
		"mode": rschema.StringAttribute{Optional: true, Computed: true, Default: stringdefault.StaticString("fast")},
		"resources": rschema.SingleNestedAttribute{
			Optional: true, Computed: true,
			PlanModifiers: []planmodifier.Object{objectplanmodifier.UseNonNullStateForUnknown()},
			Attributes: map[string]rschema.Attribute{
				"preset": rschema.StringAttribute{
					Optional: true, Computed: true,
					PlanModifiers: []planmodifier.String{stringplanmodifier.UseNonNullStateForUnknown()},
				},
				"cpu":   rschema.StringAttribute{Optional: true, Computed: true, PlanModifiers: []planmodifier.String{clearWhenLeftOut()}},
				"count": rschema.Int64Attribute{Optional: true, Computed: true, PlanModifiers: []planmodifier.Int64{clearWhenLeftOut()}},
				"ratio": rschema.Float64Attribute{Optional: true, Computed: true, PlanModifiers: []planmodifier.Float64{clearWhenLeftOut()}},
				"on":    rschema.BoolAttribute{Optional: true, Computed: true, PlanModifiers: []planmodifier.Bool{clearWhenLeftOut()}},
				"tags": rschema.ListAttribute{
					Optional: true, Computed: true, ElementType: types.StringType,
					PlanModifiers: []planmodifier.List{clearWhenLeftOut()},
				},
				"labels": rschema.MapAttribute{
					Optional: true, Computed: true, ElementType: types.StringType,
					PlanModifiers: []planmodifier.Map{clearWhenLeftOut()},
				},
				"limits": rschema.SingleNestedAttribute{
					Optional: true, Computed: true,
					PlanModifiers: []planmodifier.Object{clearWhenLeftOut()},
					Attributes:    map[string]rschema.Attribute{"iops": rschema.Int64Attribute{Optional: true, Computed: true}},
				},
			},
		},
	}}
}

func TestKeepStoredBlocksInThePlan(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	limits := tftypes.Object{AttributeTypes: map[string]tftypes.Type{"iops": tftypes.Number}}
	block := tftypes.Object{AttributeTypes: map[string]tftypes.Type{
		"preset": tftypes.String, "cpu": tftypes.String, "count": tftypes.Number, "ratio": tftypes.Number, "on": tftypes.Bool,
		"tags": tftypes.List{ElementType: tftypes.String}, "labels": tftypes.Map{ElementType: tftypes.String}, "limits": limits,
	}}
	root := tftypes.Object{AttributeTypes: map[string]tftypes.Type{
		"other": tftypes.String, "ready": tftypes.Bool, "id": tftypes.String, "size": tftypes.String, "mode": tftypes.String,
		"resources": block,
	}}
	str := func(value any) tftypes.Value { return tftypes.NewValue(tftypes.String, value) }
	resources := func(set map[string]tftypes.Value) tftypes.Value {
		values := map[string]tftypes.Value{}
		for name, typ := range block.AttributeTypes {
			values[name] = tftypes.NewValue(typ, nil)
		}

		maps.Copy(values, set)

		return tftypes.NewValue(block, values)
	}
	object := func(set map[string]tftypes.Value) tftypes.Value {
		values := map[string]tftypes.Value{}
		for name, typ := range root.AttributeTypes {
			values[name] = tftypes.NewValue(typ, nil)
		}

		maps.Copy(values, set)

		return tftypes.NewValue(root, values)
	}
	stateOf := func(other any, resources tftypes.Value) tftypes.Value {
		return object(map[string]tftypes.Value{
			"other": str(other), "ready": tftypes.NewValue(tftypes.Bool, false), "id": str("w1"), "size": str("10Gi"),
			"mode": str("fast"), "resources": resources,
		})
	}
	configOf := func(other any, resources tftypes.Value) tftypes.Value {
		return object(map[string]tftypes.Value{"other": str(other), "resources": resources})
	}
	updated := func(other any, resources tftypes.Value) tftypes.Value {
		return object(map[string]tftypes.Value{
			"other": str(other), "ready": tftypes.NewValue(tftypes.Bool, tftypes.UnknownValue), "id": str("w1"),
			"size": str("10Gi"), "mode": str("fast"), "resources": resources,
		})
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

	preset := map[string]tftypes.Value{"preset": str("s1")}
	stored := resources(map[string]tftypes.Value{
		"preset": str("s1"), "cpu": str("500m"),
		"count": tftypes.NewValue(tftypes.Number, 2), "ratio": tftypes.NewValue(tftypes.Number, 0.5),
		"on":     tftypes.NewValue(tftypes.Bool, true),
		"tags":   tftypes.NewValue(tftypes.List{ElementType: tftypes.String}, []tftypes.Value{str("a")}),
		"labels": tftypes.NewValue(tftypes.Map{ElementType: tftypes.String}, map[string]tftypes.Value{"k": str("v")}),
		"limits": tftypes.NewValue(limits, map[string]tftypes.Value{"iops": tftypes.NewValue(tftypes.Number, 100)}),
	})
	cleared := map[string]tftypes.Value{"preset": str("s1")}
	for name, typ := range block.AttributeTypes {
		if name != "preset" {
			cleared[name] = tftypes.NewValue(typ, tftypes.UnknownValue)
		}
	}

	allUnknown := map[string]tftypes.Value{}
	for name, typ := range block.AttributeTypes {
		allUnknown[name] = tftypes.NewValue(typ, tftypes.UnknownValue)
	}

	storedWithoutPreset := func() tftypes.Value {
		var values map[string]tftypes.Value
		if err := stored.As(&values); err != nil {
			t.Fatal(err)
		}

		values = maps.Clone(values)
		values["preset"] = str(nil)

		return tftypes.NewValue(block, values)
	}

	everySet := configuredPrivate(t, "resources.count", "resources.cpu", "resources.labels", "resources.limits", "resources.on",
		"resources.ratio", "resources.tags")
	storedWithCPU := func(cpu tftypes.Value) tftypes.Value {
		var values map[string]tftypes.Value
		if err := stored.As(&values); err != nil {
			t.Fatal(err)
		}

		values = maps.Clone(values)
		values["cpu"] = cpu

		return tftypes.NewValue(block, values)
	}

	tests := map[string]struct {
		prior, config, want tftypes.Value
		private             []byte
	}{
		"children without a default left out of a configured block": {
			prior: stateOf(nil, stored), config: configOf(nil, resources(preset)), want: updated(nil, resources(cleared)),
			private: everySet,
		},
		"children without a default the configuration never set": {
			prior: stateOf(nil, stored), config: configOf(nil, resources(preset)), want: stateOf(nil, stored),
		},
		"children without a default the configuration never set, another attribute changes": {
			prior: stateOf(nil, stored), config: configOf("x", resources(preset)), want: updated("x", stored),
		},
		"only the child the configuration set is cleared": {
			prior: stateOf(nil, stored), config: configOf(nil, resources(preset)), want: updated(nil, storedWithCPU(str(tftypes.UnknownValue))),
			private: configuredPrivate(t, "resources.cpu"),
		},
		"a configured value that differs from state": {
			prior: stateOf(nil, stored), config: configOf(nil, storedWithCPU(str("1"))), want: updated(nil, storedWithCPU(str("1"))),
			private: everySet,
		},
		"block left out with every path recorded": {
			prior: stateOf(nil, stored), config: configOf("x", tftypes.NewValue(block, nil)), want: updated("x", stored),
			private: everySet,
		},
		"stored nulls in a configured block, another attribute changes": {
			prior: stateOf(nil, resources(preset)), config: configOf("x", resources(preset)), want: updated("x", resources(cleared)),
		},
		"child with a default left out of a configured block": {
			prior: stateOf(nil, stored), config: configOf("x", storedWithoutPreset()), want: updated("x", stored),
		},
		"block left out": {
			prior: stateOf(nil, stored), config: configOf("x", tftypes.NewValue(block, nil)), want: updated("x", stored),
		},
		"stored nulls stay null": {
			prior: stateOf(nil, resources(preset)), config: configOf(nil, resources(preset)), want: stateOf(nil, resources(preset)),
		},
		"stored nulls with a schema default on an update a modifier makes": {
			prior: object(map[string]tftypes.Value{
				"ready": tftypes.NewValue(tftypes.Bool, false), "id": str("w1"), "mode": str("fast"),
				"resources": resources(map[string]tftypes.Value{"cpu": str("500m")}),
			}),
			config:  configOf(nil, resources(nil)),
			private: configuredPrivate(t, "resources.cpu"),
			want: object(map[string]tftypes.Value{
				"ready": tftypes.NewValue(tftypes.Bool, tftypes.UnknownValue), "id": str("w1"), "mode": str("fast"),
				"size":      str(tftypes.UnknownValue),
				"resources": resources(allUnknown),
			}),
		},
		"destroy": {
			prior: stateOf(nil, stored), config: tftypes.NewValue(root, nil), want: tftypes.NewValue(root, nil),
		},
	}

	server := providerserver.NewProtocol6(keepStoredProvider{})()

	for name, tt := range tests {
		proposed := tt.config
		if !tt.config.IsNull() {
			proposed = proposedNewState(ctx, t, schemaResp.Schema, tt.prior, tt.config)
		}

		response, err := server.PlanResourceChange(ctx, &tfprotov6.PlanResourceChangeRequest{
			TypeName: "test_block", PriorState: dynamic(tt.prior), Config: dynamic(tt.config), ProposedNewState: dynamic(proposed),
			PriorPrivate: tt.private,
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

// configuredPrivate encodes private state that records the given paths as set
// by the configuration, the way the framework stores it.
func configuredPrivate(t *testing.T, paths ...string) []byte {
	t.Helper()

	value, err := json.Marshal(paths)
	if err != nil {
		t.Fatal(err)
	}

	encoded, err := json.Marshal(map[string][]byte{configuredPathsKey: value})
	if err != nil {
		t.Fatal(err)
	}

	return encoded
}

type recordedPrivate map[string][]byte

func (r recordedPrivate) GetKey(_ context.Context, key string) ([]byte, diag.Diagnostics) {
	return r[key], nil
}

func (r recordedPrivate) SetKey(_ context.Context, key string, value []byte) diag.Diagnostics {
	r[key] = value

	return nil
}

func TestConfiguredPathsAreWritten(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	schemaWith := func(blockModifiers, mapModifiers []planmodifier.String) rschema.Schema {
		return rschema.Schema{Attributes: map[string]rschema.Attribute{
			"other": rschema.StringAttribute{Optional: true},
			"resources": rschema.SingleNestedAttribute{Optional: true, Computed: true, Attributes: map[string]rschema.Attribute{
				"cpu":    rschema.StringAttribute{Optional: true, Computed: true, PlanModifiers: blockModifiers},
				"memory": rschema.StringAttribute{Optional: true, Computed: true, PlanModifiers: blockModifiers},
				"preset": rschema.StringAttribute{Optional: true, Computed: true},
			}},
			"users": rschema.MapNestedAttribute{Optional: true, Computed: true, NestedObject: rschema.NestedAttributeObject{
				Attributes: map[string]rschema.Attribute{"role": rschema.StringAttribute{Optional: true, Computed: true, PlanModifiers: mapModifiers}},
			}},
		}}
	}

	resources := tftypes.Object{AttributeTypes: map[string]tftypes.Type{"cpu": tftypes.String, "memory": tftypes.String, "preset": tftypes.String}}
	user := tftypes.Object{AttributeTypes: map[string]tftypes.Type{"role": tftypes.String}}
	root := tftypes.Object{AttributeTypes: map[string]tftypes.Type{
		"other": tftypes.String, "resources": resources, "users": tftypes.Map{ElementType: user},
	}}
	str := func(value any) tftypes.Value { return tftypes.NewValue(tftypes.String, value) }
	config := tftypes.NewValue(root, map[string]tftypes.Value{
		"other":     str("x"),
		"resources": tftypes.NewValue(resources, map[string]tftypes.Value{"cpu": str("1"), "memory": str(nil), "preset": str("s")}),
		"users": tftypes.NewValue(tftypes.Map{ElementType: user}, map[string]tftypes.Value{
			"alice": tftypes.NewValue(user, map[string]tftypes.Value{"role": str("admin")}),
			"bob":   tftypes.NewValue(user, map[string]tftypes.Value{"role": str(nil)}),
		}),
	})
	clearing := []planmodifier.String{clearWhenLeftOut()}
	other := []planmodifier.String{stringplanmodifier.UseNonNullStateForUnknown()}

	for name, tt := range map[string]struct {
		schema rschema.Schema
		want   string
	}{
		"below a block and a map": {schema: schemaWith(clearing, clearing), want: `["resources.cpu","users[\"alice\"].role"]`},
		"below a block only":      {schema: schemaWith(clearing, other), want: `["resources.cpu"]`},
		"below a map only":        {schema: schemaWith(other, clearing), want: `["users[\"alice\"].role"]`},
		"another modifier":        {schema: schemaWith(other, other)},
	} {
		recorded := recordedPrivate{}

		var diags diag.Diagnostics

		writeConfiguredPaths(ctx, tfsdk.Config{Schema: tt.schema, Raw: config}, recorded, &diags)

		if got := string(recorded[configuredPathsKey]); got != tt.want || len(recorded) > 0 && tt.want == "" || diags.HasError() {
			t.Errorf("%s: recorded %v (%v), want %s", name, recorded, diags, tt.want)
		}
	}
}

// clearingModel is a minimal model over a schema with one clearWhenLeftOut
// attribute, to run createOrUpdate without an opted-in Kind.
type clearingModel struct {
	Name     types.String `tfsdk:"name"`
	Settings types.Object `tfsdk:"settings"`
}

func (m *clearingModel) identity() (string, string) { return "tenant-root", m.Name.ValueString() }

func (m *clearingModel) expand(context.Context) (*client.Application, diag.Diagnostics) {
	return &client.Application{Name: m.Name.ValueString(), Namespace: "tenant-root", Spec: map[string]any{}}, nil
}

func (m *clearingModel) flatten(app *client.Application) diag.Diagnostics {
	m.Name = types.StringValue(app.Name)

	return nil
}

func (m *clearingModel) waitConfig() (types.Bool, types.String) {
	return types.BoolValue(false), types.StringNull()
}

func clearingSchema() rschema.Schema {
	return rschema.Schema{Attributes: map[string]rschema.Attribute{
		"name": rschema.StringAttribute{Required: true},
		"settings": rschema.SingleNestedAttribute{Optional: true, Computed: true, Attributes: map[string]rschema.Attribute{
			"cpu": rschema.StringAttribute{Optional: true, Computed: true, PlanModifiers: []planmodifier.String{clearWhenLeftOut()}},
		}},
	}}
}

// clearingResource is appResource over clearingModel with a preset client.
type clearingResource struct {
	*appResource[clearingModel, *clearingModel]
}

func (clearingResource) Configure(context.Context, resource.ConfigureRequest, *resource.ConfigureResponse) {
}

type clearingProvider struct {
	requiredInConfigProvider

	api *client.Client
}

func (p clearingProvider) Resources(context.Context) []func() resource.Resource {
	return []func() resource.Resource{func() resource.Resource {
		return clearingResource{&appResource[clearingModel, *clearingModel]{
			res: client.TCPBalancerResource(), typeSuffix: "clearing", schemaFunc: clearingSchema, client: p.api,
		}}
	}}
}

func TestApplyRecordsWhatTheConfigurationSets(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	settings := tftypes.Object{AttributeTypes: map[string]tftypes.Type{"cpu": tftypes.String}}
	root := tftypes.Object{AttributeTypes: map[string]tftypes.Type{"name": tftypes.String, "settings": settings}}
	object := func(cpu any) tftypes.Value {
		return tftypes.NewValue(root, map[string]tftypes.Value{
			"name":     tftypes.NewValue(tftypes.String, "lb"),
			"settings": tftypes.NewValue(settings, map[string]tftypes.Value{"cpu": tftypes.NewValue(tftypes.String, cpu)}),
		})
	}
	dynamic := func(value tftypes.Value) *tfprotov6.DynamicValue {
		encoded, err := tfprotov6.NewDynamicValue(root, value)
		if err != nil {
			t.Fatal(err)
		}

		return &encoded
	}
	recorded := func(private []byte) string {
		var data map[string][]byte
		if err := json.Unmarshal(private, &data); err != nil {
			t.Fatal(err)
		}

		return string(data[configuredPathsKey])
	}

	server := providerserver.NewProtocol6(clearingProvider{api: installationDefaultsClient(client.TCPBalancerResource(), nil)})()
	absent := tftypes.NewValue(root, nil)

	planned, err := server.PlanResourceChange(ctx, &tfprotov6.PlanResourceChangeRequest{
		TypeName: "test_clearing", PriorState: dynamic(absent), ProposedNewState: dynamic(object("1")), Config: dynamic(object("1")),
	})
	if err != nil || len(planned.Diagnostics) > 0 {
		t.Fatalf("plan create: %v %v", err, planned.Diagnostics)
	}

	created, err := server.ApplyResourceChange(ctx, &tfprotov6.ApplyResourceChangeRequest{
		TypeName: "test_clearing", PriorState: dynamic(absent), PlannedState: planned.PlannedState,
		Config: dynamic(object("1")), PlannedPrivate: planned.PlannedPrivate,
	})
	if err != nil || len(created.Diagnostics) > 0 {
		t.Fatalf("apply create: %v %v", err, created.Diagnostics)
	}

	if got, want := recorded(created.Private), `["settings.cpu"]`; got != want {
		t.Errorf("create recorded %s, want %s", got, want)
	}

	updated, err := server.ApplyResourceChange(ctx, &tfprotov6.ApplyResourceChangeRequest{
		TypeName: "test_clearing", PriorState: created.NewState, PlannedState: dynamic(object("500m")),
		Config: dynamic(object(nil)), PlannedPrivate: created.Private,
	})
	if err != nil || len(updated.Diagnostics) > 0 {
		t.Fatalf("apply update: %v %v", err, updated.Diagnostics)
	}

	if got, want := recorded(updated.Private), "null"; got != want {
		t.Errorf("update recorded %s, want %s", got, want)
	}
}

func TestConfiguredPathsAreEncodedSorted(t *testing.T) {
	t.Parallel()

	encoded, err := encodeConfiguredPaths([]string{"block.c", "block.b", "block.a"})
	if want := `["block.a","block.b","block.c"]`; string(encoded) != want || err != nil {
		t.Errorf("encoded %s (%v), want %s", encoded, err, want)
	}
}

func TestCreateOrUpdateRecordsTheConfiguredPathsOnceTheObjectIsWritten(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	res := client.TCPBalancerResource()
	schema := clearingSchema()
	settings := tftypes.Object{AttributeTypes: map[string]tftypes.Type{"cpu": tftypes.String}}
	root := tftypes.Object{AttributeTypes: map[string]tftypes.Type{"name": tftypes.String, "settings": settings}}
	raw := tftypes.NewValue(root, map[string]tftypes.Value{
		"name":     tftypes.NewValue(tftypes.String, "lb"),
		"settings": tftypes.NewValue(settings, map[string]tftypes.Value{"cpu": tftypes.NewValue(tftypes.String, "1")}),
	})

	refusing := func() *client.Client {
		gvr := k8sschema.GroupVersionResource{Group: "apps.cozystack.io", Version: "v1alpha1", Resource: res.Resource}
		dyn := dynamicfake.NewSimpleDynamicClientWithCustomListKinds(runtime.NewScheme(), map[k8sschema.GroupVersionResource]string{gvr: res.Kind + "List"})
		dyn.PrependReactor("create", res.Resource, func(k8stesting.Action) (bool, runtime.Object, error) {
			return true, nil, errors.New("refused")
		})

		return client.New(dyn)
	}

	for name, tt := range map[string]struct {
		api  *client.Client
		want string
	}{
		"written":     {api: installationDefaultsClient(res, nil), want: `["settings.cpu"]`},
		"not written": {api: refusing()},
	} {
		recorded := recordedPrivate{}
		state := tfsdk.State{Schema: schema, Raw: tftypes.NewValue(root, nil)}

		var diags diag.Diagnostics

		createOrUpdate[clearingModel](ctx, tt.api, res, true, tfsdk.Config{Schema: schema, Raw: raw},
			tfsdk.Plan{Schema: schema, Raw: raw}, &state, recorded, &diags)

		if got := string(recorded[configuredPathsKey]); got != tt.want || len(recorded) > 0 && tt.want == "" {
			t.Errorf("%s: recorded %v (%v), want %s", name, recorded, diags, tt.want)
		}
	}
}
