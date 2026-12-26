package provider

import (
	"maps"

	dsschema "github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	rschema "github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
)

func tenantSchema() rschema.Schema {
	attributes := identityResourceAttributes("Tenant name (`metadata.name`): lowercase letters and digits, starting with a letter. Immutable.")
	attributes[attrNamespace] = rschema.StringAttribute{
		Required: true,
		MarkdownDescription: "Parent tenant namespace the tenant is created in " +
			"(the cluster root is `tenant-root`). Immutable.",
		PlanModifiers: []planmodifier.String{stringplanmodifier.RequiresReplace()},
	}

	maps.Copy(attributes, map[string]rschema.Attribute{
		"status_namespace": rschema.StringAttribute{
			Computed:            true,
			MarkdownDescription: "Namespace created for the tenant (`status.namespace`).",
			PlanModifiers:       []planmodifier.String{stringplanmodifier.UseNonNullStateForUnknown()},
		},
		attrReady: rschema.BoolAttribute{
			Computed:            true,
			MarkdownDescription: "Whether the tenant's `Ready` condition is true.",
		},
		attrUID: rschema.StringAttribute{
			Computed:            true,
			MarkdownDescription: "Server-assigned object UID (`metadata.uid`).",
		},
		"version": rschema.StringAttribute{
			Computed:            true,
			MarkdownDescription: "Deployed chart version (`status.version`).",
		},
	})
	maps.Copy(attributes, waitBehaviorAttributes())

	return genTenantSchema(attributes)
}

func tenantDataSourceSchema() dsschema.Schema {
	return genTenantDataSourceSchema(map[string]dsschema.Attribute{
		attrID:        dsschema.StringAttribute{Computed: true, MarkdownDescription: "Synthetic identifier `namespace/name`."},
		attrName:      dsschema.StringAttribute{Required: true, MarkdownDescription: "Tenant name (`metadata.name`)."},
		attrNamespace: dsschema.StringAttribute{Required: true, MarkdownDescription: "Parent tenant namespace."},

		"status_namespace": dsschema.StringAttribute{Computed: true, MarkdownDescription: "Namespace created for the tenant."},
		attrReady:          dsschema.BoolAttribute{Computed: true, MarkdownDescription: "Whether the tenant's `Ready` condition is true."},
		attrUID:            dsschema.StringAttribute{Computed: true, MarkdownDescription: "Server-assigned object UID (`metadata.uid`)."},
		"version":          dsschema.StringAttribute{Computed: true, MarkdownDescription: "Deployed chart version."},
	})
}
