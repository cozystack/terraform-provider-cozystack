# Changelog

## Unreleased

Tracks the Cozystack API at v1.8.0 (`apps.cozystack.io`), jumping straight from the 1.6 line; the 1.7 line is skipped.

The pinned API also adds a `Valkey` kind and optional fields on several existing kinds; the provider does not model all of them yet. An update replaces the whole spec, keeping from the live object only the PostgreSQL restore state, so a value set on one of those fields outside Terraform, such as an OpenBao `seal`, is dropped by the next apply that changes the object.

### Features

- `scheduling_class` on `bucket`, `clickhouse`, `foundationdb`, `harbor`, `kafka`, `kubernetes`, `mariadb`, `mongodb`, `nats`, `openbao`, `opensearch`, `postgres`, `qdrant`, `rabbitmq`, `redis`, `tcpbalancer`, `vmdisk`, `vminstance`, and `vpn` (resources and data sources): written to the application's `schedulingClass`, a SchedulingClass for its pods in place of the tenant's. It has no provider-side default; while unset, the key is left out of every request. Cozystack decides which class the pods actually get and may reject or override the value.
- `cozystack_tenant`: new `allowed_scheduling_classes` attribute, also on the data source: written to the tenant's `allowedSchedulingClasses`, the SchedulingClasses its applications may select. While unset, the key is left out of every request. Cozystack decides which list actually applies.
- `cozystack_tenant`: new `tracing_central` attribute (default `false`), also on the data source. It sends the tenant's traces to the shared VictoriaTraces store in `tenant-root` instead of a per-tenant backend, and needs `monitoring = true` on the tenant and `tenant-root` hosting the store.
- `cozystack_kafka`: new `users` attribute, also on the data source: the SCRAM-SHA-512 users the external listener accepts, keyed by user name. Leaving it unset keeps the users the instance already has, including ones added outside Terraform; `users = {}` removes them all.
- `cozystack_redis`: new `tls` block (`enabled`, `auth_clients`), also on the data source. When the block is unset, the provider writes back the values in state.
- `cozystack_foundationdb`: new `version` attribute (`v7.4`, `v7.3`), also on the data source, with no provider-side default. When it is unset, the server default `v7.3` applies on create, and an update writes back the version in state. The FoundationDB operator refuses to move a cluster to an older minor version.
- `cozystack_kubernetes_nodes`: new `max_node_provision_time`, `ready_unknown_timeout`, and `ready_false_timeout` attributes, also on the data source, written to `maxNodeProvisionTime`, `readyUnknownTimeout`, and `readyFalseTimeout`. Unset, the keys are left out of the spec. Removing a configured value plans no change; the key leaves the spec on the pool's next update for another reason.
- `cozystack_kubernetes_nodes`: new `log_serial_console` attribute, also on the data source, written to `logSerialConsole`. Unset, the key is left out of the spec. Removing a configured value plans no change; the key leaves the spec on the pool's next update for another reason.
- `cozystack_kubernetes_nodes`: new `pod_cpu_limit` and `pod_cpu_request` attributes, also on the data source, written to `podCpuLimit` and `podCpuRequest`. Unset, neither key is sent.
- `cozystack_kubernetes_nodes`: new `max_unavailable` attribute, also on the data source, written to `maxUnavailable`. Unset, the key is not sent.
- `cozystack_kubernetes_nodes`: new `network` block and `route_table` attribute, also on the data source, written to `network` and `routeTable`. The plan refuses a named `route_table` without `network`. Unset, neither key is sent. Removing a configured `route_table` plans no change; the key leaves the spec on the pool's next update for another reason.
- `cozystack_kubernetes_nodes`: new `kernel_modules` attribute, also on the data source: the kernel modules listed for every worker to load, each a `name` with optional `parameters`. Unset, the key is left out of the spec, and the chart lists the NVIDIA modules on a pool whose `gpus` names an `nvidia.com/` resource; `[]` lists none, even there. A change to the resulting module list rolls the pool's workers.
- `cozystack_kubernetes_nodes`: new `os_image` block, also on the data source, written to the spec's `osImage`: `builtin` to `osImage.builtin` and `factory` to `osImage.factory`, each with its own `schematic_id` and `version`, and `factory` with its own `image_factory_url`. The two exclude each other, and a source set empty, `builtin = {}` included, is still written.
- `cozystack_kubernetes_nodes`: the `talos` block gains `image_factory_ca`, `sysctls`, and `registry_mirrors` (a JSON object), also on the data source, written to `talos.imageFactoryCA`, `talos.sysctls`, and `talos.registryMirrors`. Like the other `talos` fields, each is left out of the spec unless set.
- `cozystack_kubernetes`: new `network` block with `name`, also on the data source, written to the cluster's `network.name`: the cozyplane VPC to run the cluster in. Unset on create, the key is left out. A configured value that differs from the stored one replaces the cluster, a value set on a cluster stored without a VPC included; the chart refuses to render a change to it on an existing cluster. Removing the block from the configuration keeps the stored value on an in-place update, a VPC set outside Terraform included.
- `cozystack_kubernetes`: new `etcd` block with `replicas`, also on the data source, written to the cluster's `etcd.replicas`: the member count of the cluster's own etcd, `1` or `3`. Unset, the key is left out of every request, an update included. A cluster on its tenant's shared etcd ignores it.
- `cozystack_bucket`: new `ui` attribute, also on the data source, written to the bucket's `ui`: whether to deploy its s3manager web UI. Unset, the key is left out of every request and the value the server applies is read back. Removing a configured value plans no change: the spec keeps it until an update made for another reason leaves it out.
- `cozystack_bucket`: new `public_read` attribute, also on the data source, written to the bucket's `publicRead`: whether to serve its objects to anyone without credentials. The chart refuses to render `true` while `users` has an entry named `public-read`. Unset, the key is left out of every request and the value the server applies is read back. Removing a configured value plans no change: the spec keeps it until an update made for another reason leaves it out.
- `cozystack_bucket`: new `locking_default_retention` attribute, also on the data source, written to the bucket's `lockingDefaultRetention`: with `locking = true`, whether to provision the bucket from the `-lock` BucketClass rather than from `-lock-noretention`. The API documents it as read at creation only. Unset, the key is left out on create and the value the server applies is read back; while it stays unset, every later in-place update writes the value last read.
- `cozystack_vminstance`: new `boot_order` attribute on `disks` entries, also on the data source, written to the disk's `bootOrder`, `1` tried first. Unset, the key is not sent and the chart uses the disk's position in `disks`. The chart refuses to render two disks with the same effective boot order.
- `cozystack_vminstance`: new `netplan_dhcp` attribute, also on the data source, written to the VM's `netplanDhcp`: whether to supply cloud-init network-data that requests DHCP on every `en*` and `eth*` interface; leave it off for a guest not rendered by netplan. On a VM with neither `cloud_init` nor `ssh_keys`, `true` adds a cloud-init disk. Unset, the key is left out of every request and the value the server applies is read back. Removing a configured value plans no change: the spec keeps it until an update made for another reason leaves it out.
- `cozystack_vminstance`: new `route_table` attribute, also on the data source, written to the VM's `routeTable`: the name of a cozyplane RouteTable. The plan refuses a named table unless `networks` has an entry, and the chart refuses to render one without the cozyplane networking variant. Unset, the key is left out of every request and the value the server applies is read back. Removing a configured value plans no change: the spec keeps it until an update made for another reason leaves it out.

