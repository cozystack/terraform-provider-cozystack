package provider

import (
	"context"
	"strings"
	"testing"

	"github.com/cozystack/cozystack/api/apps/v1alpha1/kubernetes"
	"github.com/cozystack/terraform-provider-cozystack/internal/client"
	"github.com/hashicorp/terraform-plugin-framework-jsontypes/jsontypes"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

// fullOIDCObject sets every OIDC key so the coverage guards see the whole
// surface. An inline config and a secretRef are mutually exclusive in practice;
// the schema validators reject that pairing, expand does not police it.
func fullOIDCObject() types.Object {
	user := types.ObjectValueMust(k8sOIDCUserObjectType(), map[string]attr.Value{
		"email": types.StringValue("operator@example.test"),
		"role":  types.StringValue("admin"),
	})

	secretRef := types.ObjectValueMust(k8sOIDCSecretRefObjectType(), map[string]attr.Value{
		attrName: types.StringValue("tenant-authentication-config"),
	})

	customConfig := types.ObjectValueMust(k8sOIDCCustomConfigObjectType(), map[string]attr.Value{
		"config":     types.StringValue("apiVersion: apiserver.config.k8s.io/v1beta1\n"),
		"secret_ref": secretRef,
	})

	return types.ObjectValueMust(k8sOIDCObjectType(), map[string]attr.Value{
		"mode":          types.StringValue("System"),
		"users":         types.ListValueMust(types.ObjectType{AttrTypes: k8sOIDCUserObjectType()}, []attr.Value{user}),
		"custom_config": customConfig,
	})
}

func fullControlPlaneObject() types.Object {
	apiServer := types.ObjectValueMust(k8sAPIServerObjectType(), map[string]attr.Value{
		"extra_args": types.ListValueMust(types.StringType, []attr.Value{
			types.StringValue("--requestheader-uid-headers=X-Remote-Uid"),
		}),
		"extra_volumes": types.ListValueMust(jsontypes.NormalizedType{}, []attr.Value{
			jsontypes.NewNormalizedValue(`{"configMap":{"name":"auth-config"},"name":"auth-config"}`),
		}),
		"extra_volume_mounts": types.ListValueMust(jsontypes.NormalizedType{}, []attr.Value{
			jsontypes.NewNormalizedValue(`{"mountPath":"/etc/kubernetes/auth","name":"auth-config"}`),
		}),
	})

	return types.ObjectValueMust(k8sControlPlaneObjectType(), map[string]attr.Value{
		"api_server": apiServer,
	})
}

func fullKubernetesModel() kubernetesModel {
	return kubernetesModel{
		Name:         types.StringValue("cluster"),
		Namespace:    types.StringValue("tenant-root"),
		StorageClass: types.StringValue("replicated"),
		Version:      types.StringValue("v1.35"),
		Host:         types.StringValue("cluster.example.com"),
		OIDC:         fullOIDCObject(),
		ControlPlane: fullControlPlaneObject(),
		Network: types.ObjectValueMust(k8sNetworkObjectType(), map[string]attr.Value{
			attrName: types.StringValue("vpc-a"),
		}),
		Etcd: types.ObjectValueMust(k8sEtcdObjectType(), map[string]attr.Value{
			attrReplicas: types.Int64Value(1),
		}),

		SchedulingClass: types.StringValue("gpu-west"),
	}
}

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

func TestKubernetesExpand_OmitsEmptyHost(t *testing.T) {
	t.Parallel()

	model := fullKubernetesModel()
	model.Host = types.StringValue("")

	got, diags := model.expand(context.Background())
	if diags.HasError() {
		t.Fatalf("expand diagnostics: %v", diags)
	}

	if _, ok := got.Spec[attrHost]; ok {
		t.Errorf("host key present for empty host, want omitted")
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

// controlPlane is a passthrough to the KamajiControlPlane. Everything except
// apiServer stays server-defaulted, so an unset block must not appear.
func TestKubernetesExpand_ControlPlane(t *testing.T) {
	t.Parallel()

	model := fullKubernetesModel()
	model.ControlPlane = types.ObjectNull(k8sControlPlaneObjectType())

	got, diags := model.expand(context.Background())
	if diags.HasError() {
		t.Fatalf("expand diagnostics: %v", diags)
	}

	if _, ok := got.Spec["controlPlane"]; ok {
		t.Fatalf("controlPlane key present for an unset block, want omitted")
	}

	model = fullKubernetesModel()

	got, diags = model.expand(context.Background())
	if diags.HasError() {
		t.Fatalf("expand diagnostics: %v", diags)
	}

	apiServer := nestedSpec(t, got.Spec, "controlPlane", "apiServer")

	args, _ := apiServer["extraArgs"].([]any)
	if len(args) != 1 || args[0] != "--requestheader-uid-headers=X-Remote-Uid" {
		t.Errorf("apiServer.extraArgs = %v, want the single passthrough flag", args)
	}

	volumes, _ := apiServer["extraVolumes"].([]any)

	volume, _ := volumes[0].(map[string]any)
	if volume["name"] != "auth-config" {
		t.Errorf("apiServer.extraVolumes[0] = %v, want the auth-config volume", volume)
	}
}

func TestKubernetesFlatten_ControlPlane(t *testing.T) {
	t.Parallel()

	null, diags := flattenControlPlane(nil)
	if diags.HasError() {
		t.Fatalf("flatten diagnostics: %v", diags)
	}

	if !null.IsNull() {
		t.Errorf("control_plane = %v for an absent key, want null", null)
	}

	got, diags := flattenControlPlane(map[string]any{
		"apiServer": map[string]any{
			"extraArgs":         []any{},
			"extraVolumes":      []any{map[string]any{"name": "auth-config"}},
			"extraVolumeMounts": []any{},
		},
	})
	if diags.HasError() {
		t.Fatalf("flatten diagnostics: %v", diags)
	}

	apiServer, _ := got.Attributes()["api_server"].(types.Object)

	// The platform defaults these to empty lists, so an empty list read back is
	// a real value and must not collapse to null.
	args, _ := apiServer.Attributes()["extra_args"].(types.List)
	if args.IsNull() {
		t.Errorf("extra_args = null for a stored empty list, want an empty list")
	}

	volumes, _ := apiServer.Attributes()["extra_volumes"].(types.List)
	if len(volumes.Elements()) != 1 {
		t.Fatalf("extra_volumes has %d elements, want 1", len(volumes.Elements()))
	}

	encoded, _ := volumes.Elements()[0].(jsontypes.Normalized)
	if encoded.ValueString() != `{"name":"auth-config"}` {
		t.Errorf("extra_volumes[0] = %s, want the auth-config volume as JSON", encoded.ValueString())
	}
}

func TestKubernetesFlatten_RoundTrip(t *testing.T) {
	t.Parallel()

	app := &client.Application{
		Name:      "cluster",
		Namespace: "tenant-root",
		Spec: map[string]any{
			"storageClass": "replicated",
			"version":      "v1.34",
			"host":         "cluster.example.com",
		},
		Status: client.ApplicationStatus{Version: "1.0.0", Ready: true},
	}

	var model kubernetesModel

	if diags := model.flatten(app); diags.HasError() {
		t.Fatalf("flatten diagnostics: %v", diags)
	}

	if model.Version.ValueString() != "v1.34" {
		t.Errorf("version = %q, want v1.34", model.Version.ValueString())
	}
}

func TestKubernetesExpandKeysMatchConfigSpec(t *testing.T) {
	t.Parallel()

	model := fullKubernetesModel()

	got, diags := model.expand(context.Background())
	if diags.HasError() {
		t.Fatalf("expand diagnostics: %v", diags)
	}

	assertManagedKeys(t, got.Spec, client.KubernetesResource())
	assertSpecCoverage(t, got.Spec, kubernetes.ConfigSpec{}, "addons", "substrate", "proxmox",
		"controlPlane.controllerManager", "controlPlane.konnectivity",
		"controlPlane.replicas", "controlPlane.scheduler", "controlPlane.kubelet",
		"controlPlane.apiServer.resources", "controlPlane.apiServer.resourcesPreset",
		"controlPlane.apiServer.admissionControllers",
	)
}

func TestKubernetesResourceFlatten_KeepsUnconfiguredOIDCAndControlPlaneOut(t *testing.T) {
	t.Parallel()

	app := &client.Application{
		Name:      "cluster",
		Namespace: "tenant-root",
		Spec: map[string]any{
			"storageClass": "replicated",
			"version":      "v1.35",
			// The oidc and controlPlane surface the server materialises for a
			// cluster whose configuration pinned none of it.
			"oidc":         map[string]any{"mode": "None", "users": []any{}},
			"controlPlane": map[string]any{"apiServer": map[string]any{"extraArgs": []any{}}},
		},
	}

	var resourceModel kubernetesResourceModel

	if diags := resourceModel.flatten(app); diags.HasError() {
		t.Fatalf("flatten diagnostics: %v", diags)
	}

	for name, value := range map[string]types.Object{
		"oidc":          resourceModel.OIDC,
		"control_plane": resourceModel.ControlPlane,
	} {
		if !value.IsNull() {
			t.Errorf("%s = %v after a read of an unconfigured cluster, want null", name, value)
		}
	}

	// Same server response through the data source model, which is what the
	// effective values are for.
	var dataSourceModel kubernetesModel

	if diags := dataSourceModel.flatten(app); diags.HasError() {
		t.Fatalf("flatten diagnostics: %v", diags)
	}

	mode, _ := dataSourceModel.OIDC.Attributes()["mode"].(types.String)
	if mode.ValueString() != "None" {
		t.Errorf("data source oidc.mode = %q, want the platform's None", mode.ValueString())
	}
}

// A configured field still refreshes, so drift against it stays visible; its
// unconfigured siblings stay null rather than being adopted from the server.
func TestKubernetesResourceFlatten_RefreshesConfiguredFieldsOnly(t *testing.T) {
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
	if !users.IsNull() {
		t.Errorf("oidc.users = %v, want null — the configuration never named it", users)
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

// A null or unknown storage_class leaves the key out, so a create that does not
// name it gets the platform's own class. A provider default would instead
// rewrite the class of a cluster created on another one, whose
// PersistentVolumeClaims can never follow it.
func TestKubernetesExpand_StorageClassOmittedWhenUnset(t *testing.T) {
	t.Parallel()

	model := fullKubernetesModel()

	for name, unset := range map[string]types.String{"null": types.StringNull(), "unknown": types.StringUnknown()} {
		model.StorageClass = unset

		got, diags := model.expand(context.Background())
		if diags.HasError() {
			t.Fatalf("%s: expand diagnostics: %v", name, diags)
		}

		if _, ok := got.Spec[specStorageClass]; ok {
			t.Errorf("%s: storageClass present for an unset attribute, want omitted", name)
		}
	}

	model.StorageClass = types.StringValue("local")

	got, diags := model.expand(context.Background())
	if diags.HasError() {
		t.Fatalf("expand diagnostics: %v", diags)
	}

	if got.Spec[specStorageClass] != "local" {
		t.Errorf("storageClass = %v, want local", got.Spec[specStorageClass])
	}
}

func TestKubernetesExpandFlatten_RoundTripsEveryBlock(t *testing.T) {
	t.Parallel()

	want := fullKubernetesModel()

	app, diags := want.expand(context.Background())
	if diags.HasError() {
		t.Fatalf("expand diagnostics: %v", diags)
	}

	var got kubernetesModel

	if diags := got.flatten(app); diags.HasError() {
		t.Fatalf("flatten diagnostics: %v", diags)
	}

	blocks := map[string][2]attr.Value{
		"oidc":          {want.OIDC, got.OIDC},
		"control_plane": {want.ControlPlane, got.ControlPlane},
		"network":       {want.Network, got.Network},
		"etcd":          {want.Etcd, got.Etcd},
	}

	for name, pair := range blocks {
		if !pair[0].Equal(pair[1]) {
			t.Errorf("%s did not survive expand→flatten:\n sent %v\n back %v", name, pair[0], pair[1])
		}
	}

	if got.StorageClass != want.StorageClass || got.Version != want.Version || got.Host != want.Host {
		t.Errorf("scalars did not survive: storage_class=%v version=%v host=%v",
			got.StorageClass, got.Version, got.Host)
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

func TestKubernetesExpand_Network(t *testing.T) {
	t.Parallel()

	model := fullKubernetesModel()

	got, diags := model.expand(context.Background())
	if diags.HasError() {
		t.Fatalf("expand diagnostics: %v", diags)
	}

	if name := nestedSpec(t, got.Spec, attrNetwork)[attrName]; name != "vpc-a" {
		t.Errorf("network.name = %v, want vpc-a", name)
	}

	for name, unset := range map[string]types.Object{
		"null block":    types.ObjectNull(k8sNetworkObjectType()),
		"unknown block": types.ObjectUnknown(k8sNetworkObjectType()),
	} {
		model.Network = unset

		got, diags := model.expand(context.Background())
		if diags.HasError() {
			t.Fatalf("%s: expand diagnostics: %v", name, diags)
		}

		if _, ok := got.Spec[attrNetwork]; ok {
			t.Errorf("%s: network key present, want omitted", name)
		}
	}
}

// The platform defaults network to an empty object, which is what a cluster on
// the default network reads back. It must flatten to null like an absent block:
// an empty object in state would be carried into every in-place update and
// written as `name: ""`.
func TestKubernetesFlatten_Network(t *testing.T) {
	t.Parallel()

	for name, raw := range map[string]any{
		"absent":     nil,
		"empty":      map[string]any{},
		"empty name": map[string]any{attrName: ""},
	} {
		got, diags := flattenK8sNetwork(raw)
		if diags.HasError() {
			t.Fatalf("%s: flatten diagnostics: %v", name, diags)
		}

		if !got.IsNull() {
			t.Errorf("%s: network = %v, want null", name, got)
		}
	}

	got, diags := flattenK8sNetwork(map[string]any{attrName: "vpc-a"})
	if diags.HasError() {
		t.Fatalf("flatten diagnostics: %v", diags)
	}

	name, _ := got.Attributes()[attrName].(types.String)
	if name.ValueString() != "vpc-a" {
		t.Errorf("network.name = %v, want vpc-a", name)
	}
}

// network is not trimmed to the configured shape: state keeps the VPC the
// server reports, which an update that leaves the block unset writes back.
func TestKubernetesResourceFlatten_KeepsUnconfiguredNetwork(t *testing.T) {
	t.Parallel()

	resourceModel := kubernetesResourceModel{kubernetesModel: kubernetesModel{
		Network: types.ObjectNull(k8sNetworkObjectType()),
	}}

	app := &client.Application{
		Name:      "cluster",
		Namespace: "tenant-root",
		Spec:      map[string]any{attrNetwork: map[string]any{attrName: "vpc-a"}},
	}

	if diags := resourceModel.flatten(app); diags.HasError() {
		t.Fatalf("flatten diagnostics: %v", diags)
	}

	name, _ := resourceModel.Network.Attributes()[attrName].(types.String)
	if name.ValueString() != "vpc-a" {
		t.Errorf("network = %v, want the server's vpc-a", resourceModel.Network)
	}
}

func TestKubernetesExpand_Etcd(t *testing.T) {
	t.Parallel()

	model := fullKubernetesModel()

	got, diags := model.expand(context.Background())
	if diags.HasError() {
		t.Fatalf("expand diagnostics: %v", diags)
	}

	if replicas := nestedSpec(t, got.Spec, attrEtcd)[attrReplicas]; replicas != int64(1) {
		t.Errorf("etcd.replicas = %#v, want 1", replicas)
	}

	unset := map[string]types.Object{
		"null block":       types.ObjectNull(k8sEtcdObjectType()),
		"unknown block":    types.ObjectUnknown(k8sEtcdObjectType()),
		"null replicas":    types.ObjectValueMust(k8sEtcdObjectType(), map[string]attr.Value{attrReplicas: types.Int64Null()}),
		"unknown replicas": types.ObjectValueMust(k8sEtcdObjectType(), map[string]attr.Value{attrReplicas: types.Int64Unknown()}),
	}

	for name, etcd := range unset {
		model.Etcd = etcd

		got, diags := model.expand(context.Background())
		if diags.HasError() {
			t.Fatalf("%s: expand diagnostics: %v", name, diags)
		}

		if _, ok := got.Spec[attrEtcd]; ok {
			t.Errorf("%s: etcd key present, want omitted", name)
		}
	}
}

// etcd.replicas has a schema default the server returns on every read; the
// resource keeps it in state instead of trimming it like the oidc block.
func TestKubernetesFlatten_EtcdReadsBackServerDefault(t *testing.T) {
	t.Parallel()

	app := &client.Application{
		Name:      "cluster",
		Namespace: "tenant-root",
		Spec:      map[string]any{attrEtcd: map[string]any{attrReplicas: float64(3)}},
	}

	resourceModel := kubernetesResourceModel{kubernetesModel: kubernetesModel{
		Etcd: types.ObjectUnknown(k8sEtcdObjectType()),
	}}

	if diags := resourceModel.flatten(app); diags.HasError() {
		t.Fatalf("flatten diagnostics: %v", diags)
	}

	replicas, _ := resourceModel.Etcd.Attributes()[attrReplicas].(types.Int64)
	if replicas.ValueInt64() != 3 {
		t.Errorf("etcd = %v, want the server's 3 replicas", resourceModel.Etcd)
	}

	null, diags := flattenK8sEtcd(nil)
	if diags.HasError() {
		t.Fatalf("flatten diagnostics: %v", diags)
	}

	if !null.IsNull() {
		t.Errorf("etcd = %v for an absent key, want null", null)
	}

	empty, diags := flattenK8sEtcd(map[string]any{})
	if diags.HasError() {
		t.Fatalf("flatten diagnostics: %v", diags)
	}

	if replicas, _ := empty.Attributes()[attrReplicas].(types.Int64); !replicas.IsNull() {
		t.Errorf("etcd.replicas = %v for a block without the key, want null", replicas)
	}
}
