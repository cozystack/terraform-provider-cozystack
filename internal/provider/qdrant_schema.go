package provider

import (
	"maps"

	dsschema "github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	rschema "github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/booldefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/int64default"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringdefault"
)

func qdrantSchema() rschema.Schema {
	attributes := identityResourceAttributes("Qdrant instance name (`metadata.name`). Immutable.")
	attributes[attrSchedulingClass] = appSchedulingClassAttribute()

	maps.Copy(attributes, qdrantSpecAttributes())
	maps.Copy(attributes, statusResourceAttributes())
	maps.Copy(attributes, waitBehaviorAttributes())

	return genQdrantSchema(attributes)
}

func qdrantDataSourceSchema() dsschema.Schema {
	attributes := identityDataSourceAttributes("Qdrant instance name.")

	maps.Copy(attributes, statusDataSourceAttributes())

	return genQdrantDataSourceSchema(attributes)
}

func qdrantSpecAttributes() map[string]rschema.Attribute {
	return map[string]rschema.Attribute{
		attrReplicas: rschema.Int64Attribute{
			Optional:            true,
			Computed:            true,
			Default:             int64default.StaticInt64(1),
			MarkdownDescription: "Number of Qdrant replicas (cluster mode is enabled when > 1).",
		},
		attrSize: rschema.StringAttribute{
			Optional:            true,
			Computed:            true,
			Default:             stringdefault.StaticString("10Gi"),
			MarkdownDescription: "Persistent volume size for vector data (quantity, e.g. `10Gi`).",
		},
		attrStorageClass: storageClassAttribute(""),
		attrExternal: rschema.BoolAttribute{
			Optional:            true,
			Computed:            true,
			Default:             booldefault.StaticBool(false),
			MarkdownDescription: "Enable external access from outside the cluster.",
		},
		specTLS: tlsResourceAttribute(tlsBlockDescription),
		attrResourcesPreset: rschema.StringAttribute{
			Optional:            true,
			Computed:            true,
			Default:             stringdefault.StaticString("t1.small"),
			MarkdownDescription: "Sizing preset applied when `resources` is omitted (e.g. `t1.small`).",
		},
		attrResources: rschema.SingleNestedAttribute{
			Optional: true,
			MarkdownDescription: "Explicit CPU and memory per replica. Overrides `resources_preset` " +
				"for any field set.",
			Attributes: map[string]rschema.Attribute{
				attrCPU: rschema.StringAttribute{
					Optional:            true,
					MarkdownDescription: "CPU available to each replica (quantity, e.g. `500m`).",
				},
				attrMemory: rschema.StringAttribute{
					Optional:            true,
					MarkdownDescription: "Memory available to each replica (quantity, e.g. `512Mi`).",
				},
			},
		},
	}
}
