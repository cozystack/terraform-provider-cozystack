# kubernetes_nodes: hand-written vs generated resource schema

| Identical | Description only | Different | Added | Missing |
| --- | --- | --- | --- | --- |
| 7 | 10 | 42 | 11 | 0 |

## Added (in the API, not modelled by hand)

- `proxmox` SingleNested, optional+computed
- `proxmox.dns_servers` List[basetypes.StringType], optional+computed
- `proxmox.full` Bool, optional+computed
- `proxmox.network` SingleNested, optional+computed
- `proxmox.network.bridge` String, optional+computed
- `proxmox.network.mtu` Int64, optional+computed
- `proxmox.network.vlan` Int64, optional+computed
- `proxmox.pool` String, optional+computed
- `proxmox.storage` String, optional+computed
- `proxmox.template_tags` List[basetypes.StringType], optional+computed
- `substrate` String, optional+computed

## Missing (hand-written only)


## Different

### `cluster`

- mode: hand-written `required`, generated `optional+computed`
- validators: hand-written `stringvalidator.lengthAtLeastValidator: string length must be at least 1`, generated `none`
- plan modifiers: hand-written `stringplanmodifier.requiresReplaceIfModifier: If the value of this attribute changes, Terraform will destroy and recreate the resource.`, generated `stringplanmodifier.requiresReplaceIfModifier: If the value of this attribute is configured and changes, Terraform will destroy and recreate the resource.`

### `disk_size`

- default: hand-written `value defaults to 20Gi`, generated `none`
- validators: hand-written `none`, generated `RegexMatches(^(\+|-)?(([0-9]+(\.[0-9]*)?)|(\.[0-9]+))(([KMGTPE]i)|[numkMGTPE]|([eE](\+|-)?(([0-9]+(\.[0-9]*)?)|(\.[0-9]+))))?$)`

### `gpus`

- mode: hand-written `optional`, generated `optional+computed`

### `gpus.name`

- mode: hand-written `required`, generated `optional+computed`
- validators: hand-written `none`, generated `RegexMatches(^(([a-z0-9]([-a-z0-9]*[a-z0-9])?(\.[a-z0-9]([-a-z0-9]*[a-z0-9])?)*)/)?[A-Za-z0-9]([-A-Za-z0-9_.]*[A-Za-z0-9])?$); provider.requiredInConfigValidator: must be set when the enclosing object is configured; stringvalidator.lengthAtMostValidator: string length must be at most 317`

### `instance_type`

- default: hand-written `value defaults to u1.medium`, generated `none`

### `kernel_modules.parameters`

- validators: hand-written `listvalidator.noNullValuesValidator: All values in the list must be configured`, generated `none`

### `kubelet`

- mode: hand-written `optional`, generated `optional+computed`

### `kubelet.eviction_hard_memory`

- mode: hand-written `optional`, generated `optional+computed`

### `kubelet.eviction_soft_memory`

- mode: hand-written `optional`, generated `optional+computed`

### `kubelet.kube_reserved_cpu`

- mode: hand-written `optional`, generated `optional+computed`

### `kubelet.kube_reserved_memory`

- mode: hand-written `optional`, generated `optional+computed`

### `kubelet.system_reserved_cpu`

- mode: hand-written `optional`, generated `optional+computed`

### `kubelet.system_reserved_memory`

- mode: hand-written `optional`, generated `optional+computed`

### `max_replicas`

- default: hand-written `value defaults to 10`, generated `none`

### `max_unhealthy`

- default: hand-written `value defaults to 50%`, generated `none`

### `min_replicas`

- default: hand-written `value defaults to 0`, generated `none`

### `network`

- mode: hand-written `optional`, generated `optional+computed`

### `network.name`

- mode: hand-written `required`, generated `optional+computed`

### `node_startup_timeout`

- validators: hand-written `RegexMatches(^(0|(\d+(\.\d+)?(ns|us|µs|ms|s|m|h))+)$)`, generated `RegexMatches(^(0|([0-9]+(\.[0-9]+)?(ns|us|µs|ms|s|m|h))+)$)`

