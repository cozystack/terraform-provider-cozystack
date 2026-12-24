package provider

import (
	"context"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/cozystack/cozystack/api/apps/v1alpha1/vminstance"
	"github.com/cozystack/terraform-provider-cozystack/internal/client"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	rschema "github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/runtime/schema"
	dynamicfake "k8s.io/client-go/dynamic/fake"
	clienttesting "k8s.io/client-go/testing"
)

func vminstanceBlock(values map[string]attr.Value, names ...string) types.Object {
	return schemaBlock(vminstanceSchema(), values, names...)
}

func vminstanceObjects(name string, elements ...map[string]attr.Value) types.List {
	return schemaObjects(vminstanceSchema(), name, elements...)
}

func vminstanceNames(name string, values ...string) types.List {
	elements := make([]map[string]attr.Value, 0, len(values))
	for _, value := range values {
		elements = append(elements, map[string]attr.Value{"name": types.StringValue(value)})
	}

	return vminstanceObjects(name, elements...)
}

func fullVMInstanceModel() vminstanceModel {
	model := vminstanceModel{
		Name:            types.StringValue("vm"),
		Namespace:       types.StringValue("tenant-root"),
		SchedulingClass: types.StringValue("gpu-west"),
		vminstanceSpec: vminstanceSpec{
			CloudInit:     types.StringValue("#cloud-config"),
			CloudInitSeed: types.StringValue("seed-1"),
			CPUModel:      types.StringValue("host-model"),
			Disks: vminstanceObjects("disks",
				map[string]attr.Value{"name": types.StringValue("os"), "bus": types.StringValue("virtio"), "boot_order": types.Int64Value(2)},
				map[string]attr.Value{"name": types.StringValue("iso"), "bus": types.StringValue("sata"), "boot_order": types.Int64Value(1)},
			),
			External:          types.BoolValue(true),
			ExternalAllowIcmp: types.BoolValue(false),
			ExternalMethod:    types.StringValue("WholeIP"),
			ExternalPorts:     types.ListValueMust(types.Int64Type, []attr.Value{types.Int64Value(22), types.Int64Value(443)}),
			Firmware: vminstanceBlock(map[string]attr.Value{
				"bootloader": types.StringValue("uefi"), "efi_persistent": types.BoolValue(true), "secure_boot": types.BoolValue(true),
			}, "firmware"),
			Gpus:            vminstanceNames("gpus", "nvidia.com/A10", "nvidia.com/L4"),
			InstanceProfile: types.StringValue("ubuntu"),
			InstanceType:    types.StringValue("u1.large"),
			NetplanDhcp:     types.BoolValue(true),
			Networks:        vminstanceNames("networks", "vpc-a", "vpc-b"),
			Resources: vminstanceBlock(map[string]attr.Value{
				"cpu": types.StringValue("2"), "memory": types.StringValue("4Gi"), "sockets": types.StringValue("1"),
			}, "resources"),
			RouteTable:  types.StringValue("workers"),
			RunStrategy: types.StringValue("Halted"),
			SSHKeys:     types.ListValueMust(types.StringType, []attr.Value{types.StringValue("ssh-ed25519 AAAA1"), types.StringValue("ssh-ed25519 AAAA2")}),
		},
	}
	withTypedNullsIn(context.Background(), vminstanceSchema(), &model)

	return model
}

func fullVMInstanceSpec() map[string]any {
	return map[string]any{
		"cloudInit":     "#cloud-config",
		"cloudInitSeed": "seed-1",
		"cpuModel":      "host-model",
		"disks": []any{
			map[string]any{"name": "os", "bus": "virtio", "bootOrder": int64(2)},
			map[string]any{"name": "iso", "bus": "sata", "bootOrder": int64(1)},
		},
		"external":          true,
		"externalAllowICMP": false,
		"externalMethod":    "WholeIP",
		"externalPorts":     []any{int64(22), int64(443)},
		"firmware":          map[string]any{"bootloader": "uefi", "efiPersistent": true, "secureBoot": true},
		"gpus":              []any{map[string]any{"name": "nvidia.com/A10"}, map[string]any{"name": "nvidia.com/L4"}},
		"instanceProfile":   "ubuntu",
		"instanceType":      "u1.large",
		"netplanDhcp":       true,
		"networks":          []any{map[string]any{"name": "vpc-a"}, map[string]any{"name": "vpc-b"}},
		"resources":         map[string]any{"cpu": "2", "memory": "4Gi", "sockets": "1"},
		"routeTable":        "workers",
		"runStrategy":       "Halted",
		"sshKeys":           []any{"ssh-ed25519 AAAA1", "ssh-ed25519 AAAA2"},
		"schedulingClass":   "gpu-west",
	}
}

