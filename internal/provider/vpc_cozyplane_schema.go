package provider

import (
	"maps"

	dsschema "github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	rschema "github.com/hashicorp/terraform-plugin-framework/resource/schema"
)

func vpcCozyplaneSchema() rschema.Schema {
	attributes := identityResourceAttributes("VirtualPrivateCloud instance name (`metadata.name`). Immutable.")

	maps.Copy(attributes, statusResourceAttributes())
	maps.Copy(attributes, waitBehaviorAttributes())

	return genVpcCozyplaneSchema(attributes)
}

func vpcCozyplaneDataSourceSchema() dsschema.Schema {
	attributes := identityDataSourceAttributes("VirtualPrivateCloud instance name.")

	maps.Copy(attributes, statusDataSourceAttributes())

	return genVpcCozyplaneDataSourceSchema(attributes)
}
