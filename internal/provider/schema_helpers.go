package provider

import (
	"context"

	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	dsschema "github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	rschema "github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/booldefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringdefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

// Shared schema fragments reused by every resource/data source kind.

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

// updateWritesDescription is the one place the schema says which updates write,
// for every sentence elsewhere about what an update does.
const updateWritesDescription = "An update writes the object only when the plan changes an attribute other than " +
	"`wait_for_ready` and `wait_timeout`; an unknown value counts only if the configuration sets it or the last " +
	"apply of provider 1.8.0 or later did. What a description says an update writes, keeps, drops or checks applies to such an update. After " +
	"one of an application, the `Ready` condition is first awaited to change, for at most two minutes."

const workloadsWaitDescription = "Where the object has the condition `WorkloadsReady`, the wait also lasts " +
	"until that one is true, within the same `wait_timeout`; running out of it there is a warning, not an error. " +
	"`WorkloadsReady` is not waited for on a virtual machine whose `run_strategy` is not `Always`, nor on " +
	"OpenBAO, an initialised one included, because the pods of a new one are not ready until somebody runs " +
	"`bao operator init`. The wait does not guarantee that the workers of a tenant cluster have joined: the " +
	"condition of `cozystack_kubernetes` covers the control plane only, and that of a `cozystack_kubernetes_nodes` " +
	"pool counts the ready pods that run its virtual machines, not its nodes, against `min_replicas`, so with the " +
	"default `0` it waits for none; on Proxmox it counts nothing. An object scaled to zero replicas where Cozystack still expects at least one takes the " +
	"whole `wait_timeout` and warns; `wait_for_ready = false` skips the wait. A create that does not reach " +
	"`Ready` in time leaves the resource tainted, and the next apply replaces it unless " +
	"`tofu untaint <address>` or `terraform untaint <address>` clears the mark. "

// waitBehaviorAttributes returns the create/update wait knobs shared by every
// Kind that supports waiting.
func waitBehaviorAttributes() map[string]rschema.Attribute {
	return map[string]rschema.Attribute{
		"wait_for_ready": rschema.BoolAttribute{
			Optional: true,
			Computed: true,
			Default:  booldefault.StaticBool(false),
			MarkdownDescription: "Block on create/update until the `Ready` condition is true and any " +
				"server-generated outputs the resource exposes are readable. " + workloadsWaitDescription +
				updateWritesDescription,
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
// under the same condition: only when wait_for_ready asks for the wait, unless
// always is set.
type waitTimeoutValidator struct{ always bool }

func (v waitTimeoutValidator) Description(context.Context) string {
	if v.always {
		return "must be a positive Go duration"
	}

	return "must be a positive Go duration when wait_for_ready is true"
}

func (v waitTimeoutValidator) MarkdownDescription(ctx context.Context) string {
	return v.Description(ctx)
}

func (v waitTimeoutValidator) ValidateString(ctx context.Context, req validator.StringRequest, resp *validator.StringResponse) {
	var wait types.Bool

	resp.Diagnostics.Append(req.Config.GetAttribute(ctx, req.Path.ParentPath().AtName("wait_for_ready"), &wait)...)

	if resp.Diagnostics.HasError() {
		return
	}

	_, diags := waitDuration(v.always || wait.ValueBool(), req.ConfigValue)
	for _, d := range diags {
		resp.Diagnostics.Append(diag.WithPath(req.Path, d))
	}
}

// replacesStored reports whether the planned name, namespace or storage class
// replaces the stored object. The new object starts without its stored values,
// although Terraform first plans the replacement over them.
func replacesStored(ctx context.Context, config tfsdk.Config, state tfsdk.State, name, namespace, storageClass types.String, diags *diag.Diagnostics) bool {
	if state.Raw.IsNull() {
		return false
	}

	replaced := false

	for attribute, planned := range map[string]types.String{attrName: name, attrNamespace: namespace, attrStorageClass: storageClass} {
		var stored types.String

		diags.Append(state.GetAttribute(ctx, path.Root(attribute), &stored)...)

		// Unknown over a stored null when the configuration leaves it out.
		if planned.IsUnknown() {
			diags.Append(config.GetAttribute(ctx, path.Root(attribute), &planned)...)
		}

		replaced = replaced || !planned.Equal(stored)
	}

	return replaced
}
