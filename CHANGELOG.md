# Changelog

## Unreleased

Tracks the Cozystack API at v1.8.0 (`apps.cozystack.io`), jumping straight from the 1.6 line; the 1.7 line is skipped.

The pinned API also adds a `Valkey` kind and optional fields on several existing kinds; the provider does not model all of them yet. An update replaces the whole spec, so a value set outside Terraform on one of those fields is dropped by the next apply that changes the object.

### Features

- `scheduling_class` on `bucket`, `clickhouse`, `foundationdb`, `harbor`, `kafka`, `kubernetes`, `mariadb`, `mongodb`, `nats`, `openbao`, `opensearch`, `postgres`, `qdrant`, `rabbitmq`, `redis`, `tcpbalancer`, `vmdisk`, `vminstance`, and `vpn` (resources and data sources): written to the application's `schedulingClass`, a SchedulingClass for its pods in place of the tenant's. It has no provider-side default; while unset, the key stays out of the spec. Cozystack decides which class the pods actually get and may reject or override the value. An object created while an installation default sets its scheduling class reads that class on the next refresh, and the plan then shows its removal. Applying that plan drops the class, because installation defaults apply only on create. Set `scheduling_class` in the configuration to keep it.
- `cozystack_tenant`: new `allowed_scheduling_classes` attribute, also on the data source: written to the tenant's `allowedSchedulingClasses`, the SchedulingClasses its applications may select. While unset, the key stays out of the spec. Cozystack decides which list actually applies. A tenant created while an installation default sets its allowed classes reads that list on the next refresh, and the plan then shows its removal. Applying that plan drops the list, because installation defaults apply only on create. Set `allowed_scheduling_classes` in the configuration to keep it.
- `cozystack_tenant`: new `tracing_central` attribute (default `false`), also on the data source. It sends the tenant's traces to the shared VictoriaTraces store in `tenant-root` instead of a per-tenant backend, and needs `monitoring = true` on the tenant and `tenant-root` hosting the store.
- `cozystack_kafka`: new `users` attribute, also on the data source: the SCRAM-SHA-512 users the external listener accepts, keyed by user name. Leaving it unset keeps the users the instance already has, including ones added outside Terraform; `users = {}` removes them all.
- `cozystack_redis`: new `tls` block (`enabled`, `auth_clients`), also on the data source. When the block is unset, the provider writes back the values in state.
- `cozystack_foundationdb`: new `version` attribute (`v7.4`, `v7.3`), also on the data source, with no provider-side default. When it is unset, the server default `v7.3` applies on create, and an update writes back the version in state. The FoundationDB operator refuses to move a cluster to an older minor version.
- `cozystack_kubernetes_nodes`: new `max_node_provision_time`, `ready_unknown_timeout`, and `ready_false_timeout` attributes, also on the data source: how long the cluster-autoscaler waits for a new worker to register, and how long a worker may report `Ready=Unknown` or `Ready=False` before it is remediated. A pool that never sets them takes the chart defaults, `30m`, `5m`, and `10m`.
- `cozystack_kubernetes_nodes`: new `log_serial_console` attribute, also on the data source, which streams each worker VM's serial console into a container readable with `kubectl logs`. Changing it rolls the pool's workers. The chart default is `false`. Removing a configured `true` plans no change: the console log stays on until the pool's next update for another reason, which turns it off and rolls the workers.
- `cozystack_kubernetes_nodes`: new `pod_cpu_limit` and `pod_cpu_request` attributes, also on the data source, for the CPU limit and request of each worker VM's virt-launcher pod. Both need a pool sized by `resources`, and changing either rolls the pool's workers. A limit set alone also raises the request to it, which is what the request attribute is there to prevent. Unset, neither key is sent and KubeVirt's own derivation applies.
- `cozystack_kubernetes_nodes`: new `max_unavailable` attribute, also on the data source: how many workers a rollout may remove before their replacements are up. Set `1` on a pool without room for one extra VM, where the chart's `0` stalls the rollout. Unset, the key is not sent and the chart picks `0`, or `1` on a pool with `gpus`.
- `cozystack_kubernetes_nodes`: new `network` block and `route_table` attribute, also on the data source, which join the pool's workers to a cozyplane VPC and name the RouteTable that routes them. `network.name` must name the VPC of the parent cluster's control plane, and a named `route_table` requires `network`; setting or changing either rolls the pool's workers. Unset, `network` is not sent and `route_table` reads back empty, which leaves a pool in a VPC on that VPC's default table. Removing a configured `route_table` plans no change; the pool moves back to the VPC's default table, rolling its workers, on its next update for another reason.
- `cozystack_kubernetes_nodes`: new `kernel_modules` attribute, also on the data source: the kernel modules every worker loads, each a `name` with optional `parameters`. Unset leaves the choice to the chart, which loads the NVIDIA modules on a pool with an `nvidia.com/*` GPU; `[]` loads nothing, even there. A change to the modules a pool loads rolls its workers.
- `cozystack_kubernetes_nodes`: new `os_image` block, also on the data source, which picks where workers get their OS image: `builtin` clones a golden image from the worker image catalog, and `factory` keeps the HTTP import with the pool's own factory URL, schematic, or version. The two exclude each other, and an empty source is still a request: `builtin = {}` clones the golden for the pool's Talos schematic and release. A change that resolves to a different image re-images the pool's workers.
- `cozystack_kubernetes_nodes`: the `talos` block gains `image_factory_ca`, `sysctls`, and `registry_mirrors` (a JSON object), also on the data source: the CA bundle trusted when workers import their OS image from a factory under an internal CA, sysctl overrides on the workers, and Talos registry mirrors. Like the other `talos` fields, each follows the chart unless set. A change to the sysctls or the mirrors rolls the pool's workers, and so does setting or clearing the CA on a pool that imports its image over HTTP.
- `cozystack_kubernetes`: new `network` block with `name`, also on the data source, written to the cluster's `network.name`: the cozyplane VPC to run the cluster in. Unset, the key is not sent. The chart refuses to render a later change to it, adding or removing it included, and the release stays failed until the value is put back, so set it when the cluster is created. A cluster put in a VPC outside Terraform plans the removal of `network` until the configuration names it.
- `cozystack_kubernetes`: new `etcd` block with `replicas`, also on the data source, written to the cluster's `etcd.replicas`: the member count of the cluster's own etcd, `1` or `3`. Unset, the key is left out of every request and the value the server applies is read back, so an update made while it is unset puts the spec back on the default `3`. A cluster on its tenant's shared etcd ignores it.
- `cozystack_bucket`: new `ui` attribute, also on the data source, written to the bucket's `ui`: whether to deploy its s3manager web UI with its Service and its Ingress or HTTPRoute. Unset, the key is left out of every request and the value the server applies is read back. Removing a configured value plans no change: the spec keeps it until an update made for another reason puts it back on `true`.
- `cozystack_bucket`: new `public_read` attribute, also on the data source, written to the bucket's `publicRead`: whether to serve its objects to anyone without credentials, who can read objects but cannot list the bucket or write to it. The chart refuses to render it while `users` has an entry named `public-read`. Unset, the key is left out of every request and the value the server applies is read back. Removing a configured value plans no change, and the objects stay public until an update made for another reason puts the spec back on `false`; set `false` to stop serving them at once.
- `cozystack_bucket`: new `locking_default_retention` attribute, also on the data source, written to the bucket's `lockingDefaultRetention`: with `locking = true`, whether to provision the bucket from the `-lock` BucketClass and its default retention rather than from `-lock-noretention`, which sets none. The API documents it as read at creation only. Unset, the key is left out on create and the value the server applies is read back; every later update writes that value back.
- `cozystack_vminstance`: new `boot_order` attribute on `disks` entries, also on the data source, written to the disk's `bootOrder`, `1` tried first. Unset, the key is not sent and the chart uses the disk's position in `disks`. The chart refuses to render two disks with the same effective boot order.
- `cozystack_vminstance`: new `netplan_dhcp` attribute, also on the data source, written to the VM's `netplanDhcp`: whether to supply cloud-init network-data that requests DHCP on every `en*` and `eth*` interface, which a netplan guest needs to address a secondary network such as a VPC subnet. Leave it off for guests not rendered by netplan, which then lose DHCP on every interface. Turning it on for a VM with neither `cloud_init` nor `ssh_keys` adds a cloud-init disk, and the guest's next boot then runs as a first boot. Unset, the key is left out of every request and the value the server applies is read back. Removing a configured value plans no change: the spec keeps it until an update made for another reason puts it back on `false`.
- `cozystack_vminstance`: new `route_table` attribute, also on the data source, written to the VM's `routeTable`: the cozyplane RouteTable that routes the VM's traffic, empty for the VPC's default table. A named table requires `networks` and the cozyplane networking variant. Unset, the key is left out of every request and the value the server applies is read back. Removing a configured value plans no change: the spec keeps it until an update made for another reason puts it back on the empty default.
- `cozystack_harbor`: new `management_whitelist` attribute, also on the data source, written to `managementWhitelist`: the IP addresses or CIDR ranges allowed to reach the Harbor web portal and API. An empty list adds no restriction of its own. Unset, the key is left out of every request and the value the server applies is read back. Removing a configured list plans no change: the spec keeps it until an update made for another reason puts it back on the empty default; set `[]` to clear it now.
- `cozystack_harbor`: new `nginx`, `portal`, `core` and `registry` blocks, also on the data source, each holding a `replicas` count (1 to 2147483647) written to the block's `replicas`. The other settings of the `core` and `registry` blocks are not modelled. Unset, a count is left out of every request and the value the server applies is read back. Removing a configured count plans no change: the spec keeps it until an update made for another reason puts it back on the default `1`; set `1` to go back now.
- `cozystack_openbao`: new `seal` block, also on the data source, written to `seal`, for a `static` auto-unseal seal and its key rotation. Unset on create, a field is left out and the value the server applies is read back. Once the instance exists, a seal field the configuration leaves out keeps its stored value, so an update made for another reason neither moves a `static` instance back to the `shamir` default, which the chart refuses to render, nor drops a previous key that data is still wrapped with; set the previous pair to `""` to remove it. `allow_migration` follows its default instead: removing a configured value plans no change until an update made for another reason puts it back on `false`.
- `cozystack_vpc`: new `allow_subnets` attribute on each `subnets` entry, also on the data source, written to the subnet's `allowSubnets`: source CIDRs admitted into the subnet in addition to its own. While unset, the key is left out of the spec and the data source reads it back as null. A subnet that already has `allowSubnets` set outside Terraform reads it on the next refresh, and the plan then shows its removal; set `allow_subnets` in the configuration to keep it.
- `cozystack_postgres`: new `flavor` attribute (`postgresql` or `postgis`), also on the data source, written to the spec's `flavor`. It has no provider-side default: while unset on create, the key stays out of the spec and the value the server applies is read back, and once the instance exists an unset attribute keeps the value in state. A change on an existing instance is written to the spec, but the chart refuses to render it.

