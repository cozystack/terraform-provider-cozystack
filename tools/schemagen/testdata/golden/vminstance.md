# vminstance: hand-written vs generated resource schema

| Identical | Description only | Different | Added | Missing |
| --- | --- | --- | --- | --- |
| 7 | 2 | 25 | 6 | 2 |

## Added (in the API, not modelled by hand)

- `firmware` SingleNested, optional+computed
- `firmware.bootloader` String, optional+computed
- `firmware.efi_persistent` Bool, optional+computed
- `firmware.secure_boot` Bool, optional+computed
- `subnets` ListNested, optional+computed
- `subnets.name` String, optional+computed

## Missing (hand-written only)

- `ip_address` String, computed
- `ip_addresses` List[basetypes.StringType], computed

## Different

### `cloud_init`

- default: hand-written `value defaults to `, generated `none`

### `cloud_init_seed`

- default: hand-written `value defaults to `, generated `none`

### `cpu_model`

- default: hand-written `value defaults to `, generated `none`
- validators: hand-written `none`, generated `RegexMatches(^([A-Za-z0-9][-A-Za-z0-9_.+]*)?$); stringvalidator.lengthAtMostValidator: string length must be at most 128`

### `disks`

- mode: hand-written `optional`, generated `optional+computed`

### `disks.boot_order`

- mode: hand-written `optional`, generated `optional+computed`

### `disks.bus`

- mode: hand-written `optional`, generated `optional+computed`
- validators: hand-written `none`, generated `RegexMatches(^[a-z0-9]*$); stringvalidator.lengthAtMostValidator: string length must be at most 16`

### `disks.name`

- mode: hand-written `required`, generated `optional+computed`
- validators: hand-written `none`, generated `RegexMatches(^[a-z0-9]([-a-z0-9]*[a-z0-9])?$); provider.requiredInConfigValidator: must be set when the enclosing object is configured; stringvalidator.lengthAtMostValidator: string length must be at most 63`

### `external`

- default: hand-written `value defaults to false`, generated `none`

### `external_allow_icmp`

- default: hand-written `value defaults to true`, generated `none`

### `external_method`

- default: hand-written `value defaults to PortList`, generated `none`

### `external_ports`

- default: hand-written `value defaults to [22]`, generated `none`

### `gpus`

- mode: hand-written `optional`, generated `optional+computed`

### `gpus.name`

- mode: hand-written `required`, generated `optional+computed`
- validators: hand-written `none`, generated `RegexMatches(^(([a-z0-9]([-a-z0-9]*[a-z0-9])?(\.[a-z0-9]([-a-z0-9]*[a-z0-9])?)*)/)?[A-Za-z0-9]([-A-Za-z0-9_.]*[A-Za-z0-9])?$); provider.requiredInConfigValidator: must be set when the enclosing object is configured; stringvalidator.lengthAtMostValidator: string length must be at most 317`

### `instance_profile`

- default: hand-written `value defaults to ubuntu`, generated `none`
- validators: hand-written `none`, generated `RegexMatches(^([a-z0-9]([-a-z0-9]*[a-z0-9])?(\.[a-z0-9]([-a-z0-9]*[a-z0-9])?)*)?$); stringvalidator.lengthAtMostValidator: string length must be at most 253`

### `instance_type`

- default: hand-written `value defaults to u1.medium`, generated `none`
- validators: hand-written `none`, generated `RegexMatches(^([a-z0-9]([-a-z0-9]*[a-z0-9])?(\.[a-z0-9]([-a-z0-9]*[a-z0-9])?)*)?$); stringvalidator.lengthAtMostValidator: string length must be at most 253`

### `networks`

- mode: hand-written `optional`, generated `optional+computed`

### `networks.name`

- mode: hand-written `required`, generated `optional+computed`
- validators: hand-written `none`, generated `RegexMatches(^([a-z0-9]([-a-z0-9]*[a-z0-9])?(\.[a-z0-9]([-a-z0-9]*[a-z0-9])?)*)?$); stringvalidator.lengthAtMostValidator: string length must be at most 253`

### `resources`

- mode: hand-written `optional`, generated `optional+computed`

### `resources.cpu`

