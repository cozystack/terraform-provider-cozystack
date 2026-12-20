package provider

import (
	"context"
	"maps"
	"regexp"

	"github.com/hashicorp/terraform-plugin-framework-validators/boolvalidator"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	dsschema "github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/path"
	rschema "github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/booldefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/int64default"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringdefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

func pgUsersResourceAttribute() rschema.MapNestedAttribute {
	return rschema.MapNestedAttribute{
		Optional: true,
		MarkdownDescription: "PostgreSQL users keyed by user name. A password cannot be set here: Cozystack " +
			"issues passwords through its credentials API (`core.cozystack.io`).",
		NestedObject: rschema.NestedAttributeObject{
			Attributes: map[string]rschema.Attribute{
				"replication": rschema.BoolAttribute{
					Optional: true, Computed: true,
					Default:             booldefault.StaticBool(false),
					MarkdownDescription: "Written to `replication`: whether the user has replication privileges.",
				},
				attrBypassRLS: rschema.BoolAttribute{
					Optional: true,
					MarkdownDescription: "Written to `bypassRls`: whether the user has the BYPASSRLS role attribute. " +
						"Left out of the user's entry when unset.",
				},
				attrCreateRole: rschema.BoolAttribute{
					Optional: true,
					MarkdownDescription: "Written to `createRole`; left out of the user's entry when unset. The chart " +
						"refuses to render a release in which it is `true`.",
				},
			},
		},
	}
}

func pgDatabasesResourceAttribute() rschema.MapNestedAttribute {
	return rschema.MapNestedAttribute{
		Optional:            true,
		MarkdownDescription: "Databases keyed by name.",
		NestedObject: rschema.NestedAttributeObject{
			Attributes: map[string]rschema.Attribute{
				"extensions": rschema.ListAttribute{
					Optional: true, ElementType: types.StringType,
					MarkdownDescription: "Enabled PostgreSQL extensions.",
				},
				"roles": rschema.SingleNestedAttribute{
					Optional:            true,
					MarkdownDescription: "User roles for this database.",
					Attributes: map[string]rschema.Attribute{
						"admin":    rschema.ListAttribute{Optional: true, ElementType: types.StringType, MarkdownDescription: "Users with admin privileges."},
						"readonly": rschema.ListAttribute{Optional: true, ElementType: types.StringType, MarkdownDescription: "Users with read-only privileges."},
					},
				},
			},
		},
	}
}

const postgresBackupDescription = "Backup configuration. Backups come from a `cozystack_backup_plan` or `cozystack_backup_job` on a BackupClass " +
	"such as the platform `cozy-default`; `enabled` is the switch for the legacy chart-managed backups, which " +
	"`use_system_bucket = true` keeps off. The per-release S3 settings are deprecated upstream in favour of the " +
	"platform-managed backup class and are deliberately left unmanaged. A flag left out of the configuration, by " +
	"omitting the block or a flag inside it, is not written, except that a flag stored as `true` keeps being " +
	"written; set it to `false` to turn it off. A replacement is planned as a create with no prior state, so a " +
	"stored `true` is not written into the new object: a flag that has to survive a replacement must be set in " +
	"the configuration. Other backup fields set outside Terraform are not carried over by an apply, except the S3 " +
	"fields a restore reads (`destinationPath`, `endpointURL`, `s3AccessKey`, `s3SecretKey`, " +
	"`s3CredentialsSecret`, `endpointCA`), which an apply keeps wherever the server holds them. An update that " +
	"writes `use_system_bucket = true` fails while the spec on the server holds `bootstrap.enabled = true`, as it " +
	"does during a restore."

func pgServerAttributes() map[string]rschema.Attribute {
	return map[string]rschema.Attribute{
		attrFlavor: rschema.StringAttribute{
			Optional: true, Computed: true,
			PlanModifiers: []planmodifier.String{
				stringplanmodifier.UseNonNullStateForUnknown(),
				stringplanmodifier.RequiresReplaceIf(pgFlavorChangeReplaces,
					"A configured flavor that differs from the stored one replaces the instance.",
					"A configured flavor that differs from the stored one replaces the instance."),
			},
			Validators: []validator.String{stringvalidator.OneOf("postgresql", "postgis")},
			MarkdownDescription: "Image flavor written to `flavor`: `postgresql`, or `postgis` for the PostGIS image. " +
				"While unset on create, the key is left out of the request and the value the server applies is " +
				"read back; an in-place update with the attribute unset writes back the value in state, so removing " +
				"it from the configuration keeps the stored flavor. A configured value that differs from the flavor " +
				"stored in state replaces the instance.",
		},
		attrAudit: pgAuditResourceAttribute(),
	}
}

func pgAuditResourceAttribute() rschema.SingleNestedAttribute {
	return rschema.SingleNestedAttribute{
		Optional: true, Computed: true,
		MarkdownDescription: "pgaudit settings, written to the spec's `audit`. " + pgUnsetDescription,
		Attributes: map[string]rschema.Attribute{
			attrEnabled: rschema.BoolAttribute{
				Optional: true, Computed: true,
				MarkdownDescription: "Written to `audit.enabled`, which enables PostgreSQL auditing.",
			},
			attrLog: rschema.StringAttribute{
				Optional: true, Computed: true,
				Validators: []validator.String{stringvalidator.RegexMatches(
					regexp.MustCompile(`^(\s*-?(read|write|function|role|ddl|misc_set|misc|all|none)\s*`+
						`(,\s*-?(read|write|function|role|ddl|misc_set|misc|all|none)\s*)*)?$`),
					"must be a comma-separated list of pgaudit classes, each optionally prefixed with `-`")},
				MarkdownDescription: "Written to `audit.log`: a comma-separated list of the pgaudit classes `read`, " +
					"`write`, `function`, `role`, `ddl`, `misc`, `misc_set`, `all` and `none`, each optionally " +
					"prefixed with `-`; the API default is `write, ddl, role`.",
			},
		},
	}
}

// pgTLSResourceAttribute is not computed: a block without flags flattens to
// null, so a configured block with neither flag is refused rather than planned
// against a null read.
func pgTLSResourceAttribute() rschema.SingleNestedAttribute {
	return rschema.SingleNestedAttribute{
		Optional:            true,
		MarkdownDescription: "TLS settings, written to the spec's `tls`. A flag left unset, or the whole block, is left out of the request.",
		Attributes: map[string]rschema.Attribute{
			attrEnabled: rschema.BoolAttribute{
				Optional:   true,
				Validators: []validator.Bool{boolvalidator.AtLeastOneOf(path.MatchRelative().AtParent().AtName(attrRequired))},
				MarkdownDescription: "Written to `tls.enabled`: whether the external hostnames are added to the " +
					"operator-managed server certificate.",
			},
			attrRequired: rschema.BoolAttribute{
				Optional: true,
				MarkdownDescription: "Written to `tls.required`: whether the server refuses remote sessions that " +
					"are not encrypted.",
			},
		},
	}
}

func postgresSchema() rschema.Schema {
	attributes := identityResourceAttributes("Postgres instance name (`metadata.name`). Immutable.")
	attributes[attrSchedulingClass] = appSchedulingClassAttribute()

	maps.Copy(attributes, map[string]rschema.Attribute{
		attrReplicas: rschema.Int64Attribute{
			Optional: true, Computed: true,
			Default:             int64default.StaticInt64(2),
			MarkdownDescription: "Number of PostgreSQL replicas.",
		},
		attrResources:       resourcesResourceAttribute(),
		attrResourcesPreset: presetAttribute("t1.micro"),
		attrSize: rschema.StringAttribute{
			Optional: true, Computed: true,
			Default:             stringdefault.StaticString("10Gi"),
			MarkdownDescription: "Persistent volume size (quantity, e.g. `10Gi`).",
		},
		attrStorageClass: storageClassAttribute(""),
		attrExternal:     externalAttribute(),
		specTLS:          pgTLSResourceAttribute(),
		specBackup:       backupResourceAttribute(postgresBackupDescription),
		attrVersion: rschema.StringAttribute{
			Optional: true, Computed: true,
			Default:             stringdefault.StaticString("v18"),
			Validators:          []validator.String{stringvalidator.OneOf("v18", "v17", "v16", "v15", "v14", "v13")},
			MarkdownDescription: "PostgreSQL major version (`v18`…`v13`).",
		},
		"users":     pgUsersResourceAttribute(),
		"databases": pgDatabasesResourceAttribute(),
		"endpoints": rschema.SingleNestedAttribute{
			Computed: true,
			MarkdownDescription: "Connection endpoints (from the CNPG `postgres-<name>-rw`/`postgres-<name>-ro` Services). " +
				"Populated once the instance is ready.",
			Attributes: map[string]rschema.Attribute{
				"host":      rschema.StringAttribute{Computed: true, MarkdownDescription: "Primary (read-write) service host."},
				"read_host": rschema.StringAttribute{Computed: true, MarkdownDescription: "Replica (read-only) service host."},
				"port":      rschema.Int64Attribute{Computed: true, MarkdownDescription: "PostgreSQL port."},
			},
		},
	})
	maps.Copy(attributes, pgServerAttributes())
	maps.Copy(attributes, statusResourceAttributes())
	maps.Copy(attributes, waitBehaviorAttributes())

	return genPostgresSchema(attributes)
}

func postgresDataSourceSchema() dsschema.Schema {
	attributes := identityDataSourceAttributes("Postgres instance name.")

	maps.Copy(attributes, map[string]dsschema.Attribute{
		"endpoints": dsschema.SingleNestedAttribute{
			Computed:            true,
			MarkdownDescription: "Connection endpoints.",
			Attributes: map[string]dsschema.Attribute{
				"host":      dsschema.StringAttribute{Computed: true, MarkdownDescription: "Primary (read-write) service host."},
				"read_host": dsschema.StringAttribute{Computed: true, MarkdownDescription: "Replica (read-only) service host."},
				"port":      dsschema.Int64Attribute{Computed: true, MarkdownDescription: "PostgreSQL port."},
			},
		},
	})
	maps.Copy(attributes, statusDataSourceAttributes())

	return genPostgresDataSourceSchema(attributes)
}

const pgUnsetDescription = "Unset, the key is left out of every request and the value the server applies is " +
	"read back. Removing a configured value plans no change: the spec keeps it until an update made for another " +
	"reason leaves it out."

// pgFlavorChangeReplaces replaces the instance when a known planned flavor
// differs from a stored one; RequiresReplaceIf calls it only on a difference. A
// null stored flavor was never read: the server returns one on every read.
func pgFlavorChangeReplaces(
	_ context.Context,
	req planmodifier.StringRequest,
	resp *stringplanmodifier.RequiresReplaceIfFuncResponse,
) {
	resp.RequiresReplace = !req.StateValue.IsNull() && !req.PlanValue.IsUnknown()
}
