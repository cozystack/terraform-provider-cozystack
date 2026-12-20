# harbor: hand-written vs generated resource schema

| Identical | Description only | Different | Added | Missing |
| --- | --- | --- | --- | --- |
| 7 | 10 | 3 | 26 | 0 |

## Added (in the API, not modelled by hand)

- `core.resources` SingleNested, optional+computed
- `core.resources.cpu` String, optional+computed
- `core.resources.memory` String, optional+computed
- `core.resources_preset` String, optional+computed
- `database` SingleNested, optional+computed
- `database.replicas` Int64, optional+computed
- `database.size` String, optional+computed
- `jobservice` SingleNested, optional+computed
- `jobservice.resources` SingleNested, optional+computed
- `jobservice.resources.cpu` String, optional+computed
- `jobservice.resources.memory` String, optional+computed
- `jobservice.resources_preset` String, optional+computed
- `redis` SingleNested, optional+computed
- `redis.replicas` Int64, optional+computed
- `redis.size` String, optional+computed
- `registry.resources` SingleNested, optional+computed
- `registry.resources.cpu` String, optional+computed
- `registry.resources.memory` String, optional+computed
- `registry.resources_preset` String, optional+computed
- `trivy` SingleNested, optional+computed
- `trivy.enabled` Bool, optional+computed
- `trivy.resources` SingleNested, optional+computed
- `trivy.resources.cpu` String, optional+computed
- `trivy.resources.memory` String, optional+computed
- `trivy.resources_preset` String, optional+computed
- `trivy.size` String, optional+computed

## Missing (hand-written only)


## Different

### `host`

- validators: hand-written `none`, generated `RegexMatches(^([a-z0-9]([-a-z0-9]*[a-z0-9])?(\.[a-z0-9]([-a-z0-9]*[a-z0-9])?)*)?$); stringvalidator.lengthAtMostValidator: string length must be at most 253`
- plan modifiers: hand-written `stringplanmodifier.useNonNullStateForUnknown: Once set to a non-null value, the value of this attribute in state will not change.`, generated `none`

### `scheduling_class`

- mode: hand-written `optional`, generated `optional+computed`
- validators: hand-written `stringvalidator.lengthBetweenValidator: string length must be between 1 and 63`, generated `stringvalidator.lengthAtMostValidator: string length must be at most 63`

### `storage_class`

- default: hand-written `value defaults to `, generated `none`
- validators: hand-written `none`, generated `RegexMatches(^([a-z0-9]([-a-z0-9]*[a-z0-9])?(\.[a-z0-9]([-a-z0-9]*[a-z0-9])?)*)?$); stringvalidator.lengthAtMostValidator: string length must be at most 253`

## Descriptions that differ

- `core`
  - hand-written: Core API server settings, written to `core`.
  - generated: Core API server configuration. Written to `core`.
- `core.replicas`
  - hand-written: Number of replicas, from 1 to 2147483647, written to `core.replicas`. Unset, the key is left out of every request and the value the server applies is read back. Removing a configured value plans no change: the spec keeps it until an update made for another reason leaves it out.
  - generated: Number of core replicas, which issue the token every pull and push needs. Written to `core.replicas`. The chart default is `1`.
- `host`
  - hand-written: Hostname for external access to Harbor. An empty value, or one left unset on create, writes no host, and the server uses `harbor-<name>.<tenant host>`. Removing the attribute from the configuration keeps the host stored in the spec on an in-place update.
  - generated: Hostname for external access to Harbor (defaults to 'harbor' subdomain for the tenant host). Written to `host`. The chart default is an empty string.
- `management_whitelist`
  - hand-written: IP addresses or CIDR ranges allowed to reach the Harbor web portal and API, written to `managementWhitelist`. An empty list adds no restriction of its own. With Ingress, a non-empty list does not restrict `/v2/` or `/service/token`, and it replaces the tenant ingress `whitelist` for the portal and API instead of narrowing it. The chart refuses to render a non-empty list when the tenant publishes through Gateway API. Unset, the key is left out of every request and the value the server applies is read back. Removing a configured value plans no change: the spec keeps it until an update made for another reason leaves it out.
  - generated: IP addresses or CIDR ranges allowed to reach the Harbor web portal and API. Written to `managementWhitelist`.
- `name`
  - hand-written: Harbor instance name (`metadata.name`). Immutable.
  - generated: Harbor name (`metadata.name`). Immutable.
- `nginx`
  - hand-written: Entry-point proxy settings, written to `nginx`.
  - generated: Entry-point proxy configuration. Written to `nginx`.
- `nginx.replicas`
  - hand-written: Number of replicas, from 1 to 2147483647, written to `nginx.replicas`. Unset, the key is left out of every request and the value the server applies is read back. Removing a configured value plans no change: the spec keeps it until an update made for another reason leaves it out.
  - generated: Number of replicas of the proxy every `docker login`, pull and push goes through. Written to `nginx.replicas`. The chart default is `1`.
- `portal`
  - hand-written: Web portal settings, written to `portal`.
  - generated: Web portal configuration. Written to `portal`.
- `portal.replicas`
  - hand-written: Number of replicas, from 1 to 2147483647, written to `portal.replicas`. Unset, the key is left out of every request and the value the server applies is read back. Removing a configured value plans no change: the spec keeps it until an update made for another reason leaves it out.
  - generated: Number of web portal replicas. Written to `portal.replicas`. The chart default is `1`.
- `registry`
  - hand-written: Container image registry settings, written to `registry`.
  - generated: Container image registry configuration. Written to `registry`.
- `registry.replicas`
  - hand-written: Number of replicas, from 1 to 2147483647, written to `registry.replicas`. Unset, the key is left out of every request and the value the server applies is read back. Removing a configured value plans no change: the spec keeps it until an update made for another reason leaves it out.
  - generated: Number of registry replicas; they share the S3 bucket and no local state. Written to `registry.replicas`. The chart default is `1`.
- `scheduling_class`
  - hand-written: SchedulingClass (`cozystack_scheduling_class`) written to the application's `schedulingClass`, for its pods to use in place of the tenant's class. An unset value is left out of every request; without an installation default for it, the server's empty default reads back as null. Cozystack decides which class the pods actually get and may reject or override this value.
  - generated: Name of a SchedulingClass CR (cluster-scoped, group cozystack.io) used in place of the tenant's for this application's pods. Written to `schedulingClass`. The chart default is an empty string.
- `storage_class`
  - hand-written: StorageClass used to store the data. Changing a value set here replaces the object, because an existing volume is never migrated to another class. Removing the attribute from the configuration does not: the object keeps its volumes and the recorded class reverts to the default.
  - generated: StorageClass used to store the data. Written to `storageClass`. The chart default is an empty string.