func TestVMInstanceExpand(t *testing.T) {
	t.Parallel()

	model := fullVMInstanceModel()

	got, diags := model.expand(context.Background())
	if diags.HasError() {
		t.Fatalf("expand diagnostics: %v", diags)
	}

	if want := fullVMInstanceSpec(); !reflect.DeepEqual(got.Spec, want) {
		t.Errorf("spec = %#v, want %#v", got.Spec, want)
	}
}

func TestVMInstanceFlatten_RoundTrip(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	want := fullVMInstanceModel()

	var model vminstanceModel

	app := &client.Application{Name: "vm", Namespace: "tenant-root", Spec: fullVMInstanceSpec()}
	if diags := model.flatten(app); diags.HasError() {
		t.Fatalf("flatten diagnostics: %v", diags)
	}

	if !model.SchedulingClass.Equal(want.SchedulingClass) {
		t.Errorf("scheduling_class = %v, want %v", model.SchedulingClass, want.SchedulingClass)
	}

	got, diags := model.expand(ctx)
	if diags.HasError() {
		t.Fatalf("expand diagnostics: %v", diags)
	}

	if !reflect.DeepEqual(got.Spec, app.Spec) {
		t.Errorf("spec after a round trip = %#v, want %#v", got.Spec, app.Spec)
	}
}

func TestVMInstanceFlattenReportsAValueOfAnotherType(t *testing.T) {
	t.Parallel()

	var model vminstanceModel

	app := &client.Application{Name: "vm", Namespace: "tenant-root", Spec: map[string]any{"externalPorts": []any{"22"}}}
	if diags := model.flatten(app); !diags.HasError() {
		t.Errorf("no error for externalPorts %v", app.Spec["externalPorts"])
	}
}

func TestVMInstanceExpandKeysMatchConfigSpec(t *testing.T) {
	t.Parallel()

	model := fullVMInstanceModel()

	got, diags := model.expand(context.Background())
	if diags.HasError() {
		t.Fatalf("expand diagnostics: %v", diags)
	}

	assertManagedKeys(t, got.Spec, client.VMInstanceResource())
	assertSpecCoverage(t, got.Spec, vminstance.ConfigSpec{}, "subnets")

	for key, element := range map[string]any{"disks": vminstance.Disk{}, "networks": vminstance.Network{}, "gpus": vminstance.GPU{}} {
		entries, _ := got.Spec[key].([]any)
		for _, entry := range entries {
			fields, _ := entry.(map[string]any)
			assertSpecCoverage(t, fields, element)
		}
	}
}

func storedVMInstance() *vminstanceResourceModel {
	prior := &vminstanceResourceModel{
		vminstanceModel: fullVMInstanceModel(),
		WaitForReady:    types.BoolValue(false),
		WaitTimeout:     types.StringValue("10m"),
	}
	prior.ID = types.StringValue("tenant-root/vm")
	prior.Ready = types.BoolValue(true)
	prior.ChartVersion = types.StringValue("1.0.0")
	prior.UID = types.StringValue("uid-1")

	return prior
}

// withoutVMInstanceSpecValues is the stored object's configuration after every
// computed generated spec attribute is removed from it.
func withoutVMInstanceSpecValues(prior *vminstanceResourceModel) *vminstanceResourceModel {
	config := *prior
	config.ID, config.UID, config.ChartVersion = types.StringNull(), types.StringNull(), types.StringNull()
	config.Ready = types.BoolNull()
	config.IPAddress, config.IPAddresses = types.StringNull(), types.ListNull(types.StringType)

	withoutComputedValues(vminstanceSchema(), &config.vminstanceSpec)
	withTypedNullsIn(context.Background(), vminstanceSchema(), &config.vminstanceModel)

	return &config
}

func TestVMInstanceRemovedValuesPlanNoChange(t *testing.T) {
	t.Parallel()

	for name, prior := range map[string]*vminstanceResourceModel{
		"every value set":                 storedVMInstance(),
		"the old provider's defaults set": storedVMInstanceWithOldDefaults(),
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			plan, replace := planUpdateReplacing(t, "cozystack_vminstance", vminstanceSchema(), prior, withoutVMInstanceSpecValues(prior))

			if want := modelRaw(context.Background(), t, vminstanceSchema(), prior); !plan.Raw.Equal(want) {
				t.Errorf("planned %v, want the stored object %v", plan.Raw, want)
			}

			if len(replace) > 0 {
				t.Errorf("replacement planned for %v", replace)
			}
		})
	}
}

