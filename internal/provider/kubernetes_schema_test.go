package provider

import (
	"context"
	"encoding/json"
	"maps"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/cozystack/terraform-provider-cozystack/internal/client"
	"github.com/hashicorp/terraform-plugin-framework-jsontypes/jsontypes"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/path"
	rschema "github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"sigs.k8s.io/yaml"
)

func TestKubernetesResourceModelRoundTrip(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	schema := kubernetesSchema()

	state := tfsdk.State{
		Schema: schema,
		Raw:    tftypes.NewValue(schema.Type().TerraformType(ctx), nil),
	}

	in := kubernetesResourceModel{
		kubernetesModel: fullKubernetesModel(),
		WaitForReady:    types.BoolValue(true),
		WaitTimeout:     types.StringValue("15m"),
	}

	in.ID = types.StringValue("tenant-root/cluster")
	in.Ready = types.BoolValue(true)
	in.ChartVersion = types.StringValue("1.6.1")
	in.UID = types.StringValue("6f0b1f9c-0000-4000-8000-000000000000")
	in.Kubeconfig = types.StringNull()

	if diags := state.Set(ctx, &in); diags.HasError() {
		t.Fatalf("state.Set: %v", diags)
	}

	var out kubernetesResourceModel

	if diags := state.Get(ctx, &out); diags.HasError() {
		t.Fatalf("state.Get: %v", diags)
	}

	if out.OIDC.IsNull() || out.ControlPlane.IsNull() {
		t.Errorf("nested blocks lost in the round trip: oidc=%v control_plane=%v", out.OIDC, out.ControlPlane)
	}
}

// The 1.6 servers reject v1.30; advertising it would let a config plan cleanly
// and fail at apply.
func TestKubernetesVersionValidatorRejectsRetiredReleases(t *testing.T) {
	t.Parallel()

	ctx := context.Background()

	attribute, ok := kubernetesSchema().Attributes[attrVersion].(rschema.StringAttribute)
	if !ok {
		t.Fatalf("version attribute is not a string attribute")
	}

	for value, wantError := range map[string]bool{"v1.35": false, "v1.31": false, "v1.30": true} {
		failed := false

		for _, check := range attribute.Validators {
			response := &validator.StringResponse{}
			check.ValidateString(ctx, validator.StringRequest{
				Path:        path.Root(attrVersion),
				ConfigValue: types.StringValue(value),
			}, response)

			if response.Diagnostics.HasError() {
				failed = true
			}
		}

		if failed != wantError {
			t.Errorf("version %q rejected = %v, want %v", value, failed, wantError)
		}
	}
}

// The data source binds the same model to a different schema, and it is the
// surface the documented `data.cozystack_kubernetes.….oidc.mode` output reads.
// A tfsdk tag that names no attribute there fails at runtime, and no
// expand/flatten test would reach it.
func TestKubernetesDataSourceModelRoundTrip(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	schema := kubernetesDataSourceSchema()

	state := tfsdk.State{
		Schema: schema,
		Raw:    tftypes.NewValue(schema.Type().TerraformType(ctx), nil),
	}

	in := fullKubernetesModel()
	in.ID = types.StringValue("tenant-root/cluster")
	in.Ready = types.BoolValue(true)
	in.ChartVersion = types.StringValue("1.6.1")
	in.UID = types.StringValue("6f0b1f9c-0000-4000-8000-000000000000")
	in.Kubeconfig = types.StringNull()

	if diags := state.Set(ctx, &in); diags.HasError() {
		t.Fatalf("state.Set: %v", diags)
	}

	var out kubernetesModel

	if diags := state.Get(ctx, &out); diags.HasError() {
		t.Fatalf("state.Get: %v", diags)
	}

	// The attribute the data-source example publishes as an output.
	oidc, _ := out.OIDC.Attributes()["mode"].(types.String)
	if oidc.ValueString() != "System" {
		t.Errorf("oidc.mode = %q, want System", oidc.ValueString())
	}

	if out.ControlPlane.IsNull() {
		t.Errorf("control_plane lost through the data-source schema: %v", out.ControlPlane)
	}
}

func TestKubernetesNetworkNameValidator(t *testing.T) {
	t.Parallel()

	ctx := context.Background()

	network, ok := kubernetesSchema().Attributes["network"].(rschema.SingleNestedAttribute)
	if !ok {
		t.Fatalf("network is not a single nested attribute")
	}

	attribute, ok := network.Attributes[attrName].(rschema.StringAttribute)
	if !ok {
		t.Fatalf("network.name is not a string attribute")
	}

	for value, wantError := range map[string]bool{
		"vpc-a":                 false,
		"a":                     false,
		strings.Repeat("a", 63): false,
		strings.Repeat("a", 64): true,
		"":                      true,
		"Vpc":                   true,
		"-vpc":                  true,
		"vpc-":                  true,
		"vpc.a":                 true,
	} {
		failed := false

		for _, check := range attribute.Validators {
			response := &validator.StringResponse{}
			check.ValidateString(ctx, validator.StringRequest{
				Path:        path.Root("network").AtName(attrName),
				ConfigValue: types.StringValue(value),
			}, response)

			if response.Diagnostics.HasError() {
				failed = true
			}
		}

		if failed != wantError {
			t.Errorf("network.name %q rejected = %v, want %v", value, failed, wantError)
		}
	}
}

