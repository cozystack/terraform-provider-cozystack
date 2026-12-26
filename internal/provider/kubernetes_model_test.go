package provider

import (
	"context"
	"reflect"
	"strings"
	"testing"

	"github.com/cozystack/cozystack/api/apps/v1alpha1/kubernetes"
	"github.com/cozystack/terraform-provider-cozystack/internal/client"
	"github.com/hashicorp/terraform-plugin-framework-jsontypes/jsontypes"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

// nestedSpec walks into a nested block of the emitted spec.
func nestedSpec(t *testing.T, spec map[string]any, path ...string) map[string]any {
	t.Helper()

	current := spec

	for _, key := range path {
		next, ok := current[key].(map[string]any)
		if !ok {
			t.Fatalf("spec block %q missing from the emitted spec", strings.Join(path, "."))
		}

		current = next
	}

	return current
}

func clusterBlock(values map[string]attr.Value, names ...string) types.Object {
	return schemaBlock(kubernetesSchema(), values, names...)
}

func fullKubernetesSpec() map[string]any {
	addon := func(chart string) map[string]any {
		return map[string]any{"enabled": true, "valuesOverride": map[string]any{chart: map[string]any{"replicas": int64(2)}}}
	}
	component := func(cpu string) map[string]any {
		return map[string]any{"resources": map[string]any{"cpu": cpu, "memory": "1Gi"}, "resourcesPreset": "t1.small"}
	}

	apiServer := component("500m")
	apiServer["admissionControllers"] = []any{"NodeRestriction", "PodSecurity"}
	apiServer["extraArgs"] = []any{"--v=2", "--requestheader-uid-headers=X-Remote-Uid"}
	apiServer["extraVolumes"] = []any{
		map[string]any{"configMap": map[string]any{"name": "auth-config"}, "name": "auth-config"},
		map[string]any{"name": "audit", "secret": map[string]any{"secretName": "audit"}},
	}
	apiServer["extraVolumeMounts"] = []any{
		map[string]any{"mountPath": "/etc/kubernetes/auth", "name": "auth-config"},
		map[string]any{"mountPath": "/etc/kubernetes/audit", "name": "audit"},
	}

	ingress := addon("ingress-nginx")
	ingress["exposeMethod"], ingress["hosts"] = "LoadBalancer", []any{"a.example.com", "b.example.com"}

	return map[string]any{
		"addons": map[string]any{
			"certManager": addon("cert-manager"), "gpuOperator": addon("gpu-operator"), "hami": addon("hami"),
			"ingressNginx": ingress, "monitoringAgents": addon("fluent-bit"), "ouroboros": addon("ouroboros"), "velero": addon("velero"),
			"cilium":                map[string]any{"valuesOverride": map[string]any{"cilium": map[string]any{"mtu": int64(1400)}}},
			"coredns":               map[string]any{"valuesOverride": map[string]any{"coredns": map[string]any{"replicaCount": int64(3)}}},
			"gatewayAPI":            map[string]any{"enabled": true},
			"verticalPodAutoscaler": map[string]any{"valuesOverride": map[string]any{"recommender": map[string]any{}}},
		},
		"controlPlane": map[string]any{
			"apiServer": apiServer, "controllerManager": component("250m"), "konnectivity": map[string]any{"server": component("100m")},
			"kubelet": map[string]any{"preferredAddressTypes": []any{"Hostname", "InternalIP"}}, "replicas": int64(3), "scheduler": component("150m"),
		},
		"etcd": map[string]any{"replicas": int64(1)}, "host": "cluster.example.com", "network": map[string]any{"name": "vpc-a"},
		"oidc": map[string]any{
			"mode":  "System",
			"users": []any{map[string]any{"email": "operator@example.test", "role": "admin"}},
			"customConfig": map[string]any{
				"config":    "",
				"secretRef": map[string]any{"name": "tenant-authentication-config"},
			},
		},
		"proxmox": map[string]any{
			"allowedNodes": []any{"pve1", "pve2"}, "ccm": map[string]any{"credentialsSecretName": "pve-ccm"},
			"csi": map[string]any{
				"credentialsSecretName": "pve-csi", "enabled": false,
				"storageClasses": []any{
					map[string]any{"name": "fast", "storage": "local-zfs", "fstype": "xfs", "reclaimPolicy": "Retain", "ssd": true},
					map[string]any{"name": "slow", "storage": "nfs"},
				},
			},
			"dnsServers": []any{"192.0.2.53", "198.51.100.53"}, "insecure": true,
			"ipv4Config": map[string]any{"addresses": []any{"192.0.2.16/28", "192.0.2.64-192.0.2.96"}, "gateway": "192.0.2.1", "prefix": int64(25)},
		},
		"schedulingClass": "gpu-west", "storageClass": "local", "substrate": "proxmox", "version": "v1.34",
	}
}

func fullKubernetesModel() kubernetesModel {
	var model kubernetesModel

	if diags := model.flatten(&client.Application{Name: "cluster", Namespace: "tenant-root", Spec: fullKubernetesSpec()}); diags.HasError() {
		panic(diags)
	}

	return model
}

func TestKubernetesFlattenThenExpandKeepsTheSpec(t *testing.T) {
	t.Parallel()

	model := fullKubernetesModel()

	got, diags := model.expand(context.Background())
	if diags.HasError() {
		t.Fatalf("expand diagnostics: %v", diags)
	}

	want := fullKubernetesSpec()
	if !reflect.DeepEqual(got.Spec, want) {
		t.Errorf("spec after a round trip = %v, want %v", got.Spec, want)
	}

	assertManagedKeys(t, got.Spec, client.KubernetesResource())
	assertSpecCoverage(t, got.Spec, kubernetes.ConfigSpec{})

	class, _ := got.Spec["proxmox"].(map[string]any)["csi"].(map[string]any)["storageClasses"].([]any)[0].(map[string]any)
	assertSpecCoverage(t, class, kubernetes.ProxmoxStorageClass{})
}

func TestKubernetesFlattenReportsAValueOfAnotherType(t *testing.T) {
	t.Parallel()

	spec := map[string]any{"controlPlane": map[string]any{"apiServer": map[string]any{"extraArgs": []any{true}}}}

	var model kubernetesModel

	if diags := model.flatten(&client.Application{Spec: spec}); !diags.HasError() {
		t.Error("no error for an argument that is not a string")
	}
}

func TestKubernetesFlattenReadsTheAttributes(t *testing.T) {
	t.Parallel()

	model := fullKubernetesModel()

	if model.Version.ValueString() != "v1.34" || model.StorageClass.ValueString() != "local" || model.Host.ValueString() != "cluster.example.com" {
		t.Errorf("version, storage_class and host = %v, %v and %v", model.Version, model.StorageClass, model.Host)
	}

	apiServer, _ := model.ControlPlane.Attributes()["api_server"].(types.Object)
	if got := apiServer.Attributes()["extra_args"]; !got.Equal(stringList("--v=2", "--requestheader-uid-headers=X-Remote-Uid")) {
		t.Errorf("control_plane.api_server.extra_args = %v", got)
	}

	cilium, _ := model.Addons.Attributes()["cilium"].(types.Object)
	if got := cilium.Attributes()["values_override"]; !got.Equal(sensitiveJSON{jsontypes.NewNormalizedValue(`{"cilium":{"mtu":1400}}`)}) {
		t.Errorf("addons.cilium.values_override = %v", got)
	}
}

// TestKubernetesExpandOIDCUserKeysMatchUserSpec guards user entries separately
// because recursive ConfigSpec traversal stops at the OIDC users slice.
func TestKubernetesExpandOIDCUserKeysMatchUserSpec(t *testing.T) {
	t.Parallel()

	model := fullKubernetesModel()

	got, diags := model.expand(context.Background())
	if diags.HasError() {
		t.Fatalf("expand diagnostics: %v", diags)
	}

	oidc, _ := got.Spec["oidc"].(map[string]any)
	users, _ := oidc["users"].([]any)
	user, _ := users[0].(map[string]any)

	assertSpecCoverage(t, user, kubernetes.OIDCUser{})
}
