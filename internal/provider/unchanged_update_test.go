package provider

import (
	"context"
	"encoding/json"
	"go/ast"
	"go/parser"
	"go/token"
	"maps"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/cozystack/terraform-provider-cozystack/internal/client"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-go/tfprotov6"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/runtime/schema"
	dynamicfake "k8s.io/client-go/dynamic/fake"
	"sigs.k8s.io/yaml"
)

func (r *appResource[M, PM]) descriptor() (client.Resource, bool, string) {
	return r.res, r.clusterScoped, r.typeSuffix
}

// updatedKind is one resource of the provider over a fake API that holds one
// ready object of it, read into state the way an import reads it.
type updatedKind struct {
	*kindServer

	api   *dynamicfake.FakeDynamicClient
	state tftypes.Value
	gvr   schema.GroupVersionResource
}

func (k updatedKind) stored(t *testing.T) map[string]any {
	t.Helper()

	namespace := "tenant-root"
	if _, namespaced := k.schema.Attributes["namespace"]; !namespaced {
		namespace = ""
	}

	object, err := k.api.Tracker().Get(k.gvr, namespace, "x")
	if err != nil {
		t.Fatal(err)
	}

	stored, ok := object.(*unstructured.Unstructured)
	if !ok {
		t.Fatalf("unexpected object %T", object)
	}

	return stored.Object
}

func forEachResource(t *testing.T, check func(t *testing.T, name string, kind func(t *testing.T) updatedKind)) {
	t.Helper()

	specs := storedSpecs(t)

	for _, factory := range New("test")().Resources(context.Background()) {
		described, ok := factory().(interface {
			descriptor() (client.Resource, bool, string)
		})
		if !ok {
			continue
		}

		res, clusterScoped, name := described.descriptor()

		t.Run(name, func(t *testing.T) {
			t.Parallel()

			check(t, name, func(t *testing.T) updatedKind {
				t.Helper()

				return importKind(t, factory, res, clusterScoped, specs[name])
			})
		})
	}
}

func importKind(
	t *testing.T, factory func() resource.Resource, res client.Resource, clusterScoped bool, spec map[string]any,
) updatedKind {
	t.Helper()

	if res.Group == "" {
		res.Group = "apps.cozystack.io"
	}

	if res.Version == "" {
		res.Version = "v1alpha1"
	}

	metadata := map[string]any{"name": "x"}
	if !clusterScoped {
		metadata["namespace"] = "tenant-root"
	}

	stored := &unstructured.Unstructured{Object: map[string]any{
		"apiVersion": res.Group + "/" + res.Version, "kind": res.Kind, "metadata": metadata, "spec": runtime.DeepCopyJSON(spec),
		"status": map[string]any{"conditions": []any{map[string]any{"type": "Ready", "status": "True"}}},
	}}
	gvr := schema.GroupVersionResource{Group: res.Group, Version: res.Version, Resource: res.Resource}
	api := dynamicfake.NewSimpleDynamicClientWithCustomListKinds(
		runtime.NewScheme(), map[schema.GroupVersionResource]string{gvr: res.Kind + "List"})

	// The constructor guesses the plural from the Kind, which is wrong for some.
	namespace, _ := metadata["namespace"].(string)

	err := api.Tracker().Create(gvr, stored, namespace)
	if err != nil {
		t.Fatal(err)
	}

	var metadataResponse resource.MetadataResponse

	factory().Metadata(context.Background(), resource.MetadataRequest{ProviderTypeName: "cozystack"}, &metadataResponse)

	var schemaResponse resource.SchemaResponse

	factory().Schema(context.Background(), resource.SchemaRequest{}, &schemaResponse)

	h := newKindServer(t, metadataResponse.TypeName, schemaResponse.Schema, client.New(api), factory)

	values := h.nulls()
	values["name"] = tftypes.NewValue(tftypes.String, "x")

	if _, namespaced := h.schema.Attributes["namespace"]; namespaced {
		values["namespace"] = tftypes.NewValue(tftypes.String, "tenant-root")
	}

	current := h.dynamic(tftypes.NewValue(h.objectType, values))

	read, err := h.server.ReadResource(context.Background(), &tfprotov6.ReadResourceRequest{TypeName: h.typeName, CurrentState: current})
	if err != nil {
		t.Fatal(err)
	}

	h.failOn("read", read.Diagnostics)

	state, err := read.NewState.Unmarshal(h.objectType)
	if err != nil {
		t.Fatal(err)
	}

	if state.IsNull() {
		t.Fatalf("no object read: %v", read.Diagnostics)
	}

	return updatedKind{h, api, state, gvr}
}

func (h *kindServer) nulls() map[string]tftypes.Value {
	object, _ := h.objectType.(tftypes.Object)
	values := map[string]tftypes.Value{}

	for name, typ := range object.AttributeTypes {
		values[name] = tftypes.NewValue(typ, nil)
	}

	return values
}

func valuesOf(t *testing.T, value tftypes.Value) map[string]tftypes.Value {
	t.Helper()

	var values map[string]tftypes.Value
	if err := value.As(&values); err != nil {
		t.Fatal(err)
	}

	return maps.Clone(values)
}

