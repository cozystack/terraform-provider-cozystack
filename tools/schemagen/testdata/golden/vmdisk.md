# vmdisk: hand-written vs generated resource schema

| Identical | Description only | Different | Added | Missing |
| --- | --- | --- | --- | --- |
| 7 | 1 | 11 | 2 | 0 |

## Added (in the API, not modelled by hand)

- `bind_immediately` Bool, optional+computed
- `source.upload` String(jsontypes.NormalizedType), optional+computed

## Missing (hand-written only)


## Different

### `optical`

- default: hand-written `value defaults to false`, generated `none`

### `scheduling_class`

- mode: hand-written `optional`, generated `optional+computed`
- validators: hand-written `stringvalidator.lengthBetweenValidator: string length must be between 1 and 63`, generated `stringvalidator.lengthAtMostValidator: string length must be at most 63`

### `source`

- mode: hand-written `required`, generated `optional+computed`
- plan modifiers: hand-written `none`, generated `objectplanmodifier.requiresReplaceIfModifier: If the value of this attribute is configured and changes, Terraform will destroy and recreate the resource.`

### `source.disk`

- mode: hand-written `optional`, generated `optional+computed`

### `source.disk.name`

- mode: hand-written `required`, generated `optional+computed`
- validators: hand-written `none`, generated `RegexMatches(^[a-z0-9]([-a-z0-9]*[a-z0-9])?$); provider.requiredInConfigValidator: must be set when the enclosing object is configured; stringvalidator.lengthAtMostValidator: string length must be at most 63`

### `source.http`

- mode: hand-written `optional`, generated `optional+computed`

### `source.http.url`

- mode: hand-written `required`, generated `optional+computed`
- validators: hand-written `none`, generated `provider.requiredInConfigValidator: must be set when the enclosing object is configured`

### `source.image`

- mode: hand-written `optional`, generated `optional+computed`

### `source.image.name`

- mode: hand-written `required`, generated `optional+computed`
- validators: hand-written `none`, generated `RegexMatches(^[a-z0-9]([-a-z0-9]*[a-z0-9])?(\.[a-z0-9]([-a-z0-9]*[a-z0-9])?)*$); provider.requiredInConfigValidator: must be set when the enclosing object is configured; stringvalidator.lengthAtMostValidator: string length must be at most 235`

### `storage`

- default: hand-written `value defaults to 5Gi`, generated `none`
- validators: hand-written `none`, generated `RegexMatches(^(\+|-)?(([0-9]+(\.[0-9]*)?)|(\.[0-9]+))(([KMGTPE]i)|[numkMGTPE]|([eE](\+|-)?(([0-9]+(\.[0-9]*)?)|(\.[0-9]+))))?$)`

### `storage_class`

- default: hand-written `value defaults to replicated`, generated `none`
- validators: hand-written `none`, generated `RegexMatches(^([a-z0-9]([-a-z0-9]*[a-z0-9])?(\.[a-z0-9]([-a-z0-9]*[a-z0-9])?)*)?$); stringvalidator.lengthAtMostValidator: string length must be at most 253`

## Descriptions that differ

- `name`
  - hand-written: VMDisk instance name (`metadata.name`). Immutable.
  - generated: VMDisk name (`metadata.name`). Immutable.
- `optical`
  - hand-written: Whether the disk should be considered optical.
  - generated: Defines if disk should be considered optical. Written to `optical`. The chart default is `false`.
- `scheduling_class`
  - hand-written: SchedulingClass (`cozystack_scheduling_class`) written to the application's `schedulingClass`, for its pods to use in place of the tenant's class. An unset value is left out of every request; without an installation default for it, the server's empty default reads back as null. Cozystack decides which class the pods actually get and may reject or override this value.
  - generated: Name of a SchedulingClass CR (cluster-scoped, group cozystack.io) used in place of the tenant's for this application's pods. Written to `schedulingClass`. The chart default is an empty string.
- `source`
  - hand-written: Source image used to create the disk. Set exactly one of `disk`, `http`, or `image`.
  - generated: The source image location used to create a disk. Written to `source`.
- `source.disk`
  - hand-written: Clone an existing vm-disk.
  - generated: Clone an existing vm-disk. Written to `source.disk`.
- `source.disk.name`
  - hand-written: Name of the vm-disk to clone.
  - generated: Name of the vm-disk to clone. Written to `source.disk.name`.
- `source.http`
  - hand-written: Download an image from an HTTP source.
  - generated: Download image from an HTTP source. Written to `source.http`.
- `source.http.url`
  - hand-written: URL to download the image.
  - generated: URL to download the image. Written to `source.http.url`.
- `source.image`
  - hand-written: Use an image by name from the default collection.
  - generated: Use image by name from default collection. Written to `source.image`.
- `source.image.name`
  - hand-written: Name of the image to use.
  - generated: Name of the image to use. Written to `source.image.name`.
- `storage`
  - hand-written: Disk size allocated for the virtual machine (quantity, e.g. `5Gi`).
  - generated: The size of the disk allocated for the virtual machine. Written to `storage`. The chart default is `5Gi`.
- `storage_class`
  - hand-written: StorageClass used to store the data. Changing a value set here replaces the object, because an existing volume is never migrated to another class. Removing the attribute from the configuration does not: the object keeps its volumes and the recorded class reverts to the default.
  - generated: StorageClass used to store the data. Written to `storageClass`. The chart default is `replicated`.
