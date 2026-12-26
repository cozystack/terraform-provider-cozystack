package client

// ExternalDNSResource describes the apps.cozystack.io ExternalDNS resource.
func ExternalDNSResource() Resource {
	return Resource{
		Resource: "externaldns",
		Kind:     "ExternalDNS",
		Managed: []string{
			"annotationPrefix", "aws", "azure", "cloudflare", "digitalocean", "domainFilters", "exoscale", "extraArgs", "gatewayAPI",
			"godaddy", "google", "linode", "ovh", "policy", "provider", "resources", "resourcesPreset", "schedulingClass",
		},
	}
}
