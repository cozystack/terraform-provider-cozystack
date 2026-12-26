package client

// TCPBalancerResource identifies the TCPBalancer application kind.
func TCPBalancerResource() Resource {
	return Resource{
		Resource: "tcpbalancers",
		Kind:     "TCPBalancer",
		Managed:  []string{"external", "httpAndHttps", "kubernetesAndTalos", "replicas", "resources", "resourcesPreset", "schedulingClass", "whitelist", "whitelistHTTP"},
	}
}
