package provider

import (
	"context"
	"maps"
	"reflect"
	"strings"
	"testing"

	"github.com/cozystack/cozystack/api/apps/v1alpha1/kubernetesnodes"
	"github.com/cozystack/terraform-provider-cozystack/internal/client"
	"github.com/hashicorp/terraform-plugin-framework-jsontypes/jsontypes"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/providerserver"
	rschema "github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-framework/types/basetypes"
	"github.com/hashicorp/terraform-plugin-go/tfprotov6"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
)

func poolBlock(values map[string]attr.Value, names ...string) types.Object {
	return schemaBlock(kubernetesNodesSchema(), values, names...)
}

func poolGPUs(names ...string) types.List {
	elements := make([]map[string]attr.Value, 0, len(names))
	for _, name := range names {
		elements = append(elements, map[string]attr.Value{attrName: types.StringValue(name)})
	}

	return schemaObjects(kubernetesNodesSchema(), "gpus", elements...)
}

func stringList(values ...string) types.List {
	elements := make([]attr.Value, 0, len(values))
	for _, value := range values {
		elements = append(elements, types.StringValue(value))
	}

	return types.ListValueMust(types.StringType, elements)
}

func poolBuiltinImage(values map[string]attr.Value) types.Object {
	return poolBlock(map[string]attr.Value{"builtin": poolBlock(values, "os_image", "builtin")}, "os_image")
}

func poolFactoryImage(values map[string]attr.Value) types.Object {
	return poolBlock(map[string]attr.Value{"factory": poolBlock(values, "os_image", "factory")}, "os_image")
}

func fullKubernetesNodesModel() kubernetesNodesModel {
	str, number := types.StringValue, types.Int64Value

	return kubernetesNodesModel{
		Name:      str("demo-md1"),
		Namespace: str("tenant-root"),
		Cluster:   str("demo"),
		kubernetesNodesSpec: kubernetesNodesSpec{
			DiskSize:     str("40Gi"),
			Gpus:         poolGPUs("nvidia.com/AD102GL_L40S", "nvidia.com/GA102GL_A10"),
			InstanceType: str("u1.xlarge"),
			KernelModules: schemaObjects(kubernetesNodesSchema(), "kernel_modules",
				map[string]attr.Value{attrName: str("nvidia"), "parameters": stringList("NVreg_NvLinkDisable=1")},
				map[string]attr.Value{attrName: str("nvidia_uvm")},
			),
			Kubelet: poolBlock(map[string]attr.Value{
				"eviction_hard_memory": str("5%"), "eviction_soft_memory": str("8%"),
				"kube_reserved_cpu": str("100m"), "kube_reserved_memory": str("512Mi"),
				"system_reserved_cpu": str("200m"), "system_reserved_memory": str("768Mi"),
			}, "kubelet"),
			LogSerialConsole:     types.BoolValue(true),
			MaxNodeProvisionTime: str("45m"),
			MaxReplicas:          number(5),
			MaxUnavailable:       number(2),
			MaxUnhealthy:         str("40%"),
			MinReplicas:          number(1),
			Network:              poolBlock(map[string]attr.Value{attrName: str("demo-vpc")}, "network"),
			NodeStartupTimeout:   str("15m"),
			OsImage:              poolBuiltinImage(map[string]attr.Value{"schematic_id": str("ce4c9805"), attrVersion: str("v1.13.12")}),
			PodCPULimit:          str("4"),
			PodCPURequest:        str("1500m"),
			Proxmox: poolBlock(map[string]attr.Value{
				"dns_servers": stringList("192.0.2.53", "198.51.100.53"),
				"full":        types.BoolValue(true),
				"network": poolBlock(map[string]attr.Value{
					"bridge": str("vmbr0"), "mtu": number(1400), "vlan": number(42),
				}, "proxmox", "network"),
				"pool": str("team"), "storage": str("local-zfs"), "template_tags": stringList("talos", "talos-v1.13.12"),
			}, "proxmox"),
			ReadyFalseTimeout:   str("12m"),
			ReadyUnknownTimeout: str("6m"),
			Resources:           poolBlock(map[string]attr.Value{attrCPU: str("4"), attrMemory: str("8Gi")}, "resources"),
			Roles:               stringList("ingress-nginx", "gpu"),
			RouteTable:          str("workers"),
			StorageClass:        str("local"),
			Substrate:           str("proxmox"),
			Version:             str("v1.34"),
		},
		Talos: k8sNodesTalos(map[string]attr.Value{
			"version":              str("v1.13.6"),
			"schematic_id":         str("ce4c9805"),
			"image_factory_url":    str("https://factory.example.com"),
			"installer_repository": str("registry.example.com/installer"),
			"image_factory_ca":     str(testFactoryCA),
			"sysctls":              types.MapValueMust(types.StringType, map[string]attr.Value{"user.max_user_namespaces": str("11255")}),
			"registry_mirrors":     jsontypes.NewNormalizedValue(`{"ghcr.io":{"endpoints":["https://mirror.example.com"]}}`),
		}),
	}
}