- mode: hand-written `optional`, generated `optional+computed`
- validators: hand-written `none`, generated `RegexMatches(^(\+|-)?(([0-9]+(\.[0-9]*)?)|(\.[0-9]+))(([KMGTPE]i)|[numkMGTPE]|([eE](\+|-)?(([0-9]+(\.[0-9]*)?)|(\.[0-9]+))))?$)`

### `resources.memory`

- mode: hand-written `optional`, generated `optional+computed`
- validators: hand-written `none`, generated `RegexMatches(^(\+|-)?(([0-9]+(\.[0-9]*)?)|(\.[0-9]+))(([KMGTPE]i)|[numkMGTPE]|([eE](\+|-)?(([0-9]+(\.[0-9]*)?)|(\.[0-9]+))))?$)`

### `resources.sockets`

- mode: hand-written `optional`, generated `optional+computed`
- validators: hand-written `none`, generated `RegexMatches(^(\+|-)?(([0-9]+(\.[0-9]*)?)|(\.[0-9]+))(([KMGTPE]i)|[numkMGTPE]|([eE](\+|-)?(([0-9]+(\.[0-9]*)?)|(\.[0-9]+))))?$)`

### `route_table`

- validators: hand-written `RegexMatches(^([a-z0-9]([-a-z0-9]*[a-z0-9])?(\.[a-z0-9]([-a-z0-9]*[a-z0-9])?)*)?$); provider.routeTableNeedsNetwork: a named table requires an entry in `networks`; stringvalidator.lengthAtMostValidator: string length must be at most 253`, generated `RegexMatches(^([a-z0-9]([-a-z0-9]*[a-z0-9])?(\.[a-z0-9]([-a-z0-9]*[a-z0-9])?)*)?$); stringvalidator.lengthAtMostValidator: string length must be at most 253`

### `run_strategy`

- default: hand-written `value defaults to Always`, generated `none`

### `scheduling_class`

- mode: hand-written `optional`, generated `optional+computed`
- validators: hand-written `stringvalidator.lengthBetweenValidator: string length must be between 1 and 63`, generated `stringvalidator.lengthAtMostValidator: string length must be at most 63`

### `ssh_keys`

- mode: hand-written `optional`, generated `optional+computed`

## Descriptions that differ

- `cloud_init`
  - hand-written: Cloud-init user data.
  - generated: Cloud-init user data. Written to `cloudInit`. The chart default is an empty string.
- `cloud_init_seed`
  - hand-written: Seed string used to generate the SMBIOS UUID for the VM.
  - generated: Seed string to generate SMBIOS UUID for the VM. Written to `cloudInitSeed`. The chart default is an empty string.
- `cpu_model`
  - hand-written: CPU model exposed inside the VM.
  - generated: Model specifies the CPU model inside the VMI. Written to `cpuModel`. The chart default is an empty string.
- `disks`
  - hand-written: Disks to attach.
  - generated: List of disks to attach. Written to `disks`.
- `disks.boot_order`
  - hand-written: Boot priority of the disk, `1` tried first, written to `bootOrder`. Unset, the key is not sent and the chart uses the disk's position in `disks`, the first disk getting `1`. The chart refuses to render two disks with the same effective boot order.
  - generated: Boot priority of the disk, 1 being tried first. Written to `disks.bootOrder`.
