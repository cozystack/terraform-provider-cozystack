package client

// KubernetesResource identifies the Kubernetes application kind.
func KubernetesResource() Resource {
	return Resource{
		Resource: "kuberneteses",
		Kind:     "Kubernetes",
		Managed:  []string{"addons", "controlPlane", "etcd", "host", "network", "oidc", "proxmox", "schedulingClass", "storageClass", "substrate", "version"},
	}
}

// KubernetesNodesResource identifies the KubernetesNodes application kind: a
// worker node pool attached by name to a Kubernetes cluster in the same
// namespace.
func KubernetesNodesResource() Resource {
	return Resource{
		Resource: "kubernetesnodeses",
		Kind:     "KubernetesNodes",
		Managed:  []string{"cluster", "diskSize", "gpus", "instanceType", "kernelModules", "kubelet", "logSerialConsole", "maxNodeProvisionTime", "maxReplicas", "maxUnavailable", "maxUnhealthy", "minReplicas", "network", "nodeStartupTimeout", "osImage", "podCpuLimit", "podCpuRequest", "proxmox", "readyFalseTimeout", "readyUnknownTimeout", "resources", "roles", "routeTable", "storageClass", "substrate", "talos", "version"},
	}
}
