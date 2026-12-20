# foundationdb: hand-written vs generated resource schema

| Identical | Description only | Different | Added | Missing |
| --- | --- | --- | --- | --- |
| 7 | 1 | 12 | 25 | 0 |

## Added (in the API, not modelled by hand)

- `backup` SingleNested, optional+computed
- `backup.enabled` Bool, optional+computed
- `backup.retention_policy` String, optional+computed
- `backup.s3` SingleNested, optional+computed
- `backup.s3.bucket` String, optional+computed
- `backup.s3.credentials` SingleNested, optional+computed
- `backup.s3.credentials.access_key_id` String, optional+computed
- `backup.s3.credentials.secret_access_key` String, optional+computed
- `backup.s3.endpoint` String, optional+computed
- `backup.s3.region` String, optional+computed
- `cluster` SingleNested, optional+computed
- `cluster.fault_domain` SingleNested, optional+computed
- `cluster.fault_domain.key` String, optional+computed
- `cluster.fault_domain.value_from` String, optional+computed
- `cluster.process_counts` SingleNested, optional+computed
- `cluster.process_counts.cluster_controller` Int64, optional+computed
- `cluster.process_counts.stateless` Int64, optional+computed
- `cluster.process_counts.storage` Int64, optional+computed
- `cluster.redundancy_mode` String, optional+computed
- `cluster.storage_engine` String, optional+computed
- `monitoring` SingleNested, optional+computed
- `monitoring.enabled` Bool, optional+computed
- `security_context` SingleNested, optional+computed
- `security_context.run_as_group` Int64, optional+computed
- `security_context.run_as_user` Int64, optional+computed

## Missing (hand-written only)


## Different

### `automatic_replacements`

- default: hand-written `value defaults to true`, generated `none`

### `custom_parameters`

- mode: hand-written `optional`, generated `optional+computed`

### `image_type`

- default: hand-written `value defaults to unified`, generated `none`

### `resources`

- mode: hand-written `optional`, generated `optional+computed`

### `resources.cpu`

- mode: hand-written `optional`, generated `optional+computed`
- validators: hand-written `none`, generated `RegexMatches(^(\+|-)?(([0-9]+(\.[0-9]*)?)|(\.[0-9]+))(([KMGTPE]i)|[numkMGTPE]|([eE](\+|-)?(([0-9]+(\.[0-9]*)?)|(\.[0-9]+))))?$)`

### `resources.memory`

- mode: hand-written `optional`, generated `optional+computed`
- validators: hand-written `none`, generated `RegexMatches(^(\+|-)?(([0-9]+(\.[0-9]*)?)|(\.[0-9]+))(([KMGTPE]i)|[numkMGTPE]|([eE](\+|-)?(([0-9]+(\.[0-9]*)?)|(\.[0-9]+))))?$)`

### `resources_preset`

- default: hand-written `value defaults to c1.small`, generated `none`
- validators: hand-written `none`, generated `OneOf("2xlarge", "c1.2xlarge", "c1.4xlarge", "c1.large", "c1.medium", "c1.micro", "c1.nano", "c1.small", "c1.xlarge", "large", "m1.2xlarge", "m1.4xlarge", "m1.large", "m1.medium", "m1.micro", "m1.nano", "m1.small", "m1.xlarge", "medium", "micro", "nano", "s1.2xlarge", "s1.4xlarge", "s1.large", "s1.medium", "s1.micro", "s1.nano", "s1.small", "s1.xlarge", "small", "t1.2xlarge", "t1.4xlarge", "t1.large", "t1.medium", "t1.micro", "t1.nano", "t1.small", "t1.xlarge", "u1.2xlarge", "u1.4xlarge", "u1.large", "u1.medium", "u1.micro", "u1.nano", "u1.small", "u1.xlarge", "xlarge")`

### `scheduling_class`

- mode: hand-written `optional`, generated `optional+computed`
- validators: hand-written `stringvalidator.lengthBetweenValidator: string length must be between 1 and 63`, generated `stringvalidator.lengthAtMostValidator: string length must be at most 63`

### `storage`

- default: hand-written `value defaults to {"size":"16Gi","storage_class":""}`, generated `none`

### `storage.size`

- default: hand-written `value defaults to 16Gi`, generated `none`
- validators: hand-written `none`, generated `RegexMatches(^(\+|-)?(([0-9]+(\.[0-9]*)?)|(\.[0-9]+))(([KMGTPE]i)|[numkMGTPE]|([eE](\+|-)?(([0-9]+(\.[0-9]*)?)|(\.[0-9]+))))?$)`

