# postgres: hand-written vs generated resource schema

| Identical | Description only | Different | Added | Missing |
| --- | --- | --- | --- | --- |
| 7 | 5 | 26 | 37 | 4 |

## Added (in the API, not modelled by hand)

- `autoscaling` SingleNested, optional+computed
- `autoscaling.dry_run` Bool, optional+computed
- `autoscaling.enabled` Bool, optional+computed
- `autoscaling.max_replicas` Int64, optional+computed
- `autoscaling.max_replication_lag_seconds` Int64, optional+computed
- `autoscaling.metric` String, optional+computed
- `autoscaling.min_replicas` Int64, optional+computed
- `autoscaling.server_address` String, optional+computed
- `autoscaling.target` Int64, optional+computed
- `autoscaling.transition` Bool, optional+computed
- `backup.destination_path` String, optional+computed
- `backup.endpoint_ca` SingleNested, optional+computed
- `backup.endpoint_ca.key` String, optional+computed
- `backup.endpoint_ca.name` String, optional+computed
- `backup.endpoint_url` String, optional+computed
- `backup.retention_policy` String, optional+computed
- `backup.s3_access_key` String, optional+computed
- `backup.s3_credentials_secret` SingleNested, optional+computed
- `backup.s3_credentials_secret.access_key_id_key` String, optional+computed
- `backup.s3_credentials_secret.name` String, optional+computed
- `backup.s3_credentials_secret.secret_access_key_key` String, optional+computed
- `backup.s3_secret_key` String, optional+computed
- `backup.schedule` String, optional+computed
- `bootstrap` SingleNested, optional+computed
- `bootstrap.backup_id` String, optional+computed
- `bootstrap.enabled` Bool, optional+computed
- `bootstrap.new_server_name` String, optional+computed
- `bootstrap.old_name` String, optional+computed
- `bootstrap.recovery_time` String, optional+computed
- `bootstrap.server_name` String, optional+computed
- `bootstrap.source_image_name` String, optional+computed
- `postgresql` SingleNested, optional+computed
- `postgresql.parameters` Map[basetypes.StringType], optional+computed
- `postgresql.shared_preload_libraries` List[basetypes.StringType], optional+computed
- `quorum` SingleNested, optional+computed
- `quorum.max_sync_replicas` Int64, optional+computed
- `quorum.min_sync_replicas` Int64, optional+computed

## Missing (hand-written only)

- `endpoints` SingleNested, computed
- `endpoints.host` String, computed
- `endpoints.port` Int64, computed
- `endpoints.read_host` String, computed

## Different

### `backup`

- plan modifiers: hand-written `provider.keepBackupOptIn: Keeps the backup flags stored as true when the configuration omits the block.`, generated `none`

### `backup.enabled`

- plan modifiers: hand-written `provider.keepStoredTrue: Keeps a value stored as true when the configuration leaves it out.`, generated `none`

### `backup.use_system_bucket`

- mode: hand-written `required`, generated `optional+computed`

### `databases`

- mode: hand-written `optional`, generated `optional+computed`

### `databases.extensions`

- mode: hand-written `optional`, generated `optional+computed`

### `databases.roles`

- mode: hand-written `optional`, generated `optional+computed`

### `databases.roles.admin`

- mode: hand-written `optional`, generated `optional+computed`

### `databases.roles.readonly`

- mode: hand-written `optional`, generated `optional+computed`

### `external`

- default: hand-written `value defaults to false`, generated `none`

### `flavor`

- plan modifiers: hand-written `stringplanmodifier.useNonNullStateForUnknown: Once set to a non-null value, the value of this attribute in state will not change.; stringplanmodifier.requiresReplaceIfModifier: A configured flavor that differs from the stored one replaces the instance.`, generated `none`

### `replicas`

- default: hand-written `value defaults to 2`, generated `none`

### `resources`

- mode: hand-written `optional`, generated `optional+computed`

### `resources.cpu`

- mode: hand-written `optional`, generated `optional+computed`
- validators: hand-written `none`, generated `RegexMatches(^(\+|-)?(([0-9]+(\.[0-9]*)?)|(\.[0-9]+))(([KMGTPE]i)|[numkMGTPE]|([eE](\+|-)?(([0-9]+(\.[0-9]*)?)|(\.[0-9]+))))?$)`

### `resources.memory`

