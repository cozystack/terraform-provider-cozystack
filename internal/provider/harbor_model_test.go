package provider

import (
	"context"
	"maps"
	"math"
	"reflect"
	"slices"
	"testing"

	"github.com/cozystack/cozystack/api/apps/v1alpha1/harbor"
	"github.com/cozystack/terraform-provider-cozystack/internal/client"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/path"
	rschema "github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
)

func harborStringList(items ...string) types.List {
	elements := make([]attr.Value, 0, len(items))
	for _, item := range items {
		elements = append(elements, types.StringValue(item))
	}

	return types.ListValueMust(types.StringType, elements)
}

func fullHarborModel() harborModel {
	return harborModel{
		Name:         types.StringValue("registry"),
		Namespace:    types.StringValue("tenant-root"),
		Host:         types.StringValue("registry.example.com"),
		StorageClass: types.StringValue(""),

		ManagementWhitelist: harborStringList("192.0.2.0/24"),
		Nginx:               harborComponent(types.Int64Value(2)),
		Portal:              harborComponent(types.Int64Value(2)),
		Core:                harborComponent(types.Int64Value(2)),
		Registry:            harborComponent(types.Int64Value(2)),

		SchedulingClass: types.StringValue("gpu-west"),
	}
}

func TestHarborExpand_OmitsEmptyHost(t *testing.T) {
	t.Parallel()

	model := fullHarborModel()
	model.Host = types.StringValue("")

	got, diags := model.expand(context.Background())
	if diags.HasError() {
		t.Fatalf("expand diagnostics: %v", diags)
	}

	if _, ok := got.Spec[attrHost]; ok {
		t.Errorf("host key present for empty host, want omitted")
	}
}

func TestHarborExpand_Host(t *testing.T) {
	t.Parallel()

	model := fullHarborModel()

	got, diags := model.expand(context.Background())
	if diags.HasError() {
		t.Fatalf("expand diagnostics: %v", diags)
	}

	if got.Spec[attrHost] != "registry.example.com" {
		t.Errorf("host = %v, want registry.example.com", got.Spec[attrHost])
	}
}

func TestHarborFlatten_RoundTrip(t *testing.T) {
	t.Parallel()

	app := &client.Application{
		Name:      "registry",
		Namespace: "tenant-root",
		Spec: map[string]any{
			"host":         "registry.example.com",
			"storageClass": "fast",
		},
		Status: client.ApplicationStatus{Version: "1.0.0", Ready: true},
	}

	var model harborModel

	if diags := model.flatten(app); diags.HasError() {
		t.Fatalf("flatten diagnostics: %v", diags)
	}

	if model.Host.ValueString() != "registry.example.com" {
		t.Errorf("host = %q, want registry.example.com", model.Host.ValueString())
	}

	if model.StorageClass.ValueString() != "fast" {
		t.Errorf("storage_class = %q, want fast", model.StorageClass.ValueString())
	}
}

func TestHarborExpandKeysMatchConfigSpec(t *testing.T) {
	t.Parallel()

	model := fullHarborModel()

	got, diags := model.expand(context.Background())
	if diags.HasError() {
		t.Fatalf("expand diagnostics: %v", diags)
	}

	assertManagedKeys(t, got.Spec, client.HarborResource())
	assertSpecCoverage(t, got.Spec, harbor.ConfigSpec{},
		"core.resources", "core.resourcesPreset", "registry.resources", "registry.resourcesPreset",
		"jobservice", "trivy", "database", "redis",
	)
}

