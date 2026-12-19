package provider

import (
	"maps"
	"regexp"

	"github.com/hashicorp/terraform-plugin-framework-validators/mapvalidator"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	dsschema "github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	rschema "github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/booldefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/int64default"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/mapplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/objectdefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringdefault"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

// kafkaUserNamePattern is the user-name check of the chart's users.yaml; the
// API schema itself accepts any key.
var kafkaUserNamePattern = regexp.MustCompile(`^[a-z0-9]([-a-z0-9]*[a-z0-9])?$`)

func kafkaBrokerDefault(sizeDefault string) types.Object {
	return types.ObjectValueMust(kafkaBrokerObjectType(), map[string]attr.Value{
		"replicas":         types.Int64Value(3),
		"resources":        types.ObjectNull(resourcesObjectType()),
		"resources_preset": types.StringValue("c1.small"),
		"size":             types.StringValue(sizeDefault),
		"storage_class":    types.StringValue(""),
	})
}

func kafkaBrokerResourceAttribute(desc, sizeDefault string) rschema.SingleNestedAttribute {
	return rschema.SingleNestedAttribute{
		Optional: true, Computed: true,
		Default:             objectdefault.StaticValue(kafkaBrokerDefault(sizeDefault)),
		MarkdownDescription: desc,
		Attributes: map[string]rschema.Attribute{
			"replicas": rschema.Int64Attribute{
				Optional: true, Computed: true,
				Default:             int64default.StaticInt64(3),
				MarkdownDescription: "Number of replicas.",
			},
			"resources": rschema.SingleNestedAttribute{
				Optional: true, Computed: true,
				Default:             objectdefault.StaticValue(types.ObjectNull(resourcesObjectType())),
				MarkdownDescription: "Explicit CPU and memory configuration. When omitted, the preset is applied.",
				Attributes: map[string]rschema.Attribute{
					attrCPU:    rschema.StringAttribute{Optional: true, MarkdownDescription: "CPU available to each replica."},
					attrMemory: rschema.StringAttribute{Optional: true, MarkdownDescription: "Memory available to each replica."},
				},
			},
			"resources_preset": rschema.StringAttribute{
				Optional: true, Computed: true,
				Default:             stringdefault.StaticString("c1.small"),
				MarkdownDescription: "Default sizing preset used when `resources` is omitted.",
			},
			"size": rschema.StringAttribute{
				Optional: true, Computed: true,
				Default:             stringdefault.StaticString(sizeDefault),
				MarkdownDescription: "Persistent volume size (quantity, e.g. `10Gi`).",
			},
			attrStorageClass: storageClassAttribute(""),
		},
	}
}

func kafkaUsersResourceAttribute() rschema.MapNestedAttribute {
	return rschema.MapNestedAttribute{
		Optional: true, Computed: true,
		// No provider-side default: an update replaces the whole spec, so an
		// unset map must carry the users the instance already has.
		PlanModifiers: []planmodifier.Map{mapplanmodifier.UseNonNullStateForUnknown()},
		Validators: []validator.Map{mapvalidator.KeysAre(stringvalidator.RegexMatches(
			kafkaUserNamePattern,
			"must contain only lowercase letters, digits and \"-\", and start and end with a letter or a digit",
		))},
		MarkdownDescription: "SCRAM-SHA-512 users of the external listener, keyed by user name, each with an " +
			"empty object as its value (`users = { app = {} }`). A user name may contain only lowercase letters, " +
			"digits and `-`, and must start and end with a letter or a digit. Each user logs in as " +
			"`kafka-<name>.<user>`, where `<name>` is this instance's name; the Strimzi User Operator generates " +
			"its password into the Secret of that name (keys `password` and `sasl.jaas.config`), and it cannot " +
			"be set here. Every user can read and write every topic. Leaving the attribute unset keeps the " +
			"users the instance already has; set `users = {}` to remove them all.",
		NestedObject: rschema.NestedAttributeObject{Attributes: map[string]rschema.Attribute{}},
	}
}

func kafkaTopicsResourceAttribute() rschema.ListNestedAttribute {
	return rschema.ListNestedAttribute{
		Optional:            true,
		MarkdownDescription: "Topics to provision.",
		NestedObject: rschema.NestedAttributeObject{
			Attributes: map[string]rschema.Attribute{
				"name":       rschema.StringAttribute{Required: true, MarkdownDescription: "Topic name."},
				"partitions": rschema.Int64Attribute{Required: true, MarkdownDescription: "Number of partitions."},
				"replicas":   rschema.Int64Attribute{Required: true, MarkdownDescription: "Number of replicas."},
			},
		},
	}
}

func kafkaSchema() rschema.Schema {
	attributes := identityResourceAttributes("Kafka instance name (`metadata.name`). Immutable.")
	attributes[attrSchedulingClass] = appSchedulingClassAttribute()

	maps.Copy(attributes, map[string]rschema.Attribute{
		attrExternal: rschema.BoolAttribute{
			Optional: true, Computed: true,
			Default: booldefault.StaticBool(false),
			MarkdownDescription: "Enable external access from outside the cluster. The external listener on port " +
				"9094 accepts only the SCRAM-SHA-512 users declared in `users`.",
		},
		specTLS: tlsResourceAttribute(
			"TLS settings for the external listener on port 9094, written to the spec's `tls`. The internal " +
				"listener on 9093 is always TLS, and Strimzi manages the cluster PKI itself. Leaving the block out " +
				"keeps `tls` out of every request. Disabling TLS while `external` is true serves the external " +
				"listener in plaintext.",
		),
		"users":  kafkaUsersResourceAttribute(),
		"topics": kafkaTopicsResourceAttribute(),
		"kafka":  kafkaBrokerResourceAttribute("Kafka broker configuration.", "10Gi"),
	})
	maps.Copy(attributes, statusResourceAttributes())
	maps.Copy(attributes, waitBehaviorAttributes())

	return rschema.Schema{
		MarkdownDescription: "A Cozystack managed Kafka cluster, deployed inside a tenant namespace. " +
			"Per-topic opaque tuning is not managed.",
		Attributes: attributes,
	}
}

func kafkaBrokerDataSourceAttribute(desc string) dsschema.SingleNestedAttribute {
	return dsschema.SingleNestedAttribute{
		Computed:            true,
		MarkdownDescription: desc,
		Attributes: map[string]dsschema.Attribute{
			"replicas":         dsschema.Int64Attribute{Computed: true, MarkdownDescription: "Number of replicas."},
			"resources":        resourcesDataSourceAttribute(),
			"resources_preset": dsschema.StringAttribute{Computed: true, MarkdownDescription: "Sizing preset."},
			"size":             dsschema.StringAttribute{Computed: true, MarkdownDescription: "Persistent volume size."},
			"storage_class":    dsschema.StringAttribute{Computed: true, MarkdownDescription: "StorageClass used to store the data."},
		},
	}
}

func kafkaDataSourceSchema() dsschema.Schema {
	attributes := identityDataSourceAttributes("Kafka instance name.")
	attributes[attrSchedulingClass] = appSchedulingClassDataSourceAttribute()

	maps.Copy(attributes, map[string]dsschema.Attribute{
		attrExternal: dsschema.BoolAttribute{Computed: true, MarkdownDescription: "Whether external access is enabled."},
		specTLS:      tlsDataSourceAttribute("TLS configuration for the external listener."),
		"users": dsschema.MapNestedAttribute{
			Computed: true,
			MarkdownDescription: "SCRAM-SHA-512 users of the external listener, keyed by user name. Each user's " +
				"password is in the `kafka-<name>.<user>` Secret.",
			NestedObject: dsschema.NestedAttributeObject{Attributes: map[string]dsschema.Attribute{}},
		},
		"topics": dsschema.ListNestedAttribute{
			Computed:            true,
			MarkdownDescription: "Provisioned topics.",
			NestedObject: dsschema.NestedAttributeObject{
				Attributes: map[string]dsschema.Attribute{
					"name":       dsschema.StringAttribute{Computed: true, MarkdownDescription: "Topic name."},
					"partitions": dsschema.Int64Attribute{Computed: true, MarkdownDescription: "Number of partitions."},
					"replicas":   dsschema.Int64Attribute{Computed: true, MarkdownDescription: "Number of replicas."},
				},
			},
		},
		"kafka": kafkaBrokerDataSourceAttribute("Kafka broker configuration."),
	})
	maps.Copy(attributes, statusDataSourceAttributes())

	return dsschema.Schema{
		MarkdownDescription: "Read an existing Cozystack Kafka cluster by name and namespace.",
		Attributes:          attributes,
	}
}
