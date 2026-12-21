package provider

import (
	"context"
	"maps"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/cozystack/cozystack/api/apps/v1alpha1/kubernetesnodes"
	"github.com/cozystack/terraform-provider-cozystack/internal/client"
	"github.com/hashicorp/terraform-plugin-framework-jsontypes/jsontypes"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/path"
	rschema "github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/defaults"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-framework/types/basetypes"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
)

func fullKubernetesNodesModel() kubernetesNodesModel {
	gpu := types.ObjectValueMust(vmGpuObjectType(), map[string]attr.Value{
		attrName: types.StringValue("nvidia.com/AD102GL_L40S"),
	})

	return kubernetesNodesModel{
		Name:         types.StringValue("demo-md1"),
		Namespace:    types.StringValue("tenant-root"),
		Cluster:      types.StringValue("demo"),
		StorageClass: types.StringValue("replicated"),
		MinReplicas:  types.Int64Value(1),
		MaxReplicas:  types.Int64Value(5),
		InstanceType: types.StringValue("u1.medium"),
		DiskSize:     types.StringValue("20Gi"),
		Roles:        types.ListValueMust(types.StringType, []attr.Value{types.StringValue("ingress-nginx")}),
		Resources: types.ObjectValueMust(resourcesObjectType(), map[string]attr.Value{
			attrCPU:    types.StringValue("4"),
			attrMemory: types.StringValue("8Gi"),
		}),
		Gpus:                 types.ListValueMust(types.ObjectType{AttrTypes: vmGpuObjectType()}, []attr.Value{gpu}),
		Kubelet:              fullKubernetesNodesKubelet(),
		MaxUnhealthy:         types.StringValue("50%"),
		NodeStartupTimeout:   types.StringValue("10m"),
		MaxNodeProvisionTime: types.StringValue("45m"),
		ReadyUnknownTimeout:  types.StringValue("2m"),
		ReadyFalseTimeout:    types.StringValue("15m"),
		LogSerialConsole:     types.BoolValue(true),
		PodCPULimit:          types.StringValue("4"),
		PodCPURequest:        types.StringValue("1500m"),
		MaxUnavailable:       types.Int64Value(1),
		Network:              types.ObjectValueMust(k8sNodesNetworkObjectType(), map[string]attr.Value{attrName: types.StringValue("demo-vpc")}),
		RouteTable:           types.StringValue("workers"),
		KernelModules:        types.ListValueMust(types.ObjectType{AttrTypes: k8sNodesKernelModuleObjectType()}, []attr.Value{nvidiaKernelModule()}),
		// The chart refuses both sources at once; the coverage guard only needs
		// every key emitted.
		OSImage: k8sNodesOSImage(
			k8sNodesOSImageSource(k8sNodesBuiltinObjectType(), map[string]string{"schematic_id": "ce4c9805", "version": "v1.13.12"}),
			k8sNodesOSImageSource(k8sNodesFactoryObjectType(), map[string]string{
				"image_factory_url": "https://factory.example.com", "schematic_id": "ce4c9805", "version": "v1.13.12",
			}),
		),
		Version: types.StringValue("v1.35"),
		Talos: k8sNodesTalos(map[string]attr.Value{
			"version":              types.StringValue("v1.13.6"),
			"schematic_id":         types.StringValue("ce4c9805"),
			"image_factory_url":    types.StringValue("https://factory.example.com"),
			"installer_repository": types.StringValue("registry.example.com/installer"),
			"image_factory_ca":     types.StringValue(testFactoryCA),
			"sysctls": types.MapValueMust(types.StringType, map[string]attr.Value{
				"user.max_user_namespaces": types.StringValue("11255"),
			}),
			"registry_mirrors": jsontypes.NewNormalizedValue(`{"ghcr.io": {"endpoints": ["https://mirror.example.com"]}}`),
		}),
	}
}

const testFactoryCA = "-----BEGIN CERTIFICATE-----\nMIIB\n-----END CERTIFICATE-----\n"

// k8sNodesTalos builds a talos block from the given fields, leaving the rest
// null.
func k8sNodesTalos(fields map[string]attr.Value) types.Object {
	values := map[string]attr.Value{
		attrVersion: types.StringNull(), "schematic_id": types.StringNull(), "image_factory_url": types.StringNull(),
		"installer_repository": types.StringNull(), "image_factory_ca": types.StringNull(),
		"sysctls": types.MapNull(types.StringType), "registry_mirrors": jsontypes.NewNormalizedNull(),
	}
	maps.Copy(values, fields)

	return types.ObjectValueMust(k8sNodesTalosObjectType(), values)
}

func fullKubernetesNodesKubelet() types.Object {
	return types.ObjectValueMust(k8sNodesKubeletObjectType(), map[string]attr.Value{
		"eviction_hard_memory":   types.StringValue("7%"),
		"eviction_soft_memory":   types.StringValue("10%"),
		"kube_reserved_cpu":      types.StringValue("100m"),
		"kube_reserved_memory":   types.StringValue("512Mi"),
		"system_reserved_cpu":    types.StringValue("100m"),
		"system_reserved_memory": types.StringValue("512Mi"),
	})
}

// TestKubernetesNodesExpandKeysMatchConfigSpec recursively checks the modelled
// blocks; list elements have their own guards. The listed omissions are pinned
// API fields that the provider does not model yet.
func TestKubernetesNodesExpandKeysMatchConfigSpec(t *testing.T) {
	t.Parallel()

	model := fullKubernetesNodesModel()

	got, diags := model.expand(context.Background())
	if diags.HasError() {
		t.Fatalf("expand diagnostics: %v", diags)
	}

	assertManagedKeys(t, got.Spec, client.KubernetesNodesResource())
	assertSpecCoverage(t, got.Spec, kubernetesnodes.ConfigSpec{},
		"substrate", "proxmox")
}

func k8sNodesOSImage(builtin, factory types.Object) types.Object {
	return types.ObjectValueMust(k8sNodesOSImageObjectType(), map[string]attr.Value{"builtin": builtin, "factory": factory})
}

// k8sNodesOSImageSource builds one osImage branch, leaving the fields absent
// from values null.
func k8sNodesOSImageSource(objectType map[string]attr.Type, values map[string]string) types.Object {
	fields := make(map[string]attr.Value, len(objectType))
	for name := range objectType {
		fields[name] = types.StringNull()
		if value, ok := values[name]; ok {
			fields[name] = types.StringValue(value)
		}
	}

	return types.ObjectValueMust(objectType, fields)
}

// The chart tells a present empty osImage source from an absent one, so an
// empty builtin has to be written and read back as present.
func TestKubernetesNodes_EmptyBuiltinOSImageIsARequest(t *testing.T) {
	t.Parallel()

	model := fullKubernetesNodesModel()
	model.OSImage = k8sNodesOSImage(k8sNodesOSImageSource(k8sNodesBuiltinObjectType(), nil),
		types.ObjectNull(k8sNodesFactoryObjectType()))

	got, diags := model.expand(context.Background())
	if diags.HasError() {
		t.Fatalf("expand diagnostics: %v", diags)
	}

	want := map[string]any{"builtin": map[string]any{}}
	if !reflect.DeepEqual(got.Spec["osImage"], want) {
		t.Errorf("osImage = %#v, want %#v", got.Spec["osImage"], want)
	}

	var read kubernetesNodesModel

	if diags := read.flatten(got); diags.HasError() {
		t.Fatalf("flatten diagnostics: %v", diags)
	}

	if !read.OSImage.Equal(model.OSImage) {
		t.Errorf("os_image = %v after a round trip, want %v", read.OSImage, model.OSImage)
	}
}