func TestKubernetesEtcdReplicasValidator(t *testing.T) {
	t.Parallel()

	ctx := context.Background()

	etcd, ok := kubernetesSchema().Attributes["etcd"].(rschema.SingleNestedAttribute)
	if !ok {
		t.Fatalf("etcd is not a single nested attribute")
	}

	attribute, ok := etcd.Attributes[attrReplicas].(rschema.Int64Attribute)
	if !ok {
		t.Fatalf("etcd.replicas is not an int64 attribute")
	}

	// The server returns the block on every read, so a create that leaves it
	// unset needs the block computed. The count must be computed too, or core
	// proposes the configuration's null for a block whose prior holds a
	// non-computed child and the plan never converges.
	if !etcd.Computed || !attribute.Computed {
		t.Errorf("etcd computed = %v, etcd.replicas computed = %v, want both", etcd.Computed, attribute.Computed)
	}

	if attribute.Default != nil {
		t.Errorf("etcd.replicas carries a provider default, want the server's read back")
	}

	for value, wantError := range map[int64]bool{0: true, 1: false, 2: true, 3: false, 4: true} {
		failed := false

		for _, check := range attribute.Validators {
			response := &validator.Int64Response{}
			check.ValidateInt64(ctx, validator.Int64Request{
				Path:        path.Root("etcd").AtName(attrReplicas),
				ConfigValue: types.Int64Value(value),
			}, response)

			if response.Diagnostics.HasError() {
				failed = true
			}
		}

		if failed != wantError {
			t.Errorf("etcd.replicas %d rejected = %v, want %v", value, failed, wantError)
		}
	}
}

func storedKubernetes() *kubernetesResourceModel {
	prior := &kubernetesResourceModel{
		kubernetesModel: fullKubernetesModel(),
		WaitForReady:    types.BoolValue(false),
		WaitTimeout:     types.StringValue("10m"),
	}
	prior.UID = types.StringValue("uid-1")
	prior.ChartVersion = types.StringValue("1.0.0")

	return prior
}

func withoutKubernetesSpec(model *kubernetesResourceModel) {
	withoutComputedValues(kubernetesSchema(), &model.kubernetesSpec)
	withTypedNullsIn(context.Background(), kubernetesSchema(), &model.kubernetesModel)
}

func withoutKubernetesSpecValues(prior *kubernetesResourceModel) *kubernetesResourceModel {
	config := *prior
	config.ID, config.UID, config.ChartVersion = types.StringNull(), types.StringNull(), types.StringNull()
	config.Ready = types.BoolNull()
	withoutKubernetesSpec(&config)

	return &config
}

func TestKubernetesRemovedValuesPlanNoChange(t *testing.T) {
	t.Parallel()

	prior := storedKubernetes()
	withoutClassSettings := withoutKubernetesSpecValues(prior)
	withoutClassSettings.Proxmox = requiredClassAttributes()

	for name, config := range map[string]*kubernetesResourceModel{
		"every value": withoutKubernetesSpecValues(prior), "the settings of a storage class": withoutClassSettings,
	} {
		plan, replace := planUpdateReplacing(t, "cozystack_kubernetes", kubernetesSchema(), prior, config)
		if want := modelRaw(context.Background(), t, kubernetesSchema(), prior); !plan.Raw.Equal(want) {
			t.Errorf("%s: planned %v, want the stored object %v", name, plan.Raw, want)
		}

		if len(replace) > 0 {
			t.Errorf("%s: replacement planned for %v", name, replace)
		}
	}
}