func fullKubernetesNodesSpec() map[string]any {
	return map[string]any{
		"cluster": "demo", "diskSize": "40Gi", "instanceType": "u1.xlarge", "logSerialConsole": true,
		"gpus": []any{map[string]any{"name": "nvidia.com/AD102GL_L40S"}, map[string]any{"name": "nvidia.com/GA102GL_A10"}},
		"kernelModules": []any{
			map[string]any{"name": "nvidia", "parameters": []any{"NVreg_NvLinkDisable=1"}}, map[string]any{"name": "nvidia_uvm"},
		},
		"kubelet": map[string]any{
			"evictionHardMemory": "5%", "evictionSoftMemory": "8%", "kubeReservedCpu": "100m", "kubeReservedMemory": "512Mi",
			"systemReservedCpu": "200m", "systemReservedMemory": "768Mi",
		},
		"maxNodeProvisionTime": "45m", "maxReplicas": int64(5), "maxUnavailable": int64(2), "maxUnhealthy": "40%",
		"minReplicas": int64(1), "network": map[string]any{"name": "demo-vpc"}, "nodeStartupTimeout": "15m",
		"osImage":     map[string]any{"builtin": map[string]any{"schematicID": "ce4c9805", "version": "v1.13.12"}},
		"podCpuLimit": "4", "podCpuRequest": "1500m",
		"proxmox": map[string]any{
			"dnsServers": []any{"192.0.2.53", "198.51.100.53"}, "full": true,
			"network": map[string]any{"bridge": "vmbr0", "mtu": int64(1400), "vlan": int64(42)},
			"pool":    "team", "storage": "local-zfs", "templateTags": []any{"talos", "talos-v1.13.12"},
		},
		"readyFalseTimeout": "12m", "readyUnknownTimeout": "6m", "resources": map[string]any{"cpu": "4", "memory": "8Gi"},
		"roles": []any{"ingress-nginx", "gpu"}, "routeTable": "workers", "storageClass": "local", "substrate": "proxmox",
		"talos": map[string]any{
			"version": "v1.13.6", "schematicID": "ce4c9805", "imageFactoryURL": "https://factory.example.com",
			"installerRepository": "registry.example.com/installer", "imageFactoryCA": testFactoryCA,
			"sysctls":         map[string]any{"user.max_user_namespaces": "11255"},
			"registryMirrors": map[string]any{"ghcr.io": map[string]any{"endpoints": []any{"https://mirror.example.com"}}},
		},
		"version": "v1.34",
	}
}

