package provider

import (
	"context"
	"reflect"
	"strings"
	"testing"

	"github.com/cozystack/cozystack/api/apps/v1alpha1/tcpbalancer"
	"github.com/cozystack/terraform-provider-cozystack/internal/client"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/providerserver"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tfprotov6"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/runtime/schema"
	dynamicfake "k8s.io/client-go/dynamic/fake"
	k8stesting "k8s.io/client-go/testing"
)

func tcpbalancerBlock(values map[string]attr.Value, names ...string) types.Object {
	return schemaBlock(tcpbalancerSchema(), values, names...)
}

func fullTCPBalancerModel() tcpbalancerModel {
	model := tcpbalancerModel{
		Name:            types.StringValue("lb"),
		Namespace:       types.StringValue("tenant-root"),
		SchedulingClass: types.StringValue("gpu-west"),
		tcpbalancerSpec: tcpbalancerSpec{
			Replicas: types.Int64Value(2),
			Resources: tcpbalancerBlock(map[string]attr.Value{
				"cpu": types.StringValue("500m"), "memory": types.StringValue("512Mi"),
			}, "resources"),
			ResourcesPreset: types.StringValue("t1.nano"),
			External:        types.BoolValue(false),
			WhitelistHTTP:   types.BoolValue(true),
			Whitelist:       types.ListValueMust(types.StringType, []attr.Value{types.StringValue("192.0.2.0/24")}),
			HTTPAndHTTPS: tcpbalancerBlock(map[string]attr.Value{
				"endpoints": types.ListValueMust(types.StringType, []attr.Value{types.StringValue("192.0.2.10")}),
				"mode":      types.StringValue("tcp-with-proxy"),
				"target_ports": tcpbalancerBlock(map[string]attr.Value{
					"http": types.Int64Value(8080), "https": types.Int64Value(8443),
				}, "http_and_https", "target_ports"),
			}, "http_and_https"),
			KubernetesAndTalos: tcpbalancerBlock(map[string]attr.Value{
				"endpoints": types.ListValueMust(types.StringType, []attr.Value{types.StringValue("192.0.2.11")}),
				"mode":      types.StringValue("tcp-with-proxy"),
			}, "kubernetes_and_talos"),
		},
	}
	withTypedNulls(context.Background(), &model)

	return model
}

func withTypedNulls(ctx context.Context, model *tcpbalancerModel) {
	withTypedNullsIn(ctx, tcpbalancerSchema(), model)
}

func fullTCPBalancerSpec() map[string]any {
	return map[string]any{
		"replicas":        int64(2),
		"resources":       map[string]any{"cpu": "500m", "memory": "512Mi"},
		"resourcesPreset": "t1.nano",
		"external":        false,
		"whitelistHTTP":   true,
		"whitelist":       []any{"192.0.2.0/24"},
		"httpAndHttps": map[string]any{
			"endpoints":   []any{"192.0.2.10"},
			"mode":        "tcp-with-proxy",
			"targetPorts": map[string]any{"http": int64(8080), "https": int64(8443)},
		},
		"kubernetesAndTalos": map[string]any{"endpoints": []any{"192.0.2.11"}, "mode": "tcp-with-proxy"},
		"schedulingClass":    "gpu-west",
	}
}

func TestTCPBalancerExpand(t *testing.T) {
	t.Parallel()

	model := fullTCPBalancerModel()

	got, diags := model.expand(context.Background())
	if diags.HasError() {
		t.Fatalf("expand diagnostics: %v", diags)
	}

	if want := fullTCPBalancerSpec(); !reflect.DeepEqual(got.Spec, want) {
		t.Errorf("spec = %#v, want %#v", got.Spec, want)
	}
}

func TestTCPBalancerFlatten_RoundTrip(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	want := fullTCPBalancerModel()

	var model tcpbalancerModel

	app := &client.Application{Name: "lb", Namespace: "tenant-root", Spec: fullTCPBalancerSpec()}
	if diags := model.flatten(app); diags.HasError() {
		t.Fatalf("flatten diagnostics: %v", diags)
	}

	if !model.SchedulingClass.Equal(want.SchedulingClass) {
		t.Errorf("scheduling_class = %v, want %v", model.SchedulingClass, want.SchedulingClass)
	}

	got, diags := model.expand(ctx)
	if diags.HasError() {
		t.Fatalf("expand diagnostics: %v", diags)
	}

	if !reflect.DeepEqual(got.Spec, app.Spec) {
		t.Errorf("spec after a round trip = %#v, want %#v", got.Spec, app.Spec)
	}
}

