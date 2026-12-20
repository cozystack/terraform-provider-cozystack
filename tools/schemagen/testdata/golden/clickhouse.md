# clickhouse: hand-written vs generated resource schema

| Identical | Description only | Different | Added | Missing |
| --- | --- | --- | --- | --- |
| 7 | 1 | 18 | 24 | 0 |

## Added (in the API, not modelled by hand)

- `backup.cleanup_strategy` String, optional+computed
- `backup.endpoint` String, optional+computed
- `backup.endpoint_ca` SingleNested, optional+computed
- `backup.endpoint_ca.key` String, optional+computed
- `backup.endpoint_ca.name` String, optional+computed
- `backup.restic_password` String, optional+computed
- `backup.s3_access_key` String, optional+computed
- `backup.s3_bucket` String, optional+computed
- `backup.s3_credentials_secret` SingleNested, optional+computed
- `backup.s3_credentials_secret.access_key_id_key` String, optional+computed
- `backup.s3_credentials_secret.bucket_key` String, optional+computed
- `backup.s3_credentials_secret.endpoint_key` String, optional+computed
- `backup.s3_credentials_secret.name` String, optional+computed
- `backup.s3_credentials_secret.region_key` String, optional+computed
- `backup.s3_credentials_secret.secret_access_key_key` String, optional+computed
- `backup.s3_path_override` String, optional+computed
- `backup.s3_region` String, optional+computed
- `backup.s3_secret_key` String, optional+computed
- `backup.schedule` String, optional+computed
- `clickhouse_keeper` SingleNested, optional+computed
- `clickhouse_keeper.enabled` Bool, optional+computed
- `clickhouse_keeper.replicas` Int64, optional+computed
- `clickhouse_keeper.resources_preset` String, optional+computed
- `clickhouse_keeper.size` String, optional+computed

## Missing (hand-written only)


## Different

### `backup`

- plan modifiers: hand-written `provider.keepBackupOptIn: Keeps the backup flags stored as true when the configuration omits the block.`, generated `none`

### `backup.enabled`

- plan modifiers: hand-written `provider.keepStoredTrue: Keeps a value stored as true when the configuration leaves it out.`, generated `none`

### `backup.use_system_bucket`

- mode: hand-written `required`, generated `optional+computed`

### `log_storage_size`

- default: hand-written `value defaults to 2Gi`, generated `none`
- validators: hand-written `none`, generated `RegexMatches(^(\+|-)?(([0-9]+(\.[0-9]*)?)|(\.[0-9]+))(([KMGTPE]i)|[numkMGTPE]|([eE](\+|-)?(([0-9]+(\.[0-9]*)?)|(\.[0-9]+))))?$)`

### `log_ttl`

- default: hand-written `value defaults to 15`, generated `none`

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

- default: hand-written `value defaults to t1.small`, generated `none`
- validators: hand-written `none`, generated `OneOf("2xlarge", "c1.2xlarge", "c1.4xlarge", "c1.large", "c1.medium", "c1.micro", "c1.nano", "c1.small", "c1.xlarge", "large", "m1.2xlarge", "m1.4xlarge", "m1.large", "m1.medium", "m1.micro", "m1.nano", "m1.small", "m1.xlarge", "medium", "micro", "nano", "s1.2xlarge", "s1.4xlarge", "s1.large", "s1.medium", "s1.micro", "s1.nano", "s1.small", "s1.xlarge", "small", "t1.2xlarge", "t1.4xlarge", "t1.large", "t1.medium", "t1.micro", "t1.nano", "t1.small", "t1.xlarge", "u1.2xlarge", "u1.4xlarge", "u1.large", "u1.medium", "u1.micro", "u1.nano", "u1.small", "u1.xlarge", "xlarge")`

### `scheduling_class`

- mode: hand-written `optional`, generated `optional+computed`
- validators: hand-written `stringvalidator.lengthBetweenValidator: string length must be between 1 and 63`, generated `stringvalidator.lengthAtMostValidator: string length must be at most 63`

### `shards`

- default: hand-written `value defaults to 1`, generated `none`

### `size`

- default: hand-written `value defaults to 10Gi`, generated `none`
- validators: hand-written `none`, generated `RegexMatches(^(\+|-)?(([0-9]+(\.[0-9]*)?)|(\.[0-9]+))(([KMGTPE]i)|[numkMGTPE]|([eE](\+|-)?(([0-9]+(\.[0-9]*)?)|(\.[0-9]+))))?$)`

### `storage_class`

- default: hand-written `value defaults to `, generated `none`

### `users`

- mode: hand-written `optional`, generated `optional+computed`

### `users.password`

- sensitive: hand-written `true`, generated `false`
- plan modifiers: hand-written `stringplanmodifier.useNonNullStateForUnknown: Once set to a non-null value, the value of this attribute in state will not change.`, generated `none`

### `users.readonly`

- default: hand-written `value defaults to false`, generated `none`

### `version`

- plan modifiers: hand-written `stringplanmodifier.useNonNullStateForUnknown: Once set to a non-null value, the value of this attribute in state will not change.`, generated `none`

## Descriptions that differ

- `backup`
  - hand-written: Backup configuration. Backups to the platform-managed bucket need `enabled = true` and `use_system_bucket = true` here, plus a `cozystack_backup_plan` or `cozystack_backup_job` on a BackupClass such as the platform `cozy-default`. The per-release S3 settings are deprecated upstream in favour of the platform-managed backup class and are deliberately left unmanaged, so a configuration that sets `enabled = true` without `use_system_bucket = true`, which would back up with them, fails the plan. A flag left out of the configuration, by omitting the block or `enabled` inside it, is not written, except that a flag stored as `true` keeps being written; set it to `false` to turn it off. A replacement is planned as a create with no prior state, so a stored `true` is not written into the new object: a flag that has to survive a replacement must be set in the configuration. Like every unmanaged part of the spec, the other backup fields set outside Terraform are not carried over by an apply.
  - generated: Backup configuration. Written to `backup`.
