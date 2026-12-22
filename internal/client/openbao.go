package client

// OpenBaoResource describes the apps.cozystack.io OpenBAO resource.
func OpenBaoResource() Resource {
	return Resource{
		Resource: "openbaos",
		Kind:     "OpenBAO",
		Managed:  []string{"external", "replicas", "resources", "resourcesPreset", "schedulingClass", "seal", "size", "storageClass", "ui"},
	}
}