func TestTCPBalancerFlattenReportsAValueOfAnotherType(t *testing.T) {
	t.Parallel()

	var model tcpbalancerModel

	app := &client.Application{Name: "lb", Namespace: "tenant-root", Spec: map[string]any{"replicas": "two"}}
	if diags := model.flatten(app); !diags.HasError() {
		t.Errorf("no error for replicas %q", "two")
	}
}

func TestTCPBalancerExpandKeysMatchConfigSpec(t *testing.T) {
	t.Parallel()

	model := fullTCPBalancerModel()

	got, diags := model.expand(context.Background())
	if diags.HasError() {
		t.Fatalf("expand diagnostics: %v", diags)
	}

	assertManagedKeys(t, got.Spec, client.TCPBalancerResource())
	// The chart reads this key, ConfigSpec does not declare it.
	delete(got.Spec, "kubernetesAndTalos")
	assertSpecCoverage(t, got.Spec, tcpbalancer.ConfigSpec{})
}

func storedTCPBalancer() *tcpbalancerResourceModel {
	prior := &tcpbalancerResourceModel{
		tcpbalancerModel: fullTCPBalancerModel(),
		WaitForReady:     types.BoolValue(false),
		WaitTimeout:      types.StringValue("10m"),
	}
	prior.ID = types.StringValue("tenant-root/lb")
	prior.Ready = types.BoolValue(true)
	prior.ChartVersion = types.StringValue("1.0.0")
	prior.UID = types.StringValue("uid-1")

	return prior
}

// withoutSpecValues is the stored object's configuration after every computed
// generated spec attribute is removed from it.
func withoutSpecValues(prior *tcpbalancerResourceModel) *tcpbalancerResourceModel {
	config := *prior
	config.ID, config.UID, config.ChartVersion = types.StringNull(), types.StringNull(), types.StringNull()
	config.Ready = types.BoolNull()

	withoutComputedValues(tcpbalancerSchema(), &config.tcpbalancerSpec)
	withTypedNulls(context.Background(), &config.tcpbalancerModel)

	return &config
}

func TestTCPBalancerRemovedValuesPlanNoChange(t *testing.T) {
	t.Parallel()

	prior := storedTCPBalancer()

	plan, replace := planUpdateReplacing(t, "cozystack_tcpbalancer", tcpbalancerSchema(), prior, withoutSpecValues(prior))

	if want := modelRaw(context.Background(), t, tcpbalancerSchema(), prior); !plan.Raw.Equal(want) {
		t.Errorf("planned %v, want the stored object %v", plan.Raw, want)
	}

	if len(replace) > 0 {
		t.Errorf("replacement planned for %v", replace)
	}
}

func TestTCPBalancerUpdateSendsTheStoredValues(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	prior := storedTCPBalancer()
	config := withoutSpecValues(prior)
	config.WaitTimeout = types.StringValue("20m")

	var planned tcpbalancerResourceModel
	if diags := planUpdate(t, "cozystack_tcpbalancer", tcpbalancerSchema(), prior, config).Get(ctx, &planned); diags.HasError() {
		t.Fatalf("plan.Get: %v", diags)
	}

	app, diags := planned.expand(ctx)
	if diags.HasError() {
		t.Fatalf("expand: %v", diags)
	}

	if want := fullTCPBalancerSpec(); !reflect.DeepEqual(app.Spec, want) {
		t.Errorf("spec = %#v, want the stored values %#v", app.Spec, want)
	}
}

func recordedFor(t *testing.T, stored *tcpbalancerResourceModel) []byte {
	t.Helper()

	return recordedConfiguration(t, tcpbalancerSchema(), stored)
}

