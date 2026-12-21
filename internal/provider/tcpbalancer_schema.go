package provider

import (
	"maps"

	dsschema "github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	rschema "github.com/hashicorp/terraform-plugin-framework/resource/schema"
)

func tcpbalancerSchema() rschema.Schema {
	attributes := identityResourceAttributes("TCPBalancer instance name (`metadata.name`). Immutable.")
	attributes[attrSchedulingClass] = appSchedulingClassAttribute()

	maps.Copy(attributes, statusResourceAttributes())
	maps.Copy(attributes, waitBehaviorAttributes())

	return genTcpbalancerSchema(attributes)
}

func tcpbalancerDataSourceSchema() dsschema.Schema {
	attributes := identityDataSourceAttributes("TCPBalancer instance name.")

	maps.Copy(attributes, statusDataSourceAttributes())

	return genTcpbalancerDataSourceSchema(attributes)
}