### `os_image`

- mode: hand-written `optional`, generated `optional+computed`

### `os_image.builtin`

- mode: hand-written `optional`, generated `optional+computed`
- validators: hand-written `schemavalidator.ConflictsWithValidator: Ensure that if an attribute is set, these are not set: "[os_image.factory]"`, generated `none`

### `os_image.builtin.schematic_id`

- mode: hand-written `optional`, generated `optional+computed`

### `os_image.builtin.version`

- mode: hand-written `optional`, generated `optional+computed`

### `os_image.factory`

- mode: hand-written `optional`, generated `optional+computed`

### `os_image.factory.image_factory_url`

- mode: hand-written `optional`, generated `optional+computed`

### `os_image.factory.schematic_id`

- mode: hand-written `optional`, generated `optional+computed`

### `os_image.factory.version`

- mode: hand-written `optional`, generated `optional+computed`

### `resources`

- mode: hand-written `optional`, generated `optional+computed`

### `resources.cpu`

- mode: hand-written `optional`, generated `optional+computed`
- validators: hand-written `schemavalidator.AlsoRequiresValidator: Ensure that if an attribute is set, also these are set: "[<.memory]"`, generated `RegexMatches(^(\+|-)?(([0-9]+(\.[0-9]*)?)|(\.[0-9]+))(([KMGTPE]i)|[numkMGTPE]|([eE](\+|-)?(([0-9]+(\.[0-9]*)?)|(\.[0-9]+))))?$)`

### `resources.memory`

- mode: hand-written `optional`, generated `optional+computed`
- validators: hand-written `schemavalidator.AlsoRequiresValidator: Ensure that if an attribute is set, also these are set: "[<.cpu]"`, generated `RegexMatches(^(\+|-)?(([0-9]+(\.[0-9]*)?)|(\.[0-9]+))(([KMGTPE]i)|[numkMGTPE]|([eE](\+|-)?(([0-9]+(\.[0-9]*)?)|(\.[0-9]+))))?$)`

### `roles`

- mode: hand-written `optional`, generated `optional+computed`

### `route_table`

- validators: hand-written `RegexMatches(^([a-z0-9]([-a-z0-9]*[a-z0-9])?(\.[a-z0-9]([-a-z0-9]*[a-z0-9])?)*)?$); stringvalidator.anyValidator: Value must satisfy at least one of the validations: Ensure that if an attribute is set, also these are set: "[network.name]" + value must be one of: [""]; stringvalidator.lengthAtMostValidator: string length must be at most 253`, generated `RegexMatches(^([a-z0-9]([-a-z0-9]*[a-z0-9])?(\.[a-z0-9]([-a-z0-9]*[a-z0-9])?)*)?$); stringvalidator.lengthAtMostValidator: string length must be at most 253`

### `storage_class`

- default: hand-written `value defaults to replicated`, generated `none`

### `talos`

- mode: hand-written `optional`, generated `optional+computed`

### `talos.image_factory_ca`

- mode: hand-written `optional`, generated `optional+computed`

### `talos.image_factory_url`

- mode: hand-written `optional`, generated `optional+computed`

### `talos.installer_repository`

- mode: hand-written `optional`, generated `optional+computed`
- validators: hand-written `none`, generated `RegexMatches(^([A-Za-z0-9]|\[[0-9A-Fa-f:.]+\])[-A-Za-z0-9._:/@]*$)`

### `talos.registry_mirrors`

- mode: hand-written `optional`, generated `optional+computed`

### `talos.schematic_id`

- mode: hand-written `optional`, generated `optional+computed`

### `talos.sysctls`

- mode: hand-written `optional`, generated `optional+computed`
- validators: hand-written `mapvalidator.noNullValuesValidator: All values in the map must be configured`, generated `none`

### `talos.version`

- mode: hand-written `optional`, generated `optional+computed`

### `version`