// waitOnly is the configuration of the imported object with wait_for_ready set.
func (k updatedKind) waitOnly(t *testing.T) map[string]tftypes.Value {
	t.Helper()

	values := valuesOf(t, k.configurationOf(k.state))
	values["wait_for_ready"] = tftypes.NewValue(tftypes.Bool, true)
	values["wait_timeout"] = tftypes.NewValue(tftypes.String, "5s")

	return values
}

// update plans and applies the configuration over state and returns the number
// of update requests.
func (k updatedKind) update(t *testing.T, state tftypes.Value, config map[string]tftypes.Value) int {
	t.Helper()

	value := tftypes.NewValue(k.objectType, config)
	planned := k.plan("plan", state, value, nil)

	applied, _ := k.apply(state, value, planned)
	k.failOn("apply", applied.Diagnostics)

	return len(writes(k.api))
}

// configurable names the attributes a configuration can set, identity and wait
// settings aside.
func (k updatedKind) configurable() []string {
	wait := waitBehaviorAttributes()

	var names []string

	for name, attribute := range k.schema.Attributes {
		_, waits := wait[name]
		if (attribute.IsOptional() || attribute.IsRequired()) && !waits && name != attrName && name != attrNamespace {
			names = append(names, name)
		}
	}

	slices.Sort(names)

	return names
}

// storedSpecs holds, by type name, the spec of the stored object: for an
// application Kind the one the API reads for an object created without one.
func storedSpecs(t *testing.T) map[string]map[string]any {
	t.Helper()

	specs := defaultedSpecs(t)
	maps.Copy(specs, otherSpecs())

	return specs
}

// otherSpecs holds a stored spec for the resources without an
// ApplicationDefinition.
func otherSpecs() map[string]map[string]any {
	ref := func() map[string]any {
		return map[string]any{"apiGroup": "apps.cozystack.io", "kind": "Postgres", "name": "db"}
	}
	raw := map[string]any{"key": "value"}

	return map[string]map[string]any{
		"package":                {"variant": "default", "ignoreDependencies": []any{"a"}},
		"package_source":         raw,
		"application_definition": raw,
		"scheduling_class":       raw,
		"tenant_gateway":         raw,
		"backup":                 raw,
		"backup_class":           raw,
		"backup_job":             raw,
		"backup_plan": {
			"applicationRef": ref(), "backupClassName": "default",
			"schedule": map[string]any{"type": "cron", "cron": "0 0 * * *"},
		},
		"restore_job": {"backupRef": map[string]any{"name": "b"}, "targetApplicationRef": ref()},
	}
}

func defaultedSpecs(t *testing.T) map[string]map[string]any {
	t.Helper()

	specs := map[string]map[string]any{}

	for name, override := range overrideFiles(t) {
		var definition struct {
			Spec struct {
				Application struct{ OpenAPISchema string }
			}
		}

		readYAML(t, "../../tools/schemagen/definitions/v1.8.0/"+override, &definition)

		var schema map[string]any
		if err := json.Unmarshal([]byte(definition.Spec.Application.OpenAPISchema), &schema); err != nil {
			t.Fatalf("%s: %v", override, err)
		}

		spec, _ := specWithDefaults(schema, map[string]any{}).(map[string]any)
		specs[name] = jsonValues(t, spec)
	}

	return specs
}

// overrideFiles maps a type name to the file of its definition.
func overrideFiles(t *testing.T) map[string]string {
	t.Helper()

	paths, err := filepath.Glob("../../tools/schemagen/overrides/*.yaml")
	if err != nil || len(paths) == 0 {
		t.Fatalf("no override files: %v", err)
	}

	out := map[string]string{}

	for _, path := range paths {
		var override struct{ Type, Definition string }

		readYAML(t, path, &override)
		out[override.Type] = override.Definition
	}

	return out
}

func readYAML(t *testing.T, path string, into any) {
	t.Helper()

	raw, err := os.ReadFile(path)
	if err == nil {
		err = yaml.Unmarshal(raw, into)
	}

	if err != nil {
		t.Fatalf("%s: %v", path, err)
	}
}

// specWithDefaults returns value as the API reads it under schema.
func specWithDefaults(schema map[string]any, value any) any {
	object, ok := value.(map[string]any)
	if !ok {
		return value
	}

	out := map[string]any{}
	properties, _ := schema["properties"].(map[string]any)

	for name, property := range properties {
		child, _ := property.(map[string]any)
		if _, set := object[name]; set {
			out[name] = specWithDefaults(child, object[name])
		} else if fallback, set := child["default"]; set {
			out[name] = specWithDefaults(child, fallback)
		}
	}

	return out
}

// jsonValues returns spec with the types the API client decodes numbers into.
func jsonValues(t *testing.T, spec map[string]any) map[string]any {
	t.Helper()

	raw, err := json.Marshal(map[string]any{"apiVersion": "v1", "kind": "Spec", "spec": spec})
	if err != nil {
		t.Fatal(err)
	}

	object := &unstructured.Unstructured{}

	err = object.UnmarshalJSON(raw)
	if err != nil {
		t.Fatal(err)
	}

	out, _ := object.Object["spec"].(map[string]any)

	return out
}

