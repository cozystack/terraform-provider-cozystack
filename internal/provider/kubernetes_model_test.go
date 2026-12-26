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
				"config":    "apiVersion: apiserver.config.k8s.io/v1beta1\n",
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

func TestKubernetesResourceFlatten_KeepsUnconfiguredOIDCOut(t *testing.T) {
	t.Parallel()

	app := &client.Application{Name: "cluster", Namespace: "tenant-root", Spec: map[string]any{
		"oidc":         defaultOIDC(),
		"controlPlane": map[string]any{"replicas": int64(2)},
	}}

	var (
		resourceModel   kubernetesResourceModel
		dataSourceModel kubernetesModel
	)

	if diags := resourceModel.flatten(app); diags.HasError() {
		t.Fatalf("flatten diagnostics: %v", diags)
	}

	if !resourceModel.OIDC.IsNull() {
		t.Errorf("oidc = %v after a read of an unconfigured cluster, want null", resourceModel.OIDC)
	}

	if got := resourceModel.ControlPlane.Attributes()[attrReplicas]; !types.Int64Value(2).Equal(got) {
		t.Errorf("control_plane.replicas = %v, want the stored 2", got)
	}

	if diags := dataSourceModel.flatten(app); diags.HasError() {
		t.Fatalf("flatten diagnostics: %v", diags)
	}

	mode, _ := dataSourceModel.OIDC.Attributes()["mode"].(types.String)
	if mode.ValueString() != "None" {
		t.Errorf("data source oidc.mode = %q, want the platform's None", mode.ValueString())
	}
}

func TestKubernetesExpand_OIDCOmittedWhenUnset(t *testing.T) {
	t.Parallel()

	model := fullKubernetesModel()
	model.OIDC = types.ObjectNull(k8sOIDCObjectType())

	got, diags := model.expand(context.Background())
	if diags.HasError() {
		t.Fatalf("expand diagnostics: %v", diags)
	}

	if _, ok := got.Spec["oidc"]; ok {
		t.Errorf("oidc key present for an unset block, want omitted")
	}
}

func TestKubernetesExpand_OIDCUsersAndCustomConfig(t *testing.T) {
	t.Parallel()

	model := fullKubernetesModel()

	got, diags := model.expand(context.Background())
	if diags.HasError() {
		t.Fatalf("expand diagnostics: %v", diags)
	}

	oidc, _ := got.Spec["oidc"].(map[string]any)
	if oidc["mode"] != "System" {
		t.Errorf("oidc.mode = %v, want System", oidc["mode"])
	}

	users, _ := oidc["users"].([]any)
	if len(users) != 1 {
		t.Fatalf("oidc.users has %d entries, want 1", len(users))
	}

	user, _ := users[0].(map[string]any)
	if user["email"] != "operator@example.test" || user["role"] != "admin" {
		t.Errorf("oidc.users[0] = %v, want the admin operator entry", user)
	}

	custom, _ := oidc["customConfig"].(map[string]any)

	secretRef, _ := custom["secretRef"].(map[string]any)
	if secretRef["name"] != "tenant-authentication-config" {
		t.Errorf("oidc.customConfig.secretRef.name = %v, want tenant-authentication-config", secretRef["name"])
	}
}

// An empty users list is not the same as no users list: the platform defaults
// the key to an empty list, so a practitioner who writes `users = []` is opting
// out of user bindings explicitly and the key must be emitted as written.
func TestKubernetesExpand_OIDCEmptyUsersListIsEmitted(t *testing.T) {
	t.Parallel()

	model := fullKubernetesModel()
	model.OIDC = types.ObjectValueMust(k8sOIDCObjectType(), map[string]attr.Value{
		"mode":          types.StringValue("None"),
		"users":         types.ListValueMust(types.ObjectType{AttrTypes: k8sOIDCUserObjectType()}, []attr.Value{}),
		"custom_config": types.ObjectNull(k8sOIDCCustomConfigObjectType()),
	})

	got, diags := model.expand(context.Background())
	if diags.HasError() {
		t.Fatalf("expand diagnostics: %v", diags)
	}

	oidc, _ := got.Spec["oidc"].(map[string]any)

	users, ok := oidc["users"].([]any)
	if !ok || len(users) != 0 {
		t.Errorf("oidc.users = %#v, want an empty list", oidc["users"])
	}

	if _, ok := oidc["customConfig"]; ok {
		t.Errorf("oidc.customConfig present for an unset block, want omitted")
	}
}

