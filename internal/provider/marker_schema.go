package provider

import (
	"maps"

	dsschema "github.com/hashicorp/terraform-plugin-framework/datasource/schema"
)

func markerDataSourceSchema(schemaDesc, nameDesc string) dsschema.Schema {
	attributes := clusterIdentityDataSourceAttributes(nameDesc)
	maps.Copy(attributes, statusDataSourceAttributes())

	return dsschema.Schema{MarkdownDescription: schemaDesc, Attributes: attributes}
}

func markerNsDataSourceSchema(schemaDesc, nameDesc string) dsschema.Schema {
	attributes := identityDataSourceAttributes(nameDesc)
	maps.Copy(attributes, statusDataSourceAttributes())

	return dsschema.Schema{MarkdownDescription: schemaDesc, Attributes: attributes}
}

func tenantNamespaceDataSourceSchema() dsschema.Schema {
	return markerDataSourceSchema("Read a Cozystack TenantNamespace by name.", "TenantNamespace name.")
}

func tenantModuleDataSourceSchema() dsschema.Schema {
	return markerNsDataSourceSchema("Read a Cozystack TenantModule by name and namespace.", "TenantModule name.")
}
