package client

// OpenBaoResource describes the apps.cozystack.io OpenBAO resource.
func OpenBaoResource() Resource {
	return Resource{
		Resource: "openbaos",
		Kind:     "OpenBAO",
		Managed:  []string{"external", "replicas", "resources", "resourcesPreset", "schedulingClass", "seal", "size", "storageClass", "ui"},
		// A new instance is sealed until somebody initialises it, which the chart
		// does not do.
		WorkloadsStayDown: func(map[string]any) bool { return true },
	}
}