func kubernetesNodesSpecFromFactory() map[string]any {
	spec := fullKubernetesNodesSpec()
	spec["osImage"] = map[string]any{"factory": map[string]any{
		"imageFactoryURL": "https://factory.example.com", "schematicID": "ce4c9805", "version": "v1.13.12",
	}}

	return spec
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

func TestKubernetesNodesExpand(t *testing.T) {
	t.Parallel()

	model := fullKubernetesNodesModel()

	got, diags := model.expand(context.Background())
	if diags.HasError() {
		t.Fatalf("expand diagnostics: %v", diags)
	}

	if want := fullKubernetesNodesSpec(); !reflect.DeepEqual(got.Spec, want) {
		t.Errorf("spec = %#v, want %#v", got.Spec, want)
	}
}

func TestKubernetesNodesFlatten_RoundTrip(t *testing.T) {
	t.Parallel()

	for name, spec := range map[string]map[string]any{"builtin": fullKubernetesNodesSpec(), "factory": kubernetesNodesSpecFromFactory()} {
		var model kubernetesNodesModel

		if diags := model.flatten(&client.Application{Name: "demo-md1", Namespace: "tenant-root", Spec: spec}); diags.HasError() {
			t.Fatalf("%s: flatten diagnostics: %v", name, diags)
		}

		if want := fullKubernetesNodesModel(); name == "builtin" &&
			(!reflect.DeepEqual(model.kubernetesNodesSpec, want.kubernetesNodesSpec) || !model.Talos.Equal(want.Talos) || !model.Cluster.Equal(want.Cluster)) {
			t.Errorf("model = %v, want %v", model, want)
		}

		got, diags := model.expand(context.Background())
		if diags.HasError() {
			t.Fatalf("%s: expand diagnostics: %v", name, diags)
		}

		if !reflect.DeepEqual(got.Spec, spec) {
			t.Errorf("%s: spec after a round trip = %v, want %v", name, got.Spec, spec)
		}
	}
}

func TestKubernetesNodesFlattenReportsAValueOfAnotherType(t *testing.T) {
	t.Parallel()

	var model kubernetesNodesModel

	if diags := model.flatten(&client.Application{Spec: map[string]any{"gpus": "nvidia.com/AD102GL_L40S"}}); !diags.HasError() {
		t.Error("no error for gpus that are not a list")
	}
}

func TestKubernetesNodesExpandKeysMatchConfigSpec(t *testing.T) {
	t.Parallel()

	model := fullKubernetesNodesModel()

	got, diags := model.expand(context.Background())
	if diags.HasError() {
		t.Fatalf("expand diagnostics: %v", diags)
	}

	// The two image sources exclude each other; the guard needs both emitted.
	got.Spec["osImage"].(map[string]any)["factory"] = kubernetesNodesSpecFromFactory()["osImage"].(map[string]any)["factory"]

	assertManagedKeys(t, got.Spec, client.KubernetesNodesResource())
	assertSpecCoverage(t, got.Spec, kubernetesnodes.ConfigSpec{})

	gpus, _ := got.Spec["gpus"].([]any)
	gpu, _ := gpus[0].(map[string]any)
	assertSpecCoverage(t, gpu, kubernetesnodes.GPU{})

	modules, _ := got.Spec["kernelModules"].([]any)
	module, _ := modules[0].(map[string]any)
	assertSpecCoverage(t, module, kubernetesnodes.KernelModule{})
}

func TestKubernetesNodesModelFitsBothSchemas(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	model := fullKubernetesNodesModel()

	dataSource := kubernetesNodesDataSourceSchema()
	dataSourceState := tfsdk.State{Schema: dataSource, Raw: tftypes.NewValue(dataSource.Type().TerraformType(ctx), nil)}

	if diags := dataSourceState.Set(ctx, &model); diags.HasError() {
		t.Fatalf("data source state.Set: %v", diags)
	}

	resource := kubernetesNodesSchema()
	resourceState := tfsdk.State{Schema: resource, Raw: tftypes.NewValue(resource.Type().TerraformType(ctx), nil)}

	if diags := resourceState.Set(ctx, storedKubernetesNodes()); diags.HasError() {
		t.Fatalf("resource state.Set: %v", diags)
	}
}

func storedKubernetesNodes() *kubernetesNodesResourceModel {
	prior := &kubernetesNodesResourceModel{
		kubernetesNodesModel: fullKubernetesNodesModel(),
		WaitForReady:         types.BoolValue(false),
		WaitTimeout:          types.StringValue("10m"),
	}
	prior.ID = types.StringValue("tenant-root/demo-md1")
	prior.Ready = types.BoolValue(true)
	prior.ChartVersion = types.StringValue("1.0.0")
	prior.UID = types.StringValue("uid-1")

	return prior
}

func withoutKubernetesNodesSpec(model *kubernetesNodesResourceModel) {
	withoutComputedValues(kubernetesNodesSchema(), &model.kubernetesNodesSpec)
	withTypedNullsIn(context.Background(), kubernetesNodesSchema(), &model.kubernetesNodesModel)
}

func withoutKubernetesNodesSpecValues(prior *kubernetesNodesResourceModel) *kubernetesNodesResourceModel {
	config := *prior
	config.ID, config.UID, config.ChartVersion = types.StringNull(), types.StringNull(), types.StringNull()
	config.Ready = types.BoolNull()
	withoutKubernetesNodesSpec(&config)

	return &config
}

func TestKubernetesNodesRemovedValuesPlanNoChange(t *testing.T) {
	t.Parallel()

	prior := storedKubernetesNodes()

	plan, replace := planUpdateReplacing(t, "cozystack_kubernetes_nodes", kubernetesNodesSchema(), prior, withoutKubernetesNodesSpecValues(prior))
	if want := modelRaw(context.Background(), t, kubernetesNodesSchema(), prior); !plan.Raw.Equal(want) {
		t.Errorf("planned %v, want the stored object %v", plan.Raw, want)
	}

	if len(replace) > 0 {
		t.Errorf("replacement planned for %v", replace)
	}
}

func TestKubernetesNodesImmutableAttributesReplace(t *testing.T) {
	t.Parallel()

	unchanged := func(*kubernetesNodesResourceModel) {}
	unread := func(prior *kubernetesNodesResourceModel) { prior.Substrate = types.StringNull() }

	for name, tt := range map[string]struct {
		prior, config func(*kubernetesNodesResourceModel)
		replaces      bool
	}{
		"another storage class": {unchanged, func(config *kubernetesNodesResourceModel) { config.StorageClass = types.StringValue("replicated") }, true},
		"another substrate":     {unchanged, func(config *kubernetesNodesResourceModel) { config.Substrate = types.StringValue("kubevirt") }, true},
		"the stored values": {unchanged, func(config *kubernetesNodesResourceModel) {
			config.StorageClass, config.Substrate = types.StringValue("local"), types.StringValue("proxmox")
		}, false},
		"a substrate state was never read with": {unread, func(config *kubernetesNodesResourceModel) { config.Substrate = types.StringValue("proxmox") }, false},
	} {
		prior := storedKubernetesNodes()
		tt.prior(prior)
		config := withoutKubernetesNodesSpecValues(prior)
		tt.config(config)

		_, replace := planUpdateReplacing(t, "cozystack_kubernetes_nodes", kubernetesNodesSchema(), prior, config)
		if replaces := len(replace) > 0; replaces != tt.replaces {
			t.Errorf("%s: replaces = %v, want %v", name, replaces, tt.replaces)
		}
	}
}

func TestKubernetesNodesUpdateWritesTheLiveSpec(t *testing.T) {
	t.Parallel()

	unchanged := func(*kubernetesNodesResourceModel) {}
	otherChange := func(config *kubernetesNodesResourceModel) { config.WaitTimeout = types.StringValue("20m") }

	for name, tt := range map[string]struct {
		prior, config func(*kubernetesNodesResourceModel)
		unrecorded    bool
		want          func(spec map[string]any)
	}{
		"the configuration leaves everything out of an imported pool": {unchanged, otherChange, true, func(map[string]any) {}},
		"the configuration leaves everything out":                     {unchanged, otherChange, false, func(map[string]any) {}},
		"state lacks the spec": {
			withoutKubernetesNodesSpec,
			func(config *kubernetesNodesResourceModel) { config.MaxReplicas = types.Int64Value(7) }, true,
			func(spec map[string]any) { spec["maxReplicas"] = int64(7) },
		},
		"state lacks the substrate and its settings": {
			func(prior *kubernetesNodesResourceModel) {
				prior.Substrate, prior.Proxmox = types.StringNull(), types.ObjectNull(prior.Proxmox.AttributeTypes(context.Background()))
			}, otherChange, true, func(map[string]any) {},
		},
		"the configuration empties the blocks": {
			unchanged,
			func(config *kubernetesNodesResourceModel) {
				config.Kubelet, config.Network, config.OsImage = poolBlock(nil, "kubelet"), poolBlock(nil, "network"), poolBlock(nil, "os_image")
				config.Resources, config.RouteTable = poolBlock(nil, "resources"), types.StringValue("")
				config.Proxmox = poolBlock(map[string]attr.Value{"network": poolBlock(nil, "proxmox", "network")}, "proxmox")
			}, false,
			func(spec map[string]any) {
				spec["kubelet"] = map[string]any{"evictionHardMemory": "5%", "evictionSoftMemory": "8%"}
				spec["network"], spec["osImage"], spec["resources"] = map[string]any{}, map[string]any{}, map[string]any{}
				spec["proxmox"].(map[string]any)["network"] = map[string]any{"bridge": "vmbr0"}
				spec["routeTable"] = ""
			},
		},
		"the configuration empties the blocks of an imported pool": {
			unchanged,
			func(config *kubernetesNodesResourceModel) {
				otherChange(config)
				config.Kubelet, config.Network, config.OsImage = poolBlock(nil, "kubelet"), poolBlock(nil, "network"), poolBlock(nil, "os_image")
				config.Resources = poolBlock(nil, "resources")
				config.Proxmox = poolBlock(map[string]attr.Value{"network": poolBlock(nil, "proxmox", "network")}, "proxmox")
			}, true, func(map[string]any) {},
		},
		"the configuration sets the other image source of an imported pool": {
			unchanged,
			func(config *kubernetesNodesResourceModel) {
				config.OsImage = poolFactoryImage(map[string]attr.Value{attrVersion: types.StringValue("v1.13.6")})
			}, true,
			func(spec map[string]any) {
				spec["osImage"] = map[string]any{"factory": map[string]any{"version": "v1.13.6"}}
			},
		},
		"the configuration sets the other image source while state lacks the block": {
			func(prior *kubernetesNodesResourceModel) {
				prior.OsImage = types.ObjectNull(prior.OsImage.AttributeTypes(context.Background()))
			},
			func(config *kubernetesNodesResourceModel) {
				config.OsImage = poolFactoryImage(map[string]attr.Value{attrVersion: types.StringValue("v1.13.6")})
			}, true,
			func(spec map[string]any) {
				spec["osImage"] = map[string]any{"factory": map[string]any{"version": "v1.13.6"}}
			},
		},
		"the configuration sets the other image source": {
			unchanged, func(config *kubernetesNodesResourceModel) { config.OsImage = poolFactoryImage(nil) }, false,
			func(spec map[string]any) { spec["osImage"] = map[string]any{"factory": map[string]any{}} },
		},
		"the configuration empties the image source": {
			unchanged, func(config *kubernetesNodesResourceModel) { config.OsImage = poolBuiltinImage(nil) }, false,
			func(spec map[string]any) { spec["osImage"] = map[string]any{"builtin": map[string]any{}} },
		},
		"the configuration empties the image source of an imported pool": {
			unchanged, func(config *kubernetesNodesResourceModel) {
				otherChange(config)
				config.OsImage = poolBuiltinImage(nil)
			}, true, func(map[string]any) {},
		},
		"the configuration empties the lists": {
			unchanged,
			func(config *kubernetesNodesResourceModel) {
				config.Roles, config.Gpus = stringList(), poolGPUs()
				config.KernelModules = schemaObjects(kubernetesNodesSchema(), "kernel_modules")
			}, true,
			func(spec map[string]any) {
				spec["roles"], spec["gpus"], spec["kernelModules"] = []any{}, []any{}, []any{}
			},
		},
		"the configuration removes the attributes without a default": {
			unchanged,
			func(config *kubernetesNodesResourceModel) {
				config.PodCPULimit, config.PodCPURequest, config.MaxUnavailable = types.StringNull(), types.StringNull(), types.Int64Null()
				config.KernelModules = types.ListNull(config.KernelModules.ElementType(context.Background()))
			}, true,
			func(spec map[string]any) {
				for _, key := range []string{"podCpuLimit", "podCpuRequest", "maxUnavailable", "kernelModules"} {
					delete(spec, key)
				}
			},
		},
		"the configuration removes the module parameters": {
			unchanged,
			func(config *kubernetesNodesResourceModel) {
				config.KernelModules = schemaObjects(kubernetesNodesSchema(), "kernel_modules", map[string]attr.Value{attrName: types.StringValue("nvidia")})
			}, true,
			func(spec map[string]any) { spec["kernelModules"] = []any{map[string]any{"name": "nvidia"}} },
		},
		"the configuration removes one talos field and changes another": {
			unchanged,
			func(config *kubernetesNodesResourceModel) {
				config.Talos = k8sNodesTalos(map[string]attr.Value{"schematic_id": types.StringValue("custom")})
			}, false,
			func(spec map[string]any) { spec["talos"] = map[string]any{"schematicID": "custom"} },
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			prior := storedKubernetesNodes()
			config := withoutKubernetesNodesSpecValues(prior)

			var private []byte
			if !tt.unrecorded {
				private = recordedConfiguration(t, kubernetesNodesSchema(), prior)
			}

			tt.prior(prior)
			tt.config(config)

			want := fullKubernetesNodesSpec()
			tt.want(want)

			if got := updatedPool(t, fullKubernetesNodesSpec(), prior, config, private); !reflect.DeepEqual(got, want) {
				t.Errorf("spec after update = %v, want %v", got, want)
			}
		})
	}
}

