package provider

import (
	"maps"

	"github.com/hashicorp/terraform-plugin-framework-jsontypes/jsontypes"
	"github.com/hashicorp/terraform-plugin-framework-validators/boolvalidator"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	dsschema "github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/path"
	rschema "github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/int64default"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringdefault"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
)

// rabbitmqTLSResourceAttribute is not computed: the server reads an untouched
// instance back as an empty block, which flattens to null. A block with neither
// flag would do the same against a non-null configuration, so it is refused.
func rabbitmqTLSResourceAttribute() rschema.SingleNestedAttribute {
	return rschema.SingleNestedAttribute{
		Optional: true,
		MarkdownDescription: "TLS settings, written to the spec's `tls`. A flag left unset is left out of the " +
			"spec; neither follows `external`.",
		Attributes: map[string]rschema.Attribute{
			attrEnabled: rschema.BoolAttribute{
				Optional: true,
				Validators: []validator.Bool{boolvalidator.AtLeastOneOf(
					path.MatchRelative().AtParent().AtName(attrDisableNonTLSListeners))},
				MarkdownDescription: "Written to `tls.enabled`: serve AMQPS (5671) and management HTTPS (15671). The " +
					"plaintext listeners stay open unless `disable_non_tls_listeners` is set as well. Turning it on " +
					"moves the `port` key of the `rabbitmq-<name>-default-user` Secret from 5672 to 5671, and the " +
					"metrics port from 15692 to 15691.",
			},
			attrDisableNonTLSListeners: rschema.BoolAttribute{
				Optional: true,
				MarkdownDescription: "Written to `tls.disableNonTLSListeners`: close the plaintext AMQP (5672) and " +
					"management (15672) listeners, for in-cluster clients too. The chart refuses it unless " +
					"`enabled` is `true`, and together with `users` or `vhosts`.",
			},
		},
	}
}

func rabbitmqSchema() rschema.Schema {
	attributes := identityResourceAttributes("RabbitMQ instance name (`metadata.name`). Immutable.")
	attributes[attrSchedulingClass] = appSchedulingClassAttribute()

	maps.Copy(attributes, map[string]rschema.Attribute{
		attrReplicas: rschema.Int64Attribute{
			Optional: true, Computed: true,
			Default:             int64default.StaticInt64(3),
			MarkdownDescription: "Number of RabbitMQ replicas.",
		},
		attrResources:       resourcesResourceAttribute(),
		attrResourcesPreset: presetAttribute("s1.nano"),
		attrSize: rschema.StringAttribute{
			Optional: true, Computed: true,
			Default:             stringdefault.StaticString("10Gi"),
			MarkdownDescription: "Persistent volume size (quantity, e.g. `10Gi`).",
		},
		attrStorageClass: storageClassAttribute(""),
		attrExternal:     externalAttribute(),
		attrVersion: rschema.StringAttribute{
			Optional: true, Computed: true,
			Default:             stringdefault.StaticString("v4.2"),
			Validators:          []validator.String{stringvalidator.OneOf("v4.2", "v4.1", "v4.0", "v3.13")},
			MarkdownDescription: "RabbitMQ major version (`v4.2`, `v4.1`, `v4.0`, `v3.13`).",
		},
		"users":  passwordUsersResourceAttribute("RabbitMQ users keyed by user name."),
		"vhosts": rolesMapResourceAttribute("Virtual hosts keyed by name, each with admin/readonly user roles."),
		specTLS:  rabbitmqTLSResourceAttribute(),
		specAffinity: rschema.StringAttribute{
			Optional: true, Computed: true,
			CustomType: jsontypes.NormalizedType{},
			MarkdownDescription: "Pod affinity for the RabbitMQ pods, a Kubernetes `Affinity` object as JSON (for " +
				"example `jsonencode({ podAntiAffinity = { ... } })`), written to the spec's `affinity`; the API " +
				"default is `{}`. Unset, the key is left out of every request and the value the server applies is " +
				"read back. Removing a configured value plans no change: the spec keeps it until an update made " +
				"for another reason puts it back on the default.",
		},
	})
	maps.Copy(attributes, statusResourceAttributes())
	maps.Copy(attributes, waitBehaviorAttributes())

	return rschema.Schema{
		MarkdownDescription: "A Cozystack managed RabbitMQ instance, deployed inside a tenant namespace.",
		Attributes:          attributes,
	}
}

func rabbitmqDataSourceSchema() dsschema.Schema {
	attributes := identityDataSourceAttributes("RabbitMQ instance name.")
	attributes[attrSchedulingClass] = appSchedulingClassDataSourceAttribute()

	maps.Copy(attributes, map[string]dsschema.Attribute{
		attrReplicas:        dsschema.Int64Attribute{Computed: true, MarkdownDescription: "Number of replicas."},
		attrResources:       resourcesDataSourceAttribute(),
		attrResourcesPreset: dsschema.StringAttribute{Computed: true, MarkdownDescription: "Sizing preset."},
		attrSize:            dsschema.StringAttribute{Computed: true, MarkdownDescription: "Persistent volume size."},
		attrStorageClass:    dsschema.StringAttribute{Computed: true, MarkdownDescription: "StorageClass used to store the data."},
		attrExternal:        dsschema.BoolAttribute{Computed: true, MarkdownDescription: "Whether external access is enabled."},
		attrVersion:         dsschema.StringAttribute{Computed: true, MarkdownDescription: "RabbitMQ major version."},
		"users":             passwordUsersDataSourceAttribute("RabbitMQ users keyed by user name."),
		"vhosts":            rolesMapDataSourceAttribute("Virtual hosts keyed by name."),
		specAffinity: dsschema.StringAttribute{
			Computed: true, CustomType: jsontypes.NormalizedType{},
			MarkdownDescription: "Pod affinity for the RabbitMQ pods, as JSON.",
		},
		specTLS: dsschema.SingleNestedAttribute{
			Computed:            true,
			MarkdownDescription: "TLS settings. Null when neither flag is set.",
			Attributes: map[string]dsschema.Attribute{
				attrEnabled: dsschema.BoolAttribute{Computed: true, MarkdownDescription: "Whether AMQPS and management HTTPS are served."},
				attrDisableNonTLSListeners: dsschema.BoolAttribute{
					Computed: true, MarkdownDescription: "Whether the plaintext AMQP and management listeners are closed.",
				},
			},
		},
	})
	maps.Copy(attributes, statusDataSourceAttributes())

	return dsschema.Schema{
		MarkdownDescription: "Read an existing Cozystack RabbitMQ instance by name and namespace.",
		Attributes:          attributes,
	}
}