// The server reads back an unset osImage as the empty object the chart
// defaults it to, and an os_image block configured with neither source sends
// exactly that, so the two must not be confused in either direction.
func TestKubernetesNodes_OSImageWithoutASource(t *testing.T) {
	t.Parallel()

	model := fullKubernetesNodesModel()
	model.OSImage = types.ObjectNull(k8sNodesOSImageObjectType())

	unset, diags := model.expand(context.Background())
	if diags.HasError() {
		t.Fatalf("expand diagnostics: %v", diags)
	}

	if value, ok := unset.Spec["osImage"]; ok {
		t.Errorf("osImage = %#v for a null attribute, want the key omitted", value)
	}

	var read kubernetesNodesModel

	if diags := read.flatten(serverResolvedApplication()); diags.HasError() {
		t.Fatalf("flatten diagnostics: %v", diags)
	}

	if !read.OSImage.IsNull() {
		t.Errorf("os_image = %v for the chart's empty default, want null", read.OSImage)
	}

	empty := k8sNodesOSImage(types.ObjectNull(k8sNodesBuiltinObjectType()), types.ObjectNull(k8sNodesFactoryObjectType()))

	planned := kubernetesNodesResourceModel{kubernetesNodesModel: unsetKubernetesNodesModel()}
	planned.ID = types.StringValue("tenant-root/demo-md1")
	planned.OSImage = empty

	if diags := planned.flatten(serverResolvedApplication()); diags.HasError() {
		t.Fatalf("flatten diagnostics: %v", diags)
	}

	if !planned.OSImage.Equal(empty) {
		t.Errorf("os_image = %v for a configured block without a source, want it kept", planned.OSImage)
	}

	// A source the server stores is real state, even when the configuration
	// holds an os_image without one.
	stored := serverResolvedApplication()
	stored.Spec["osImage"] = map[string]any{"builtin": map[string]any{}}

	drifted := kubernetesNodesResourceModel{kubernetesNodesModel: unsetKubernetesNodesModel()}
	drifted.ID = types.StringValue("tenant-root/demo-md1")
	drifted.OSImage = empty

	if diags := drifted.flatten(stored); diags.HasError() {
		t.Fatalf("flatten diagnostics: %v", diags)
	}

	if builtin, ok := drifted.OSImage.Attributes()["builtin"]; !ok || builtin.IsNull() {
		t.Errorf("os_image = %v for a stored builtin source, want the source reported", drifted.OSImage)
	}

	configured := kubernetesNodesResourceModel{kubernetesNodesModel: unsetKubernetesNodesModel()}
	configured.ID = types.StringValue("tenant-root/demo-md1")
	configured.OSImage = k8sNodesOSImage(k8sNodesOSImageSource(k8sNodesBuiltinObjectType(), nil),
		types.ObjectNull(k8sNodesFactoryObjectType()))

	if diags := configured.flatten(serverResolvedApplication()); diags.HasError() {
		t.Fatalf("flatten diagnostics: %v", diags)
	}

	if !configured.OSImage.IsNull() {
		t.Errorf("os_image = %v for a configured source the server does not store, want null", configured.OSImage)
	}
}

func TestKubernetesNodesOSImageSourcesExcludeEachOther(t *testing.T) {
	t.Parallel()

	ctx := context.Background()

	osImage, ok := kubernetesNodesSchema().Attributes["os_image"].(rschema.SingleNestedAttribute)
	if !ok {
		t.Fatalf("os_image is not a single nested attribute")
	}

	builtin, ok := osImage.Attributes["builtin"].(rschema.SingleNestedAttribute)
	if !ok {
		t.Fatalf("os_image.builtin is not a single nested attribute")
	}

	source := k8sNodesOSImageSource(k8sNodesBuiltinObjectType(), nil)

	for name, factory := range map[string]types.Object{
		"builtin alone":       types.ObjectNull(k8sNodesFactoryObjectType()),
		"builtin and factory": k8sNodesOSImageSource(k8sNodesFactoryObjectType(), nil),
	} {
		model := fullKubernetesNodesModel()
		model.OSImage = k8sNodesOSImage(source, factory)

		failed := false

		for _, check := range builtin.Validators {
			response := &validator.ObjectResponse{}
			check.ValidateObject(ctx, validator.ObjectRequest{
				Path:           path.Root("os_image").AtName("builtin"),
				PathExpression: path.MatchRoot("os_image").AtName("builtin"),
				ConfigValue:    source,
				Config:         kubernetesNodesConfig(ctx, t, model),
			}, response)

			failed = failed || response.Diagnostics.HasError()
		}

		if wantError := !factory.IsNull(); failed != wantError {
			t.Errorf("%s rejected = %v, want %v", name, failed, wantError)
		}
	}
}

func nvidiaKernelModule() attr.Value {
	return types.ObjectValueMust(k8sNodesKernelModuleObjectType(), map[string]attr.Value{
		attrName:     types.StringValue("nvidia"),
		"parameters": types.ListValueMust(types.StringType, []attr.Value{types.StringValue("NVreg_NvLinkDisable=1")}),
	})
}

func TestKubernetesNodesExpandKernelModuleKeysMatchKernelModuleSpec(t *testing.T) {
	t.Parallel()

	model := fullKubernetesNodesModel()

	got, diags := model.expand(context.Background())
	if diags.HasError() {
		t.Fatalf("expand diagnostics: %v", diags)
	}

	modules, _ := got.Spec["kernelModules"].([]any)
	if len(modules) != 1 {
		t.Fatalf("kernelModules has %d entries, want 1", len(modules))
	}

	module, ok := modules[0].(map[string]any)
	if !ok {
		t.Fatalf("kernelModules[0] = %#v, want a submap", modules[0])
	}

	assertSpecCoverage(t, module, kubernetesnodes.KernelModule{})
}

// An absent kernelModules lets the chart pick the NVIDIA set for a pool whose
// gpus names an nvidia.com/ resource, while an empty list lists none even
// there, so the two must stay apart in both directions.
func TestKubernetesNodes_KernelModulesKeepNullAndEmptyApart(t *testing.T) {
	t.Parallel()

	elementType := types.ObjectType{AttrTypes: k8sNodesKernelModuleObjectType()}

	model := fullKubernetesNodesModel()
	model.KernelModules = types.ListNull(elementType)

	unset, diags := model.expand(context.Background())
	if diags.HasError() {
		t.Fatalf("expand diagnostics: %v", diags)
	}

	if value, ok := unset.Spec["kernelModules"]; ok {
		t.Errorf("kernelModules = %#v for a null attribute, want the key omitted", value)
	}

	model.KernelModules = types.ListValueMust(elementType, []attr.Value{})

	optedOut, diags := model.expand(context.Background())
	if diags.HasError() {
		t.Fatalf("expand diagnostics: %v", diags)
	}

	if modules, ok := optedOut.Spec["kernelModules"].([]any); !ok || len(modules) != 0 {
		t.Errorf("kernelModules = %#v for an empty list, want an empty list written", optedOut.Spec["kernelModules"])
	}

	var absent, empty kubernetesNodesModel

	if diags := absent.flatten(serverResolvedApplication()); diags.HasError() {
		t.Fatalf("flatten diagnostics: %v", diags)
	}

	app := serverResolvedApplication()
	app.Spec["kernelModules"] = []any{}

	if diags := empty.flatten(app); diags.HasError() {
		t.Fatalf("flatten diagnostics: %v", diags)
	}

	if !absent.KernelModules.IsNull() {
		t.Errorf("kernel_modules = %v for an absent key, want null", absent.KernelModules)
	}

	if empty.KernelModules.IsNull() || len(empty.KernelModules.Elements()) != 0 {
		t.Errorf("kernel_modules = %v for a stored empty list, want an empty list", empty.KernelModules)
	}
}

// A null parameter would reach the spec as an empty string, which the chart
// refuses, so the plan rejects it.
func TestKubernetesNodesKernelModuleParametersRejectNullElements(t *testing.T) {
	t.Parallel()

	modules, ok := kubernetesNodesSchema().Attributes["kernel_modules"].(rschema.ListNestedAttribute)
	if !ok {
		t.Fatalf("kernel_modules is not a list nested attribute")
	}

	parameters, ok := modules.NestedObject.Attributes["parameters"].(rschema.ListAttribute)
	if !ok {
		t.Fatalf("kernel_modules.parameters is not a list attribute")
	}

	for element, wantError := range map[attr.Value]bool{types.StringValue("NVreg_NvLinkDisable=1"): false, types.StringNull(): true} {
		failed := false

		for _, check := range parameters.Validators {
			response := &validator.ListResponse{}
			check.ValidateList(context.Background(), validator.ListRequest{
				Path:        path.Root("kernel_modules").AtListIndex(0).AtName("parameters"),
				ConfigValue: types.ListValueMust(types.StringType, []attr.Value{element}),
			}, response)

			failed = failed || response.Diagnostics.HasError()
		}

		if failed != wantError {
			t.Errorf("parameters [%v] rejected = %v, want %v", element, failed, wantError)
		}
	}
}

// A module without parameters must not grow a parameters key, and an empty
// list must stay one, or the read-back would not match the plan.
func TestKubernetesNodes_KernelModuleParametersKeepNullAndEmptyApart(t *testing.T) {
	t.Parallel()

	model := fullKubernetesNodesModel()
	model.KernelModules = types.ListValueMust(types.ObjectType{AttrTypes: k8sNodesKernelModuleObjectType()}, []attr.Value{
		types.ObjectValueMust(k8sNodesKernelModuleObjectType(), map[string]attr.Value{
			attrName: types.StringValue("nvidia_uvm"), "parameters": types.ListNull(types.StringType),
		}),
		types.ObjectValueMust(k8sNodesKernelModuleObjectType(), map[string]attr.Value{
			attrName: types.StringValue("nvidia_drm"), "parameters": types.ListValueMust(types.StringType, []attr.Value{}),
		}),
	})

	got, diags := model.expand(context.Background())
	if diags.HasError() {
		t.Fatalf("expand diagnostics: %v", diags)
	}

	want := []any{map[string]any{attrName: "nvidia_uvm"}, map[string]any{attrName: "nvidia_drm", "parameters": []any{}}}
	if !reflect.DeepEqual(got.Spec["kernelModules"], want) {
		t.Errorf("kernelModules = %#v, want %#v", got.Spec["kernelModules"], want)
	}

	var read kubernetesNodesModel

	if diags := read.flatten(got); diags.HasError() {
		t.Fatalf("flatten diagnostics: %v", diags)
	}

	if !read.KernelModules.Equal(model.KernelModules) {
		t.Errorf("kernel_modules = %v after a round trip, want %v", read.KernelModules, model.KernelModules)
	}
}

