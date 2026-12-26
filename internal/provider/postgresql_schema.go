package provider

import (
	"maps"

	dsschema "github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	rschema "github.com/hashicorp/terraform-plugin-framework/resource/schema"
)

func postgresSchema() rschema.Schema {
	attributes := identityResourceAttributes("Postgres instance name (`metadata.name`). Immutable.")
	attributes[attrSchedulingClass] = appSchedulingClassAttribute()
	attributes["endpoints"] = rschema.SingleNestedAttribute{
		Computed: true,
		MarkdownDescription: "Connection endpoints (from the CNPG `postgres-<name>-rw`/`postgres-<name>-ro` Services). " +
			"Populated once the instance is ready.",
		Attributes: map[string]rschema.Attribute{
			"host":      rschema.StringAttribute{Computed: true, MarkdownDescription: "Primary (read-write) service host."},
			"read_host": rschema.StringAttribute{Computed: true, MarkdownDescription: "Replica (read-only) service host."},
			"port":      rschema.Int64Attribute{Computed: true, MarkdownDescription: "PostgreSQL port."},
		},
	}

	maps.Copy(attributes, statusResourceAttributes())
	maps.Copy(attributes, waitBehaviorAttributes())

	return genPostgresSchema(attributes)
}

func postgresDataSourceSchema() dsschema.Schema {
	attributes := identityDataSourceAttributes("Postgres instance name.")
	attributes["endpoints"] = dsschema.SingleNestedAttribute{
		Computed:            true,
		MarkdownDescription: "Connection endpoints.",
		Attributes: map[string]dsschema.Attribute{
			"host":      dsschema.StringAttribute{Computed: true, MarkdownDescription: "Primary (read-write) service host."},
			"read_host": dsschema.StringAttribute{Computed: true, MarkdownDescription: "Replica (read-only) service host."},
			"port":      dsschema.Int64Attribute{Computed: true, MarkdownDescription: "PostgreSQL port."},
		},
	}

	maps.Copy(attributes, statusDataSourceAttributes())

	return genPostgresDataSourceSchema(attributes)
}