// storedVMInstanceWithOldDefaults is an object the previous provider created
// with every attribute it defaulted left unset, after a refresh.
func storedVMInstanceWithOldDefaults() *vminstanceResourceModel {
	prior := storedVMInstance()
	prior.CloudInit, prior.CloudInitSeed, prior.CPUModel = types.StringValue(""), types.StringValue(""), types.StringValue("")
	prior.External, prior.ExternalAllowIcmp = types.BoolValue(false), types.BoolValue(true)
	prior.ExternalMethod = types.StringValue("PortList")
	prior.ExternalPorts = types.ListValueMust(types.Int64Type, []attr.Value{types.Int64Value(22)})
	prior.InstanceProfile, prior.InstanceType = types.StringValue("ubuntu"), types.StringValue("u1.medium")
	prior.RunStrategy = types.StringValue("Always")

	return prior
}

func TestVMInstanceUpdateSendsTheStoredValues(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	prior := storedVMInstance()
	config := withoutVMInstanceSpecValues(prior)
	config.WaitTimeout = types.StringValue("20m")

	var planned vminstanceResourceModel
	if diags := planUpdate(t, "cozystack_vminstance", vminstanceSchema(), prior, config).Get(ctx, &planned); diags.HasError() {
		t.Fatalf("plan.Get: %v", diags)
	}

	app, diags := planned.expand(ctx)
	if diags.HasError() {
		t.Fatalf("expand: %v", diags)
	}

	if want := fullVMInstanceSpec(); !reflect.DeepEqual(app.Spec, want) {
		t.Errorf("spec = %#v, want the stored values %#v", app.Spec, want)
	}
}

func TestVMInstanceConfiguredBlocksOnUpdate(t *testing.T) {
	t.Parallel()

	for name, otherChange := range map[string]bool{"nothing else changes": false, "another attribute changes": true} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			ctx := context.Background()
			prior := storedVMInstance()
			config := withoutVMInstanceSpecValues(prior)
			withBlocksLeftOut(vminstanceSchema(), &config.vminstanceSpec, &prior.vminstanceSpec)

			if otherChange {
				config.WaitTimeout = types.StringValue("20m")
			}

			private := recordedConfiguration(t, vminstanceSchema(), prior)

			plan, _ := planUpdateWithPrivate(t, "cozystack_vminstance", vminstanceSchema(), prior, config, private)
			if plan.Raw.Equal(modelRaw(ctx, t, vminstanceSchema(), prior)) {
				t.Fatal("no update planned")
			}

			var planned vminstanceResourceModel
			if diags := plan.Get(ctx, &planned); diags.HasError() {
				t.Fatalf("plan.Get: %v", diags)
			}

			if !planned.Ready.IsUnknown() || !planned.ChartVersion.IsUnknown() {
				t.Errorf("planned ready %v and chart_version %v, want both unknown", planned.Ready, planned.ChartVersion)
			}

			app, diags := planned.expand(ctx)
			if diags.HasError() {
				t.Fatalf("expand: %v", diags)
			}

			want := fullVMInstanceSpec()
			withoutClearedKeys(vminstanceSchema(), vminstanceSpecKeys, want)

			if !reflect.DeepEqual(app.Spec, want) {
				t.Errorf("spec = %#v, want %#v", app.Spec, want)
			}
		})
	}
}

func TestVMInstanceEmptyBlocksOverStoredNullsPlanNoChange(t *testing.T) {
	t.Parallel()

	prior := storedVMInstance()
	withNullClearedBlocks(vminstanceSchema(), &prior.vminstanceSpec)

	config := withoutVMInstanceSpecValues(prior)
	withBlocksLeftOut(vminstanceSchema(), &config.vminstanceSpec, &prior.vminstanceSpec)

	plan := planUpdate(t, "cozystack_vminstance", vminstanceSchema(), prior, config)
	if want := modelRaw(context.Background(), t, vminstanceSchema(), prior); !plan.Raw.Equal(want) {
		t.Errorf("planned %v, want the stored object %v", plan.Raw, want)
	}
}

