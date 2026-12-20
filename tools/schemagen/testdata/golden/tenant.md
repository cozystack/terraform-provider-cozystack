# tenant: hand-written vs generated resource schema

| Identical | Description only | Different | Added | Missing |
| --- | --- | --- | --- | --- |
| 4 | 3 | 10 | 3 | 2 |

## Added (in the API, not modelled by hand)

- `chart_version` String, computed
- `computeplane` Bool, optional+computed
- `gateway_class` String, optional+computed

## Missing (hand-written only)

- `status_namespace` String, computed
- `version` String, computed

## Different

### `allowed_scheduling_classes`

- mode: hand-written `optional`, generated `optional+computed`
- validators: hand-written `listvalidator.sizeAtLeastValidator: list must contain at least 1 elements`, generated `none`

### `etcd`

- default: hand-written `value defaults to false`, generated `none`

### `gateway`

- default: hand-written `value defaults to false`, generated `none`

### `host`

- default: hand-written `value defaults to `, generated `none`
- validators: hand-written `none`, generated `RegexMatches(^([a-z0-9]([-a-z0-9]*[a-z0-9])?(\.[a-z0-9]([-a-z0-9]*[a-z0-9])?)*)?$); stringvalidator.lengthAtMostValidator: string length must be at most 253`

### `ingress`

- default: hand-written `value defaults to false`, generated `none`

### `monitoring`

- default: hand-written `value defaults to false`, generated `none`

### `resource_quotas`

- default: hand-written `value defaults to {}`, generated `none`
- validators: hand-written `none`, generated `mapvalidator.valueStringsAreValidator: element value must satisfy all validations: must be a Kubernetes quantity`

### `scheduling_class`

- default: hand-written `value defaults to `, generated `none`
- validators: hand-written `none`, generated `RegexMatches(^([a-z0-9]([-a-z0-9]*[a-z0-9])?(\.[a-z0-9]([-a-z0-9]*[a-z0-9])?)*)?$); stringvalidator.lengthAtMostValidator: string length must be at most 63`

### `seaweedfs`

- default: hand-written `value defaults to false`, generated `none`

### `tracing_central`

- default: hand-written `value defaults to false`, generated `none`

## Descriptions that differ

- `allowed_scheduling_classes`
  - hand-written: SchedulingClasses written to the tenant's `allowedSchedulingClasses`, for its applications to select through their own `scheduling_class`. An unset value is left out of every request; without an installation default for it, the server's empty default reads back as null. An empty list is refused. Cozystack decides which list actually applies and may override this value.
  - generated: SchedulingClasses an application in this tenant may select through its own `schedulingClass`, in place of the tenant's. Written to `allowedSchedulingClasses`.
- `etcd`
  - hand-written: Deploy a dedicated etcd cluster for the tenant.
  - generated: Deploy own Etcd cluster. Written to `etcd`. The chart default is `false`.
- `gateway`
  - hand-written: Give the tenant a Gateway API Gateway of its own, with its own Service, load-balancer address and certificate, backed by the Cilium Gateway API controller. With `false` the tenant publishes through the nearest ancestor that owns one — routing is not skipped, only ownership — which is why a tenant whose `host` is an apex the ancestor's certificate does not cover has to ask for `true`.
  - generated: Deploy own Gateway API Gateway (backed by Cilium Gateway API controller). Written to `gateway`. The chart default is `false`.
- `host`
  - hand-written: Hostname used to access tenant services. Defaults to a subdomain of the parent host.
  - generated: The hostname used to access tenant services (defaults to using the tenant name as a subdomain for its parent tenant host). Written to `host`. The chart default is an empty string.
- `ingress`
  - hand-written: Deploy a dedicated ingress controller for the tenant.
  - generated: Deploy own Ingress Controller. Written to `ingress`. The chart default is `false`.
- `monitoring`
  - hand-written: Deploy a dedicated monitoring stack for the tenant.
  - generated: Deploy own Monitoring Stack. Written to `monitoring`. The chart default is `false`.
- `namespace`
  - hand-written: Parent tenant namespace the tenant is created in (the cluster root is `tenant-root`). Immutable.
  - generated: Tenant namespace the application is created in. Immutable.
- `ready`
  - hand-written: Whether the tenant's `Ready` condition is true.
  - generated: Whether the application's `Ready` condition is true.
- `resource_quotas`
  - hand-written: Resource quotas for the tenant, as quantity strings (for example `{cpu = "4"}`).
  - generated: Define resource quotas for the tenant. Written to `resourceQuotas`.
- `scheduling_class`
  - hand-written: Name of a SchedulingClass CR for the tenant's workloads. Cozystack decides which class actually applies and may override this value.
  - generated: The name of a SchedulingClass CR to apply scheduling constraints for this tenant's workloads. Written to `schedulingClass`. The chart default is an empty string.
- `seaweedfs`
  - hand-written: Deploy a dedicated SeaweedFS instance for the tenant.
  - generated: Deploy own SeaweedFS. Written to `seaweedfs`. The chart default is `false`.
- `tracing_central`
  - hand-written: Send the tenant's traces to the shared VictoriaTraces store in `tenant-root` instead of a per-tenant backend. Tenants sharing the store cannot read each other's traces. Requires `monitoring = true` on this tenant and `tenant-root` hosting the store; without them the tenant's monitoring fails to render.
  - generated: Send this tenant's traces to the shared VictoriaTraces store in tenant-root instead of a per-tenant backend; its Grafana reads them through a vmauth there that pins the tenant's own account, so tenants sharing the store cannot read each other's traces. Written to `tracingCentral`. The chart default is `false`.
- `uid`
  - hand-written: Server-assigned object UID (`metadata.uid`).
  - generated: Server-assigned object UID (`metadata.uid`). Stable across updates; changes on recreate.