func TestTCPBalancerConfiguredBlocksOnUpdate(t *testing.T) {
	t.Parallel()

	for name, otherChange := range map[string]bool{"nothing else changes": false, "another attribute changes": true} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			ctx := context.Background()
			prior := storedTCPBalancer()
			config := withoutSpecValues(prior)
			withBlocksLeftOut(tcpbalancerSchema(), &config.tcpbalancerSpec, &prior.tcpbalancerSpec)

			if otherChange {
				config.WaitTimeout = types.StringValue("20m")
			}

			private := recordedFor(t, prior)

			plan, _ := planUpdateWithPrivate(t, "cozystack_tcpbalancer", tcpbalancerSchema(), prior, config, private)
			if plan.Raw.Equal(modelRaw(ctx, t, tcpbalancerSchema(), prior)) {
				t.Fatal("no update planned")
			}

			var planned tcpbalancerResourceModel
			if diags := plan.Get(ctx, &planned); diags.HasError() {
				t.Fatalf("plan.Get: %v", diags)
			}

			if !planned.Ready.IsUnknown() || !planned.ChartVersion.IsUnknown() {
				t.Errorf("planned ready %v and chart_version %v, want both unknown", planned.Ready, planned.ChartVersion)
			}

			app, diags := planned.expand(ctx)
			if diags.HasError() {
				t.Fatalf("expand: %v", diags)
			}

			want := fullTCPBalancerSpec()
			withoutClearedKeys(tcpbalancerSchema(), tcpbalancerSpecKeys, want)

			if !reflect.DeepEqual(app.Spec, want) {
				t.Errorf("spec = %#v, want %#v", app.Spec, want)
			}
		})
	}
}

func TestTCPBalancerEmptyResourcesOverStoredNullsPlanNoChange(t *testing.T) {
	t.Parallel()

	prior := storedTCPBalancer()
	withNullClearedBlocks(tcpbalancerSchema(), &prior.tcpbalancerSpec)

	config := withoutSpecValues(prior)
	withBlocksLeftOut(tcpbalancerSchema(), &config.tcpbalancerSpec, &prior.tcpbalancerSpec)

	plan := planUpdate(t, "cozystack_tcpbalancer", tcpbalancerSchema(), prior, config)
	if want := modelRaw(context.Background(), t, tcpbalancerSchema(), prior); !plan.Raw.Equal(want) {
		t.Errorf("planned %v, want the stored object %v", plan.Raw, want)
	}
}

// tcpbalancerMemoryDefaultClient serves TCPBalancers and fills resources.memory
// on create, as an installation default for a nested field does.
func tcpbalancerMemoryDefaultClient() *client.Client {
	res := client.TCPBalancerResource()
	gvr := schema.GroupVersionResource{Group: "apps.cozystack.io", Version: "v1alpha1", Resource: res.Resource}
	dyn := dynamicfake.NewSimpleDynamicClientWithCustomListKinds(
		runtime.NewScheme(), map[schema.GroupVersionResource]string{gvr: res.Kind + "List"},
	)

	dyn.PrependReactor("create", res.Resource, func(action k8stesting.Action) (bool, runtime.Object, error) {
		object, _ := action.(interface{ GetObject() runtime.Object }).GetObject().(*unstructured.Unstructured)
		spec, _ := object.Object["spec"].(map[string]any)

		if resources, ok := spec["resources"].(map[string]any); ok {
			if _, set := resources["memory"]; !set {
				resources["memory"] = "1Gi"
			}
		}

		return false, nil, nil
	})

	return client.New(dyn)
}

type balancerServer struct{ *kindServer }

func newBalancerServer(t *testing.T, api *client.Client) balancerServer {
	t.Helper()

	return balancerServer{newKindServer(t, "cozystack_tcpbalancer", tcpbalancerSchema(), api,
		newAppResource[tcpbalancerResourceModel, *tcpbalancerResourceModel](client.TCPBalancerResource(), "tcpbalancer", tcpbalancerSchema))}
}

func (h balancerServer) config(cpu types.String, waitForReady types.Bool, waitTimeout types.String) tftypes.Value {
	return h.configWith(tcpbalancerBlock(map[string]attr.Value{"cpu": cpu}, "resources"), waitForReady, waitTimeout)
}

func (h balancerServer) withoutResources(waitTimeout types.String) tftypes.Value {
	return h.configWith(types.Object{}, types.BoolNull(), waitTimeout)
}

func (h balancerServer) configWith(resources types.Object, waitForReady types.Bool, waitTimeout types.String) tftypes.Value {
	config := tcpbalancerResourceModel{tcpbalancerModel: tcpbalancerModel{
		Name: types.StringValue("lb"), Namespace: types.StringValue("tenant-root"),
	}}
	config.Resources = resources
	withTypedNulls(context.Background(), &config.tcpbalancerModel)
	config.WaitForReady, config.WaitTimeout = waitForReady, waitTimeout

	return modelRaw(context.Background(), h.t, h.schema, &config)
}