### `storage.storage_class`

- default: hand-written `value defaults to `, generated `none`
- validators: hand-written `none`, generated `RegexMatches(^([a-z0-9]([-a-z0-9]*[a-z0-9])?(\.[a-z0-9]([-a-z0-9]*[a-z0-9])?)*)?$); stringvalidator.lengthAtMostValidator: string length must be at most 253`

### `version`

- plan modifiers: hand-written `stringplanmodifier.useNonNullStateForUnknown: Once set to a non-null value, the value of this attribute in state will not change.`, generated `none`

## Descriptions that differ

- `automatic_replacements`
  - hand-written: Enable automatic pod replacements.
  - generated: Enable automatic pod replacements. Written to `automaticReplacements`. The chart default is `true`.
- `custom_parameters`
  - hand-written: Custom parameters passed to FoundationDB.
  - generated: Custom parameters to pass to FoundationDB. Written to `customParameters`.
- `image_type`
  - hand-written: Container image deployment type (`unified` or `split`).
  - generated: Container image deployment type. Written to `imageType`; one of `unified`, `split`. The chart default is `split`.
- `name`
  - hand-written: FoundationDB instance name (`metadata.name`). Immutable.
  - generated: FoundationDB name (`metadata.name`). Immutable.
- `resources`
  - hand-written: Explicit CPU and memory per replica; overrides `resources_preset` for any field set.
  - generated: Explicit CPU and memory configuration for each FoundationDB instance. Written to `resources`.
- `resources.cpu`
  - hand-written: CPU available to each replica (quantity, e.g. `500m`).
  - generated: CPU available to each instance. Written to `resources.cpu`.
- `resources.memory`
  - hand-written: Memory available to each replica (quantity, e.g. `512Mi`).
  - generated: Memory (RAM) available to each instance. Written to `resources.memory`.
- `resources_preset`
  - hand-written: Sizing preset applied when `resources` is omitted.
  - generated: Default sizing preset used when `resources` is omitted. Written to `resourcesPreset`; one of `t1.nano`, `t1.micro`, `t1.small`, `t1.medium`, `t1.large`, `t1.xlarge`, `t1.2xlarge`, `t1.4xlarge`, `c1.nano`, `c1.micro`, `c1.small`, `c1.medium`, `c1.large`, `c1.xlarge`, `c1.2xlarge`, `c1.4xlarge`, `s1.nano`, `s1.micro`, `s1.small`, `s1.medium`, `s1.large`, `s1.xlarge`, `s1.2xlarge`, `s1.4xlarge`, `u1.nano`, `u1.micro`, `u1.small`, `u1.medium`, `u1.large`, `u1.xlarge`, `u1.2xlarge`, `u1.4xlarge`, `m1.nano`, `m1.micro`, `m1.small`, `m1.medium`, `m1.large`, `m1.xlarge`, `m1.2xlarge`, `m1.4xlarge`, `nano`, `micro`, `small`, `medium`, `large`, `xlarge`, `2xlarge`. The chart default is `c1.small`.
- `scheduling_class`
  - hand-written: SchedulingClass (`cozystack_scheduling_class`) written to the application's `schedulingClass`, for its pods to use in place of the tenant's class. An unset value is left out of every request; without an installation default for it, the server's empty default reads back as null. Cozystack decides which class the pods actually get and may reject or override this value.
  - generated: Name of a SchedulingClass CR (cluster-scoped, group cozystack.io) used in place of the tenant's for this application's pods. Written to `schedulingClass`. The chart default is an empty string.
- `storage`
  - hand-written: Persistent storage configuration.
  - generated: Storage configuration. Written to `storage`.
- `storage.size`
  - hand-written: Size of persistent volumes for each instance.
  - generated: Size of persistent volumes for each instance. Written to `storage.size`. The chart default is `16Gi`.
- `storage.storage_class`
  - hand-written: StorageClass used to store the data. Changing a value set here replaces the object, because an existing volume is never migrated to another class. Removing the attribute from the configuration does not: the object keeps its volumes and the recorded class reverts to the default.
  - generated: Storage class (if not set, uses cluster default). Written to `storage.storageClass`. The chart default is an empty string.
- `version`
  - hand-written: FoundationDB major.minor version (`v7.4` or `v7.3`), written to the spec's `version`. When unset, the provider leaves it to the server default `v7.3` on create and writes back the version in state on update. The FoundationDB operator refuses to move a cluster to an older minor version.
  - generated: FoundationDB major.minor version to deploy. Written to `version`; one of `v7.4`, `v7.3`. The chart default is `v7.3`.
