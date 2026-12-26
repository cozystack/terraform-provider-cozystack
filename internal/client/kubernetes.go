package client

import (
	"github.com/cockroachdb/errors"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
)

// KubernetesResource identifies the Kubernetes application kind.
func KubernetesResource() Resource {
	return Resource{
		Resource: "kuberneteses",
		Kind:     "Kubernetes",
		Refuse:   refuseTwoOIDCConfigs,
		Managed:  []string{"addons", "controlPlane", "etcd", "host", "network", "oidc", "proxmox", "schedulingClass", "storageClass", "substrate", "version"},
	}
}

var errTwoOIDCConfigs = errors.New("the update would leave both oidc.customConfig.config and " +
	"oidc.customConfig.secretRef.name set, and with oidc.mode = CustomConfig the chart refuses the two together: " +
	"refresh the state and plan again, or set the other one to an empty string")

func refuseTwoOIDCConfigs(spec map[string]any) error {
	mode, _, _ := unstructured.NestedString(spec, "oidc", "mode")
	inline, _, _ := unstructured.NestedString(spec, "oidc", "customConfig", "config")
	secret, _, _ := unstructured.NestedString(spec, "oidc", "customConfig", "secretRef", "name")

	if mode == "CustomConfig" && inline != "" && secret != "" {
		return errTwoOIDCConfigs
	}

	return nil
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
