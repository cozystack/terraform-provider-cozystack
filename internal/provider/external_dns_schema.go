package provider

import (
	"maps"

	dsschema "github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	rschema "github.com/hashicorp/terraform-plugin-framework/resource/schema"
)

func externalDNSSchema() rschema.Schema {
	attributes := identityResourceAttributes("ExternalDNS instance name (`metadata.name`). Immutable.")
	attributes[attrSchedulingClass] = appSchedulingClassAttribute()

	maps.Copy(attributes, statusResourceAttributes())
	maps.Copy(attributes, waitBehaviorAttributes())

	return genExternalDnsSchema(attributes)
}

func externalDNSDataSourceSchema() dsschema.Schema {
	attributes := identityDataSourceAttributes("ExternalDNS instance name.")

	maps.Copy(attributes, statusDataSourceAttributes())

	return genExternalDnsDataSourceSchema(attributes)
}
