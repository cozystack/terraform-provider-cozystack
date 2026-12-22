package client

// MongoDBResource describes the apps.cozystack.io MongoDB resource.
func MongoDBResource() Resource {
	return Resource{
		Resource: "mongodbs",
		Kind:     "MongoDB",
		Managed:  []string{"databases", "external", "replicas", "resources", "resourcesPreset", "schedulingClass", "sharding", "size", "storageClass", "users", "version"},
	}
}
