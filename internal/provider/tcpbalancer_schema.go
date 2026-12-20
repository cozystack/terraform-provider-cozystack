package provider

import (
	"maps"

	dsschema "github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	rschema "github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/booldefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/int64default"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

func tcpbalancerSchema() rschema.Schema {
	attributes := identityResourceAttributes("TCPBalancer instance name (`metadata.name`). Immutable.")
	attributes[attrSchedulingClass] = appSchedulingClassAttribute()

	maps.Copy(attributes, map[string]rschema.Attribute{
		attrReplicas: rschema.Int64Attribute{
			Optional: true, Computed: true,
			Default:             int64default.StaticInt64(2),
			MarkdownDescription: "Number of HAProxy replicas.",
		},
		attrResources:       resourcesResourceAttribute(),
		attrResourcesPreset: presetAttribute("t1.nano"),
		attrExternal:        externalAttribute(),
		"whitelist_http": rschema.BoolAttribute{
			Optional: true, Computed: true,
			Default:             booldefault.StaticBool(false),
			MarkdownDescription: "Secure HTTP by whitelisting client networks.",
		},
		"whitelist": rschema.ListAttribute{
			Optional:            true,
			ElementType:         types.StringType,
			MarkdownDescription: "List of allowed client networks (CIDRs).",
		},
	})
	maps.Copy(attributes, statusResourceAttributes())
	maps.Copy(attributes, waitBehaviorAttributes())

	return genTcpbalancerSchema(attributes)
}

func tcpbalancerDataSourceSchema() dsschema.Schema {
	attributes := identityDataSourceAttributes("TCPBalancer instance name.")

	maps.Copy(attributes, statusDataSourceAttributes())

	return genTcpbalancerDataSourceSchema(attributes)
}
