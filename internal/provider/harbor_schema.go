package provider

import (
	"maps"

	dsschema "github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	rschema "github.com/hashicorp/terraform-plugin-framework/resource/schema"
)

func harborSchema() rschema.Schema {
	attributes := identityResourceAttributes("Harbor instance name (`metadata.name`). Immutable.")
	attributes[attrSchedulingClass] = appSchedulingClassAttribute()

	maps.Copy(attributes, statusResourceAttributes())
	maps.Copy(attributes, waitBehaviorAttributes())

	return genHarborSchema(attributes)
}

func harborDataSourceSchema() dsschema.Schema {
	attributes := identityDataSourceAttributes("Harbor instance name.")

	maps.Copy(attributes, statusDataSourceAttributes())

	return genHarborDataSourceSchema(attributes)
}
