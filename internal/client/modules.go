package client

// EtcdResource describes the apps.cozystack.io Etcd resource.
func EtcdResource() Resource {
	return Resource{
		Resource: "etcds",
		Kind:     "Etcd",
		Managed:  []string{"affinity", "replicas", "resources", "schedulingClass", "size", "storageClass", "version"},
	}
}

// IngressResource describes the apps.cozystack.io Ingress resource.
func IngressResource() Resource {
	return Resource{
		Resource: "ingresses",
		Kind:     "Ingress",
		Managed:  []string{"cloudflareProxy", "proxyProtocol", "replicas", "resources", "resourcesPreset", "schedulingClass", "whitelist"},
	}
}

// ComputePlaneResource describes the apps.cozystack.io ComputePlane resource.
func ComputePlaneResource() Resource {
	return Resource{Resource: "computeplanes", Kind: "ComputePlane", Managed: []string{"nodeGroups"}}
}

// InfoResource describes the apps.cozystack.io Info resource.
func InfoResource() Resource { return Resource{Resource: "infos", Kind: "Info"} }

// BootBoxResource describes the apps.cozystack.io BootBox resource.
func BootBoxResource() Resource {
	return Resource{
		Resource: "bootboxes",
		Kind:     "BootBox",
		Managed:  []string{"machines", "schedulingClass", "whitelist", "whitelistHTTP"},
	}
}

// MonitoringResource describes the apps.cozystack.io Monitoring resource.
func MonitoringResource() Resource {
	return Resource{
		Resource: "monitorings",
		Kind:     "Monitoring",
		Managed: []string{
			"alerta", "grafana", "host", "logsStorages", "metricsStorages", "oidc", "schedulingClass",
			"tracingCentralHost", "tracingCollector", "tracingStorages", "vmagent",
		},
	}
}

// SeaweedFSResource describes the apps.cozystack.io SeaweedFS resource.
func SeaweedFSResource() Resource {
	return Resource{
		Resource: "seaweedfses",
		Kind:     "SeaweedFS",
		Managed: []string{
			"cosi", "db", "filer", "host", "lifecycle", "master", "replicationFactor", "s3", "schedulingClass", "topology", "volume",
		},
	}
}
