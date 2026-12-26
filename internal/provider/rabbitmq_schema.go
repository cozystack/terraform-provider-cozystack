package provider

import (
	"maps"

	dsschema "github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	rschema "github.com/hashicorp/terraform-plugin-framework/resource/schema"
)

func rabbitmqSchema() rschema.Schema {
	attributes := identityResourceAttributes("RabbitMQ instance name (`metadata.name`). Immutable.")
	attributes[attrSchedulingClass] = appSchedulingClassAttribute()

	maps.Copy(attributes, statusResourceAttributes())
	maps.Copy(attributes, waitBehaviorAttributes())

	return genRabbitmqSchema(attributes)
}

func rabbitmqDataSourceSchema() dsschema.Schema {
	attributes := identityDataSourceAttributes("RabbitMQ instance name.")

	maps.Copy(attributes, statusDataSourceAttributes())

	return genRabbitmqDataSourceSchema(attributes)
}
