package client

// EtcdResource describes the apps.cozystack.io Etcd resource.
func EtcdResource() Resource { return Resource{Resource: "etcds", Kind: "Etcd"} }

// IngressResource describes the apps.cozystack.io Ingress resource.
func IngressResource() Resource { return Resource{Resource: "ingresses", Kind: "Ingress"} }

// ComputePlaneResource describes the apps.cozystack.io ComputePlane resource.
func ComputePlaneResource() Resource {
	return Resource{Resource: "computeplanes", Kind: "ComputePlane"}
}

// InfoResource describes the apps.cozystack.io Info resource.
func InfoResource() Resource { return Resource{Resource: "infos", Kind: "Info"} }

// BootBoxResource describes the apps.cozystack.io BootBox resource.
func BootBoxResource() Resource { return Resource{Resource: "bootboxes", Kind: "BootBox"} }

// MonitoringResource describes the apps.cozystack.io Monitoring resource.
func MonitoringResource() Resource { return Resource{Resource: "monitorings", Kind: "Monitoring"} }

// SeaweedFSResource describes the apps.cozystack.io SeaweedFS resource.
func SeaweedFSResource() Resource { return Resource{Resource: "seaweedfses", Kind: "SeaweedFS"} }
