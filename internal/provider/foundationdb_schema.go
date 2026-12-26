package provider

import (
	"maps"

	dsschema "github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	rschema "github.com/hashicorp/terraform-plugin-framework/resource/schema"
)

func foundationdbSchema() rschema.Schema {
	attributes := identityResourceAttributes("FoundationDB instance name (`metadata.name`). Immutable.")
	attributes[attrSchedulingClass] = appSchedulingClassAttribute()

	maps.Copy(attributes, statusResourceAttributes())
	maps.Copy(attributes, waitBehaviorAttributes())

	return genFoundationdbSchema(attributes)
}

func foundationdbDataSourceSchema() dsschema.Schema {
	attributes := identityDataSourceAttributes("FoundationDB instance name.")

	maps.Copy(attributes, statusDataSourceAttributes())

	return genFoundationdbDataSourceSchema(attributes)
}