- default: hand-written `value defaults to v1.35`, generated `none`

## Descriptions that differ

- `cluster`
  - hand-written: Name of the parent `cozystack_kubernetes` cluster in the same namespace this pool attaches to. A pool cannot be rewired to another cluster in place. Immutable.
  - generated: Name of the parent Kubernetes cluster (the `Kubernetes` CR) in the same namespace this node pool attaches to. Written to `cluster`. The chart default is an empty string.
- `disk_size`
  - hand-written: System disk size for each worker VM. Carries the Talos image, kubelet state, and the containerd image cache.
  - generated: System disk size for the worker VM. Written to `diskSize`. The chart default is `20Gi`.
- `gpus`
  - hand-written: GPUs to attach to each node (the NVIDIA driver needs at least 4 GiB of memory).
  - generated: List of GPUs to attach (NVIDIA driver requires at least 4 GiB RAM). Written to `gpus`.
- `gpus.name`
  - hand-written: GPU resource name, such as `nvidia.com/AD102GL_L40S`.
  - generated: Name of GPU, such as "nvidia.com/AD102GL_L40S". Written to `gpus.name`.
- `instance_type`
  - hand-written: Virtual machine instance type.
  - generated: KubeVirt instance type that sizes each worker VM when `resources` is not set. Written to `instanceType`. The chart default is `u1.medium`.
- `kernel_modules`
  - hand-written: Kernel modules listed for every worker to load, written to `kernelModules` and emitted as Talos `machine.kernel.modules`. Unset, the key is left out of the spec, and the chart lists `nvidia` (with `NVreg_NvLinkDisable=1`), `nvidia_uvm`, `nvidia_drm`, and `nvidia_modeset` on a pool whose `gpus` names an `nvidia.com/` resource and none on any other pool. A list replaces that choice, so `[]` lists none even there. A change to the resulting module list rolls the pool's workers.
  - generated: Kernel modules loaded on every worker in this pool, emitted as Talos `machine.kernel.modules`. Written to `kernelModules`.
- `kernel_modules.name`
  - hand-written: Module name as `modprobe` takes it, such as `nvidia_uvm`.
  - generated: Module name as `modprobe` takes it, e.g. Written to `kernelModules.name`.
- `kernel_modules.parameters`
  - hand-written: Module parameters, each a bare `key=value` string.
  - generated: Module parameters, each as a bare `key=value` string. Written to `kernelModules.parameters`.
- `kubelet`
  - hand-written: Kubelet resource reservations, written to `kubelet`. Every field is left out of the spec unless set.
  - generated: Kubelet resource reservations for this pool. Written to `kubelet`.
- `kubelet.eviction_hard_memory`
  - hand-written: Hard memory eviction threshold, absolute (`200Mi`) or a percentage (`7%`).
  - generated: Hard eviction threshold for memory (absolute like 200Mi or percentage like 7%). Written to `kubelet.evictionHardMemory`. The chart default is `7%`.
- `kubelet.eviction_soft_memory`
  - hand-written: Soft memory eviction threshold, absolute (`1Gi`) or a percentage (`10%`).
  - generated: Soft eviction threshold for memory (absolute like 1Gi or percentage like 10%). Written to `kubelet.evictionSoftMemory`. The chart default is `10%`.
- `kubelet.kube_reserved_cpu`
  - hand-written: CPU reserved for kubelet and the container runtime.
  - generated: CPU reserved for kubelet and container runtime. Written to `kubelet.kubeReservedCpu`.
- `kubelet.kube_reserved_memory`
  - hand-written: Memory reserved for kubelet and the container runtime.
  - generated: Memory reserved for kubelet and container runtime. Written to `kubelet.kubeReservedMemory`.
- `kubelet.system_reserved_cpu`
  - hand-written: CPU reserved for the host OS.
  - generated: CPU reserved for host OS. Written to `kubelet.systemReservedCpu`.
