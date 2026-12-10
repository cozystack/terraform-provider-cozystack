package provider

import (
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
		MarkdownDescription: "PostgreSQL users keyed by user name. The platform generates every user's password " +
			"and keeps it in the `postgres-<name>-credentials` Secret; it cannot be set here.",
		NestedObject: rschema.NestedAttributeObject{
			Attributes: map[string]rschema.Attribute{
				"replication": rschema.BoolAttribute{
					Optional: true, Computed: true,
					Default:             booldefault.StaticBool(false),
					MarkdownDescription: "Whether the user has replication privileges.",
				},
				attrBypassRLS: rschema.BoolAttribute{
					Optional: true,
					MarkdownDescription: "Written to `bypassRls`: whether the user bypasses row-level security " +
						"policies (BYPASSRLS). Left out of the spec when unset.",
				},
				attrCreateRole: rschema.BoolAttribute{
					Optional: true,
					MarkdownDescription: "Written to `createRole`; left out of the spec when unset. The chart " +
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

// pgServerAttributes returns the attributes for the server-defaulted spec keys,
// which carry no provider-side default.
func pgServerAttributes() map[string]rschema.Attribute {
	return map[string]rschema.Attribute{
		attrFlavor: rschema.StringAttribute{
			Optional: true, Computed: true,
			PlanModifiers: []planmodifier.String{stringplanmodifier.UseNonNullStateForUnknown()},
			Validators:    []validator.String{stringvalidator.OneOf("postgresql", "postgis")},
			MarkdownDescription: "Image flavor written to `flavor`: `postgresql`, or `postgis` for the PostGIS image. " +
				"While unset on create, the key is left out of the spec and the value the server applies is read " +
				"back; once the instance exists, an unset attribute keeps the value in state. A change on an existing " +
				"instance is written to the spec, but the chart refuses to render it.",
		},
		attrAllowCollationChange: rschema.BoolAttribute{
			Optional: true, Computed: true,
			MarkdownDescription: "Written to `allowCollationChange`, which allows an instance created on a Debian " +
				"bullseye image to move to the current image without a clean locale check. Set it to `true` only in " +
				"a maintenance window: until the indexes on text are rebuilt after the move, replicas can return " +
				"wrong results and unique indexes can accept duplicates. Unset, the key is left " +
				"out of every request and the value the server applies is read back. Removing a configured value " +
				"plans no change: the spec keeps it until an update made for another reason puts it back on the " +
				"default `false`.",
		},
		attrAudit: pgAuditResourceAttribute(),
	}
}

func pgAuditResourceAttribute() rschema.SingleNestedAttribute {
	return rschema.SingleNestedAttribute{
		Optional: true, Computed: true,
		MarkdownDescription: "pgaudit settings, written to the spec's `audit`. A field left unset is left out of " +
			"every request, and the value the server applies is read back. Removing a configured field plans no " +
			"change: the spec keeps it until an update made for another reason puts it back on its default.",
		Attributes: map[string]rschema.Attribute{
			attrEnabled: rschema.BoolAttribute{
				Optional: true, Computed: true,
				MarkdownDescription: "Written to `audit.enabled`: whether connections and the audited statement classes " +
					"are written to the instance log; the API default is `false`. Changing it restarts PostgreSQL, " +
					"including when an update made for another reason puts a removed `true` back on the default.",
			},
			attrLog: rschema.StringAttribute{
				Optional: true, Computed: true,
				Validators: []validator.String{stringvalidator.RegexMatches(
					regexp.MustCompile(`^(\s*-?(read|write|function|role|ddl|misc_set|misc|all|none)\s*`+
						`(,\s*-?(read|write|function|role|ddl|misc_set|misc|all|none)\s*)*)?$`),
					"must be a comma-separated list of pgaudit classes, each optionally prefixed with `-`")},
				MarkdownDescription: "Written to `audit.log`: the comma-separated pgaudit classes recorded while " +
					"`enabled` is `true` (`read`, `write`, `function`, `role`, `ddl`, `misc`, `misc_set`, `all`, " +
					"`none`), each optionally prefixed with `-` to subtract it from `all`; the API default is " +
					"`write, ddl, role`.",
			},
		},
	}
}

// pgTLSResourceAttribute is not computed: the server reads an untouched instance
// back as an empty block, which flattens to null. A block with neither flag
// would do the same against a non-null configuration, so it is refused.
func pgTLSResourceAttribute() rschema.SingleNestedAttribute {
	return rschema.SingleNestedAttribute{
		Optional:            true,
		MarkdownDescription: "TLS settings, written to the spec's `tls`. A flag left unset, or the whole block, is left out of the spec.",
		Attributes: map[string]rschema.Attribute{
			attrEnabled: rschema.BoolAttribute{
				Optional:   true,
				Validators: []validator.Bool{boolvalidator.AtLeastOneOf(path.MatchRelative().AtParent().AtName(attrRequired))},
				MarkdownDescription: "Written to `tls.enabled`: whether the external hostnames are added to the " +
					"operator-managed server certificate. It does not turn TLS on or off on the wire.",
			},
			attrRequired: rschema.BoolAttribute{
				Optional: true,
				MarkdownDescription: "Written to `tls.required`: whether the server refuses sessions that are not " +
					"encrypted, from in-cluster clients too.",
			},
		},
	}
}

func pgTLSDataSourceAttribute() dsschema.SingleNestedAttribute {
	return dsschema.SingleNestedAttribute{
		Computed:            true,
		MarkdownDescription: "TLS settings. Null when neither flag is set.",
		Attributes: map[string]dsschema.Attribute{
			attrEnabled: dsschema.BoolAttribute{
				Computed:            true,
				MarkdownDescription: "Whether the external hostnames are added to the server certificate. Null when it follows `external`.",
			},
			attrRequired: dsschema.BoolAttribute{
				Computed:            true,
				MarkdownDescription: "Whether the server refuses sessions that are not encrypted. Null when it follows `external`.",
			},
		},
	}
}

func pgServerDataSourceAttributes() map[string]dsschema.Attribute {
	return map[string]dsschema.Attribute{
		attrFlavor: dsschema.StringAttribute{Computed: true, MarkdownDescription: "Image flavor."},
		attrAllowCollationChange: dsschema.BoolAttribute{
			Computed: true,
			MarkdownDescription: "Whether an instance created on a Debian bullseye image may move to the current " +
				"image without a clean locale check.",
		},
		attrAudit: dsschema.SingleNestedAttribute{
			Computed:            true,
			MarkdownDescription: "pgaudit settings.",
			Attributes: map[string]dsschema.Attribute{
				attrEnabled: dsschema.BoolAttribute{Computed: true, MarkdownDescription: "Whether pgaudit is enabled."},
				attrLog:     dsschema.StringAttribute{Computed: true, MarkdownDescription: "The pgaudit classes recorded."},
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
		specBackup: backupResourceAttribute(
			"Backup configuration. Only the system-bucket opt-in is managed here — the per-release S3 " +
				"settings are deprecated upstream in favour of the platform-managed backup class and are " +
				"deliberately left unmanaged. Omitting the block leaves the flag to the server; once an " +
				"instance has opted in, set `use_system_bucket = false` to opt back out, because deleting " +
				"the block keeps the last applied value. Like every unmanaged part of the spec, backup " +
				"fields set outside Terraform are not carried over by an apply.",
		),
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

	return rschema.Schema{
		MarkdownDescription: "A Cozystack managed PostgreSQL instance, deployed inside a tenant namespace. " +
			"The postgresql tuning, quorum, and bootstrap blocks use server defaults.",
		Attributes: attributes,
	}
}

func postgresDataSourceSchema() dsschema.Schema {
	attributes := identityDataSourceAttributes("Postgres instance name.")
	attributes[attrSchedulingClass] = appSchedulingClassDataSourceAttribute()

	rolesDS := dsschema.SingleNestedAttribute{
		Computed:            true,
		MarkdownDescription: "User roles for this database.",
		Attributes: map[string]dsschema.Attribute{
			"admin":    dsschema.ListAttribute{Computed: true, ElementType: types.StringType, MarkdownDescription: "Admin users."},
			"readonly": dsschema.ListAttribute{Computed: true, ElementType: types.StringType, MarkdownDescription: "Read-only users."},
		},
	}

	maps.Copy(attributes, map[string]dsschema.Attribute{
		attrReplicas:        dsschema.Int64Attribute{Computed: true, MarkdownDescription: "Number of replicas."},
		attrResources:       resourcesDataSourceAttribute(),
		attrResourcesPreset: dsschema.StringAttribute{Computed: true, MarkdownDescription: "Sizing preset."},
		attrSize:            dsschema.StringAttribute{Computed: true, MarkdownDescription: "Persistent volume size."},
		attrStorageClass:    dsschema.StringAttribute{Computed: true, MarkdownDescription: "StorageClass used to store the data."},
		attrExternal:        dsschema.BoolAttribute{Computed: true, MarkdownDescription: "Whether external access is enabled."},
		specTLS:             pgTLSDataSourceAttribute(),
		specBackup:          backupDataSourceAttribute("Backup configuration, limited to the system-bucket opt-in."),
		attrVersion:         dsschema.StringAttribute{Computed: true, MarkdownDescription: "PostgreSQL major version."},
		"users": dsschema.MapNestedAttribute{
			Computed:            true,
			MarkdownDescription: "PostgreSQL users keyed by user name.",
			NestedObject: dsschema.NestedAttributeObject{
				Attributes: map[string]dsschema.Attribute{
					"replication":  dsschema.BoolAttribute{Computed: true, MarkdownDescription: "Whether the user has replication privileges."},
					attrBypassRLS:  dsschema.BoolAttribute{Computed: true, MarkdownDescription: "Whether the user bypasses row-level security policies."},
					attrCreateRole: dsschema.BoolAttribute{Computed: true, MarkdownDescription: "The user's `createRole`."},
				},
			},
		},
		"databases": dsschema.MapNestedAttribute{
			Computed:            true,
			MarkdownDescription: "Databases keyed by name.",
			NestedObject: dsschema.NestedAttributeObject{
				Attributes: map[string]dsschema.Attribute{
					"extensions": dsschema.ListAttribute{Computed: true, ElementType: types.StringType, MarkdownDescription: "Enabled extensions."},
					"roles":      rolesDS,
				},
			},
		},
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
	maps.Copy(attributes, pgServerDataSourceAttributes())
	maps.Copy(attributes, statusDataSourceAttributes())

	return dsschema.Schema{
		MarkdownDescription: "Read an existing Cozystack PostgreSQL instance by name and namespace.",
		Attributes:          attributes,
	}
}
