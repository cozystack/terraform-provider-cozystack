package provider

import (
	"maps"

	dsschema "github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	rschema "github.com/hashicorp/terraform-plugin-framework/resource/schema"
)

func openbaoSchema() rschema.Schema {
	attributes := identityResourceAttributes("OpenBAO instance name (`metadata.name`). Immutable.")
	attributes[attrSchedulingClass] = appSchedulingClassAttribute()

	maps.Copy(attributes, statusResourceAttributes())
	maps.Copy(attributes, waitBehaviorAttributes())

	return genOpenbaoSchema(attributes)
}

func openbaoDataSourceSchema() dsschema.Schema {
	attributes := identityDataSourceAttributes("OpenBAO instance name.")

	maps.Copy(attributes, statusDataSourceAttributes())

	return genOpenbaoDataSourceSchema(attributes)
}
