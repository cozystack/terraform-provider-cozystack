package provider

import (
	"maps"

	dsschema "github.com/hashicorp/terraform-plugin-framework/datasource/schema"
)

func markerDataSourceSchema(schemaDesc, nameDesc string) dsschema.Schema {
	attributes := clusterIdentityDataSourceAttributes(nameDesc)
	attributes[attrUID] = statusDataSourceAttributes()[attrUID]

	return dsschema.Schema{MarkdownDescription: schemaDesc, Attributes: attributes}
}

func markerNsDataSourceSchema(schemaDesc, nameDesc string) dsschema.Schema {
	attributes := identityDataSourceAttributes(nameDesc)
	maps.Copy(attributes, statusDataSourceAttributes())

	return dsschema.Schema{MarkdownDescription: schemaDesc, Attributes: attributes}
}

func tenantNamespaceDataSourceSchema() dsschema.Schema {
	return markerDataSourceSchema("Read a Cozystack TenantNamespace by name: the read-only view the API serves "+
		"of a Namespace whose name starts with `tenant-`. Creating a `cozystack_tenant` creates its namespace.",
		"TenantNamespace name.")
}

func tenantModuleDataSourceSchema() dsschema.Schema {
	return markerNsDataSourceSchema("Read a Cozystack TenantModule by name and namespace: the read-only view "+
		"the API serves of a HelmRelease labelled `internal.cozystack.io/tenantmodule: \"true\"`. The tenant "+
		"chart creates these HelmReleases; `cozystack_tenant` flags such as `etcd` and `monitoring` enable "+
		"the matching modules.", "TenantModule name, the same as its HelmRelease (e.g. `etcd`).")
}