- mode: hand-written `optional`, generated `optional+computed`
- validators: hand-written `none`, generated `RegexMatches(^(\+|-)?(([0-9]+(\.[0-9]*)?)|(\.[0-9]+))(([KMGTPE]i)|[numkMGTPE]|([eE](\+|-)?(([0-9]+(\.[0-9]*)?)|(\.[0-9]+))))?$)`

### `resources_preset`

- default: hand-written `value defaults to t1.micro`, generated `none`
- validators: hand-written `none`, generated `OneOf("2xlarge", "c1.2xlarge", "c1.4xlarge", "c1.large", "c1.medium", "c1.micro", "c1.nano", "c1.small", "c1.xlarge", "large", "m1.2xlarge", "m1.4xlarge", "m1.large", "m1.medium", "m1.micro", "m1.nano", "m1.small", "m1.xlarge", "medium", "micro", "nano", "s1.2xlarge", "s1.4xlarge", "s1.large", "s1.medium", "s1.micro", "s1.nano", "s1.small", "s1.xlarge", "small", "t1.2xlarge", "t1.4xlarge", "t1.large", "t1.medium", "t1.micro", "t1.nano", "t1.small", "t1.xlarge", "u1.2xlarge", "u1.4xlarge", "u1.large", "u1.medium", "u1.micro", "u1.nano", "u1.small", "u1.xlarge", "xlarge")`

### `scheduling_class`

- mode: hand-written `optional`, generated `optional+computed`
- validators: hand-written `stringvalidator.lengthBetweenValidator: string length must be between 1 and 63`, generated `stringvalidator.lengthAtMostValidator: string length must be at most 63`

### `size`

- default: hand-written `value defaults to 10Gi`, generated `none`
- validators: hand-written `none`, generated `RegexMatches(^(\+|-)?(([0-9]+(\.[0-9]*)?)|(\.[0-9]+))(([KMGTPE]i)|[numkMGTPE]|([eE](\+|-)?(([0-9]+(\.[0-9]*)?)|(\.[0-9]+))))?$)`

### `storage_class`

- default: hand-written `value defaults to `, generated `none`
- validators: hand-written `none`, generated `RegexMatches(^([a-z0-9]([-a-z0-9]*[a-z0-9])?(\.[a-z0-9]([-a-z0-9]*[a-z0-9])?)*)?$); stringvalidator.lengthAtMostValidator: string length must be at most 253`

### `tls`

- mode: hand-written `optional`, generated `optional+computed`

### `tls.enabled`

- mode: hand-written `optional`, generated `optional+computed`
- validators: hand-written `schemavalidator.AtLeastOneOfValidator: Ensure that at least one attribute from this collection is set: [<.required]`, generated `none`

### `tls.required`

- mode: hand-written `optional`, generated `optional+computed`

### `users`

- mode: hand-written `optional`, generated `optional+computed`

### `users.bypass_rls`

- mode: hand-written `optional`, generated `optional+computed`

### `users.create_role`

- mode: hand-written `optional`, generated `optional+computed`

### `users.replication`

- default: hand-written `value defaults to false`, generated `none`

### `version`

- default: hand-written `value defaults to v18`, generated `none`

## Descriptions that differ

- `allow_collation_change`
  - hand-written: Written to `allowCollationChange`. On a cluster created on a Debian bullseye image, `true` lets the next upgrade move it to the new image without a clean locale check; until the indexes on affected text are rebuilt, replicas can return wrong results through `-ro` and unique indexes can accept duplicates, so set it in a maintenance window. Unset, the key is left out of every request and the value the server applies is read back. Removing a configured value plans no change: the spec keeps it until an update made for another reason leaves it out.
  - generated: Allow a cluster created on a Debian bullseye image (before the move to standard-trixie) to move to the new image without a clean locale check. Written to `allowCollationChange`. The chart default is `false`.
- `audit`
  - hand-written: pgaudit settings, written to the spec's `audit`. Unset, the key is left out of every request and the value the server applies is read back. Removing a configured value plans no change: the spec keeps it until an update made for another reason leaves it out.
  - generated: PostgreSQL audit configuration. Written to `audit`.
- `audit.enabled`
  - hand-written: Written to `audit.enabled`, which enables PostgreSQL auditing.
  - generated: Enable PostgreSQL auditing. Written to `audit.enabled`. The chart default is `false`.