// GPU slice elements need an explicit guard because ConfigSpec treats slices as leaves.
func TestKubernetesNodesExpandGPUKeysMatchGPUSpec(t *testing.T) {
	t.Parallel()

	model := fullKubernetesNodesModel()

	got, diags := model.expand(context.Background())
	if diags.HasError() {
		t.Fatalf("expand diagnostics: %v", diags)
	}

	gpus, _ := got.Spec["gpus"].([]any)
	if len(gpus) != 1 {
		t.Fatalf("gpus has %d entries, want 1", len(gpus))
	}

	gpu, ok := gpus[0].(map[string]any)
	if !ok {
		t.Fatalf("gpus[0] = %#v, want a submap", gpus[0])
	}

	assertSpecCoverage(t, gpu, kubernetesnodes.GPU{})
}

func TestKubernetesNodesExpand_NestedBlocks(t *testing.T) {
	t.Parallel()

	model := fullKubernetesNodesModel()

	got, diags := model.expand(context.Background())
	if diags.HasError() {
		t.Fatalf("expand diagnostics: %v", diags)
	}

	talos, _ := got.Spec["talos"].(map[string]any)
	if talos["schematicID"] != "ce4c9805" || talos["installerRepository"] != "registry.example.com/installer" {
		t.Errorf("talos = %v, want the configured schematic and installer repository", talos)
	}

	wantTalos := map[string]any{
		"imageFactoryCA": testFactoryCA,
		"sysctls":        map[string]any{"user.max_user_namespaces": "11255"},
		"registryMirrors": map[string]any{
			"ghcr.io": map[string]any{"endpoints": []any{"https://mirror.example.com"}},
		},
	}
	for key, value := range wantTalos {
		if !reflect.DeepEqual(talos[key], value) {
			t.Errorf("talos.%s = %#v, want %#v", key, talos[key], value)
		}
	}

	kubelet, _ := got.Spec["kubelet"].(map[string]any)
	if kubelet["kubeReservedCpu"] != "100m" || kubelet["evictionHardMemory"] != "7%" {
		t.Errorf("kubelet = %v, want the configured reservations", kubelet)
	}

	gpus, _ := got.Spec["gpus"].([]any)
	if len(gpus) != 1 {
		t.Fatalf("gpus has %d entries, want 1", len(gpus))
	}

	entry, _ := gpus[0].(map[string]any)
	if entry[attrName] != "nvidia.com/AD102GL_L40S" {
		t.Errorf("gpus[0].name = %v, want nvidia.com/AD102GL_L40S", entry[attrName])
	}
}

func TestKubernetesNodesExpand_PoolFieldValues(t *testing.T) {
	t.Parallel()

	model := fullKubernetesNodesModel()

	got, diags := model.expand(context.Background())
	if diags.HasError() {
		t.Fatalf("expand diagnostics: %v", diags)
	}

	want := map[string]any{
		"nodeStartupTimeout": "10m", "maxNodeProvisionTime": "45m", "readyUnknownTimeout": "2m",
		"readyFalseTimeout": "15m", "logSerialConsole": true, "podCpuLimit": "4", "podCpuRequest": "1500m",
		"maxUnavailable": int64(1), "network": map[string]any{attrName: "demo-vpc"}, "routeTable": "workers",
		"kernelModules": []any{map[string]any{attrName: "nvidia", "parameters": []any{"NVreg_NvLinkDisable=1"}}},
		"osImage": map[string]any{
			"builtin": map[string]any{"schematicID": "ce4c9805", "version": "v1.13.12"},
			"factory": map[string]any{
				"imageFactoryURL": "https://factory.example.com", "schematicID": "ce4c9805", "version": "v1.13.12",
			},
		},
	}

	for key, value := range want {
		if !reflect.DeepEqual(got.Spec[key], value) {
			t.Errorf("%s = %#v, want %#v", key, got.Spec[key], value)
		}
	}
}

func TestKubernetesNodesExpand_WritesZeroValues(t *testing.T) {
	t.Parallel()

	model := fullKubernetesNodesModel()
	model.LogSerialConsole = types.BoolValue(false)
	model.MaxUnavailable = types.Int64Value(0)
	model.RouteTable = types.StringValue("")

	got, diags := model.expand(context.Background())
	if diags.HasError() {
		t.Fatalf("expand diagnostics: %v", diags)
	}

	want := map[string]any{"logSerialConsole": false, "maxUnavailable": int64(0), "routeTable": ""}

	for key, value := range want {
		if !reflect.DeepEqual(got.Spec[key], value) {
			t.Errorf("%s = %#v, want %#v", key, got.Spec[key], value)
		}
	}
}

// An unset Talos or kubelet block must leave its keys out entirely: the chart's
// own image factory, schematic, and Talos release move with the Cozystack
// release, and the kubelet reservations are computed from the worker's size, so
// writing a provider-side value would pin the pool to whatever it happened to be
// when the config was written.
func TestKubernetesNodesExpand_UnsetChartBlocksStayEmpty(t *testing.T) {
	t.Parallel()

	model := fullKubernetesNodesModel()
	model.Talos = types.ObjectNull(k8sNodesTalosObjectType())
	model.Kubelet = types.ObjectUnknown(k8sNodesKubeletObjectType())

	got, diags := model.expand(context.Background())
	if diags.HasError() {
		t.Fatalf("expand diagnostics: %v", diags)
	}

	for _, key := range []string{"talos", "kubelet"} {
		block, ok := got.Spec[key].(map[string]any)
		if !ok {
			t.Fatalf("%s = %#v, want an empty submap", key, got.Spec[key])
		}

		if len(block) != 0 {
			t.Errorf("%s = %v, want no keys written", key, block)
		}
	}
}

func TestKubernetesNodesExpand_UnsetListsOmitTheirKeys(t *testing.T) {
	t.Parallel()

	model := fullKubernetesNodesModel()
	model.Roles = types.ListNull(types.StringType)
	model.Gpus = types.ListUnknown(types.ObjectType{AttrTypes: vmGpuObjectType()})

	got, diags := model.expand(context.Background())
	if diags.HasError() {
		t.Fatalf("expand diagnostics: %v", diags)
	}

	for _, key := range []string{"roles", "gpus"} {
		if _, ok := got.Spec[key]; ok {
			t.Errorf("%s present for an unset attribute, want the key omitted", key)
		}
	}
}

func TestKubernetesNodesExpand_UnsetChartDefaultsOmitTheirKeys(t *testing.T) {
	t.Parallel()

	model := fullKubernetesNodesModel()
	model.NodeStartupTimeout = types.StringUnknown()
	model.MaxNodeProvisionTime = types.StringUnknown()
	model.ReadyUnknownTimeout = types.StringUnknown()
	model.ReadyFalseTimeout = types.StringUnknown()
	model.LogSerialConsole = types.BoolUnknown()
	model.RouteTable = types.StringUnknown()

	got, diags := model.expand(context.Background())
	if diags.HasError() {
		t.Fatalf("expand diagnostics: %v", diags)
	}

	for _, key := range []string{
		"nodeStartupTimeout", "maxNodeProvisionTime", "readyUnknownTimeout", "readyFalseTimeout", "logSerialConsole",
		"routeTable",
	} {
		if value, ok := got.Spec[key]; ok {
			t.Errorf("%s = %v for an unset attribute, want the key omitted", key, value)
		}
	}
}

func TestKubernetesNodesChartDefaultedAttributesHaveNoProviderDefault(t *testing.T) {
	t.Parallel()

	attributes := kubernetesNodesSchema().Attributes

	for _, name := range []string{
		"node_startup_timeout", "max_node_provision_time", "ready_unknown_timeout", "ready_false_timeout",
		"log_serial_console", "route_table",
	} {
		attribute, ok := attributes[name]
		if !ok {
			t.Errorf("%s: no such attribute", name)

			continue
		}

		if !attribute.IsOptional() || !attribute.IsComputed() {
			t.Errorf("%s: optional=%v computed=%v, want both", name, attribute.IsOptional(), attribute.IsComputed())
		}

		text, isText := attribute.(interface{ StringDefaultValue() defaults.String })
		flag, isFlag := attribute.(interface{ BoolDefaultValue() defaults.Bool })

		if (isText && text.StringDefaultValue() != nil) || (isFlag && flag.BoolDefaultValue() != nil) {
			t.Errorf("%s carries a provider-side default, want the chart's", name)
		}
	}
}