### Fixes

- `cozystack_tenant`: `gateway` defaults to `false` and is always written, and the data source reports `false` rather than null for a tenant that never set it. Cozystack v1.8.0 made the field a plain boolean with that default and returns it on every read, so the provider's old handling of an unset attribute, leaving the key out and keeping null in state, failed the apply with an inconsistent result. A tenant that never set the attribute plans no change after the upgrade.
- `wait_timeout` must now be a positive duration when `wait_for_ready = true`, and a zero, negative, or malformed value fails the plan. A zero or negative value used to pass, and the readiness wait then timed out immediately and failed the apply; a malformed one failed only at apply time. Without `wait_for_ready` the value is unused and still accepted.
- `cozystack_postgres`: an apply no longer drops the restore state from the spec. An update replaced the whole spec with the modelled fields, so an apply after a restore removed `bootstrap` and the S3 fields the restore reads (`backup.destinationPath`, `backup.endpointURL`, `backup.s3AccessKey`, `backup.s3SecretKey`, `backup.s3CredentialsSecret`, `backup.endpointCA`). The provider now keeps their live values; see the breaking change below for what that means for `bootstrap.enabled`. An apply during a restore still writes the configured `users` and `databases` over the ones the restore set, and every other field the provider does not model, installation defaults included, is still dropped by an update.
- Destroy no longer reports success while the object is still being torn down: it waits until the object is gone, for up to 10 minutes. A replacement that keeps the name, such as one forced by a changed `storage_class` or by `-replace`, used to fail its create with `AlreadyExists`: the old object had already left state, the new one was not created, and only a second apply recovered.
- Quantities stored as JSON numbers now read back. Cozystack accepts the `resources` `cpu` and `memory`, the volume sizes (`size`, `log_storage_size`, `disk_size`, the VM disk `storage`) and the VM `sockets` as an integer as well as a string, but the provider read only strings: an object written outside Terraform with `cpu: 4` read back with the attribute empty, so an import missed the value and the next apply planned to rewrite it. Tenant `resource_quotas` already read numbers, but one stored with a decimal point or an exponent could read back in exponent form (`1e+09`); it now reads as plain digits.
- `harbor`: an in-place update with `host` left out of the configuration keeps the stored host instead of dropping it from the spec, which moved the registry to the default `harbor-<name>.<tenant host>`; see the breaking change below.
- `tenant_secret`: an in-place update with `type` left out of the configuration keeps the stored type instead of sending an empty one, which failed the apply for any Secret that is not `Opaque`, because a Secret's type cannot change.
- `application_definition`, `backup`, `backup_class`, `backup_job`, `package_source`, `scheduling_class` and `tenant_gateway`: an in-place update with `spec` left out of the configuration keeps the stored spec instead of sending an empty one, which wiped the spec of a PackageSource or SchedulingClass and failed the update of the others; `spec = jsonencode({})` now empties a PackageSource or SchedulingClass spec without an inconsistent-result error, and the data sources of these kinds read an empty spec as `{}` instead of null.
- `users` passwords on `clickhouse`, `mongodb`, `nats`, `opensearch`, `rabbitmq` and `vpn`: an in-place update with a password left out of the configuration keeps the stored password instead of dropping it from the spec and recording an empty one in state.
- `clickhouse` and `postgres`: an in-place update with the `backup` block left out of the configuration keeps a stored system-bucket opt-in instead of dropping it from the spec, which returned the instance to the default `useSystemBucket: false`. A replacement is planned as a create with no prior state, so a stored opt-in is not written into the new object: an opt-in that has to survive a replacement must be set in the configuration.
- `clickhouse` and `postgres`: `backup.use_system_bucket` alone does not produce backups, although the v1.6.1 notes and the examples presented it as the whole setup. Backups come from a `cozystack_backup_plan` or `cozystack_backup_job` on a BackupClass such as the platform `cozy-default`, and ClickHouse also needs `backup.enabled = true` for its backup sidecar, which the provider could not write before: the `backup` block now has an `enabled` attribute, and a stored `enabled = true` is kept when the configuration leaves it out, like the opt-in. On PostgreSQL `enabled` is the switch for the legacy chart-managed backups, which `use_system_bucket = true` keeps off. On ClickHouse, a configuration that sets `enabled = true` without `use_system_bucket = true` fails the plan, because that combination needs the per-release S3 settings, which the provider does not model.
- `cozystack_kubernetes_nodes`: creating a pool with `roles` or `gpus` unset no longer fails with an inconsistent result when the create response holds a value for it. The new pool's state keeps it null, and the next plan shows the stored value as a removal; set the attribute in the configuration to keep it.
- `cozystack_kubernetes_nodes`: `node_startup_timeout` is checked at plan time against the duration pattern the API declares, where any string used to be sent.
- `cozystack_kubernetes`: an update that changes another attribute no longer overwrites the `storage_class` of a cluster whose configuration does not set it, an imported one for example, with the platform default `replicated` while its volumes stay on the old class.
- `cozystack_kubernetes`: an update that changes another attribute no longer leaves out of the spec a non-empty `host` the configuration does not set, the custom host of an imported cluster for example.
- Resources: creating an object no longer fails with an inconsistent result when the installation's application defaults fill a top-level attribute that the create plan holds as null; the new object's state keeps it null. Where a later refresh reads the stored value, the next plan shows its removal; set the attribute in the configuration to keep it. A field left out of a nested block the configuration sets is not covered by this fix.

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
- `cozystack_postgres`: an apply keeps `bootstrap` from the live object now, so it no longer clears a `bootstrap.enabled` left on by a restore that failed or was set up by hand. While it is on, the chart skips the init job that applies `users` and `databases`, and the provider refuses an update that writes `backup.use_system_bucket = true`, because the chart cannot render the two together. Keep `use_system_bucket = false` until the restore finishes and `bootstrap.enabled` is off again, and set a stuck `bootstrap.enabled` to `false` on the application by hand. On Cozystack before v1.8.0 the API does not reject an update that carries a stale resourceVersion, so an apply that reads the application just before a restore clears `bootstrap.enabled` turns it back on while the RestoreJob still reports success: do not apply the resource while a restore runs, and check that `bootstrap.enabled` is `false` after it succeeds.
- Destroy can now fail after Cozystack has accepted the delete: when the object still exists 10 minutes later, or a read fails while waiting for it to go, the destroy fails and the object stays in state, where the destroy used to succeed at once. Run the destroy again once the teardown finishes; the refresh then drops the object from state. An object that never goes, such as one whose finalizer is never removed, fails every destroy: take it out of state with `terraform state rm` and finish its removal on the cluster.
- `cozystack_harbor`: with `host` removed from the configuration, an in-place update keeps the stored host, where it used to move the registry back to the default `harbor-<name>.<tenant host>`; a replacement still creates the new object with the default host. Set `host = ""` to go back to the default.
- `cozystack_package_source` and `cozystack_scheduling_class`: with `spec` removed from the configuration, an in-place update keeps the stored spec, where it used to empty it; a replacement still creates the new object with an empty spec. Set `spec = jsonencode({})` to empty it.
- `cozystack_clickhouse` and `cozystack_postgres`: with `backup.enabled` left out of the configuration, an in-place update keeps a stored `enabled = true`, such as one set outside Terraform, where it used to drop it and the chart default `false` applied; a replacement still creates the new object without it. Set `enabled = false` to turn it off.
- `cozystack_kubernetes_nodes`: `node_startup_timeout` no longer carries a provider-side `10m` default: unset, the key is left out of the spec. A pool created by an earlier provider version without the attribute holds `10m` in both its state and its spec, and the upgrade alone plans no change for it. The first apply that updates such a pool for any other reason plans `node_startup_timeout` as `"10m" -> (known after apply)` and leaves the key out of the spec. Set `node_startup_timeout = "10m"` to keep the old timeout. Removing a configured value now plans no change either, where it used to plan a return to `10m`: the key leaves the spec on the pool's next update for another reason.
- `cozystack_kubernetes_nodes`: after upgrading, a pool whose spec already holds a value for `pod_cpu_limit`, `pod_cpu_request`, `max_unavailable`, `network`, `kernel_modules` or `os_image` plans its removal on the next plan; set the attribute in the configuration to keep it.
- `cozystack_kubernetes`: with `storage_class` removed from the configuration, an in-place update keeps the stored class, where it used to set the spec to the platform default `replicated`.
- `cozystack_kubernetes`: with `host` removed from the configuration, an in-place update keeps the stored host, where it used to leave the key out of the spec. Set `host = ""` to leave the key out.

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