func TestAChangeOfTheWaitSettingsWritesNothing(t *testing.T) {
	t.Parallel()

	forEachResource(t, func(t *testing.T, _ string, kind func(t *testing.T) updatedKind) {
		t.Helper()

		full := kind(t)
		if sent := full.update(t, full.state, full.waitOnly(t)); sent != 0 {
			t.Errorf("every attribute configured: %d updates, want none", sent)
		}

		required := kind(t)
		config := required.waitOnly(t)

		for _, name := range required.configurable() {
			if required.schema.Attributes[name].IsComputed() {
				config[name] = tftypes.NewValue(config[name].Type(), nil)
			}
		}

		if sent := required.update(t, required.state, config); sent != 0 {
			t.Errorf("computed attributes left out: %d updates, want none", sent)
		}
	})
}

// changedValue returns a value of typ other than current.
func changedValue(typ tftypes.Type, current tftypes.Value) tftypes.Value {
	for _, variant := range []int{0, 1} {
		if value := sampleValue(typ, variant); !value.Equal(current) {
			return value
		}
	}

	return tftypes.NewValue(typ, nil)
}

func sampleValue(typ tftypes.Type, variant int) tftypes.Value {
	switch {
	case typ.Is(tftypes.Bool):
		return tftypes.NewValue(typ, variant == 0)
	case typ.Is(tftypes.Number):
		return tftypes.NewValue(typ, int64(7+variant))
	case typ.Is(tftypes.String):
		return tftypes.NewValue(typ, []string{`{"a":"b"}`, `{"c":"d"}`}[variant])
	}

	switch composite := typ.(type) {
	case tftypes.List:
		return tftypes.NewValue(typ, []tftypes.Value{sampleValue(composite.ElementType, variant)})
	case tftypes.Set:
		return tftypes.NewValue(typ, []tftypes.Value{sampleValue(composite.ElementType, variant)})
	case tftypes.Map:
		return tftypes.NewValue(typ, map[string]tftypes.Value{"a": sampleValue(composite.ElementType, variant)})
	case tftypes.Object:
		values := map[string]tftypes.Value{}
		for name, attribute := range composite.AttributeTypes {
			values[name] = sampleValue(attribute, variant)
		}

		return tftypes.NewValue(typ, values)
	}

	return tftypes.NewValue(typ, nil)
}

// Every attribute a configuration can set has to reach the object: an attribute
// of the provider's own that is not a wait setting would make an update write
// for nothing.
func TestAChangeOfAnAttributeWritesTheObjectOnce(t *testing.T) {
	t.Parallel()

	forEachResource(t, func(t *testing.T, typeName string, kind func(t *testing.T) updatedKind) {
		t.Helper()

		for _, name := range kind(t).configurable() {
			// The plan rejects these changes against what the object holds.
			if slices.Contains([]string{"clickhouse.backup", "vminstance.route_table", "kubernetes_nodes.route_table"}, typeName+"."+name) {
				continue
			}

			changed := kind(t)

			config := valuesOf(t, changed.configurationOf(changed.state))
			config[name] = changedValue(config[name].Type(), config[name])

			value := tftypes.NewValue(changed.objectType, config)
			if len(changed.plan("plan", changed.state, value, nil).RequiresReplace) > 0 {
				continue
			}

			before := changed.stored(t)
			if sent := changed.update(t, changed.state, config); sent != 1 {
				t.Errorf("%s: %d updates, want one", name, sent)

				continue
			}

			if reflect.DeepEqual(before, changed.stored(t)) {
				t.Errorf("%s: the object did not change", name)
			}
		}
	})
}

// Terraform marks a computed attribute unknown when a plan differs from state.
func TestAnUnknownPlannedAttributeIsAChange(t *testing.T) {
	t.Parallel()

	forEachResource(t, func(t *testing.T, _ string, kind func(t *testing.T) updatedKind) {
		t.Helper()

		k := kind(t)
		prior := tfsdk.State{Schema: k.schema, Raw: k.state}

		for _, name := range k.configurable() {
			values := valuesOf(t, k.state)
			values[name] = tftypes.NewValue(values[name].Type(), tftypes.UnknownValue)

			var diags diag.Diagnostics

			plan := tfsdk.Plan{Schema: k.schema, Raw: tftypes.NewValue(k.objectType, values)}
			// An unknown the configuration holds, known only at apply.
			config := tfsdk.Config{Schema: k.schema, Raw: plan.Raw}

			if !plansSpecChange(context.Background(), config, plan, prior, nil, &diags) || diags.HasError() {
				t.Errorf("%s: an unknown value is not taken for a change: %v", name, diags)
			}
		}
	})
}

func TestARemovedAttributeWithADefaultWrites(t *testing.T) {
	t.Parallel()

	forEachResource(t, func(t *testing.T, typeName string, kind func(t *testing.T) updatedKind) {
		t.Helper()

		if typeName != "package" {
			return
		}

		k := kind(t)
		stored := valuesOf(t, k.state)
		stored["variant"] = tftypes.NewValue(tftypes.String, "custom")
		state := tftypes.NewValue(k.objectType, stored)

		config := valuesOf(t, k.configurationOf(state))
		config["variant"] = tftypes.NewValue(tftypes.String, nil)

		if sent := k.update(t, state, config); sent != 1 {
			t.Errorf("%d updates, want one", sent)
		}
	})
}

