package provider

import (
	"context"
	"maps"

	dsschema "github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/booldefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/boolplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringdefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

// bucketCredentialsResourceAttribute is the computed, sensitive per-user S3
// credentials map surfaced from each user's BucketInfo Secret.
func bucketCredentialsResourceAttribute() schema.MapNestedAttribute {
	return schema.MapNestedAttribute{
		Computed:  true,
		Sensitive: true,
		MarkdownDescription: "S3 credentials per user (from the `bucket-<name>-<user>` Secret). " +
			"Populated once the bucket claim is bound.",
		NestedObject: schema.NestedAttributeObject{
			Attributes: map[string]schema.Attribute{
				"bucket_name": schema.StringAttribute{Computed: true, MarkdownDescription: "Backing bucket name."},
				"endpoint":    schema.StringAttribute{Computed: true, MarkdownDescription: "S3 endpoint URL."},
				"region":      schema.StringAttribute{Computed: true, MarkdownDescription: "S3 region."},
				"access_key":  schema.StringAttribute{Computed: true, MarkdownDescription: "S3 access key ID."},
				"secret_key":  schema.StringAttribute{Computed: true, MarkdownDescription: "S3 secret access key."},
			},
		},
	}
}

func bucketUsersResourceAttribute() schema.MapNestedAttribute {
	return schema.MapNestedAttribute{
		Optional:            true,
		MarkdownDescription: "Bucket users keyed by user name.",
		NestedObject: schema.NestedAttributeObject{
			Attributes: map[string]schema.Attribute{
				"readonly": schema.BoolAttribute{
					Optional:      true,
					Computed:      true,
					Default:       booldefault.StaticBool(false),
					PlanModifiers: []planmodifier.Bool{creationOnlyChangeWarning{key: "readonly", grant: true}},
					MarkdownDescription: "Whether the user has read-only access, written to `readonly`. The API grants a user's " +
						"access once; a change on an existing user is written to the spec with a plan-time warning. " +
						bucketUserGrantedOnceDescription,
				},
			},
		},
	}
}

func bucketToggleAttributes() map[string]schema.Attribute {
	return map[string]schema.Attribute{
		"public_read": schema.BoolAttribute{
			Optional: true,
			Computed: true,
			// A provider default on purpose: following the stored value would keep
			// the objects readable without credentials after public_read = true is
			// removed.
			Default: booldefault.StaticBool(false),
			MarkdownDescription: "Whether to serve the bucket's objects to anyone without credentials, written to " +
				"`publicRead`. The chart refuses to render `true` while `users` has an entry named `public-read`. " +
				"Defaults to `false`, so removing the attribute from the configuration plans `false`.",
		},
		"locking_default_retention": schema.BoolAttribute{
			Optional: true,
			Computed: true,
			// Read only at creation, so there is no default left to follow once
			// the bucket exists: the stored value is written back instead of
			// letting an unrelated update put the spec on the default.
			PlanModifiers: []planmodifier.Bool{
				boolplanmodifier.UseNonNullStateForUnknown(),
				creationOnlyChangeWarning{key: "lockingDefaultRetention"},
			},
			MarkdownDescription: "With `locking = true`, whether to provision the bucket from the `-lock` BucketClass " +
				"rather than from `-lock-noretention`, written to `lockingDefaultRetention`. The API documents it as " +
				"read at creation only, so a change on an existing bucket is written to the spec with a plan-time " +
				"warning. " + bucketProvisionedOnceDescription + " Unset, the key is left out on create and the value the server applies is read back; while " +
				"it stays unset, every later in-place update writes the value last read.",
		},
	}
}

// creationOnlyChangeWarning warns when an in-place update changes a value the
// API applies only once: the class a bucket claim is provisioned from, or the
// access class of a user's grant. COSI copies the class parameters when it
// creates the Bucket object for a claim, before the backend bucket is ready,
// and returns early for an access already granted, so the changed class name
// moves neither.
type creationOnlyChangeWarning struct {
	key string
	// grant selects the wording for a user's readonly flag, which the API
	// applies when it grants the access.
	grant bool
}

func (m creationOnlyChangeWarning) Description(context.Context) string {
	return "Warns when an existing bucket's " + m.key + " changes."
}

func (m creationOnlyChangeWarning) MarkdownDescription(ctx context.Context) string {
	return m.Description(ctx)
}

func (m creationOnlyChangeWarning) PlanModifyBool(
	ctx context.Context,
	req planmodifier.BoolRequest,
	resp *planmodifier.BoolResponse,
) {
	if req.StateValue.IsNull() || req.PlanValue.IsUnknown() || req.PlanValue.Equal(req.StateValue) {
		return
	}

	m.warn(ctx, req.Path, req.Plan, req.State, &resp.Diagnostics)
}

func (m creationOnlyChangeWarning) PlanModifyString(
	ctx context.Context,
	req planmodifier.StringRequest,
	resp *planmodifier.StringResponse,
) {
	if req.StateValue.IsNull() || req.PlanValue.IsUnknown() || req.PlanValue.Equal(req.StateValue) {
		return
	}

	m.warn(ctx, req.Path, req.Plan, req.State, &resp.Diagnostics)
}

func (m creationOnlyChangeWarning) warn(
	ctx context.Context,
	attrPath path.Path,
	plan tfsdk.Plan,
	state tfsdk.State,
	diags *diag.Diagnostics,
) {
	// A new name or namespace replaces the bucket, and the replacement is
	// created with the planned value.
	for _, name := range []string{attrName, attrNamespace} {
		var planned, stored types.String

		diags.Append(plan.GetAttribute(ctx, path.Root(name), &planned)...)
		diags.Append(state.GetAttribute(ctx, path.Root(name), &stored)...)

		if !planned.Equal(stored) {
			return
		}
	}

	if m.grant {
		diags.AddAttributeWarning(attrPath,
			"readonly is read only when a user's access is granted",
			"The new value is written to the bucket's spec, but the API grants a user's access once, "+
				"so an in-place update does not change access that is already granted. "+bucketUserGrantedOnceDescription)

		return
	}

	diags.AddAttributeWarning(attrPath,
		m.key+" is read only at bucket creation",
		"The new value is written to the bucket's spec, but the API provisions a bucket from its claim only once, "+
			"so an in-place update does not change a bucket whose provisioning has started. "+bucketProvisionedOnceDescription)
}

// bucketSchema returns the cozystack_bucket resource schema.
func bucketSchema() schema.Schema {
	attributes := map[string]schema.Attribute{
		attrID: schema.StringAttribute{
			Computed:            true,
			MarkdownDescription: "Synthetic identifier in the form `namespace/name`.",
			PlanModifiers:       []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
		},
		attrName: schema.StringAttribute{
			Required:            true,
			MarkdownDescription: "Bucket name (`metadata.name`). Immutable.",
			PlanModifiers:       []planmodifier.String{stringplanmodifier.RequiresReplace()},
		},
		attrNamespace: schema.StringAttribute{
			Required:            true,
			MarkdownDescription: "Tenant namespace the bucket is created in. Immutable.",
			PlanModifiers:       []planmodifier.String{stringplanmodifier.RequiresReplace()},
		},
		"locking": schema.BoolAttribute{
			Optional:      true,
			Computed:      true,
			Default:       booldefault.StaticBool(false),
			PlanModifiers: []planmodifier.Bool{creationOnlyChangeWarning{key: "locking"}},
			MarkdownDescription: "Provision the bucket with object lock enabled, written to `locking`. The API reads it " +
				"when it provisions the bucket; a change on an existing bucket is written to the spec with a plan-time " +
				"warning. " + bucketProvisionedOnceDescription,
		},
		"storage_pool": schema.StringAttribute{
			Optional:      true,
			Computed:      true,
			Default:       stringdefault.StaticString(""),
			PlanModifiers: []planmodifier.String{creationOnlyChangeWarning{key: "storagePool"}},
			MarkdownDescription: "Selects a specific BucketClass by storage pool name, written to `storagePool`. The API " +
				"reads it when it provisions the bucket; a change on an existing bucket is written to the spec with a " +
				"plan-time warning. " +
				bucketProvisionedOnceDescription,
		},
		attrSchedulingClass: appSchedulingClassAttribute(),
		"users":             bucketUsersResourceAttribute(),
		"credentials":       bucketCredentialsResourceAttribute(),
		attrReady: schema.BoolAttribute{
			Computed:            true,
			MarkdownDescription: "Whether the bucket's `Ready` condition is true.",
		},
		attrUID: schema.StringAttribute{Computed: true, MarkdownDescription: "Server-assigned object UID (`metadata.uid`)."},
		attrChartVersion: schema.StringAttribute{
			Computed:            true,
			MarkdownDescription: "Deployed chart version (`status.version`).",
		},
	}

	maps.Copy(attributes, bucketToggleAttributes())
	maps.Copy(attributes, waitBehaviorAttributes())

	return genBucketSchema(attributes)
}

// After an in-place update, the read-back follows the spec, not the provisioned bucket
// or access, so later plans show no difference.
const (
	bucketProvisionedOnceDescription = "After an in-place update of a bucket whose provisioning has started, " +
		"state and the data source report the new value while the bucket keeps the old one; only a new bucket, for " +
		"example from `-replace`, gets it, and a new bucket starts empty."
	bucketUserGrantedOnceDescription = "After an in-place update of a user whose access is already granted, state " +
		"and the data source report the new value while the user keeps the old access; removing the user and adding it back in a later apply, or renaming " +
		"it, grants the access anew with new credentials."
)

func bucketDataSourceSchema() dsschema.Schema {
	return genBucketDataSourceSchema(map[string]dsschema.Attribute{
		attrID:        dsschema.StringAttribute{Computed: true, MarkdownDescription: "Synthetic identifier `namespace/name`."},
		attrName:      dsschema.StringAttribute{Required: true, MarkdownDescription: "Bucket name."},
		attrNamespace: dsschema.StringAttribute{Required: true, MarkdownDescription: "Tenant namespace."},

		"credentials": dsschema.MapNestedAttribute{
			Computed:            true,
			Sensitive:           true,
			MarkdownDescription: "S3 credentials per user.",
			NestedObject: dsschema.NestedAttributeObject{
				Attributes: map[string]dsschema.Attribute{
					"bucket_name": dsschema.StringAttribute{Computed: true, MarkdownDescription: "Backing bucket name."},
					"endpoint":    dsschema.StringAttribute{Computed: true, MarkdownDescription: "S3 endpoint URL."},
					"region":      dsschema.StringAttribute{Computed: true, MarkdownDescription: "S3 region."},
					"access_key":  dsschema.StringAttribute{Computed: true, MarkdownDescription: "S3 access key ID."},
					"secret_key":  dsschema.StringAttribute{Computed: true, MarkdownDescription: "S3 secret access key."},
				},
			},
		},
		attrReady:        dsschema.BoolAttribute{Computed: true, MarkdownDescription: "Whether the bucket's `Ready` condition is true."},
		attrUID:          dsschema.StringAttribute{Computed: true, MarkdownDescription: "Server-assigned object UID (`metadata.uid`)."},
		attrChartVersion: dsschema.StringAttribute{Computed: true, MarkdownDescription: "Deployed chart version."},
	})
}