- `backup.enabled`
  - hand-written: Value of `backup.enabled`, the chart's own backup switch.
  - generated: Enable backup integration. Written to `backup.enabled`. The chart default is `false`.
- `backup.use_system_bucket`
  - hand-written: Value of `backup.useSystemBucket`: take bucket coordinates and credentials from the platform-managed system bucket instead of per-release S3 settings.
  - generated: Opt-in: when true, the chart-emitted `<release>-backup-s3` Secret is skipped and the `clickhouse-backup` sidecar reads bucket coordinates + S3 credentials from the platform-projected `cozy-backups-creds` Secret. Written to `backup.useSystemBucket`. The chart default is `false`.
- `log_storage_size`
  - hand-written: Persistent volume size for logs (quantity, e.g. `2Gi`).
  - generated: Size of Persistent Volume for logs. Written to `logStorageSize`. The chart default is `2Gi`.
- `log_ttl`
  - hand-written: Log retention in days.
  - generated: TTL (expiration time) for `query_log` and `query_thread_log`. Written to `logTTL`. The chart default is `15`.
- `name`
  - hand-written: ClickHouse instance name (`metadata.name`). Immutable.
  - generated: ClickHouse name (`metadata.name`). Immutable.
- `replicas`
  - hand-written: Number of ClickHouse replicas per shard.
  - generated: Number of ClickHouse replicas. Written to `replicas`. The chart default is `2`.
- `resources`
  - hand-written: Explicit CPU and memory per replica; overrides `resources_preset` for any field set.
  - generated: Explicit CPU and memory configuration for each ClickHouse replica. Written to `resources`.
- `resources.cpu`
  - hand-written: CPU available to each replica (quantity, e.g. `500m`).
  - generated: CPU available to each replica. Written to `resources.cpu`.
- `resources.memory`
  - hand-written: Memory available to each replica (quantity, e.g. `512Mi`).
  - generated: Memory (RAM) available to each replica. Written to `resources.memory`.
- `resources_preset`
  - hand-written: Sizing preset applied when `resources` is omitted.
  - generated: Default sizing preset used when `resources` is omitted. Written to `resourcesPreset`; one of `t1.nano`, `t1.micro`, `t1.small`, `t1.medium`, `t1.large`, `t1.xlarge`, `t1.2xlarge`, `t1.4xlarge`, `c1.nano`, `c1.micro`, `c1.small`, `c1.medium`, `c1.large`, `c1.xlarge`, `c1.2xlarge`, `c1.4xlarge`, `s1.nano`, `s1.micro`, `s1.small`, `s1.medium`, `s1.large`, `s1.xlarge`, `s1.2xlarge`, `s1.4xlarge`, `u1.nano`, `u1.micro`, `u1.small`, `u1.medium`, `u1.large`, `u1.xlarge`, `u1.2xlarge`, `u1.4xlarge`, `m1.nano`, `m1.micro`, `m1.small`, `m1.medium`, `m1.large`, `m1.xlarge`, `m1.2xlarge`, `m1.4xlarge`, `nano`, `micro`, `small`, `medium`, `large`, `xlarge`, `2xlarge`. The chart default is `t1.small`.
- `scheduling_class`
  - hand-written: SchedulingClass (`cozystack_scheduling_class`) written to the application's `schedulingClass`, for its pods to use in place of the tenant's class. An unset value is left out of every request; without an installation default for it, the server's empty default reads back as null. Cozystack decides which class the pods actually get and may reject or override this value.
  - generated: Name of a SchedulingClass CR (cluster-scoped, group cozystack.io) used in place of the tenant's for this application's pods. Written to `schedulingClass`. The chart default is an empty string.
- `shards`
  - hand-written: Number of ClickHouse shards.
  - generated: Number of ClickHouse shards. Written to `shards`. The chart default is `1`.
- `size`
  - hand-written: Persistent volume size for data (quantity, e.g. `10Gi`).
  - generated: Persistent Volume Claim size available for application data. Written to `size`. The chart default is `10Gi`.
- `storage_class`
  - hand-written: StorageClass used to store the data. Changing a value set here replaces the object, because an existing volume is never migrated to another class. Removing the attribute from the configuration does not: the object keeps its volumes and the recorded class reverts to the default.
  - generated: StorageClass used to store the data. Written to `storageClass`. The chart default is an empty string.
- `users`
  - hand-written: ClickHouse users keyed by user name.
  - generated: Users configuration map. Written to `users`.
- `users.password`
  - hand-written: Password for the user (autogenerated when omitted). Removing it from the configuration keeps the password stored in the spec on an in-place update.
  - generated: Password for the user. Written to `users.password`.
- `users.readonly`
  - hand-written: Whether the user has read-only access.
  - generated: User is readonly (default: false). Written to `users.readonly`.
- `version`
  - hand-written: ClickHouse major.minor version (`v25.8`, `v25.3`, `v24.9`), applied to both the server and Keeper images. Follows the platform default (`v24.9`) on create while unset; removing the attribute later keeps the running version. Only increase it: a downgrade is unsafe, because an older server cannot read data written by a newer one and Keeper snapshots are not backward compatible.
  - generated: ClickHouse major.minor version to deploy. Written to `version`; one of `v25.8`, `v25.3`, `v24.9`. The chart default is `v24.9`.
