# kafka: hand-written vs generated resource schema

| Identical | Description only | Different | Added | Missing |
| --- | --- | --- | --- | --- |
| 7 | 1 | 17 | 3 | 0 |

## Added (in the API, not modelled by hand)

- `kafka.controller_storage_size` String, optional+computed
- `topics.config` String(jsontypes.NormalizedType), optional+computed
- `version` String, optional+computed

## Missing (hand-written only)


## Different

### `external`

- default: hand-written `value defaults to false`, generated `none`

### `kafka`

- default: hand-written `value defaults to {"replicas":3,"resources":<null>,"resources_preset":"c1.small","size":"10Gi","storage_class":""}`, generated `none`

### `kafka.replicas`

- default: hand-written `value defaults to 3`, generated `none`

### `kafka.resources`

- default: hand-written `value defaults to <null>`, generated `none`

### `kafka.resources.cpu`

- mode: hand-written `optional`, generated `optional+computed`
- validators: hand-written `none`, generated `RegexMatches(^(\+|-)?(([0-9]+(\.[0-9]*)?)|(\.[0-9]+))(([KMGTPE]i)|[numkMGTPE]|([eE](\+|-)?(([0-9]+(\.[0-9]*)?)|(\.[0-9]+))))?$)`

### `kafka.resources.memory`

- mode: hand-written `optional`, generated `optional+computed`
- validators: hand-written `none`, generated `RegexMatches(^(\+|-)?(([0-9]+(\.[0-9]*)?)|(\.[0-9]+))(([KMGTPE]i)|[numkMGTPE]|([eE](\+|-)?(([0-9]+(\.[0-9]*)?)|(\.[0-9]+))))?$)`

### `kafka.resources_preset`

- default: hand-written `value defaults to c1.small`, generated `none`
- validators: hand-written `none`, generated `OneOf("2xlarge", "c1.2xlarge", "c1.4xlarge", "c1.large", "c1.medium", "c1.micro", "c1.nano", "c1.small", "c1.xlarge", "large", "m1.2xlarge", "m1.4xlarge", "m1.large", "m1.medium", "m1.micro", "m1.nano", "m1.small", "m1.xlarge", "medium", "micro", "nano", "s1.2xlarge", "s1.4xlarge", "s1.large", "s1.medium", "s1.micro", "s1.nano", "s1.small", "s1.xlarge", "small", "t1.2xlarge", "t1.4xlarge", "t1.large", "t1.medium", "t1.micro", "t1.nano", "t1.small", "t1.xlarge", "u1.2xlarge", "u1.4xlarge", "u1.large", "u1.medium", "u1.micro", "u1.nano", "u1.small", "u1.xlarge", "xlarge")`

### `kafka.size`

- default: hand-written `value defaults to 10Gi`, generated `none`
- validators: hand-written `none`, generated `RegexMatches(^(\+|-)?(([0-9]+(\.[0-9]*)?)|(\.[0-9]+))(([KMGTPE]i)|[numkMGTPE]|([eE](\+|-)?(([0-9]+(\.[0-9]*)?)|(\.[0-9]+))))?$)`

### `kafka.storage_class`

- default: hand-written `value defaults to `, generated `none`
- validators: hand-written `none`, generated `RegexMatches(^([a-z0-9]([-a-z0-9]*[a-z0-9])?(\.[a-z0-9]([-a-z0-9]*[a-z0-9])?)*)?$); stringvalidator.lengthAtMostValidator: string length must be at most 253`

### `scheduling_class`

- mode: hand-written `optional`, generated `optional+computed`
- validators: hand-written `stringvalidator.lengthBetweenValidator: string length must be between 1 and 63`, generated `stringvalidator.lengthAtMostValidator: string length must be at most 63`

### `tls`

- mode: hand-written `optional`, generated `optional+computed`

### `tls.enabled`

- mode: hand-written `required`, generated `optional+computed`

### `topics`

- mode: hand-written `optional`, generated `optional+computed`

### `topics.name`

- mode: hand-written `required`, generated `optional+computed`
- validators: hand-written `none`, generated `RegexMatches(^[a-zA-Z0-9._-]+$); provider.requiredInConfigValidator: must be set when the enclosing object is configured; stringvalidator.lengthAtMostValidator: string length must be at most 249`

### `topics.partitions`

- mode: hand-written `required`, generated `optional+computed`
- validators: hand-written `none`, generated `provider.requiredInConfigValidator: must be set when the enclosing object is configured`

### `topics.replicas`

- mode: hand-written `required`, generated `optional+computed`
- validators: hand-written `none`, generated `provider.requiredInConfigValidator: must be set when the enclosing object is configured`

### `users`

- validators: hand-written `mapvalidator.keysAreValidator: key must satisfy all validations: must contain only lowercase letters, digits and "-", and start and end with a letter or a digit`, generated `none`
- plan modifiers: hand-written `mapplanmodifier.useNonNullStateForUnknown: Once set to a non-null value, the value of this attribute in state will not change.`, generated `none`

## Descriptions that differ

