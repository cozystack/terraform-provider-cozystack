package provider

import (
	"maps"
	"regexp"

	"github.com/hashicorp/terraform-plugin-framework-jsontypes/jsontypes"
	"github.com/hashicorp/terraform-plugin-framework-validators/int64validator"
	"github.com/hashicorp/terraform-plugin-framework-validators/objectvalidator"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	dsschema "github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/path"
	rschema "github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/objectplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringdefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

// k8sOIDCResourceAttribute returns the tenant kube-apiserver identity block.
func k8sOIDCResourceAttribute() rschema.SingleNestedAttribute {
	return rschema.SingleNestedAttribute{
		Optional: true,
		MarkdownDescription: "OIDC authentication and per-user RBAC for the tenant kube-apiserver. " +
			"Follows the platform default (identity off, static admin kubeconfig only) while unset.",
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

func k8sOIDCDataSourceAttribute() dsschema.SingleNestedAttribute {
	return dsschema.SingleNestedAttribute{
		Computed:            true,
		MarkdownDescription: "OIDC authentication and per-user RBAC for the tenant kube-apiserver.",
		Attributes: map[string]dsschema.Attribute{
			"mode": dsschema.StringAttribute{Computed: true, MarkdownDescription: "Identity mode."},
			"users": dsschema.ListNestedAttribute{
				Computed:            true,
				MarkdownDescription: "Users granted access to the tenant cluster.",
				NestedObject: dsschema.NestedAttributeObject{
					Attributes: map[string]dsschema.Attribute{
						"email": dsschema.StringAttribute{Computed: true, MarkdownDescription: "Email claim matched for this binding."},
						"role":  dsschema.StringAttribute{Computed: true, MarkdownDescription: "Bound role."},
					},
				},
			},
			"custom_config": dsschema.SingleNestedAttribute{
				Computed:            true,
				MarkdownDescription: "Tenant-supplied AuthenticationConfiguration.",
				Attributes: map[string]dsschema.Attribute{
					"config": dsschema.StringAttribute{Computed: true, MarkdownDescription: "Inline AuthenticationConfiguration YAML."},
					"secret_ref": dsschema.SingleNestedAttribute{
						Computed:            true,
						MarkdownDescription: "Secret holding the AuthenticationConfiguration.",
						Attributes: map[string]dsschema.Attribute{
							attrName: dsschema.StringAttribute{Computed: true, MarkdownDescription: "Secret name."},
						},
					},
				},
			},
		},
	}
}

// k8sControlPlaneResourceAttribute returns the control-plane block. Only the
// apiServer passthrough is modelled.
func k8sControlPlaneResourceAttribute() rschema.SingleNestedAttribute {
	return rschema.SingleNestedAttribute{
		Optional:            true,
		MarkdownDescription: "Tenant control-plane configuration. Only the API-server passthrough is managed here.",
		Attributes: map[string]rschema.Attribute{
			"api_server": k8sAPIServerResourceAttribute(),
		},
	}
}

func k8sAPIServerResourceAttribute() rschema.SingleNestedAttribute {
	return rschema.SingleNestedAttribute{
		Optional: true,
		MarkdownDescription: "Escape hatch onto the tenant kube-apiserver, passed through to the " +
			"KamajiControlPlane. Do not hand-roll `--oidc-*` flags here when `oidc.mode` is not `None`: " +
			"the chart injects `--authentication-config` and the apiserver refuses to start with both.",
		Attributes: map[string]rschema.Attribute{
			"extra_args": rschema.ListAttribute{
				Optional:    true,
				ElementType: types.StringType,
				MarkdownDescription: "Extra command-line flags appended to the tenant kube-apiserver, for " +
					"feature gates and header configuration. Use `oidc` for identity.",
			},
			"extra_volumes": rschema.ListAttribute{
				Optional:    true,
				ElementType: jsontypes.NormalizedType{},
				MarkdownDescription: "Extra volumes on the control-plane Deployment, each a core/v1 Volume as " +
					"JSON (`jsonencode({ name = \"…\", configMap = { name = \"…\" } })`). The control-plane pod " +
					"runs on the management cluster, so only `configMap` and `secret` sources are accepted, each " +
					"volume needs a unique name and exactly one source, and the names `talos-ca` and " +
					"`talos-tls-cert` are reserved by the chart — as is `authentication-config` whenever " +
					"`oidc.mode` is not `None`.",
			},
			"extra_volume_mounts": rschema.ListAttribute{
				Optional:    true,
				ElementType: jsontypes.NormalizedType{},
				MarkdownDescription: "Extra volume mounts on the kube-apiserver container, each a core/v1 " +
					"VolumeMount as JSON. Every `name` must reference a volume declared in `extra_volumes`; the " +
					"chart-managed Talos secret volumes cannot be mounted.",
			},
		},
	}
}

func k8sControlPlaneDataSourceAttribute() dsschema.SingleNestedAttribute {
	return dsschema.SingleNestedAttribute{
		Computed:            true,
		MarkdownDescription: "Tenant control-plane configuration.",
		Attributes: map[string]dsschema.Attribute{
			"api_server": dsschema.SingleNestedAttribute{
				Computed:            true,
				MarkdownDescription: "API-server passthrough configuration.",
				Attributes: map[string]dsschema.Attribute{
					"extra_args": dsschema.ListAttribute{
						Computed: true, ElementType: types.StringType,
						MarkdownDescription: "Extra kube-apiserver command-line flags.",
					},
					"extra_volumes": dsschema.ListAttribute{
						Computed: true, ElementType: jsontypes.NormalizedType{},
						MarkdownDescription: "Extra control-plane volumes, as JSON documents.",
					},
					"extra_volume_mounts": dsschema.ListAttribute{
						Computed: true, ElementType: jsontypes.NormalizedType{},
						MarkdownDescription: "Extra kube-apiserver volume mounts, as JSON documents.",
					},
				},
			},
		},
	}
}

func k8sNetworkResourceAttribute() rschema.SingleNestedAttribute {
	return rschema.SingleNestedAttribute{
		Optional: true, Computed: true,
		// The stored value may be null: the platform's empty default reads back
		// as null, so a null plan matches what the server returns.
		PlanModifiers: []planmodifier.Object{
			objectplanmodifier.UseStateForUnknown(),
			objectplanmodifier.RequiresReplaceIfConfigured(),
		},
		// name is computed, not required, so that Terraform proposes the prior
		// block when the configuration leaves it out: core proposes the
		// configuration's null instead whenever the prior holds a non-computed
		// child, and the plan then never converges. A set block still needs it.
		Validators: []validator.Object{objectvalidator.AlsoRequires(path.MatchRelative().AtName(attrName))},
		MarkdownDescription: "Cozyplane VPC to run the cluster in, written to `network`. Unset on create, the key " +
			"is left out. A configured value that differs from the stored one replaces the cluster, a value set on " +
			"a cluster stored without a VPC included; the chart refuses to render a change to it on an existing " +
			"cluster. Removing the block from the configuration keeps the stored value on an in-place update.",
		Attributes: map[string]rschema.Attribute{
			attrName: rschema.StringAttribute{
				Optional: true, Computed: true,
				Validators: []validator.String{
					stringvalidator.LengthAtMost(63),
					stringvalidator.RegexMatches(regexp.MustCompile(`^[a-z0-9]([-a-z0-9]*[a-z0-9])?$`),
						"must be lowercase letters, digits, and `-`, starting and ending with a letter or digit"),
				},
				MarkdownDescription: "Name of a VirtualPrivateCloud in the cluster's namespace, without the " +
					"`virtualprivatecloud-` prefix. Required when `network` is set.",
			},
		},
	}
}

func k8sEtcdResourceAttribute() rschema.SingleNestedAttribute {
	return rschema.SingleNestedAttribute{
		Optional: true, Computed: true,
		MarkdownDescription: "Settings for the cluster's own etcd, written to `etcd`. A cluster that runs on its tenant's " +
			"shared etcd ignores it.",
		Attributes: map[string]rschema.Attribute{
			attrReplicas: rschema.Int64Attribute{
				Optional: true, Computed: true,
				Validators: []validator.Int64{int64validator.OneOf(1, 3)},
				MarkdownDescription: "Number of etcd members, `1` or `3`. Unset, the key is left out of every " +
					"request, an update included. The chart can refuse a change from `3` to `1`, depending on " +
					"the StorageClass the etcd was created on.",
			},
		},
	}
}

func kubernetesSchema() rschema.Schema {
	attributes := identityResourceAttributes("Kubernetes cluster name (`metadata.name`). Immutable.")
	attributes[attrSchedulingClass] = appSchedulingClassAttribute()

	maps.Copy(attributes, map[string]rschema.Attribute{
		attrStorageClass: rschema.StringAttribute{
			Optional: true, Computed: true,
			// No provider-side default, and replacement only for a configured
			// change. A default would pull the plan to "replicated" for any
			// cluster running on another class whose configuration is silent —
			// either silently rewriting a field that PVCs can never follow, or,
			// with an unconditional modifier, destroying a cluster on behalf of a
			// configuration that never mentions storage at all. The server
			// supplies its own value when the key is absent. Without the state
			// modifier an update that changes another attribute plans this one
			// unknown, expand leaves it out, and the server's default lands
			// anyway.
			PlanModifiers: []planmodifier.String{
				stringplanmodifier.UseNonNullStateForUnknown(),
				stringplanmodifier.RequiresReplaceIfConfigured(),
			},
			MarkdownDescription: "StorageClass used to store the data. Unset, the key is left out on create and " +
				"the class the server applies is read back; every later in-place update writes that value back. " +
				"Changing a configured value replaces the cluster: a " +
				"PersistentVolumeClaim's class is fixed when it is created, so an in-place change would be " +
				"recorded in state while every existing volume stayed on the old class.",
		},
		attrVersion: rschema.StringAttribute{
			Optional: true, Computed: true,
			Default:             stringdefault.StaticString("v1.35"),
			Validators:          []validator.String{stringvalidator.OneOf("v1.35", "v1.34", "v1.33", "v1.32", "v1.31")},
			MarkdownDescription: "Kubernetes major.minor version to deploy.",
		},
		attrHost: rschema.StringAttribute{
			Optional: true, Computed: true,
			// Without the state modifier an update that changes another
			// attribute plans this one unknown, expand leaves it out, and a
			// custom host set outside Terraform is dropped from the spec.
			PlanModifiers: []planmodifier.String{stringplanmodifier.UseNonNullStateForUnknown()},
			MarkdownDescription: "External hostname for the cluster, written to `host`. Unset, the key is left out " +
				"on create and the value the server applies is read back; later in-place updates keep the host " +
				"last read, a custom one included. An empty host is left out of the spec as well.",
		},
		attrOIDC:         k8sOIDCResourceAttribute(),
		attrControlPlane: k8sControlPlaneResourceAttribute(),
		attrNetwork:      k8sNetworkResourceAttribute(),
		attrEtcd:         k8sEtcdResourceAttribute(),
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

	return rschema.Schema{
		MarkdownDescription: "A Cozystack managed Kubernetes cluster, deployed inside a tenant namespace. " +
			"Worker pools " +
			"are separate `cozystack_kubernetes_nodes` resources.\n\n" +
			"In the `oidc` and `control_plane` blocks this " +
			"resource tracks only what the configuration sets. A field left unset stays out of every " +
			"request and out of state, so the platform's own default applies and keeps moving with the " +
			"platform instead of being pinned at apply time; a field that is set refreshes normally, so " +
			"drift against it is still planned away. Read the effective values — including the ones " +
			"nobody configured — through the `cozystack_kubernetes` data source. The flip side is that " +
			"the provider replaces the whole spec on every update: a value set out of band inside one of " +
			"those blocks — by `kubectl`, or by an import that never made it into the configuration — is " +
			"dropped by the next in-place update unless the configuration names it.",
		Attributes: attributes,
	}
}

func kubernetesDataSourceSchema() dsschema.Schema {
	attributes := identityDataSourceAttributes("Kubernetes cluster name.")
	attributes[attrSchedulingClass] = appSchedulingClassDataSourceAttribute()

	maps.Copy(attributes, map[string]dsschema.Attribute{
		attrStorageClass: dsschema.StringAttribute{Computed: true, MarkdownDescription: "StorageClass used to store the data."},
		attrVersion:      dsschema.StringAttribute{Computed: true, MarkdownDescription: "Kubernetes version."},
		attrHost:         dsschema.StringAttribute{Computed: true, MarkdownDescription: "External hostname for the cluster."},
		attrOIDC:         k8sOIDCDataSourceAttribute(),
		attrControlPlane: k8sControlPlaneDataSourceAttribute(),
		attrNetwork: dsschema.SingleNestedAttribute{
			Computed:            true,
			MarkdownDescription: "Cozyplane VPC named in the cluster's `network`, null when unset.",
			Attributes: map[string]dsschema.Attribute{
				attrName: dsschema.StringAttribute{Computed: true, MarkdownDescription: "VirtualPrivateCloud name."},
			},
		},
		attrEtcd: dsschema.SingleNestedAttribute{
			Computed:            true,
			MarkdownDescription: "The cluster's `etcd`. A cluster that runs on its tenant's shared etcd ignores it.",
			Attributes: map[string]dsschema.Attribute{
				attrReplicas: dsschema.Int64Attribute{
					Computed:            true,
					MarkdownDescription: "Member count in the cluster's `etcd.replicas`.",
				},
			},
		},
		"kubeconfig": dsschema.StringAttribute{
			Computed:            true,
			Sensitive:           true,
			MarkdownDescription: "Admin kubeconfig for the cluster.",
		},
	})
	maps.Copy(attributes, statusDataSourceAttributes())

	return dsschema.Schema{
		MarkdownDescription: "Read an existing Cozystack Kubernetes cluster by name and namespace.",
		Attributes:          attributes,
	}
}
