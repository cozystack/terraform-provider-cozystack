# rabbitmq: hand-written vs generated resource schema

| Identical | Description only | Different | Added | Missing |
| --- | --- | --- | --- | --- |
| 7 | 2 | 19 | 0 | 0 |

## Added (in the API, not modelled by hand)


## Missing (hand-written only)


## Different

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

- default: hand-written `value defaults to s1.nano`, generated `none`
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

### `tls.disable_non_tls_listeners`

- mode: hand-written `optional`, generated `optional+computed`

### `tls.enabled`

- mode: hand-written `optional`, generated `optional+computed`
- validators: hand-written `schemavalidator.AtLeastOneOfValidator: Ensure that at least one attribute from this collection is set: [<.disable_non_tls_listeners]`, generated `none`

### `users`

- mode: hand-written `optional`, generated `optional+computed`

### `users.password`

- sensitive: hand-written `true`, generated `false`
- plan modifiers: hand-written `stringplanmodifier.useNonNullStateForUnknown: Once set to a non-null value, the value of this attribute in state will not change.`, generated `none`

### `version`

- default: hand-written `value defaults to v4.2`, generated `none`

### `vhosts`

- mode: hand-written `optional`, generated `optional+computed`

### `vhosts.roles`

- mode: hand-written `optional`, generated `optional+computed`
- validators: hand-written `none`, generated `provider.requiredInConfigValidator: must be set when the enclosing object is configured`

### `vhosts.roles.admin`

- mode: hand-written `optional`, generated `optional+computed`

### `vhosts.roles.readonly`

- mode: hand-written `optional`, generated `optional+computed`

## Descriptions that differ

- `affinity`
  - hand-written: Pod affinity for the RabbitMQ pods, a Kubernetes `Affinity` object as JSON (for example `jsonencode({ podAntiAffinity = { ... } })`), written to the spec's `affinity`; the API default is `{}`. Unset, the key is left out of every request and the value the server applies is read back. Removing a configured value plans no change: the spec keeps it until an update made for another reason leaves it out.
  - generated: Pod affinity applied to RabbitMQ pods (standard Kubernetes corev1.Affinity). Written to `affinity`.
- `external`
  - hand-written: Enable external access from outside the cluster.
  - generated: Enable external access from outside the cluster. Written to `external`. The chart default is `false`.
- `name`
  - hand-written: RabbitMQ instance name (`metadata.name`). Immutable.
  - generated: RabbitMQ name (`metadata.name`). Immutable.
- `replicas`
  - hand-written: Number of RabbitMQ replicas.
  - generated: Number of RabbitMQ replicas. Written to `replicas`. The chart default is `3`.
- `resources`
  - hand-written: Explicit CPU and memory per replica; overrides `resources_preset` for any field set.
  - generated: Explicit CPU and memory configuration for each RabbitMQ replica. Written to `resources`.
- `resources.cpu`
  - hand-written: CPU available to each replica (quantity, e.g. `500m`).
  - generated: CPU available to each replica. Written to `resources.cpu`.
- `resources.memory`
  - hand-written: Memory available to each replica (quantity, e.g. `512Mi`).
  - generated: Memory (RAM) available to each replica. Written to `resources.memory`.
- `resources_preset`
  - hand-written: Sizing preset applied when `resources` is omitted.
  - generated: Default sizing preset. Written to `resourcesPreset`; one of `t1.nano`, `t1.micro`, `t1.small`, `t1.medium`, `t1.large`, `t1.xlarge`, `t1.2xlarge`, `t1.4xlarge`, `c1.nano`, `c1.micro`, `c1.small`, `c1.medium`, `c1.large`, `c1.xlarge`, `c1.2xlarge`, `c1.4xlarge`, `s1.nano`, `s1.micro`, `s1.small`, `s1.medium`, `s1.large`, `s1.xlarge`, `s1.2xlarge`, `s1.4xlarge`, `u1.nano`, `u1.micro`, `u1.small`, `u1.medium`, `u1.large`, `u1.xlarge`, `u1.2xlarge`, `u1.4xlarge`, `m1.nano`, `m1.micro`, `m1.small`, `m1.medium`, `m1.large`, `m1.xlarge`, `m1.2xlarge`, `m1.4xlarge`, `nano`, `micro`, `small`, `medium`, `large`, `xlarge`, `2xlarge`. The chart default is `s1.nano`.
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
  - hand-written: TLS settings, written to the spec's `tls`. A flag left unset is left out of every request; neither follows `external`.
  - generated: TLS configuration. Written to `tls`.
- `tls.disable_non_tls_listeners`
  - hand-written: Written to `tls.disableNonTLSListeners`. The chart refuses `true` unless `enabled` is `true`, and together with a non-empty `users` or `vhosts`. It also refuses to turn it on while topology objects that name the release, such as those created for removed `users` or `vhosts`, still exist, so remove those first and set this flag in a later apply.
  - generated: Close the plaintext AMQP (5672) and management (15672) listeners. Written to `tls.disableNonTLSListeners`.
- `tls.enabled`
  - hand-written: Written to `tls.enabled`. Turning it on moves the `port` key of the `rabbitmq-<name>-default-user` Secret from 5672 to 5671.
  - generated: Enable TLS for AMQPS (5671) and Management HTTPS (15671). Written to `tls.enabled`.
- `users`
  - hand-written: RabbitMQ users keyed by user name.
  - generated: Users configuration map. Written to `users`.
- `users.password`
  - hand-written: Password for the user (autogenerated when omitted). Removing it from the configuration keeps the password stored in the spec on an in-place update.
  - generated: Password for the user. Written to `users.password`.
- `version`
  - hand-written: RabbitMQ major version (`v4.2`, `v4.1`, `v4.0`, `v3.13`).
  - generated: RabbitMQ major.minor version to deploy. Written to `version`; one of `v4.2`, `v4.1`, `v4.0`, `v3.13`. The chart default is `v4.2`.
- `vhosts`
  - hand-written: Virtual hosts keyed by name, each with admin/readonly user roles.
  - generated: Virtual hosts configuration map. Written to `vhosts`.
- `vhosts.roles`
  - hand-written: User roles for this entry.
  - generated: Virtual host roles list. Written to `vhosts.roles`.
- `vhosts.roles.admin`
  - hand-written: Users with admin privileges.
  - generated: List of admin users. Written to `vhosts.roles.admin`.
- `vhosts.roles.readonly`
  - hand-written: Users with read-only privileges.
  - generated: List of readonly users. Written to `vhosts.roles.readonly`.
