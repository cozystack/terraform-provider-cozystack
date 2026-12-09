package provider

import (
	"context"
	"testing"

	"github.com/cozystack/cozystack/api/apps/v1alpha1/vminstance"
	"github.com/cozystack/terraform-provider-cozystack/internal/client"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/path"
	rschema "github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
)

func fullVMInstanceModel() vminstanceModel {
	disk := types.ObjectValueMust(vmDiskObjectType(), map[string]attr.Value{
		"name":       types.StringValue("os"),
		"bus":        types.StringNull(),
		"boot_order": types.Int64Null(),
	})

	return vminstanceModel{
		Name:              types.StringValue("vm"),
		Namespace:         types.StringValue("tenant-root"),
		External:          types.BoolValue(false),
		ExternalMethod:    types.StringValue("PortList"),
		ExternalPorts:     types.ListValueMust(types.Int64Type, []attr.Value{types.Int64Value(22)}),
		ExternalAllowICMP: types.BoolValue(true),
		RunStrategy:       types.StringValue("Always"),
		InstanceType:      types.StringValue("u1.medium"),
		InstanceProfile:   types.StringValue("ubuntu"),
		Disks:             types.ListValueMust(types.ObjectType{AttrTypes: vmDiskObjectType()}, []attr.Value{disk}),
		Networks:          types.ListNull(types.ObjectType{AttrTypes: vmNetworkObjectType()}),
		Gpus:              types.ListNull(types.ObjectType{AttrTypes: vmGpuObjectType()}),
		CPUModel:          types.StringValue(""),
		Resources: types.ObjectValueMust(vmResourcesObjectType(), map[string]attr.Value{
			"cpu":     types.StringValue("2"),
			"memory":  types.StringValue("4Gi"),
			"sockets": types.StringValue("1"),
		}),
		SSHKeys:       types.ListNull(types.StringType),
		CloudInit:     types.StringValue(""),
		CloudInitSeed: types.StringValue(""),
		NetplanDHCP:   types.BoolValue(true),

		SchedulingClass: types.StringValue("gpu-west"),
	}
}

func TestVMInstanceExpand_PortsAndDisks(t *testing.T) {
	t.Parallel()

	model := fullVMInstanceModel()

	got, diags := model.expand(context.Background())
	if diags.HasError() {
		t.Fatalf("expand diagnostics: %v", diags)
	}

	ports, _ := got.Spec["externalPorts"].([]any)
	if len(ports) != 1 || ports[0] != int64(22) {
		t.Errorf("externalPorts = %v, want [22]", ports)
	}

	disks, _ := got.Spec["disks"].([]any)
	disk, _ := disks[0].(map[string]any)
	if disk["name"] != "os" {
		t.Errorf("disk = %v, want name=os", disk)
	}

	if _, ok := disk["bus"]; ok {
		t.Errorf("disk has bus for unset bus: %v", disk)
	}
}

func TestVMInstanceFlatten_RoundTrip(t *testing.T) {
	t.Parallel()

	app := &client.Application{
		Name:      "vm",
		Namespace: "tenant-root",
		Spec: map[string]any{
			"external":        true,
			"externalMethod":  "WholeIP",
			"externalPorts":   []any{int64(22), int64(443)},
			"runStrategy":     "Always",
			"instanceType":    "u1.large",
			"instanceProfile": "ubuntu",
			"disks":           []any{map[string]any{"name": "os", "bus": "virtio"}},
			"resources":       map[string]any{"cpu": "2", "memory": "4Gi"},
			"sshKeys":         []any{"ssh-ed25519 AAAA"},
			"cloudInit":       "#cloud-config",
		},
		Status: client.ApplicationStatus{Version: "1.0.0", Ready: true},
	}

	var model vminstanceModel

	if diags := model.flatten(app); diags.HasError() {
		t.Fatalf("flatten diagnostics: %v", diags)
	}

	if model.InstanceType.ValueString() != "u1.large" {
		t.Errorf("instance_type = %q, want u1.large", model.InstanceType.ValueString())
	}

	if len(model.ExternalPorts.Elements()) != 2 {
		t.Errorf("external_ports = %v, want two elements", model.ExternalPorts.Elements())
	}

	resources := model.Resources.Attributes()
	if resources["cpu"].(types.String).ValueString() != "2" {
		t.Errorf("resources.cpu = %v, want 2", resources["cpu"])
	}

	if !resources["sockets"].IsNull() {
		t.Errorf("resources.sockets populated, want null")
	}
}

