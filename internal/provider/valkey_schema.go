package provider

import (
	"maps"

	dsschema "github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	rschema "github.com/hashicorp/terraform-plugin-framework/resource/schema"
)

func valkeySchema() rschema.Schema {
	attributes := identityResourceAttributes("Valkey instance name (`metadata.name`). Immutable.")
	attributes[attrSchedulingClass] = appSchedulingClassAttribute()

	maps.Copy(attributes, statusResourceAttributes())
	maps.Copy(attributes, waitBehaviorAttributes())

	return genValkeySchema(attributes)
}

func valkeyDataSourceSchema() dsschema.Schema {
	attributes := identityDataSourceAttributes("Valkey instance name.")

	maps.Copy(attributes, statusDataSourceAttributes())

	return genValkeyDataSourceSchema(attributes)
}
