# kubernetes: hand-written vs generated resource schema

| Identical | Description only | Different | Added | Missing |
| --- | --- | --- | --- | --- |
| 7 | 3 | 20 | 76 | 1 |

## Added (in the API, not modelled by hand)

- `addons` SingleNested, optional+computed
- `addons.cert_manager` SingleNested, optional+computed
- `addons.cert_manager.enabled` Bool, optional+computed
- `addons.cert_manager.values_override` String(jsontypes.NormalizedType), optional+computed
- `addons.cilium` SingleNested, optional+computed
- `addons.cilium.values_override` String(jsontypes.NormalizedType), optional+computed
- `addons.coredns` SingleNested, optional+computed
- `addons.coredns.values_override` String(jsontypes.NormalizedType), optional+computed
- `addons.gateway_api` SingleNested, optional+computed
- `addons.gateway_api.enabled` Bool, optional+computed
- `addons.gpu_operator` SingleNested, optional+computed
- `addons.gpu_operator.enabled` Bool, optional+computed
- `addons.gpu_operator.values_override` String(jsontypes.NormalizedType), optional+computed
- `addons.hami` SingleNested, optional+computed
- `addons.hami.enabled` Bool, optional+computed
- `addons.hami.values_override` String(jsontypes.NormalizedType), optional+computed
- `addons.ingress_nginx` SingleNested, optional+computed
- `addons.ingress_nginx.enabled` Bool, optional+computed
- `addons.ingress_nginx.expose_method` String, optional+computed
- `addons.ingress_nginx.hosts` List[basetypes.StringType], optional+computed
- `addons.ingress_nginx.values_override` String(jsontypes.NormalizedType), optional+computed
- `addons.monitoring_agents` SingleNested, optional+computed
- `addons.monitoring_agents.enabled` Bool, optional+computed
- `addons.monitoring_agents.values_override` String(jsontypes.NormalizedType), optional+computed
- `addons.ouroboros` SingleNested, optional+computed
- `addons.ouroboros.enabled` Bool, optional+computed
- `addons.ouroboros.values_override` String(jsontypes.NormalizedType), optional+computed
- `addons.velero` SingleNested, optional+computed
- `addons.velero.enabled` Bool, optional+computed
- `addons.velero.values_override` String(jsontypes.NormalizedType), optional+computed
- `addons.vertical_pod_autoscaler` SingleNested, optional+computed
- `addons.vertical_pod_autoscaler.values_override` String(jsontypes.NormalizedType), optional+computed
- `control_plane.api_server.admission_controllers` List[basetypes.StringType], optional+computed
- `control_plane.api_server.resources` SingleNested, optional+computed
- `control_plane.api_server.resources.cpu` String, optional+computed
- `control_plane.api_server.resources.memory` String, optional+computed
- `control_plane.api_server.resources_preset` String, optional+computed
- `control_plane.controller_manager` SingleNested, optional+computed
- `control_plane.controller_manager.resources` SingleNested, optional+computed
- `control_plane.controller_manager.resources.cpu` String, optional+computed
- `control_plane.controller_manager.resources.memory` String, optional+computed
- `control_plane.controller_manager.resources_preset` String, optional+computed
- `control_plane.konnectivity` SingleNested, optional+computed
- `control_plane.konnectivity.server` SingleNested, optional+computed
- `control_plane.konnectivity.server.resources` SingleNested, optional+computed
- `control_plane.konnectivity.server.resources.cpu` String, optional+computed
- `control_plane.konnectivity.server.resources.memory` String, optional+computed
- `control_plane.konnectivity.server.resources_preset` String, optional+computed
- `control_plane.kubelet` SingleNested, optional+computed
- `control_plane.kubelet.preferred_address_types` List[basetypes.StringType], optional+computed
- `control_plane.replicas` Int64, optional+computed
- `control_plane.scheduler` SingleNested, optional+computed
- `control_plane.scheduler.resources` SingleNested, optional+computed
- `control_plane.scheduler.resources.cpu` String, optional+computed
- `control_plane.scheduler.resources.memory` String, optional+computed
- `control_plane.scheduler.resources_preset` String, optional+computed
- `proxmox` SingleNested, optional+computed
- `proxmox.allowed_nodes` List[basetypes.StringType], optional+computed
- `proxmox.ccm` SingleNested, optional+computed
- `proxmox.ccm.credentials_secret_name` String, optional+computed
- `proxmox.csi` SingleNested, optional+computed
- `proxmox.csi.credentials_secret_name` String, optional+computed
- `proxmox.csi.enabled` Bool, optional+computed
- `proxmox.csi.storage_classes` ListNested, optional+computed
- `proxmox.csi.storage_classes.fstype` String, optional+computed
- `proxmox.csi.storage_classes.name` String, optional+computed
- `proxmox.csi.storage_classes.reclaim_policy` String, optional+computed
- `proxmox.csi.storage_classes.ssd` Bool, optional+computed
- `proxmox.csi.storage_classes.storage` String, optional+computed
- `proxmox.dns_servers` List[basetypes.StringType], optional+computed
- `proxmox.insecure` Bool, optional+computed
- `proxmox.ipv4_config` SingleNested, optional+computed
- `proxmox.ipv4_config.addresses` List[basetypes.StringType], optional+computed
- `proxmox.ipv4_config.gateway` String, optional+computed
- `proxmox.ipv4_config.prefix` Int64, optional+computed
- `substrate` String, optional+computed