func TestKubernetesImmutableAttributesReplace(t *testing.T) {
	t.Parallel()

	network := func(name string) types.Object {
		return clusterBlock(map[string]attr.Value{attrName: types.StringValue(name)}, "network")
	}
	outsideVPC := func(prior *kubernetesResourceModel) { prior.Network = clusterBlock(nil, "network") }
	unchanged := func(*kubernetesResourceModel) {}

	for name, tt := range map[string]struct {
		prior, config func(*kubernetesResourceModel)
		replaces      bool
	}{
		"another storage class":          {unchanged, func(c *kubernetesResourceModel) { c.StorageClass = types.StringValue("replicated") }, true},
		"another substrate":              {unchanged, func(c *kubernetesResourceModel) { c.Substrate = types.StringValue("kubevirt") }, true},
		"another network":                {unchanged, func(c *kubernetesResourceModel) { c.Network = network("vpc-b") }, true},
		"a network on a cluster without": {outsideVPC, func(c *kubernetesResourceModel) { c.Network = network("vpc-a") }, true},
		"a network state was never read with": {
			func(prior *kubernetesResourceModel) {
				prior.Network = types.ObjectNull(prior.Network.AttributeTypes(context.Background()))
			},
			func(c *kubernetesResourceModel) { c.Network = network("vpc-b") }, false,
		},
		"a substrate state was never read with": {
			func(prior *kubernetesResourceModel) { prior.Substrate = types.StringNull() },
			func(c *kubernetesResourceModel) { c.Substrate = types.StringValue("kubevirt") }, false,
		},
		"a network not known yet": {unchanged, func(c *kubernetesResourceModel) {
			c.Network = types.ObjectUnknown(c.Network.AttributeTypes(context.Background()))
		}, true},
		"a network not known yet that state was never read with": {
			func(prior *kubernetesResourceModel) {
				prior.Network = types.ObjectNull(prior.Network.AttributeTypes(context.Background()))
			},
			func(c *kubernetesResourceModel) {
				c.Network = types.ObjectUnknown(c.Network.AttributeTypes(context.Background()))
			}, false,
		},
		"a network name not known yet": {unchanged, func(c *kubernetesResourceModel) {
			c.Network = clusterBlock(map[string]attr.Value{attrName: types.StringUnknown()}, "network")
		}, true},
		"a substrate not known yet":       {unchanged, func(c *kubernetesResourceModel) { c.Substrate = types.StringUnknown() }, true},
		"a storage class not known yet":   {unchanged, func(c *kubernetesResourceModel) { c.StorageClass = types.StringUnknown() }, true},
		"no network on a cluster without": {outsideVPC, func(c *kubernetesResourceModel) { c.Version = types.StringValue("v1.35") }, false},
		"the stored values": {unchanged, func(c *kubernetesResourceModel) {
			c.StorageClass, c.Substrate, c.Network = types.StringValue("local"), types.StringValue("proxmox"), network("vpc-a")
		}, false},
	} {
		prior := storedKubernetes()
		tt.prior(prior)
		config := withoutKubernetesSpecValues(prior)
		tt.config(config)

		_, replace := planUpdateReplacing(t, "cozystack_kubernetes", kubernetesSchema(), prior, config)
		if replaces := len(replace) > 0; replaces != tt.replaces {
			t.Errorf("%s: replaces = %v, want %v", name, replaces, tt.replaces)
		}
	}
}

