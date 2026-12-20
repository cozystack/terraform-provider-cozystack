# bucket: hand-written vs generated resource schema

| Identical | Description only | Different | Added | Missing |
| --- | --- | --- | --- | --- |
| 5 | 5 | 6 | 0 | 6 |

## Added (in the API, not modelled by hand)


## Missing (hand-written only)

- `credentials` MapNested, computed
- `credentials.access_key` String, computed
- `credentials.bucket_name` String, computed
- `credentials.endpoint` String, computed
- `credentials.region` String, computed
- `credentials.secret_key` String, computed

## Different

### `locking`

- default: hand-written `value defaults to false`, generated `none`

### `locking_default_retention`

- plan modifiers: hand-written `boolplanmodifier.useNonNullStateForUnknown: Once set to a non-null value, the value of this attribute in state will not change.`, generated `none`

### `scheduling_class`

- mode: hand-written `optional`, generated `optional+computed`
- validators: hand-written `stringvalidator.lengthBetweenValidator: string length must be between 1 and 63`, generated `stringvalidator.lengthAtMostValidator: string length must be at most 63`

### `storage_pool`

- default: hand-written `value defaults to `, generated `none`
- validators: hand-written `none`, generated `RegexMatches(^([a-z0-9]([-a-z0-9]*[a-z0-9])?)?$); stringvalidator.lengthAtMostValidator: string length must be at most 63`

### `users`

- mode: hand-written `optional`, generated `optional+computed`

### `users.readonly`

- default: hand-written `value defaults to false`, generated `none`

## Descriptions that differ

- `locking`
  - hand-written: Provision the bucket with object lock enabled.
  - generated: Provisions bucket from the `-lock` BucketClass (with object lock enabled). Written to `locking`. The chart default is `false`.
- `locking_default_retention`
  - hand-written: With `locking = true`, whether to provision the bucket from the `-lock` BucketClass rather than from `-lock-noretention`, written to `lockingDefaultRetention`. The API documents it as read at creation only. Unset, the key is left out on create and the value the server applies is read back; while it stays unset, every later in-place update writes the value last read.
  - generated: With `locking`, keeps the default retention of the `-lock` BucketClass (COMPLIANCE, 365 days). Written to `lockingDefaultRetention`. The chart default is `true`.
- `namespace`
  - hand-written: Tenant namespace the bucket is created in. Immutable.
  - generated: Tenant namespace the application is created in. Immutable.
- `public_read`
  - hand-written: Whether to serve the bucket's objects to anyone without credentials, written to `publicRead`. The chart refuses to render `true` while `users` has an entry named `public-read`. Unset, the key is left out of every request and the value the server applies is read back. Removing a configured value plans no change: the spec keeps it until an update made for another reason leaves it out.
  - generated: Serves the bucket's objects to anyone without credentials at `<endpoint>/<bucket>/<key>`. Written to `publicRead`. The chart default is `false`.
- `ready`
  - hand-written: Whether the bucket's `Ready` condition is true.
  - generated: Whether the application's `Ready` condition is true.
- `scheduling_class`
  - hand-written: SchedulingClass (`cozystack_scheduling_class`) written to the application's `schedulingClass`, for its pods to use in place of the tenant's class. An unset value is left out of every request; without an installation default for it, the server's empty default reads back as null. Cozystack decides which class the pods actually get and may reject or override this value.
  - generated: Name of a SchedulingClass CR (cluster-scoped, group cozystack.io) used in place of the tenant's for this application's pods. Written to `schedulingClass`. The chart default is an empty string.
- `storage_pool`
  - hand-written: Selects a specific BucketClass by storage pool name.
  - generated: Selects a specific BucketClass by storage pool name. Written to `storagePool`. The chart default is an empty string.
- `ui`
  - hand-written: Whether to deploy the bucket's web UI (s3manager), written to `ui`. Unset, the key is left out of every request and the value the server applies is read back. Removing a configured value plans no change: the spec keeps it until an update made for another reason leaves it out.
  - generated: Deploys the web UI (s3manager) with its Service and its Ingress or HTTPRoute at `<bucket>.<tenant host>`. Written to `ui`. The chart default is `true`.
- `uid`
  - hand-written: Server-assigned object UID (`metadata.uid`).
  - generated: Server-assigned object UID (`metadata.uid`). Stable across updates; changes on recreate.
- `users`
  - hand-written: Bucket users keyed by user name.
  - generated: Users configuration map. Written to `users`.
- `users.readonly`
  - hand-written: Whether the user has read-only access.
  - generated: Whether the user has read-only access. Written to `users.readonly`.