## Missing (hand-written only)

- `kubeconfig` String, computed

## Different

### `control_plane`

- mode: hand-written `optional`, generated `optional+computed`

### `control_plane.api_server`

- mode: hand-written `optional`, generated `optional+computed`

### `control_plane.api_server.extra_args`

- mode: hand-written `optional`, generated `optional+computed`

### `control_plane.api_server.extra_volume_mounts`

- mode: hand-written `optional`, generated `optional+computed`

### `control_plane.api_server.extra_volumes`

- mode: hand-written `optional`, generated `optional+computed`

### `etcd.replicas`

- validators: hand-written `OneOf(1, 3)`, generated `int64validator.betweenValidator: value must be between 1 and 3`

### `host`

- validators: hand-written `none`, generated `RegexMatches(^([a-z0-9]([-a-z0-9]*[a-z0-9])?(\.[a-z0-9]([-a-z0-9]*[a-z0-9])?)*)?$); stringvalidator.lengthAtMostValidator: string length must be at most 253`
- plan modifiers: hand-written `stringplanmodifier.useNonNullStateForUnknown: Once set to a non-null value, the value of this attribute in state will not change.`, generated `none`

### `network`

- validators: hand-written `schemavalidator.AlsoRequiresValidator: Ensure that if an attribute is set, also these are set: "[name]"`, generated `none`
- plan modifiers: hand-written `objectplanmodifier.useStateForUnknownModifier: Once set, the value of this attribute in state will not change.; objectplanmodifier.requiresReplaceIfModifier: If the value of this attribute is configured and changes, Terraform will destroy and recreate the resource.`, generated `none`

### `oidc`

- mode: hand-written `optional`, generated `optional+computed`

### `oidc.custom_config`

- mode: hand-written `optional`, generated `optional+computed`

### `oidc.custom_config.config`

- mode: hand-written `optional`, generated `optional+computed`
- validators: hand-written `schemavalidator.ConflictsWithValidator: Ensure that if an attribute is set, these are not set: "[<.secret_ref]"`, generated `none`

### `oidc.custom_config.secret_ref`

- mode: hand-written `optional`, generated `optional+computed`

### `oidc.custom_config.secret_ref.name`

- mode: hand-written `required`, generated `optional+computed`
- validators: hand-written `none`, generated `RegexMatches(^([a-z0-9]([-a-z0-9]*[a-z0-9])?(\.[a-z0-9]([-a-z0-9]*[a-z0-9])?)*)?$); stringvalidator.lengthAtMostValidator: string length must be at most 253`

### `oidc.mode`

- mode: hand-written `optional`, generated `optional+computed`

### `oidc.users`

- mode: hand-written `optional`, generated `optional+computed`

### `oidc.users.email`

- mode: hand-written `required`, generated `optional+computed`
- validators: hand-written `none`, generated `provider.requiredInConfigValidator: must be set when the enclosing object is configured`

### `oidc.users.role`

- mode: hand-written `required`, generated `optional+computed`
- validators: hand-written `OneOf("admin", "view")`, generated `OneOf("admin", "view"); provider.requiredInConfigValidator: must be set when the enclosing object is configured`

### `scheduling_class`

- mode: hand-written `optional`, generated `optional+computed`
- validators: hand-written `stringvalidator.lengthBetweenValidator: string length must be between 1 and 63`, generated `stringvalidator.lengthAtMostValidator: string length must be at most 63`

### `storage_class`

