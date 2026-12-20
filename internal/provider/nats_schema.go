package provider

import (
	"maps"

	dsschema "github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	rschema "github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/int64default"
)

func natsSchema() rschema.Schema {
	attributes := identityResourceAttributes("NATS instance name (`metadata.name`). Immutable.")
	attributes[attrSchedulingClass] = appSchedulingClassAttribute()

	maps.Copy(attributes, map[string]rschema.Attribute{
		attrReplicas: rschema.Int64Attribute{
			Optional: true, Computed: true,
			Default:             int64default.StaticInt64(2),
			MarkdownDescription: "Number of NATS replicas.",
		},
		attrResources:       resourcesResourceAttribute(),
		attrResourcesPreset: presetAttribute("t1.nano"),
		attrStorageClass:    storageClassAttribute(""),
		attrExternal:        externalAttribute(),
		specTLS:             tlsResourceAttribute(tlsBlockDescription),
		"users":             passwordUsersResourceAttribute("NATS users keyed by user name."),
	})
	maps.Copy(attributes, statusResourceAttributes())
	maps.Copy(attributes, waitBehaviorAttributes())

	return genNatsSchema(attributes)
}

func natsDataSourceSchema() dsschema.Schema {
	attributes := identityDataSourceAttributes("NATS instance name.")

	maps.Copy(attributes, map[string]dsschema.Attribute{
		"users": passwordUsersDataSourceAttribute("NATS users keyed by user name."),
	})
	maps.Copy(attributes, statusDataSourceAttributes())

	return genNatsDataSourceSchema(attributes)
}