func (h balancerServer) plannedResources(planned *tfprotov6.PlanResourceChangeResponse) (types.Object, tftypes.Value) {
	raw, err := planned.PlannedState.Unmarshal(h.objectType)
	if err != nil {
		h.t.Fatal(err)
	}

	var resources types.Object
	if diags := (tfsdk.Plan{Schema: h.schema, Raw: raw}).GetAttribute(context.Background(), path.Root("resources"), &resources); diags.HasError() {
		h.t.Fatalf("resources: %v", diags)
	}

	return resources, raw
}

func TestTCPBalancerKeepsAnInstallationDefaultAndClearsWhatTheUserSet(t *testing.T) {
	t.Parallel()

	h := newBalancerServer(t, tcpbalancerMemoryDefaultClient())
	absent := tftypes.NewValue(h.objectType, nil)
	config := h.config(types.StringValue("1"), types.BoolNull(), types.StringNull())

	applied, state := h.apply(absent, config, h.plan("plan create", absent, config, nil))
	h.failOn("apply create", applied.Diagnostics)

	if _, again := h.plannedResources(h.plan("plan the same configuration", state, config, applied.Private)); !again.Equal(state) {
		t.Errorf("planned %v after the create, want the created state %v", again, state)
	}

	for step, config := range map[string]tftypes.Value{
		"resources = {} alone":                  h.config(types.StringNull(), types.BoolNull(), types.StringNull()),
		"resources = {} together with a change": h.config(types.StringNull(), types.BoolNull(), types.StringValue("20m")),
	} {
		resources, raw := h.plannedResources(h.plan(step, state, config, applied.Private))
		cpu, memory := resources.Attributes()["cpu"], resources.Attributes()["memory"]

		if raw.Equal(state) || !cpu.Equal(types.StringUnknown()) || !memory.Equal(types.StringValue("1Gi")) {
			t.Errorf("%s: planned resources %v, want an update with cpu unknown and memory 1Gi", step, resources)
		}
	}
}

func TestTCPBalancerRecordsTheConfigurationOfAnUpdateThatTimesOut(t *testing.T) {
	t.Parallel()

	h := newBalancerServer(t, tcpbalancerMemoryDefaultClient())
	absent := tftypes.NewValue(h.objectType, nil)
	empty := h.config(types.StringNull(), types.BoolNull(), types.StringNull())

	created, state := h.apply(absent, empty, h.plan("plan create", absent, empty, nil))
	h.failOn("apply create", created.Diagnostics)

	withCPU := h.config(types.StringValue("2"), types.BoolValue(true), types.StringValue("50ms"))

	updated, state := h.apply(state, withCPU, h.plan("plan cpu", state, withCPU, created.Private))
	if len(updated.Diagnostics) == 0 {
		t.Fatal("the update reported no readiness timeout")
	}

	var written types.Object
	if diags := (tfsdk.State{Schema: h.schema, Raw: state}).GetAttribute(context.Background(), path.Root("resources"), &written); diags.HasError() ||
		!written.Attributes()["cpu"].Equal(types.StringValue("2")) {
		t.Fatalf("state after the timed-out update holds resources %v (%v), want cpu 2 written", written, diags)
	}

	cleared := h.config(types.StringNull(), types.BoolValue(true), types.StringValue("50ms"))

	resources, _ := h.plannedResources(h.plan("plan resources = {}", state, cleared, updated.Private))
	if want := types.StringUnknown(); !resources.Attributes()["cpu"].Equal(want) {
		t.Errorf("planned cpu %v, want %v", resources.Attributes()["cpu"], want)
	}
}