### Fixes

- `cozystack_tenant`: `gateway` defaults to `false` and is always written, and the data source reports `false` rather than null for a tenant that never set it. Cozystack v1.8.0 made the field a plain boolean with that default and returns it on every read, so the provider's old handling of an unset attribute, leaving the key out and keeping null in state, failed the apply with an inconsistent result. A tenant that never set the attribute plans no change after the upgrade.
- `cozystack_kubernetes_nodes`: `node_startup_timeout` no longer carries a provider-side `10m` default. It matched the chart up to Cozystack v1.6, but v1.7.0 raised the chart default to `20m`, and the provider kept writing `10m` into every pool that left the attribute unset. Unset now leaves the key out of the spec, and the value the server applies is read back into state. A pool created by an earlier provider version without the attribute holds `10m` in both its state and its spec, and the upgrade alone plans no change for it. The first apply that updates such a pool for any other reason plans `node_startup_timeout` as `"10m" -> (known after apply)` and moves the pool to the chart's `20m`. Set `node_startup_timeout = "10m"` to keep the old timeout. Removing a configured value now plans no change either, where it used to plan a return to `10m`: the pool reverts to `20m` on its next update for another reason.
- `cozystack_kubernetes_nodes`: creating a pool no longer fails with an inconsistent result when the installation's application defaults fill a field the configuration leaves unset, such as `roles` or `gpus`. The new pool's state keeps such a field null. The next plan reads the stored value and shows it as a removal, because an update replaces the whole spec; set the value in the configuration to keep it.
- `cozystack_kubernetes_nodes`: `node_startup_timeout` is checked at plan time against the duration pattern the API declares. A malformed value used to reach the server and fail only when Helm validated the release values.
- `cozystack_kubernetes`: an update that changes another attribute no longer replaces the `storage_class` of a cluster whose configuration does not set it, an imported one for example, with the platform default `replicated` while its volumes stay on the old class.
- `cozystack_kubernetes`: an update that changes another attribute no longer replaces a `host` the configuration does not set, the custom host of an imported cluster for example, with the derived `kubernetes-<cluster-name>.<tenant-host>`.
- Resources: creating an object no longer fails with an inconsistent result when the installation's application defaults fill a top-level attribute that the create plan leaves out; the new object's state keeps it null. Where a later refresh reads the stored value, the next plan shows its removal; set the attribute in the configuration to keep it. A field left out of a nested block the configuration sets is not covered by this fix.
- `cozystack_vpc`: a subnet without `cidr` no longer fails the apply with an inconsistent result. The provider wrote an empty `cidr` for it and read that back as an empty string while the plan held null; an unset `cidr` is now left out of the spec and reads back as null.