func TestVMInstanceEmptyResourcesKeepValuesNoApplyRecorded(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	prior := storedVMInstance()
	config := withoutVMInstanceSpecValues(prior)
	config.InstanceType = types.StringValue("u1.medium")
	config.Resources = vminstanceBlock(nil, "resources")

	for name, tt := range map[string]struct {
		private []byte
		want    types.Object
	}{
		"no record":      {nil, prior.Resources},
		"values applied": {recordedConfiguration(t, vminstanceSchema(), prior), unknownBlock(ctx, prior.Resources)},
	} {
		plan, _ := planUpdateWithPrivate(t, "cozystack_vminstance", vminstanceSchema(), prior, config, tt.private)

		var planned vminstanceResourceModel
		if diags := plan.Get(ctx, &planned); diags.HasError() {
			t.Fatalf("%s: plan.Get: %v", name, diags)
		}

		if !planned.Resources.Equal(tt.want) {
			t.Errorf("%s: planned resources %v, want %v", name, planned.Resources, tt.want)
		}
	}
}

func unknownBlock(ctx context.Context, block types.Object) types.Object {
	values := map[string]attr.Value{}
	for name := range block.AttributeTypes(ctx) {
		values[name] = types.StringUnknown()
	}

	return types.ObjectValueMust(block.AttributeTypes(ctx), values)
}

func TestVMInstanceConfiguredDisksReplaceTheStoredElements(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	prior := storedVMInstance()
	config := withoutVMInstanceSpecValues(prior)
	config.Disks = vminstanceNames("disks", "iso", "os")

	var planned vminstanceResourceModel
	if diags := planUpdate(t, "cozystack_vminstance", vminstanceSchema(), prior, config).Get(ctx, &planned); diags.HasError() {
		t.Fatalf("plan.Get: %v", diags)
	}

	app, diags := planned.expand(ctx)
	if diags.HasError() {
		t.Fatalf("expand: %v", diags)
	}

	if want := plannedVMInstanceDisks(ctx, t, config); !reflect.DeepEqual(app.Spec["disks"], want) {
		t.Errorf("disks = %#v, want %#v", app.Spec["disks"], want)
	}
}

// plannedVMInstanceDisks is the disks an update for another reason writes for
// config: each configured entry with the values the list modifier keeps from
// the stored one.
func plannedVMInstanceDisks(ctx context.Context, t *testing.T, config *vminstanceResourceModel) []any {
	t.Helper()

	configured, diags := config.expand(ctx)
	if diags.HasError() {
		t.Fatalf("expand the configuration: %v", diags)
	}

	disks, _ := configured.Spec["disks"].([]any)
	stored, _ := fullVMInstanceSpec()["disks"].([]any)
	withKeptElementValues(vminstanceSchema(), vminstanceSpecKeys, "disks", disks, stored)

	return disks
}

func TestVMInstanceDiskValueRemovedFromAnEntry(t *testing.T) {
	t.Parallel()

	unchanged := func(*vminstanceResourceModel) {}

	for name, tt := range map[string]struct {
		change      func(config *vminstanceResourceModel)
		plansUpdate bool
		dropsValue  bool
	}{
		"nothing else changes": {unchanged, false, false},
		"another attribute changes": {
			func(config *vminstanceResourceModel) { config.WaitTimeout = types.StringValue("20m") }, true, true,
		},
		"an empty block clears its values": {
			func(config *vminstanceResourceModel) { config.Firmware = vminstanceBlock(nil, "firmware") }, true, false,
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			ctx := context.Background()
			prior := storedVMInstance()
			config := withoutVMInstanceSpecValues(prior)
			config.Disks = vminstanceObjects("disks",
				map[string]attr.Value{"name": types.StringValue("os"), "boot_order": types.Int64Value(2)},
				map[string]attr.Value{"name": types.StringValue("iso"), "bus": types.StringValue("sata"), "boot_order": types.Int64Value(1)},
			)

			tt.change(config)

			private := recordedConfiguration(t, vminstanceSchema(), prior)
			plan, _ := planUpdateWithPrivate(t, "cozystack_vminstance", vminstanceSchema(), prior, config, private)

			if changed := !plan.Raw.Equal(modelRaw(ctx, t, vminstanceSchema(), prior)); changed != tt.plansUpdate {
				t.Errorf("update planned: %t, want %t", changed, tt.plansUpdate)
			}

			var planned vminstanceResourceModel
			if diags := plan.Get(ctx, &planned); diags.HasError() {
				t.Fatalf("plan.Get: %v", diags)
			}

			app, diags := planned.expand(ctx)
			if diags.HasError() {
				t.Fatalf("expand: %v", diags)
			}

			want := fullVMInstanceSpec()["disks"]
			if tt.dropsValue {
				want = plannedVMInstanceDisks(ctx, t, config)
			}

			if !reflect.DeepEqual(app.Spec["disks"], want) {
				t.Errorf("disks = %#v, want %#v", app.Spec["disks"], want)
			}
		})
	}
}

