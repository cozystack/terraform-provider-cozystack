package provider

import (
	"maps"

	dsschema "github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	rschema "github.com/hashicorp/terraform-plugin-framework/resource/schema"
)

func natsSchema() rschema.Schema {
	attributes := identityResourceAttributes("NATS instance name (`metadata.name`). Immutable.")
	attributes[attrSchedulingClass] = appSchedulingClassAttribute()

	maps.Copy(attributes, statusResourceAttributes())
	maps.Copy(attributes, waitBehaviorAttributes())

	return genNatsSchema(attributes)
}

func natsDataSourceSchema() dsschema.Schema {
	attributes := identityDataSourceAttributes("NATS instance name.")

	maps.Copy(attributes, statusDataSourceAttributes())

	return genNatsDataSourceSchema(attributes)
}