func TestKubernetesNodes_UnsetOptionalFieldsStayAbsent(t *testing.T) {
	t.Parallel()

	model := unsetKubernetesNodesModel()

	got, diags := model.expand(context.Background())
	if diags.HasError() {
		t.Fatalf("expand diagnostics: %v", diags)
	}

	for _, key := range []string{"podCpuLimit", "podCpuRequest", "maxUnavailable", "network"} {
		if value, ok := got.Spec[key]; ok {
			t.Errorf("%s = %v for an unset attribute, want the key omitted", key, value)
		}
	}

	var read kubernetesNodesModel

	if diags := read.flatten(serverResolvedApplication()); diags.HasError() {
		t.Fatalf("flatten diagnostics: %v", diags)
	}

	if !read.PodCPULimit.IsNull() || !read.PodCPURequest.IsNull() {
		t.Errorf("pod_cpu_limit/pod_cpu_request = %v/%v for absent keys, want null", read.PodCPULimit, read.PodCPURequest)
	}

	if !read.MaxUnavailable.IsNull() {
		t.Errorf("max_unavailable = %v for an absent key, want null", read.MaxUnavailable)
	}

	if !read.Network.IsNull() {
		t.Errorf("network = %v for an empty block, want null", read.Network)
	}
}

func TestKubernetesNodesMaxUnavailableValidatorFollowsTheAPIRange(t *testing.T) {
	t.Parallel()

	attribute, ok := kubernetesNodesSchema().Attributes["max_unavailable"].(rschema.Int64Attribute)
	if !ok {
		t.Fatalf("max_unavailable is not an int64 attribute")
	}

	for value, wantError := range map[int64]bool{-1: true, 0: false, 1: false, 2147483647: false, 2147483648: true} {
		failed := false

		for _, check := range attribute.Validators {
			response := &validator.Int64Response{}
			check.ValidateInt64(context.Background(), validator.Int64Request{
				Path:        path.Root("max_unavailable"),
				ConfigValue: types.Int64Value(value),
			}, response)

			failed = failed || response.Diagnostics.HasError()
		}

		if failed != wantError {
			t.Errorf("max_unavailable = %d rejected = %v, want %v", value, failed, wantError)
		}
	}
}

func TestKubernetesNodesPodCPUValidatorsFollowTheQuantityPattern(t *testing.T) {
	t.Parallel()

	ctx := context.Background()

	for _, name := range []string{"pod_cpu_limit", "pod_cpu_request"} {
		attribute, ok := kubernetesNodesSchema().Attributes[name].(rschema.StringAttribute)
		if !ok {
			t.Fatalf("%s is not a string attribute", name)
		}

		for value, wantError := range map[string]bool{
			"2": false, "1500m": false, "0": false, "0.5": false, "": true, "2 cores": true, "500mi": true,
		} {
			if got := stringValidatorsReject(ctx, attribute, name, value, tfsdk.Config{}); got != wantError {
				t.Errorf("%s = %q rejected = %v, want %v", name, value, got, wantError)
			}
		}
	}
}

func stringValidatorsReject(
	ctx context.Context,
	attribute rschema.StringAttribute,
	name, value string,
	config tfsdk.Config,
) bool {
	for _, check := range attribute.Validators {
		response := &validator.StringResponse{}
		check.ValidateString(ctx, validator.StringRequest{
			Path:        path.Root(name),
			ConfigValue: types.StringValue(value),
			Config:      config,
		}, response)

		if response.Diagnostics.HasError() {
			return true
		}
	}

	return false
}

func TestKubernetesNodesStartupTimeoutValidatorFollowsTheAPIPattern(t *testing.T) {
	t.Parallel()

	ctx := context.Background()

	attribute, ok := kubernetesNodesSchema().Attributes["node_startup_timeout"].(rschema.StringAttribute)
	if !ok {
		t.Fatalf("node_startup_timeout is not a string attribute")
	}

	for value, wantError := range map[string]bool{
		"20m": false, "1h30m": false, "20m0s": false, "1.5h": false, "0": false,
		"20": true, "": true, "-5m": true, "20 m": true, "1d": true,
	} {
		if got := stringValidatorsReject(ctx, attribute, "node_startup_timeout", value, tfsdk.Config{}); got != wantError {
			t.Errorf("node_startup_timeout = %q rejected = %v, want %v", value, got, wantError)
		}
	}
}

func TestKubernetesNodesRouteTableValidators(t *testing.T) {
	t.Parallel()

	ctx := context.Background()

	attribute, ok := kubernetesNodesSchema().Attributes["route_table"].(rschema.StringAttribute)
	if !ok {
		t.Fatalf("route_table is not a string attribute")
	}

	tests := []struct {
		name       string
		routeTable string
		network    string
		wantError  bool
	}{
		{name: "named table in a VPC", routeTable: "workers.example", network: "demo-vpc"},
		{name: "default table outside a VPC", routeTable: ""},
		{name: "named table outside a VPC", routeTable: "workers", wantError: true},
		{name: "not a DNS subdomain", routeTable: "Workers", network: "demo-vpc", wantError: true},
		{name: "too long", routeTable: strings.Repeat("a", 254), network: "demo-vpc", wantError: true},
		{name: "accepts a", routeTable: "a", network: "demo-vpc"},
		{name: "accepts 0rt", routeTable: "0rt", network: "demo-vpc"},
		{name: "accepts ab", routeTable: "ab", network: "demo-vpc"},
		{name: "accepts rt.a", routeTable: "rt.a", network: "demo-vpc"},
		{name: "accepts rt.ab", routeTable: "rt.ab", network: "demo-vpc"},
		{name: "accepts a.b.c", routeTable: "a.b.c", network: "demo-vpc"},
		{name: "accepts rt.0w1-x", routeTable: "rt.0w1-x", network: "demo-vpc"},
		{name: "accepts rt-01.workers-2", routeTable: "rt-01.workers-2", network: "demo-vpc"},
		{name: "refuses -workers", routeTable: "-workers", network: "demo-vpc", wantError: true},
		{name: "refuses workers-", routeTable: "workers-", network: "demo-vpc", wantError: true},
		{name: "refuses rt.-workers", routeTable: "rt.-workers", network: "demo-vpc", wantError: true},
		{name: "refuses rt_workers", routeTable: "rt_workers", network: "demo-vpc", wantError: true},
		{name: "refuses rt.workers-", routeTable: "rt.workers-", network: "demo-vpc", wantError: true},
		{name: "refuses rt.Workers", routeTable: "rt.Workers", network: "demo-vpc", wantError: true},
		{name: "refuses wOrkers", routeTable: "wOrkers", network: "demo-vpc", wantError: true},
		{name: "refuses rt.wOx", routeTable: "rt.wOx", network: "demo-vpc", wantError: true},
		{name: "refuses rt.w_x", routeTable: "rt.w_x", network: "demo-vpc", wantError: true},
		{name: "refuses rt.a.-b", routeTable: "rt.a.-b", network: "demo-vpc", wantError: true},
		{name: "refuses _rt", routeTable: "_rt", network: "demo-vpc", wantError: true},
		{name: "refuses rT", routeTable: "rT", network: "demo-vpc", wantError: true},
		{name: "refuses rt_", routeTable: "rt_", network: "demo-vpc", wantError: true},
		{name: "refuses rt.wX", routeTable: "rt.wX", network: "demo-vpc", wantError: true},
		{name: "refuses rt.w_", routeTable: "rt.w_", network: "demo-vpc", wantError: true},
		{name: "refuses rt._w", routeTable: "rt._w", network: "demo-vpc", wantError: true},
		{name: "refuses rt.", routeTable: "rt.", network: "demo-vpc", wantError: true},
		{name: "refuses .rt", routeTable: ".rt", network: "demo-vpc", wantError: true},
		{name: "refuses rt.w.", routeTable: "rt.w.", network: "demo-vpc", wantError: true},
		{name: "refuses rt..w", routeTable: "rt..w", network: "demo-vpc", wantError: true},
		{name: "default table in a VPC", routeTable: "", network: "demo-vpc"},
		{name: "longest name", routeTable: strings.Repeat("a", 253), network: "demo-vpc"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			model := fullKubernetesNodesModel()
			model.RouteTable = types.StringValue(tt.routeTable)
			model.Network = types.ObjectNull(k8sNodesNetworkObjectType())

			if tt.network != "" {
				model.Network = types.ObjectValueMust(k8sNodesNetworkObjectType(),
					map[string]attr.Value{attrName: types.StringValue(tt.network)})
			}

			config := kubernetesNodesConfig(ctx, t, model)
			if got := stringValidatorsReject(ctx, attribute, "route_table", tt.routeTable, config); got != tt.wantError {
				t.Errorf("route_table %q with network %q rejected = %v, want %v", tt.routeTable, tt.network, got, tt.wantError)
			}
		})
	}
}

