# vpc: hand-written vs generated resource schema

| Identical | Description only | Different | Added | Missing |
| --- | --- | --- | --- | --- |
| 7 | 1 | 10 | 0 | 0 |

## Added (in the API, not modelled by hand)


## Missing (hand-written only)


## Different

### `peers`

- mode: hand-written `optional`, generated `optional+computed`

### `peers.tenant_namespace`

- mode: hand-written `required`, generated `optional+computed`
- validators: hand-written `none`, generated `RegexMatches(^[a-z0-9]([-a-z0-9]*[a-z0-9])?$); provider.requiredInConfigValidator: must be set when the enclosing object is configured; stringvalidator.lengthAtMostValidator: string length must be at most 63`

### `peers.vpc_name`

- mode: hand-written `required`, generated `optional+computed`
- validators: hand-written `none`, generated `RegexMatches(^[a-z0-9]([-a-z0-9]*[a-z0-9])?$); provider.requiredInConfigValidator: must be set when the enclosing object is configured; stringvalidator.lengthAtMostValidator: string length must be at most 63`

### `routes`

- mode: hand-written `optional`, generated `optional+computed`

### `routes.cidr`

- mode: hand-written `required`, generated `optional+computed`
- validators: hand-written `none`, generated `RegexMatches(^[0-9A-Fa-f.:/,]*$); provider.requiredInConfigValidator: must be set when the enclosing object is configured`

### `routes.next_hop_ip`

- mode: hand-written `required`, generated `optional+computed`
- validators: hand-written `none`, generated `RegexMatches(^[0-9A-Fa-f.:]*$); provider.requiredInConfigValidator: must be set when the enclosing object is configured`

### `subnets`

- mode: hand-written `optional`, generated `optional+computed`

### `subnets.allow_subnets`

- mode: hand-written `optional`, generated `optional+computed`
- validators: hand-written `listvalidator.noNullValuesValidator: All values in the list must be configured`, generated `none`

### `subnets.cidr`

- mode: hand-written `optional`, generated `optional+computed`
- validators: hand-written `none`, generated `RegexMatches(^[0-9A-Fa-f.:/,]*$)`

### `subnets.name`

- mode: hand-written `required`, generated `optional+computed`
- validators: hand-written `none`, generated `RegexMatches(^[A-Za-z0-9]([-A-Za-z0-9_.]*[A-Za-z0-9])?$); provider.requiredInConfigValidator: must be set when the enclosing object is configured; stringvalidator.lengthAtMostValidator: string length must be at most 63`

## Descriptions that differ

- `name`
  - hand-written: VirtualPrivateCloud instance name (`metadata.name`). Immutable.
  - generated: VirtualPrivateCloud name (`metadata.name`). Immutable.
- `peers`
  - hand-written: VPC peering connections (bidirectional declaration required).
  - generated: VPC peering connections (bidirectional declaration required). Written to `peers`.
- `peers.tenant_namespace`
  - hand-written: Namespace of the remote tenant.
  - generated: Namespace of the remote tenant. Written to `peers.tenantNamespace`.
- `peers.vpc_name`
  - hand-written: Logical name of the remote VPC.
  - generated: Logical name of the remote VPC (without "virtualprivatecloud-" prefix). Written to `peers.vpcName`.
- `routes`
  - hand-written: Static routes for the VPC.
  - generated: Static routes for the VPC. Written to `routes`.
- `routes.cidr`
  - hand-written: Destination CIDR.
  - generated: Destination CIDR. Written to `routes.cidr`.
- `routes.next_hop_ip`
  - hand-written: Next hop IP address.
  - generated: Next hop IP address. Written to `routes.nextHopIP`.
- `subnets`
  - hand-written: Subnets of the VPC.
  - generated: Subnets of a VPC. Written to `subnets`.
- `subnets.allow_subnets`
  - hand-written: Source CIDRs written to the subnet's `allowSubnets`. While unset, the key is left out of the subnet.
  - generated: Additional source CIDRs admitted into this private subnet, such as remote networks routed in through a gateway VM. Written to `subnets.allowSubnets`.
- `subnets.cidr`
  - hand-written: IP address range (CIDR). While unset, the key is left out of the subnet.
  - generated: IP address range. Written to `subnets.cidr`.
- `subnets.name`
  - hand-written: Subnet name.
  - generated: Subnet name. Written to `subnets.name`.
