package provider

import (
	"maps"

	dsschema "github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	rschema "github.com/hashicorp/terraform-plugin-framework/resource/schema"
)

func mariadbSchema() rschema.Schema {
	attributes := identityResourceAttributes("MariaDB instance name (`metadata.name`). Immutable.")
	attributes[attrSchedulingClass] = appSchedulingClassAttribute()

	maps.Copy(attributes, statusResourceAttributes())
	maps.Copy(attributes, waitBehaviorAttributes())

	return genMariadbSchema(attributes)
}

func mariadbDataSourceSchema() dsschema.Schema {
	attributes := identityDataSourceAttributes("MariaDB instance name.")

	maps.Copy(attributes, statusDataSourceAttributes())

	return genMariadbDataSourceSchema(attributes)
}
