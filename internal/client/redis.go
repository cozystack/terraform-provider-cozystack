package client

// RedisResource describes the apps.cozystack.io Redis resource.
func RedisResource() Resource {
	return Resource{
		Resource: "redises",
		Kind:     "Redis",
		Managed: []string{
			"affinity", "authEnabled", "external", "maxmemory", "maxmemoryPolicy", "minReplicasMaxLag", "minReplicasToWrite", "replicas",
			"resources", "resourcesPreset", "schedulingClass", "sentinel", "size", "snapshots", "storageClass", "tls", "version",
		},
	}
}
