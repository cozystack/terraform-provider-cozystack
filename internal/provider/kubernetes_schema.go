package provider

import (
	"context"
	"maps"

	"github.com/hashicorp/terraform-plugin-framework-jsontypes/jsontypes"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	dsschema "github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	rschema "github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/objectplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

func kubernetesSchema() rschema.Schema {
	attributes := identityResourceAttributes("Kubernetes cluster name (`metadata.name`). Immutable.")
	attributes[attrSchedulingClass] = appSchedulingClassAttribute()

	maps.Copy(attributes, map[string]rschema.Attribute{
		"kubeconfig": rschema.StringAttribute{
			Computed:  true,
			Sensitive: true,
			MarkdownDescription: "Admin kubeconfig for the provisioned cluster (from the " +
				"`kubernetes-<name>-admin-kubeconfig` Secret). Populated once the cluster is ready — " +
				"set `wait_for_ready = true` to have it available on first apply.",
		},
	})
	maps.Copy(attributes, statusResourceAttributes())
	maps.Copy(attributes, waitBehaviorAttributes())

	return genKubernetesSchema(attributes)
}

func kubernetesDataSourceSchema() dsschema.Schema {
	attributes := identityDataSourceAttributes("Kubernetes cluster name.")

	maps.Copy(attributes, map[string]dsschema.Attribute{
		"kubeconfig": dsschema.StringAttribute{
			Computed:            true,
			Sensitive:           true,
			MarkdownDescription: "Admin kubeconfig for the cluster.",
		},
	})
	maps.Copy(attributes, statusDataSourceAttributes())

	return genKubernetesDataSourceSchema(attributes)
}

// replacesTheNetwork replaces the cluster when the configured name differs from
// the stored network, one without a name included. The server returns the block
// on every read, so a state without it was never read with it.
func replacesTheNetwork() immutableString {
	const description = "replaces the cluster when the configured name differs from that of a stored network"

	return immutableString{stringplanmodifier.RequiresReplaceIf(
		func(ctx context.Context, req planmodifier.StringRequest, resp *stringplanmodifier.RequiresReplaceIfFuncResponse) {
			var network types.Object

			resp.Diagnostics.Append(req.State.GetAttribute(ctx, req.Path.ParentPath(), &network)...)
			resp.RequiresReplace = !network.IsNull() && !req.ConfigValue.IsNull()
		}, description, description)}
}

// replacesForAnUnknownNetwork plans a replacement while the whole block is
// unknown. The modifiers of a child do not run then, and OpenTofu refuses an
// apply that turns a planned update into a replacement.
func replacesForAnUnknownNetwork() planmodifier.Object {
	const description = "replaces the cluster when the network is not known yet"

	return objectplanmodifier.RequiresReplaceIf(
		func(_ context.Context, req planmodifier.ObjectRequest, resp *objectplanmodifier.RequiresReplaceIfFuncResponse) {
			resp.RequiresReplace = !req.StateValue.IsNull() && req.ConfigValue.IsUnknown()
		}, description, description)
}

// conflictsWithInlineConfig refuses an OIDC Secret next to an inline
// configuration. An empty string, and `{}` for a JSON config, stand for neither,
// as in state.
func conflictsWithInlineConfig() validator.Object { return inlineConfigConflict{} }

type inlineConfigConflict struct{}

func (inlineConfigConflict) Description(context.Context) string {
	return "cannot name a Secret together with a config that is not empty"
}

func (v inlineConfigConflict) MarkdownDescription(ctx context.Context) string {
	return v.Description(ctx)
}

func (inlineConfigConflict) ValidateObject(ctx context.Context, req validator.ObjectRequest, resp *validator.ObjectResponse) {
	var inline attr.Value

	resp.Diagnostics.Append(req.Config.GetAttribute(ctx, req.Path.ParentPath().AtName("config"), &inline)...)

	if document, isJSON := inline.(sensitiveJSON); isJSON && !document.IsNull() && !document.IsUnknown() {
		empty, diags := document.StringSemanticEquals(ctx, sensitiveJSON{jsontypes.NewNormalizedValue("{}")})
		resp.Diagnostics.Append(diags...)

		if empty {
			return
		}
	}

	if knownText(inline) && knownText(req.ConfigValue.Attributes()[attrName]) {
		resp.Diagnostics.AddAttributeError(req.Path, "Conflicting OIDC configuration",
			"Set custom_config.config or custom_config.secret_ref.name, not both.")
	}
}