func TestKubernetesUpdateWritesTheLiveSpec(t *testing.T) {
	t.Parallel()

	unchanged := func(*kubernetesResourceModel) {}
	otherChange := func(config *kubernetesResourceModel) { config.WaitTimeout = types.StringValue("20m") }
	emptyResources := func(names ...string) types.Object {
		return clusterBlock(map[string]attr.Value{"resources": clusterBlock(nil, append(names, "resources")...)}, names...)
	}
	emptyControlPlane := func(config *kubernetesResourceModel) {
		config.ControlPlane = clusterBlock(map[string]attr.Value{
			"api_server": emptyResources("control_plane", "api_server"), "controller_manager": emptyResources("control_plane", "controller_manager"),
			"konnectivity": clusterBlock(map[string]attr.Value{"server": emptyResources("control_plane", "konnectivity", "server")}, "control_plane", "konnectivity"),
			"scheduler":    emptyResources("control_plane", "scheduler"),
		}, "control_plane")
	}
	documents := types.ListValueMust(jsontypes.NormalizedType{}, nil)
	withoutClassSettings := func(config *kubernetesResourceModel) { config.Proxmox = requiredClassAttributes() }

	for name, tt := range map[string]struct {
		prior, config func(*kubernetesResourceModel)
		unrecorded    bool
		want          func(spec map[string]any)
	}{
		"the configuration leaves everything out of an imported cluster": {unchanged, otherChange, true, func(map[string]any) {}},
		"the configuration leaves everything out":                        {unchanged, otherChange, false, func(map[string]any) {}},
		"state lacks the spec":                                           {withoutKubernetesSpec, otherChange, true, func(map[string]any) {}},
		"state holds the api server arguments alone": {
			func(prior *kubernetesResourceModel) {
				withoutKubernetesSpec(prior)
				prior.ControlPlane = clusterBlock(map[string]attr.Value{
					"api_server": clusterBlock(map[string]attr.Value{
						"extra_args": stringList("--v=2", "--requestheader-uid-headers=X-Remote-Uid"),
					}, "control_plane", "api_server"),
				}, "control_plane")
				prior.Version, prior.StorageClass, prior.Host = types.StringValue("v1.34"), types.StringValue("local"), types.StringValue("cluster.example.com")
			},
			otherChange, true, func(map[string]any) {},
		},
		"the configuration changes one value of each block": {
			unchanged,
			func(config *kubernetesResourceModel) {
				config.Addons = clusterBlock(map[string]attr.Value{
					"velero": clusterBlock(map[string]attr.Value{attrEnabled: types.BoolValue(false)}, "addons", "velero"),
				}, "addons")
				config.ControlPlane = clusterBlock(map[string]attr.Value{attrReplicas: types.Int64Value(1)}, "control_plane")
				config.Etcd = clusterBlock(map[string]attr.Value{attrReplicas: types.Int64Value(3)}, "etcd")
				config.Proxmox = clusterBlock(map[string]attr.Value{"insecure": types.BoolValue(false)}, "proxmox")
			}, true,
			func(spec map[string]any) {
				spec["addons"].(map[string]any)["velero"].(map[string]any)["enabled"] = false
				spec["controlPlane"].(map[string]any)["replicas"] = int64(1)
				spec["etcd"].(map[string]any)["replicas"] = int64(3)
				spec["proxmox"].(map[string]any)["insecure"] = false
			},
		},
		"the configuration empties the resources": {
			unchanged, emptyControlPlane, false, withoutResources,
		},
		"the configuration empties the resources of an imported cluster": {
			unchanged, func(config *kubernetesResourceModel) { otherChange(config); emptyControlPlane(config) }, true, func(map[string]any) {},
		},
		"the configuration removes the settings of a storage class and empties the resources": {
			unchanged, func(config *kubernetesResourceModel) { withoutClassSettings(config); emptyControlPlane(config) }, false, withoutResources,
		},
		"the configuration removes the settings of a storage class and changes another attribute": {
			unchanged, func(config *kubernetesResourceModel) { withoutClassSettings(config); otherChange(config) }, false,
			func(spec map[string]any) {
				spec["proxmox"].(map[string]any)["csi"].(map[string]any)["storageClasses"].([]any)[0] = map[string]any{"name": "fast", "storage": "local-zfs"}
			},
		},
		"the configuration empties the lists, the host and the values": {
			unchanged,
			func(config *kubernetesResourceModel) {
				config.Host = types.StringValue("")
				config.Addons = clusterBlock(map[string]attr.Value{
					"cilium": clusterBlock(map[string]attr.Value{"values_override": sensitiveJSON{jsontypes.NewNormalizedValue("{}")}}, "addons", "cilium"),
				}, "addons")
				config.ControlPlane = clusterBlock(map[string]attr.Value{
					"api_server": clusterBlock(map[string]attr.Value{
						"admission_controllers": stringList(), "extra_args": stringList(), "extra_volumes": documents, "extra_volume_mounts": documents,
					}, "control_plane", "api_server"),
				}, "control_plane")
			}, true,
			func(spec map[string]any) {
				spec["host"] = ""
				spec["addons"].(map[string]any)["cilium"] = map[string]any{"valuesOverride": map[string]any{}}

				apiServer := spec["controlPlane"].(map[string]any)["apiServer"].(map[string]any)
				for _, key := range []string{"admissionControllers", "extraArgs", "extraVolumes", "extraVolumeMounts"} {
					apiServer[key] = []any{}
				}
			},
		},
		"the configuration removes the oidc block": {
			unchanged,
			func(config *kubernetesResourceModel) { config.OIDC = types.ObjectNull(k8sOIDCObjectType()) }, false,
			func(spec map[string]any) { delete(spec, "oidc") },
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			prior := storedKubernetes()
			config := withoutKubernetesSpecValues(prior)

			var private []byte
			if !tt.unrecorded {
				private = recordedConfiguration(t, kubernetesSchema(), prior)
			}

			tt.prior(prior)
			tt.config(config)

			want := fullKubernetesSpec()
			tt.want(want)

			if got := updatedCluster(t, prior, config, private); !reflect.DeepEqual(got, want) {
				t.Errorf("spec after update = %v, want %v", got, want)
			}
		})
	}
}

func withoutResources(spec map[string]any) {
	controlPlane := spec["controlPlane"].(map[string]any)
	for _, component := range []any{
		controlPlane["apiServer"], controlPlane["controllerManager"], controlPlane["konnectivity"].(map[string]any)["server"], controlPlane["scheduler"],
	} {
		component.(map[string]any)["resources"] = map[string]any{}
	}
}

// requiredClassAttributes configures the StorageClasses of fullKubernetesSpec
// by their required attributes alone.
func requiredClassAttributes() types.Object {
	classes, _ := clusterBlock(nil, "proxmox", "csi").AttributeTypes(context.Background())["storage_classes"].(types.ListType)
	elementType, _ := classes.ElemType.(types.ObjectType)
	class := func(name, storage string) attr.Value {
		return objectWithNulls(elementType, map[string]attr.Value{attrName: types.StringValue(name), "storage": types.StringValue(storage)})
	}

	return clusterBlock(map[string]attr.Value{"csi": clusterBlock(map[string]attr.Value{
		"storage_classes": types.ListValueMust(elementType, []attr.Value{class("fast", "local-zfs"), class("slow", "nfs")}),
	}, "proxmox", "csi")}, "proxmox")
}

