# vpn: hand-written vs generated resource schema

| Identical | Description only | Different | Added | Missing |
| --- | --- | --- | --- | --- |
| 8 | 0 | 11 | 0 | 0 |

## Added (in the API, not modelled by hand)


## Missing (hand-written only)


## Different

### `external`

- default: hand-written `value defaults to false`, generated `none`

### `external_ips`

- mode: hand-written `optional`, generated `optional+computed`

### `host`

- default: hand-written `value defaults to `, generated `none`
- validators: hand-written `none`, generated `RegexMatches(^(([A-Za-z0-9]([-A-Za-z0-9]*[A-Za-z0-9])?(\.[A-Za-z0-9]([-A-Za-z0-9]*[A-Za-z0-9])?)*)|[0-9A-Fa-f.]*:[0-9A-Fa-f:.]*)?$); stringvalidator.lengthAtMostValidator: string length must be at most 253`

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

### `users`

- mode: hand-written `optional`, generated `optional+computed`

### `users.password`

- sensitive: hand-written `true`, generated `false`
- plan modifiers: hand-written `stringplanmodifier.useNonNullStateForUnknown: Once set to a non-null value, the value of this attribute in state will not change.`, generated `none`

## Descriptions that differ

- `external`
  - hand-written: Enable external access from outside the cluster.
  - generated: Enable external access from outside the cluster. Written to `external`. The chart default is `false`.
- `external_ips`
  - hand-written: External IPs for the service; defaults to a LoadBalancer when empty.
  - generated: List of externalIPs for service. Written to `externalIPs`.
- `host`
  - hand-written: Host used to substitute into generated URLs.
  - generated: Host used to substitute into generated URLs: a DNS name, an IPv4 address or an IPv6 address. Written to `host`. The chart default is an empty string.
- `replicas`
  - hand-written: Number of VPN server replicas.
  - generated: Number of VPN server replicas. Written to `replicas`. The chart default is `2`.
- `resources`
  - hand-written: Explicit CPU and memory per replica; overrides `resources_preset` for any field set.
  - generated: Explicit CPU and memory configuration for each VPN server replica. Written to `resources`.
- `resources.cpu`
  - hand-written: CPU available to each replica (quantity, e.g. `500m`).
  - generated: CPU available to each replica. Written to `resources.cpu`.
- `resources.memory`
  - hand-written: Memory available to each replica (quantity, e.g. `512Mi`).
  - generated: Memory (RAM) available to each replica. Written to `resources.memory`.
- `resources_preset`
  - hand-written: Sizing preset applied when `resources` is omitted.
  - generated: Default sizing preset used when `resources` is omitted. Written to `resourcesPreset`; one of `t1.nano`, `t1.micro`, `t1.small`, `t1.medium`, `t1.large`, `t1.xlarge`, `t1.2xlarge`, `t1.4xlarge`, `c1.nano`, `c1.micro`, `c1.small`, `c1.medium`, `c1.large`, `c1.xlarge`, `c1.2xlarge`, `c1.4xlarge`, `s1.nano`, `s1.micro`, `s1.small`, `s1.medium`, `s1.large`, `s1.xlarge`, `s1.2xlarge`, `s1.4xlarge`, `u1.nano`, `u1.micro`, `u1.small`, `u1.medium`, `u1.large`, `u1.xlarge`, `u1.2xlarge`, `u1.4xlarge`, `m1.nano`, `m1.micro`, `m1.small`, `m1.medium`, `m1.large`, `m1.xlarge`, `m1.2xlarge`, `m1.4xlarge`, `nano`, `micro`, `small`, `medium`, `large`, `xlarge`, `2xlarge`. The chart default is `t1.nano`.
- `scheduling_class`
  - hand-written: SchedulingClass (`cozystack_scheduling_class`) written to the application's `schedulingClass`, for its pods to use in place of the tenant's class. An unset value is left out of every request; without an installation default for it, the server's empty default reads back as null. Cozystack decides which class the pods actually get and may reject or override this value.
  - generated: Name of a SchedulingClass CR (cluster-scoped, group cozystack.io) used in place of the tenant's for this application's pods. Written to `schedulingClass`. The chart default is an empty string.
- `users`
  - hand-written: VPN users keyed by user name.
  - generated: Users configuration map. Written to `users`.
- `users.password`
  - hand-written: Password for the user (autogenerated when omitted). Removing it from the configuration keeps the password stored in the spec on an in-place update.
  - generated: Password for the user (autogenerated if not provided). Written to `users.password`.
