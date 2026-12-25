package client

// NATSResource describes the apps.cozystack.io NATS resource.
func NATSResource() Resource {
	return Resource{
		Resource: "natses",
		Kind:     "NATS",
		Managed:  []string{"config", "external", "jetstream", "replicas", "resources", "resourcesPreset", "schedulingClass", "storageClass", "tls", "users"},
	}
}