func TestKubernetesUpdateComparesUnreadImmutables(t *testing.T) {
	t.Parallel()

	schema := kubernetesSchema()
	substrate := func(value string) func(*kubernetesResourceModel) {
		return func(config *kubernetesResourceModel) { config.Substrate = types.StringValue(value) }
	}
	network := func(name string) func(*kubernetesResourceModel) {
		return func(config *kubernetesResourceModel) {
			config.Network = clusterBlock(map[string]attr.Value{attrName: types.StringValue(name)}, "network")
		}
	}

	for name, tt := range map[string]struct {
		config func(*kubernetesResourceModel)
		live   map[string]any
		names  string
	}{
		"the live substrate": {substrate("proxmox"), map[string]any{"name": "vpc-a"}, ""},
		"another substrate":  {substrate("kubevirt"), map[string]any{"name": "vpc-a"}, "substrate"},
		"the live network":   {network("vpc-a"), map[string]any{"name": "vpc-a"}, ""},
		"another network":    {network("vpc-b"), map[string]any{"name": "vpc-a"}, "network.name"},
		"a first network":    {network("vpc-b"), map[string]any{}, "network.name"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			ctx := context.Background()
			spec := fullKubernetesSpec()
			spec["network"] = tt.live

			res := client.KubernetesResource()
			api := applicationClient(res, "cluster", spec)
			h := newKindServer(t, "cozystack_kubernetes", schema, api,
				newAppResource[kubernetesResourceModel, *kubernetesResourceModel](res, "kubernetes", kubernetesSchema))

			prior := storedKubernetes()
			prior.Substrate, prior.Network = types.StringNull(), types.ObjectNull(prior.Network.AttributeTypes(ctx))
			config := withoutKubernetesSpecValues(prior)
			tt.config(config)

			priorRaw, configRaw := modelRaw(ctx, t, schema, prior), modelRaw(ctx, t, schema, config)
			applied, _, _ := h.applyUnchecked(priorRaw, configRaw, h.plan("plan", priorRaw, configRaw, nil))

			if tt.names == "" {
				h.failOn("apply", applied.Diagnostics)
			} else if len(applied.Diagnostics) != 1 || !strings.Contains(applied.Diagnostics[0].Detail, " "+tt.names+": "+errLiveValueNotRefreshed.Error()) {
				t.Errorf("diagnostics = %v, want one that names %s", applied.Diagnostics, tt.names)
			}

			got, err := api.Get(ctx, res, "tenant-root", "cluster")
			if err != nil {
				t.Fatal(err)
			}

			if live := []any{got.Spec["substrate"], got.Spec["network"]}; !reflect.DeepEqual(live, []any{"proxmox", any(tt.live)}) {
				t.Errorf("substrate and network after the update = %v", live)
			}
		})
	}
}

func updatedCluster(t *testing.T, prior, config *kubernetesResourceModel, private []byte) map[string]any {
	t.Helper()

	ctx := context.Background()
	res := client.KubernetesResource()
	api := applicationClient(res, "cluster", fullKubernetesSpec())
	h := newKindServer(t, "cozystack_kubernetes", kubernetesSchema(), api,
		newAppResource[kubernetesResourceModel, *kubernetesResourceModel](res, "kubernetes", kubernetesSchema))

	priorRaw, configRaw := modelRaw(ctx, t, h.schema, prior), modelRaw(ctx, t, h.schema, config)

	applied, state := h.apply(priorRaw, configRaw, h.plan("plan", priorRaw, configRaw, private))
	h.failOn("apply", applied.Diagnostics)

	again, err := h.plan("plan again", state, configRaw, applied.Private).PlannedState.Unmarshal(h.objectType)
	if err != nil {
		t.Fatal(err)
	}

	if !again.Equal(state) {
		t.Errorf("the plan after the update changes %v to %v", state, again)
	}

	got, err := api.Get(ctx, res, "tenant-root", "cluster")
	if err != nil {
		t.Fatal(err)
	}

	return got.Spec
}