- validators: hand-written `none`, generated `RegexMatches(^([a-z0-9]([-a-z0-9]*[a-z0-9])?(\.[a-z0-9]([-a-z0-9]*[a-z0-9])?)*)?$); stringvalidator.lengthAtMostValidator: string length must be at most 253`
- plan modifiers: hand-written `stringplanmodifier.useNonNullStateForUnknown: Once set to a non-null value, the value of this attribute in state will not change.; stringplanmodifier.requiresReplaceIfModifier: If the value of this attribute is configured and changes, Terraform will destroy and recreate the resource.`, generated `stringplanmodifier.requiresReplaceIfModifier: If the value of this attribute is configured and changes, Terraform will destroy and recreate the resource.`

### `version`

- default: hand-written `value defaults to v1.35`, generated `none`

## Descriptions that differ

- `control_plane`
  - hand-written: Tenant control-plane configuration. Only the API-server passthrough is managed here.
  - generated: Kubernetes control-plane configuration. Written to `controlPlane`.
- `control_plane.api_server`
  - hand-written: Escape hatch onto the tenant kube-apiserver, passed through to the KamajiControlPlane. Do not hand-roll `--oidc-*` flags here when `oidc.mode` is not `None`: the chart injects `--authentication-config` and the apiserver refuses to start with both.
  - generated: API Server configuration. Written to `controlPlane.apiServer`.
- `control_plane.api_server.extra_args`
  - hand-written: Extra command-line flags appended to the tenant kube-apiserver, for feature gates and header configuration. Use `oidc` for identity.
  - generated: Extra command-line flags appended to the tenant kube-apiserver, passed through to KamajiControlPlane `spec.apiServer.extraArgs`. Written to `controlPlane.apiServer.extraArgs`.
- `control_plane.api_server.extra_volume_mounts`
  - hand-written: Extra volume mounts on the kube-apiserver container, each a core/v1 VolumeMount as JSON. Every `name` must reference a volume declared in `extra_volumes`; the chart-managed Talos secret volumes cannot be mounted.
  - generated: Extra volume mounts added to the tenant kube-apiserver container, passed through to KamajiControlPlane `spec.apiServer.extraVolumeMounts`. Written to `controlPlane.apiServer.extraVolumeMounts`.
- `control_plane.api_server.extra_volumes`
  - hand-written: Extra volumes on the control-plane Deployment, each a core/v1 Volume as JSON (`jsonencode({ name = "…", configMap = { name = "…" } })`). The control-plane pod runs on the management cluster, so only `configMap` and `secret` sources are accepted, each volume needs a unique name and exactly one source, and the names `talos-ca` and `talos-tls-cert` are reserved by the chart — as is `authentication-config` whenever `oidc.mode` is not `None`.
  - generated: Extra volumes added to the control-plane Deployment, passed through to KamajiControlPlane `spec.deployment.extraVolumes`. Written to `controlPlane.apiServer.extraVolumes`.
- `etcd`
  - hand-written: Settings for the cluster's own etcd, written to `etcd`. A cluster that runs on its tenant's shared etcd ignores it.
  - generated: Dedicated etcd for this cluster's control plane, rendered with the cluster and deleted with it. Written to `etcd`.
- `etcd.replicas`
  - hand-written: Number of etcd members, `1` or `3`. Unset, the key is left out of every request, an update included. The chart can refuse a change from `3` to `1`, depending on the StorageClass the etcd was created on.
  - generated: Number of etcd members: `3` keeps quorum through the loss of one member, `1` runs a single member with no failover. Written to `etcd.replicas`. The chart default is `3`.
- `host`
  - hand-written: External hostname for the cluster, written to `host`. Unset, the key is left out on create and the value the server applies is read back; later in-place updates keep the host last read, a custom one included. An empty host is left out of the spec as well.
  - generated: External hostname for Kubernetes cluster. Written to `host`. The chart default is an empty string.
- `name`
  - hand-written: Kubernetes cluster name (`metadata.name`). Immutable.
  - generated: Kubernetes name (`metadata.name`). Immutable.
- `network`
  - hand-written: Cozyplane VPC to run the cluster in, written to `network`. Unset on create, the key is left out. A configured value that differs from the stored one replaces the cluster, a value set on a cluster stored without a VPC included; the chart refuses to render a change to it on an existing cluster. Removing the block from the configuration keeps the stored value on an in-place update.
  - generated: Runs the whole cluster inside a cozyplane VPC: the control plane, its etcd, and, through the same value on each KubernetesNodes pool, the worker VMs. Written to `network`.
- `network.name`
  - hand-written: Name of a VirtualPrivateCloud in the cluster's namespace, without the `virtualprivatecloud-` prefix. Required when `network` is set.
  - generated: Name of the VirtualPrivateCloud (without the "virtualprivatecloud-" prefix) in this namespace. Written to `network.name`.