- `kubelet.system_reserved_memory`
  - hand-written: Memory reserved for the host OS.
  - generated: Memory reserved for host OS. Written to `kubelet.systemReservedMemory`.
- `log_serial_console`
  - hand-written: Whether to stream each worker VM's guest serial console into a `guest-console-log` container readable with `kubectl logs`, written to `logSerialConsole`. Chart default: `false`.
  - generated: Stream each worker VM's guest serial console into a `guest-console-log` container beside virt-launcher, readable with `kubectl logs`. Written to `logSerialConsole`. The chart default is `false`.
- `max_node_provision_time`
  - hand-written: How long the cluster-autoscaler waits for a new worker to register as a node, written to `maxNodeProvisionTime`. A duration such as `30m` or `1h30m`. Chart default: `30m`.
  - generated: How long the cluster-autoscaler waits for a newly created worker to register as a Node before it treats that machine as long-unregistered. Written to `maxNodeProvisionTime`. The chart default is `30m`.
- `max_replicas`
  - hand-written: Maximum number of nodes in the pool; the cluster-autoscaler ceiling.
  - generated: Maximum number of replicas in this pool. Written to `maxReplicas`. The chart default is `10`.
- `max_unavailable`
  - hand-written: How many workers a rollout may remove before their replacements are up, written to `maxUnavailable`. Unset, the key is left out of the spec.
  - generated: Workers a rollout (instance type, image or version change) may remove before their replacement is up. Written to `maxUnavailable`.
- `max_unhealthy`
  - hand-written: How many of the pool's nodes may be unhealthy before remediation pauses, as a percentage (`50%`) or a bare integer (`1`). Drop to `0%` once the pool is stable.
  - generated: Maximum number of unhealthy nodes tolerated in this pool before remediation is paused. Written to `maxUnhealthy`. The chart default is `50%`.
- `min_replicas`
  - hand-written: Minimum number of nodes in the pool; the cluster-autoscaler floor.
  - generated: Minimum number of replicas in this pool. Written to `minReplicas`. The chart default is `0`.
- `name`
  - hand-written: Node pool name (`metadata.name`). Must be `<cluster>-<pool>`, where `<cluster>` matches the `cluster` attribute and `<pool>` names the pool — `demo-md1` for pool `md1` of cluster `demo`. Immutable.
  - generated: KubernetesNodes name (`metadata.name`). Immutable.
- `network`
  - hand-written: Cozyplane VPC of the pool's worker VMs, written to `network`. A pool of a cluster in a VPC has to set it, naming that VPC.
  - generated: Joins this pool's worker VMs to a cozyplane VPC. Written to `network`.
- `network.name`
  - hand-written: Name of the VirtualPrivateCloud in the pool's namespace, without the `virtualprivatecloud-` prefix, written to `network.name`.
  - generated: Name of the VirtualPrivateCloud (without the "virtualprivatecloud-" prefix) in this namespace. Written to `network.name`.
- `node_startup_timeout`
  - hand-written: How long a machine may take to reach `Ready` before it counts as unhealthy, written to `nodeStartupTimeout`. A duration such as `20m` or `1h30m`. Chart default: `20m`.
  - generated: Maximum time a Machine is allowed to spend reaching the Ready condition before it is remediated. Written to `nodeStartupTimeout`. The chart default is `20m`.
- `os_image`
  - hand-written: Worker OS image source, written to `osImage`. Unset, the key is left out of the spec. `builtin` is written to `osImage.builtin` and `factory` to `osImage.factory`; the two exclude each other, and a source set empty, `builtin = {}` included, is still written.
  - generated: Worker OS image source for this pool. Written to `osImage`.
- `os_image.builtin`
  - hand-written: Golden-image source, written to `osImage.builtin`.
  - generated: Clone a golden image from the worker image catalog. Written to `osImage.builtin`.
- `os_image.builtin.schematic_id`
  - hand-written: Talos schematic, written to `osImage.builtin.schematicID`. Unset, the key is left out of the spec; the chart default is the pool's Talos schematic.
  - generated: Talos schematic ID of the golden to clone. Written to `osImage.builtin.schematicID`.