func TestKubernetesNodesNetworkNameValidators(t *testing.T) {
	t.Parallel()

	ctx := context.Background()

	network, ok := kubernetesNodesSchema().Attributes["network"].(rschema.SingleNestedAttribute)
	if !ok {
		t.Fatalf("network is not a single nested attribute")
	}

	attribute, ok := network.Attributes[attrName].(rschema.StringAttribute)
	if !ok {
		t.Fatalf("network.name is not a string attribute")
	}

	for value, wantError := range map[string]bool{
		"demo-vpc": false, "a": false, "Demo": true, "-vpc": true, "": true, strings.Repeat("a", 64): true,
	} {
		if got := stringValidatorsReject(ctx, attribute, "name", value, tfsdk.Config{}); got != wantError {
			t.Errorf("network.name = %q rejected = %v, want %v", value, got, wantError)
		}
	}
}

func kubernetesNodesConfig(ctx context.Context, t *testing.T, model kubernetesNodesModel) tfsdk.Config {
	t.Helper()

	schema := kubernetesNodesSchema()
	state := tfsdk.State{Schema: schema, Raw: tftypes.NewValue(schema.Type().TerraformType(ctx), nil)}

	resourceModel := kubernetesNodesResourceModel{
		kubernetesNodesModel: model,
		WaitForReady:         types.BoolValue(false),
		WaitTimeout:          types.StringValue("10m"),
	}

	if diags := state.Set(ctx, &resourceModel); diags.HasError() {
		t.Fatalf("state.Set: %v", diags)
	}

	return tfsdk.Config{Schema: schema, Raw: state.Raw}
}

// Clearing a chart-defaulted field is a deliberate opt-out, so the empty value
// has to reach the spec rather than collapsing into an omitted key.
func TestKubernetesNodesExpand_KeepsExplicitlyEmptyFields(t *testing.T) {
	t.Parallel()

	model := fullKubernetesNodesModel()
	model.Talos = k8sNodesTalos(map[string]attr.Value{
		"version":              types.StringNull(),
		"schematic_id":         types.StringNull(),
		"image_factory_url":    types.StringValue(""),
		"installer_repository": types.StringNull(),
	})

	got, diags := model.expand(context.Background())
	if diags.HasError() {
		t.Fatalf("expand diagnostics: %v", diags)
	}

	talos, _ := got.Spec["talos"].(map[string]any)

	factoryURL, ok := talos["imageFactoryURL"]
	if !ok {
		t.Fatalf("talos.imageFactoryURL absent for an explicit empty value, want it written")
	}

	if factoryURL != "" {
		t.Errorf("talos.imageFactoryURL = %v, want an empty string", factoryURL)
	}
}

func TestKubernetesNodesFlatten_RoundTrip(t *testing.T) {
	t.Parallel()

	app := &client.Application{
		Name:      "demo-md1",
		Namespace: "tenant-root",
		UID:       "a9f1",
		Spec: map[string]any{
			"cluster": "demo", "storageClass": "replicated", "minReplicas": int64(1),
			"maxReplicas": int64(5), "instanceType": "u1.medium", "diskSize": "20Gi",
			"roles": []any{"ingress-nginx"}, "resources": map[string]any{"cpu": "4", "memory": "8Gi"},
			"gpus":         []any{map[string]any{"name": "nvidia.com/AD102GL_L40S"}},
			"kubelet":      map[string]any{"evictionHardMemory": "7%", "evictionSoftMemory": "10%"},
			"maxUnhealthy": "50%", "nodeStartupTimeout": "10m", "version": "v1.34",
			"maxNodeProvisionTime": "30m", "readyUnknownTimeout": "5m", "readyFalseTimeout": "10m",
			"logSerialConsole": true, "podCpuLimit": "0", "podCpuRequest": "0", "maxUnavailable": int64(0),
			"network": map[string]any{"name": "demo-vpc"}, "routeTable": "workers",
			"kernelModules": []any{map[string]any{"name": "nvidia", "parameters": []any{"NVreg_NvLinkDisable=1"}}},
			"osImage": map[string]any{"factory": map[string]any{
				"imageFactoryURL": "https://factory.example.com", "schematicID": "ce4c9805", "version": "v1.13.12",
			}},
			"talos": map[string]any{
				"version": "v1.13.6", "schematicID": "ce4c9805",
				"imageFactoryURL": "https://factory.talos.dev", "installerRepository": "factory.talos.dev/installer",
				"imageFactoryCA": testFactoryCA, "sysctls": map[string]any{"user.max_user_namespaces": "11255"},
				"registryMirrors": map[string]any{
					"ghcr.io": map[string]any{"endpoints": []any{"https://mirror.example.com"}},
				},
			},
		},
		Status: client.ApplicationStatus{Version: "1.6.1", Ready: true},
	}

	var model kubernetesNodesModel

	if diags := model.flatten(app); diags.HasError() {
		t.Fatalf("flatten diagnostics: %v", diags)
	}

	if model.ID.ValueString() != "tenant-root/demo-md1" {
		t.Errorf("id = %q, want tenant-root/demo-md1", model.ID.ValueString())
	}

	if model.Cluster.ValueString() != "demo" || model.Version.ValueString() != "v1.34" {
		t.Errorf("cluster/version = %q/%q, want demo/v1.34", model.Cluster.ValueString(), model.Version.ValueString())
	}

	if model.MaxReplicas.ValueInt64() != 5 {
		t.Errorf("max_replicas = %d, want 5", model.MaxReplicas.ValueInt64())
	}

	if model.MaxNodeProvisionTime.ValueString() != "30m" || model.ReadyUnknownTimeout.ValueString() != "5m" ||
		model.ReadyFalseTimeout.ValueString() != "10m" {
		t.Errorf("timers = %v/%v/%v, want 30m/5m/10m",
			model.MaxNodeProvisionTime, model.ReadyUnknownTimeout, model.ReadyFalseTimeout)
	}

	if !model.LogSerialConsole.ValueBool() {
		t.Errorf("log_serial_console = %v, want true", model.LogSerialConsole)
	}

	if model.PodCPULimit.ValueString() != "0" || model.PodCPURequest.ValueString() != "0" {
		t.Errorf("pod_cpu_limit/pod_cpu_request = %v/%v, want 0/0", model.PodCPULimit, model.PodCPURequest)
	}

	if model.MaxUnavailable.IsNull() || model.MaxUnavailable.ValueInt64() != 0 {
		t.Errorf("max_unavailable = %v, want 0", model.MaxUnavailable)
	}

	network, _ := model.Network.Attributes()[attrName].(types.String)
	if network.ValueString() != "demo-vpc" || model.RouteTable.ValueString() != "workers" {
		t.Errorf("network/route_table = %v/%v, want demo-vpc/workers", model.Network, model.RouteTable)
	}

	modules := types.ListValueMust(types.ObjectType{AttrTypes: k8sNodesKernelModuleObjectType()}, []attr.Value{nvidiaKernelModule()})
	if !model.KernelModules.Equal(modules) {
		t.Errorf("kernel_modules = %v, want %v", model.KernelModules, modules)
	}

	image := k8sNodesOSImage(types.ObjectNull(k8sNodesBuiltinObjectType()),
		k8sNodesOSImageSource(k8sNodesFactoryObjectType(), map[string]string{
			"image_factory_url": "https://factory.example.com", "schematic_id": "ce4c9805", "version": "v1.13.12",
		}))
	if !model.OSImage.Equal(image) {
		t.Errorf("os_image = %v, want %v", model.OSImage, image)
	}

	var talos k8sNodesTalosData
	if diags := model.Talos.As(context.Background(), &talos, basetypes.ObjectAsOptions{}); diags.HasError() {
		t.Fatalf("talos decode diagnostics: %v", diags)
	}

	sysctls := types.MapValueMust(types.StringType, map[string]attr.Value{"user.max_user_namespaces": types.StringValue("11255")})
	if talos.ImageFactoryCA.ValueString() != testFactoryCA || !talos.Sysctls.Equal(sysctls) ||
		talos.RegistryMirrors.ValueString() != `{"ghcr.io":{"endpoints":["https://mirror.example.com"]}}` {
		t.Errorf("talos ca/sysctls/mirrors = %v/%v/%v, want the stored values",
			talos.ImageFactoryCA, talos.Sysctls, talos.RegistryMirrors)
	}

	if len(model.Roles.Elements()) != 1 || len(model.Gpus.Elements()) != 1 {
		t.Errorf("roles/gpus = %v/%v, want one element each", model.Roles, model.Gpus)
	}
}