func TestKubernetesFlatten_OIDC(t *testing.T) {
	t.Parallel()

	null, diags := flattenOIDC(nil)
	if diags.HasError() {
		t.Fatalf("flatten diagnostics: %v", diags)
	}

	if !null.IsNull() {
		t.Errorf("oidc = %v for an absent key, want null", null)
	}

	got, diags := flattenOIDC(map[string]any{
		"mode":         "System",
		"users":        []any{map[string]any{"email": "operator@example.test", "role": "view"}},
		"customConfig": map[string]any{"config": "", "secretRef": map[string]any{"name": ""}},
	})
	if diags.HasError() {
		t.Fatalf("flatten diagnostics: %v", diags)
	}

	users, _ := got.Attributes()["users"].(types.List)
	if len(users.Elements()) != 1 {
		t.Fatalf("oidc.users has %d elements, want 1", len(users.Elements()))
	}

	custom, _ := got.Attributes()["custom_config"].(types.Object)

	config, _ := custom.Attributes()["config"].(types.String)
	if config.IsNull() {
		t.Errorf("custom_config.config is null, want the server's empty string")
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

func TestKubernetesResourceFlatten_ShowsOIDCDrift(t *testing.T) {
	t.Parallel()

	resourceModel := kubernetesResourceModel{kubernetesModel: kubernetesModel{
		OIDC: types.ObjectValueMust(k8sOIDCObjectType(), map[string]attr.Value{
			"mode":          types.StringValue("System"),
			"users":         types.ListNull(types.ObjectType{AttrTypes: k8sOIDCUserObjectType()}),
			"custom_config": types.ObjectNull(k8sOIDCCustomConfigObjectType()),
		}),
	}}

	app := &client.Application{
		Name:      "cluster",
		Namespace: "tenant-root",
		Spec: map[string]any{
			"oidc": map[string]any{
				"mode":  "None",
				"users": []any{map[string]any{"email": "operator@example.test", "role": "admin"}},
			},
		},
	}

	if diags := resourceModel.flatten(app); diags.HasError() {
		t.Fatalf("flatten diagnostics: %v", diags)
	}

	mode, _ := resourceModel.OIDC.Attributes()["mode"].(types.String)
	if mode.ValueString() != "None" {
		t.Errorf("oidc.mode = %q, want the server's None so the drift is planned away", mode.ValueString())
	}

	users, _ := resourceModel.OIDC.Attributes()["users"].(types.List)
	if len(users.Elements()) != 1 {
		t.Errorf("oidc.users = %v, want the server's entry so its removal is planned", users)
	}
}

func TestKubernetesResourceFlatten_MergesOIDCWithStoredDefaults(t *testing.T) {
	t.Parallel()

	oidc := func(mode string, customConfig types.Object) types.Object {
		return types.ObjectValueMust(k8sOIDCObjectType(), map[string]attr.Value{
			"mode":          types.StringValue(mode),
			"users":         types.ListNull(types.ObjectType{AttrTypes: k8sOIDCUserObjectType()}),
			"custom_config": customConfig,
		})
	}
	customConfig := func(secretRef types.Object) types.Object {
		return types.ObjectValueMust(k8sOIDCCustomConfigObjectType(), map[string]attr.Value{
			"config": types.StringValue("jwt: []"), "secret_ref": secretRef,
		})
	}
	secretRef := types.ObjectValueMust(k8sOIDCSecretRefObjectType(), map[string]attr.Value{attrName: types.StringValue("auth")})

	for name, tt := range map[string]struct {
		stored, want types.Object
		live         map[string]any
	}{
		"a configured default stays": {
			oidc("None", types.ObjectNull(k8sOIDCCustomConfigObjectType())),
			oidc("None", types.ObjectNull(k8sOIDCCustomConfigObjectType())),
			defaultOIDC(),
		},
		"an attribute set in a nested block shows": {
			oidc("CustomConfig", customConfig(types.ObjectNull(k8sOIDCSecretRefObjectType()))),
			oidc("CustomConfig", customConfig(secretRef)),
			map[string]any{
				"mode": "CustomConfig", "users": []any{},
				"customConfig": map[string]any{"config": "jwt: []", "secretRef": map[string]any{attrName: "auth"}},
			},
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			model := kubernetesResourceModel{kubernetesModel: kubernetesModel{OIDC: tt.stored}}
			if diags := model.flatten(&client.Application{Name: "cluster", Namespace: "tenant-root", Spec: map[string]any{attrOIDC: tt.live}}); diags.HasError() {
				t.Fatalf("flatten diagnostics: %v", diags)
			}

			if !model.OIDC.Equal(tt.want) {
				t.Errorf("oidc = %v, want %v", model.OIDC, tt.want)
			}
		})
	}
}

// Nested objects are trimmed the same way, so a configured secret reference does
// not drag the inline config the server reports alongside it into state.
func TestKubernetesResourceFlatten_TrimsNestedObjects(t *testing.T) {
	t.Parallel()

	secretRef := types.ObjectValueMust(k8sOIDCSecretRefObjectType(), map[string]attr.Value{
		attrName: types.StringValue("tenant-authentication-config"),
	})

	resourceModel := kubernetesResourceModel{kubernetesModel: kubernetesModel{
		OIDC: types.ObjectValueMust(k8sOIDCObjectType(), map[string]attr.Value{
			"mode":  types.StringValue("CustomConfig"),
			"users": types.ListNull(types.ObjectType{AttrTypes: k8sOIDCUserObjectType()}),
			"custom_config": types.ObjectValueMust(k8sOIDCCustomConfigObjectType(), map[string]attr.Value{
				"config":     types.StringNull(),
				"secret_ref": secretRef,
			}),
		}),
	}}

	app := &client.Application{
		Name:      "cluster",
		Namespace: "tenant-root",
		Spec: map[string]any{
			"oidc": map[string]any{
				"mode":  "CustomConfig",
				"users": []any{},
				"customConfig": map[string]any{
					"config":    "",
					"secretRef": map[string]any{"name": "tenant-authentication-config"},
				},
			},
		},
	}

	if diags := resourceModel.flatten(app); diags.HasError() {
		t.Fatalf("flatten diagnostics: %v", diags)
	}

	users, _ := resourceModel.OIDC.Attributes()["users"].(types.List)
	if !users.IsNull() {
		t.Errorf("oidc.users = %v, want null — the server's empty list is not a configured value", users)
	}

	custom, _ := resourceModel.OIDC.Attributes()["custom_config"].(types.Object)

	config, _ := custom.Attributes()["config"].(types.String)
	if !config.IsNull() {
		t.Errorf("oidc.custom_config.config = %v, want null", config)
	}

	ref, _ := custom.Attributes()["secret_ref"].(types.Object)

	name, _ := ref.Attributes()[attrName].(types.String)
	if name.ValueString() != "tenant-authentication-config" {
		t.Errorf("oidc.custom_config.secret_ref.name = %q, want the configured Secret", name.ValueString())
	}
}

func TestKeepConfiguredAttributes_NullsMatchTheAttributeType(t *testing.T) {
	t.Parallel()

	objectType := map[string]attr.Type{
		"text":   types.StringType,
		"count":  types.Int64Type,
		"toggle": types.BoolType,
	}

	configured := types.ObjectValueMust(objectType, map[string]attr.Value{
		"text":   types.StringValue("set"),
		"count":  types.Int64Value(3),
		"toggle": types.BoolValue(true),
	})

	// A server that reports none of the keys back.
	server := types.ObjectValueMust(objectType, map[string]attr.Value{
		"text":   types.StringNull(),
		"count":  types.Int64Null(),
		"toggle": types.BoolNull(),
	})

	empty := types.ObjectValueMust(map[string]attr.Type{}, map[string]attr.Value{})

	got, diags := keepConfiguredAttributes(context.Background(), configured, empty)
	if diags.HasError() {
		t.Fatalf("diagnostics: %v", diags)
	}

	if !got.Equal(server) {
		t.Errorf("trimmed object = %v, want every attribute null at its own type", got)
	}
}
