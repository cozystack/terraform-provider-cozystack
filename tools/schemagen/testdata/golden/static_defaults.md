| Kind | Attribute | Provider default | Schema default | Existing object after the switch | New object |
| --- | --- | --- | --- | --- | --- |
| redis | `auth_enabled` | `true` | `true` | no diff; the value stays, shown as known after apply on updates made for another reason | installation default applies on create |
| redis | `external` | `false` | `false` | no diff; the value stays, shown as known after apply on updates made for another reason | installation default applies on create |
| redis | `replicas` | `2` | `2` | no diff; the value stays, shown as known after apply on updates made for another reason | installation default applies on create |
| redis | `resources_preset` | `"t1.nano"` | `"t1.nano"` | no diff; the value stays, shown as known after apply on updates made for another reason | installation default applies on create |
| redis | `size` | `"1Gi"` | `"1Gi"` | no diff; the value stays, shown as known after apply on updates made for another reason | installation default applies on create |
| redis | `storage_class` | `""` | `""` | no diff; the value stays, shown as known after apply on updates made for another reason | installation default applies on create |
| redis | `version` | `"v8"` | `"v8"` | no diff; the value stays, shown as known after apply on updates made for another reason | installation default applies on create |
| harbor | `storage_class` | `""` | `""` | no diff; the value stays, shown as known after apply on updates made for another reason | installation default applies on create |
| kubernetes | `version` | `"v1.35"` | `"v1.35"` | no diff; the value stays, shown as known after apply on updates made for another reason | installation default applies on create |
| bucket | `locking` | `false` | `false` | no diff; the value stays, shown as known after apply on updates made for another reason | installation default applies on create |
| bucket | `storage_pool` | `""` | `""` | no diff; the value stays, shown as known after apply on updates made for another reason | installation default applies on create |
| bucket | `users.readonly` | `false` | `none` | no diff; the next update made for another reason leaves the key out and it reads back null | no change: installation defaults fill a list or map only as a whole |
| clickhouse | `log_storage_size` | `"2Gi"` | `"2Gi"` | no diff; the value stays, shown as known after apply on updates made for another reason | installation default applies on create |
| clickhouse | `log_ttl` | `15` | `15` | no diff; the value stays, shown as known after apply on updates made for another reason | installation default applies on create |
| clickhouse | `replicas` | `2` | `2` | no diff; the value stays, shown as known after apply on updates made for another reason | installation default applies on create |
| clickhouse | `resources_preset` | `"t1.small"` | `"t1.small"` | no diff; the value stays, shown as known after apply on updates made for another reason | installation default applies on create |
| clickhouse | `shards` | `1` | `1` | no diff; the value stays, shown as known after apply on updates made for another reason | installation default applies on create |
| clickhouse | `size` | `"10Gi"` | `"10Gi"` | no diff; the value stays, shown as known after apply on updates made for another reason | installation default applies on create |
| clickhouse | `storage_class` | `""` | `""` | no diff; the value stays, shown as known after apply on updates made for another reason | installation default applies on create |
| clickhouse | `users.readonly` | `false` | `none` | no diff; the next update made for another reason leaves the key out and it reads back null | no change: installation defaults fill a list or map only as a whole |
| foundationdb | `automatic_replacements` | `true` | `true` | no diff; the value stays, shown as known after apply on updates made for another reason | installation default applies on create |
| foundationdb | `image_type` | `"unified"` | `"split"` | no diff; the next update made for another reason moves the value from "unified" to "split" | installation default applies on create |
| foundationdb | `resources_preset` | `"c1.small"` | `"c1.small"` | no diff; the value stays, shown as known after apply on updates made for another reason | installation default applies on create |
| foundationdb | `storage.size` | `"16Gi"` | `"16Gi"` | no diff; the value stays, shown as known after apply on updates made for another reason | installation default applies on create unless the configuration sets its block to {} |
| foundationdb | `storage.storage_class` | `""` | `""` | no diff; the value stays, shown as known after apply on updates made for another reason | installation default applies on create unless the configuration sets its block to {} |
| kafka | `external` | `false` | `false` | no diff; the value stays, shown as known after apply on updates made for another reason | installation default applies on create |
| kafka | `kafka.replicas` | `3` | `3` | no diff; the value stays, shown as known after apply on updates made for another reason | installation default applies on create unless the configuration sets its block to {} |
| kafka | `kafka.resources_preset` | `"c1.small"` | `"c1.small"` | no diff; the value stays, shown as known after apply on updates made for another reason | installation default applies on create unless the configuration sets its block to {} |
| kafka | `kafka.size` | `"10Gi"` | `"10Gi"` | no diff; the value stays, shown as known after apply on updates made for another reason | installation default applies on create unless the configuration sets its block to {} |
| kafka | `kafka.storage_class` | `""` | `""` | no diff; the value stays, shown as known after apply on updates made for another reason | installation default applies on create unless the configuration sets its block to {} |
| kubernetes_nodes | `disk_size` | `"20Gi"` | `"20Gi"` | no diff; the value stays, shown as known after apply on updates made for another reason | installation default applies on create |
| kubernetes_nodes | `instance_type` | `"u1.medium"` | `"u1.medium"` | no diff; the value stays, shown as known after apply on updates made for another reason | installation default applies on create |
| kubernetes_nodes | `max_replicas` | `10` | `10` | no diff; the value stays, shown as known after apply on updates made for another reason | installation default applies on create |
| kubernetes_nodes | `max_unhealthy` | `"50%"` | `"50%"` | no diff; the value stays, shown as known after apply on updates made for another reason | installation default applies on create |
| kubernetes_nodes | `min_replicas` | `0` | `0` | no diff; the value stays, shown as known after apply on updates made for another reason | installation default applies on create |
| kubernetes_nodes | `storage_class` | `"replicated"` | `"replicated"` | no diff; the value stays, shown as known after apply on updates made for another reason | installation default applies on create |
| kubernetes_nodes | `version` | `"v1.35"` | `"v1.35"` | no diff; the value stays, shown as known after apply on updates made for another reason | installation default applies on create |
| mariadb | `external` | `false` | `false` | no diff; the value stays, shown as known after apply on updates made for another reason | installation default applies on create |
| mariadb | `replicas` | `2` | `2` | no diff; the value stays, shown as known after apply on updates made for another reason | installation default applies on create |
| mariadb | `resources_preset` | `"t1.nano"` | `"t1.nano"` | no diff; the value stays, shown as known after apply on updates made for another reason | installation default applies on create |
| mariadb | `size` | `"10Gi"` | `"10Gi"` | no diff; the value stays, shown as known after apply on updates made for another reason | installation default applies on create |
| mariadb | `storage_class` | `""` | `""` | no diff; the value stays, shown as known after apply on updates made for another reason | installation default applies on create |
| mariadb | `users.max_user_connections` | `0` | `none` | no diff; the next update made for another reason leaves the key out and it reads back null | no change: installation defaults fill a list or map only as a whole |
| mariadb | `version` | `"v11.8"` | `"v11.8"` | no diff; the value stays, shown as known after apply on updates made for another reason | installation default applies on create |
| mongodb | `external` | `false` | `false` | no diff; the value stays, shown as known after apply on updates made for another reason | installation default applies on create |
| mongodb | `replicas` | `3` | `3` | no diff; the value stays, shown as known after apply on updates made for another reason | installation default applies on create |
| mongodb | `resources_preset` | `"t1.small"` | `"t1.small"` | no diff; the value stays, shown as known after apply on updates made for another reason | installation default applies on create |
| mongodb | `sharding` | `false` | `false` | no diff; the value stays, shown as known after apply on updates made for another reason | installation default applies on create |
| mongodb | `size` | `"10Gi"` | `"10Gi"` | no diff; the value stays, shown as known after apply on updates made for another reason | installation default applies on create |
| mongodb | `storage_class` | `""` | `""` | no diff; the value stays, shown as known after apply on updates made for another reason | installation default applies on create |
| mongodb | `version` | `"v8"` | `"v8"` | no diff; the value stays, shown as known after apply on updates made for another reason | installation default applies on create |
| nats | `external` | `false` | `false` | no diff; the value stays, shown as known after apply on updates made for another reason | installation default applies on create |
| nats | `replicas` | `2` | `2` | no diff; the value stays, shown as known after apply on updates made for another reason | installation default applies on create |
| nats | `resources_preset` | `"t1.nano"` | `"t1.nano"` | no diff; the value stays, shown as known after apply on updates made for another reason | installation default applies on create |
| nats | `storage_class` | `""` | `""` | no diff; the value stays, shown as known after apply on updates made for another reason | installation default applies on create |
| openbao | `external` | `false` | `false` | no diff; the value stays, shown as known after apply on updates made for another reason | installation default applies on create |
| openbao | `replicas` | `1` | `1` | no diff; the value stays, shown as known after apply on updates made for another reason | installation default applies on create |
| openbao | `resources_preset` | `"t1.small"` | `"t1.small"` | no diff; the value stays, shown as known after apply on updates made for another reason | installation default applies on create |
| openbao | `size` | `"10Gi"` | `"10Gi"` | no diff; the value stays, shown as known after apply on updates made for another reason | installation default applies on create |
| openbao | `storage_class` | `""` | `""` | no diff; the value stays, shown as known after apply on updates made for another reason | installation default applies on create |
| openbao | `ui` | `true` | `true` | no diff; the value stays, shown as known after apply on updates made for another reason | installation default applies on create |
| opensearch | `external` | `false` | `false` | no diff; the value stays, shown as known after apply on updates made for another reason | installation default applies on create |
| opensearch | `replicas` | `3` | `3` | no diff; the value stays, shown as known after apply on updates made for another reason | installation default applies on create |
| opensearch | `resources_preset` | `"c1.medium"` | `"c1.medium"` | no diff; the value stays, shown as known after apply on updates made for another reason | installation default applies on create |
| opensearch | `size` | `"10Gi"` | `"10Gi"` | no diff; the value stays, shown as known after apply on updates made for another reason | installation default applies on create |
| opensearch | `storage_class` | `""` | `""` | no diff; the value stays, shown as known after apply on updates made for another reason | installation default applies on create |
| opensearch | `topology_spread_policy` | `"soft"` | `"soft"` | no diff; the value stays, shown as known after apply on updates made for another reason | installation default applies on create |
| postgres | `external` | `false` | `false` | no diff; the value stays, shown as known after apply on updates made for another reason | installation default applies on create |
| postgres | `replicas` | `2` | `2` | no diff; the value stays, shown as known after apply on updates made for another reason | installation default applies on create |
| postgres | `resources_preset` | `"t1.micro"` | `"t1.micro"` | no diff; the value stays, shown as known after apply on updates made for another reason | installation default applies on create |
| postgres | `size` | `"10Gi"` | `"10Gi"` | no diff; the value stays, shown as known after apply on updates made for another reason | installation default applies on create |
| postgres | `storage_class` | `""` | `""` | no diff; the value stays, shown as known after apply on updates made for another reason | installation default applies on create |
| postgres | `users.replication` | `false` | `none` | no diff; the next update made for another reason leaves the key out and it reads back null | no change: installation defaults fill a list or map only as a whole |
| postgres | `version` | `"v18"` | `"v18"` | no diff; the value stays, shown as known after apply on updates made for another reason | installation default applies on create |
| qdrant | `external` | `false` | `false` | no diff; the value stays, shown as known after apply on updates made for another reason | installation default applies on create |
| qdrant | `replicas` | `1` | `1` | no diff; the value stays, shown as known after apply on updates made for another reason | installation default applies on create |
| qdrant | `resources_preset` | `"t1.small"` | `"t1.small"` | no diff; the value stays, shown as known after apply on updates made for another reason | installation default applies on create |
| qdrant | `size` | `"10Gi"` | `"10Gi"` | no diff; the value stays, shown as known after apply on updates made for another reason | installation default applies on create |
| qdrant | `storage_class` | `""` | `""` | no diff; the value stays, shown as known after apply on updates made for another reason | installation default applies on create |
| rabbitmq | `external` | `false` | `false` | no diff; the value stays, shown as known after apply on updates made for another reason | installation default applies on create |
| rabbitmq | `replicas` | `3` | `3` | no diff; the value stays, shown as known after apply on updates made for another reason | installation default applies on create |
| rabbitmq | `resources_preset` | `"s1.nano"` | `"s1.nano"` | no diff; the value stays, shown as known after apply on updates made for another reason | installation default applies on create |
| rabbitmq | `size` | `"10Gi"` | `"10Gi"` | no diff; the value stays, shown as known after apply on updates made for another reason | installation default applies on create |
| rabbitmq | `storage_class` | `""` | `""` | no diff; the value stays, shown as known after apply on updates made for another reason | installation default applies on create |
| rabbitmq | `version` | `"v4.2"` | `"v4.2"` | no diff; the value stays, shown as known after apply on updates made for another reason | installation default applies on create |
| tcpbalancer | `external` | `false` | `false` | no diff; the value stays, shown as known after apply on updates made for another reason | installation default applies on create |
| tcpbalancer | `replicas` | `2` | `2` | no diff; the value stays, shown as known after apply on updates made for another reason | installation default applies on create |
| tcpbalancer | `resources_preset` | `"t1.nano"` | `"t1.nano"` | no diff; the value stays, shown as known after apply on updates made for another reason | installation default applies on create |
| tcpbalancer | `whitelist_http` | `false` | `false` | no diff; the value stays, shown as known after apply on updates made for another reason | installation default applies on create |
| tenant | `etcd` | `false` | `false` | no diff; the value stays, shown as known after apply on updates made for another reason | installation default applies on create |
| tenant | `gateway` | `false` | `false` | no diff; the value stays, shown as known after apply on updates made for another reason | installation default applies on create |
| tenant | `host` | `""` | `""` | no diff; the value stays, shown as known after apply on updates made for another reason | installation default applies on create |
| tenant | `ingress` | `false` | `false` | no diff; the value stays, shown as known after apply on updates made for another reason | installation default applies on create |
| tenant | `monitoring` | `false` | `false` | no diff; the value stays, shown as known after apply on updates made for another reason | installation default applies on create |
| tenant | `resource_quotas` | `{}` | `{}` | no diff; the value stays, shown as known after apply on updates made for another reason | installation default applies on create |
| tenant | `scheduling_class` | `""` | `""` | no diff; the value stays, shown as known after apply on updates made for another reason | installation default applies on create |
| tenant | `seaweedfs` | `false` | `false` | no diff; the value stays, shown as known after apply on updates made for another reason | installation default applies on create |
| tenant | `tracing_central` | `false` | `false` | no diff; the value stays, shown as known after apply on updates made for another reason | installation default applies on create |
| vmdisk | `optical` | `false` | `false` | no diff; the value stays, shown as known after apply on updates made for another reason | installation default applies on create |
| vmdisk | `storage` | `"5Gi"` | `"5Gi"` | no diff; the value stays, shown as known after apply on updates made for another reason | installation default applies on create |
| vmdisk | `storage_class` | `"replicated"` | `"replicated"` | no diff; the value stays, shown as known after apply on updates made for another reason | installation default applies on create |
| vminstance | `cloud_init` | `""` | `""` | no diff; the value stays, shown as known after apply on updates made for another reason | installation default applies on create |
| vminstance | `cloud_init_seed` | `""` | `""` | no diff; the value stays, shown as known after apply on updates made for another reason | installation default applies on create |
| vminstance | `cpu_model` | `""` | `""` | no diff; the value stays, shown as known after apply on updates made for another reason | installation default applies on create |
| vminstance | `external` | `false` | `false` | no diff; the value stays, shown as known after apply on updates made for another reason | installation default applies on create |
| vminstance | `external_allow_icmp` | `true` | `true` | no diff; the value stays, shown as known after apply on updates made for another reason | installation default applies on create |
| vminstance | `external_method` | `"PortList"` | `"PortList"` | no diff; the value stays, shown as known after apply on updates made for another reason | installation default applies on create |
| vminstance | `external_ports` | `[22]` | `[22]` | no diff; the value stays, shown as known after apply on updates made for another reason | installation default applies on create |
| vminstance | `instance_profile` | `"ubuntu"` | `"ubuntu"` | no diff; the value stays, shown as known after apply on updates made for another reason | installation default applies on create |
| vminstance | `instance_type` | `"u1.medium"` | `"u1.medium"` | no diff; the value stays, shown as known after apply on updates made for another reason | installation default applies on create |
| vminstance | `run_strategy` | `"Always"` | `"Always"` | no diff; the value stays, shown as known after apply on updates made for another reason | installation default applies on create |
| vpn | `external` | `false` | `false` | no diff; the value stays, shown as known after apply on updates made for another reason | installation default applies on create |
| vpn | `host` | `""` | `""` | no diff; the value stays, shown as known after apply on updates made for another reason | installation default applies on create |
| vpn | `replicas` | `2` | `2` | no diff; the value stays, shown as known after apply on updates made for another reason | installation default applies on create |
| vpn | `resources_preset` | `"t1.nano"` | `"t1.nano"` | no diff; the value stays, shown as known after apply on updates made for another reason | installation default applies on create |
