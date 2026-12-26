package provider

import (
	"maps"

	dsschema "github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	rschema "github.com/hashicorp/terraform-plugin-framework/resource/schema"
)

func mongodbSchema() rschema.Schema {
	attributes := identityResourceAttributes("MongoDB instance name (`metadata.name`). Immutable.")
	attributes[attrSchedulingClass] = appSchedulingClassAttribute()

	maps.Copy(attributes, statusResourceAttributes())
	maps.Copy(attributes, waitBehaviorAttributes())

	return genMongodbSchema(attributes)
}

func mongodbDataSourceSchema() dsschema.Schema {
	attributes := identityDataSourceAttributes("MongoDB instance name.")

	maps.Copy(attributes, statusDataSourceAttributes())

	return genMongodbDataSourceSchema(attributes)
}