// A change of name or namespace replaces the object, so neither says anything
// about what an update has to write.
func TestTheIdentityOfAnObjectIsNotCompared(t *testing.T) {
	t.Parallel()

	forEachResource(t, func(t *testing.T, _ string, kind func(t *testing.T) updatedKind) {
		t.Helper()

		k := kind(t)
		names := configurableAttributes(tfsdk.Plan{Schema: k.schema, Raw: k.state})

		if slices.Contains(names, attrName) || slices.Contains(names, attrNamespace) {
			t.Errorf("compared: %v", names)
		}
	})
}

// exampleMonitoring is the configuration of the monitoring example, and the
// spec the API reads for an object that holds those settings.
func exampleMonitoring(t *testing.T, h *kindServer) (map[string]tftypes.Value, map[string]any) {
	t.Helper()

	object, _ := h.objectType.(tftypes.Object)
	storages, _ := object.AttributeTypes["metrics_storages"].(tftypes.List)
	oidc, _ := object.AttributeTypes["oidc"].(tftypes.Object)
	users, _ := oidc.AttributeTypes["users"].(tftypes.List)

	storage := func(name, retention, deduplication, size string) tftypes.Value {
		return objectOfStrings(storages.ElementType, map[string]string{
			"name": name, "retention_period": retention, "deduplication_interval": deduplication, "storage": size,
		})
	}

	grafana := valuesOf(t, objectOfStrings(oidc, map[string]string{"mode": "System"}))
	grafana["users"] = tftypes.NewValue(users, []tftypes.Value{
		objectOfStrings(users.ElementType, map[string]string{"email": "admin@example.com", "role": "Admin"}),
	})

	stored := defaultedSpecs(t)["monitoring"]
	stored["metricsStorages"] = []any{
		map[string]any{
			"name": "shortterm", "retentionPeriod": "7d", "deduplicationInterval": "15s",
			"storage": "20Gi", "storageClassName": "",
		},
		map[string]any{
			"name": "longterm", "retentionPeriod": "30d", "deduplicationInterval": "5m",
			"storage": "50Gi", "storageClassName": "",
		},
	}
	stored["oidc"] = map[string]any{
		"mode": "System", "users": []any{map[string]any{"email": "admin@example.com", "role": "Admin"}},
	}

	return map[string]tftypes.Value{
		"metrics_storages": tftypes.NewValue(storages, []tftypes.Value{
			storage("shortterm", "7d", "15s", "20Gi"), storage("longterm", "30d", "5m", "50Gi"),
		}),
		"oidc": tftypes.NewValue(oidc, grafana),
	}, stored
}

func objectOfStrings(typ tftypes.Type, fields map[string]string) tftypes.Value {
	object, _ := typ.(tftypes.Object)
	values := map[string]tftypes.Value{}

	for name, attribute := range object.AttributeTypes {
		if value, set := fields[name]; set {
			values[name] = tftypes.NewValue(attribute, value)
		} else {
			values[name] = tftypes.NewValue(attribute, nil)
		}
	}

	return tftypes.NewValue(typ, values)
}

func monitoringOver(t *testing.T, stored map[string]any) (*dynamicfake.FakeDynamicClient, *kindServer) {
	t.Helper()

	api := applicationAPI(client.MonitoringResource(), "monitoring", jsonValues(t, stored))
	h, _ := moduleServer(t, "monitoring", api)

	return api, h
}

// readValuesKept fails unless state holds what was read where the plan of a
// skipped update held unknown values.
func readValuesKept(t *testing.T, state tftypes.Value, customConfig bool) {
	t.Helper()

	storages := valuesOf(t, state)["metrics_storages"]

	var entries []tftypes.Value
	if err := storages.As(&entries); err != nil {
		t.Fatal(err)
	}

	class := valuesOf(t, entries[0])["storage_class_name"]
	if !class.Equal(tftypes.NewValue(tftypes.String, "")) {
		t.Errorf("storage_class_name = %s, want the empty string read", class)
	}

	custom := valuesOf(t, valuesOf(t, state)["oidc"])["custom_config"]
	if !custom.IsKnown() || custom.IsNull() == customConfig {
		t.Errorf("oidc.custom_config = %s, want what was read", custom)
	}
}

// waitChanges applies the configuration over state once per timeout.
func waitChanges(
	t *testing.T, h *kindServer, state tftypes.Value, attributes map[string]tftypes.Value, private []byte,
) tftypes.Value {
	t.Helper()

	for _, timeout := range []string{"21m", "22m"} {
		attributes["wait_timeout"] = tftypes.NewValue(tftypes.String, timeout)
		config := h.moduleConfig(attributes)

		applied, next := h.apply(state, config, h.plan("plan "+timeout, state, config, private))
		h.failOn("apply "+timeout, applied.Diagnostics)

		state, private = next, applied.Private
	}

	return state
}

func TestAnImportedModuleTakesAChangeOfTheWaitSettingsWithoutAWrite(t *testing.T) {
	t.Parallel()

	_, server := monitoringOver(t, map[string]any{})
	attributes, stored := exampleMonitoring(t, server)
	api, h := monitoringOver(t, stored)
	state := waitChanges(t, h, h.read("monitoring"), attributes, nil)

	if sent := writes(api); len(sent) != 0 {
		t.Errorf("writes = %v, want none", sent)
	}

	readValuesKept(t, state, false)
}