func TestKubernetesNodesPlanBesideAnImageSourceNotKnownYet(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	schema := kubernetesNodesSchema()
	h := newKindServer(t, "cozystack_kubernetes_nodes", schema, applicationClient(client.KubernetesNodesResource(), "demo-md1", fullKubernetesNodesSpec()),
		newAppResource[kubernetesNodesResourceModel, *kubernetesNodesResourceModel](client.KubernetesNodesResource(), "kubernetes_nodes", kubernetesNodesSchema))

	stored := modelRaw(ctx, t, schema, storedKubernetesNodes())
	absent := tftypes.NewValue(h.objectType, nil)
	builtin, factory := poolBlock(nil, "os_image", "builtin"), poolBlock(nil, "os_image", "factory")
	noBuiltin, noFactory := types.ObjectNull(builtin.AttributeTypes(ctx)), types.ObjectNull(factory.AttributeTypes(ctx))
	unknownBuiltin, unknownFactory := types.ObjectUnknown(builtin.AttributeTypes(ctx)), types.ObjectUnknown(factory.AttributeTypes(ctx))

	for name, tt := range map[string]struct {
		prior            tftypes.Value
		builtin, factory types.Object
		source           string
		known            bool
	}{
		"the stored source stays open":              {stored, noBuiltin, unknownFactory, "builtin", false},
		"an empty source is planned":                {stored, builtin, unknownFactory, "builtin", true},
		"the builtin source stays open on a create": {absent, noBuiltin, unknownFactory, "builtin", false},
		"the factory source stays open on a create": {absent, unknownBuiltin, noFactory, "factory", false},
	} {
		config := withoutKubernetesNodesSpecValues(storedKubernetesNodes())
		config.OsImage = poolBlock(map[string]attr.Value{"builtin": tt.builtin, "factory": tt.factory}, "os_image")

		planned, err := h.plan(name, tt.prior, modelRaw(ctx, t, schema, config), nil).PlannedState.Unmarshal(h.objectType)
		if err != nil {
			t.Fatal(err)
		}

		found, _, err := tftypes.WalkAttributePath(planned, tftypes.NewAttributePath().WithAttributeName("os_image").WithAttributeName(tt.source))
		if err != nil {
			t.Fatal(err)
		}

		if source, _ := found.(tftypes.Value); source.IsKnown() != tt.known || source.IsNull() {
			t.Errorf("%s: planned %v, want known = %v", name, found, tt.known)
		}
	}
}

