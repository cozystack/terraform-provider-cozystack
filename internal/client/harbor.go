package client

// HarborResource identifies the Harbor application kind.
func HarborResource() Resource {
	return Resource{
		Resource: "harbors",
		Kind:     "Harbor",
		Managed: []string{
			"core", "database", "host", "jobservice", "managementWhitelist", "nginx", "portal", "redis", "registry",
			"schedulingClass", "storageClass", "trivy",
		},
	}
}