func TestACreatedModuleTakesAChangeOfTheWaitSettingsWithoutAWrite(t *testing.T) {
	t.Parallel()

	_, server := monitoringOver(t, map[string]any{})
	attributes, stored := exampleMonitoring(t, server)
	api, h := monitoringOver(t, stored)
	none := tftypes.NewValue(h.objectType, nil)
	config := h.moduleConfig(attributes)

	created, state := h.apply(none, config, h.plan("plan create", none, config, nil))
	h.failOn("create", created.Diagnostics)

	before := len(writes(api))
	state = waitChanges(t, h, state, attributes, created.Private)

	if sent := len(writes(api)) - before; sent != 0 {
		t.Errorf("%d updates, want none", sent)
	}

	readValuesKept(t, state, true)
}

// storedKind serves one object of a Kind with the given stored spec.
func storedKind(t *testing.T, name string, stored map[string]any) (*dynamicfake.FakeDynamicClient, *kindServer) {
	t.Helper()

	if name == "monitoring" {
		return monitoringOver(t, stored)
	}

	kind := keepStoredKinds()[name]
	api := applicationAPI(kind.res, name, jsonValues(t, stored))

	return api, newKindServer(t, kind.typeName, kind.schema(), client.New(api), kind.resource)
}

// applyConfig plans and applies config over state.
func applyConfig(
	t *testing.T, h *kindServer, state tftypes.Value, config map[string]tftypes.Value, private []byte,
) (tftypes.Value, []byte) {
	t.Helper()

	value := tftypes.NewValue(h.objectType, config)
	applied, next := h.apply(state, value, h.plan("plan", state, value, private))
	h.failOn("apply", applied.Diagnostics)

	return next, applied.Private
}

// without returns the configuration of state with a null at path and another
// wait_timeout.
func without(t *testing.T, h *kindServer, state tftypes.Value, path *tftypes.AttributePath) map[string]tftypes.Value {
	t.Helper()

	removed := false

	cleared, err := tftypes.Transform(h.configurationOf(state),
		func(at *tftypes.AttributePath, value tftypes.Value) (tftypes.Value, error) {
			if !at.Equal(path) || value.IsNull() {
				return value, nil
			}

			removed = true

			return tftypes.NewValue(value.Type(), nil), nil
		})
	if err != nil || !removed {
		t.Fatalf("nothing to remove at %s: %v", path, err)
	}

	config := valuesOf(t, cleared)
	config["wait_timeout"] = tftypes.NewValue(tftypes.String, "12m")

	return config
}

// A value the last apply configured and the configuration now leaves out is
// planned unknown, and only a write clears it. The applies before the removal
// write nothing and still have to record what the configuration sets.
func TestAClearedValueIsWrittenBesideAChangeOfTheWaitSettings(t *testing.T) {
	t.Parallel()

	_, server := monitoringOver(t, map[string]any{})
	_, monitoring := exampleMonitoring(t, server)
	storages, _ := monitoring["metricsStorages"].([]any)
	first, _ := storages[0].(map[string]any)
	first["storageClassName"] = "fast"

	merged := func(name string, extra map[string]any) map[string]any {
		spec := defaultedSpecs(t)[name]
		maps.Copy(spec, extra)

		return spec
	}
	root := tftypes.NewAttributePath

	for name, test := range map[string]struct {
		kind string
		spec map[string]any
		path *tftypes.AttributePath
	}{
		"single nested": {
			kind: "tcpbalancer", spec: keepStoredKinds()["tcpbalancer"].specs[0],
			path: root().WithAttributeName("resources").WithAttributeName("cpu"),
		},
		"map, cleared by a modifier": {
			kind: "computeplane", spec: keepStoredKinds()["computeplane"].specs[0],
			path: root().WithAttributeName("node_groups").WithElementKeyString("md0").
				WithAttributeName("kubelet").WithAttributeName("kube_reserved_cpu"),
		},
		"list": {
			kind: "monitoring", spec: monitoring,
			path: root().WithAttributeName("metrics_storages").WithElementKeyInt(0).WithAttributeName("storage_class_name"),
		},
		"list in a map": {
			kind: "computeplane", spec: merged("computeplane", map[string]any{"nodeGroups": map[string]any{
				"md0": map[string]any{"gpus": []any{map[string]any{"name": "nvidia.com/a100"}}},
			}}),
			path: root().WithAttributeName("node_groups").WithElementKeyString("md0").
				WithAttributeName("gpus").WithElementKeyInt(0).WithAttributeName("name"),
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			api, h := storedKind(t, test.kind, test.spec)
			state := h.read(test.kind)
			config := valuesOf(t, h.configurationOf(state))

			var private []byte

			for _, timeout := range []string{"10m", "11m"} {
				config["wait_timeout"] = tftypes.NewValue(tftypes.String, timeout)
				state, private = applyConfig(t, h, state, config, private)
			}

			if sent := writes(api); len(sent) != 0 {
				t.Fatalf("writes before the removal = %v, want none", sent)
			}

			applyConfig(t, h, state, without(t, h, state, test.path), private)

			if sent := writes(api); len(sent) != 1 {
				t.Errorf("writes = %v, want one", sent)
			}
		})
	}
}