- `audit.log`
  - hand-written: Written to `audit.log`: a comma-separated list of the pgaudit classes `read`, `write`, `function`, `role`, `ddl`, `misc`, `misc_set`, `all` and `none`, each optionally prefixed with `-`; the API default is `write, ddl, role`.
  - generated: pgaudit session audit classes recorded when `enabled`, as the comma-separated value of `pgaudit.log`. Written to `audit.log`. The chart default is `write, ddl, role`.
- `backup`
  - hand-written: Backup configuration. Backups come from a `cozystack_backup_plan` or `cozystack_backup_job` on a BackupClass such as the platform `cozy-default`; `enabled` is the switch for the legacy chart-managed backups, which `use_system_bucket = true` keeps off. The per-release S3 settings are deprecated upstream in favour of the platform-managed backup class and are deliberately left unmanaged. A flag left out of the configuration, by omitting the block or `enabled` inside it, is not written, except that a flag stored as `true` keeps being written; set it to `false` to turn it off. A replacement is planned as a create with no prior state, so a stored `true` is not written into the new object: a flag that has to survive a replacement must be set in the configuration. Other backup fields set outside Terraform are not carried over by an apply, except the S3 fields a restore reads (`destinationPath`, `endpointURL`, `s3AccessKey`, `s3SecretKey`, `s3CredentialsSecret`, `endpointCA`), which an apply keeps wherever the server holds them. An update that writes `use_system_bucket = true` fails while the spec on the server holds `bootstrap.enabled = true`, as it does during a restore.
  - generated: Backup configuration. Written to `backup`.
- `backup.enabled`
  - hand-written: Value of `backup.enabled`, the chart's own backup switch.
  - generated: Enable regular backups. Written to `backup.enabled`. The chart default is `false`.
- `backup.use_system_bucket`
  - hand-written: Value of `backup.useSystemBucket`: take bucket coordinates and credentials from the platform-managed system bucket instead of per-release S3 settings.
  - generated: Opt-in: when true, the chart-emitted `<release>-s3-creds` Secret is skipped AND `spec.plugins` (plus the barman-cloud ObjectStore) is left UNSET in the chart-rendered Cluster — the cozy-default BackupClass driver SSA-applies an ObjectStore (carrying destinationPath/endpointURL/credentials) and patches `spec.plugins` on the live Cluster when the first BackupJob runs. Written to `backup.useSystemBucket`. The chart default is `false`.
- `databases`
  - hand-written: Databases keyed by name.
  - generated: Databases configuration map. Written to `databases`.
- `databases.extensions`
  - hand-written: Enabled PostgreSQL extensions.
  - generated: List of enabled PostgreSQL extensions. Written to `databases.extensions`.
- `databases.roles`
  - hand-written: User roles for this database.
  - generated: Roles assigned to users. Written to `databases.roles`.
- `databases.roles.admin`
  - hand-written: Users with admin privileges.
  - generated: List of users with admin privileges. Written to `databases.roles.admin`.
- `databases.roles.readonly`
  - hand-written: Users with read-only privileges.
  - generated: List of users with read-only privileges. Written to `databases.roles.readonly`.
- `external`
  - hand-written: Enable external access from outside the cluster.
  - generated: Enable external access from outside the cluster. Written to `external`. The chart default is `false`.
- `flavor`
  - hand-written: Image flavor written to `flavor`: `postgresql`, or `postgis` for the PostGIS image. While unset on create, the key is left out of the request and the value the server applies is read back; an in-place update with the attribute unset writes back the value in state, so removing it from the configuration keeps the stored flavor. A configured value that differs from the flavor stored in state replaces the instance.
  - generated: PostgreSQL image flavor, fixed when the cluster is created. Written to `flavor`; one of `postgresql`, `postgis`. The chart default is `postgresql`.
- `name`
  - hand-written: Postgres instance name (`metadata.name`). Immutable.
  - generated: Postgres name (`metadata.name`). Immutable.
- `replicas`
  - hand-written: Number of PostgreSQL replicas.
  - generated: Number of Postgres replicas. Written to `replicas`. The chart default is `2`.
- `resources`
  - hand-written: Explicit CPU and memory per replica; overrides `resources_preset` for any field set.
  - generated: Explicit CPU and memory configuration for each PostgreSQL replica. Written to `resources`.
- `resources.cpu`
  - hand-written: CPU available to each replica (quantity, e.g. `500m`).
  - generated: CPU available to each replica. Written to `resources.cpu`.
