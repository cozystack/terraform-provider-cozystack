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
		"of a Namespace whose name starts with `tenant-`. Creating a `cozystack_tenant` creates its namespace. "+
		"A caller needs the RBAC right to `get` `tenantnamespaces` in `core.cozystack.io`, which for this "+
		"cluster-scoped resource comes through a ClusterRoleBinding; Cozystack v1.8.1 gives it to every "+
		"authenticated user. On top of RBAC, the v1.8.1 API answers only a caller in the group `system:masters` or "+
		"`cozystack-cluster-admin`, or one that a RoleBinding in that namespace names, as a user, a ServiceAccount "+
		"or a group; such a RoleBinding alone is not enough without the RBAC right. This second check does not look "+
		"at ClusterRoleBindings: a ServiceAccount token, `in_cluster` included, gets `forbidden` even with "+
		"`cluster-admin` until a RoleBinding in the tenant namespace names the ServiceAccount or a group it is in.",
		"TenantNamespace name.")
}

func tenantModuleDataSourceSchema() dsschema.Schema {
	return markerNsDataSourceSchema("Read a Cozystack TenantModule by name and namespace: the read-only view "+
		"the API serves of a HelmRelease labelled `internal.cozystack.io/tenantmodule: \"true\"`. The tenant "+
		"chart creates these HelmReleases; `cozystack_tenant` flags such as `etcd` and `monitoring` enable "+
		"the matching modules.", "TenantModule name, the same as its HelmRelease (e.g. `etcd`).")
}