func TestAValueSetAtCreateAndRemovedIsDropped(t *testing.T) {
	t.Parallel()

	_, server := monitoringOver(t, map[string]any{})
	attributes, stored := exampleMonitoring(t, server)
	api, h := monitoringOver(t, stored)
	none := tftypes.NewValue(h.objectType, nil)

	storages := attributes["metrics_storages"]

	var entries []tftypes.Value
	if err := storages.As(&entries); err != nil {
		t.Fatal(err)
	}

	entries = slices.Clone(entries)
	first := valuesOf(t, entries[0])
	first["storage_class_name"] = tftypes.NewValue(tftypes.String, "fast")
	entries[0] = tftypes.NewValue(entries[0].Type(), first)
	attributes["metrics_storages"] = tftypes.NewValue(storages.Type(), entries)

	config := h.moduleConfig(attributes)
	created, state := h.apply(none, config, h.plan("plan create", none, config, nil))
	h.failOn("create", created.Diagnostics)

	before := len(writes(api))
	attributes["metrics_storages"] = storages
	attributes["wait_timeout"] = tftypes.NewValue(tftypes.String, "12m")
	applyConfig(t, h, state, valuesOf(t, h.moduleConfig(attributes)), created.Private)

	live, err := client.New(api).Get(context.Background(), client.MonitoringResource(), "tenant-root", "monitoring")
	if err != nil {
		t.Fatal(err)
	}

	sent, _ := live.Spec["metricsStorages"].([]any)
	entry, _ := sent[0].(map[string]any)

	if class, found := entry["storageClassName"]; len(writes(api))-before != 1 || found {
		t.Errorf("%d updates, storageClassName %v; want one that drops it", len(writes(api))-before, class)
	}
}

// Private state records list elements by index, which a removed or a moved
// element changes. Both show in the known values of the plan.
func TestARemovedOrMovedListElementIsWritten(t *testing.T) {
	t.Parallel()

	for name, change := range map[string]func([]tftypes.Value) []tftypes.Value{
		"the first removed": func(entries []tftypes.Value) []tftypes.Value { return entries[1:] },
		"the last removed":  func(entries []tftypes.Value) []tftypes.Value { return entries[:1] },
		"swapped": func(entries []tftypes.Value) []tftypes.Value {
			return []tftypes.Value{entries[1], entries[0]}
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			_, server := monitoringOver(t, map[string]any{})
			_, stored := exampleMonitoring(t, server)
			storages, _ := stored["metricsStorages"].([]any)
			first, _ := storages[0].(map[string]any)
			first["storageClassName"] = "fast"

			api, h := monitoringOver(t, stored)
			state := h.read("monitoring")
			config := valuesOf(t, h.configurationOf(state))
			state, private := applyConfig(t, h, state, config, nil)

			list := config["metrics_storages"]

			var entries []tftypes.Value
			if err := list.As(&entries); err != nil {
				t.Fatal(err)
			}

			config["metrics_storages"] = tftypes.NewValue(list.Type(), change(slices.Clone(entries)))
			applyConfig(t, h, state, config, private)

			if sent := writes(api); len(sent) != 1 {
				t.Errorf("writes = %v, want one", sent)
			}
		})
	}
}

// Only a null in the configuration makes a nested unknown no change.
func TestAConfiguredNestedUnknownIsAChange(t *testing.T) {
	t.Parallel()

	_, server := monitoringOver(t, map[string]any{})
	_, stored := exampleMonitoring(t, server)
	_, h := monitoringOver(t, stored)
	state := h.read("monitoring")

	at := func(class any) tftypes.Value {
		value, err := tftypes.Transform(state, func(at *tftypes.AttributePath, value tftypes.Value) (tftypes.Value, error) {
			if at.String() == `AttributeName("metrics_storages").ElementKeyInt(0).AttributeName("storage_class_name")` {
				return tftypes.NewValue(tftypes.String, class), nil
			}

			return value, nil
		})
		if err != nil {
			t.Fatal(err)
		}

		return value
	}

	plan := tfsdk.Plan{Schema: h.schema, Raw: at(tftypes.UnknownValue)}

	for name, test := range map[string]struct {
		configured any
		want       bool
	}{
		"left out": {nil, false}, "set": {"fast", true}, "not known yet": {tftypes.UnknownValue, true},
	} {
		var diags diag.Diagnostics

		config := tfsdk.Config{Schema: h.schema, Raw: at(test.configured)}

		got := plansSpecChange(context.Background(), config, plan, tfsdk.State{Schema: h.schema, Raw: state}, nil, &diags)
		if got != test.want || diags.HasError() {
			t.Errorf("%s: plansSpecChange = %v, want %v: %v", name, got, test.want, diags)
		}
	}
}