### Breaking changes

- `cozystack_httpcache` (resource and data source) is removed, following Cozystack, which dropped the HTTPCache application and its ResourceDefinition: a cluster on this API no longer serves the kind. Remove the resource from your configuration and run `terraform state rm` for each instance before upgrading the provider.
- `cozystack_kubernetes`: `node_groups` and `node_health_check` are removed (resource and data source). Cozystack moved worker pools out of the Kubernetes application into KubernetesNodes, and its upgrade migrates every existing node group, the default `md0` included, into a KubernetesNodes object named `<cluster>-<pool>`. Drop both attributes from the configuration and bring each migrated pool under management with `terraform import cozystack_kubernetes_nodes.<name> <namespace>/<cluster>-<pool>`.
- `cozystack_kubernetes`: `talos` and `images` are removed (resource and data source), following Cozystack, which dropped `images` from the Kubernetes application in v1.7.0 and `talos` in v1.8.0. Worker nodes take their Talos release, schematic, image factory, and installer repository from their own KubernetesNodes pool, so the cluster's `talos` block had no effect; the helper images always come from the tags the chart ships, because a tenant-chosen image would run in the management cluster with access the apps API never grants. Drop both blocks from the configuration and set any Talos override in the `talos` block of each `cozystack_kubernetes_nodes` pool instead. Existing state upgrades without a manual step.
- `cozystack_kubernetes_nodes`: `images` is removed (resource and data source), following Cozystack v1.7.0. Its only field, `kubectl`, picked the image of Jobs that run in the management cluster with the pool's Talos and cluster CA secrets, so the chart now always uses its bundled kubectl image. Drop the block from the configuration. Existing state upgrades without a manual step.
- `cozystack_kafka`: `zookeeper` is removed (resource and data source). Cozystack runs Kafka in KRaft mode and migrates existing ZooKeeper clusters on upgrade, so the block has nothing left to configure. Drop it from the configuration.
- `cozystack_redis`: a new instance with `external = true` needs `tls = { enabled = true }`; since v1.7.0 Cozystack refuses to create it otherwise. The redis operator rejects turning `tls.enabled` on or off for an existing instance, so moving an instance to TLS takes a new one.
- `cozystack_kafka`: with `external = true`, clients must authenticate. Since v1.8.0 Cozystack's external listener accepts only clients that log in with SCRAM-SHA-512 as one of the instance's `users`, where it used to accept anonymous ones. Declare each external client in `users` and give it the credentials from its `kafka-<name>.<user>` Secret.
- `cozystack_postgres` and `cozystack_mariadb`: `users[].password` is removed (resources and data sources). Cozystack always generates user passwords now and ignores a password in the spec, so a configured one never took effect and state showed a password that was not the live one. Read the live password from the `postgres-<name>-credentials` or `mariadb-<name>-credentials` Secret. On a release upgraded from an older Cozystack, the password set before the removal stays in that Secret until it is rotated.
- `rabbitmq`: the default `resources_preset` moves from `t1.nano` to `s1.nano`. The attribute is optional-with-default, so the old value sits in existing state: after upgrading the provider, a `cozystack_rabbitmq` that never set it explicitly plans `t1.nano` → `s1.nano`, which updates the cluster and rolls its pods. Set `resources_preset = "t1.nano"` explicitly to keep the previous sizing.