func TestKubernetesConfigurationIsChecked(t *testing.T) {
	t.Parallel()

	str := types.StringValue
	apiServer := func(values map[string]attr.Value) func(*kubernetesResourceModel) {
		return func(config *kubernetesResourceModel) {
			config.ControlPlane = clusterBlock(map[string]attr.Value{"api_server": clusterBlock(values, "control_plane", "api_server")}, "control_plane")
		}
	}
	documents := func(elements ...attr.Value) attr.Value {
		return types.ListValueMust(jsontypes.NormalizedType{}, elements)
	}
	nullItem := types.ListValueMust(types.StringType, []attr.Value{types.StringNull()})
	csi := func(values map[string]attr.Value) func(*kubernetesResourceModel) {
		return func(config *kubernetesResourceModel) {
			classes, _ := clusterBlock(nil, "proxmox", "csi").AttributeTypes(context.Background())["storage_classes"].(types.ListType)
			elementType, _ := classes.ElemType.(types.ObjectType)

			element := map[string]attr.Value{"name": str("fast"), "storage": str("nfs"), "fstype": types.StringNull(), "reclaim_policy": types.StringNull(), "ssd": types.BoolNull()}
			maps.Copy(element, values)

			config.Proxmox = clusterBlock(map[string]attr.Value{"csi": clusterBlock(map[string]attr.Value{
				"storage_classes": types.ListValueMust(elementType, []attr.Value{types.ObjectValueMust(elementType.AttrTypes, element)}),
			}, "proxmox", "csi")}, "proxmox")
		}
	}
	values := func(document string) func(*kubernetesResourceModel) {
		return func(config *kubernetesResourceModel) {
			config.Addons = clusterBlock(map[string]attr.Value{"velero": clusterBlock(map[string]attr.Value{
				"values_override": sensitiveJSON{jsontypes.NewNormalizedValue(document)},
			}, "addons", "velero")}, "addons")
		}
	}

	for name, tt := range map[string]struct {
		config func(*kubernetesResourceModel)
		valid  bool
	}{
		"nothing optional":          {func(*kubernetesResourceModel) {}, true},
		"an empty network":          {func(c *kubernetesResourceModel) { c.Network = clusterBlock(nil, "network") }, false},
		"kubevirt":                  {func(c *kubernetesResourceModel) { c.Substrate = str("kubevirt") }, true},
		"another substrate":         {func(c *kubernetesResourceModel) { c.Substrate = str("vsphere") }, false},
		"api server arguments":      {apiServer(map[string]attr.Value{"extra_args": stringList("--v=2")}), true},
		"a null argument":           {apiServer(map[string]attr.Value{"extra_args": nullItem}), false},
		"an admission plugin":       {apiServer(map[string]attr.Value{"admission_controllers": stringList("PodSecurity")}), true},
		"a null plugin":             {apiServer(map[string]attr.Value{"admission_controllers": nullItem}), false},
		"an unknown plugin":         {apiServer(map[string]attr.Value{"admission_controllers": stringList("Pods")}), false},
		"a volume":                  {apiServer(map[string]attr.Value{"extra_volumes": documents(jsontypes.NewNormalizedValue(`{"name":"a"}`))}), true},
		"a volume of another type":  {apiServer(map[string]attr.Value{"extra_volumes": documents(jsontypes.NewNormalizedValue(`"a"`))}), false},
		"a null volume":             {apiServer(map[string]attr.Value{"extra_volumes": documents(jsontypes.NewNormalizedNull())}), false},
		"a null mount":              {apiServer(map[string]attr.Value{"extra_volume_mounts": documents(jsontypes.NewNormalizedNull())}), false},
		"a mount of another type":   {apiServer(map[string]attr.Value{"extra_volume_mounts": documents(jsontypes.NewNormalizedValue(`[]`))}), false},
		"a storage class":           {csi(nil), true},
		"a storage class on xfs":    {csi(map[string]attr.Value{"fstype": str("xfs"), "reclaim_policy": str("Retain")}), true},
		"another filesystem":        {csi(map[string]attr.Value{"fstype": str("btrfs")}), false},
		"another reclaim policy":    {csi(map[string]attr.Value{"reclaim_policy": str("Recycle")}), false},
		"a class without a storage": {csi(map[string]attr.Value{"storage": types.StringNull()}), false},
		"helm values":               {values(`{"a":1}`), true},
		"helm values in a list":     {values(`[1]`), false},
		"a null address type": {func(c *kubernetesResourceModel) {
			c.ControlPlane = clusterBlock(map[string]attr.Value{"kubelet": clusterBlock(map[string]attr.Value{
				"preferred_address_types": nullItem,
			}, "control_plane", "kubelet")}, "control_plane")
		}, false},
		"a repeated address type": {func(c *kubernetesResourceModel) {
			c.ControlPlane = clusterBlock(map[string]attr.Value{"kubelet": clusterBlock(map[string]attr.Value{
				"preferred_address_types": stringList("Hostname", "Hostname"),
			}, "control_plane", "kubelet")}, "control_plane")
		}, false},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			config := &kubernetesResourceModel{WaitForReady: types.BoolValue(false), WaitTimeout: str("10m")}
			config.Name, config.Namespace = str("cluster"), str("tenant-root")
			withTypedNullsIn(context.Background(), kubernetesSchema(), &config.kubernetesModel)
			tt.config(config)

			if diagnostics := configErrors(t, "cozystack_kubernetes", kubernetesSchema(), config); (len(diagnostics) == 0) != tt.valid {
				t.Errorf("diagnostics %v, want valid = %v", diagnostics, tt.valid)
			}
		})
	}
}

