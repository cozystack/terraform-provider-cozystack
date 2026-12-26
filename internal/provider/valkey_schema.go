package provider

import (
	"maps"

	dsschema "github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	rschema "github.com/hashicorp/terraform-plugin-framework/resource/schema"
)

func valkeySchema() rschema.Schema {
	attributes := identityResourceAttributes("Valkey instance name (`metadata.name`). Immutable. " +
		"Use at most 41 characters: the API of Cozystack v1.8.0 accepts up to 46, but its operator refuses a name " +
		"longer than 48 characters with the prefix `valkey-`, and no instance appears.")
	attributes[attrSchedulingClass] = appSchedulingClassAttribute()

	maps.Copy(attributes, statusResourceAttributes())
	maps.Copy(attributes, waitBehaviorAttributes())

	return genValkeySchema(attributes)
}

func valkeyDataSourceSchema() dsschema.Schema {
	attributes := identityDataSourceAttributes("Valkey instance name.")

	maps.Copy(attributes, statusDataSourceAttributes())

	return genValkeyDataSourceSchema(attributes)
}
