package provider

import (
	"maps"

	dsschema "github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	rschema "github.com/hashicorp/terraform-plugin-framework/resource/schema"
)

func opensearchSchema() rschema.Schema {
	attributes := identityResourceAttributes("OpenSearch instance name (`metadata.name`). Immutable.")
	attributes[attrSchedulingClass] = appSchedulingClassAttribute()

	maps.Copy(attributes, statusResourceAttributes())
	maps.Copy(attributes, waitBehaviorAttributes())

	return genOpensearchSchema(attributes)
}

func opensearchDataSourceSchema() dsschema.Schema {
	attributes := identityDataSourceAttributes("OpenSearch instance name.")

	maps.Copy(attributes, statusDataSourceAttributes())

	return genOpensearchDataSourceSchema(attributes)
}
