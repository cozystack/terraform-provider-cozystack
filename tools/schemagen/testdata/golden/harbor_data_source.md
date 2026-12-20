# harbor data source: hand-written vs generated resource schema

| Identical | Description only | Different | Added | Missing |
| --- | --- | --- | --- | --- |
| 5 | 13 | 0 | 26 | 0 |

## Added (in the API, not modelled by hand)

- `core.resources` SingleNested, computed
- `core.resources.cpu` String, computed
- `core.resources.memory` String, computed
- `core.resources_preset` String, computed
- `database` SingleNested, computed
- `database.replicas` Int64, computed
- `database.size` String, computed
- `jobservice` SingleNested, computed
- `jobservice.resources` SingleNested, computed
- `jobservice.resources.cpu` String, computed
- `jobservice.resources.memory` String, computed
- `jobservice.resources_preset` String, computed
- `redis` SingleNested, computed
- `redis.replicas` Int64, computed
- `redis.size` String, computed
- `registry.resources` SingleNested, computed
- `registry.resources.cpu` String, computed
- `registry.resources.memory` String, computed
- `registry.resources_preset` String, computed
- `trivy` SingleNested, computed
- `trivy.enabled` Bool, computed
- `trivy.resources` SingleNested, computed
- `trivy.resources.cpu` String, computed
- `trivy.resources.memory` String, computed
- `trivy.resources_preset` String, computed
- `trivy.size` String, computed

## Missing (hand-written only)


## Different

## Descriptions that differ

- `core`
  - hand-written: Core API server settings.
  - generated: Core API server configuration. Written to `core`.
- `core.replicas`
  - hand-written: Number of replicas.
  - generated: Number of core replicas, which issue the token every pull and push needs. Written to `core.replicas`. The chart default is `1`.
- `host`
  - hand-written: Hostname for external access to Harbor.
  - generated: Hostname for external access to Harbor (defaults to 'harbor' subdomain for the tenant host). Written to `host`. The chart default is an empty string.
- `management_whitelist`
  - hand-written: IP addresses or CIDR ranges allowed to reach the Harbor web portal and API; an empty list adds no restriction of its own. With Ingress, a non-empty list does not restrict `/v2/` or `/service/token`, and it replaces the tenant ingress `whitelist` for the portal and API instead of narrowing it.
  - generated: IP addresses or CIDR ranges allowed to reach the Harbor web portal and API. Written to `managementWhitelist`.
- `name`
  - hand-written: Harbor instance name.
  - generated: Harbor name.
- `nginx`
  - hand-written: Entry-point proxy settings.
  - generated: Entry-point proxy configuration. Written to `nginx`.
- `nginx.replicas`
  - hand-written: Number of replicas.
  - generated: Number of replicas of the proxy every `docker login`, pull and push goes through. Written to `nginx.replicas`. The chart default is `1`.
- `portal`
  - hand-written: Web portal settings.
  - generated: Web portal configuration. Written to `portal`.
- `portal.replicas`
  - hand-written: Number of replicas.
  - generated: Number of web portal replicas. Written to `portal.replicas`. The chart default is `1`.
- `registry`
  - hand-written: Container image registry settings.
  - generated: Container image registry configuration. Written to `registry`.
- `registry.replicas`
  - hand-written: Number of replicas.
  - generated: Number of registry replicas; they share the S3 bucket and no local state. Written to `registry.replicas`. The chart default is `1`.
- `scheduling_class`
  - hand-written: The application's `schedulingClass`; null when it is empty. Cozystack decides which class the pods actually get.
  - generated: Name of a SchedulingClass CR (cluster-scoped, group cozystack.io) used in place of the tenant's for this application's pods. Written to `schedulingClass`. The chart default is an empty string.
- `storage_class`
  - hand-written: StorageClass used to store the data.
  - generated: StorageClass used to store the data. Written to `storageClass`. The chart default is an empty string.
