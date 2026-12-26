package client

// ValkeyResource describes the apps.cozystack.io Valkey resource.
func ValkeyResource() Resource {
	return Resource{
		Resource: "valkeys",
		Kind:     "Valkey",
		Managed: []string{
			"authEnabled", "external", "replicas", "resources", "resourcesPreset", "schedulingClass", "size", "storageClass", "version",
		},
	}
}