func TestKubernetesNodesUpdateComparesAnUnreadSubstrate(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	res := client.KubernetesNodesResource()
	schema := kubernetesNodesSchema()

	for _, substrate := range []string{"proxmox", "kubevirt"} {
		api := applicationClient(res, "demo-md1", fullKubernetesNodesSpec())
		h := newKindServer(t, "cozystack_kubernetes_nodes", schema, api,
			newAppResource[kubernetesNodesResourceModel, *kubernetesNodesResourceModel](res, "kubernetes_nodes", kubernetesNodesSchema))

		prior := storedKubernetesNodes()
		prior.Substrate = types.StringNull()
		config := withoutKubernetesNodesSpecValues(prior)
		config.Substrate = types.StringValue(substrate)

		priorRaw, configRaw := modelRaw(ctx, t, schema, prior), modelRaw(ctx, t, schema, config)
		applied, _, _ := h.applyUnchecked(priorRaw, configRaw, h.plan("plan", priorRaw, configRaw, nil))

		refused := len(applied.Diagnostics) == 1 && strings.Contains(applied.Diagnostics[0].Detail, "substrate: "+errLiveValueNotRefreshed.Error())
		if other := substrate != "proxmox"; refused != other || len(applied.Diagnostics) > 0 && !other {
			t.Errorf("%s over proxmox: diagnostics %v, want a refusal = %v", substrate, applied.Diagnostics, other)
		}

		got, err := api.Get(ctx, res, "tenant-root", "demo-md1")
		if err != nil {
			t.Fatal(err)
		}

		if live := got.Spec["substrate"]; live != "proxmox" {
			t.Errorf("%s over proxmox: wrote %v", substrate, live)
		}
	}
}

