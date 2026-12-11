package provider

import (
	"context"
	"maps"
	"regexp"

	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	dsschema "github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	rschema "github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/booldefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/int64default"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringdefault"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

func openbaoSchema() rschema.Schema {
	attributes := identityResourceAttributes("OpenBAO instance name (`metadata.name`). Immutable.")
	attributes[attrSchedulingClass] = appSchedulingClassAttribute()

	maps.Copy(attributes, map[string]rschema.Attribute{
		attrReplicas: rschema.Int64Attribute{
			Optional:            true,
			Computed:            true,
			Default:             int64default.StaticInt64(1),
			MarkdownDescription: "Number of OpenBAO replicas.",
		},
		attrSize: rschema.StringAttribute{
			Optional:            true,
			Computed:            true,
			Default:             stringdefault.StaticString("10Gi"),
			MarkdownDescription: "Persistent volume size (quantity, e.g. `10Gi`).",
		},
		attrStorageClass: storageClassAttribute(""),
		attrExternal: rschema.BoolAttribute{
			Optional:            true,
			Computed:            true,
			Default:             booldefault.StaticBool(false),
			MarkdownDescription: "Enable external access from outside the cluster.",
		},
		"ui": rschema.BoolAttribute{
			Optional:            true,
			Computed:            true,
			Default:             booldefault.StaticBool(true),
			MarkdownDescription: "Enable the OpenBAO web UI.",
		},
		attrResourcesPreset: rschema.StringAttribute{
			Optional:            true,
			Computed:            true,
			Default:             stringdefault.StaticString("t1.small"),
			MarkdownDescription: "Sizing preset applied when `resources` is omitted (e.g. `t1.small`).",
		},
		attrResources: resourcesResourceAttribute(),
		"seal":        openbaoSealResourceAttribute(),
	})
	maps.Copy(attributes, statusResourceAttributes())
	maps.Copy(attributes, waitBehaviorAttributes())

	return rschema.Schema{
		MarkdownDescription: "A Cozystack managed OpenBAO (Vault-compatible) instance, deployed inside a tenant namespace.",
		Attributes:          attributes,
	}
}

func openbaoDataSourceSchema() dsschema.Schema {
	attributes := identityDataSourceAttributes("OpenBAO instance name.")
	attributes[attrSchedulingClass] = appSchedulingClassDataSourceAttribute()

	maps.Copy(attributes, map[string]dsschema.Attribute{
		attrReplicas:        dsschema.Int64Attribute{Computed: true, MarkdownDescription: "Number of replicas."},
		attrSize:            dsschema.StringAttribute{Computed: true, MarkdownDescription: "Persistent volume size."},
		attrStorageClass:    dsschema.StringAttribute{Computed: true, MarkdownDescription: "StorageClass used to store the data."},
		attrExternal:        dsschema.BoolAttribute{Computed: true, MarkdownDescription: "Whether external access is enabled."},
		"ui":                dsschema.BoolAttribute{Computed: true, MarkdownDescription: "Whether the web UI is enabled."},
		attrResourcesPreset: dsschema.StringAttribute{Computed: true, MarkdownDescription: "Sizing preset."},
		attrResources:       resourcesDataSourceAttribute(),
		"seal": dsschema.SingleNestedAttribute{
			Computed: true, MarkdownDescription: "Seal configuration (`seal`).",
			Attributes: map[string]dsschema.Attribute{
				"type":                 dsschema.StringAttribute{Computed: true, MarkdownDescription: "Seal type."},
				"secret_name":          dsschema.StringAttribute{Computed: true, MarkdownDescription: "Secret holding the current key."},
				"key_id":               dsschema.StringAttribute{Computed: true, MarkdownDescription: "Identifier of the current key."},
				"previous_secret_name": dsschema.StringAttribute{Computed: true, MarkdownDescription: "Secret holding the previous key."},
				"previous_key_id":      dsschema.StringAttribute{Computed: true, MarkdownDescription: "Identifier of the previous key."},
				"allow_migration":      dsschema.BoolAttribute{Computed: true, MarkdownDescription: "Whether a seal migration is acknowledged."},
			},
		},
	})
	maps.Copy(attributes, statusDataSourceAttributes())

	return dsschema.Schema{
		MarkdownDescription: "Read an existing Cozystack OpenBAO instance by name and namespace.",
		Attributes:          attributes,
	}
}

// The API's name constraints for the seal Secrets and key identifiers.
var (
	openbaoSealSecretName = regexp.MustCompile(`^([a-z0-9]([-a-z0-9]*[a-z0-9])?)?$`)
	openbaoSealKeyID      = regexp.MustCompile(`^([a-z0-9]([-a-z0-9._]*[a-z0-9])?)?$`)
)

func openbaoSealResourceAttribute() rschema.SingleNestedAttribute {
	secretName := []validator.String{
		stringvalidator.LengthAtMost(52),
		stringvalidator.RegexMatches(openbaoSealSecretName, "must be lowercase alphanumerics and hyphens, "+
			"starting and ending with an alphanumeric"),
	}
	keyID := []validator.String{
		stringvalidator.RegexMatches(openbaoSealKeyID, "must be lowercase alphanumerics, `-`, `.` and `_`, "+
			"starting and ending with an alphanumeric"),
	}

	return rschema.SingleNestedAttribute{
		Optional: true, Computed: true,
		PlanModifiers:       []planmodifier.Object{openbaoSealKeepsTheKeyInUse{}},
		MarkdownDescription: "Seal configuration, written to `seal`.",
		Attributes: map[string]rschema.Attribute{
			"type": rschema.StringAttribute{
				Optional: true, Computed: true,
				Validators: []validator.String{stringvalidator.OneOf("shamir", "static")},
				MarkdownDescription: "Seal type, written to `seal.type`: `shamir` or `static`. Changing it on an " +
					"existing instance fails the chart render unless `allow_migration` is `true`, and a change from " +
					"`static` to `shamir` fails it either way. " + openbaoSealKeptDescription(),
			},
			"secret_name": rschema.StringAttribute{
				Optional: true, Computed: true, Validators: secretName,
				MarkdownDescription: "Name of an existing Secret in the tenant namespace whose `key` entry holds the " +
					"current key, written to `seal.secretName`. Required when `type` is `static`. " +
					openbaoSealKeptDescription(),
			},
			"key_id": rschema.StringAttribute{
				Optional: true, Computed: true, Validators: keyID,
				MarkdownDescription: "Identifier of the current key, written to `seal.keyId`. Required when `type` " +
					"is `static`. " + openbaoSealKeptDescription(),
			},
			"previous_secret_name": rschema.StringAttribute{
				Optional: true, Computed: true, Validators: secretName,
				MarkdownDescription: "Name of the Secret holding the previous key during a key rotation, written to " +
					"`seal.previousSecretName`. Requires `previous_key_id` and a `static` seal. " +
					openbaoSealKeptDescription() + " To remove it, set `\"\"`.",
			},
			"previous_key_id": rschema.StringAttribute{
				Optional: true, Computed: true, Validators: keyID,
				MarkdownDescription: "Identifier of the previous key, written to `seal.previousKeyId`. Requires " +
					"`previous_secret_name`. " + openbaoSealKeptDescription() + " To remove it, set `\"\"`.",
			},
			"allow_migration": rschema.BoolAttribute{
				Optional: true, Computed: true,
				MarkdownDescription: "Written to `seal.allowMigration`: allows a change of `type` from `shamir` to " +
					"`static` on an existing instance, which the chart otherwise refuses. " +
					openbaoSealDefaultDescription("`false`", "false"),
			},
		},
	}
}

func openbaoSealKeptDescription() string {
	return "Unset on create, the field is left out of the spec and the value the server applies is read back. " +
		"Once the instance exists, leaving it out of the configuration keeps the stored value."
}

func openbaoSealDefaultDescription(apiDefault, literal string) string {
	return "Unset, the field is left out of every request and the value the server applies is read back. " +
		"Removing a configured value plans no change: the spec keeps it until an update made for another " +
		"reason puts it back on the default, " + apiDefault + ". To go back to the default now, set `" + literal + "`."
}

// openbaoSealKeepsTheKeyInUse plans every seal field but allow_migration from
// state whenever an existing instance's configuration leaves it out: for a
// static seal, the API defaults describe a seal the chart refuses to render,
// and dropping the previous key during a rotation leaves data the instance
// cannot unseal. A configured value that is not known yet stays unknown.
// Nested plan modifiers cannot do this, because the framework skips them while
// the block itself is unknown.
type openbaoSealKeepsTheKeyInUse struct{}

func (openbaoSealKeepsTheKeyInUse) Description(context.Context) string {
	return "Keeps the stored seal type, Secrets and key identifiers when the configuration leaves them out."
}

func (m openbaoSealKeepsTheKeyInUse) MarkdownDescription(ctx context.Context) string {
	return m.Description(ctx)
}

func (openbaoSealKeepsTheKeyInUse) PlanModifyObject(
	_ context.Context,
	req planmodifier.ObjectRequest,
	resp *planmodifier.ObjectResponse,
) {
	if req.StateValue.IsNull() || req.StateValue.IsUnknown() || req.ConfigValue.IsUnknown() ||
		resp.PlanValue.IsNull() {
		return
	}

	fields := map[string]attr.Value{"allow_migration": types.BoolUnknown()}
	for name := range openbaoSealStringFields() {
		fields[name] = types.StringUnknown()
	}

	maps.Copy(fields, resp.PlanValue.Attributes())

	stored, configured := req.StateValue.Attributes(), req.ConfigValue.Attributes()

	for name := range openbaoSealStringFields() {
		if value, ok := configured[name]; ok && value.IsUnknown() {
			continue
		}

		if fields[name].IsUnknown() && !stored[name].IsNull() {
			fields[name] = stored[name]
		}
	}

	resp.PlanValue = types.ObjectValueMust(openbaoSealObjectType(), fields)
}