// TestVMInstanceExpandKeysMatchConfigSpec populates CPU, memory, and sockets for
// resource-block coverage; subnets and firmware remain unmodelled.
func TestVMInstanceExpandKeysMatchConfigSpec(t *testing.T) {
	t.Parallel()

	model := fullVMInstanceModel()

	got, diags := model.expand(context.Background())
	if diags.HasError() {
		t.Fatalf("expand diagnostics: %v", diags)
	}

	assertSpecCoverage(t, got.Spec, vminstance.ConfigSpec{}, "subnets", "firmware",
		"routeTable",
	)
}

func vmDisksValue(disks ...map[string]attr.Value) types.List {
	elements := make([]attr.Value, 0, len(disks))

	for _, disk := range disks {
		elements = append(elements, types.ObjectValueMust(vmDiskObjectType(), disk))
	}

	return types.ListValueMust(types.ObjectType{AttrTypes: vmDiskObjectType()}, elements)
}

// The coverage guard stops at the disks slice.
func TestVMInstanceExpandDiskKeysMatchDiskSpec(t *testing.T) {
	t.Parallel()

	model := fullVMInstanceModel()
	model.Disks = vmDisksValue(map[string]attr.Value{
		"name":       types.StringValue("installer"),
		"bus":        types.StringValue("sata"),
		"boot_order": types.Int64Value(1),
	})

	got, diags := model.expand(context.Background())
	if diags.HasError() {
		t.Fatalf("expand diagnostics: %v", diags)
	}

	disks, _ := got.Spec["disks"].([]any)
	if len(disks) != 1 {
		t.Fatalf("disks = %v, want one entry", got.Spec["disks"])
	}

	disk, _ := disks[0].(map[string]any)

	assertSpecCoverage(t, disk, vminstance.Disk{})
}

func TestVMInstanceDiskBootOrder(t *testing.T) {
	t.Parallel()

	model := fullVMInstanceModel()
	model.Disks = vmDisksValue(
		map[string]attr.Value{"name": types.StringValue("os"), "bus": types.StringNull(), "boot_order": types.Int64Value(2)},
		map[string]attr.Value{"name": types.StringValue("iso"), "bus": types.StringNull(), "boot_order": types.Int64Value(1)},
		map[string]attr.Value{"name": types.StringValue("data"), "bus": types.StringNull(), "boot_order": types.Int64Null()},
	)

	got, diags := model.expand(context.Background())
	if diags.HasError() {
		t.Fatalf("expand diagnostics: %v", diags)
	}

	disks, _ := got.Spec["disks"].([]any)
	first, _ := disks[0].(map[string]any)
	second, _ := disks[1].(map[string]any)
	third, _ := disks[2].(map[string]any)

	if first["bootOrder"] != int64(2) {
		t.Errorf("disks[0].bootOrder = %#v, want 2", first["bootOrder"])
	}

	if second["bootOrder"] != int64(1) {
		t.Errorf("disks[1].bootOrder = %#v, want 1", second["bootOrder"])
	}

	if _, ok := third["bootOrder"]; ok {
		t.Errorf("disks[2].bootOrder = %v for an unset boot_order, want omitted", third["bootOrder"])
	}

	var back vminstanceModel

	if diags := back.flatten(&client.Application{Spec: map[string]any{"disks": []any{
		map[string]any{"name": "os", "bootOrder": float64(2)},
		map[string]any{"name": "iso", "bootOrder": float64(1)},
		map[string]any{"name": "data"},
		map[string]any{"name": "scratch", "bootOrder": nil},
	}}}); diags.HasError() {
		t.Fatalf("flatten diagnostics: %v", diags)
	}

	elements := back.Disks.Elements()
	if len(elements) != 4 {
		t.Fatalf("disks = %v, want four entries", back.Disks)
	}

	for i, want := range []types.Int64{types.Int64Value(2), types.Int64Value(1), types.Int64Null(), types.Int64Null()} {
		disk, _ := elements[i].(types.Object)
		if got := disk.Attributes()["boot_order"]; !got.Equal(want) {
			t.Errorf("disks[%d].boot_order = %v, want %v", i, got, want)
		}
	}
}

