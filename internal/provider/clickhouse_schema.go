package provider

import (
	"maps"

	dsschema "github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	rschema "github.com/hashicorp/terraform-plugin-framework/resource/schema"
)

func clickhouseSchema() rschema.Schema {
	attributes := identityResourceAttributes("ClickHouse instance name (`metadata.name`). Immutable.")
	attributes[attrSchedulingClass] = appSchedulingClassAttribute()

	maps.Copy(attributes, statusResourceAttributes())
	maps.Copy(attributes, waitBehaviorAttributes())

	return genClickhouseSchema(attributes)
}

func clickhouseDataSourceSchema() dsschema.Schema {
	attributes := identityDataSourceAttributes("ClickHouse instance name.")

	maps.Copy(attributes, statusDataSourceAttributes())

	return genClickhouseDataSourceSchema(attributes)
}