## v1.6.3

Tracks the Cozystack API at v1.6.3 (`apps.cozystack.io`).

### Features

- `clickhouse`: new `version` attribute (`v25.8`, `v25.3`, `v24.9`), applied to both the server and the Keeper images. It carries no provider-side default: an unset version follows the platform default (`v24.9`) on create, and removing the attribute later keeps the running version instead of planning a downgrade. Only raise it: a downgrade is unsafe, because an older server cannot read data written by a newer one and Keeper snapshots are not backward compatible. An explicit downgrade is still accepted; only the description warns against it.

### Fixes

- `wait_for_ready` now also waits for the server-generated outputs — bucket credentials, the cluster kubeconfig, PostgreSQL endpoints, and VM addresses. They were read once, right after the write, so the attributes stayed null until the next refresh and a bucket's S3 credentials were only readable one apply late. Reads that keep failing are still reported, but a couple of failing ones in a row are retried, and outputs that never appear leave a warning rather than failing an apply whose object exists.
- A readiness timeout no longer leaves the created object out of state. The object existed in Cozystack while Terraform knew nothing about it, so the next apply hit `AlreadyExists` and the object had to be imported or deleted by hand.
- Schema descriptions name the Secrets and Services the charts actually create: `bucket-<name>-<user>`, `kubernetes-<name>-admin-kubeconfig`, and `postgres-<name>-rw`/`postgres-<name>-ro`.