func defaultOIDC() map[string]any {
	return map[string]any{
		"mode": "None", "users": []any{},
		"customConfig": map[string]any{"config": "", "secretRef": map[string]any{"name": ""}},
	}
}

func oidcWith(key string, value any) map[string]any {
	oidc := defaultOIDC()
	oidc[key] = value

	return oidc
}

func oidcUsers() []any {
	return []any{map[string]any{"email": "operator@example.test", "role": "admin"}}
}

func newClusterServer(t *testing.T, oidc map[string]any) (*kindServer, *client.Client) {
	t.Helper()

	res := client.KubernetesResource()
	api := applicationClient(res, "cluster", map[string]any{"oidc": oidc})

	return newKindServer(t, "cozystack_kubernetes", kubernetesSchema(), api,
		newAppResource[kubernetesResourceModel, *kubernetesResourceModel](res, "kubernetes", kubernetesSchema)), api
}

func clusterSpec(t *testing.T, api *client.Client) map[string]any {
	t.Helper()

	got, err := api.Get(context.Background(), client.KubernetesResource(), "tenant-root", "cluster")
	if err != nil {
		t.Fatal(err)
	}

	return got.Spec
}

func withRawAttribute(t *testing.T, object tftypes.Value, name string, value tftypes.Value) tftypes.Value {
	t.Helper()

	var values map[string]tftypes.Value
	if err := object.As(&values); err != nil {
		t.Fatal(err)
	}

	values = maps.Clone(values)
	values[name] = value

	return tftypes.NewValue(object.Type(), values)
}

func TestKubernetesPlanShowsTheRemovalOfUnconfiguredOIDC(t *testing.T) {
	t.Parallel()

	unset := tftypes.NewValue(types.ObjectType{AttrTypes: k8sOIDCObjectType()}.TerraformType(context.Background()), nil)

	for name, oidc := range map[string]map[string]any{
		"users":       oidcWith("users", oidcUsers()),
		"mode":        oidcWith("mode", "System"),
		"config":      oidcWith("customConfig", map[string]any{"config": "kind: AuthenticationConfiguration\n", "secretRef": map[string]any{"name": ""}}),
		"secret name": oidcWith("customConfig", map[string]any{"config": "", "secretRef": map[string]any{"name": "tenant-authentication-config"}}),
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			h, api := newClusterServer(t, oidc)
			state := h.read("cluster")
			if rawAttribute(t, state, attrOIDC).IsNull() {
				t.Fatal("oidc is null in state, so no plan can show its removal")
			}

			config := withRawAttribute(t, h.unrelatedChange(state, true), "wait_timeout", rawAttribute(t, state, "wait_timeout"))
			config = withRawAttribute(t, config, attrOIDC, unset)

			applied, after := h.apply(state, config, h.plan("plan", state, config, nil))
			h.failOn("apply", applied.Diagnostics)

			if left := rawAttribute(t, after, attrOIDC); !left.IsNull() {
				t.Errorf("oidc after the removal = %v, want null", left)
			}

			if left, ok := clusterSpec(t, api)[attrOIDC]; ok {
				t.Errorf("spec.oidc after the removal = %v, want the key left out", left)
			}
		})
	}
}

type apiSchema struct {
	Default    any                  `json:"default"`
	Properties map[string]apiSchema `json:"properties"`
}

func (s apiSchema) filled() any {
	object, ok := s.Default.(map[string]any)
	if !ok {
		return s.Default
	}

	for name, property := range s.Properties {
		if value := property.filled(); object[name] == nil && value != nil {
			object[name] = value
		}
	}

	return object
}

// A default that state would hold as a value plans its removal after every
// apply, since the API fills it in again.
func TestKubernetesOIDCDefaultsAreTheAPIDefaults(t *testing.T) {
	t.Parallel()

	paths, err := filepath.Glob("../../tools/schemagen/definitions/*/kubernetes.yaml")
	if err != nil || len(paths) == 0 {
		t.Fatalf("definitions = %v: %v", paths, err)
	}

	for _, file := range paths {
		content, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}

		var definition map[string]any

		err = yaml.Unmarshal(content, &definition)
		if err != nil {
			t.Fatal(err)
		}

		document, _, err := unstructured.NestedString(definition, "spec", "application", "openAPISchema")
		if err != nil {
			t.Fatal(err)
		}

		var schema apiSchema

		err = json.Unmarshal([]byte(document), &schema)
		if err != nil {
			t.Fatal(err)
		}

		if got := schema.Properties[attrOIDC].filled(); !reflect.DeepEqual(got, defaultOIDC()) {
			t.Errorf("%s: the API fills oidc with %v, want %v", file, got, defaultOIDC())
		}
	}
}

