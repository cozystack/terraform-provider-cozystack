package provider

import (
	"context"
	"maps"
	"regexp"

	"github.com/hashicorp/terraform-plugin-framework-validators/int64validator"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	dsschema "github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/path"
	rschema "github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/booldefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/listdefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringdefault"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

func vmNameListResourceAttribute(desc, itemDesc string) rschema.ListNestedAttribute {
	return rschema.ListNestedAttribute{
		Optional:            true,
		MarkdownDescription: desc,
		NestedObject: rschema.NestedAttributeObject{
			Attributes: map[string]rschema.Attribute{
				"name": rschema.StringAttribute{Required: true, MarkdownDescription: itemDesc},
			},
		},
	}
}

func vminstanceAccessAttributes() map[string]rschema.Attribute {
	return map[string]rschema.Attribute{
		attrExternal: rschema.BoolAttribute{
			Optional: true, Computed: true,
			Default:             booldefault.StaticBool(false),
			MarkdownDescription: "Enable external access from outside the cluster.",
		},
		"external_method": rschema.StringAttribute{
			Optional: true, Computed: true,
			Default:             stringdefault.StaticString("PortList"),
			Validators:          []validator.String{stringvalidator.OneOf("PortList", "WholeIP")},
			MarkdownDescription: "Method to pass through traffic to the VM (`PortList` or `WholeIP`).",
		},
		"external_ports": rschema.ListAttribute{
			Optional: true, Computed: true,
			ElementType:         types.Int64Type,
			Default:             listdefault.StaticValue(types.ListValueMust(types.Int64Type, []attr.Value{types.Int64Value(22)})),
			MarkdownDescription: "Ports to forward from outside the cluster.",
		},
		"external_allow_icmp": rschema.BoolAttribute{
			Optional: true, Computed: true,
			Default:             booldefault.StaticBool(true),
			MarkdownDescription: "Accept ICMP traffic to the VM in PortList mode (preserves ping and PMTU discovery).",
		},
		"run_strategy": rschema.StringAttribute{
			Optional: true, Computed: true,
			Default: stringdefault.StaticString("Always"),
			Validators: []validator.String{
				stringvalidator.OneOf("Always", "Halted", "Manual", "RerunOnFailure", "Once"),
			},
			MarkdownDescription: "Requested running state of the VM instance. `wait_for_ready` waits for an " +
				"address under the strategies that start a guest themselves (`Always`, `RerunOnFailure`, `Once`); " +
				"a guest that exits before its address is read keeps the wait going until `wait_timeout`.",
		},
	}
}

func vminstanceComputeAttributes() map[string]rschema.Attribute {
	return map[string]rschema.Attribute{
		"instance_type": rschema.StringAttribute{
			Optional: true, Computed: true,
			Default:             stringdefault.StaticString("u1.medium"),
			MarkdownDescription: "Virtual machine instance type.",
		},
		"instance_profile": rschema.StringAttribute{
			Optional: true, Computed: true,
			Default:             stringdefault.StaticString("ubuntu"),
			MarkdownDescription: "Virtual machine preferences profile.",
		},
		"disks": rschema.ListNestedAttribute{
			Optional:            true,
			MarkdownDescription: "Disks to attach.",
			NestedObject: rschema.NestedAttributeObject{
				Attributes: map[string]rschema.Attribute{
					"name": rschema.StringAttribute{Required: true, MarkdownDescription: "Disk name (references a `cozystack_vmdisk`)."},
					"bus":  rschema.StringAttribute{Optional: true, MarkdownDescription: "Disk bus type (e.g. `sata`, `virtio`)."},
					"boot_order": rschema.Int64Attribute{
						Optional:   true,
						Validators: []validator.Int64{int64validator.AtLeast(1)},
						MarkdownDescription: "Boot priority of the disk, `1` tried first, written to `bootOrder`. Unset, " +
							"the key is not sent and the chart uses the disk's position in `disks`, the first disk " +
							"getting `1`. The chart refuses to render two disks with the same effective boot order.",
					},
				},
			},
		},
		"networks": vmNameListResourceAttribute("Networks to attach the VM to.", "Network attachment name."),
		"gpus":     vmNameListResourceAttribute("GPUs to attach (NVIDIA driver requires at least 4 GiB RAM).", "GPU resource name."),
		"cpu_model": rschema.StringAttribute{
			Optional: true, Computed: true,
			Default:             stringdefault.StaticString(""),
			MarkdownDescription: "CPU model exposed inside the VM.",
		},
		attrResources: rschema.SingleNestedAttribute{
			Optional:            true,
			MarkdownDescription: "Explicit CPU, memory, and socket configuration.",
			Attributes: map[string]rschema.Attribute{
				attrCPU:    rschema.StringAttribute{Optional: true, MarkdownDescription: "Number of CPU cores allocated."},
				attrMemory: rschema.StringAttribute{Optional: true, MarkdownDescription: "Amount of memory allocated."},
				"sockets":  rschema.StringAttribute{Optional: true, MarkdownDescription: "Number of CPU sockets (vCPU topology)."},
			},
		},
		"ssh_keys": rschema.ListAttribute{
			Optional:            true,
			ElementType:         types.StringType,
			MarkdownDescription: "SSH public keys for authentication.",
		},
		"cloud_init": rschema.StringAttribute{
			Optional: true, Computed: true,
			Default:             stringdefault.StaticString(""),
			MarkdownDescription: "Cloud-init user data.",
		},
		"cloud_init_seed": rschema.StringAttribute{
			Optional: true, Computed: true,
			Default:             stringdefault.StaticString(""),
			MarkdownDescription: "Seed string used to generate the SMBIOS UUID for the VM.",
		},
	}
}

func vminstanceNetworkAttributes() map[string]rschema.Attribute {
	return map[string]rschema.Attribute{
		"route_table": rschema.StringAttribute{
			Optional: true, Computed: true,
			Validators: []validator.String{
				stringvalidator.LengthAtMost(253),
				stringvalidator.RegexMatches(
					regexp.MustCompile(`^([a-z0-9]([-a-z0-9]*[a-z0-9])?(\.[a-z0-9]([-a-z0-9]*[a-z0-9])?)*)?$`),
					"must be empty or a DNS subdomain, such as `workers`"),
				routeTableNeedsNetwork{},
			},
			MarkdownDescription: "Name of a cozyplane RouteTable in the VM's namespace, written to `routeTable`. The " +
				"plan refuses a named table unless `networks` has an entry, and the chart refuses to render one " +
				"without the cozyplane networking variant. Unset, the key is left out of every request and the value the " +
				"server applies is read back. Removing a configured value plans no change: the spec keeps it " +
				"until an update made for another reason leaves it out.",
		},
	}
}

func vminstanceOutputAttributes() map[string]rschema.Attribute {
	return map[string]rschema.Attribute{
		"ip_address": rschema.StringAttribute{
			Computed: true,
			MarkdownDescription: "Primary IP address of the running guest (from the backing " +
				"VirtualMachineInstance). Populated once the guest is up — set " +
				"`wait_for_ready = true` to have it available sooner.",
		},
		"ip_addresses": rschema.ListAttribute{
			Computed:            true,
			ElementType:         types.StringType,
			MarkdownDescription: "All IP addresses reported on the guest's primary interface.",
		},
	}
}

func vminstanceSchema() rschema.Schema {
	attributes := identityResourceAttributes("VMInstance instance name (`metadata.name`). Immutable.")
	attributes[attrSchedulingClass] = appSchedulingClassAttribute()

	maps.Copy(attributes, vminstanceAccessAttributes())
	maps.Copy(attributes, vminstanceComputeAttributes())
	maps.Copy(attributes, vminstanceNetworkAttributes())
	maps.Copy(attributes, vminstanceOutputAttributes())
	maps.Copy(attributes, statusResourceAttributes())
	maps.Copy(attributes, waitBehaviorAttributes())

	return genVminstanceSchema(attributes)
}

func vmNameListDataSourceAttribute(desc string) dsschema.ListNestedAttribute {
	return dsschema.ListNestedAttribute{
		Computed:            true,
		MarkdownDescription: desc,
		NestedObject: dsschema.NestedAttributeObject{
			Attributes: map[string]dsschema.Attribute{
				"name": dsschema.StringAttribute{Computed: true, MarkdownDescription: "Name."},
			},
		},
	}
}

func vminstanceDataSourceSchema() dsschema.Schema {
	attributes := identityDataSourceAttributes("VMInstance instance name.")

	maps.Copy(attributes, map[string]dsschema.Attribute{
		"ip_address":   dsschema.StringAttribute{Computed: true, MarkdownDescription: "Primary IP address of the running guest."},
		"ip_addresses": dsschema.ListAttribute{Computed: true, ElementType: types.StringType, MarkdownDescription: "All guest IP addresses."},
	})
	maps.Copy(attributes, statusDataSourceAttributes())

	return genVminstanceDataSourceSchema(attributes)
}

// routeTableNeedsNetwork refuses a named route table unless networks has an
// entry; an unknown value on either side is left to apply time.
type routeTableNeedsNetwork struct{}

func (routeTableNeedsNetwork) Description(context.Context) string {
	return "a named table requires an entry in `networks`"
}

func (v routeTableNeedsNetwork) MarkdownDescription(ctx context.Context) string {
	return v.Description(ctx)
}

func (routeTableNeedsNetwork) ValidateString(ctx context.Context, req validator.StringRequest, resp *validator.StringResponse) {
	if req.ConfigValue.IsNull() || req.ConfigValue.IsUnknown() || req.ConfigValue.ValueString() == "" {
		return
	}

	var networks types.List

	resp.Diagnostics.Append(req.Config.GetAttribute(ctx, path.Root("networks"), &networks)...)

	if resp.Diagnostics.HasError() || networks.IsUnknown() {
		return
	}

	if len(networks.Elements()) == 0 {
		resp.Diagnostics.AddAttributeError(req.Path, "Missing networks",
			"A named route_table requires an entry in networks.")
	}
}
