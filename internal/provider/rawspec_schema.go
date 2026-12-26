package provider

import (
	"maps"

	"github.com/hashicorp/terraform-plugin-framework-jsontypes/jsontypes"
	dsschema "github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	rschema "github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
)

// rawSpecSchema builds a resource schema for a cluster-scoped kind whose spec is
// surfaced as a single normalized-JSON object.
func rawSpecSchema(schemaDesc, nameDesc, specDesc string) rschema.Schema {
	attributes := clusterIdentityResourceAttributes(nameDesc)

	maps.Copy(attributes, map[string]rschema.Attribute{
		"spec": rawSpecResourceAttribute(specDesc),
	})
	maps.Copy(attributes, statusResourceAttributes())
	maps.Copy(attributes, waitBehaviorAttributes())

	return rschema.Schema{MarkdownDescription: schemaDesc, Attributes: attributes}
}

// rawSpecResourceAttribute returns the spec attribute. An update replaces the
// whole spec, so a spec left out of the configuration is sent as stored rather
// than as an empty object.
func rawSpecResourceAttribute(description string) rschema.StringAttribute {
	return rschema.StringAttribute{
		Optional:      true,
		Computed:      true,
		CustomType:    jsontypes.NormalizedType{},
		Validators:    []validator.String{jsonObject()},
		PlanModifiers: []planmodifier.String{stringplanmodifier.UseNonNullStateForUnknown()},
		MarkdownDescription: description + " Removing the attribute from the configuration keeps the " +
			"stored spec on an in-place update; a replacement sends an empty spec for the new object.",
	}
}

// rawSpecDataSourceSchema builds the matching data source schema.
func rawSpecDataSourceSchema(schemaDesc, nameDesc string) dsschema.Schema {
	attributes := clusterIdentityDataSourceAttributes(nameDesc)

	maps.Copy(attributes, map[string]dsschema.Attribute{
		"spec": dsschema.StringAttribute{
			Computed:            true,
			CustomType:          jsontypes.NormalizedType{},
			MarkdownDescription: "Full object spec as JSON.",
		},
	})
	maps.Copy(attributes, statusDataSourceAttributes())

	return dsschema.Schema{MarkdownDescription: schemaDesc, Attributes: attributes}
}

// rawSpecNsSchema builds a resource schema for a namespaced kind whose spec is
// surfaced as a single normalized-JSON object.
func rawSpecNsSchema(schemaDesc, nameDesc, specDesc string) rschema.Schema {
	attributes := identityResourceAttributes(nameDesc)

	maps.Copy(attributes, map[string]rschema.Attribute{
		"spec": rawSpecResourceAttribute(specDesc),
	})
	maps.Copy(attributes, statusResourceAttributes())
	maps.Copy(attributes, waitBehaviorAttributes())

	return rschema.Schema{MarkdownDescription: schemaDesc, Attributes: attributes}
}

// rawSpecNsDataSourceSchema builds the matching namespaced data source schema.
func rawSpecNsDataSourceSchema(schemaDesc, nameDesc string) dsschema.Schema {
	attributes := identityDataSourceAttributes(nameDesc)

	maps.Copy(attributes, map[string]dsschema.Attribute{
		"spec": dsschema.StringAttribute{
			Computed:            true,
			CustomType:          jsontypes.NormalizedType{},
			MarkdownDescription: "Full object spec as JSON.",
		},
	})
	maps.Copy(attributes, statusDataSourceAttributes())

	return dsschema.Schema{MarkdownDescription: schemaDesc, Attributes: attributes}
}

func packageSourceSchema() rschema.Schema {
	return rawSpecSchema(
		"A Cozystack PackageSource (cluster-scoped, `cozystack.io` group): defines where "+
			"packages come from and their variants. The spec is a platform document, surfaced as JSON.",
		"PackageSource name (`metadata.name`). Immutable.",
		"Full PackageSource spec as JSON (`sourceRef`, `variants`).",
	)
}

func packageSourceDataSourceSchema() dsschema.Schema {
	return rawSpecDataSourceSchema("Read an existing Cozystack PackageSource by name.", "PackageSource name.")
}

func applicationDefinitionSchema() rschema.Schema {
	return rawSpecSchema(
		"A Cozystack ApplicationDefinition (cluster-scoped, `cozystack.io` group): registers a "+
			"tenant application kind. The spec is a platform document, surfaced as JSON.",
		"ApplicationDefinition name (`metadata.name`). Immutable.",
		"Full ApplicationDefinition spec as JSON (`application`, `release`, selectors, `dashboard`).",
	)
}

func applicationDefinitionDataSourceSchema() dsschema.Schema {
	return rawSpecDataSourceSchema("Read an existing Cozystack ApplicationDefinition by name.", "ApplicationDefinition name.")
}

func schedulingClassSchema() rschema.Schema {
	return rawSpecSchema(
		"A Cozystack SchedulingClass (cluster-scoped, `cozystack.io` group): named placement policy "+
			"(nodeSelector/affinities/topologySpreadConstraints). The spec is surfaced as JSON.",
		"SchedulingClass name (`metadata.name`). Immutable.",
		"Full SchedulingClass spec as JSON (`nodeSelector`, `nodeAffinity`, `podAffinity`, "+
			"`podAntiAffinity`, `topologySpreadConstraints`).",
	)
}

func schedulingClassDataSourceSchema() dsschema.Schema {
	return rawSpecDataSourceSchema("Read an existing Cozystack SchedulingClass by name.", "SchedulingClass name.")
}

// backups.cozystack.io group.

func backupClassSchema() rschema.Schema {
	return rawSpecSchema("A Cozystack BackupClass (cluster-scoped): a named backup configuration.",
		"BackupClass name. Immutable.", "Full BackupClass spec as JSON.")
}

func backupClassDataSourceSchema() dsschema.Schema {
	return rawSpecDataSourceSchema("Read a Cozystack BackupClass by name.", "BackupClass name.")
}

func backupSchema() rschema.Schema {
	return rawSpecNsSchema("A Cozystack Backup of a tenant application.",
		"Backup name. Immutable.", "Full Backup spec as JSON.")
}

func backupDataSourceSchema() dsschema.Schema {
	return rawSpecNsDataSourceSchema("Read a Cozystack Backup by name and namespace.", "Backup name.")
}

func backupJobSchema() rschema.Schema {
	return rawSpecNsSchema("A Cozystack BackupJob (a single backup execution).",
		"BackupJob name. Immutable.", "Full BackupJob spec as JSON.")
}

func backupJobDataSourceSchema() dsschema.Schema {
	return rawSpecNsDataSourceSchema("Read a Cozystack BackupJob by name and namespace.", "BackupJob name.")
}

// Plan and RestoreJob are typed (see backups_typed.go), not raw-spec.

// gateway.cozystack.io group.

func tenantGatewaySchema() rschema.Schema {
	return rawSpecNsSchema(
		"A Cozystack TenantGateway (`gateway.cozystack.io` group): declares a tenant's "+
			"per-namespace Gateway API / Cilium Gateway. The cozystack-controller reconciles the "+
			"actual Gateway and per-listener Certificate resources from this CR.",
		"TenantGateway name. Immutable.",
		"Full TenantGateway spec as JSON (`apex`, `certMode`, `issuerName`, `dns01`, "+
			"`wildcardSecretRef`, `attachedNamespaces`, `tlsPassthroughServices`, `gatewayClassName`).",
	)
}

func tenantGatewayDataSourceSchema() dsschema.Schema {
	return rawSpecNsDataSourceSchema("Read a Cozystack TenantGateway by name and namespace.", "TenantGateway name.")
}
