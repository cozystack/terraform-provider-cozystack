package provider

import (
	"maps"
	"regexp"

	"github.com/hashicorp/terraform-plugin-framework-validators/mapvalidator"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	dsschema "github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	rschema "github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
)

// kafkaUserNamePattern is the user-name check of the chart's users.yaml; the
// API schema itself accepts any key.
var kafkaUserNamePattern = regexp.MustCompile(`^[a-z0-9]([-a-z0-9]*[a-z0-9])?$`)

func kafkaUserNames() validator.Map {
	return mapvalidator.KeysAre(stringvalidator.RegexMatches(
		kafkaUserNamePattern,
		"must contain only lowercase letters, digits and \"-\", and start and end with a letter or a digit",
	))
}

func kafkaSchema() rschema.Schema {
	attributes := identityResourceAttributes("Kafka instance name (`metadata.name`). Immutable.")
	attributes[attrSchedulingClass] = appSchedulingClassAttribute()

	maps.Copy(attributes, statusResourceAttributes())
	maps.Copy(attributes, waitBehaviorAttributes())

	return genKafkaSchema(attributes)
}

func kafkaDataSourceSchema() dsschema.Schema {
	attributes := identityDataSourceAttributes("Kafka instance name.")

	maps.Copy(attributes, statusDataSourceAttributes())

	return genKafkaDataSourceSchema(attributes)
}