func updatedPool(t *testing.T, live map[string]any, prior, config *kubernetesNodesResourceModel, private []byte) map[string]any {
	t.Helper()

	ctx := context.Background()
	res := client.KubernetesNodesResource()
	api := applicationClient(res, "demo-md1", live)
	h := newKindServer(t, "cozystack_kubernetes_nodes", kubernetesNodesSchema(), api,
		newAppResource[kubernetesNodesResourceModel, *kubernetesNodesResourceModel](res, "kubernetes_nodes", kubernetesNodesSchema))

	priorRaw, configRaw := modelRaw(ctx, t, h.schema, prior), modelRaw(ctx, t, h.schema, config)

	applied, state := h.apply(h.writing(priorRaw), configRaw, h.plan("plan", priorRaw, configRaw, private))
	h.failOn("apply", applied.Diagnostics)

	again, err := h.plan("plan again", state, configRaw, applied.Private).PlannedState.Unmarshal(h.objectType)
	if err != nil {
		t.Fatal(err)
	}

	if !again.Equal(state) {
		t.Errorf("the plan after the update changes %v to %v", state, again)
	}

	got, err := api.Get(ctx, res, "tenant-root", "demo-md1")
	if err != nil {
		t.Fatal(err)
	}

	return got.Spec
}

func TestKubernetesNodesUpdateDoesNotPinTheTalosDefaults(t *testing.T) {
	t.Parallel()

	read := &client.Application{Name: "demo-md1", Namespace: "tenant-root", Spec: resolvedKubernetesNodesSpec()}

	for name, tt := range map[string]struct {
		configured, imported bool
		want                 map[string]any
	}{
		"nothing configured":                   {want: map[string]any{}},
		"one field configured":                 {configured: true, want: map[string]any{"installerRepository": "registry.example.com/installer"}},
		"nothing configured after an import":   {imported: true, want: map[string]any{}},
		"one field configured after an import": {configured: true, imported: true, want: map[string]any{"installerRepository": "registry.example.com/installer"}},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			talos := types.ObjectNull(k8sNodesTalosObjectType())
			if tt.configured {
				talos = k8sNodesTalos(map[string]attr.Value{"installer_repository": types.StringValue("registry.example.com/installer")})
			}

			prior := &kubernetesNodesResourceModel{}
			prior.Talos = talos

			if !tt.imported {
				prior.ID = types.StringValue("tenant-root/demo-md1")
			}

			if diags := prior.flatten(read); diags.HasError() {
				t.Fatalf("flatten diagnostics: %v", diags)
			}

			if version, _ := prior.Talos.Attributes()[attrVersion].(types.String); version.IsNull() == tt.imported {
				t.Errorf("talos.version in state = %v, imported = %v", version, tt.imported)
			}

			config := withoutKubernetesNodesSpecValues(prior)
			config.Talos = talos
			config.WaitTimeout = types.StringValue("20m")

			if got := updatedPool(t, resolvedKubernetesNodesSpec(), prior, config, nil)["talos"]; !reflect.DeepEqual(got, tt.want) {
				t.Errorf("talos after the update = %v, want %v", got, tt.want)
			}
		})
	}
}