func TestVMInstanceFlattenReadsEmptyCollections(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	schema := vminstanceSchema()

	var model vminstanceModel

	spec := emptyCollectionsSpec(schema, vminstanceSpecKeys, &model.vminstanceSpec)
	if diags := model.flatten(&client.Application{Name: "vm", Namespace: "tenant-root", Spec: spec}); diags.HasError() {
		t.Fatalf("flatten diagnostics: %v", diags)
	}

	for name, field := range specFields(&model.vminstanceSpec) {
		switch value := field.Interface().(type) {
		case types.List:
			if value.IsNull() || value.IsUnknown() || len(value.Elements()) != 0 {
				t.Errorf("%s = %v, want an empty list", name, value)
			}
		case types.Object:
			if want := schemaBlock(schema, nil, name); !value.Equal(want) {
				t.Errorf("%s = %v, want %v", name, value, want)
			}
		}
	}

	app, diags := model.expand(ctx)
	if diags.HasError() {
		t.Fatalf("expand diagnostics: %v", diags)
	}

	if !reflect.DeepEqual(app.Spec, spec) {
		t.Errorf("spec after a round trip = %#v, want %#v", app.Spec, spec)
	}
}

func TestVMInstanceEmptyDiskBusRoundTrips(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	model := fullVMInstanceModel()
	model.Disks = vminstanceObjects("disks", map[string]attr.Value{"name": types.StringValue("os"), "bus": types.StringValue("")})

	app, diags := model.expand(ctx)
	if diags.HasError() {
		t.Fatalf("expand diagnostics: %v", diags)
	}

	if want := []any{map[string]any{"name": "os", "bus": ""}}; !reflect.DeepEqual(app.Spec["disks"], want) {
		t.Errorf("disks = %#v, want %#v", app.Spec["disks"], want)
	}

	var back vminstanceModel
	if diags := back.flatten(app); diags.HasError() {
		t.Fatalf("flatten diagnostics: %v", diags)
	}

	if !back.Disks.Equal(model.Disks) {
		t.Errorf("disks read back as %v, want %v", back.Disks, model.Disks)
	}
}

func TestVMInstanceNetworkNameIsRequired(t *testing.T) {
	t.Parallel()

	networks, ok := vminstanceSchema().Attributes["networks"].(rschema.ListNestedAttribute)
	if !ok {
		t.Fatalf("networks is not a list nested attribute")
	}

	attribute, ok := networks.NestedObject.Attributes["name"].(rschema.StringAttribute)
	if !ok {
		t.Fatalf("networks.name is not a string attribute")
	}

	for value, wantError := range map[types.String]bool{
		types.StringNull(): true, types.StringValue("vpc-a"): false, types.StringValue(""): false,
		types.StringValue(strings.Repeat("a", 253)): false, types.StringValue(strings.Repeat("a", 254)): true,
		types.StringValue("-a"): true,
	} {
		var diags diag.Diagnostics

		for _, check := range attribute.Validators {
			response := &validator.StringResponse{}
			check.ValidateString(context.Background(), validator.StringRequest{
				Path:        path.Root("networks").AtListIndex(0).AtName("name"),
				ConfigValue: value,
			}, response)
			diags.Append(response.Diagnostics...)
		}

		if diags.HasError() != wantError {
			t.Errorf("networks.name %v rejected = %v, want %v", value, diags.HasError(), wantError)
		}
	}
}

func TestVMInstanceModelFitsBothSchemas(t *testing.T) {
	t.Parallel()

	ctx := context.Background()

	model := fullVMInstanceModel()

	resourceSchema := vminstanceSchema()
	resourceState := tfsdk.State{
		Schema: resourceSchema,
		Raw:    tftypes.NewValue(resourceSchema.Type().TerraformType(ctx), nil),
	}

	if diags := resourceState.Set(ctx, &vminstanceResourceModel{vminstanceModel: model}); diags.HasError() {
		t.Errorf("resource state.Set: %v", diags)
	}

	dataSourceSchema := vminstanceDataSourceSchema()
	dataSourceState := tfsdk.State{
		Schema: dataSourceSchema,
		Raw:    tftypes.NewValue(dataSourceSchema.Type().TerraformType(ctx), nil),
	}

	if diags := dataSourceState.Set(ctx, &model); diags.HasError() {
		t.Errorf("data source state.Set: %v", diags)
	}
}