func TestHarborExpand_ManagementWhitelist(t *testing.T) {
	t.Parallel()

	tests := map[string]struct {
		value   types.List
		want    []any
		present bool
	}{
		"null":      {value: types.ListNull(types.StringType)},
		"unknown":   {value: types.ListUnknown(types.StringType)},
		"empty":     {value: types.ListValueMust(types.StringType, nil), want: []any{}, present: true},
		"populated": {value: harborStringList("192.0.2.0/24", "2001:db8::/32"), want: []any{"192.0.2.0/24", "2001:db8::/32"}, present: true},
	}

	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			model := fullHarborModel()
			model.ManagementWhitelist = tt.value

			got, diags := model.expand(context.Background())
			if diags.HasError() {
				t.Fatalf("expand diagnostics: %v", diags)
			}

			value, ok := got.Spec["managementWhitelist"]
			if ok != tt.present || (ok && !reflect.DeepEqual(value, tt.want)) {
				t.Errorf("managementWhitelist = %#v (present %v), want %#v (present %v)", value, ok, tt.want, tt.present)
			}
		})
	}

	model := fullHarborModel()
	model.ManagementWhitelist = types.ListValueMust(types.StringType, []attr.Value{types.StringNull()})

	if _, diags := model.expand(context.Background()); !diags.HasError() {
		t.Errorf("expand of a list with a null entry returned no error")
	}
}

func TestHarborFlatten_ManagementWhitelist(t *testing.T) {
	t.Parallel()

	tests := map[string]struct {
		spec map[string]any
		want types.List
	}{
		"absent":    {spec: map[string]any{}, want: types.ListNull(types.StringType)},
		"empty":     {spec: map[string]any{"managementWhitelist": []any{}}, want: types.ListValueMust(types.StringType, []attr.Value{})},
		"populated": {spec: map[string]any{"managementWhitelist": []any{"192.0.2.0/24"}}, want: harborStringList("192.0.2.0/24")},
	}

	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			var model harborModel

			if diags := model.flatten(&client.Application{Spec: tt.spec}); diags.HasError() {
				t.Fatalf("flatten diagnostics: %v", diags)
			}

			if !model.ManagementWhitelist.Equal(tt.want) {
				t.Errorf("management_whitelist = %v, want %v", model.ManagementWhitelist, tt.want)
			}
		})
	}
}

// The coverage guard treats a slice as a leaf.
func TestHarborManagementWhitelistElementType(t *testing.T) {
	t.Parallel()

	if got := reflect.TypeFor[[]string](); reflect.TypeOf(harbor.ConfigSpec{}.ManagementWhitelist) != got {
		t.Errorf("ConfigSpec.ManagementWhitelist is %v, want %v",
			reflect.TypeOf(harbor.ConfigSpec{}.ManagementWhitelist), got)
	}
}

func TestHarborSchema_ServerDefaultedAttributes(t *testing.T) {
	t.Parallel()

	attributes := harborSchema().Attributes

	list, ok := attributes["management_whitelist"].(rschema.ListAttribute)
	if !ok {
		t.Fatalf("management_whitelist is %T, want a list attribute", attributes["management_whitelist"])
	}

	if !list.Optional || !list.Computed || list.Default != nil || len(list.PlanModifiers) != 0 ||
		list.ElementType != types.StringType {
		t.Errorf("management_whitelist optional=%v computed=%v default=%v modifiers=%d element=%v, "+
			"want optional and computed strings with no default or modifier",
			list.Optional, list.Computed, list.Default, len(list.PlanModifiers), list.ElementType)
	}
}

func TestHarborModelFitsBothSchemas(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	model := fullHarborModel()

	dataSource := harborDataSourceSchema()
	dataSourceState := tfsdk.State{Schema: dataSource, Raw: tftypes.NewValue(dataSource.Type().TerraformType(ctx), nil)}

	if diags := dataSourceState.Set(ctx, &model); diags.HasError() {
		t.Fatalf("data source state.Set: %v", diags)
	}

	resource := harborSchema()
	resourceState := tfsdk.State{Schema: resource, Raw: tftypes.NewValue(resource.Type().TerraformType(ctx), nil)}

	if diags := resourceState.Set(ctx, &harborResourceModel{harborModel: model}); diags.HasError() {
		t.Fatalf("resource state.Set: %v", diags)
	}
}