func resolvedKubernetesNodesSpec() map[string]any {
	return map[string]any{
		"cluster": "demo", "storageClass": "replicated", "minReplicas": int64(0), "maxReplicas": int64(10),
		"instanceType": "u1.medium", "diskSize": "20Gi", "roles": []any{}, "resources": map[string]any{}, "gpus": []any{},
		"kubelet":      map[string]any{"evictionHardMemory": "7%", "evictionSoftMemory": "10%"},
		"maxUnhealthy": "50%", "nodeStartupTimeout": "20m", "version": "v1.35", "maxNodeProvisionTime": "30m",
		"readyUnknownTimeout": "5m", "readyFalseTimeout": "10m", "logSerialConsole": false, "network": map[string]any{},
		"routeTable": "", "osImage": map[string]any{}, "substrate": "kubevirt",
		"proxmox": map[string]any{
			"dnsServers": []any{}, "full": false, "network": map[string]any{"bridge": ""}, "pool": "", "storage": "", "templateTags": []any{},
		},
		"talos": map[string]any{
			"version": "v1.13.12", "schematicID": "ce4c9805", "imageFactoryURL": "https://factory.talos.dev",
			"installerRepository": "registry.example.com/installer",
			"imageFactoryCA":      "", "sysctls": map[string]any{}, "registryMirrors": map[string]any{},
		},
	}
}