func TestVMInstanceRouteTableValidators(t *testing.T) {
	t.Parallel()

	ctx := context.Background()

	attribute, ok := vminstanceSchema().Attributes["route_table"].(rschema.StringAttribute)
	if !ok {
		t.Fatalf("route_table is not a string attribute")
	}

	tests := []struct {
		value     string
		wantError bool
	}{
		{value: ""},
		{value: "workers"},
		{value: "rt.workers"},
		{value: "rt-01.workers-2"},
		{value: "-workers", wantError: true},
		{value: "workers-", wantError: true},
		{value: "rt.-workers", wantError: true},
		{value: "rt_workers", wantError: true},
		{value: "a"},
		{value: "0rt"},
		{value: "ab"},
		{value: "rt.a"},
		{value: "rt.ab"},
		{value: "a.b.c"},
		{value: "rt.0w1-x"},
		{value: "rt.workers-", wantError: true},
		{value: "rt.Workers", wantError: true},
		{value: "wOrkers", wantError: true},
		{value: "rt.wOx", wantError: true},
		{value: "rt.w_x", wantError: true},
		{value: "rt.a.-b", wantError: true},
		{value: "_rt", wantError: true},
		{value: "rT", wantError: true},
		{value: "rt_", wantError: true},
		{value: "rt.wX", wantError: true},
		{value: "rt.w_", wantError: true},
		{value: "rt._w", wantError: true},
		{value: "rt.", wantError: true},
		{value: ".rt", wantError: true},
		{value: "rt.w.", wantError: true},
		{value: "rt..w", wantError: true},
		{value: "Workers", wantError: true},
		{value: strings.Repeat("a", 253)},
		{value: strings.Repeat("a", 254), wantError: true},
	}

	for _, tt := range tests {
		var diags diag.Diagnostics

		for _, check := range attribute.Validators {
			response := &validator.StringResponse{}
			check.ValidateString(ctx, validator.StringRequest{
				Path:        path.Root("route_table"),
				ConfigValue: types.StringValue(tt.value),
			}, response)
			diags.Append(response.Diagnostics...)
		}

		if diags.HasError() != tt.wantError {
			t.Errorf("route_table %q rejected = %v, want %v: %v", tt.value, diags.HasError(), tt.wantError, diags)
		}
	}
}

func TestVMInstanceRouteTableNeedsPlannedNetworks(t *testing.T) {
	t.Parallel()

	base := fullVMInstanceModel()
	ctx := context.Background()
	schema := vminstanceSchema()
	elementType := base.Networks.ElementType(ctx)
	none, one := vminstanceObjects("networks"), vminstanceNames("networks", "vpc-a")

	tests := map[string]struct {
		route               types.String
		planned, configured types.List
		wantError           bool
	}{
		"a named table with a planned network": {route: types.StringValue("workers"), planned: one, configured: one},
		"a named table with no planned network": {
			route: types.StringValue("workers"), planned: none, configured: none, wantError: true,
		},
		"a named table with networks the configuration leaves out": {
			route: types.StringValue("workers"), planned: types.ListUnknown(elementType), configured: types.ListNull(elementType),
			wantError: true,
		},
		"a named table with networks not known yet": {
			route: types.StringValue("workers"), planned: types.ListUnknown(elementType), configured: types.ListUnknown(elementType),
		},
		"an empty table with no network": {route: types.StringValue(""), planned: none, configured: none},
		"a table not known yet":          {route: types.StringUnknown(), planned: none, configured: none},
	}

	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			planned := base
			planned.RouteTable, planned.Networks = tt.route, tt.planned

			configured := base
			configured.RouteTable, configured.Networks = tt.route, tt.configured

			config := tfsdk.Config{Schema: schema, Raw: modelRaw(ctx, t, schema, &vminstanceResourceModel{vminstanceModel: configured})}

			if diags := planned.validatePlan(ctx, config); diags.HasError() != tt.wantError {
				t.Errorf("error = %v, want %v: %v", diags.HasError(), tt.wantError, diags)
			}
		})
	}
}

func TestVMInstanceRouteTableChecksThePlannedNetworks(t *testing.T) {
	t.Parallel()

	keptNetworks := withoutVMInstanceSpecValues(storedVMInstance())
	keptNetworks.RouteTable = types.StringValue("workers")

	keptTable := withoutVMInstanceSpecValues(storedVMInstance())
	keptTable.Networks = vminstanceObjects("networks")

	// The chart also accepts a table over the deprecated subnets.
	onSubnets := storedVMInstance()
	onSubnets.Networks = vminstanceObjects("networks")

	setsTable := withoutVMInstanceSpecValues(onSubnets)
	setsTable.RouteTable = types.StringValue("other")

	for name, tt := range map[string]struct {
		prior, config *vminstanceResourceModel
		want          []string
	}{
		"a configured table over stored networks":          {prior: storedVMInstance(), config: keptNetworks},
		"a stored table over networks configured as empty": {prior: storedVMInstance(), config: keptTable, want: []string{"Missing networks"}},
		"a stored table over no stored networks":           {prior: onSubnets, config: withoutVMInstanceSpecValues(onSubnets)},
		"a configured table over no stored networks":       {prior: onSubnets, config: setsTable, want: []string{"Missing networks"}},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			if got := planErrors(t, "cozystack_vminstance", vminstanceSchema(), tt.prior, tt.config); !slices.Equal(got, tt.want) {
				t.Errorf("plan errors = %v, want %v", got, tt.want)
			}
		})
	}
}

