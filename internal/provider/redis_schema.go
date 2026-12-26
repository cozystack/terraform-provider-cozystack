package provider

import (
	"maps"

	"github.com/hashicorp/terraform-plugin-framework-validators/objectvalidator"
	dsschema "github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/path"
	rschema "github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
)

// requiresTLSEnabled makes a configured tls block say whether TLS is on: the
// generated attribute is optional.
func requiresTLSEnabled() validator.Object {
	return objectvalidator.AlsoRequires(path.MatchRelative().AtName(attrEnabled))
}

func redisSchema() rschema.Schema {
	attributes := identityResourceAttributes("Redis instance name (`metadata.name`). Immutable. " +
		"Use at most 42 characters: the API of Cozystack v1.8.0 accepts up to 47, but its operator refuses a name " +
		"longer than 48 characters with the prefix `redis-`, and no instance appears.")
	attributes[attrSchedulingClass] = appSchedulingClassAttribute()

	maps.Copy(attributes, statusResourceAttributes())
	maps.Copy(attributes, waitBehaviorAttributes())

	return genRedisSchema(attributes)
}

func redisDataSourceSchema() dsschema.Schema {
	attributes := identityDataSourceAttributes("Redis instance name.")

	maps.Copy(attributes, statusDataSourceAttributes())

	return genRedisDataSourceSchema(attributes)
}
