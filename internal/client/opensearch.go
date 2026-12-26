package client

// OpenSearchResource describes the apps.cozystack.io OpenSearch resource.
func OpenSearchResource() Resource {
	return Resource{
		Resource: "opensearches",
		Kind:     "OpenSearch",
		Managed:  []string{"dashboards", "external", "nodeRoles", "replicas", "resources", "resourcesPreset", "schedulingClass", "size", "storageClass", "tls", "topologySpreadPolicy", "users", "version"},
	}
}