- `os_image.builtin.version`
  - hand-written: Talos release, written to `osImage.builtin.version`. Unset, the key is left out of the spec; the chart default is the pool's Talos release.
  - generated: Talos version of the golden to clone. Written to `osImage.builtin.version`.
- `os_image.factory`
  - hand-written: Image-factory source, written to `osImage.factory`.
  - generated: Import from an Image Factory / mirror (default). Written to `osImage.factory`.
- `os_image.factory.image_factory_url`
  - hand-written: Image Factory base URL, written to `osImage.factory.imageFactoryURL`. Unset, the key is left out of the spec; the chart default is the pool's Talos image factory. No trailing slash.
  - generated: Base URL of the Image Factory serving the boot raw image. Written to `osImage.factory.imageFactoryURL`.
- `os_image.factory.schematic_id`
  - hand-written: Talos schematic, written to `osImage.factory.schematicID`. Unset, the key is left out of the spec; the chart default is the pool's Talos schematic.
  - generated: Talos schematic ID. Written to `osImage.factory.schematicID`.
- `os_image.factory.version`
  - hand-written: Talos release, written to `osImage.factory.version`. Unset, the key is left out of the spec; the chart default is the pool's Talos release.
  - generated: Talos version. Written to `osImage.factory.version`.
- `pod_cpu_limit`
  - hand-written: CPU limit for each worker VM's virt-launcher `compute` container, written to `podCpuLimit`. Unset, the key is left out of the spec.
  - generated: CPU limit for the worker VM's virt-launcher `compute` container, which is the ceiling the guest vCPU threads, the QEMU emulator thread and the IO threads share. Written to `podCpuLimit`.
- `pod_cpu_request`
  - hand-written: CPU request for each worker VM's virt-launcher `compute` container, written to `podCpuRequest`. Unset, the key is left out of the spec.
  - generated: CPU request for the worker VM's virt-launcher `compute` container, which is what the scheduler reserves for a worker on its host and what weights it against neighbours on a contended one. Written to `podCpuRequest`.
- `ready_false_timeout`
  - hand-written: How long a worker node may report `Ready=False` before its machine counts as unhealthy, written to `readyFalseTimeout`. A duration such as `30m` or `1h30m`. Chart default: `10m`.
  - generated: How long a worker Node may report `Ready=False` before the MachineHealthCheck remediates the Machine. Written to `readyFalseTimeout`. The chart default is `10m`.
- `ready_unknown_timeout`
  - hand-written: How long a worker node may report `Ready=Unknown` before its machine counts as unhealthy, written to `readyUnknownTimeout`. A duration such as `30m` or `1h30m`. Chart default: `5m`.
  - generated: How long a worker Node may report `Ready=Unknown` before the MachineHealthCheck remediates the Machine, which for a KubeVirt worker means deleting the VM. Written to `readyUnknownTimeout`. The chart default is `5m`.
- `resources`
  - hand-written: Explicit CPU and memory per node, replacing `instance_type` sizing. Set both fields or neither — setting only one is rejected when the pool renders.
  - generated: Explicit CPU and memory for each worker node, as an alternative to `instanceType` sizing. Written to `resources`.
- `resources.cpu`
  - hand-written: CPU available to each node (quantity, e.g. `4`). Requires `memory`.
  - generated: Number of vCPU cores for each worker VM, as a whole number such as `2`. Written to `resources.cpu`.
- `resources.memory`
  - hand-written: Memory available to each node (quantity, e.g. `8Gi`). Requires `cpu`.
  - generated: Memory (RAM) available. Written to `resources.memory`.
- `roles`
  - hand-written: Node roles. Each role `r` labels the pool's nodes `node-role.kubernetes.io/<r>`; use `["ingress-nginx"]` for a pool hosting the tenant ingress controller.
  - generated: List of node roles. Written to `roles`.