- `external`
  - hand-written: Enable external access from outside the cluster. The external listener on port 9094 accepts only the SCRAM-SHA-512 users declared in `users`.
  - generated: Enable external access from outside the cluster. Written to `external`. The chart default is `false`.
- `kafka`
  - hand-written: Kafka broker configuration.
  - generated: Kafka configuration. Written to `kafka`.
- `kafka.replicas`
  - hand-written: Number of replicas.
  - generated: Number of Kafka replicas. Written to `kafka.replicas`. The chart default is `3`.
- `kafka.resources`
  - hand-written: Explicit CPU and memory configuration. When omitted, the preset is applied.
  - generated: Explicit CPU and memory configuration. Written to `kafka.resources`.
- `kafka.resources.cpu`
  - hand-written: CPU available to each replica.
  - generated: CPU available to each replica. Written to `kafka.resources.cpu`.
- `kafka.resources.memory`
  - hand-written: Memory available to each replica.
  - generated: Memory (RAM) available to each replica. Written to `kafka.resources.memory`.
- `kafka.resources_preset`
  - hand-written: Default sizing preset used when `resources` is omitted.
  - generated: Default sizing preset used when `resources` is omitted. Written to `kafka.resourcesPreset`; one of `t1.nano`, `t1.micro`, `t1.small`, `t1.medium`, `t1.large`, `t1.xlarge`, `t1.2xlarge`, `t1.4xlarge`, `c1.nano`, `c1.micro`, `c1.small`, `c1.medium`, `c1.large`, `c1.xlarge`, `c1.2xlarge`, `c1.4xlarge`, `s1.nano`, `s1.micro`, `s1.small`, `s1.medium`, `s1.large`, `s1.xlarge`, `s1.2xlarge`, `s1.4xlarge`, `u1.nano`, `u1.micro`, `u1.small`, `u1.medium`, `u1.large`, `u1.xlarge`, `u1.2xlarge`, `u1.4xlarge`, `m1.nano`, `m1.micro`, `m1.small`, `m1.medium`, `m1.large`, `m1.xlarge`, `m1.2xlarge`, `m1.4xlarge`, `nano`, `micro`, `small`, `medium`, `large`, `xlarge`, `2xlarge`. The chart default is `c1.small`.
- `kafka.size`
  - hand-written: Persistent volume size (quantity, e.g. `10Gi`).
  - generated: Persistent Volume size for Kafka. Written to `kafka.size`. The chart default is `10Gi`.
- `kafka.storage_class`
  - hand-written: StorageClass used to store the data. Changing a value set here replaces the object, because an existing volume is never migrated to another class. Removing the attribute from the configuration does not: the object keeps its volumes and the recorded class reverts to the default.
  - generated: StorageClass used to store the Kafka data. Written to `kafka.storageClass`. The chart default is an empty string.
- `name`
  - hand-written: Kafka instance name (`metadata.name`). Immutable.
  - generated: Kafka name (`metadata.name`). Immutable.
- `scheduling_class`
  - hand-written: SchedulingClass (`cozystack_scheduling_class`) written to the application's `schedulingClass`, for its pods to use in place of the tenant's class. An unset value is left out of every request; without an installation default for it, the server's empty default reads back as null. Cozystack decides which class the pods actually get and may reject or override this value.
  - generated: Name of a SchedulingClass CR (cluster-scoped, group cozystack.io) used in place of the tenant's for this application's pods. Written to `schedulingClass`. The chart default is an empty string.
- `tls`
  - hand-written: TLS configuration for the external listener on port 9094. The internal listener on 9093 is always TLS, and Strimzi manages the cluster PKI itself. Omit the block to follow `external`; disabling TLS while `external` is true publishes Kafka in plaintext on a public address.
  - generated: TLS configuration. Written to `tls`.
- `tls.enabled`
  - hand-written: Whether TLS is enabled. Leave the whole block out to inherit `external`; set it to pin TLS on or off regardless of external access.
  - generated: Enable TLS on the external listener. Written to `tls.enabled`.
- `topics`
  - hand-written: Topics to provision.
  - generated: Topics configuration. Written to `topics`.
- `topics.name`
  - hand-written: Topic name.
  - generated: Topic name. Written to `topics.name`.
- `topics.partitions`
  - hand-written: Number of partitions.
  - generated: Number of partitions. Written to `topics.partitions`.
- `topics.replicas`
  - hand-written: Number of replicas.
  - generated: Number of replicas. Written to `topics.replicas`.
- `users`
  - hand-written: SCRAM-SHA-512 users of the external listener, keyed by user name, each with an empty object as its value (`users = { app = {} }`). A user name may contain only lowercase letters, digits and `-`, and must start and end with a letter or a digit. Each user logs in as `kafka-<name>.<user>`, where `<name>` is this instance's name; the Strimzi User Operator generates its password into the Secret of that name (keys `password` and `sasl.jaas.config`), and it cannot be set here. Every user can read and write every topic. Leaving the attribute unset keeps the users the instance already has; set `users = {}` to remove them all.
  - generated: Users allowed on the external listener. Written to `users`.
