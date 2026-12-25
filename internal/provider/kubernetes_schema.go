package provider

import (
	"context"
	"maps"

	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	dsschema "github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/path"
	rschema "github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/objectplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

// k8sOIDCResourceAttribute returns the tenant kube-apiserver identity block.
func k8sOIDCResourceAttribute() rschema.SingleNestedAttribute {
	return rschema.SingleNestedAttribute{
		Optional: true,
		MarkdownDescription: "OIDC authentication and per-user RBAC for the tenant kube-apiserver. " +
			"Follows the platform default (identity off, static admin kubeconfig only) while unset. " +
			"Leaving out a block that the cluster holds, an imported one for example, plans its removal, " +
			"which revokes the access of the users in it.",
		Attributes: map[string]rschema.Attribute{
			"mode": rschema.StringAttribute{
				Optional:   true,
				Validators: []validator.String{stringvalidator.OneOf("None", "System", "CustomConfig")},
				MarkdownDescription: "Identity mode. `None` leaves only the static admin kubeconfig working. " +
					"`System` trusts the platform realm through a per-cluster public client with audience " +
					"binding. `CustomConfig` trusts a tenant-supplied issuer directly, taking the platform " +
					"realm out of the path. Follows the platform default (`None`) while unset.",
			},
			"users":         k8sOIDCUsersResourceAttribute(),
			"custom_config": k8sOIDCCustomConfigResourceAttribute(),
		},
	}
}

func k8sOIDCUsersResourceAttribute() rschema.ListNestedAttribute {
	return rschema.ListNestedAttribute{
		Optional: true,
		MarkdownDescription: "Users granted access to the tenant cluster; each entry becomes one " +
			"ClusterRoleBinding inside it. Applies to both `System` and `CustomConfig`. The platform " +
			"defaults the list to empty, so an empty list and an unset attribute both bind nobody; " +
			"writing the empty list only records the choice in state.",
		NestedObject: rschema.NestedAttributeObject{
			Attributes: map[string]rschema.Attribute{
				"email": rschema.StringAttribute{
					Required: true,
					MarkdownDescription: "Email matched against the issuer's `email` claim and used verbatim " +
						"as the binding subject.",
				},
				"role": rschema.StringAttribute{
					Required:            true,
					Validators:          []validator.String{stringvalidator.OneOf("admin", "view")},
					MarkdownDescription: "Role to bind: `admin` maps to `cluster-admin`, `view` maps to `view`.",
				},
			},
		},
	}
}

func k8sOIDCCustomConfigResourceAttribute() rschema.SingleNestedAttribute {
	return rschema.SingleNestedAttribute{
		Optional: true,
		MarkdownDescription: "Tenant-supplied `AuthenticationConfiguration`, read only when " +
			"`mode = \"CustomConfig\"`. Supply it inline or by Secret reference, never both.",
		Attributes: map[string]rschema.Attribute{
			"config": rschema.StringAttribute{
				Optional: true,
				Validators: []validator.String{
					stringvalidator.ConflictsWith(path.MatchRelative().AtParent().AtName("secret_ref")),
				},
				MarkdownDescription: "Inline `apiserver.config.k8s.io/v1beta1` AuthenticationConfiguration " +
					"YAML. The chart writes it verbatim into a Secret mounted on the kube-apiserver. " +
					"Conflicts with `secret_ref`.",
			},
			"secret_ref": rschema.SingleNestedAttribute{
				Optional: true,
				MarkdownDescription: "Reference to an existing Secret in the tenant namespace holding the " +
					"AuthenticationConfiguration. Conflicts with `config`.",
				Attributes: map[string]rschema.Attribute{
					attrName: rschema.StringAttribute{
						Required: true,
						MarkdownDescription: "Name of a Secret in the release namespace whose `config.yaml` " +
							"key holds the AuthenticationConfiguration.",
					},
				},
			},
		},
	}
}

func kubernetesSchema() rschema.Schema {
	attributes := identityResourceAttributes("Kubernetes cluster name (`metadata.name`). Immutable.")
	attributes[attrSchedulingClass] = appSchedulingClassAttribute()

	maps.Copy(attributes, map[string]rschema.Attribute{
		attrOIDC: k8sOIDCResourceAttribute(),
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