var harborComponentKeys = []string{"nginx", "portal", "core", "registry"}

func harborComponent(replicas types.Int64) types.Object {
	return types.ObjectValueMust(harborComponentObjectType(), map[string]attr.Value{attrReplicas: replicas})
}

func TestHarborExpand_ComponentReplicas(t *testing.T) {
	t.Parallel()

	tests := map[string]struct {
		block types.Object
		want  any
	}{
		"null block":       {block: types.ObjectNull(harborComponentObjectType())},
		"unknown block":    {block: types.ObjectUnknown(harborComponentObjectType())},
		"null replicas":    {block: harborComponent(types.Int64Null())},
		"unknown replicas": {block: harborComponent(types.Int64Unknown())},
		"set":              {block: harborComponent(types.Int64Value(3)), want: map[string]any{attrReplicas: int64(3)}},
	}

	for _, key := range harborComponentKeys {
		for name, tt := range tests {
			t.Run(key+"/"+name, func(t *testing.T) {
				t.Parallel()

				model := fullHarborModel()
				*model.components()[key] = tt.block

				got, diags := model.expand(context.Background())
				if diags.HasError() {
					t.Fatalf("expand diagnostics: %v", diags)
				}

				value, ok := got.Spec[key]
				if ok != (tt.want != nil) || (ok && !reflect.DeepEqual(value, tt.want)) {
					t.Errorf("%s = %#v (present %v), want %#v", key, value, ok, tt.want)
				}
			})
		}
	}
}

func TestHarborFlatten_ComponentReplicas(t *testing.T) {
	t.Parallel()

	tests := map[string]struct {
		block any
		want  types.Object
	}{
		"absent":           {want: types.ObjectNull(harborComponentObjectType())},
		"without replicas": {block: map[string]any{"resourcesPreset": "t1.small"}, want: harborComponent(types.Int64Null())},
		"int64":            {block: map[string]any{attrReplicas: int64(1)}, want: harborComponent(types.Int64Value(1))},
		"float64": {
			block: map[string]any{attrReplicas: float64(3), "resources": map[string]any{}, "resourcesPreset": "t1.small"},
			want:  harborComponent(types.Int64Value(3)),
		},
	}

	for _, key := range harborComponentKeys {
		for name, tt := range tests {
			t.Run(key+"/"+name, func(t *testing.T) {
				t.Parallel()

				spec := map[string]any{}
				if tt.block != nil {
					spec[key] = tt.block
				}

				var model harborModel

				if diags := model.flatten(&client.Application{Spec: spec}); diags.HasError() {
					t.Fatalf("flatten diagnostics: %v", diags)
				}

				if got := *model.components()[key]; !got.Equal(tt.want) {
					t.Errorf("%s = %v, want %v", key, got, tt.want)
				}
			})
		}
	}
}

func TestHarborComponentReplicas_EachBlockToItsKey(t *testing.T) {
	t.Parallel()

	model := fullHarborModel()
	model.Nginx = harborComponent(types.Int64Value(2))
	model.Portal = harborComponent(types.Int64Value(3))
	model.Core = harborComponent(types.Int64Value(4))
	model.Registry = harborComponent(types.Int64Value(5))

	got, diags := model.expand(context.Background())
	if diags.HasError() {
		t.Fatalf("expand diagnostics: %v", diags)
	}

	for key, want := range map[string]int64{"nginx": 2, "portal": 3, "core": 4, "registry": 5} {
		if block := got.Spec[key]; !reflect.DeepEqual(block, map[string]any{attrReplicas: want}) {
			t.Errorf("%s = %#v, want replicas %d", key, block, want)
		}
	}

	var read harborModel

	if diags := read.flatten(got); diags.HasError() {
		t.Fatalf("flatten diagnostics: %v", diags)
	}

	for name, pair := range map[string][2]types.Object{
		"nginx": {read.Nginx, model.Nginx}, "portal": {read.Portal, model.Portal},
		"core": {read.Core, model.Core}, "registry": {read.Registry, model.Registry},
	} {
		if !pair[0].Equal(pair[1]) {
			t.Errorf("%s = %v after flatten, want %v", name, pair[0], pair[1])
		}
	}
}

