# opensearch: hand-written vs generated resource schema

| Identical | Description only | Different | Added | Missing |
| --- | --- | --- | --- | --- |
| 7 | 1 | 16 | 12 | 0 |

## Added (in the API, not modelled by hand)

- `dashboards` SingleNested, optional+computed
- `dashboards.enabled` Bool, optional+computed
- `dashboards.replicas` Int64, optional+computed
- `dashboards.resources` SingleNested, optional+computed
- `dashboards.resources.cpu` String, optional+computed
- `dashboards.resources.memory` String, optional+computed
- `dashboards.resources_preset` String, optional+computed
- `node_roles` SingleNested, optional+computed
- `node_roles.data` Bool, optional+computed
- `node_roles.ingest` Bool, optional+computed
- `node_roles.master` Bool, optional+computed
- `node_roles.ml` Bool, optional+computed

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

- default: hand-written `value defaults to c1.medium`, generated `none`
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

### `tls.issuer`

- mode: hand-written `required`, generated `optional+computed`

### `topology_spread_policy`

- default: hand-written `value defaults to soft`, generated `none`

### `users`

- mode: hand-written `optional`, generated `optional+computed`

### `users.password`

- sensitive: hand-written `true`, generated `false`
- plan modifiers: hand-written `stringplanmodifier.useNonNullStateForUnknown: Once set to a non-null value, the value of this attribute in state will not change.`, generated `none`

### `users.roles`

- mode: hand-written `optional`, generated `optional+computed`

### `version`

- plan modifiers: hand-written `stringplanmodifier.useNonNullStateForUnknown: Once set to a non-null value, the value of this attribute in state will not change.`, generated `none`

## Descriptions that differ

- `external`
  - hand-written: Enable external access from outside the cluster.
  - generated: Enable external access from outside the cluster. Written to `external`. The chart default is `false`.
- `name`
  - hand-written: OpenSearch instance name (`metadata.name`). Immutable.
  - generated: OpenSearch name (`metadata.name`). Immutable.
- `replicas`
  - hand-written: Number of OpenSearch replicas.
  - generated: Number of OpenSearch nodes in the cluster. Written to `replicas`. The chart default is `3`.
- `resources`
  - hand-written: Explicit CPU and memory per replica; overrides `resources_preset` for any field set.
  - generated: Explicit CPU and memory configuration for each OpenSearch node. Written to `resources`.
- `resources.cpu`
  - hand-written: CPU available to each replica (quantity, e.g. `500m`).
  - generated: CPU available to each node. Written to `resources.cpu`.
- `resources.memory`
  - hand-written: Memory available to each replica (quantity, e.g. `512Mi`).
  - generated: Memory (RAM) available to each node. Written to `resources.memory`.
- `resources_preset`
  - hand-written: Sizing preset applied when `resources` is omitted.
  - generated: Default sizing preset used when `resources` is omitted. Written to `resourcesPreset`; one of `t1.nano`, `t1.micro`, `t1.small`, `t1.medium`, `t1.large`, `t1.xlarge`, `t1.2xlarge`, `t1.4xlarge`, `c1.nano`, `c1.micro`, `c1.small`, `c1.medium`, `c1.large`, `c1.xlarge`, `c1.2xlarge`, `c1.4xlarge`, `s1.nano`, `s1.micro`, `s1.small`, `s1.medium`, `s1.large`, `s1.xlarge`, `s1.2xlarge`, `s1.4xlarge`, `u1.nano`, `u1.micro`, `u1.small`, `u1.medium`, `u1.large`, `u1.xlarge`, `u1.2xlarge`, `u1.4xlarge`, `m1.nano`, `m1.micro`, `m1.small`, `m1.medium`, `m1.large`, `m1.xlarge`, `m1.2xlarge`, `m1.4xlarge`, `nano`, `micro`, `small`, `medium`, `large`, `xlarge`, `2xlarge`. The chart default is `c1.medium`.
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
  - hand-written: HTTP TLS settings, written to the spec's `tls`. Leaving the block out keeps `tls` out of every request.
  - generated: HTTP-layer TLS configuration. Written to `tls`.
- `tls.issuer`
  - hand-written: Written to `tls.issuer`: `operator` for the CA the opster operator manages, or `cert-manager` for a CA of the release's own. The chart refuses `cert-manager` while the spec's `version` is `v1`.
  - generated: Who issues the HTTP server certificate: `operator` uses the CA the opster operator manages itself, `cert-manager` gives the release its own CA, covers the external hostname and publishes a trust anchor the tenant can verify against. Written to `tls.issuer`; one of `operator`, `cert-manager`.
- `topology_spread_policy`
  - hand-written: Pod topology spread policy (`soft` or `hard`).
  - generated: How strictly to enforce pod distribution across nodes and zones. Written to `topologySpreadPolicy`; one of `soft`, `hard`. The chart default is `soft`.
- `users`
  - hand-written: OpenSearch users keyed by user name.
  - generated: Custom OpenSearch users configuration map. Written to `users`.
- `users.password`
  - hand-written: Password for the user (autogenerated when omitted). Removing it from the configuration keeps the password stored in the spec on an in-place update.
  - generated: Password for the user (auto-generated if omitted). Written to `users.password`.
- `users.roles`
  - hand-written: OpenSearch roles assigned to the user.
  - generated: List of OpenSearch roles. Written to `users.roles`.
- `version`
  - hand-written: OpenSearch major version (`v3`, `v2`, `v1`), written to `version`. While unset on create, the key is left out of the request and the value the server applies is read back; an in-place update with the attribute unset keeps the version in state.
  - generated: OpenSearch major version to deploy. Written to `version`; one of `v3`, `v2`, `v1`. The chart default is `v2`.
