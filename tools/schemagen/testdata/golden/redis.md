# redis: hand-written vs generated resource schema

| Identical | Description only | Different | Added | Missing |
| --- | --- | --- | --- | --- |
| 4 | 4 | 14 | 13 | 0 |

## Added (in the API, not modelled by hand)

- `affinity` SingleNested, optional+computed
- `affinity.redis` String(jsontypes.NormalizedType), optional+computed
- `affinity.sentinel` String(jsontypes.NormalizedType), optional+computed
- `maxmemory` String, optional
- `maxmemory_policy` String, optional+computed
- `min_replicas_max_lag` Int64, optional
- `min_replicas_to_write` Int64, optional
- `sentinel` SingleNested, optional+computed
- `sentinel.resources` SingleNested, optional+computed
- `sentinel.resources.cpu` String, optional+computed
- `sentinel.resources.memory` String, optional+computed
- `sentinel.resources_preset` String, optional+computed
- `snapshots` Bool, optional+computed

## Missing (hand-written only)


## Different

### `auth_enabled`

- default: hand-written `value defaults to true`, generated `none`

### `external`

- default: hand-written `value defaults to false`, generated `none`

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

- default: hand-written `value defaults to t1.nano`, generated `none`
- validators: hand-written `none`, generated `OneOf("2xlarge", "c1.2xlarge", "c1.4xlarge", "c1.large", "c1.medium", "c1.micro", "c1.nano", "c1.small", "c1.xlarge", "large", "m1.2xlarge", "m1.4xlarge", "m1.large", "m1.medium", "m1.micro", "m1.nano", "m1.small", "m1.xlarge", "medium", "micro", "nano", "s1.2xlarge", "s1.4xlarge", "s1.large", "s1.medium", "s1.micro", "s1.nano", "s1.small", "s1.xlarge", "small", "t1.2xlarge", "t1.4xlarge", "t1.large", "t1.medium", "t1.micro", "t1.nano", "t1.small", "t1.xlarge", "u1.2xlarge", "u1.4xlarge", "u1.large", "u1.medium", "u1.micro", "u1.nano", "u1.small", "u1.xlarge", "xlarge")`

### `scheduling_class`

- mode: hand-written `optional`, generated `optional+computed`
- validators: hand-written `stringvalidator.lengthBetweenValidator: string length must be between 1 and 63`, generated `stringvalidator.lengthAtMostValidator: string length must be at most 63`

### `size`

- default: hand-written `value defaults to 1Gi`, generated `none`
- validators: hand-written `none`, generated `RegexMatches(^(\+|-)?(([0-9]+(\.[0-9]*)?)|(\.[0-9]+))(([KMGTPE]i)|[numkMGTPE]|([eE](\+|-)?(([0-9]+(\.[0-9]*)?)|(\.[0-9]+))))?$)`

### `storage_class`

- default: hand-written `value defaults to `, generated `none`
- validators: hand-written `none`, generated `RegexMatches(^([a-z0-9]([-a-z0-9]*[a-z0-9])?(\.[a-z0-9]([-a-z0-9]*[a-z0-9])?)*)?$); stringvalidator.lengthAtMostValidator: string length must be at most 253`

### `tls`

- plan modifiers: hand-written `objectplanmodifier.useNonNullStateForUnknown: Once set to a non-null value, the value of this attribute in state will not change.`, generated `none`

### `tls.auth_clients`

- mode: hand-written `optional`, generated `optional+computed`

### `tls.enabled`

- mode: hand-written `required`, generated `optional+computed`

### `version`

- default: hand-written `value defaults to v8`, generated `none`

## Descriptions that differ

- `auth_enabled`
  - hand-written: Generate a password and require authentication.
  - generated: Enable password generation. Written to `authEnabled`. The chart default is `true`.
- `external`
  - hand-written: Enable external access from outside the cluster. Cozystack creates an external instance only together with `tls.enabled = true`, and refuses to turn external access on for an existing one.
  - generated: Enable external access from outside the cluster. Written to `external`. The chart default is `false`.
- `name`
  - hand-written: Redis instance name (`metadata.name`). Immutable.
  - generated: Redis name (`metadata.name`). Immutable.
- `namespace`
  - hand-written: Tenant namespace the instance is created in. Immutable.
  - generated: Tenant namespace the application is created in. Immutable.
