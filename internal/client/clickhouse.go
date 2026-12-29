package client

// ClickHouseResource describes the apps.cozystack.io ClickHouse resource.
func ClickHouseResource() Resource {
	return Resource{
		Resource: "clickhouses",
		Kind:     "ClickHouse",
		Managed: []string{
			"backup", "clickhouseKeeper", "logStorageSize", "logTTL", "replicas", "resources", "resourcesPreset",
			"schedulingClass", "shards", "size", "storageClass", "tls", "users", "version",
		},
	}
}