- `disks.bus`
  - hand-written: Disk bus type (e.g. `sata`, `virtio`).
  - generated: Disk bus type (e.g. Written to `disks.bus`.
- `disks.name`
  - hand-written: Disk name (references a `cozystack_vmdisk`).
  - generated: Disk name. Written to `disks.name`.
- `external`
  - hand-written: Enable external access from outside the cluster.
  - generated: Enable external access from outside the cluster. Written to `external`. The chart default is `false`.
- `external_allow_icmp`
  - hand-written: Accept ICMP traffic to the VM in PortList mode (preserves ping and PMTU discovery).
  - generated: Whether to accept ICMP traffic to the VM in PortList mode (preserves ping and PMTU discovery). Written to `externalAllowICMP`. The chart default is `true`.
- `external_method`
  - hand-written: Method to pass through traffic to the VM (`PortList` or `WholeIP`).
  - generated: Method to pass through traffic to the VM. Written to `externalMethod`; one of `PortList`, `WholeIP`. The chart default is `PortList`.
- `external_ports`
  - hand-written: Ports to forward from outside the cluster.
  - generated: Ports to forward from outside the cluster. Written to `externalPorts`. The chart default is `[22]`.
- `gpus`
  - hand-written: GPUs to attach (NVIDIA driver requires at least 4 GiB RAM).
  - generated: List of GPUs to attach (NVIDIA driver requires at least 4 GiB RAM). Written to `gpus`.
- `gpus.name`
  - hand-written: GPU resource name.
  - generated: The name of the GPU resource to attach. Written to `gpus.name`.
- `instance_profile`
  - hand-written: Virtual machine preferences profile.
  - generated: Virtual Machine preferences profile. Written to `instanceProfile`. The chart default is `ubuntu`.
- `instance_type`
  - hand-written: Virtual machine instance type.
  - generated: Virtual Machine instance type. Written to `instanceType`. The chart default is `u1.medium`.
- `name`
  - hand-written: VMInstance instance name (`metadata.name`). Immutable.
  - generated: VMInstance name (`metadata.name`). Immutable.
- `netplan_dhcp`
  - hand-written: Whether to supply cloud-init network-data that requests DHCP on every `en*` and `eth*` interface, written to `netplanDhcp`; leave it off for a guest not rendered by netplan. On a VM with neither `cloud_init` nor `ssh_keys`, `true` adds a cloud-init disk. Unset, the key is left out of every request and the value the server applies is read back. Removing a configured value plans no change: the spec keeps it until an update made for another reason leaves it out.
  - generated: Supply cloud-init network-data that requests DHCP on every `en*` and `eth*` interface and keeps the DNS search domains DHCP offers. Written to `netplanDhcp`. The chart default is `false`.
- `networks`
  - hand-written: Networks to attach the VM to.
  - generated: Networks to attach the VM to. Written to `networks`.
- `networks.name`
  - hand-written: Network attachment name.
  - generated: Network attachment name. Written to `networks.name`.
- `resources`
  - hand-written: Explicit CPU, memory, and socket configuration.
  - generated: Resource configuration for the virtual machine. Written to `resources`.
- `resources.cpu`
  - hand-written: Number of CPU cores allocated.
  - generated: Number of CPU cores allocated, as a positive whole number such as `2`. Written to `resources.cpu`.
- `resources.memory`
  - hand-written: Amount of memory allocated.
  - generated: Amount of memory allocated, as a quantity of at least `1M` such as `8Gi`. Written to `resources.memory`.
- `resources.sockets`
  - hand-written: Number of CPU sockets (vCPU topology).
  - generated: Number of CPU sockets (vCPU topology), as a positive whole number such as `1`. Written to `resources.sockets`.
- `route_table`
  - hand-written: Name of a cozyplane RouteTable in the VM's namespace, written to `routeTable`. The plan refuses a named table unless `networks` has an entry, and the chart refuses to render one without the cozyplane networking variant. Unset, the key is left out of every request and the value the server applies is read back. Removing a configured value plans no change: the spec keeps it until an update made for another reason leaves it out.
  - generated: Name of a cozyplane RouteTable in the VM's namespace that routes the VM's traffic. Written to `routeTable`. The chart default is an empty string.
- `run_strategy`
  - hand-written: Requested running state of the VM instance. `wait_for_ready` waits for an address under the strategies that start a guest themselves (`Always`, `RerunOnFailure`, `Once`); a guest that exits before its address is read keeps the wait going until `wait_timeout`.
  - generated: Requested running state of the VirtualMachineInstance. Written to `runStrategy`; one of `Always`, `Halted`, `Manual`, `RerunOnFailure`, `Once`. The chart default is `Always`.
- `scheduling_class`
  - hand-written: SchedulingClass (`cozystack_scheduling_class`) written to the application's `schedulingClass`, for its pods to use in place of the tenant's class. An unset value is left out of every request; without an installation default for it, the server's empty default reads back as null. Cozystack decides which class the pods actually get and may reject or override this value.
  - generated: Name of a SchedulingClass CR (cluster-scoped, group cozystack.io) used in place of the tenant's for this application's pods. Written to `schedulingClass`. The chart default is an empty string.
- `ssh_keys`
  - hand-written: SSH public keys for authentication.
  - generated: List of SSH public keys for authentication. Written to `sshKeys`.