func TestVMInstanceUpdateWritesTheLiveSpec(t *testing.T) {
	t.Parallel()

	// State the previous provider wrote, planned without a refresh.
	withoutFirmware := func(prior *vminstanceResourceModel) {
		prior.Firmware = types.ObjectNull(prior.Firmware.AttributeTypes(context.Background()))
	}

	for name, tt := range map[string]struct {
		live          func(spec map[string]any)
		prior, config func(*vminstanceResourceModel)
		want          func(spec map[string]any)
	}{
		"state lacks firmware, the configuration too": {
			prior:  withoutFirmware,
			config: func(config *vminstanceResourceModel) { config.RunStrategy = types.StringValue("Manual") },
			want:   func(spec map[string]any) { spec["runStrategy"] = "Manual" },
		},
		"state lacks firmware, the configuration sets one attribute": {
			prior: withoutFirmware,
			config: func(config *vminstanceResourceModel) {
				config.Firmware = vminstanceBlock(map[string]attr.Value{"secure_boot": types.BoolValue(false)}, "firmware")
			},
			want: func(spec map[string]any) { spec["firmware"].(map[string]any)["secureBoot"] = false },
		},
		"state lacks networks, the configuration too": {
			prior: func(prior *vminstanceResourceModel) {
				prior.Networks = types.ListNull(prior.Networks.ElementType(context.Background()))
				prior.RouteTable = types.StringNull()
			},
			config: func(config *vminstanceResourceModel) { config.RunStrategy = types.StringValue("Manual") },
			want:   func(spec map[string]any) { spec["runStrategy"] = "Manual" },
		},
		"state lacks networks, the live table is on subnets": {
			live: func(spec map[string]any) { spec["networks"] = []any{} },
			prior: func(prior *vminstanceResourceModel) {
				prior.Networks = types.ListNull(prior.Networks.ElementType(context.Background()))
				prior.RouteTable = types.StringNull()
			},
			config: func(config *vminstanceResourceModel) { config.RunStrategy = types.StringValue("Manual") },
			want:   func(spec map[string]any) { spec["runStrategy"] = "Manual" },
		},
		"state holds empty firmware and resources, the configuration leaves them out": {
			prior: func(prior *vminstanceResourceModel) {
				prior.Firmware, prior.Resources = vminstanceBlock(nil, "firmware"), vminstanceBlock(nil, "resources")
			},
			config: func(config *vminstanceResourceModel) { config.RunStrategy = types.StringValue("Manual") },
			want:   func(spec map[string]any) { spec["runStrategy"] = "Manual" },
		},
		"state holds a disk without bus and boot_order, the configuration leaves disks out": {
			live: func(spec map[string]any) { spec["disks"] = []any{map[string]any{"name": "os"}} },
			prior: func(prior *vminstanceResourceModel) {
				prior.Disks = vminstanceNames("disks", "os")
			},
			config: func(config *vminstanceResourceModel) { config.RunStrategy = types.StringValue("Manual") },
			want:   func(spec map[string]any) { spec["runStrategy"] = "Manual" },
		},
		"state holds firmware, the configuration empties it": {
			prior:  func(*vminstanceResourceModel) {},
			config: func(config *vminstanceResourceModel) { config.Firmware = vminstanceBlock(nil, "firmware") },
			want:   func(spec map[string]any) { spec["firmware"] = map[string]any{} },
		},
		"the configuration empties networks": {
			prior: func(*vminstanceResourceModel) {},
			config: func(config *vminstanceResourceModel) {
				config.Networks, config.RouteTable = vminstanceNames("networks"), types.StringValue("")
			},
			want: func(spec map[string]any) {
				spec["networks"], spec["routeTable"] = []any{}, ""
				delete(spec, "subnets")
			},
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			ctx := context.Background()
			res := client.VMInstanceResource()
			spec := func() map[string]any {
				spec := fullVMInstanceSpec()
				spec["subnets"] = []any{map[string]any{"name": "vpc-c"}}
				if tt.live != nil {
					tt.live(spec)
				}

				return spec
			}
			api := applicationClient(res, "vm", spec())
			h := newKindServer(t, "cozystack_vminstance", vminstanceSchema(), api,
				newAppResource[vminstanceResourceModel, *vminstanceResourceModel](res, "vminstance", vminstanceSchema))

			prior := storedVMInstance()
			tt.prior(prior)

			config := withoutVMInstanceSpecValues(prior)
			config.SchedulingClass = types.StringNull()
			tt.config(config)

			priorRaw, configRaw := modelRaw(ctx, t, h.schema, prior), modelRaw(ctx, t, h.schema, config)

			applied, state := h.apply(priorRaw, configRaw, h.plan("plan", priorRaw, configRaw, recordedConfiguration(t, h.schema, prior)))
			h.failOn("apply", applied.Diagnostics)

			again, err := h.plan("plan again", state, configRaw, applied.Private).PlannedState.Unmarshal(h.objectType)
			if err != nil {
				t.Fatal(err)
			}

			if !again.Equal(state) {
				t.Errorf("the plan after the update changes %v to %v", state, again)
			}

			got, err := api.Get(ctx, res, "tenant-root", "vm")
			if err != nil {
				t.Fatal(err)
			}

			want := spec()
			delete(want, "schedulingClass")
			tt.want(want)

			if !reflect.DeepEqual(got.Spec, want) {
				t.Errorf("spec after update = %v, want %v", got.Spec, want)
			}
		})
	}
}