func TestTCPBalancerUpdateWritesTheLiveSpec(t *testing.T) {
	t.Parallel()

	// State the previous provider wrote, planned without a refresh.
	withoutTheBlock := func(prior *tcpbalancerResourceModel) {
		prior.HTTPAndHTTPS = types.ObjectNull(prior.HTTPAndHTTPS.AttributeTypes(context.Background()))
	}

	for name, tt := range map[string]struct {
		prior, config func(*tcpbalancerResourceModel)
		want          func(spec map[string]any)
	}{
		"state lacks the block, the configuration too": {
			prior:  withoutTheBlock,
			config: func(config *tcpbalancerResourceModel) { config.Replicas = types.Int64Value(7) },
			want:   func(spec map[string]any) { spec["replicas"] = int64(7) },
		},
		"state lacks the block, the configuration sets mode": {
			prior: withoutTheBlock,
			config: func(config *tcpbalancerResourceModel) {
				config.HTTPAndHTTPS = tcpbalancerBlock(map[string]attr.Value{"mode": types.StringValue("tcp")}, "http_and_https")
			},
			want: func(spec map[string]any) { spec["httpAndHttps"].(map[string]any)["mode"] = "tcp" },
		},
		"state lacks the block, the configuration sets one port": {
			prior: withoutTheBlock,
			config: func(config *tcpbalancerResourceModel) {
				config.HTTPAndHTTPS = tcpbalancerBlock(map[string]attr.Value{
					"target_ports": tcpbalancerBlock(map[string]attr.Value{"http": types.Int64Value(81)}, "http_and_https", "target_ports"),
				}, "http_and_https")
			},
			want: func(spec map[string]any) {
				spec["httpAndHttps"].(map[string]any)["targetPorts"].(map[string]any)["http"] = int64(81)
			},
		},
		"state lacks resources, the configuration sets cpu": {
			prior: func(prior *tcpbalancerResourceModel) {
				prior.Resources = types.ObjectNull(prior.Resources.AttributeTypes(context.Background()))
			},
			config: func(config *tcpbalancerResourceModel) {
				config.Resources = tcpbalancerBlock(map[string]attr.Value{"cpu": types.StringValue("1")}, "resources")
			},
			want: func(spec map[string]any) { spec["resources"].(map[string]any)["cpu"] = "1" },
		},
		"state holds the block without its ports, the configuration leaves it out": {
			prior: func(prior *tcpbalancerResourceModel) {
				prior.HTTPAndHTTPS = tcpbalancerBlock(map[string]attr.Value{"mode": types.StringValue("tcp")}, "http_and_https")
			},
			config: func(config *tcpbalancerResourceModel) { config.Replicas = types.Int64Value(7) },
			want: func(spec map[string]any) {
				spec["replicas"], spec["httpAndHttps"].(map[string]any)["mode"] = int64(7), "tcp"
			},
		},
		"state holds the ports without https, the configuration sets mode": {
			prior: func(prior *tcpbalancerResourceModel) {
				prior.HTTPAndHTTPS = tcpbalancerBlock(map[string]attr.Value{
					"mode":         types.StringValue("tcp-with-proxy"),
					"target_ports": tcpbalancerBlock(map[string]attr.Value{"http": types.Int64Value(8080)}, "http_and_https", "target_ports"),
				}, "http_and_https")
			},
			config: func(config *tcpbalancerResourceModel) {
				config.HTTPAndHTTPS = tcpbalancerBlock(map[string]attr.Value{"mode": types.StringValue("tcp")}, "http_and_https")
			},
			want: func(spec map[string]any) { spec["httpAndHttps"].(map[string]any)["mode"] = "tcp" },
		},
		"state holds resources, the configuration empties them": {
			prior:  func(*tcpbalancerResourceModel) {},
			config: func(config *tcpbalancerResourceModel) { config.Resources = tcpbalancerBlock(nil, "resources") },
			want:   func(spec map[string]any) { spec["resources"] = map[string]any{} },
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			ctx := context.Background()
			api := applicationClient(client.TCPBalancerResource(), "lb", fullTCPBalancerSpec())
			h := newBalancerServer(t, api)

			prior := storedTCPBalancer()
			tt.prior(prior)
			private := recordedFor(t, prior)

			config := withoutSpecValues(prior)
			config.SchedulingClass = types.StringNull()
			tt.config(config)
			withTypedNulls(ctx, &config.tcpbalancerModel)

			priorRaw, configRaw := modelRaw(ctx, t, h.schema, prior), modelRaw(ctx, t, h.schema, config)

			applied, state := h.apply(h.writing(priorRaw), configRaw, h.plan("plan", priorRaw, configRaw, private))
			h.failOn("apply", applied.Diagnostics)

			if _, again := h.plannedResources(h.plan("plan again", state, configRaw, applied.Private)); !again.Equal(state) {
				t.Errorf("the plan after the update changes %v to %v", state, again)
			}

			got, err := api.Get(ctx, client.TCPBalancerResource(), "tenant-root", "lb")
			if err != nil {
				t.Fatal(err)
			}

			want := fullTCPBalancerSpec()
			delete(want, "schedulingClass")
			tt.want(want)

			if !reflect.DeepEqual(got.Spec, want) {
				t.Errorf("spec after update = %v, want %v", got.Spec, want)
			}
		})
	}
}