- `oidc`
  - hand-written: OIDC authentication and per-user RBAC for the tenant kube-apiserver. Follows the platform default (identity off, static admin kubeconfig only) while unset.
  - generated: OIDC authentication and per-user RBAC for the tenant kube-apiserver. Written to `oidc`.
- `oidc.custom_config`
  - hand-written: Tenant-supplied `AuthenticationConfiguration`, read only when `mode = "CustomConfig"`. Supply it inline or by Secret reference, never both.
  - generated: Tenant-supplied AuthenticationConfiguration; consumed only when `mode: CustomConfig`. Written to `oidc.customConfig`.
- `oidc.custom_config.config`
  - hand-written: Inline `apiserver.config.k8s.io/v1beta1` AuthenticationConfiguration YAML. The chart writes it verbatim into a Secret mounted on the kube-apiserver. Conflicts with `secret_ref`.
  - generated: Inline AuthenticationConfiguration YAML (`apiserver.config.k8s.io/v1beta1`). Written to `oidc.customConfig.config`. The chart default is an empty string.
- `oidc.custom_config.secret_ref`
  - hand-written: Reference to an existing Secret in the tenant namespace holding the AuthenticationConfiguration. Conflicts with `config`.
  - generated: Reference to an existing Secret in the tenant namespace carrying the `AuthenticationConfiguration`. Written to `oidc.customConfig.secretRef`.
- `oidc.custom_config.secret_ref.name`
  - hand-written: Name of a Secret in the release namespace whose `config.yaml` key holds the AuthenticationConfiguration.
  - generated: Name of an existing Secret in the tenant (release) namespace whose `config.yaml` key holds an `apiserver.config.k8s.io/v1beta1` `AuthenticationConfiguration`. Written to `oidc.customConfig.secretRef.name`. The chart default is an empty string.
- `oidc.mode`
  - hand-written: Identity mode. `None` leaves only the static admin kubeconfig working. `System` trusts the platform realm through a per-cluster public client with audience binding. `CustomConfig` trusts a tenant-supplied issuer directly, taking the platform realm out of the path. Follows the platform default (`None`) while unset.
  - generated: Identity mode. Written to `oidc.mode`; one of `None`, `System`, `CustomConfig`. The chart default is `None`.
- `oidc.users`
  - hand-written: Users granted access to the tenant cluster; each entry becomes one ClusterRoleBinding inside it. Applies to both `System` and `CustomConfig`. The platform defaults the list to empty, so an empty list and an unset attribute both bind nobody; writing the empty list only records the choice in state.
  - generated: Users granted access to the tenant cluster; each entry produces one ClusterRoleBinding inside the tenant cluster. Written to `oidc.users`.
- `oidc.users.email`
  - hand-written: Email matched against the issuer's `email` claim and used verbatim as the binding subject.
  - generated: Email address matched against the `email` claim from the issuer. Written to `oidc.users.email`.
- `oidc.users.role`
  - hand-written: Role to bind: `admin` maps to `cluster-admin`, `view` maps to `view`.
  - generated: Role to bind: `admin` maps to `ClusterRole/cluster-admin`, `view` maps to `ClusterRole/view`. Written to `oidc.users.role`; one of `admin`, `view`.
- `scheduling_class`
  - hand-written: SchedulingClass (`cozystack_scheduling_class`) written to the application's `schedulingClass`, for its pods to use in place of the tenant's class. An unset value is left out of every request; without an installation default for it, the server's empty default reads back as null. Cozystack decides which class the pods actually get and may reject or override this value.
  - generated: Name of a SchedulingClass CR (cluster-scoped, group cozystack.io) used in place of the tenant's for this application's pods. Written to `schedulingClass`. The chart default is an empty string.
- `storage_class`
  - hand-written: StorageClass used to store the data. Unset, the key is left out on create and the class the server applies is read back; every later in-place update writes that value back. Changing a configured value replaces the cluster: a PersistentVolumeClaim's class is fixed when it is created, so an in-place change would be recorded in state while every existing volume stayed on the old class.
  - generated: Default StorageClass inside the tenant cluster. Written to `storageClass`. The chart default is `replicated`.
- `version`
  - hand-written: Kubernetes major.minor version to deploy.
  - generated: Kubernetes major.minor version to deploy. Written to `version`; one of `v1.35`, `v1.34`, `v1.33`, `v1.32`, `v1.31`. The chart default is `v1.35`.