func TestVMInstanceDiskTheServerAddsIsInconsistent(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	res := client.VMInstanceResource()

	fake := applicationAPI(res, "vm", fullVMInstanceSpec())
	fake.PrependReactor("update", res.Resource, func(action clienttesting.Action) (bool, runtime.Object, error) {
		updated := action.(clienttesting.UpdateAction).GetObject().(*unstructured.Unstructured)
		spec := updated.Object["spec"].(map[string]any)
		spec["disks"] = append(spec["disks"].([]any), map[string]any{"name": "added"})

		return true, updated, nil
	})

	h := newKindServer(t, "cozystack_vminstance", vminstanceSchema(), client.New(fake),
		newAppResource[vminstanceResourceModel, *vminstanceResourceModel](res, "vminstance", vminstanceSchema))

	prior := storedVMInstance()
	config := withoutVMInstanceSpecValues(prior)
	config.Disks = vminstanceNames("disks", "os", "iso")
	config.RunStrategy = types.StringValue("Manual")

	priorRaw, configRaw := modelRaw(ctx, t, h.schema, prior), modelRaw(ctx, t, h.schema, config)

	applied, _, inconsistent := h.applyUnchecked(priorRaw, configRaw, h.plan("plan", priorRaw, configRaw, nil))
	h.failOn("apply", applied.Diagnostics)

	disks := tftypes.NewAttributePath().WithAttributeName("disks")
	if len(inconsistent) != 1 || !inconsistent[0].Path.Equal(disks) {
		t.Errorf("inconsistent = %v, want one at %s", inconsistent, disks)
	}
}

func TestVMInstanceUpdateKeepsSubnetsWithoutNetworks(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	res := client.VMInstanceResource()
	subnets := []any{map[string]any{"name": "vpc-a"}}

	live := &unstructured.Unstructured{Object: map[string]any{
		"apiVersion": "apps.cozystack.io/v1alpha1",
		"kind":       res.Kind,
		"metadata":   map[string]any{"name": "vm", "namespace": "tenant-root"},
		"spec":       map[string]any{"networks": []any{}, "subnets": subnets},
	}}
	gvr := schema.GroupVersionResource{Group: "apps.cozystack.io", Version: "v1alpha1", Resource: res.Resource}
	api := client.New(dynamicfake.NewSimpleDynamicClientWithCustomListKinds(
		runtime.NewScheme(), map[schema.GroupVersionResource]string{gvr: res.Kind + "List"}, live))

	model := fullVMInstanceModel()
	model.Networks = types.ListNull(model.Networks.ElementType(ctx))
	model.RouteTable = types.StringNull()
	model.RunStrategy = types.StringValue("Halted")

	app, diags := model.expand(ctx)
	if diags.HasError() {
		t.Fatalf("expand diagnostics: %v", diags)
	}

	updated, err := api.Update(ctx, res, app)
	if err != nil {
		t.Fatalf("Update() error = %v", err)
	}

	if got := updated.Spec["subnets"]; !reflect.DeepEqual(got, subnets) {
		t.Errorf("subnets after an unrelated update = %v, want %v", got, subnets)
	}
}