// The server materialises the chart's defaults into every read, so a block the
// operator never wrote comes back carrying the fields that have defaults and
// nothing else. The ones it left out must stay null instead of turning into
// empty strings the next plan would report as drift.
func TestKubernetesNodesFlatten_UnwrittenBlockFieldsStayNull(t *testing.T) {
	t.Parallel()

	app := &client.Application{
		Name:      "demo-md1",
		Namespace: "tenant-root",
		Spec: map[string]any{
			"kubelet": map[string]any{"evictionHardMemory": "7%", "evictionSoftMemory": "10%", "kubeReservedMemory": ""},
		},
	}

	var model kubernetesNodesModel

	if diags := model.flatten(app); diags.HasError() {
		t.Fatalf("flatten diagnostics: %v", diags)
	}

	var kubelet k8sNodesKubeletData
	if diags := model.Kubelet.As(context.Background(), &kubelet, basetypes.ObjectAsOptions{}); diags.HasError() {
		t.Fatalf("kubelet decode diagnostics: %v", diags)
	}

	if kubelet.EvictionHardMemory.ValueString() != "7%" {
		t.Errorf("eviction_hard_memory = %v, want 7%%", kubelet.EvictionHardMemory)
	}

	if !kubelet.KubeReservedCPU.IsNull() || !kubelet.SystemReservedMemory.IsNull() {
		t.Errorf("unwritten kubelet reservations = %v/%v, want null",
			kubelet.KubeReservedCPU, kubelet.SystemReservedMemory)
	}

	if kubelet.KubeReservedMemory.IsNull() || kubelet.KubeReservedMemory.ValueString() != "" {
		t.Errorf("kube_reserved_memory = %v, want a stored empty string", kubelet.KubeReservedMemory)
	}

	// Talos is absent from this spec entirely, which is the only state that
	// flattens the whole block to null.
	if !model.Talos.IsNull() {
		t.Errorf("talos = %v for an absent block, want null", model.Talos)
	}
}

// The framework binds a model to its schema by tfsdk tag, and a tag with no
// matching attribute surfaces only once Terraform runs the resource. Comparing
// the two sets here names the offending attribute instead.
func TestKubernetesNodesSchemasMatchTheirModels(t *testing.T) {
	t.Parallel()

	resourceAttributes := map[string]bool{}
	for name := range kubernetesNodesSchema().Attributes {
		resourceAttributes[name] = true
	}

	assertAttributeNames(t, "resource", resourceAttributes, kubernetesNodesResourceModel{})

	dataSourceAttributes := map[string]bool{}
	for name := range kubernetesNodesDataSourceSchema().Attributes {
		dataSourceAttributes[name] = true
	}

	assertAttributeNames(t, "data source", dataSourceAttributes, kubernetesNodesModel{})
}

func assertAttributeNames(t *testing.T, kind string, attributes map[string]bool, model any) {
	t.Helper()

	tagged := map[string]bool{}
	collectTFSDKTags(reflect.TypeOf(model), tagged)

	for name := range attributes {
		if !tagged[name] {
			t.Errorf("%s schema has %q, which no model field is tagged for", kind, name)
		}
	}

	for name := range tagged {
		if !attributes[name] {
			t.Errorf("%s model is tagged %q, which the schema has no attribute for", kind, name)
		}
	}
}

// collectTFSDKTags reflects a model's tfsdk tags, descending into the base model
// a resource model embeds.
func collectTFSDKTags(typ reflect.Type, tagged map[string]bool) {
	for i := range typ.NumField() {
		field := typ.Field(i)

		if tag := field.Tag.Get("tfsdk"); tag != "" {
			tagged[tag] = true

			continue
		}

		if field.Anonymous && field.Type.Kind() == reflect.Struct {
			collectTFSDKTags(field.Type, tagged)
		}
	}
}

// The chart derives the pool name from the release name and fails the render
// when the parent cluster is not its prefix, so the mismatch has to be caught
// before it becomes a HelmRelease that never installs.
func TestKubernetesNodesExpand_RejectsNameWithoutClusterPrefix(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name     string
		poolName string
		valid    bool
	}{
		{name: "prefixed by the cluster", poolName: "demo-md1", valid: true},
		{name: "pool name carries separators", poolName: "demo-gpu-a100", valid: true},
		{name: "unrelated name", poolName: "md1"},
		{name: "another cluster's pool", poolName: "staging-md1"},
		{name: "cluster name alone", poolName: "demo"},
		{name: "empty pool part", poolName: "demo-"},
		// A cluster whose name is a prefix of another must not pass by accident.
		{name: "prefix without the separator", poolName: "demolition-md1"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			model := fullKubernetesNodesModel()
			model.Name = types.StringValue(tt.poolName)

			_, diags := model.expand(context.Background())
			if diags.HasError() == tt.valid {
				t.Errorf("expand of %q reported error=%v, want error=%v", tt.poolName, diags.HasError(), !tt.valid)
			}
		})
	}
}

func unsetKubernetesNodesModel() kubernetesNodesModel {
	return kubernetesNodesModel{
		Name:                 types.StringValue("demo-md1"),
		Namespace:            types.StringValue("tenant-root"),
		Cluster:              types.StringValue("demo"),
		StorageClass:         types.StringValue("replicated"),
		MinReplicas:          types.Int64Value(0),
		MaxReplicas:          types.Int64Value(10),
		InstanceType:         types.StringValue("u1.medium"),
		DiskSize:             types.StringValue("20Gi"),
		Roles:                types.ListNull(types.StringType),
		Resources:            types.ObjectNull(resourcesObjectType()),
		Gpus:                 types.ListNull(types.ObjectType{AttrTypes: vmGpuObjectType()}),
		Kubelet:              types.ObjectNull(k8sNodesKubeletObjectType()),
		MaxUnhealthy:         types.StringValue("50%"),
		NodeStartupTimeout:   types.StringUnknown(),
		MaxNodeProvisionTime: types.StringUnknown(),
		ReadyUnknownTimeout:  types.StringUnknown(),
		ReadyFalseTimeout:    types.StringUnknown(),
		LogSerialConsole:     types.BoolUnknown(),
		PodCPULimit:          types.StringNull(),
		PodCPURequest:        types.StringNull(),
		MaxUnavailable:       types.Int64Null(),
		Network:              types.ObjectNull(k8sNodesNetworkObjectType()),
		RouteTable:           types.StringUnknown(),
		KernelModules:        types.ListNull(types.ObjectType{AttrTypes: k8sNodesKernelModuleObjectType()}),
		OSImage:              types.ObjectNull(k8sNodesOSImageObjectType()),
		Version:              types.StringValue("v1.35"),
		Talos:                types.ObjectNull(k8sNodesTalosObjectType()),
	}
}

// serverResolvedApplication is what a GET answers with for that pool: the
// aggregated API materialises the chart's schema defaults into the spec on every
// read, so blocks the pool never configured come back populated.
func serverResolvedApplication() *client.Application {
	return &client.Application{
		Name:      "demo-md1",
		Namespace: "tenant-root",
		Spec: map[string]any{
			"cluster": "demo", "storageClass": "replicated", "minReplicas": int64(0),
			"maxReplicas": int64(10), "instanceType": "u1.medium", "diskSize": "20Gi",
			"roles": []any{}, "resources": map[string]any{}, "gpus": []any{},
			"kubelet":      map[string]any{"evictionHardMemory": "7%", "evictionSoftMemory": "10%"},
			"maxUnhealthy": "50%", "nodeStartupTimeout": "20m", "version": "v1.35",
			"maxNodeProvisionTime": "30m", "readyUnknownTimeout": "5m", "readyFalseTimeout": "10m",
			"logSerialConsole": false, "network": map[string]any{}, "routeTable": "", "osImage": map[string]any{},
			"talos": map[string]any{
				"version": "v1.13.6", "schematicID": "ce4c9805",
				"imageFactoryURL": "https://factory.talos.dev", "installerRepository": "factory.talos.dev/installer",
				"imageFactoryCA": "", "sysctls": map[string]any{}, "registryMirrors": map[string]any{},
			},
		},
	}
}

