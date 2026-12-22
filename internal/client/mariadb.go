package client

// MariaDBResource describes the apps.cozystack.io MariaDB resource.
func MariaDBResource() Resource {
	return Resource{
		Resource: "mariadbs",
		Kind:     "MariaDB",
		Managed:  []string{"databases", "external", "replicas", "resources", "resourcesPreset", "schedulingClass", "size", "storageClass", "tls", "users", "version"},
	}
}