- `resources.memory`
  - hand-written: Memory available to each replica (quantity, e.g. `512Mi`).
  - generated: Memory (RAM) available to each replica. Written to `resources.memory`.
- `resources_preset`
  - hand-written: Sizing preset applied when `resources` is omitted.
  - generated: Default sizing preset used when `resources` is omitted. Written to `resourcesPreset`; one of `t1.nano`, `t1.micro`, `t1.small`, `t1.medium`, `t1.large`, `t1.xlarge`, `t1.2xlarge`, `t1.4xlarge`, `c1.nano`, `c1.micro`, `c1.small`, `c1.medium`, `c1.large`, `c1.xlarge`, `c1.2xlarge`, `c1.4xlarge`, `s1.nano`, `s1.micro`, `s1.small`, `s1.medium`, `s1.large`, `s1.xlarge`, `s1.2xlarge`, `s1.4xlarge`, `u1.nano`, `u1.micro`, `u1.small`, `u1.medium`, `u1.large`, `u1.xlarge`, `u1.2xlarge`, `u1.4xlarge`, `m1.nano`, `m1.micro`, `m1.small`, `m1.medium`, `m1.large`, `m1.xlarge`, `m1.2xlarge`, `m1.4xlarge`, `nano`, `micro`, `small`, `medium`, `large`, `xlarge`, `2xlarge`. The chart default is `t1.micro`.
- `scheduling_class`
  - hand-written: SchedulingClass (`cozystack_scheduling_class`) written to the application's `schedulingClass`, for its pods to use in place of the tenant's class. An unset value is left out of every request; without an installation default for it, the server's empty default reads back as null. Cozystack decides which class the pods actually get and may reject or override this value.
  - generated: Name of a SchedulingClass CR (cluster-scoped, group cozystack.io) used in place of the tenant's for this application's pods. Written to `schedulingClass`. The chart default is an empty string.
- `size`
  - hand-written: Persistent volume size (quantity, e.g. `10Gi`).
  - generated: Persistent Volume Claim size available for application data. Written to `size`. The chart default is `10Gi`.
- `storage_class`
  - hand-written: StorageClass used to store the data. Changing a value set here replaces the object, because an existing volume is never migrated to another class. Removing the attribute from the configuration does not: the object keeps its volumes and the recorded class reverts to the default.
  - generated: StorageClass used to store the data. Written to `storageClass`. The chart default is an empty string.
- `tls`
  - hand-written: TLS settings, written to the spec's `tls`. A flag left unset, or the whole block, is left out of the request.
  - generated: TLS configuration for server connections. Written to `tls`.
- `tls.enabled`
  - hand-written: Written to `tls.enabled`: whether the external hostnames are added to the operator-managed server certificate.
  - generated: Tri-state switch controlling whether the chart injects the external hostnames into the operator-managed CNPG cert via spec.certificates.serverAltDNSNames. Written to `tls.enabled`.
- `tls.required`
  - hand-written: Written to `tls.required`: whether the server refuses remote sessions that are not encrypted.
  - generated: Tri-state switch controlling whether the server refuses sessions that are not encrypted. Written to `tls.required`.
- `users`
  - hand-written: PostgreSQL users keyed by user name. The platform generates every user's password and keeps it in the `postgres-<name>-credentials` Secret; it cannot be set here.
  - generated: Users configuration map. Written to `users`.
- `users.bypass_rls`
  - hand-written: Written to `bypassRls`: whether the user has the BYPASSRLS role attribute. Left out of the user's entry when unset.
  - generated: Whether the user can bypass row-level security policies (BYPASSRLS). Written to `users.bypassRls`.
- `users.create_role`
  - hand-written: Written to `createRole`; left out of the user's entry when unset. The chart refuses to render a release in which it is `true`.
  - generated: Not supported while users are CloudNativePG managed roles: the chart refuses to render when it is true, and a release that sets it keeps its previous chart version until it is false. Written to `users.createRole`.
- `users.replication`
  - hand-written: Whether the user has replication privileges.
  - generated: Whether the user has replication privileges. Written to `users.replication`.
- `version`
  - hand-written: PostgreSQL major version (`v18`…`v13`).
  - generated: PostgreSQL major version to deploy. Written to `version`; one of `v18`, `v17`, `v16`, `v15`, `v14`, `v13`. The chart default is `v18`.