// The round trip that matters for a chart-owned block is flatten followed by
// expand, and no single-direction test covers it. Taking the values the server
// resolved into state would make the next update write them back as explicit
// spec keys, pinning the pool to the Talos release that was current the day it
// was created.
func TestKubernetesNodesResourceFlatten_DoesNotPinChartDefaults(t *testing.T) {
	t.Parallel()

	model := kubernetesNodesResourceModel{kubernetesNodesModel: unsetKubernetesNodesModel()}
	model.ID = types.StringValue("tenant-root/demo-md1")

	if diags := model.flatten(serverResolvedApplication()); diags.HasError() {
		t.Fatalf("flatten diagnostics: %v", diags)
	}

	if !model.Talos.IsNull() || !model.Kubelet.IsNull() {
		t.Errorf("chart blocks reached state as talos=%v kubelet=%v, want null", model.Talos, model.Kubelet)
	}

	if !model.Roles.IsNull() || !model.Gpus.IsNull() {
		t.Errorf("unset lists reached state as roles=%v gpus=%v, want null", model.Roles, model.Gpus)
	}

	got, diags := model.expand(context.Background())
	if diags.HasError() {
		t.Fatalf("expand diagnostics: %v", diags)
	}

	for _, key := range []string{"talos", "kubelet"} {
		block, _ := got.Spec[key].(map[string]any)
		if len(block) != 0 {
			t.Errorf("%s = %v on the update after a read, want the chart's values not written back", key, block)
		}
	}
}

// A block the pool configures partially keeps exactly what it set: the field it
// wrote round-trips, the siblings the server resolved for it do not.
func TestKubernetesNodesResourceFlatten_KeepsConfiguredFieldsOnly(t *testing.T) {
	t.Parallel()

	base := unsetKubernetesNodesModel()
	base.Talos = k8sNodesTalos(map[string]attr.Value{
		"version":              types.StringNull(),
		"schematic_id":         types.StringValue("custom"),
		"image_factory_url":    types.StringNull(),
		"installer_repository": types.StringNull(),
	})

	model := kubernetesNodesResourceModel{kubernetesNodesModel: base}
	model.ID = types.StringValue("tenant-root/demo-md1")

	app := serverResolvedApplication()
	app.Spec["talos"].(map[string]any)["schematicID"] = "custom"

	if diags := model.flatten(app); diags.HasError() {
		t.Fatalf("flatten diagnostics: %v", diags)
	}

	var talos k8sNodesTalosData
	if diags := model.Talos.As(context.Background(), &talos, basetypes.ObjectAsOptions{}); diags.HasError() {
		t.Fatalf("talos decode diagnostics: %v", diags)
	}

	if talos.SchematicID.ValueString() != "custom" {
		t.Errorf("schematic_id = %v, want the configured value", talos.SchematicID)
	}

	if !talos.Version.IsNull() || !talos.ImageFactoryURL.IsNull() || !talos.InstallerRepository.IsNull() {
		t.Errorf("unconfigured talos fields = %v/%v/%v, want null",
			talos.Version, talos.ImageFactoryURL, talos.InstallerRepository)
	}

	got, diags := model.expand(context.Background())
	if diags.HasError() {
		t.Fatalf("expand diagnostics: %v", diags)
	}

	emitted, _ := got.Spec["talos"].(map[string]any)
	if len(emitted) != 1 || emitted["schematicID"] != "custom" {
		t.Errorf("talos = %v, want only the configured schematicID", emitted)
	}
}

func TestKubernetesNodesFlatten_ReadsIntegerPodCPUQuantities(t *testing.T) {
	t.Parallel()

	app := serverResolvedApplication()
	app.Spec["podCpuLimit"] = int64(2)
	app.Spec["podCpuRequest"] = int64(1)

	var model kubernetesNodesModel

	if diags := model.flatten(app); diags.HasError() {
		t.Fatalf("flatten diagnostics: %v", diags)
	}

	if model.PodCPULimit.ValueString() != "2" || model.PodCPURequest.ValueString() != "1" {
		t.Errorf("pod_cpu_limit/pod_cpu_request = %v/%v, want 2/1", model.PodCPULimit, model.PodCPURequest)
	}
}

// The installation's application defaults can fill any key a create leaves
// out, so every value the plan held, a null included, is what the new pool's
// state stores.
func TestKubernetesNodesCreateMatchesThePlan(t *testing.T) {
	t.Parallel()

	ctx := context.Background()

	defaults := serverResolvedApplication().Spec
	maps.Copy(defaults, storedOptionalFields())

	api := installationDefaultsClient(client.KubernetesNodesResource(), defaults)

	configured := kubernetesNodesResourceModel{
		kubernetesNodesModel: unsetKubernetesNodesModel(),
		WaitForReady:         types.BoolValue(false),
		WaitTimeout:          types.StringValue("10m"),
	}
	configured.NodeStartupTimeout = types.StringNull()
	configured.MaxNodeProvisionTime = types.StringNull()
	configured.ReadyUnknownTimeout = types.StringNull()
	configured.ReadyFalseTimeout = types.StringNull()
	configured.LogSerialConsole = types.BoolNull()
	configured.RouteTable = types.StringNull()

	newResource := newAppResource[kubernetesNodesResourceModel, *kubernetesNodesResourceModel](
		client.KubernetesNodesResource(), "kubernetes_nodes", kubernetesNodesSchema)

	_, plan := plannedCreate(ctx, t, "cozystack_kubernetes_nodes", kubernetesNodesSchema(), &configured)
	_, state := createThrough(ctx, t, "cozystack_kubernetes_nodes", newResource, api, &configured)

	var planned, stored kubernetesNodesResourceModel

	if diags := plan.Get(ctx, &planned); diags.HasError() {
		t.Fatalf("plan.Get: %v", diags)
	}

	if diags := state.Get(ctx, &stored); diags.HasError() {
		t.Fatalf("state.Get: %v", diags)
	}

	want, got := reflect.ValueOf(planned.kubernetesNodesModel), reflect.ValueOf(stored.kubernetesNodesModel)

	var nulls []string

	for i := range want.NumField() {
		plannedValue, _ := want.Field(i).Interface().(attr.Value)
		storedValue, _ := got.Field(i).Interface().(attr.Value)

		if plannedValue.IsNull() {
			nulls = append(nulls, want.Type().Field(i).Tag.Get("tfsdk"))
		}

		if !plannedValue.IsUnknown() && !plannedValue.Equal(storedValue) {
			t.Errorf("%s = %v after create, want the planned %v",
				want.Type().Field(i).Tag.Get("tfsdk"), storedValue, plannedValue)
		}
	}

	wantNulls := []string{
		"roles", "resources", "gpus", "kubelet", "pod_cpu_limit", "pod_cpu_request", "max_unavailable", "network",
		"kernel_modules", "os_image", "talos",
	}
	if !slices.Equal(nulls, wantNulls) {
		t.Errorf("planned nulls = %q, want %q", nulls, wantNulls)
	}
}

func TestKubernetesNodesResourceFlatten_RefreshReportsStoredFields(t *testing.T) {
	t.Parallel()

	model := kubernetesNodesResourceModel{kubernetesNodesModel: unsetKubernetesNodesModel()}
	model.ID = types.StringValue("tenant-root/demo-md1")

	app := serverResolvedApplication()
	maps.Copy(app.Spec, storedOptionalFields())

	if diags := model.flatten(app); diags.HasError() {
		t.Fatalf("flatten diagnostics: %v", diags)
	}

	for name, value := range map[string]attr.Value{
		"roles": model.Roles, "gpus": model.Gpus, "resources": model.Resources,
		"pod_cpu_limit": model.PodCPULimit, "pod_cpu_request": model.PodCPURequest,
		"max_unavailable": model.MaxUnavailable, "network": model.Network, "kernel_modules": model.KernelModules,
		"os_image": model.OSImage,
	} {
		if value.IsNull() {
			t.Errorf("%s = null on refresh, want the stored value", name)
		}
	}
}

func storedOptionalFields() map[string]any {
	return map[string]any{
		"roles": []any{"ingress-nginx"}, "gpus": []any{map[string]any{attrName: "nvidia.com/AD102GL_L40S"}},
		"resources": map[string]any{attrCPU: "4", attrMemory: "8Gi"}, "podCpuLimit": "4", "podCpuRequest": "2",
		"maxUnavailable": int64(1), "network": map[string]any{attrName: "demo-vpc"},
		"kernelModules": []any{map[string]any{attrName: "nvidia"}},
		"osImage":       map[string]any{"builtin": map[string]any{}},
	}
}

// A server that answers a talos block without registryMirrors leaves the field
// null rather than the JSON document "null".
func TestKubernetesNodesFlatten_AbsentRegistryMirrorsStayNull(t *testing.T) {
	t.Parallel()

	app := serverResolvedApplication()
	delete(app.Spec["talos"].(map[string]any), "registryMirrors")

	var model kubernetesNodesModel

	if diags := model.flatten(app); diags.HasError() {
		t.Fatalf("flatten diagnostics: %v", diags)
	}

	var talos k8sNodesTalosData
	if diags := model.Talos.As(context.Background(), &talos, basetypes.ObjectAsOptions{}); diags.HasError() {
		t.Fatalf("talos decode diagnostics: %v", diags)
	}

	if !talos.RegistryMirrors.IsNull() {
		t.Errorf("talos.registry_mirrors = %v for an absent key, want null", talos.RegistryMirrors)
	}
}

