package provider

import (
	"maps"

	dsschema "github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	rschema "github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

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

	maps.Copy(attributes, vminstanceOutputAttributes())
	maps.Copy(attributes, statusResourceAttributes())
	maps.Copy(attributes, waitBehaviorAttributes())

	return genVminstanceSchema(attributes)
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
