package provider

import (
	"maps"

	dsschema "github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	rschema "github.com/hashicorp/terraform-plugin-framework/resource/schema"
)

func vpnSchema() rschema.Schema {
	attributes := identityResourceAttributes("VPN name (`metadata.name`). Immutable.")
	attributes[attrSchedulingClass] = appSchedulingClassAttribute()

	maps.Copy(attributes, statusResourceAttributes())
	maps.Copy(attributes, waitBehaviorAttributes())

	return genVpnSchema(attributes)
}

func vpnDataSourceSchema() dsschema.Schema {
	attributes := identityDataSourceAttributes("VPN name.")

	maps.Copy(attributes, statusDataSourceAttributes())

	return genVpnDataSourceSchema(attributes)
}
