package provider

import (
	"maps"

	dsschema "github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	rschema "github.com/hashicorp/terraform-plugin-framework/resource/schema"
)

func qdrantSchema() rschema.Schema {
	attributes := identityResourceAttributes("Qdrant instance name (`metadata.name`). Immutable.")
	attributes[attrSchedulingClass] = appSchedulingClassAttribute()

	maps.Copy(attributes, statusResourceAttributes())
	maps.Copy(attributes, waitBehaviorAttributes())

	return genQdrantSchema(attributes)
}

func qdrantDataSourceSchema() dsschema.Schema {
	attributes := identityDataSourceAttributes("Qdrant instance name.")

	maps.Copy(attributes, statusDataSourceAttributes())

	return genQdrantDataSourceSchema(attributes)
}
