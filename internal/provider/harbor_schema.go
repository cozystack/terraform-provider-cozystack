package provider

import (
	"maps"

	dsschema "github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	rschema "github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

func harborSchema() rschema.Schema {
	attributes := identityResourceAttributes("Harbor instance name (`metadata.name`). Immutable.")
	attributes[attrSchedulingClass] = appSchedulingClassAttribute()

	maps.Copy(attributes, map[string]rschema.Attribute{
		attrHost: rschema.StringAttribute{
			Optional: true, Computed: true,
			PlanModifiers: []planmodifier.String{stringplanmodifier.UseNonNullStateForUnknown()},
			MarkdownDescription: "Hostname for external access to Harbor. An empty value, or one left unset " +
				"on create, writes no host, and the server uses `harbor-<name>.<tenant host>`. Removing the " +
				"attribute from the configuration keeps the host stored in the spec on an in-place update.",
		},
		attrStorageClass: storageClassAttribute(""),
	})
	maps.Copy(attributes, harborServerDefaultedAttributes())
	maps.Copy(attributes, statusResourceAttributes())
	maps.Copy(attributes, waitBehaviorAttributes())

	return rschema.Schema{
		MarkdownDescription: "A Cozystack managed Harbor registry, deployed inside a tenant namespace. " +
			"The core, registry, jobservice, trivy, database, and redis component blocks use server defaults.",
		Attributes: attributes,
	}
}

// harborServerDefaultedAttributes returns the attributes whose spec keys carry
// an API default the server reads back, so none has a provider default.
func harborServerDefaultedAttributes() map[string]rschema.Attribute {
	return map[string]rschema.Attribute{
		"management_whitelist": rschema.ListAttribute{
			Optional: true, Computed: true, ElementType: types.StringType,
			MarkdownDescription: "IP addresses or CIDR ranges allowed to reach the Harbor web portal and API, " +
				"written to `managementWhitelist`. An empty list adds no restriction of its own. With Ingress, a " +
				"non-empty list does not restrict `/v2/` or `/service/token`, and it replaces the tenant ingress " +
				"`whitelist` for the portal and API instead of narrowing it. The chart refuses to render a " +
				"non-empty list when the tenant publishes through Gateway API. " +
				harborUnsetDescription,
		},
	}
}

// harborUnsetDescription states what an unset server-defaulted attribute does.
const harborUnsetDescription = "Unset, the key is left out of every request and the value the server applies " +
	"is read back. Removing a configured value plans no change: the spec keeps it until an update made for " +
	"another reason leaves it out."

func harborDataSourceSchema() dsschema.Schema {
	attributes := identityDataSourceAttributes("Harbor instance name.")
	attributes[attrSchedulingClass] = appSchedulingClassDataSourceAttribute()

	maps.Copy(attributes, map[string]dsschema.Attribute{
		attrHost:         dsschema.StringAttribute{Computed: true, MarkdownDescription: "Hostname for external access to Harbor."},
		attrStorageClass: dsschema.StringAttribute{Computed: true, MarkdownDescription: "StorageClass used to store the data."},
		"management_whitelist": dsschema.ListAttribute{
			Computed: true, ElementType: types.StringType,
			MarkdownDescription: "IP addresses or CIDR ranges allowed to reach the Harbor web portal and API; " +
				"an empty list adds no restriction of its own. With Ingress, a non-empty list does not restrict " +
				"`/v2/` or `/service/token`, and it replaces the tenant ingress `whitelist` for the portal and API " +
				"instead of narrowing it.",
		},
	})
	maps.Copy(attributes, statusDataSourceAttributes())

	return dsschema.Schema{
		MarkdownDescription: "Read an existing Cozystack Harbor registry by name and namespace.",
		Attributes:          attributes,
	}
}
