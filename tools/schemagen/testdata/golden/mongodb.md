# mongodb: hand-written vs generated resource schema

| Identical | Description only | Different | Added | Missing |
| --- | --- | --- | --- | --- |
| 7 | 1 | 17 | 22 | 0 |

## Added (in the API, not modelled by hand)

- `backup` SingleNested, optional+computed
- `backup.destination_path` String, optional+computed
- `backup.enabled` Bool, optional+computed
- `backup.endpoint_url` String, optional+computed
- `backup.insecure_skip_tls_verify` Bool, optional+computed
- `backup.retention_policy` String, optional+computed
- `backup.s3_access_key` String, optional+computed
- `backup.s3_secret_key` String, optional+computed
- `backup.schedule` String, optional+computed
- `backup.use_system_bucket` Bool, optional+computed
- `bootstrap` SingleNested, optional+computed
- `bootstrap.backup_name` String, optional+computed
- `bootstrap.enabled` Bool, optional+computed
- `bootstrap.recovery_time` String, optional+computed
- `sharding_config` SingleNested, optional+computed
- `sharding_config.config_server_size` String, optional+computed
- `sharding_config.config_servers` Int64, optional+computed
- `sharding_config.mongos` Int64, optional+computed
- `sharding_config.shards` ListNested, optional+computed
- `sharding_config.shards.name` String, optional+computed
- `sharding_config.shards.replicas` Int64, optional+computed
- `sharding_config.shards.size` String, optional+computed

## Missing (hand-written only)


## Different

### `databases`

- mode: hand-written `optional`, generated `optional+computed`

### `databases.roles`

- mode: hand-written `optional`, generated `optional+computed`

### `databases.roles.admin`

- mode: hand-written `optional`, generated `optional+computed`

### `databases.roles.readonly`

- mode: hand-written `optional`, generated `optional+computed`

### `external`

- default: hand-written `value defaults to false`, generated `none`

### `replicas`

- default: hand-written `value defaults to 3`, generated `none`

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

### `sharding`

- default: hand-written `value defaults to false`, generated `none`

### `size`

- default: hand-written `value defaults to 10Gi`, generated `none`
- validators: hand-written `none`, generated `RegexMatches(^(\+|-)?(([0-9]+(\.[0-9]*)?)|(\.[0-9]+))(([KMGTPE]i)|[numkMGTPE]|([eE](\+|-)?(([0-9]+(\.[0-9]*)?)|(\.[0-9]+))))?$)`

### `storage_class`

- default: hand-written `value defaults to `, generated `none`
- validators: hand-written `none`, generated `RegexMatches(^([a-z0-9]([-a-z0-9]*[a-z0-9])?(\.[a-z0-9]([-a-z0-9]*[a-z0-9])?)*)?$); stringvalidator.lengthAtMostValidator: string length must be at most 253`

### `users`

- mode: hand-written `optional`, generated `optional+computed`

### `users.password`

- sensitive: hand-written `true`, generated `false`
- plan modifiers: hand-written `stringplanmodifier.useNonNullStateForUnknown: Once set to a non-null value, the value of this attribute in state will not change.`, generated `none`

### `version`

- default: hand-written `value defaults to v8`, generated `none`

## Descriptions that differ

- `databases`
  - hand-written: Databases keyed by name, each with admin/readonly user roles.
  - generated: Databases configuration map. Written to `databases`.
- `databases.roles`
  - hand-written: User roles for this entry.
  - generated: Roles assigned to users. Written to `databases.roles`.
- `databases.roles.admin`
  - hand-written: Users with admin privileges.
  - generated: List of users with admin privileges (readWrite + dbAdmin). Written to `databases.roles.admin`.
- `databases.roles.readonly`
  - hand-written: Users with read-only privileges.
  - generated: List of users with read-only privileges. Written to `databases.roles.readonly`.
- `external`
  - hand-written: Enable external access from outside the cluster.
  - generated: Enable external access from outside the cluster. Written to `external`. The chart default is `false`.
- `name`
  - hand-written: MongoDB instance name (`metadata.name`). Immutable.
  - generated: MongoDB name (`metadata.name`). Immutable.
- `replicas`
  - hand-written: Number of MongoDB replicas.
  - generated: Number of MongoDB replicas in replica set. Written to `replicas`. The chart default is `3`.
- `resources`
  - hand-written: Explicit CPU and memory per replica; overrides `resources_preset` for any field set.
  - generated: Explicit CPU and memory configuration for each MongoDB replica. Written to `resources`.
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
- `sharding`
  - hand-written: Enable sharding (detailed shardingConfig uses server defaults).
  - generated: Enable sharded cluster mode. Written to `sharding`. The chart default is `false`.
- `size`
  - hand-written: Persistent volume size (quantity, e.g. `10Gi`).
  - generated: Persistent Volume Claim size available for application data. Written to `size`. The chart default is `10Gi`.
- `storage_class`
  - hand-written: StorageClass used to store the data. Changing a value set here replaces the object, because an existing volume is never migrated to another class. Removing the attribute from the configuration does not: the object keeps its volumes and the recorded class reverts to the default.
  - generated: StorageClass used to store the data. Written to `storageClass`. The chart default is an empty string.
- `users`
  - hand-written: MongoDB users keyed by user name.
  - generated: Users configuration map. Written to `users`.
- `users.password`
  - hand-written: Password for the user (autogenerated when omitted). Removing it from the configuration keeps the password stored in the spec on an in-place update.
  - generated: Password for the user (auto-generated if omitted). Written to `users.password`.
- `version`
  - hand-written: MongoDB major version (`v8`, `v7`, `v6`).
  - generated: MongoDB major version to deploy. Written to `version`; one of `v8`, `v7`, `v6`. The chart default is `v8`.