// A plan modifier that plans unknown for a value the configuration leaves out
// may mean that only a write gets the server there, which plansSpecChange has to
// hear of. clearWhenLeftOut is the one it knows through the recorded paths;
// droppedForSibling does it only beside an unknown sibling.
func TestWhatPlansAnUnknown(t *testing.T) {
	t.Parallel()

	files, err := filepath.Glob("*.go")
	if err != nil {
		t.Fatal(err)
	}

	var found []string

	for _, name := range files {
		if strings.HasSuffix(name, "_test.go") {
			continue
		}

		file, err := parser.ParseFile(token.NewFileSet(), name, nil, 0)
		if err != nil {
			t.Fatal(err)
		}

		for _, declaration := range file.Decls {
			function, ok := declaration.(*ast.FuncDecl)
			if ok && plansUnknown(function) {
				found = append(found, receiverOf(function)+function.Name.Name)
			}
		}
	}

	slices.Sort(found)

	want := []string{
		"clearWhenLeftOutModifier.PlanModifyBool", "clearWhenLeftOutModifier.PlanModifyFloat64",
		"clearWhenLeftOutModifier.PlanModifyInt64", "clearWhenLeftOutModifier.PlanModifyList",
		"clearWhenLeftOutModifier.PlanModifyMap", "clearWhenLeftOutModifier.PlanModifyObject",
		"clearWhenLeftOutModifier.PlanModifyString", "droppedForSibling.PlanModifyObject",
		// These recompute what a write of something else may change.
		"markKnownNulls", "unknownOf", "withUnknownMembers",
	}
	slices.Sort(want)

	if !slices.Equal(found, want) {
		t.Errorf("functions that make an unknown = %v, want %v: decide whether plansSpecChange has to count it", found, want)
	}
}

func plansUnknown(function *ast.FuncDecl) bool {
	found := false

	ast.Inspect(function, func(node ast.Node) bool {
		if selector, ok := node.(*ast.SelectorExpr); ok {
			pkg, _ := selector.X.(*ast.Ident)
			if pkg != nil && (pkg.Name == "types" || pkg.Name == "tftypes") &&
				(strings.HasSuffix(selector.Sel.Name, "Unknown") || selector.Sel.Name == "UnknownValue") {
				found = true
			}
		}

		return !found
	})

	return found
}

func receiverOf(function *ast.FuncDecl) string {
	if function.Recv == nil {
		return ""
	}

	receiver, _ := function.Recv.List[0].Type.(*ast.Ident)
	if receiver == nil {
		return "?."
	}

	return receiver.Name + "."
}

// An object without a spec reads as null, and Terraform marks it unknown once anything
// else in the plan differs.
func TestAnUnknownOverNothingConfiguredAndNothingStoredWritesNothing(t *testing.T) {
	t.Parallel()

	imported := func(t *testing.T) updatedKind {
		t.Helper()

		return importKind(t, registeredResource(t, "cozystack_scheduling_class"),
			client.SchedulingClassResource(), true, nil)
	}

	k := imported(t)
	if sent := k.update(t, k.state, k.waitOnly(t)); sent != 0 {
		t.Errorf("only the wait settings changed: %d updates, want none", sent)
	}

	k = imported(t)
	config := k.waitOnly(t)
	config["spec"] = tftypes.NewValue(tftypes.String, `{"a":"b"}`)

	if sent := k.update(t, k.state, config); sent != 1 {
		t.Errorf("a spec configured: %d updates, want one", sent)
	}
}

func TestAnUnchangedUpdateStillWaitsForReadiness(t *testing.T) {
	t.Parallel()

	forEachResource(t, func(t *testing.T, typeName string, kind func(t *testing.T) updatedKind) {
		t.Helper()

		if typeName != "etcd" {
			return
		}

		k := kind(t)
		live := &unstructured.Unstructured{Object: k.stored(t)}
		delete(live.Object, "status")

		err := k.api.Tracker().Update(k.gvr, live, "tenant-root")
		if err != nil {
			t.Fatal(err)
		}

		config := k.waitOnly(t)
		config["wait_timeout"] = tftypes.NewValue(tftypes.String, "1s")
		value := tftypes.NewValue(k.objectType, config)

		applied, _ := k.apply(k.state, value, k.plan("plan", k.state, value, nil))

		if got := summaries(applied.Diagnostics); !strings.Contains(got, "Timed out waiting") {
			t.Errorf("diagnostics = %q, want a timeout", got)
		}

		if sent := writes(k.api); len(sent) != 0 {
			t.Errorf("writes = %v, want none", sent)
		}
	})
}

// Workloads that are late are a warning: an error would mark a created object
// for replacement.
func TestAnUnchangedUpdateWarnsOfLateWorkloads(t *testing.T) {
	t.Parallel()

	for _, status := range []string{"False", "Unknown"} {
		t.Run(status, func(t *testing.T) {
			t.Parallel()

			forEachResource(t, func(t *testing.T, typeName string, kind func(t *testing.T) updatedKind) {
				t.Helper()

				if typeName != "etcd" {
					return
				}

				k := kind(t)
				live := &unstructured.Unstructured{Object: k.stored(t)}
				live.Object["status"] = map[string]any{"conditions": []any{
					map[string]any{"type": "Ready", "status": "True"},
					map[string]any{
						"type": "WorkloadsReady", "status": status, "reason": "WorkloadMonitorCheck", "message": "0 of 3",
					},
				}}

				err := k.api.Tracker().Update(k.gvr, live, "tenant-root")
				if err != nil {
					t.Fatal(err)
				}

				config := k.waitOnly(t)
				config["wait_timeout"] = tftypes.NewValue(tftypes.String, "1s")
				value := tftypes.NewValue(k.objectType, config)

				applied, state := k.apply(k.state, value, k.plan("plan", k.state, value, nil))

				var detail strings.Builder

				for _, diagnostic := range applied.Diagnostics {
					if diagnostic.Severity != tfprotov6.DiagnosticSeverityWarning {
						t.Errorf("diagnostic %q: %q, want only warnings", diagnostic.Summary, diagnostic.Detail)
					}

					detail.WriteString(diagnostic.Detail)
				}

				for _, want := range []string{
					"WorkloadsReady is " + status + ", reason WorkloadMonitorCheck: 0 of 3", "wait_for_ready = false",
				} {
					if !strings.Contains(detail.String(), want) {
						t.Errorf("diagnostics = %q, want %q", detail.String(), want)
					}
				}

				if state.IsNull() {
					t.Error("state = null, want the object recorded")
				}
			})
		})
	}
}