- `route_table`
  - hand-written: Name of a cozyplane RouteTable in the VPC's namespace for the pool's worker VMs, written to `routeTable`. A named table requires `network`. Chart default: empty.
  - generated: Name of a cozyplane RouteTable in the VPC's namespace that routes this pool's worker VMs. Written to `routeTable`. The chart default is an empty string.
- `storage_class`
  - hand-written: StorageClass for the worker node system disks. Worker VMs live-migrate, so the class must serve ReadWriteMany volumes — prefer a replicated, DRBD-backed class. Changing a configured value replaces the pool: an existing volume is never migrated to another class.
  - generated: StorageClass for the worker node system disk. Written to `storageClass`. The chart default is `replicated`.
- `talos`
  - hand-written: Talos worker configuration for this pool. Every field is left out of the spec unless set.
  - generated: Talos worker image configuration for this pool. Written to `talos`.
- `talos.image_factory_ca`
  - hand-written: Complete PEM certificate block(s), written to `talos.imageFactoryCA`.
  - generated: Complete PEM certificate block(s) CDI must trust when importing this pool's worker OS disk image over HTTPS — the no-osImage default and `osImage.factory` path. Written to `talos.imageFactoryCA`. The chart default is an empty string.
- `talos.image_factory_url`
  - hand-written: Base URL of the Talos Image Factory, written to `talos.imageFactoryURL`. No trailing slash.
  - generated: Default base URL of the Talos Image Factory that serves the worker OS disk image (the `openstack-amd64.raw.xz` raw artifact streamed in by CDI over HTTP). Written to `talos.imageFactoryURL`. The chart default is `https://factory.talos.dev`.
- `talos.installer_repository`
  - hand-written: OCI repository prefix for the Talos installer image, written to `talos.installerRepository` and resolved as `<installer_repository>/<schematic>:<release>` for the schematic and release the pool resolves, an `os_image` override included. No trailing slash.
  - generated: OCI repository prefix for the Talos installer image, written into the worker machine config as `machine.install.image`. Written to `talos.installerRepository`. The chart default is `factory.talos.dev/installer`.
- `talos.registry_mirrors`
  - hand-written: Talos `machine.registries.mirrors` for the workers, as a JSON object keyed by registry host, written to `talos.registryMirrors`, such as `jsonencode({ "ghcr.io" = { endpoints = ["https://mirror.example.com"] } })`.
  - generated: Talos `machine.registries.mirrors` passthrough for worker nodes: a map of upstream registry host to `{ endpoints: [ ... Written to `talos.registryMirrors`.
- `talos.schematic_id`
  - hand-written: Talos image-factory schematic ID, written to `talos.schematicID`.
  - generated: Talos image-factory schematic ID. Written to `talos.schematicID`. The chart default is `ce4c980550dd2ab1b17bbf2b08801c7eb59418eafe8f279833297925d67c7515`.
- `talos.sysctls`
  - hand-written: Sysctl overrides, written to `talos.sysctls` and rendered into Talos `machine.sysctls` on this pool's workers, such as `{ "user.max_user_namespaces" = "11255" }`. Adding, changing, or removing an override rolls the pool's workers.
  - generated: Sysctl overrides rendered into Talos `machine.sysctls` on this pool's guest workers only. Written to `talos.sysctls`.
- `talos.version`
  - hand-written: Talos release, written to `talos.version`.
  - generated: Default Talos release for this pool's worker OS image and for the installer image written into the worker machine config. Written to `talos.version`. The chart default is `v1.13.12`.
- `version`
  - hand-written: Kubernetes major.minor version the pool joins. It must not be ahead of the parent cluster's version, and may lag it during a rolling upgrade: bump the parent first, then each pool. It must also satisfy the Talos/Kubernetes support matrix against `talos.version`, and against the release `os_image` pins when it pins one.
  - generated: Kubernetes major.minor version the pool joins. Written to `version`; one of `v1.35`, `v1.34`, `v1.33`, `v1.32`, `v1.31`. The chart default is `v1.35`.