// A configured empty sysctls map or mirror document is what the chart also
// defaults to, and it has to read back as written rather than as null.
func TestKubernetesNodesResourceFlatten_KeepsConfiguredEmptyTalosFields(t *testing.T) {
	t.Parallel()

	configured := k8sNodesTalos(map[string]attr.Value{
		"sysctls":          types.MapValueMust(types.StringType, map[string]attr.Value{}),
		"registry_mirrors": jsontypes.NewNormalizedValue(`{}`),
		"image_factory_ca": types.StringValue(""),
	})

	model := kubernetesNodesResourceModel{kubernetesNodesModel: unsetKubernetesNodesModel()}
	model.ID = types.StringValue("tenant-root/demo-md1")
	model.Talos = configured

	got, diags := model.expand(context.Background())
	if diags.HasError() {
		t.Fatalf("expand diagnostics: %v", diags)
	}

	if diags := model.flatten(got); diags.HasError() {
		t.Fatalf("flatten diagnostics: %v", diags)
	}

	if !model.Talos.Equal(configured) {
		t.Errorf("talos = %v after a round trip, want %v", model.Talos, configured)
	}
}

// The API types registryMirrors as an object, so a document of any other shape
// is refused while the plan is built, before a replacement destroys the pool,
// and again before the request for a value that was unknown at plan time.
func TestKubernetesNodes_RejectsRegistryMirrorsThatAreNotAnObject(t *testing.T) {
	t.Parallel()

	for _, document := range []string{`["ghcr.io"]`, `null`} {
		model := fullKubernetesNodesModel()
		model.Talos = k8sNodesTalos(map[string]attr.Value{"registry_mirrors": jsontypes.NewNormalizedValue(document)})

		_, diags := model.expand(context.Background())
		if len(diags.Errors()) != 1 || diags.Errors()[0].Summary() != "Invalid talos.registry_mirrors" {
			t.Errorf("expand of registry_mirrors %s = %v, want only the registry_mirrors error", document, diags)
		}

		diags = model.validateConfig()
		if len(diags.Errors()) != 1 || diags.Errors()[0].Summary() != "Invalid talos.registry_mirrors" {
			t.Errorf("validateConfig of registry_mirrors %s = %v, want only the registry_mirrors error", document, diags)
		}
	}

	for name, mirrors := range map[string]jsontypes.Normalized{
		"object":  jsontypes.NewNormalizedValue(`{"ghcr.io":{"endpoints":["https://mirror.example.com"]}}`),
		"unknown": jsontypes.NewNormalizedUnknown(),
		"unset":   jsontypes.NewNormalizedNull(),
	} {
		model := fullKubernetesNodesModel()
		model.Talos = k8sNodesTalos(map[string]attr.Value{"registry_mirrors": mirrors})

		if diags := model.validateConfig(); diags.HasError() {
			t.Errorf("validateConfig of a %s registry_mirrors = %v, want no error", name, diags)
		}
	}
}

// A null sysctl would reach the machine config as an empty value, so the plan
// rejects it.
func TestKubernetesNodesTalosSysctlsRejectNullValues(t *testing.T) {
	t.Parallel()

	talos, ok := kubernetesNodesSchema().Attributes["talos"].(rschema.SingleNestedAttribute)
	if !ok {
		t.Fatalf("talos is not a single nested attribute")
	}

	sysctls, ok := talos.Attributes["sysctls"].(rschema.MapAttribute)
	if !ok {
		t.Fatalf("talos.sysctls is not a map attribute")
	}

	for value, wantError := range map[attr.Value]bool{types.StringValue("11255"): false, types.StringNull(): true} {
		failed := false

		for _, check := range sysctls.Validators {
			response := &validator.MapResponse{}
			check.ValidateMap(context.Background(), validator.MapRequest{
				Path:        path.Root("talos").AtName("sysctls"),
				ConfigValue: types.MapValueMust(types.StringType, map[string]attr.Value{"user.max_user_namespaces": value}),
			}, response)

			failed = failed || response.Diagnostics.HasError()
		}

		if failed != wantError {
			t.Errorf("sysctls value %v rejected = %v, want %v", value, failed, wantError)
		}
	}
}

// The read that follows terraform import is the only chance to capture what a
// pool already has: state carries nothing but the identity, so masking there
// would hide an existing override from the plan and let the next update
// silently delete it.
func TestKubernetesNodesResourceFlatten_ImportCapturesServerState(t *testing.T) {
	t.Parallel()

	app := serverResolvedApplication()
	app.Spec["roles"] = []any{"ingress-nginx"}
	app.Spec["gpus"] = []any{map[string]any{"name": "nvidia.com/AD102GL_L40S"}}
	app.Spec["talos"].(map[string]any)["installerRepository"] = "airgap.example.com/installer"

	// ImportState writes only the identity, leaving every other attribute null.
	var model kubernetesNodesResourceModel

	model.Name = types.StringValue("demo-md1")
	model.Namespace = types.StringValue("tenant-root")

	if diags := model.flatten(app); diags.HasError() {
		t.Fatalf("flatten diagnostics: %v", diags)
	}

	if len(model.Roles.Elements()) != 1 || len(model.Gpus.Elements()) != 1 {
		t.Errorf("roles/gpus = %v/%v after import, want the server's values", model.Roles, model.Gpus)
	}

	var talos k8sNodesTalosData
	if diags := model.Talos.As(context.Background(), &talos, basetypes.ObjectAsOptions{}); diags.HasError() {
		t.Fatalf("talos decode diagnostics: %v", diags)
	}

	if talos.InstallerRepository.ValueString() != "airgap.example.com/installer" {
		t.Errorf("talos.installer_repository = %v after import, want the server's override", talos.InstallerRepository)
	}

	if model.Kubelet.IsNull() {
		t.Errorf("kubelet = %v after import, want the server's values", model.Kubelet)
	}
}

// An imported pool whose lists the server reports as empty keeps them null, so
// the plan right after the import does not open with a diff that removes two
// lists nobody ever set.
func TestKubernetesNodesResourceFlatten_ImportLeavesEmptyListsNull(t *testing.T) {
	t.Parallel()

	var model kubernetesNodesResourceModel

	model.Name = types.StringValue("demo-md1")
	model.Namespace = types.StringValue("tenant-root")

	if diags := model.flatten(serverResolvedApplication()); diags.HasError() {
		t.Fatalf("flatten diagnostics: %v", diags)
	}

	if !model.Roles.IsNull() || !model.Gpus.IsNull() {
		t.Errorf("roles/gpus = %v/%v, want null for lists the server reports empty", model.Roles, model.Gpus)
	}
}

// A name or cluster that another resource supplies is still unknown while the
// plan is built. Rejecting it there would fail configurations that are correct,
// so the unknown case is deferred to the apply-time call in expand.
func TestKubernetesNodesValidateConfig_SkipsUnknownValues(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		mutate  func(*kubernetesNodesModel)
		wantErr bool
	}{
		{
			name:   "unknown name",
			mutate: func(m *kubernetesNodesModel) { m.Name = types.StringUnknown() },
		},
		{
			name:   "unknown cluster",
			mutate: func(m *kubernetesNodesModel) { m.Cluster = types.StringUnknown() },
		},
		{
			name:    "both known and mismatched",
			mutate:  func(m *kubernetesNodesModel) { m.Name = types.StringValue("staging-md1") },
			wantErr: true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			model := fullKubernetesNodesModel()
			tt.mutate(&model)

			if got := model.validateConfig().HasError(); got != tt.wantErr {
				t.Errorf("validateConfig error = %v, want %v", got, tt.wantErr)
			}
		})
	}
}

func TestKubernetesNodesResourceFlatten_KeepsConfiguredBlockTheServerDrops(t *testing.T) {
	t.Parallel()

	base := unsetKubernetesNodesModel()
	base.Talos = k8sNodesTalos(map[string]attr.Value{
		"version":              types.StringNull(),
		"schematic_id":         types.StringNull(),
		"image_factory_url":    types.StringNull(),
		"installer_repository": types.StringValue("airgap.example.com/installer"),
	})

	model := kubernetesNodesResourceModel{kubernetesNodesModel: base}
	model.ID = types.StringValue("tenant-root/demo-md1")

	app := serverResolvedApplication()
	delete(app.Spec, "talos")

	if diags := model.flatten(app); diags.HasError() {
		t.Fatalf("flatten diagnostics: %v", diags)
	}

	var talos k8sNodesTalosData
	if diags := model.Talos.As(context.Background(), &talos, basetypes.ObjectAsOptions{}); diags.HasError() {
		t.Fatalf("talos decode diagnostics: %v", diags)
	}

	if talos.InstallerRepository.ValueString() != "airgap.example.com/installer" {
		t.Errorf("talos.installer_repository = %v, want the configured value kept", talos.InstallerRepository)
	}
}
