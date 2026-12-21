package client

// HarborResource identifies the Harbor application kind.
func HarborResource() Resource {
	return Resource{
		Resource: "harbors",
		Kind:     "Harbor",
		Managed:  []string{"core", "host", "managementWhitelist", "nginx", "portal", "registry", "schedulingClass", "storageClass"},
	}
}
