package client

// MongoDBResource describes the apps.cozystack.io MongoDB resource.
func MongoDBResource() Resource {
	return Resource{
		Resource: "mongodbs",
		Kind:     "MongoDB",
		Managed:  []string{"backup", "bootstrap", "databases", "external", "replicas", "resources", "resourcesPreset", "schedulingClass", "sharding", "shardingConfig", "size", "storageClass", "users", "version"},
	}
}