func TestVMInstanceDiskBootOrderValidator(t *testing.T) {
	t.Parallel()

	disks, ok := vminstanceSchema().Attributes["disks"].(rschema.ListNestedAttribute)
	if !ok {
		t.Fatalf("disks is not a list nested attribute")
	}

	attribute, ok := disks.NestedObject.Attributes["boot_order"].(rschema.Int64Attribute)
	if !ok {
		t.Fatalf("disks.boot_order is not an int64 attribute")
	}

	if !attribute.Optional || attribute.Computed || attribute.Default != nil {
		t.Errorf("disks.boot_order optional=%v computed=%v default=%v, want plain optional",
			attribute.Optional, attribute.Computed, attribute.Default)
	}

	for value, wantError := range map[int64]bool{0: true, 1: false, 7: false} {
		failed := false

		for _, check := range attribute.Validators {
			response := &validator.Int64Response{}
			check.ValidateInt64(context.Background(), validator.Int64Request{
				Path:        path.Root("disks").AtListIndex(0).AtName("boot_order"),
				ConfigValue: types.Int64Value(value),
			}, response)

			if response.Diagnostics.HasError() {
				failed = true
			}
		}

		if failed != wantError {
			t.Errorf("boot_order %d rejected = %v, want %v", value, failed, wantError)
		}
	}
}

func TestVMInstanceNetplanDHCP(t *testing.T) {
	t.Parallel()

	for name, value := range map[string]types.Bool{"null": types.BoolNull(), "unknown": types.BoolUnknown()} {
		model := fullVMInstanceModel()
		model.NetplanDHCP = value

		got, diags := model.expand(context.Background())
		if diags.HasError() {
			t.Fatalf("%s: expand diagnostics: %v", name, diags)
		}

		if _, ok := got.Spec["netplanDhcp"]; ok {
			t.Errorf("netplanDhcp present for a %s attribute, want omitted", name)
		}
	}

	for _, configured := range []bool{false, true} {
		model := fullVMInstanceModel()
		model.NetplanDHCP = types.BoolValue(configured)

		got, diags := model.expand(context.Background())
		if diags.HasError() {
			t.Fatalf("%v: expand diagnostics: %v", configured, diags)
		}

		if value, ok := got.Spec["netplanDhcp"]; !ok || value != configured {
			t.Errorf("netplanDhcp = %#v for a configured %v, want %v", got.Spec["netplanDhcp"], configured, configured)
		}
	}

	for raw, want := range map[any]types.Bool{nil: types.BoolNull(), true: types.BoolValue(true), false: types.BoolValue(false)} {
		spec := map[string]any{}
		if raw != nil {
			spec["netplanDhcp"] = raw
		}

		var back vminstanceModel

		if diags := back.flatten(&client.Application{Spec: spec}); diags.HasError() {
			t.Fatalf("flatten diagnostics: %v", diags)
		}

		if !back.NetplanDHCP.Equal(want) {
			t.Errorf("netplan_dhcp = %v for spec %v, want %v", back.NetplanDHCP, spec, want)
		}
	}

	attribute, ok := vminstanceSchema().Attributes["netplan_dhcp"].(rschema.BoolAttribute)
	if !ok {
		t.Fatalf("netplan_dhcp is not a bool attribute")
	}

	if !attribute.Optional || !attribute.Computed || attribute.Default != nil {
		t.Errorf("netplan_dhcp optional=%v computed=%v default=%v, want optional and computed with no default",
			attribute.Optional, attribute.Computed, attribute.Default)
	}
}

func TestVMInstanceModelFitsBothSchemas(t *testing.T) {
	t.Parallel()

	ctx := context.Background()

	model := fullVMInstanceModel()
	model.IPAddresses = types.ListNull(types.StringType)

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