func TestKubernetesDefaultOIDCStaysOutOfThePlan(t *testing.T) {
	t.Parallel()

	h, _ := newClusterServer(t, defaultOIDC())
	state := h.read("cluster")

	if oidc := rawAttribute(t, state, attrOIDC); !oidc.IsNull() {
		t.Errorf("oidc in state = %v, want null", oidc)
	}

	config := h.unrelatedChange(state, true)

	applied, _ := h.apply(state, config, h.plan("plan", state, config, nil))
	h.failOn("apply", applied.Diagnostics)
}

// State read before the server got the value, as with -refresh=false.
func TestKubernetesUpdateKeepsOIDCThatThePlanDidNotShow(t *testing.T) {
	t.Parallel()

	oidcType := types.ObjectType{AttrTypes: k8sOIDCObjectType()}.TerraformType(context.Background())

	configured := func(mode string) tftypes.Value {
		oidc := types.ObjectValueMust(k8sOIDCObjectType(), map[string]attr.Value{
			"mode": types.StringValue(mode), "users": types.ListNull(types.ObjectType{AttrTypes: k8sOIDCUserObjectType()}),
			"custom_config": types.ObjectNull(k8sOIDCCustomConfigObjectType()),
		})

		raw, err := oidc.ToTerraformValue(context.Background())
		if err != nil {
			t.Fatal(err)
		}

		return raw
	}
	unset := tftypes.NewValue(oidcType, nil)
	secretName := map[string]any{"config": "", "secretRef": map[string]any{"name": "tenant-authentication-config"}}

	for name, tt := range map[string]struct {
		state, config tftypes.Value
		live          map[string]any
		names         string
	}{
		"nothing configured":                       {unset, unset, oidcWith("users", oidcUsers()), "oidc"},
		"the configuration adds the mode":          {unset, configured("System"), oidcWith("users", oidcUsers()), "oidc.users"},
		"the configuration keeps the mode":         {configured("System"), configured("System"), oidcWith("customConfig", secretName), "oidc.custom_config"},
		"the configuration changes the shown mode": {configured("None"), configured("System"), defaultOIDC(), ""},
		"the configuration removes the block":      {configured("System"), unset, oidcWith("users", oidcUsers()), "oidc.users"},
		"the configuration adds the live mode":     {unset, configured("System"), oidcWith("mode", "System"), ""},
		"the plan shows the removal of the block":  {configured("System"), unset, oidcWith("mode", "System"), ""},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			h, api := newClusterServer(t, tt.live)
			empty, _ := newClusterServer(t, defaultOIDC())
			state := withRawAttribute(t, empty.read("cluster"), attrOIDC, tt.state)
			config := withRawAttribute(t, h.unrelatedChange(state, true), attrOIDC, tt.config)

			applied, _, _ := h.applyUnchecked(state, config, h.plan("plan", state, config, nil))

			if tt.names == "" {
				h.failOn("apply", applied.Diagnostics)

				return
			}

			if len(applied.Diagnostics) != 1 {
				t.Fatalf("%d diagnostics, want one", len(applied.Diagnostics))
			}

			if detail, want := applied.Diagnostics[0].Detail, " "+tt.names+": "+errLiveValueNotRefreshed.Error(); !strings.Contains(detail, want) {
				t.Errorf("error = %q, want %q in it", detail, want)
			}

			if got, want := clusterSpec(t, api), map[string]any{"oidc": tt.live}; !reflect.DeepEqual(got, want) {
				t.Errorf("spec after the refused update = %v, want %v", got, want)
			}
		})
	}
}

func TestKubernetesCreateKeepsThePlannedOIDC(t *testing.T) {
	t.Parallel()

	model := kubernetesResourceModel{}
	model.Ready = types.BoolUnknown()
	model.OIDC = types.ObjectValueMust(k8sOIDCObjectType(), map[string]attr.Value{
		"mode": types.StringValue("System"), "users": types.ListNull(types.ObjectType{AttrTypes: k8sOIDCUserObjectType()}),
		"custom_config": types.ObjectNull(k8sOIDCCustomConfigObjectType()),
	})
	planned := model.OIDC

	oidc := oidcWith("users", oidcUsers())
	oidc["mode"] = "System"

	if diags := model.flatten(&client.Application{Name: "cluster", Namespace: "tenant-root", Spec: map[string]any{"oidc": oidc}}); diags.HasError() {
		t.Fatal(diags)
	}

	if !model.OIDC.Equal(planned) {
		t.Errorf("oidc after the create = %v, want the planned %v", model.OIDC, planned)
	}
}