## v1.6.1

Tracks the Cozystack API at v1.6.1 (`apps.cozystack.io`), jumping straight from the 1.4 line; the 1.5 line is skipped.

### Breaking changes

- The `cozystack_marketplace_panel` resource and data source are removed. Cozystack 1.6 deleted the `dashboard.cozystack.io` API group, and the platform migration drops its CRDs during upgrade. Run `terraform state rm` on existing `cozystack_marketplace_panel` resources and remove them from configuration before upgrading.
- Changing a configured `storage_class` now replaces the object on every data-storing kind. The aggregated apiserver accepts an in-place change without migrating any volume, so the previous behaviour silently recorded a class the data does not live on.
- `cozystack_kubernetes` no longer defaults `storage_class` to `replicated` and no longer accepts `version = "v1.30"`, which the 1.6 server rejects.

### New resources

- `cozystack_kubernetes_nodes` resource and data source for the new `KubernetesNodes` kind: standalone worker node pools managed independently of the parent cluster. The object must be named `<cluster>-<pool>`.
- `cozystack_tenant_gateway` resource and data source for the new `TenantGateway` kind (`gateway.cozystack.io`), as a raw-spec passthrough.

### Features

- `kubernetes`: new `talos`, `oidc`, `node_health_check`, `control_plane.api_server`, and `images` blocks; per-node-group `max_unhealthy` and `node_startup_timeout`; `resources.cpu` and `resources.memory` are validated both-or-neither at plan time; `node_groups = {}` and `roles = []` no longer fail apply.
- `tls` block with a tri-state `enabled` flag on `kafka`, `nats`, `qdrant`, and `postgres`. Unset inherits the `external` flag.
- `backup.use_system_bucket` opt-in on `postgres` and `clickhouse` for the platform-managed backup bucket; the upstream-deprecated per-tenant S3 fields stay unmanaged.
- `tenant`: `gateway` flag carrying the upstream three-state contract; an unset attribute leaves the spec key out.

### Design note

- No new 1.6 field carries a provider-side default, and resources store only configured values. The aggregated apiserver materialises chart defaults on every read; a provider that stored them would write them back as explicit spec keys and silently pin a cluster to the Talos release and schematic of its creation day.

## v1.4.3

The provider moved to the cozystack GitHub organization and now publishes under the `cozystack/cozystack` registry namespace. The tracked Cozystack API version (`apps.cozystack.io` v1.4.3) carries no schema changes relevant to the provider over v1.4.2.

### Breaking changes

- Registry source changed from `lexfrei/cozystack` to `cozystack/cozystack`. Update the `source` in your `required_providers` block (and any `dev_overrides`) accordingly.

## v1.4.2

Initial release. The version tracks the Cozystack API version (`apps.cozystack.io` v1.4.2) the provider is built against.

### Managed resources and data sources

Tenant applications (`apps.cozystack.io`): `tenant`, `redis`, `qdrant`, `bucket`, `openbao`, `vpn`, `rabbitmq`, `mariadb`, `mongodb`, `clickhouse`, `nats`, `opensearch`, `postgres`, `httpcache`, `tcpbalancer`, `harbor`, `vpc`, `vmdisk`, `kafka`, `foundationdb`, `vminstance`, `kubernetes`.

Platform resources (`cozystack.io`): `package`, `package_source`, `application_definition`, `scheduling_class`.

Backups (`backups.cozystack.io`): `backup_class`, `backup`, `backup_job`, `backup_plan`, `restore_job`.

Tenant core (`core.cozystack.io`): `tenant_secret`, `tenant_module`, `tenant_namespace`. Dashboard: `marketplace_panel`.

### Features

- Server-generated outputs surfaced as computed (sensitive) attributes: `kubernetes.kubeconfig`, `postgres.endpoints`, `bucket.credentials`, `vminstance.ip_address`.
- `uid` (`metadata.uid`) exposed on every kind.
- Optional `wait_for_ready` / `wait_timeout` on managed resources.
- Authentication mirrors the kubernetes provider: kubeconfig (`config_path`/`config_context`), `host`/`token`, `cluster_ca_certificate`, `client_certificate`/`client_key`, `in_cluster`, and an `exec {}` credential-plugin block for OIDC login helpers.