func TestTCPBalancerImportRecordsNoConfiguredPaths(t *testing.T) {
	t.Parallel()

	response, err := providerserver.NewProtocol6(New("test")())().ImportResourceState(context.Background(),
		&tfprotov6.ImportResourceStateRequest{TypeName: "cozystack_tcpbalancer", ID: "tenant-root/lb"})
	if err != nil {
		t.Fatal(err)
	}

	for _, diagnostic := range response.Diagnostics {
		t.Errorf("%s: %s", diagnostic.Summary, diagnostic.Detail)
	}

	for _, imported := range response.ImportedResources {
		if strings.Contains(string(imported.Private), configuredPathsKey) {
			t.Errorf("import recorded private state %s", imported.Private)
		}
	}
}

func TestTCPBalancerClearedCPUStaysCleared(t *testing.T) {
	t.Parallel()

	h := newBalancerServer(t, tcpbalancerMemoryDefaultClient())
	step := func(name string, state, config tftypes.Value, private []byte) (tftypes.Value, []byte) {
		applied, next := h.apply(h.writing(state), config, h.plan("plan "+name, state, config, private))
		h.failOn("apply "+name, applied.Diagnostics)

		return next, applied.Private
	}

	state, private := step("create", tftypes.NewValue(h.objectType, nil), h.config(types.StringValue("1"), types.BoolNull(), types.StringNull()), nil)
	state, private = step("clear", state, h.config(types.StringNull(), types.BoolNull(), types.StringNull()), private)

	if _, planned := h.plannedResources(h.plan("plan no change", state, h.withoutResources(types.StringNull()), private)); !planned.Equal(state) {
		t.Errorf("planned %v without a change, want %v", planned, state)
	}

	changed := withRawAttribute(t, h.withoutResources(types.StringValue("20m")), "replicas", tftypes.NewValue(tftypes.Number, 3))
	state, private = step("change", state, changed, private)

	want := tcpbalancerBlock(map[string]attr.Value{"memory": types.StringValue("1Gi")}, "resources")

	resources, planned := h.plannedResources(h.plan("plan again", state, changed, private))
	if !planned.Equal(state) || !resources.Equal(want) {
		t.Errorf("planned %v after the update, want the state %v with resources %v", planned, state, want)
	}
}

func TestTCPBalancerChecksTheKubernetesAndTalosBlock(t *testing.T) {
	t.Parallel()

	h := newBalancerServer(t, applicationClient(client.TCPBalancerResource(), "lb", nil))

	for _, test := range []struct {
		endpoint attr.Value
		mode     string
		refused  bool
	}{
		{types.StringValue("192.0.2.1"), "tcp", false},
		{types.StringValue("cp-1.example.com"), "tcp-with-proxy", false},
		{types.StringValue("2001:db8::1"), "tcp", false},
		{types.StringValue("[2001:db8::1]"), "tcp", false},
		{types.StringValue("192.0.2.0/24"), "tcp", true},
		{types.StringValue(""), "tcp", true},
		{types.StringValue("a b"), "tcp", true},
		{types.StringNull(), "tcp", true},
		{types.StringValue("192.0.2.1"), "http", true},
	} {
		config := tcpbalancerResourceModel{tcpbalancerModel: tcpbalancerModel{Name: types.StringValue("lb"), Namespace: types.StringValue("tenant-root")}}
		config.KubernetesAndTalos = tcpbalancerBlock(map[string]attr.Value{
			"endpoints": types.ListValueMust(types.StringType, []attr.Value{test.endpoint}), "mode": types.StringValue(test.mode),
		}, "kubernetes_and_talos")
		withTypedNulls(context.Background(), &config.tcpbalancerModel)

		validated, err := h.server.ValidateResourceConfig(context.Background(), &tfprotov6.ValidateResourceConfigRequest{
			TypeName: h.typeName, Config: h.dynamic(modelRaw(context.Background(), t, h.schema, &config)),
		})
		if err != nil {
			t.Fatal(err)
		}

		if got := strings.Contains(summaries(validated.Diagnostics), "ERROR"); got != test.refused {
			t.Errorf("endpoint %s with mode %s refused = %v, want %v: %s", test.endpoint, test.mode, got, test.refused, summaries(validated.Diagnostics))
		}
	}
}