func TestKubernetesNodesResourceFlatten_KeepsConfiguredEmptyTalosFields(t *testing.T) {
	t.Parallel()

	configured := k8sNodesTalos(map[string]attr.Value{
		"sysctls":          types.MapValueMust(types.StringType, map[string]attr.Value{}),
		"registry_mirrors": jsontypes.NewNormalizedValue(`{}`),
		"image_factory_ca": types.StringValue(""),
	})

	model := kubernetesNodesResourceModel{kubernetesNodesModel: fullKubernetesNodesModel()}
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

func TestKubernetesNodesResourceFlatten_KeepsConfiguredBlockTheServerDrops(t *testing.T) {
	t.Parallel()

	base := fullKubernetesNodesModel()
	base.Talos = k8sNodesTalos(map[string]attr.Value{
		"version":              types.StringNull(),
		"schematic_id":         types.StringNull(),
		"image_factory_url":    types.StringNull(),
		"installer_repository": types.StringValue("airgap.example.com/installer"),
	})

	model := kubernetesNodesResourceModel{kubernetesNodesModel: base}
	model.ID = types.StringValue("tenant-root/demo-md1")

	app := &client.Application{Name: "demo-md1", Namespace: "tenant-root", Spec: fullKubernetesNodesSpec()}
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

// A server that answers a talos block without registryMirrors leaves the field
// null rather than the JSON document "null".
func TestKubernetesNodesFlatten_AbsentRegistryMirrorsStayNull(t *testing.T) {
	t.Parallel()

	app := &client.Application{Name: "demo-md1", Namespace: "tenant-root", Spec: fullKubernetesNodesSpec()}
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

// The API types registryMirrors as an object, so a document of any other shape
// that was unknown at plan time is refused before the request.
func TestKubernetesNodes_RejectsRegistryMirrorsThatAreNotAnObject(t *testing.T) {
	t.Parallel()

	for _, document := range []string{`["ghcr.io"]`, `null`} {
		model := fullKubernetesNodesModel()
		model.Talos = k8sNodesTalos(map[string]attr.Value{"registry_mirrors": jsontypes.NewNormalizedValue(document)})

		_, diags := model.expand(context.Background())
		if len(diags.Errors()) != 1 || diags.Errors()[0].Summary() != "Invalid talos.registry_mirrors" {
			t.Errorf("expand of registry_mirrors %s = %v, want only the registry_mirrors error", document, diags)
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

func configErrors(t *testing.T, typeName string, schema rschema.Schema, config any) []string {
	t.Helper()

	ctx := context.Background()

	value, err := tfprotov6.NewDynamicValue(schema.Type().TerraformType(ctx), modelRaw(ctx, t, schema, config))
	if err != nil {
		t.Fatal(err)
	}

	response, err := providerserver.NewProtocol6(New("test")())().ValidateResourceConfig(ctx,
		&tfprotov6.ValidateResourceConfigRequest{TypeName: typeName, Config: &value})
	if err != nil {
		t.Fatal(err)
	}

	var summaries []string

	for _, diagnostic := range response.Diagnostics {
		if diagnostic.Severity == tfprotov6.DiagnosticSeverityError {
			summaries = append(summaries, diagnostic.Summary)
		}
	}

	return summaries
}

func TestKubernetesNodesConfigurationIsChecked(t *testing.T) {
	t.Parallel()

	for name, tt := range map[string]struct {
		config func(*kubernetesNodesResourceModel)
		valid  bool
	}{
		"nothing optional": {func(*kubernetesNodesResourceModel) {}, true},
		"both resources": {func(config *kubernetesNodesResourceModel) {
			config.Resources = poolBlock(map[string]attr.Value{attrCPU: types.StringValue("2"), attrMemory: types.StringValue("4Gi")}, "resources")
		}, true},
		"cpu alone": {func(config *kubernetesNodesResourceModel) {
			config.Resources = poolBlock(map[string]attr.Value{attrCPU: types.StringValue("2")}, "resources")
		}, false},
		"memory alone": {func(config *kubernetesNodesResourceModel) {
			config.Resources = poolBlock(map[string]attr.Value{attrMemory: types.StringValue("4Gi")}, "resources")
		}, false},
		"empty resources":  {func(config *kubernetesNodesResourceModel) { config.Resources = poolBlock(nil, "resources") }, true},
		"one image source": {func(config *kubernetesNodesResourceModel) { config.OsImage = poolBuiltinImage(nil) }, true},
		"both image sources": {func(config *kubernetesNodesResourceModel) {
			config.OsImage = poolBlock(map[string]attr.Value{
				"builtin": poolBlock(nil, "os_image", "builtin"), "factory": poolBlock(nil, "os_image", "factory"),
			}, "os_image")
		}, false},
		"proxmox workers":   {func(config *kubernetesNodesResourceModel) { config.Substrate = types.StringValue("proxmox") }, true},
		"another substrate": {func(config *kubernetesNodesResourceModel) { config.Substrate = types.StringValue("promox") }, false},
		"a null role": {func(config *kubernetesNodesResourceModel) {
			config.Roles = types.ListValueMust(types.StringType, []attr.Value{types.StringNull()})
		}, false},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			config := &kubernetesNodesResourceModel{WaitForReady: types.BoolValue(false), WaitTimeout: types.StringValue("10m")}
			config.Name, config.Namespace, config.Cluster = types.StringValue("demo-md1"), types.StringValue("tenant-root"), types.StringValue("demo")
			withTypedNullsIn(context.Background(), kubernetesNodesSchema(), &config.kubernetesNodesModel)
			tt.config(config)

			if diagnostics := configErrors(t, "cozystack_kubernetes_nodes", kubernetesNodesSchema(), config); (len(diagnostics) == 0) != tt.valid {
				t.Errorf("diagnostics %v, want valid = %v", diagnostics, tt.valid)
			}
		})
	}
}

func TestKubernetesNodesRouteTableNeedsAPlannedNetwork(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	schema := kubernetesNodesSchema()
	table, vpc := types.StringValue("workers"), poolBlock(map[string]attr.Value{attrName: types.StringValue("demo-vpc")}, "network")
	unnamed := poolBlock(map[string]attr.Value{attrName: types.StringUnknown()}, "network")
	null, unknown := types.ObjectNull(vpc.AttributeTypes(ctx)), types.ObjectUnknown(vpc.AttributeTypes(ctx))

	for name, tt := range map[string]struct {
		table, configuredTable types.String
		network, configured    types.Object
		wantError              bool
	}{
		"a planned network":                          {table, table, vpc, vpc, false},
		"a stored network the configuration omits":   {table, table, vpc, null, false},
		"no network on create":                       {table, table, unknown, null, true},
		"a cleared network name":                     {table, table, unnamed, poolBlock(nil, "network"), true},
		"a cleared network name and a stored table":  {table, types.StringNull(), unnamed, poolBlock(nil, "network"), true},
		"a network name not known yet":               {table, table, unnamed, unnamed, false},
		"a network not known yet":                    {table, table, unknown, unknown, false},
		"an empty table without a network":           {types.StringValue(""), types.StringValue(""), unknown, null, false},
		"a table not known yet":                      {types.StringUnknown(), types.StringUnknown(), unknown, null, false},
		"a stored table without configured networks": {table, types.StringNull(), poolBlock(nil, "network"), null, false},
	} {
		planned, config := storedKubernetesNodes(), storedKubernetesNodes()
		planned.RouteTable, planned.Network = tt.table, tt.network
		config.RouteTable, config.Network = tt.configuredTable, tt.configured

		diags := planned.validatePlan(ctx, tfsdk.Config{Schema: schema, Raw: modelRaw(ctx, t, schema, config)}, tfsdk.State{})
		if diags.HasError() != tt.wantError {
			t.Errorf("%s: diagnostics %v, want error = %v", name, diags, tt.wantError)
		}
	}
}