func TestHarborSchema_ComponentReplicas(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	found := []string{}

	for name, attribute := range harborSchema().Attributes {
		block, ok := attribute.(rschema.SingleNestedAttribute)
		if !ok {
			continue
		}

		replicas, ok := block.Attributes[attrReplicas].(rschema.Int64Attribute)
		if !ok {
			continue
		}

		found = append(found, name)

		if !block.Optional || !block.Computed || block.Default != nil || len(block.PlanModifiers) != 0 {
			t.Errorf("%s must be optional and computed with no default or modifier", name)
		}

		if !replicas.Optional || !replicas.Computed || replicas.Default != nil || len(replicas.PlanModifiers) != 0 {
			t.Errorf("%s.replicas must be optional and computed with no default or modifier", name)
		}

		for value, valid := range map[int64]bool{0: false, 1: true, math.MaxInt32: true, math.MaxInt32 + 1: false} {
			var resp validator.Int64Response

			for _, check := range replicas.Validators {
				check.ValidateInt64(ctx, validator.Int64Request{
					Path: path.Root(name).AtName(attrReplicas), ConfigValue: types.Int64Value(value),
				}, &resp)
			}

			if resp.Diagnostics.HasError() == valid {
				t.Errorf("%s.replicas = %d: accepted %v, want %v", name, value, !resp.Diagnostics.HasError(), valid)
			}
		}
	}

	slices.Sort(found)

	if want := slices.Sorted(slices.Values(harborComponentKeys)); !slices.Equal(found, want) {
		t.Errorf("blocks with replicas = %v, want %v", found, want)
	}

	if got := slices.Sorted(maps.Keys((&harborModel{}).components())); !slices.Equal(got, found) {
		t.Errorf("model components = %v, want %v", got, found)
	}
}

func TestHarborRemovedValuesOnPlan(t *testing.T) {
	t.Parallel()

	for name, otherChange := range map[string]bool{"no other change": false, "another attribute changes": true} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			ctx := context.Background()

			prior := &harborResourceModel{
				harborModel:  fullHarborModel(),
				WaitForReady: types.BoolValue(false),
				WaitTimeout:  types.StringValue("10m"),
			}
			prior.ID = types.StringValue("tenant-root/registry")
			prior.Ready = types.BoolValue(true)
			prior.ChartVersion = types.StringValue("1.0.0")
			prior.UID = types.StringValue("uid-1")

			config := *prior
			config.ID, config.UID, config.ChartVersion = types.StringNull(), types.StringNull(), types.StringNull()
			config.Ready = types.BoolNull()
			config.ManagementWhitelist = types.ListNull(types.StringType)
			config.Core = types.ObjectNull(harborComponentObjectType())

			if otherChange {
				config.WaitTimeout = types.StringValue("20m")
			}

			var planned harborResourceModel
			if diags := planUpdate(t, "cozystack_harbor", harborSchema(), prior, &config).Get(ctx, &planned); diags.HasError() {
				t.Fatalf("plan.Get: %v", diags)
			}

			if !otherChange {
				if !planned.ManagementWhitelist.Equal(prior.ManagementWhitelist) || !planned.Core.Equal(prior.Core) {
					t.Errorf("planned whitelist %v and core %v, want the stored values", planned.ManagementWhitelist, planned.Core)
				}

				return
			}

			app, diags := planned.expand(ctx)
			if diags.HasError() {
				t.Fatalf("expand: %v", diags)
			}

			for _, key := range []string{specManagementWhitelist, "core"} {
				if got, ok := app.Spec[key]; ok {
					t.Errorf("%s = %#v on the wire, want the key left out", key, got)
				}
			}
		})
	}
}