- `ready`
  - hand-written: Whether the instance's `Ready` condition is true.
  - generated: Whether the application's `Ready` condition is true.
- `replicas`
  - hand-written: Number of Redis replicas.
  - generated: Number of Redis replicas. Written to `replicas`. The chart default is `2`.
- `resources`
  - hand-written: Explicit CPU and memory per replica. Overrides `resources_preset` for any field set.
  - generated: Explicit CPU and memory configuration for each Redis replica. Written to `resources`.
- `resources.cpu`
  - hand-written: CPU available to each replica (quantity, e.g. `500m`).
  - generated: CPU available to each replica. Written to `resources.cpu`.
- `resources.memory`
  - hand-written: Memory available to each replica (quantity, e.g. `512Mi`).
  - generated: Memory (RAM) available to each replica. Written to `resources.memory`.
- `resources_preset`
  - hand-written: Sizing preset applied when `resources` is omitted (e.g. `t1.nano`).
  - generated: Default sizing preset used when `resources` is omitted. Written to `resourcesPreset`; one of `t1.nano`, `t1.micro`, `t1.small`, `t1.medium`, `t1.large`, `t1.xlarge`, `t1.2xlarge`, `t1.4xlarge`, `c1.nano`, `c1.micro`, `c1.small`, `c1.medium`, `c1.large`, `c1.xlarge`, `c1.2xlarge`, `c1.4xlarge`, `s1.nano`, `s1.micro`, `s1.small`, `s1.medium`, `s1.large`, `s1.xlarge`, `s1.2xlarge`, `s1.4xlarge`, `u1.nano`, `u1.micro`, `u1.small`, `u1.medium`, `u1.large`, `u1.xlarge`, `u1.2xlarge`, `u1.4xlarge`, `m1.nano`, `m1.micro`, `m1.small`, `m1.medium`, `m1.large`, `m1.xlarge`, `m1.2xlarge`, `m1.4xlarge`, `nano`, `micro`, `small`, `medium`, `large`, `xlarge`, `2xlarge`. The chart default is `t1.nano`.
- `scheduling_class`
  - hand-written: SchedulingClass (`cozystack_scheduling_class`) written to the application's `schedulingClass`, for its pods to use in place of the tenant's class. An unset value is left out of every request; without an installation default for it, the server's empty default reads back as null. Cozystack decides which class the pods actually get and may reject or override this value.
  - generated: Name of a SchedulingClass CR (cluster-scoped, group cozystack.io) used in place of the tenant's for this application's pods. Written to `schedulingClass`. The chart default is an empty string.
- `size`
  - hand-written: Persistent volume size for application data (quantity, e.g. `1Gi`).
  - generated: Persistent Volume Claim size available for application data. Written to `size`. The chart default is `1Gi`.
- `storage_class`
  - hand-written: StorageClass used to store the data. Changing a value set here replaces the object, because an existing volume is never migrated to another class. Removing the attribute from the configuration does not: the object keeps its volumes and the recorded class reverts to the default.
  - generated: StorageClass used to store the data. Written to `storageClass`. The chart default is an empty string.
- `tls`
  - hand-written: TLS settings, written to the spec's `tls`. When the block is unset, the provider writes back the values in state, and leaves `tls` out of the spec when state has none.
  - generated: TLS configuration. Written to `tls`.
- `tls.auth_clients`
  - hand-written: Written to `tls.authClients` (`no`, `optional` or `yes`); left out when unset.
  - generated: Maps to the Redis `tls-auth-clients` directive. Written to `tls.authClients`; one of `no`, `optional`, `yes`.
- `tls.enabled`
  - hand-written: Written to `tls.enabled`. Cozystack refuses to create an instance with `external = true` unless this is `true`. The redis operator rejects turning it on or off for an existing instance.
  - generated: Enable TLS for Redis and Sentinel connections. Written to `tls.enabled`.
- `uid`
  - hand-written: Server-assigned object UID (`metadata.uid`).
  - generated: Server-assigned object UID (`metadata.uid`). Stable across updates; changes on recreate.
- `version`
  - hand-written: Redis major version to deploy (`v7` or `v8`).
  - generated: Redis major version to deploy. Written to `version`; one of `v8`, `v7`. The chart default is `v8`.
