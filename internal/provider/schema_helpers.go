package provider

import (
	"context"

	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	dsschema "github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	rschema "github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/booldefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringdefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

// Shared schema fragments reused by every resource/data source kind.

// presetAttribute returns the optional/computed resources_preset attribute.
func presetAttribute(def string) rschema.StringAttribute {
	return rschema.StringAttribute{
		Optional:            true,
		Computed:            true,
		Default:             stringdefault.StaticString(def),
		MarkdownDescription: "Sizing preset applied when `resources` is omitted.",
	}
}

// storageClassAttribute returns the optional/computed storage_class attribute,
// defaulting to def.
//
// Changing a configured value replaces the object. Kubernetes fixes a volume's
// storage class when the volume is created and never migrates it afterwards,
// and the aggregated apiserver does not evaluate the immutability rule the
// upstream schema carries — it accepts the write, the stored spec changes, and
// the data stays on the original class. Planning a replacement is what keeps
// state and reality from parting ways silently.
//
// The modifier is the configured-only variant on purpose. Attribute defaults
// are applied to the planned value whenever the configuration is null, and that
// happens before plan modifiers run, so an instance imported without the
// attribute — or one whose attribute was just deleted from the configuration —
// would otherwise plan the default against the stored class and destroy a
// database nobody asked to move.
func storageClassAttribute(def string) rschema.StringAttribute {
	return rschema.StringAttribute{
		Optional:      true,
		Computed:      true,
		Default:       stringdefault.StaticString(def),
		PlanModifiers: []planmodifier.String{stringplanmodifier.RequiresReplaceIfConfigured()},
		MarkdownDescription: "StorageClass used to store the data. Changing a value set here replaces " +
			"the object, because an existing volume is never migrated to another class. Removing the " +
			"attribute from the configuration does not: the object keeps its volumes and the recorded " +
			"class reverts to the default.",
	}
}

// tlsResourceAttribute returns the optional tls block. It is deliberately not
// computed and carries no default: leaving it out keeps the spec key absent,
// which is what makes the chart fall back to inheriting `external`. The flag
// inside it is required, so a block written without one is rejected at plan
// time rather than expanding to a spec key that is not there.
func tlsResourceAttribute(description string) rschema.SingleNestedAttribute {
	return rschema.SingleNestedAttribute{
		Optional:            true,
		MarkdownDescription: description,
		Attributes: map[string]rschema.Attribute{
			attrEnabled: rschema.BoolAttribute{
				Required: true,
				MarkdownDescription: "Whether TLS is enabled. Leave the whole block out to inherit `external`; " +
					"set it to pin TLS on or off regardless of external access.",
			},
		},
	}
}

// tlsDataSourceAttribute returns the computed tls block.
func tlsDataSourceAttribute(description string) dsschema.SingleNestedAttribute {
	return dsschema.SingleNestedAttribute{
		Computed:            true,
		MarkdownDescription: description,
		Attributes: map[string]dsschema.Attribute{
			attrEnabled: dsschema.BoolAttribute{
				Computed:            true,
				MarkdownDescription: "Whether TLS is explicitly enabled or disabled. Null when the instance inherits `external`.",
			},
		},
	}
}

// backupResourceAttribute returns the backup block. Only the enabled and
// system-bucket flags are modelled; upstream superseded the per-release S3
// fields with the platform-managed default BackupClass, so they stay unmanaged
// and an omitted block writes no backup key unless state holds an opt-in.
//
// Unlike the tls block this one is also computed, because its upstream schema
// defaults both flags: the aggregated apiserver materialises schema defaults on
// every read, so an instance that never asked for backups still reads back as
// `backup: {useSystemBucket: false, enabled: false}`. Without Computed that
// value has nowhere to go when the practitioner omits the block, and every
// update ends in an inconsistent-result error. The tls block escapes this
// because its flag is a pointer with no default, so an untouched instance reads
// back as an empty block.
//
// Both flags are computed as well. For an optional block whose prior value
// sets a non-computed attribute, Terraform core proposes the configuration's
// null instead of the prior block, and a plan that leaves the block out would
// then never converge.
func backupResourceAttribute(description string) rschema.SingleNestedAttribute {
	return rschema.SingleNestedAttribute{
		Optional:            true,
		Computed:            true,
		PlanModifiers:       []planmodifier.Object{keepBackupOptIn{}},
		MarkdownDescription: description,
		Attributes: map[string]rschema.Attribute{
			attrUseSystemBucket: rschema.BoolAttribute{
				Optional: true, Computed: true,
				PlanModifiers: []planmodifier.Bool{keepStoredTrue{}},
				MarkdownDescription: "Value of `backup.useSystemBucket`: take bucket coordinates and credentials " +
					"from the platform-managed system bucket instead of per-release S3 settings.",
			},
			attrEnabled: rschema.BoolAttribute{
				Optional: true, Computed: true,
				PlanModifiers:       []planmodifier.Bool{keepStoredTrue{}},
				MarkdownDescription: "Value of `backup.enabled`, the chart's own backup switch.",
			},
		},
	}
}

// keepBackupOptIn plans the stored opt-ins when the configuration omits the
// backup block on a plan that changes something else, which plans the block
// unknown: each flag stored true is kept and every other flag stays unknown.
// The server reads both flags back as false on every instance that never set
// them, so a stored false is not carried over: it would write the platform
// default into the spec and pin it there. A plan with no change already holds
// the stored block and applies nothing, so a known plan is left alone.
type keepBackupOptIn struct{}

func (keepBackupOptIn) Description(context.Context) string {
	return "Keeps the backup flags stored as true when the configuration omits the block."
}

func (m keepBackupOptIn) MarkdownDescription(ctx context.Context) string {
	return m.Description(ctx)
}

func (keepBackupOptIn) PlanModifyObject(
	_ context.Context,
	req planmodifier.ObjectRequest,
	resp *planmodifier.ObjectResponse,
) {
	if !req.ConfigValue.IsNull() || !req.PlanValue.IsUnknown() {
		return
	}

	attributes := map[string]attr.Value{}
	kept := false

	for name := range backupObjectType() {
		attributes[name] = types.BoolUnknown()

		if on, ok := optionalBlockFlag(req.StateValue, name); ok && on {
			attributes[name] = types.BoolValue(true)
			kept = true
		}
	}

	if kept {
		resp.PlanValue = types.ObjectValueMust(backupObjectType(), attributes)
	}
}

// keepStoredTrue plans a stored true when the configuration leaves the flag out
// of a block it sets and the plan changes something else; a stored false stays
// unknown there to follow the platform default, for the reason keepBackupOptIn
// gives. A plan with no change keeps the stored value.
type keepStoredTrue struct{}

func (keepStoredTrue) Description(context.Context) string {
	return "Keeps a value stored as true when the configuration leaves it out."
}

func (m keepStoredTrue) MarkdownDescription(ctx context.Context) string {
	return m.Description(ctx)
}

func (keepStoredTrue) PlanModifyBool(_ context.Context, req planmodifier.BoolRequest, resp *planmodifier.BoolResponse) {
	if req.ConfigValue.IsNull() && req.PlanValue.IsUnknown() && req.StateValue.ValueBool() {
		resp.PlanValue = req.StateValue
	}
}

// backupDataSourceAttribute returns the computed backup block.
func backupDataSourceAttribute(description string) dsschema.SingleNestedAttribute {
	return dsschema.SingleNestedAttribute{
		Computed:            true,
		MarkdownDescription: description,
		Attributes: map[string]dsschema.Attribute{
			attrUseSystemBucket: dsschema.BoolAttribute{
				Computed:            true,
				MarkdownDescription: "Value of `backup.useSystemBucket`.",
			},
			attrEnabled: dsschema.BoolAttribute{
				Computed:            true,
				MarkdownDescription: "Value of `backup.enabled`.",
			},
		},
	}
}

// externalAttribute returns the optional/computed external attribute.
func externalAttribute() rschema.BoolAttribute {
	return rschema.BoolAttribute{
		Optional:            true,
		Computed:            true,
		Default:             booldefault.StaticBool(false),
		MarkdownDescription: "Enable external access from outside the cluster.",
	}
}

// appSchedulingClassAttribute returns the per-application scheduling_class
// attribute. It carries no default, so an unset class leaves the key out of the
// spec. An empty string would read back as null, so it is refused.
func appSchedulingClassAttribute() rschema.StringAttribute {
	return rschema.StringAttribute{
		Optional:   true,
		Validators: []validator.String{stringvalidator.LengthBetween(1, 63)},
		MarkdownDescription: "SchedulingClass (`cozystack_scheduling_class`) written to the application's " +
			"`schedulingClass`, for its pods to use in place of the tenant's class. An unset value is left out " +
			"of every request; without an installation default for it, the server's empty default reads back as " +
			"null. Cozystack decides which class the pods actually get and may reject or override this value.",
	}
}

func appSchedulingClassDataSourceAttribute() dsschema.StringAttribute {
	return dsschema.StringAttribute{
		Computed: true,
		MarkdownDescription: "The application's `schedulingClass`; null when it is empty. Cozystack decides " +
			"which class the pods actually get.",
	}
}

// identityResourceAttributes returns the id/name/namespace attributes common to
// every resource schema.
func identityResourceAttributes(nameDesc string) map[string]rschema.Attribute {
	return map[string]rschema.Attribute{
		attrID: rschema.StringAttribute{
			Computed:            true,
			MarkdownDescription: "Synthetic identifier in the form `namespace/name`.",
			PlanModifiers:       []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
		},
		attrName: rschema.StringAttribute{
			Required:            true,
			MarkdownDescription: nameDesc,
			PlanModifiers:       []planmodifier.String{stringplanmodifier.RequiresReplace()},
		},
		attrNamespace: rschema.StringAttribute{
			Required:            true,
			MarkdownDescription: "Tenant namespace the application is created in. Immutable.",
			PlanModifiers:       []planmodifier.String{stringplanmodifier.RequiresReplace()},
		},
	}
}

// clusterIdentityResourceAttributes returns the id/name attributes for a
// cluster-scoped resource (no namespace). The id is the object name.
func clusterIdentityResourceAttributes(nameDesc string) map[string]rschema.Attribute {
	return map[string]rschema.Attribute{
		attrID: rschema.StringAttribute{
			Computed:            true,
			MarkdownDescription: "Object name (cluster-scoped).",
			PlanModifiers:       []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
		},
		attrName: rschema.StringAttribute{
			Required:            true,
			MarkdownDescription: nameDesc,
			PlanModifiers:       []planmodifier.String{stringplanmodifier.RequiresReplace()},
		},
	}
}

// clusterIdentityDataSourceAttributes returns the id/name attributes for a
// cluster-scoped data source.
func clusterIdentityDataSourceAttributes(nameDesc string) map[string]dsschema.Attribute {
	return map[string]dsschema.Attribute{
		attrID:   dsschema.StringAttribute{Computed: true, MarkdownDescription: "Object name."},
		attrName: dsschema.StringAttribute{Required: true, MarkdownDescription: nameDesc},
	}
}

// statusResourceAttributes returns the computed ready/chart_version attributes.
func statusResourceAttributes() map[string]rschema.Attribute {
	return map[string]rschema.Attribute{
		attrReady: rschema.BoolAttribute{
			Computed:            true,
			MarkdownDescription: "Whether the application's `Ready` condition is true.",
		},
		attrUID: rschema.StringAttribute{
			Computed:            true,
			MarkdownDescription: "Server-assigned object UID (`metadata.uid`). Stable across updates; changes on recreate.",
		},
		attrChartVersion: rschema.StringAttribute{
			Computed:            true,
			MarkdownDescription: "Deployed chart version (`status.version`).",
		},
	}
}

// resourcesResourceAttribute returns the optional resources{cpu,memory} block.
func resourcesResourceAttribute() rschema.SingleNestedAttribute {
	return rschema.SingleNestedAttribute{
		Optional:            true,
		MarkdownDescription: "Explicit CPU and memory per replica; overrides `resources_preset` for any field set.",
		Attributes: map[string]rschema.Attribute{
			attrCPU: rschema.StringAttribute{
				Optional:            true,
				MarkdownDescription: "CPU available to each replica (quantity, e.g. `500m`).",
			},
			attrMemory: rschema.StringAttribute{
				Optional:            true,
				MarkdownDescription: "Memory available to each replica (quantity, e.g. `512Mi`).",
			},
		},
	}
}

// identityDataSourceAttributes returns the id/name/namespace attributes common
// to every data source schema.
func identityDataSourceAttributes(nameDesc string) map[string]dsschema.Attribute {
	return map[string]dsschema.Attribute{
		attrID:        dsschema.StringAttribute{Computed: true, MarkdownDescription: "Synthetic identifier `namespace/name`."},
		attrName:      dsschema.StringAttribute{Required: true, MarkdownDescription: nameDesc},
		attrNamespace: dsschema.StringAttribute{Required: true, MarkdownDescription: "Tenant namespace."},
	}
}

// statusDataSourceAttributes returns the computed ready/chart_version attributes.
func statusDataSourceAttributes() map[string]dsschema.Attribute {
	return map[string]dsschema.Attribute{
		attrReady:        dsschema.BoolAttribute{Computed: true, MarkdownDescription: "Whether the application's `Ready` condition is true."},
		attrUID:          dsschema.StringAttribute{Computed: true, MarkdownDescription: "Server-assigned object UID (`metadata.uid`)."},
		attrChartVersion: dsschema.StringAttribute{Computed: true, MarkdownDescription: "Deployed chart version."},
	}
}

// resourcesDataSourceAttribute returns the computed resources{cpu,memory} block.
func resourcesDataSourceAttribute() dsschema.SingleNestedAttribute {
	return dsschema.SingleNestedAttribute{
		Computed:            true,
		MarkdownDescription: "Explicit CPU and memory per replica, when set.",
		Attributes: map[string]dsschema.Attribute{
			attrCPU:    dsschema.StringAttribute{Computed: true, MarkdownDescription: "CPU available to each replica."},
			attrMemory: dsschema.StringAttribute{Computed: true, MarkdownDescription: "Memory available to each replica."},
		},
	}
}

// passwordUsersResourceAttribute returns a map of {password} users.
func passwordUsersResourceAttribute(description string) rschema.MapNestedAttribute {
	return rschema.MapNestedAttribute{
		Optional:            true,
		MarkdownDescription: description,
		NestedObject: rschema.NestedAttributeObject{
			Attributes: map[string]rschema.Attribute{
				"password": rschema.StringAttribute{
					Optional:      true,
					Computed:      true,
					Sensitive:     true,
					PlanModifiers: []planmodifier.String{stringplanmodifier.UseNonNullStateForUnknown()},
					MarkdownDescription: "Password for the user (autogenerated when omitted). Removing it " +
						"from the configuration keeps the password stored in the spec on an in-place update.",
				},
			},
		},
	}
}

func passwordUsersDataSourceAttribute(description string) dsschema.MapNestedAttribute {
	return dsschema.MapNestedAttribute{
		Computed:            true,
		MarkdownDescription: description,
		NestedObject: dsschema.NestedAttributeObject{
			Attributes: map[string]dsschema.Attribute{
				"password": dsschema.StringAttribute{Computed: true, Sensitive: true, MarkdownDescription: "User password."},
			},
		},
	}
}

// rolesMapResourceAttribute returns a map of {roles{admin,readonly}} entries,
// shared by database and vhost configuration.
func rolesMapResourceAttribute(description string) rschema.MapNestedAttribute {
	return rschema.MapNestedAttribute{
		Optional:            true,
		MarkdownDescription: description,
		NestedObject: rschema.NestedAttributeObject{
			Attributes: map[string]rschema.Attribute{
				"roles": rschema.SingleNestedAttribute{
					Optional:            true,
					MarkdownDescription: "User roles for this entry.",
					Attributes: map[string]rschema.Attribute{
						"admin":    rschema.ListAttribute{Optional: true, ElementType: types.StringType, MarkdownDescription: "Users with admin privileges."},
						"readonly": rschema.ListAttribute{Optional: true, ElementType: types.StringType, MarkdownDescription: "Users with read-only privileges."},
					},
				},
			},
		},
	}
}

func rolesMapDataSourceAttribute(description string) dsschema.MapNestedAttribute {
	return dsschema.MapNestedAttribute{
		Computed:            true,
		MarkdownDescription: description,
		NestedObject: dsschema.NestedAttributeObject{
			Attributes: map[string]dsschema.Attribute{
				"roles": dsschema.SingleNestedAttribute{
					Computed:            true,
					MarkdownDescription: "User roles for this entry.",
					Attributes: map[string]dsschema.Attribute{
						"admin":    dsschema.ListAttribute{Computed: true, ElementType: types.StringType, MarkdownDescription: "Users with admin privileges."},
						"readonly": dsschema.ListAttribute{Computed: true, ElementType: types.StringType, MarkdownDescription: "Users with read-only privileges."},
					},
				},
			},
		},
	}
}

// waitBehaviorAttributes returns the create/update wait knobs shared by every
// Kind that supports waiting.
func waitBehaviorAttributes() map[string]rschema.Attribute {
	return map[string]rschema.Attribute{
		"wait_for_ready": rschema.BoolAttribute{
			Optional: true,
			Computed: true,
			Default:  booldefault.StaticBool(false),
			MarkdownDescription: "Block on create/update until the `Ready` condition is true and any " +
				"server-generated outputs the resource exposes are readable.",
		},
		"wait_timeout": rschema.StringAttribute{
			Optional: true,
			Computed: true,
			Default:  stringdefault.StaticString("10m"),
			MarkdownDescription: "Maximum time to wait when `wait_for_ready` is set (positive Go duration, e.g. `10m`). " +
				"Readiness and outputs share this budget; outputs that never appear leave a warning and their " +
				"attributes stay null until the next refresh.",
			Validators: []validator.String{waitTimeoutValidator{}},
		},
	}
}

// waitTimeoutValidator applies the apply-time wait_timeout rules at plan time,
// under the same condition: only when wait_for_ready asks for the wait.
type waitTimeoutValidator struct{}

func (waitTimeoutValidator) Description(context.Context) string {
	return "must be a positive Go duration when wait_for_ready is true"
}

func (v waitTimeoutValidator) MarkdownDescription(ctx context.Context) string {
	return v.Description(ctx)
}

func (waitTimeoutValidator) ValidateString(ctx context.Context, req validator.StringRequest, resp *validator.StringResponse) {
	var wait types.Bool

	resp.Diagnostics.Append(req.Config.GetAttribute(ctx, req.Path.ParentPath().AtName("wait_for_ready"), &wait)...)

	if resp.Diagnostics.HasError() {
		return
	}

	_, diags := waitDuration(wait.ValueBool(), req.ConfigValue)
	for _, d := range diags {
		resp.Diagnostics.Append(diag.WithPath(req.Path, d))
	}
}