// What the plan does not show, the update does not write, and the result of the
// apply stays the planned one.
func TestAnUnchangedUpdateLeavesAChangeMadeSinceTheRefresh(t *testing.T) {
	t.Parallel()

	forEachResource(t, func(t *testing.T, typeName string, kind func(t *testing.T) updatedKind) {
		t.Helper()

		if typeName != "etcd" {
			return
		}

		k := kind(t)
		live := &unstructured.Unstructured{Object: k.stored(t)}

		err := unstructured.SetNestedField(live.Object, "8Gi", "spec", "size")
		if err == nil {
			err = k.api.Tracker().Update(k.gvr, live, "tenant-root")
		}

		if err != nil {
			t.Fatal(err)
		}

		if sent := k.update(t, k.state, k.waitOnly(t)); sent != 0 {
			t.Errorf("%d updates, want none", sent)
		}
	})
}

func TestANewWriteOnlyVersionWritesTheTenantSecret(t *testing.T) {
	t.Parallel()

	res := client.TenantSecretResource()
	gvr := schema.GroupVersionResource{Group: "core.cozystack.io", Version: "v1alpha1", Resource: res.Resource}
	api := dynamicfake.NewSimpleDynamicClientWithCustomListKinds(
		runtime.NewScheme(), map[schema.GroupVersionResource]string{gvr: res.Kind + "List"},
		&unstructured.Unstructured{Object: map[string]any{
			"apiVersion": "core.cozystack.io/v1alpha1", "kind": res.Kind, "type": "Opaque",
			"metadata": map[string]any{"name": "x", "namespace": "tenant-root"},
		}})

	factory := registeredResource(t, "cozystack_tenant_secret")
	h := newKindServer(t, "cozystack_tenant_secret", tenantSecretSchema(), client.New(api), factory)

	prior := h.nulls()
	for name, value := range map[string]string{
		"id": "tenant-root/x", "name": "x", "namespace": "tenant-root", "type": "Opaque", "uid": "u", "data_wo_version": "1",
	} {
		prior[name] = tftypes.NewValue(tftypes.String, value)
	}

	state := tftypes.NewValue(h.objectType, prior)
	config := valuesOf(t, h.configurationOf(state))
	config["data_wo"] = sampleValue(tftypes.Map{ElementType: tftypes.String}, 0)
	config["data_wo_version"] = tftypes.NewValue(tftypes.String, "2")
	value := tftypes.NewValue(h.objectType, config)

	applied, _ := h.apply(state, value, h.plan("plan", state, value, nil))
	h.failOn("apply", applied.Diagnostics)

	if sent := writes(api); len(sent) != 1 {
		t.Errorf("writes = %v, want one", sent)
	}
}

func TestAnUpdateWarnsOfAReadinessThatDidNotChange(t *testing.T) {
	t.Parallel()

	res := client.EtcdResource()
	api := applicationAPI(res, "etcd", map[string]any{"size": "4Gi"})
	h, _ := moduleServer(t, "etcd", api)

	gvr := schema.GroupVersionResource{Group: "apps.cozystack.io", Version: "v1alpha1", Resource: res.Resource}

	stored, err := api.Tracker().Get(gvr, "tenant-root", "etcd")
	if err != nil {
		t.Fatal(err)
	}

	object, ok := stored.(*unstructured.Unstructured)
	if !ok {
		t.Fatalf("stored object is a %T", stored)
	}

	object.Object["status"] = map[string]any{"conditions": []any{
		map[string]any{"type": "Ready", "status": "True", "lastTransitionTime": "2026-01-01T00:00:00Z"},
	}}

	err = api.Tracker().Update(gvr, object, "tenant-root")
	if err != nil {
		t.Fatal(err)
	}

	state := h.read("etcd")
	config := h.moduleConfig(map[string]tftypes.Value{
		"size":           tftypes.NewValue(tftypes.String, "8Gi"),
		"wait_for_ready": tftypes.NewValue(tftypes.Bool, true),
		"wait_timeout":   tftypes.NewValue(tftypes.String, "1s"),
	})

	applied, _ := h.apply(state, config, h.plan("plan", state, config, nil))
	h.failOn("apply", applied.Diagnostics)

	if got := summaries(applied.Diagnostics); !strings.Contains(got, "WARNING Readiness of Etcd did not change after the update") {
		t.Errorf("apply diagnostics = %q, want the warning", got)
	}
}
