# openbao: hand-written vs generated resource schema

| Identical | Description only | Different | Added | Missing |
| --- | --- | --- | --- | --- |
| 7 | 7 | 11 | 0 | 0 |

## Added (in the API, not modelled by hand)


## Missing (hand-written only)


## Different

### `external`

- default: hand-written `value defaults to false`, generated `none`

### `replicas`

- default: hand-written `value defaults to 1`, generated `none`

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

### `seal`

- plan modifiers: hand-written `provider.openbaoSealKeepsTheKeyInUse: On an in-place update, keeps the stored seal type, Secret names and key identifiers when the configuration leaves them out.`, generated `none`

### `size`

- default: hand-written `value defaults to 10Gi`, generated `none`
- validators: hand-written `none`, generated `RegexMatches(^(\+|-)?(([0-9]+(\.[0-9]*)?)|(\.[0-9]+))(([KMGTPE]i)|[numkMGTPE]|([eE](\+|-)?(([0-9]+(\.[0-9]*)?)|(\.[0-9]+))))?$)`

### `storage_class`

- default: hand-written `value defaults to `, generated `none`
- validators: hand-written `none`, generated `RegexMatches(^([a-z0-9]([-a-z0-9]*[a-z0-9])?(\.[a-z0-9]([-a-z0-9]*[a-z0-9])?)*)?$); stringvalidator.lengthAtMostValidator: string length must be at most 253`

### `ui`

- default: hand-written `value defaults to true`, generated `none`

## Descriptions that differ

- `external`
  - hand-written: Enable external access from outside the cluster.
  - generated: Enable external access from outside the cluster. Written to `external`. The chart default is `false`.
- `name`
  - hand-written: OpenBAO instance name (`metadata.name`). Immutable.
  - generated: OpenBAO name (`metadata.name`). Immutable.
- `replicas`
  - hand-written: Number of OpenBAO replicas.
  - generated: Number of OpenBAO replicas. Written to `replicas`. The chart default is `1`.
- `resources`
  - hand-written: Explicit CPU and memory per replica; overrides `resources_preset` for any field set.
  - generated: Explicit CPU and memory configuration for each OpenBAO replica. Written to `resources`.
- `resources.cpu`
  - hand-written: CPU available to each replica (quantity, e.g. `500m`).
  - generated: CPU available to each replica. Written to `resources.cpu`.
- `resources.memory`
  - hand-written: Memory available to each replica (quantity, e.g. `512Mi`).
  - generated: Memory (RAM) available to each replica. Written to `resources.memory`.
- `resources_preset`
  - hand-written: Sizing preset applied when `resources` is omitted (e.g. `t1.small`).
  - generated: Default sizing preset used when `resources` is omitted. Written to `resourcesPreset`; one of `t1.nano`, `t1.micro`, `t1.small`, `t1.medium`, `t1.large`, `t1.xlarge`, `t1.2xlarge`, `t1.4xlarge`, `c1.nano`, `c1.micro`, `c1.small`, `c1.medium`, `c1.large`, `c1.xlarge`, `c1.2xlarge`, `c1.4xlarge`, `s1.nano`, `s1.micro`, `s1.small`, `s1.medium`, `s1.large`, `s1.xlarge`, `s1.2xlarge`, `s1.4xlarge`, `u1.nano`, `u1.micro`, `u1.small`, `u1.medium`, `u1.large`, `u1.xlarge`, `u1.2xlarge`, `u1.4xlarge`, `m1.nano`, `m1.micro`, `m1.small`, `m1.medium`, `m1.large`, `m1.xlarge`, `m1.2xlarge`, `m1.4xlarge`, `nano`, `micro`, `small`, `medium`, `large`, `xlarge`, `2xlarge`. The chart default is `t1.small`.
- `scheduling_class`
  - hand-written: SchedulingClass (`cozystack_scheduling_class`) written to the application's `schedulingClass`, for its pods to use in place of the tenant's class. An unset value is left out of every request; without an installation default for it, the server's empty default reads back as null. Cozystack decides which class the pods actually get and may reject or override this value.
  - generated: Name of a SchedulingClass CR (cluster-scoped, group cozystack.io) used in place of the tenant's for this application's pods. Written to `schedulingClass`. The chart default is an empty string.
- `seal`
  - hand-written: Seal configuration, written to `seal`.
  - generated: Seal configuration. Written to `seal`.
- `seal.allow_migration`
  - hand-written: Acknowledgement of a seal migration, written to `seal.allowMigration`. Unset, the field is left out of every request and the value the server applies is read back. Removing a configured value plans no change: the spec keeps it until an update made for another reason leaves it out.
  - generated: Acknowledge a seal migration. Written to `seal.allowMigration`. The chart default is `false`.
- `seal.key_id`
  - hand-written: Identifier of the current key, written to `seal.keyId`. Required when `type` is `static`. Unset on create, the field is left out of the request and the value the server applies is read back. An in-place update with it left out of the configuration keeps the stored value.
  - generated: Permanent identifier of the current key. Written to `seal.keyId`. The chart default is an empty string.
- `seal.previous_key_id`
  - hand-written: Identifier of the previous key, written to `seal.previousKeyId`. Unset on create, the field is left out of the request and the value the server applies is read back. An in-place update with it left out of the configuration keeps the stored value. To remove it, set `""`.
  - generated: Identifier of the previous key, with the same character constraints as `keyId`. Written to `seal.previousKeyId`. The chart default is an empty string.
- `seal.previous_secret_name`
  - hand-written: Name of the Secret holding the previous key during a key rotation, written to `seal.previousSecretName`. Unset on create, the field is left out of the request and the value the server applies is read back. An in-place update with it left out of the configuration keeps the stored value. To remove it, set `""`.
  - generated: Secret holding the previous key during an n-1 key rotation, with the same name constraints as `secretName`. Written to `seal.previousSecretName`. The chart default is an empty string.
- `seal.secret_name`
  - hand-written: Name of an existing Secret in the tenant namespace whose `key` entry holds the current key, written to `seal.secretName`. Required when `type` is `static`. Unset on create, the field is left out of the request and the value the server applies is read back. An in-place update with it left out of the configuration keeps the stored value.
  - generated: Existing Secret in the tenant namespace whose key `key` holds the base64 text of 32 random bytes (for example `openssl rand -base64 32`). Written to `seal.secretName`. The chart default is an empty string.
- `seal.type`
  - hand-written: Seal type, written to `seal.type`: `shamir` or `static`. Unset on create, the field is left out of the request and the value the server applies is read back. An in-place update with it left out of the configuration keeps the stored value.
  - generated: Seal type. Written to `seal.type`; one of `shamir`, `static`. The chart default is `shamir`.
- `size`
  - hand-written: Persistent volume size (quantity, e.g. `10Gi`).
  - generated: Persistent Volume Claim size for data storage. Written to `size`. The chart default is `10Gi`.
- `storage_class`
  - hand-written: StorageClass used to store the data. Changing a value set here replaces the object, because an existing volume is never migrated to another class. Removing the attribute from the configuration does not: the object keeps its volumes and the recorded class reverts to the default.
  - generated: StorageClass used to store the data. Written to `storageClass`. The chart default is an empty string.
- `ui`
  - hand-written: Enable the OpenBAO web UI.
  - generated: Enable the OpenBAO web UI. Written to `ui`. The chart default is `true`.
