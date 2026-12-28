package provider

import (
	"context"
	"maps"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/cockroachdb/errors"
	"github.com/cozystack/terraform-provider-cozystack/internal/client"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	rschema "github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tfprotov6"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime"
	dynamicfake "k8s.io/client-go/dynamic/fake"
	k8stesting "k8s.io/client-go/testing"
)

func registeredResource(t *testing.T, typeName string) func() resource.Resource {
	t.Helper()

	for _, factory := range New("test")().Resources(context.Background()) {
		var metadata resource.MetadataResponse

		factory().Metadata(context.Background(), resource.MetadataRequest{ProviderTypeName: "cozystack"}, &metadata)

		if metadata.TypeName == typeName {
			return factory
		}
	}

	t.Fatalf("no resource %s", typeName)

	return nil
}

func moduleServer(t *testing.T, name string, api *dynamicfake.FakeDynamicClient) (*kindServer, keepStoredKind) {
	t.Helper()

	kind := keepStoredKinds()[name]

	return newKindServer(t, kind.typeName, kind.schema(), client.New(api), registeredResource(t, kind.typeName)), kind
}

// moduleConfig is a configuration with the namespace and the given attributes.
func (h *kindServer) moduleConfig(attributes map[string]tftypes.Value) tftypes.Value {
	object, _ := h.objectType.(tftypes.Object)
	values := map[string]tftypes.Value{}

	for name, typ := range object.AttributeTypes {
		values[name] = tftypes.NewValue(typ, nil)
	}

	values[attrNamespace] = tftypes.NewValue(tftypes.String, "tenant-root")
	values["wait_timeout"] = tftypes.NewValue(tftypes.String, "5s")

	for name, value := range attributes {
		values[name] = value
	}

	return tftypes.NewValue(h.objectType, values)
}

func writes(api *dynamicfake.FakeDynamicClient) []string {
	var verbs []string

	for _, action := range api.Actions() {
		if verb := action.GetVerb(); verb != "get" && verb != "list" && verb != "watch" {
			verbs = append(verbs, verb)
		}
	}

	return verbs
}

func summaries(diagnostics []*tfprotov6.Diagnostic) string {
	parts := make([]string, 0, len(diagnostics))
	for _, diagnostic := range diagnostics {
		parts = append(parts, diagnostic.Severity.String()+" "+diagnostic.Summary+": "+diagnostic.Detail)
	}

	return strings.Join(parts, "\n")
}

func TestModuleCreateChangesOnlyWhatIsConfigured(t *testing.T) {
	t.Parallel()

	text := tftypes.Object{AttributeTypes: map[string]tftypes.Type{"cpu": tftypes.String, "memory": tftypes.String}}
	number := func(value int64) tftypes.Value { return tftypes.NewValue(tftypes.Number, value) }

	for name, test := range map[string]struct {
		attribute string
		value     tftypes.Value
		key       string
		want      any
	}{
		"etcd": {"replicas", number(5), "replicas", int64(5)},
		"ingress": {
			"resources", tftypes.NewValue(text, map[string]tftypes.Value{
				"cpu": tftypes.NewValue(tftypes.String, "2"), "memory": tftypes.NewValue(tftypes.String, nil),
			}),
			"resources",
			map[string]any{"cpu": "2", "memory": "512Mi"},
		},
		"bootbox": {"scheduling_class", tftypes.NewValue(tftypes.String, "slow"), "schedulingClass", "slow"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			spec := runtime.DeepCopyJSON(keepStoredKinds()[name].specs[0])
			spec["unknownToTheProvider"] = "kept"
			api := applicationAPI(keepStoredKinds()[name].res, name, runtime.DeepCopyJSON(spec))
			h, kind := moduleServer(t, name, api)

			none := tftypes.NewValue(h.objectType, nil)
			config := h.moduleConfig(map[string]tftypes.Value{test.attribute: test.value})
			planned := h.plan("plan", none, config, nil)

			if !strings.Contains(summaries(planned.Diagnostics), "WARNING The apply changes an existing "+kind.res.Kind) {
				t.Errorf("plan diagnostics = %q", summaries(planned.Diagnostics))
			}

			applied, state := h.apply(none, config, planned)
			h.failOn("create", applied.Diagnostics)

			spec[test.key] = test.want
			if got := liveSpec(t, client.New(api), kind.res, name); !reflect.DeepEqual(got, spec) {
				t.Errorf("spec after the create = %v, want %v", got, spec)
			}

			if again := h.plannedValue(state, config); !again.Equal(state) {
				t.Errorf("the plan after the create changes %v to %v", state, again)
			}
		})
	}
}

// The create of a module resource has no prior state to compare the plan with,
// so it writes even with no setting configured.
func TestModuleCreateWithoutSettingsWrites(t *testing.T) {
	t.Parallel()

	kind := keepStoredKinds()["etcd"]
	api := applicationAPI(kind.res, "etcd", runtime.DeepCopyJSON(kind.specs[0]))
	h, _ := moduleServer(t, "etcd", api)
	none := tftypes.NewValue(h.objectType, nil)
	config := h.moduleConfig(nil)

	applied, _ := h.apply(none, config, h.plan("plan", none, config, nil))
	h.failOn("create", applied.Diagnostics)

	if sent := writes(api); !slices.Equal(sent, []string{"update"}) {
		t.Errorf("writes = %v, want one update", sent)
	}
}

// addUnknownKeys adds a key that the provider does not know to every object that
// the schema describes in value.
func addUnknownKeys(attribute, value any, dotted string, keys map[string]string) {
	var objects []any

	switch attribute.(type) {
	case rschema.SingleNestedAttribute:
		objects = []any{value}
	case rschema.ListNestedAttribute:
		objects, _ = value.([]any)
	case rschema.MapNestedAttribute:
		entries, _ := value.(map[string]any)
		objects = slices.Collect(maps.Values(entries))
	}

	for _, object := range objects {
		fields, _ := object.(map[string]any)

		for name, key := range keys {
			if part, nested := strings.CutPrefix(name, dotted+"."); nested && !strings.Contains(part, ".") {
				addUnknownKeys(childAttribute(attribute, part), fields[key], name, keys)
			}
		}

		if fields != nil {
			fields["unknownToTheProvider"] = "kept"
		}
	}
}

// A create with the settings the object already has leaves it as it is, keys
// that the provider does not know included.
func TestModuleCreateKeepsUnknownKeysAtEveryDepth(t *testing.T) {
	t.Parallel()

	for typeName := range moduleCollections() {
		name := strings.TrimPrefix(typeName, "cozystack_")

		t.Run(name, func(t *testing.T) {
			t.Parallel()

			spec := runtime.DeepCopyJSON(moduleKinds()[name].spec)
			reference, kind := moduleServer(t, name, applicationAPI(keepStoredKinds()[name].res, name, runtime.DeepCopyJSON(spec)))
			state, configured := reference.read(name), map[string]tftypes.Value{}

			keys := moduleKinds()[name].keys
			for attribute, key := range keys {
				if !strings.Contains(attribute, ".") {
					configured[attribute] = rawAttribute(t, state, attribute)
					addUnknownKeys(kind.schema().Attributes[attribute], spec[key], attribute, keys)
				}
			}

			api := applicationAPI(kind.res, name, runtime.DeepCopyJSON(spec))
			h, _ := moduleServer(t, name, api)
			none, config := tftypes.NewValue(h.objectType, nil), h.moduleConfig(configured)

			applied, _ := h.apply(none, config, h.plan("plan", none, config, nil))
			h.failOn("create", applied.Diagnostics)

			if got := liveSpec(t, client.New(api), kind.res, name); !reflect.DeepEqual(got, spec) {
				t.Errorf("spec after the create = %v, want %v", got, spec)
			}
		})
	}
}

func TestBootboxCreateKeepsTheFieldsOfAMachine(t *testing.T) {
	t.Parallel()

	machine := runtime.DeepCopyJSON(map[string]any{
		"hostname": "node1", "arch": "amd64", "uefi": true, "leaseTime": int64(60),
		"ip":  map[string]any{"address": "192.0.2.10", "gateway": "192.0.2.1", "netmask": "255.255.255.0"},
		"mac": []any{"02:00:00:00:00:01"}, "nameServers": []any{"192.0.2.1"}, "timeServers": []any{"192.0.2.2"},
	})
	other := runtime.DeepCopyJSON(machine)
	other["hostname"] = "node0"

	api := applicationAPI(client.BootBoxResource(), "bootbox", map[string]any{"machines": []any{other, machine}, "whitelistHTTP": true})
	h, kind := moduleServer(t, "bootbox", api)
	none := tftypes.NewValue(h.objectType, nil)

	var entries []tftypes.Value

	stored := rawAttribute(t, h.read("bootbox"), "machines")
	if err := stored.As(&entries); err != nil {
		t.Fatal(err)
	}

	// The configuration names the machines in another order than the object.
	configured := func(leaseTime int64) tftypes.Value {
		fields := map[string]tftypes.Value{}
		if err := entries[1].As(&fields); err != nil {
			t.Fatal(err)
		}

		fields["lease_time"] = tftypes.NewValue(tftypes.Number, leaseTime)
		for _, name := range []string{"mac", "name_servers", "time_servers"} {
			fields[name] = tftypes.NewValue(fields[name].Type(), nil)
		}

		return h.moduleConfig(map[string]tftypes.Value{
			"machines": tftypes.NewValue(stored.Type(), []tftypes.Value{tftypes.NewValue(entries[1].Type(), fields), entries[0]}),
		})
	}

	config := configured(3600)
	applied, state := h.apply(none, config, h.plan("plan", none, config, nil))
	h.failOn("create", applied.Diagnostics)

	machine["leaseTime"] = int64(3600)

	if got := liveSpec(t, client.New(api), kind.res, "bootbox")["machines"]; !reflect.DeepEqual(got, []any{machine, other}) {
		t.Errorf("machines after the create = %v, want %v", got, []any{machine, other})
	}

	if again := h.plannedValue(state, config); !again.Equal(state) {
		t.Errorf("the plan after the create changes %v to %v", state, again)
	}

	config = configured(7200)
	planned := h.plan("plan", state, config, nil)

	after, err := planned.PlannedState.Unmarshal(h.objectType)
	if err != nil {
		t.Fatal(err)
	}

	changes, err := state.Diff(after)
	if err != nil {
		t.Fatal(err)
	}

	if !slices.ContainsFunc(changes, func(change tftypes.ValueDiff) bool { return strings.Contains(change.Path.String(), `"mac"`) }) {
		t.Errorf("the plan of the next update does not show mac: %v", changes)
	}

	applied, _ = h.apply(state, config, planned)
	h.failOn("update", applied.Diagnostics)

	machine["leaseTime"] = int64(7200)
	for _, key := range []string{"mac", "nameServers", "timeServers"} {
		delete(machine, key)
	}

	if got := liveSpec(t, client.New(api), kind.res, "bootbox")["machines"]; !reflect.DeepEqual(got, []any{machine, other}) {
		t.Errorf("machines after the update = %v, want %v", got, []any{machine, other})
	}
}

const (
	mapEntries   = "a create stops over a left out key"
	leftOutValue = "a create stops over a left out value"
	follows      = "a create stops when left out over another value"
	wholeList    = "a create replaces the list"
)

// moduleCollections says what a create of each settings resource does with every
// list and map, and with every attribute that follows the configuration. A list
// of objects has the attribute that names its entries.
func moduleCollections() map[string]map[string]string {
	return map[string]map[string]string{
		"cozystack_bootbox": {
			"machines": "hostname", "machines.mac": wholeList, "machines.name_servers": wholeList, "machines.time_servers": wholeList,
			"whitelist": leftOutValue, "whitelist_http": follows,
		},
		"cozystack_etcd":         {},
		"cozystack_ingress":      {"whitelist": leftOutValue},
		"cozystack_computeplane": {"node_groups": mapEntries, "node_groups.gpus": "name", "node_groups.roles": wholeList},
		"cozystack_seaweedfs": {
			"filer.whitelist": leftOutValue + ", " + follows,
			"volume.pools":    mapEntries, "volume.zones": mapEntries, "volume.zones.pools": mapEntries,
		},
		"cozystack_monitoring": {
			"logs_storages": "name", "metrics_storages": "name", "tracing_storages": "name", "oidc": follows, "oidc.users": "email",
			"alerta.alerts.email.alertnames": wholeList, "alerta.alerts.email.severities": wholeList,
			"alerta.alerts.slack.disabled_severity": wholeList, "alerta.alerts.telegram.disabled_severity": wholeList,
			"tracing_collector.redact_attributes": leftOutValue,
		},
	}
}

func followsConfiguration(attribute any) bool {
	flag, _ := attribute.(rschema.BoolAttribute)

	return flag.Default != nil || carriesModifier[defaultsWhenLeftOutModifier](attribute) || carriesModifier[emptyWhenLeftOutModifier](attribute) ||
		carriesModifier[nullWhenLeftOutModifier](attribute) || carriesModifier[falseWhenLeftOutModifier](attribute)
}

func collections(attributes map[string]rschema.Attribute, prefix string, found map[string]string) {
	for name, attribute := range attributes {
		dotted := childPath(prefix, name)

		switch nested := attribute.(type) {
		case rschema.SingleNestedAttribute:
			collections(nested.Attributes, dotted, found)
		case rschema.ListNestedAttribute:
			found[dotted] = entryKey(nested)
			collections(nested.NestedObject.Attributes, dotted, found)
		case rschema.MapNestedAttribute:
			found[dotted] = mapEntries
			collections(nested.NestedObject.Attributes, dotted, found)
		case rschema.ListAttribute:
			found[dotted] = wholeList
			if isProtective(attribute, dotted) {
				found[dotted] = leftOutValue
			}
		case rschema.MapAttribute, rschema.SetAttribute, rschema.SetNestedAttribute:
			found[dotted] = "not handled"
		}

		if prefix == "" && (name == "wait_for_ready" || name == "wait_timeout") {
			continue
		}

		if followsConfiguration(attribute) {
			found[dotted] = strings.TrimPrefix(found[dotted]+", "+follows, ", ")
		}
	}
}

func TestCollectionsOfModulesAreKnown(t *testing.T) {
	t.Parallel()

	got := map[string]map[string]string{}

	for _, factory := range New("test")().Resources(context.Background()) {
		created := factory()
		if !strings.Contains(reflect.TypeOf(created).String(), "moduleResource[") {
			continue
		}

		var (
			metadata resource.MetadataResponse
			schema   resource.SchemaResponse
		)

		created.Metadata(context.Background(), resource.MetadataRequest{ProviderTypeName: "cozystack"}, &metadata)
		created.Schema(context.Background(), resource.SchemaRequest{}, &schema)

		got[metadata.TypeName] = map[string]string{}
		collections(schema.Schema.Attributes, "", got[metadata.TypeName])
	}

	if want := moduleCollections(); !reflect.DeepEqual(got, want) {
		t.Errorf("collections = %v, want %v", got, want)
	}
}

func TestModuleCreateStopsOverAnUnseenChange(t *testing.T) {
	t.Parallel()

	machine := func(hostname string) any {
		return map[string]any{
			"hostname": hostname, "arch": "amd64", "uefi": true, "leaseTime": int64(60),
			"ip": map[string]any{"address": "192.0.2.10", "gateway": "192.0.2.1", "netmask": "255.255.255.0"},
		}
	}

	pool := map[string]any{"diskType": "ssd"}
	group := func(gpus ...string) any {
		names := make([]any, 0, len(gpus))
		for _, name := range gpus {
			names = append(names, map[string]any{"name": name})
		}

		return map[string]any{"maxReplicas": int64(1), "roles": []any{"ingress-nginx"}, "gpus": names}
	}
	stack := func(name string) any { return map[string]any{"name": name, "storage": "10Gi"} }
	user := func(email, role string) map[string]any { return map[string]any{"email": email, "role": role} }

	for name, test := range map[string]struct {
		kind, attribute  string
		live, configured map[string]any
		names            string
	}{
		"machines": {
			"bootbox", "machines",
			map[string]any{"machines": []any{machine("node2"), machine("node1"), machine("node0")}},
			map[string]any{"machines": []any{machine("node1"), machine("node3")}},
			`machines["node0"], machines["node2"]`,
		},
		"machines of one name": {
			"bootbox", "machines",
			map[string]any{"machines": []any{machine("node1"), machine("node1")}},
			map[string]any{"machines": []any{machine("node1")}},
			`machines["node1"]`,
		},
		"networks": {
			"bootbox", "whitelist",
			map[string]any{"whitelist": []any{"192.0.2.0/24", "198.51.100.0/24"}, "whitelistHTTP": true},
			map[string]any{"whitelist": []any{"203.0.113.0/24", "198.51.100.0/24"}, "whitelistHTTP": true},
			`whitelist["192.0.2.0/24"]`,
		},
		"open HTTP": {"bootbox", "whitelist_http", map[string]any{"whitelistHTTP": false}, nil, "whitelist_http"},
		"logs storages": {
			"monitoring", "logs_storages",
			map[string]any{"logsStorages": []any{stack("generic"), stack("own")}},
			map[string]any{"logsStorages": []any{stack("own")}},
			`logs_storages["generic"]`,
		},
		"metrics storages": {
			"monitoring", "metrics_storages",
			map[string]any{"metricsStorages": []any{stack("shortterm"), stack("longterm")}},
			map[string]any{"metricsStorages": []any{stack("other")}},
			`metrics_storages["longterm"], metrics_storages["shortterm"]`,
		},
		"tracing storages": {
			"monitoring", "tracing_storages",
			map[string]any{"tracingStorages": []any{stack("generic")}},
			map[string]any{"tracingStorages": []any{}},
			`tracing_storages["generic"]`,
		},
		"users": {
			"monitoring", "oidc",
			map[string]any{"oidc": grafanaOIDC("System", user("a@example.com", "Admin"), user("b@example.com", "Viewer"))},
			map[string]any{"oidc": grafanaOIDC("System", user("a@example.com", "Editor"))},
			`oidc.users["b@example.com"]`,
		},
		"redacted attributes": {
			"monitoring", "tracing_collector",
			map[string]any{"tracingCollector": map[string]any{"redactAttributes": []any{"db.statement", "http.url"}}},
			map[string]any{"tracingCollector": map[string]any{"redactAttributes": []any{"http.url", "user.id"}}},
			`tracing_collector.redact_attributes["db.statement"]`,
		},
		"OIDC": {
			"monitoring", "oidc", map[string]any{"oidc": grafanaOIDC("System", user("a@example.com", "Admin"))}, nil, "oidc",
		},
		"node groups": {
			"computeplane", "node_groups",
			map[string]any{"nodeGroups": map[string]any{"general": group(), "other": group("a"), "third": group()}},
			map[string]any{"nodeGroups": map[string]any{"other": group("a")}},
			`node_groups["general"], node_groups["third"]`,
		},
		"GPUs of a node group": {
			"computeplane", "node_groups",
			map[string]any{"nodeGroups": map[string]any{"general": group("a", "b", "b")}},
			map[string]any{"nodeGroups": map[string]any{"general": group("b")}},
			`node_groups["general"].gpus["a"], node_groups["general"].gpus["b"]`,
		},
		"zones and pools": {
			"seaweedfs", "volume",
			map[string]any{"volume": map[string]any{
				"pools": map[string]any{"fast": pool, "slow": pool},
				"zones": map[string]any{"a": map[string]any{"pools": map[string]any{"fast": pool, "slow": pool}}, "b": map[string]any{}},
			}},
			map[string]any{"volume": map[string]any{
				"pools": map[string]any{"fast": pool},
				"zones": map[string]any{"a": map[string]any{"pools": map[string]any{"slow": pool}}},
			}},
			`volume.pools["slow"], volume.zones["a"].pools["fast"], volume.zones["b"]`,
		},
		"networks of a filer": {
			"seaweedfs", "filer",
			map[string]any{"filer": map[string]any{"replicas": int64(2), "whitelist": []any{"192.0.2.0/24", "198.51.100.0/24"}}},
			map[string]any{"filer": map[string]any{"replicas": int64(2), "whitelist": []any{"198.51.100.0/24"}}},
			`filer.whitelist["192.0.2.0/24"]`,
		},
		"no machines": {
			"bootbox", "machines",
			map[string]any{"machines": []any{machine("node1")}},
			map[string]any{"machines": []any{}},
			`machines["node1"]`,
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			res := keepStoredKinds()[test.kind].res
			api := applicationAPI(res, test.kind, runtime.DeepCopyJSON(test.live))
			h, _ := moduleServer(t, test.kind, api)

			none := tftypes.NewValue(h.objectType, nil)
			imported := h.read(test.kind)
			config := h.moduleConfig(nil)

			if test.configured != nil {
				reference, _ := moduleServer(t, test.kind, applicationAPI(res, test.kind, runtime.DeepCopyJSON(test.configured)))
				config = h.moduleConfig(map[string]tftypes.Value{test.attribute: rawAttribute(t, reference.read(test.kind), test.attribute)})
			}

			applied, state := h.apply(none, config, h.plan("plan", none, config, nil))
			if got := summaries(applied.Diagnostics); !strings.HasPrefix(got, "ERROR ") || !strings.Contains(got, "/"+test.kind+": "+test.names+": "+errUnseenChange.Error()) {
				t.Errorf("create diagnostics = %q, want an error that names %s", got, test.names)
			}

			if got := writes(api); len(got) > 0 {
				t.Errorf("the create sent %v", got)
			}

			if !state.IsNull() {
				t.Errorf("state after the create = %v", state)
			}

			applied, _ = h.apply(imported, config, h.plan("plan", imported, config, nil))
			h.failOn("update after an import", applied.Diagnostics)
		})

		if test.configured == nil || test.attribute == "oidc" {
			continue
		}

		t.Run(name+" left out", func(t *testing.T) {
			t.Parallel()

			res := keepStoredKinds()[test.kind].res
			api := applicationAPI(res, test.kind, runtime.DeepCopyJSON(test.live))
			h, _ := moduleServer(t, test.kind, api)
			none, config := tftypes.NewValue(h.objectType, nil), h.moduleConfig(nil)

			applied, _ := h.apply(none, config, h.plan("plan", none, config, nil))
			h.failOn("create", applied.Diagnostics)

			for spec, want := range test.live {
				if got := liveSpec(t, client.New(api), res, test.kind)[spec]; !reflect.DeepEqual(got, want) {
					t.Errorf("%s = %v, want %v", spec, got, want)
				}
			}
		})
	}
}

// The create fills the entries from the object it writes over, not from the one
// it found first.
func TestBootboxCreateKeepsAFieldThatChangesMeanwhile(t *testing.T) {
	t.Parallel()

	machine := func(address string) map[string]any {
		out := map[string]any{
			"hostname": "node1", "arch": "amd64", "uefi": true, "leaseTime": int64(60),
			"ip": map[string]any{"address": "192.0.2.10", "gateway": "192.0.2.1", "netmask": "255.255.255.0"},
		}
		if address != "" {
			out["mac"] = []any{address}
		}

		return out
	}
	spec := func(machines ...any) map[string]any {
		return map[string]any{"machines": machines, "whitelistHTTP": true}
	}
	first, second := "02:00:00:00:00:01", "02:00:00:00:00:09"

	for name, test := range map[string]struct {
		found    string
		conflict bool
	}{
		"changed":                  {first, false},
		"added":                    {"", false},
		"changed after a conflict": {first, true},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			res := client.BootBoxResource()
			reference, _ := moduleServer(t, "bootbox", applicationAPI(res, "bootbox", spec(machine(""))))
			api := applicationAPI(res, "bootbox", spec(machine(test.found)))
			h, _ := moduleServer(t, "bootbox", api)

			changed := applicationAPI(res, "bootbox", spec(machine(second)))
			reads, sent := 0, []any(nil)

			api.PrependReactor("get", "bootboxes", func(action k8stesting.Action) (bool, runtime.Object, error) {
				reads++
				if reads == 1 || test.conflict && reads == 2 {
					return false, nil, nil
				}

				object, err := changed.Invokes(action, nil)

				return true, object, errors.Wrap(err, "reading the changed object")
			})
			api.PrependReactor("update", "bootboxes", func(action k8stesting.Action) (bool, runtime.Object, error) {
				if test.conflict && reads == 2 {
					return true, nil, apierrors.NewConflict(action.GetResource().GroupResource(), "bootbox", nil)
				}

				update, _ := action.(k8stesting.UpdateAction)
				object, _ := update.GetObject().(*unstructured.Unstructured)
				sent, _, _ = unstructured.NestedSlice(object.Object, "spec", "machines")

				return true, object, nil
			})

			none := tftypes.NewValue(h.objectType, nil)
			config := h.moduleConfig(map[string]tftypes.Value{"machines": rawAttribute(t, reference.read("bootbox"), "machines")})

			applied, _ := h.apply(none, config, h.plan("plan", none, config, nil))
			h.failOn("create", applied.Diagnostics)

			if want := []any{machine(second)}; !reflect.DeepEqual(sent, want) {
				t.Errorf("machines sent = %v, want %v", sent, want)
			}
		})
	}
}

func TestBootboxCreateMatchesTheMachines(t *testing.T) {
	t.Parallel()

	machine := func(hostname any, more map[string]any) any {
		out := map[string]any{
			"hostname": hostname, "arch": "amd64", "uefi": true, "leaseTime": int64(60),
			"ip": map[string]any{"address": "192.0.2.10", "gateway": "192.0.2.1", "netmask": "255.255.255.0"},
		}
		maps.Copy(out, more)

		return out
	}
	first := map[string]any{"mac": []any{"02:00:00:00:00:01"}}
	second := map[string]any{"mac": []any{"02:00:00:00:00:02"}}
	newer := map[string]any{"ip": map[string]any{"address": "192.0.2.10", "gateway": "192.0.2.1", "netmask": "255.255.255.0", "mtu": int64(9000)}}

	for name, test := range map[string]struct{ live, configured, want []any }{
		"a numeric name": {
			[]any{machine(int64(123), first)}, []any{machine("123", nil)}, []any{machine("123", first)},
		},
		"one name of two types": {
			[]any{machine(int64(123), first), machine("123", nil)}, nil, []any{machine(int64(123), first), machine("123", nil)},
		},
		"no name and an empty one": {
			[]any{machine(nil, nil), machine("", first)}, nil, []any{machine(nil, nil), machine("", first)},
		},
		"machines of one name": {
			[]any{machine("a", first), machine("a", second)},
			[]any{machine("a", nil), machine("a", nil)},
			[]any{machine("a", first), machine("a", second)},
		},
		"an unknown key in a block": {
			[]any{machine("a", newer)}, []any{machine("a", nil)}, []any{machine("a", newer)},
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			res := client.BootBoxResource()
			spec := func(machines []any) map[string]any {
				return runtime.DeepCopyJSON(map[string]any{"machines": machines, "whitelistHTTP": true})
			}
			api := applicationAPI(res, "bootbox", spec(test.live))
			h, _ := moduleServer(t, "bootbox", api)
			none, config := tftypes.NewValue(h.objectType, nil), h.moduleConfig(nil)

			if test.configured != nil {
				reference, _ := moduleServer(t, "bootbox", applicationAPI(res, "bootbox", spec(test.configured)))
				config = h.moduleConfig(map[string]tftypes.Value{"machines": rawAttribute(t, reference.read("bootbox"), "machines")})
			}

			applied, _ := h.apply(none, config, h.plan("plan", none, config, nil))
			h.failOn("create", applied.Diagnostics)

			if got := liveSpec(t, client.New(api), res, "bootbox")["machines"]; !reflect.DeepEqual(got, test.want) {
				t.Errorf("machines = %v, want %v", got, test.want)
			}
		})
	}
}

func TestModuleCreateWritesTheConfiguredValueOverAnother(t *testing.T) {
	t.Parallel()

	block := func(address string) any {
		return map[string]any{"address": address, "gateway": "192.0.2.1", "netmask": "255.255.255.0"}
	}
	machine := func(hostname string, ip any, more map[string]any) any {
		out := map[string]any{"hostname": hostname, "arch": "amd64", "uefi": true, "leaseTime": int64(60), "ip": ip}
		maps.Copy(out, more)

		return out
	}
	list := func(machines ...any) map[string]any { return map[string]any{"machines": machines} }
	first := map[string]any{"mac": []any{"02:00:00:00:00:01"}, "unknownToTheProvider": "kept"}
	second := map[string]any{"mac": []any{"02:00:00:00:00:02"}}
	both := map[string]any{"mac": []any{"02:00:00:00:00:02"}, "unknownToTheProvider": "kept"}
	address, other := block("192.0.2.10"), block("192.0.2.11")

	for name, test := range map[string]struct {
		kind, attribute        string
		live, configured, want map[string]any
	}{
		"a new machine before a known one": {
			"bootbox", "machines",
			list(machine("a", address, first)),
			list(machine("b", other, nil), machine("a", address, nil)),
			list(machine("b", other, nil), machine("a", address, first)),
		},
		"another list of an entry": {
			"bootbox", "machines", list(machine("a", address, first)), list(machine("a", address, second)), list(machine("a", address, both)),
		},
		"another field of a block": {
			"bootbox", "machines", list(machine("a", address, nil)), list(machine("a", other, nil)), list(machine("a", other, nil)),
		},
		"a block over null": {
			"bootbox", "machines", list(machine("a", nil, nil)), list(machine("a", address, nil)), list(machine("a", address, nil)),
		},
		"another network": {
			"ingress", "whitelist",
			map[string]any{"whitelist": []any{"192.0.2.0/24"}},
			map[string]any{"whitelist": []any{"198.51.100.0/24", "192.0.2.0/24"}},
			map[string]any{"whitelist": []any{"198.51.100.0/24", "192.0.2.0/24"}},
		},
		"a new group and another size": {
			"computeplane", "node_groups",
			map[string]any{"nodeGroups": map[string]any{"a": map[string]any{"diskSize": "20Gi", "storageClass": "own", "unknownToTheProvider": "kept"}}},
			map[string]any{"nodeGroups": map[string]any{"a": map[string]any{"diskSize": "30Gi"}, "b": map[string]any{"diskSize": "40Gi"}}},
			map[string]any{"nodeGroups": map[string]any{
				"a": map[string]any{"diskSize": "30Gi", "storageClass": "own", "unknownToTheProvider": "kept"}, "b": map[string]any{"diskSize": "40Gi"},
			}},
		},
		"a new pool of a zone": {
			"seaweedfs", "volume",
			map[string]any{"volume": map[string]any{"zones": map[string]any{"a": map[string]any{
				"size": "10Gi", "pools": map[string]any{"fast": map[string]any{"diskType": "ssd", "size": "5Gi"}},
			}}}},
			map[string]any{"volume": map[string]any{"zones": map[string]any{"a": map[string]any{
				"pools": map[string]any{"fast": map[string]any{"diskType": "nvme"}, "slow": map[string]any{"diskType": "hdd"}},
			}}}},
			map[string]any{"volume": map[string]any{"zones": map[string]any{"a": map[string]any{
				"size": "10Gi", "pools": map[string]any{"fast": map[string]any{"diskType": "nvme", "size": "5Gi"}, "slow": map[string]any{"diskType": "hdd"}},
			}}}},
		},
		"another JSON object": {
			"etcd", "affinity",
			map[string]any{"affinity": map[string]any{"nodeAffinity": map[string]any{}}},
			map[string]any{"affinity": map[string]any{"podAffinity": map[string]any{}}},
			map[string]any{"affinity": map[string]any{"podAffinity": map[string]any{}}},
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			res := keepStoredKinds()[test.kind].res
			reference, _ := moduleServer(t, test.kind, applicationAPI(res, test.kind, runtime.DeepCopyJSON(test.configured)))
			api := applicationAPI(res, test.kind, runtime.DeepCopyJSON(test.live))
			h, _ := moduleServer(t, test.kind, api)
			none := tftypes.NewValue(h.objectType, nil)
			config := h.moduleConfig(map[string]tftypes.Value{test.attribute: rawAttribute(t, reference.read(test.kind), test.attribute)})

			applied, _ := h.apply(none, config, h.plan("plan", none, config, nil))
			h.failOn("create", applied.Diagnostics)

			for key, want := range test.want {
				if got := liveSpec(t, client.New(api), res, test.kind)[key]; !reflect.DeepEqual(got, want) {
					t.Errorf("%s = %v, want %v", key, got, want)
				}
			}
		})
	}
}

func TestModuleCreateStopsOverAnUnreadableValue(t *testing.T) {
	t.Parallel()

	for name, test := range map[string]struct {
		live map[string]any
		path string
	}{
		"etcd":         {map[string]any{"replicas": "many"}, "replicas"},
		"ingress":      {map[string]any{"replicas": "many"}, "replicas"},
		"bootbox":      {map[string]any{"machines": "many"}, "machines"},
		"monitoring":   {map[string]any{"grafana": []any{}}, "grafana"},
		"seaweedfs":    {map[string]any{"filer": []any{}}, "filer"},
		"computeplane": {map[string]any{"nodeGroups": []any{}}, "node_groups"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			api := applicationAPI(keepStoredKinds()[name].res, name, test.live)
			h, _ := moduleServer(t, name, api)
			none, config := tftypes.NewValue(h.objectType, nil), h.moduleConfig(nil)

			applied, _ := h.apply(none, config, h.plan("plan", none, config, nil))
			if got := summaries(applied.Diagnostics); !strings.Contains(got, "ERROR ") || !strings.Contains(got, test.path) {
				t.Errorf("create diagnostics = %q, want an error about %s", got, test.path)
			}

			if got := writes(api); len(got) > 0 {
				t.Errorf("the create sent %v", got)
			}
		})
	}
}

// storage is a configured entry of the list, with every field left out but those given.
func storage(list tftypes.Type, fields map[string]string) tftypes.Value {
	entries, _ := list.(tftypes.List)
	entry, _ := entries.ElementType.(tftypes.Object)
	values := map[string]tftypes.Value{}

	for name, typ := range entry.AttributeTypes {
		values[name] = tftypes.NewValue(typ, nil)
	}

	for name, value := range fields {
		values[name] = tftypes.NewValue(tftypes.String, value)
	}

	return tftypes.NewValue(list, []tftypes.Value{tftypes.NewValue(entry, values)})
}

func TestModuleCreateKeepsTheFieldsOfAListedStorage(t *testing.T) {
	t.Parallel()

	for attribute, key := range map[string]string{
		"logs_storages": "logsStorages", "metrics_storages": "metricsStorages", "tracing_storages": "tracingStorages",
	} {
		t.Run(attribute, func(t *testing.T) {
			t.Parallel()

			entry := map[string]any{"name": "main", "retentionPeriod": "3", "storage": "50Gi", "storageClassName": "own"}
			config := map[string]string{"name": "main", "retention_period": "7"}

			if attribute == "metrics_storages" {
				entry["deduplicationInterval"], config["deduplication_interval"] = "15s", "15s"
				entry["vminsert"] = map[string]any{"maxAllowed": map[string]any{"cpu": "2", "memory": "1Gi"}}
			}

			api := applicationAPI(client.MonitoringResource(), "monitoring", map[string]any{key: []any{entry}})
			h, kind := moduleServer(t, "monitoring", api)
			none := tftypes.NewValue(h.objectType, nil)
			object, _ := h.objectType.(tftypes.Object)
			configured := h.moduleConfig(map[string]tftypes.Value{attribute: storage(object.AttributeTypes[attribute], config)})

			applied, state := h.apply(none, configured, h.plan("plan", none, configured, nil))
			h.failOn("create", applied.Diagnostics)

			want := runtime.DeepCopyJSON(entry)
			want["retentionPeriod"] = "7"

			if got := liveSpec(t, client.New(api), kind.res, "monitoring")[key]; !reflect.DeepEqual(got, []any{want}) {
				t.Errorf("%s = %v, want %v", key, got, want)
			}

			if again := h.plannedValue(state, configured); !again.Equal(state) {
				t.Errorf("the plan after the create changes %v to %v", state, again)
			}

			config["retention_period"], want["retentionPeriod"] = "9", "9"
			configured = h.moduleConfig(map[string]tftypes.Value{attribute: storage(object.AttributeTypes[attribute], config)})

			applied, _ = h.apply(state, configured, h.plan("plan", state, configured, nil))
			h.failOn("update", applied.Diagnostics)

			if attribute == "metrics_storages" {
				delete(want, "storageClassName")
				delete(want, "vminsert")
			}

			if got := liveSpec(t, client.New(api), kind.res, "monitoring")[key]; !reflect.DeepEqual(got, []any{want}) {
				t.Errorf("%s after the update = %v, want %v", key, got, want)
			}
		})
	}
}

func TestModuleCreateKeepsTheFieldsOfAnEntryOfAMap(t *testing.T) {
	t.Parallel()

	pool := map[string]any{"diskType": "ssd", "replicas": int64(4), "size": "5Gi", "storageClass": "own"}

	for name, test := range map[string]struct {
		kind, attribute  string
		live, configured map[string]any
	}{
		"node groups": {
			"computeplane", "node_groups",
			map[string]any{"nodeGroups": map[string]any{"general": map[string]any{
				"minReplicas": int64(2), "maxReplicas": int64(5), "instanceType": "u1.large", "diskSize": "90Gi", "storageClass": "own",
				"maxUnavailable": int64(1), "roles": []any{"ingress-nginx"}, "gpus": []any{map[string]any{"name": "a"}},
				"resources": map[string]any{"cpu": "4", "memory": "8Gi"},
			}}},
			map[string]any{"nodeGroups": map[string]any{"general": map[string]any{"maxReplicas": int64(5)}}},
		},
		"zones and pools": {
			"seaweedfs", "volume",
			map[string]any{"volume": map[string]any{
				"diskType": "hdd",
				"pools":    map[string]any{"fast": pool},
				"zones": map[string]any{"a": map[string]any{
					"dataCenter": "dc1", "nodeSelector": "x: y", "replicas": int64(1), "size": "50Gi", "storageClass": "own",
					"pools": map[string]any{"fast": pool},
				}},
			}},
			map[string]any{"volume": map[string]any{
				"pools": map[string]any{"fast": map[string]any{"diskType": "ssd"}},
				"zones": map[string]any{"a": map[string]any{"pools": map[string]any{"fast": map[string]any{"diskType": "ssd"}}}},
			}},
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			res := keepStoredKinds()[test.kind].res
			reference, _ := moduleServer(t, test.kind, applicationAPI(res, test.kind, runtime.DeepCopyJSON(test.configured)))
			api := applicationAPI(res, test.kind, runtime.DeepCopyJSON(test.live))
			h, _ := moduleServer(t, test.kind, api)
			none := tftypes.NewValue(h.objectType, nil)
			config := h.moduleConfig(map[string]tftypes.Value{test.attribute: rawAttribute(t, reference.read(test.kind), test.attribute)})

			applied, state := h.apply(none, config, h.plan("plan", none, config, nil))
			h.failOn("create", applied.Diagnostics)

			spec := liveSpec(t, client.New(api), res, test.kind)
			for key, want := range test.live {
				if !reflect.DeepEqual(spec[key], want) {
					t.Errorf("%s = %v, want %v", key, spec[key], want)
				}
			}

			if again := h.plannedValue(state, config); !again.Equal(state) {
				t.Errorf("the plan after the create changes %v to %v", state, again)
			}
		})
	}
}

func TestModuleClearsTheSchedulingClass(t *testing.T) {
	t.Parallel()

	for _, name := range []string{"etcd", "ingress", "bootbox", "monitoring", "seaweedfs"} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			api := applicationAPI(keepStoredKinds()[name].res, name, map[string]any{"schedulingClass": "fast"})
			h, kind := moduleServer(t, name, api)
			none := tftypes.NewValue(h.objectType, nil)
			config := h.moduleConfig(map[string]tftypes.Value{"scheduling_class": tftypes.NewValue(tftypes.String, "")})

			applied, state := h.apply(none, config, h.plan("plan", none, config, nil))
			h.failOn("create", applied.Diagnostics)

			if got := liveSpec(t, client.New(api), kind.res, name)["schedulingClass"]; got != "" {
				t.Errorf("schedulingClass = %v, want an empty string", got)
			}

			if got := rawAttribute(t, state, "scheduling_class"); !got.Equal(tftypes.NewValue(tftypes.String, "")) {
				t.Errorf("scheduling_class in state = %v, want an empty string", got)
			}
		})
	}
}

func TestMonitoringUpdateKeepsTheKeysOutsideTheAPISchema(t *testing.T) {
	t.Parallel()

	slack := map[string]any{"url": "", "dashboardUrl": "https://alerta.example.com", "summaryFmt": "{{ alert.event }}"}
	agent := map[string]any{"inlineScrapeConfig": "- job_name: a\n"}
	api := applicationAPI(client.MonitoringResource(), "monitoring", map[string]any{
		"alerta": map[string]any{"alerts": map[string]any{"slack": slack}}, "vmagent": agent,
	})
	h, kind := moduleServer(t, "monitoring", api)
	state, private := tftypes.NewValue(h.objectType, nil), []byte(nil)

	for step, attributes := range []map[string]tftypes.Value{
		{"host": tftypes.NewValue(tftypes.String, "a.example.com")},
		{"host": tftypes.NewValue(tftypes.String, "b.example.com")},
		{"vmagent": terraformValue(t, schemaBlock(h.schema, map[string]attr.Value{"inline_scrape_config": types.StringValue("- job_name: b\n")}, "vmagent"))},
		{"host": tftypes.NewValue(tftypes.String, "c.example.com"), "vmagent": terraformValue(t, schemaBlock(h.schema, nil, "vmagent"))},
	} {
		if step == 2 {
			agent["inlineScrapeConfig"] = "- job_name: b\n"
		}

		config := h.moduleConfig(attributes)
		applied, next := h.apply(state, config, h.plan("plan", state, config, private))
		h.failOn("apply", applied.Diagnostics)

		state, private = next, applied.Private

		spec := liveSpec(t, client.New(api), kind.res, "monitoring")
		if got, _, _ := unstructured.NestedMap(spec, "alerta", "alerts", "slack"); !reflect.DeepEqual(got, slack) {
			t.Errorf("step %d: slack = %v, want %v", step, got, slack)
		}

		if got, _, _ := unstructured.NestedMap(spec, "vmagent"); !reflect.DeepEqual(got, agent) {
			t.Errorf("step %d: vmagent = %v, want %v", step, got, agent)
		}
	}
}

func TestNodeGroupKeepsTheKeysOutsideTheAPISchema(t *testing.T) {
	t.Parallel()

	stored := map[string]any{
		"diskSize": "20Gi", "logSerialConsole": true, "maxNodeProvisionTime": "40m", "maxUnhealthy": "30%", "nodeStartupTimeout": "25m",
		"podCpuLimit": "4", "podCpuRequest": "2", "readyFalseTimeout": "15m", "readyUnknownTimeout": "6m",
	}
	attributes := map[string]string{
		"logSerialConsole": "log_serial_console", "maxNodeProvisionTime": "max_node_provision_time", "maxUnhealthy": "max_unhealthy",
		"nodeStartupTimeout": "node_startup_timeout", "podCpuLimit": "pod_cpu_limit", "podCpuRequest": "pod_cpu_request",
		"readyFalseTimeout": "ready_false_timeout", "readyUnknownTimeout": "ready_unknown_timeout",
	}

	reference, _ := moduleServer(t, "computeplane", applicationAPI(client.ComputePlaneResource(), "computeplane", nil))
	group := func(fields map[string]tftypes.Value) map[string]tftypes.Value {
		return map[string]tftypes.Value{"node_groups": withFields(t, reference, "node_groups", fields)}
	}
	size := func(value string) map[string]tftypes.Value {
		return map[string]tftypes.Value{"disk_size": tftypes.NewValue(tftypes.String, value)}
	}

	api := applicationAPI(client.ComputePlaneResource(), "computeplane", map[string]any{"nodeGroups": map[string]any{"general": runtime.DeepCopyJSON(stored)}})
	h, kind := moduleServer(t, "computeplane", api)
	state, private := tftypes.NewValue(h.objectType, nil), []byte(nil)

	apply := func(step string, fields map[string]tftypes.Value) map[string]any {
		t.Helper()

		config := h.moduleConfig(group(fields))
		applied, next := h.apply(state, config, h.plan(step, state, config, private))
		h.failOn(step, applied.Diagnostics)

		state, private = next, applied.Private
		groups, _ := liveSpec(t, client.New(api), kind.res, "computeplane")["nodeGroups"].(map[string]any)
		live, _ := groups["general"].(map[string]any)

		return live
	}
	compare := func(step string, live map[string]any) {
		t.Helper()

		for key := range attributes {
			if live[key] != stored[key] {
				t.Errorf("%s: %s = %v, want %v", step, key, live[key], stored[key])
			}
		}
	}

	compare("create", apply("create", size("20Gi")))
	compare("update", apply("update", size("30Gi")))

	configured := size("30Gi")
	for key, attribute := range attributes {
		if value, ok := stored[key].(string); ok {
			configured[attribute] = tftypes.NewValue(tftypes.String, value)
		}
	}

	configured["log_serial_console"] = tftypes.NewValue(tftypes.Bool, false)

	if got := apply("configure", configured)["logSerialConsole"]; got != false {
		t.Errorf("logSerialConsole = %v, want false", got)
	}

	cleared := apply("clear", size("40Gi"))
	for key := range attributes {
		if value, ok := cleared[key]; ok {
			t.Errorf("%s = %v is left after it was removed from the configuration", key, value)
		}
	}

	for attribute, refused := range map[string]string{
		"max_unhealthy": "half", "max_node_provision_time": "0s", "ready_false_timeout": "0s", "ready_unknown_timeout": "soon",
	} {
		fields := map[string]tftypes.Value{attribute: tftypes.NewValue(tftypes.String, refused)}

		validated, err := h.server.ValidateResourceConfig(context.Background(), &tfprotov6.ValidateResourceConfigRequest{
			TypeName: h.typeName, Config: h.dynamic(h.moduleConfig(group(fields))),
		})
		if err != nil {
			t.Fatal(err)
		}

		if !strings.Contains(summaries(validated.Diagnostics), "ERROR") {
			t.Errorf("%s = %q is accepted", attribute, refused)
		}
	}
}

// withFields returns a map attribute with one entry, general, that has only the fields given.
func withFields(t *testing.T, h *kindServer, attribute string, fields map[string]tftypes.Value) tftypes.Value {
	t.Helper()

	object, _ := h.objectType.(tftypes.Object)
	entries, _ := object.AttributeTypes[attribute].(tftypes.Map)
	entry, ok := entries.ElementType.(tftypes.Object)
	if !ok {
		t.Fatalf("%s is not a map of objects", attribute)
	}

	values := map[string]tftypes.Value{}
	for name, fieldType := range entry.AttributeTypes {
		values[name] = tftypes.NewValue(fieldType, nil)
	}

	maps.Copy(values, fields)

	return tftypes.NewValue(entries, map[string]tftypes.Value{"general": tftypes.NewValue(entry, values)})
}

func TestBootboxHost(t *testing.T) {
	t.Parallel()

	api := applicationAPI(client.BootBoxResource(), "bootbox", map[string]any{"host": "stored.example.com", "whitelistHTTP": true})
	h, kind := moduleServer(t, "bootbox", api)
	state, private := tftypes.NewValue(h.objectType, nil), []byte(nil)
	class := func(name string) map[string]tftypes.Value {
		return map[string]tftypes.Value{"scheduling_class": tftypes.NewValue(tftypes.String, name)}
	}
	host := func(name string) map[string]tftypes.Value {
		return map[string]tftypes.Value{"host": tftypes.NewValue(tftypes.String, name)}
	}

	for step, test := range []struct {
		attributes map[string]tftypes.Value
		want       string
	}{
		{class("a"), "stored.example.com"},
		{class("b"), "stored.example.com"},
		{host("own.example.com"), "own.example.com"},
		{class("c"), "own.example.com"},
		{host(""), ""},
	} {
		config := h.moduleConfig(test.attributes)
		applied, next := h.apply(state, config, h.plan("plan", state, config, private))
		h.failOn("apply", applied.Diagnostics)

		state, private = next, applied.Private

		if got := liveSpec(t, client.New(api), kind.res, "bootbox")["host"]; got != test.want {
			t.Errorf("step %d: host = %v, want %q", step, got, test.want)
		}
	}

	for name, refused := range map[string]bool{"": false, "example.com": false, "Example.com": true, "example.com.": true, "https://example.com": true} {
		validated, err := h.server.ValidateResourceConfig(context.Background(), &tfprotov6.ValidateResourceConfigRequest{
			TypeName: h.typeName, Config: h.dynamic(h.moduleConfig(host(name))),
		})
		if err != nil {
			t.Fatal(err)
		}

		if got := strings.Contains(summaries(validated.Diagnostics), "ERROR"); got != refused {
			t.Errorf("host %q refused = %v, want %v: %s", name, got, refused, summaries(validated.Diagnostics))
		}
	}
}

// The API defaults of oidc are what the create writes for a part left out.
func TestMonitoringCreateReadsThePartsOfOIDC(t *testing.T) {
	t.Parallel()

	user := map[string]any{"email": "a@example.com", "role": "Admin"}
	custom := grafanaOIDC("CustomConfig")
	custom["customConfig"] = map[string]any{"config": map[string]any{"client_id": "x"}, "secretRef": map[string]any{"name": ""}}

	for name, test := range map[string]struct {
		live       map[string]any
		configured bool
		names      string
	}{
		"defaults":                        {grafanaOIDC("None"), false, ""},
		"no block":                        {nil, false, ""},
		"the mode alone, users stored":    {grafanaOIDC("System", user), true, "oidc.users"},
		"the mode alone, settings stored": {custom, true, "oidc.custom_config"},
		"the mode alone, nothing stored":  {grafanaOIDC("None"), true, ""},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			spec := map[string]any{"host": "example.com"}
			if test.live != nil {
				spec["oidc"] = test.live
			}

			api := applicationAPI(client.MonitoringResource(), "monitoring", runtime.DeepCopyJSON(spec))
			h, _ := moduleServer(t, "monitoring", api)
			none, config := tftypes.NewValue(h.objectType, nil), h.moduleConfig(nil)

			if test.configured {
				object, _ := h.objectType.(tftypes.Object)
				block, _ := object.AttributeTypes["oidc"].(tftypes.Object)
				parts := map[string]tftypes.Value{}

				for part, typ := range block.AttributeTypes {
					parts[part] = tftypes.NewValue(typ, nil)
				}

				parts["mode"] = tftypes.NewValue(tftypes.String, "System")
				config = h.moduleConfig(map[string]tftypes.Value{"oidc": tftypes.NewValue(block, parts)})
			}

			applied, _ := h.apply(none, config, h.plan("plan", none, config, nil))

			got := summaries(applied.Diagnostics)
			if test.names == "" && got != "" || test.names != "" && !strings.Contains(got, "/monitoring: "+test.names+": "+errUnseenChange.Error()) {
				t.Errorf("create diagnostics = %q, want a stop over %q", got, test.names)
			}

			if stopped := len(writes(api)) == 0; stopped != (test.names != "") {
				t.Errorf("the create sent %v", writes(api))
			}
		})
	}
}

// The filer whitelist follows a configured filer block, which a create over a
// stored one stops at, and is kept without the block.
func TestFilerWhitelistFollowsAConfiguredFiler(t *testing.T) {
	t.Parallel()

	stored := map[string]any{"filer": map[string]any{"replicas": int64(2), "whitelist": []any{"192.0.2.0/24"}}}

	for name, test := range map[string]struct {
		configured, update bool
		want               []any
	}{
		"create without the block": {false, false, []any{"192.0.2.0/24"}},
		"create with the block":    {true, false, nil},
		"update without the block": {false, true, []any{"192.0.2.0/24"}},
		"update with the block":    {true, true, []any{}},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			api := applicationAPI(client.SeaweedFSResource(), "seaweedfs", runtime.DeepCopyJSON(stored))
			h, kind := moduleServer(t, "seaweedfs", api)

			prior, attributes := tftypes.NewValue(h.objectType, nil), map[string]tftypes.Value{
				"replication_factor": tftypes.NewValue(tftypes.Number, 3),
			}
			if test.update {
				prior = h.read("seaweedfs")
			}

			if test.configured {
				object, _ := h.objectType.(tftypes.Object)
				filer, _ := object.AttributeTypes["filer"].(tftypes.Object)
				fields := map[string]tftypes.Value{}

				for field, typ := range filer.AttributeTypes {
					fields[field] = tftypes.NewValue(typ, nil)
				}

				fields["replicas"] = tftypes.NewValue(tftypes.Number, 2)
				attributes["filer"] = tftypes.NewValue(filer, fields)
			}

			config := h.moduleConfig(attributes)

			applied, _ := h.apply(prior, config, h.plan("plan", prior, config, nil))
			if test.want == nil {
				if got := summaries(applied.Diagnostics); !strings.Contains(got, "/seaweedfs: filer.whitelist: "+errUnseenChange.Error()) || len(writes(api)) > 0 {
					t.Errorf("apply diagnostics = %q, writes %v, want a stop", got, writes(api))
				}

				return
			}

			h.failOn("apply", applied.Diagnostics)

			filer, _ := liveSpec(t, client.New(api), kind.res, "seaweedfs")["filer"].(map[string]any)
			if got := filer["whitelist"]; !reflect.DeepEqual(got, test.want) {
				t.Errorf("whitelist = %v, want %v", got, test.want)
			}
		})
	}
}

func TestModuleDestroyMakesNoWrite(t *testing.T) {
	t.Parallel()

	api := applicationAPI(client.EtcdResource(), "etcd", map[string]any{"replicas": int64(3)})
	h, _ := moduleServer(t, "etcd", api)
	state, none := h.read("etcd"), tftypes.NewValue(h.objectType, nil)
	planned := h.planUnchecked(state, none, nil)

	if !strings.Contains(summaries(planned.Diagnostics), "WARNING Etcd stays on the cluster") {
		t.Errorf("plan diagnostics = %q", summaries(planned.Diagnostics))
	}

	applied, after := h.apply(state, none, planned)
	h.failOn("destroy", applied.Diagnostics)

	if !after.IsNull() {
		t.Errorf("state after the destroy = %v", after)
	}

	if got := writes(api); len(got) > 0 {
		t.Errorf("the destroy sent %v", got)
	}
}

func TestModuleCreateReportsAMissingObject(t *testing.T) {
	t.Parallel()

	api := applicationAPI(client.EtcdResource(), "other", map[string]any{})
	h, _ := moduleServer(t, "etcd", api)
	none := tftypes.NewValue(h.objectType, nil)
	config := h.moduleConfig(map[string]tftypes.Value{"wait_timeout": tftypes.NewValue(tftypes.String, "10ms")})

	applied, state, _ := h.applyUnchecked(none, config, h.plan("plan", none, config, nil))

	got := summaries(applied.Diagnostics)
	for _, want := range []string{"Etcd tenant-root/etcd within 10ms: the object did not appear. The provider", "Set `etcd = true` on the cozystack_tenant"} {
		if !strings.Contains(got, want) {
			t.Errorf("error = %q, want %q in it", got, want)
		}
	}

	if !state.IsNull() || len(writes(api)) > 0 {
		t.Errorf("state = %v, writes = %v", state, writes(api))
	}
}

func TestModuleCreateReportsAFailedRequest(t *testing.T) {
	t.Parallel()

	api := applicationAPI(client.EtcdResource(), "etcd", map[string]any{})
	api.PrependReactor("get", "etcds", func(k8stesting.Action) (bool, runtime.Object, error) {
		return true, nil, errors.New("forbidden")
	})

	h, _ := moduleServer(t, "etcd", api)
	none, config := tftypes.NewValue(h.objectType, nil), h.moduleConfig(nil)
	applied, _, _ := h.applyUnchecked(none, config, h.plan("plan", none, config, nil))

	if got := summaries(applied.Diagnostics); !strings.Contains(got, "forbidden") || strings.Contains(got, "cozystack_tenant") {
		t.Errorf("error = %q", got)
	}
}

func TestWaitForModule(t *testing.T) {
	t.Parallel()

	errForbidden := errors.New("forbidden")
	unavailable := apierrors.NewServiceUnavailable("not yet")

	for name, test := range map[string]struct {
		missing int
		err     error
		late    error
		wantErr error
	}{
		"appears later":                      {missing: 2},
		"never appears":                      {missing: 1 << 30, wantErr: errModuleMissing},
		"the request fails":                  {err: errForbidden, wantErr: errForbidden},
		"the API is down until the deadline": {err: unavailable, wantErr: client.ErrLastReadFailed},
		"the API goes down after an answer":  {missing: 2, late: unavailable, wantErr: client.ErrLastReadFailed},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			api := applicationAPI(client.EtcdResource(), "etcd", map[string]any{})
			notFound := applicationAPI(client.EtcdResource(), "other", map[string]any{})
			calls := 0

			api.PrependReactor("get", "etcds", func(action k8stesting.Action) (bool, runtime.Object, error) {
				if test.err != nil {
					return true, nil, test.err
				}

				if calls++; calls <= test.missing {
					object, err := notFound.Tracker().Get(action.GetResource(), "tenant-root", "etcd")

					return true, object, err //nolint:wrapcheck // the reactor returns what the API server would
				}

				if test.late != nil {
					return true, nil, test.late
				}

				return false, nil, nil
			})

			_, err := waitForModule(context.Background(), client.New(api), client.EtcdResource(), "tenant-root", "etcd", 200*time.Millisecond, time.Millisecond)
			if !errors.Is(err, test.wantErr) || (err == nil) != (test.wantErr == nil) ||
				errors.Is(err, errModuleMissing) != errors.Is(test.wantErr, errModuleMissing) {
				t.Errorf("error = %v, want %v", err, test.wantErr)
			}
		})
	}
}

func TestModuleImport(t *testing.T) {
	t.Parallel()

	h, _ := moduleServer(t, "etcd", applicationAPI(client.EtcdResource(), "etcd", map[string]any{"replicas": int64(3)}))

	for id, valid := range map[string]bool{
		"tenant-root": true, "tenant-root/etcd": true, "": false, "/etcd": false, "tenant-root/other": false, "a/b/etcd": false,
	} {
		imported, err := h.server.ImportResourceState(context.Background(), &tfprotov6.ImportResourceStateRequest{TypeName: h.typeName, ID: id})
		if err != nil {
			t.Fatal(err)
		}

		if got := len(imported.Diagnostics) == 0; got != valid {
			t.Errorf("import of %q: %s", id, summaries(imported.Diagnostics))
		}

		if !valid || len(imported.ImportedResources) == 0 {
			continue
		}

		state, err := imported.ImportedResources[0].State.Unmarshal(h.objectType)
		if err != nil {
			t.Fatal(err)
		}

		for name, want := range map[string]string{attrNamespace: "tenant-root", attrName: "etcd"} {
			if got := rawAttribute(t, state, name); !got.Equal(tftypes.NewValue(tftypes.String, want)) {
				t.Errorf("import of %q: %s = %v", id, name, got)
			}
		}
	}
}

func TestDisappearedModuleLeavesState(t *testing.T) {
	t.Parallel()

	h, _ := moduleServer(t, "etcd", applicationAPI(client.EtcdResource(), "other", map[string]any{}))
	if state := h.read("etcd"); !state.IsNull() {
		t.Errorf("state = %v, want none", state)
	}
}

func TestModuleWaitTimeoutIsAlwaysChecked(t *testing.T) {
	t.Parallel()

	h, _ := moduleServer(t, "etcd", applicationAPI(client.EtcdResource(), "etcd", map[string]any{}))
	config := h.moduleConfig(map[string]tftypes.Value{"wait_timeout": tftypes.NewValue(tftypes.String, "soon")})

	validated, err := h.server.ValidateResourceConfig(context.Background(), &tfprotov6.ValidateResourceConfigRequest{
		TypeName: h.typeName, Config: h.dynamic(config),
	})
	if err != nil {
		t.Fatal(err)
	}

	if got := summaries(validated.Diagnostics); !strings.Contains(got, "Invalid wait_timeout") {
		t.Errorf("diagnostics = %q", got)
	}
}

func TestIngressCreateStopsOverAStoredProxySetting(t *testing.T) {
	t.Parallel()

	yes, no := tftypes.NewValue(tftypes.Bool, true), tftypes.NewValue(tftypes.Bool, false)

	for name, test := range map[string]struct {
		stored  string
		config  map[string]tftypes.Value
		refused bool
	}{
		"proxy protocol stored":   {"proxyProtocol", map[string]tftypes.Value{"cloudflare_proxy": yes}, true},
		"Cloudflare proxy stored": {"cloudflareProxy", map[string]tftypes.Value{"proxy_protocol": yes}, true},
		"stored one turned off":   {"proxyProtocol", map[string]tftypes.Value{"cloudflare_proxy": yes, "proxy_protocol": no}, false},
		"only the stored one":     {"proxyProtocol", nil, false},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			api := applicationAPI(client.IngressResource(), "ingress", map[string]any{test.stored: true})
			h, _ := moduleServer(t, "ingress", api)
			none, config := tftypes.NewValue(h.objectType, nil), h.moduleConfig(test.config)
			applied, state, _ := h.applyUnchecked(none, config, h.plan("plan", none, config, nil))
			got := summaries(applied.Diagnostics)

			if !test.refused {
				h.failOn("create", applied.Diagnostics)

				return
			}

			if !strings.HasPrefix(got, "ERROR ") || !strings.Contains(got, "both cloudflareProxy and proxyProtocol set to true") || !strings.Contains(got, "to false") {
				t.Errorf("diagnostics = %q", got)
			}

			if !state.IsNull() || len(writes(api)) > 0 {
				t.Errorf("state = %v, writes = %v", state, writes(api))
			}
		})
	}
}

func TestIngressRefusesBothProxySettings(t *testing.T) {
	t.Parallel()

	yes, no := tftypes.NewValue(tftypes.Bool, true), tftypes.NewValue(tftypes.Bool, false)
	stored := func(cloudflare, proxy bool) map[string]any {
		return map[string]any{"cloudflareProxy": cloudflare, "proxyProtocol": proxy}
	}

	for name, test := range map[string]struct {
		stored  map[string]any
		config  map[string]tftypes.Value
		refused bool
	}{
		"both configured":            {stored(false, false), map[string]tftypes.Value{"cloudflare_proxy": yes, "proxy_protocol": yes}, true},
		"one configured, one stored": {stored(false, true), map[string]tftypes.Value{"cloudflare_proxy": yes}, true},
		"one replaces the other":     {stored(false, true), map[string]tftypes.Value{"cloudflare_proxy": yes, "proxy_protocol": no}, false},
		"neither configured":         {stored(true, true), nil, false},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			h, _ := moduleServer(t, "ingress", applicationAPI(client.IngressResource(), "ingress", test.stored))
			planned := h.planUnchecked(h.read("ingress"), h.moduleConfig(test.config), nil)

			if got := strings.Contains(summaries(planned.Diagnostics), "ERROR Conflicting Ingress configuration"); got != test.refused {
				t.Errorf("refused = %v, want %v: %s", got, test.refused, summaries(planned.Diagnostics))
			}
		})
	}
}

func TestMonitoringChecksTheTwoOIDCConfigs(t *testing.T) {
	t.Parallel()

	for name, tt := range map[string]struct {
		inline, secret any
		refused        bool
	}{
		"as in state":               {"{}", "", false},
		"an empty object, a Secret": {"{ }", "auth", false},
		"inline":                    {`{"client_id":"a"}`, "", false},
		"both":                      {`{"client_id":"a"}`, "auth", true},
		"inline not known yet":      {tftypes.UnknownValue, "auth", false},
		"a Secret alone":            {nil, "auth", false},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			h, _ := moduleServer(t, "monitoring", applicationAPI(client.MonitoringResource(), "monitoring", map[string]any{}))
			block := schemaBlock(h.schema, map[string]attr.Value{
				"custom_config": schemaBlock(h.schema, map[string]attr.Value{
					"config":     mustFromTerraform(t, sensitiveJSONType{}, tt.inline),
					"secret_ref": schemaBlock(h.schema, map[string]attr.Value{"name": mustFromTerraform(t, types.StringType, tt.secret)}, "oidc", "custom_config", "secret_ref"),
				}, "oidc", "custom_config"),
			}, "oidc")

			validated, err := h.server.ValidateResourceConfig(context.Background(), &tfprotov6.ValidateResourceConfigRequest{
				TypeName: h.typeName, Config: h.dynamic(h.moduleConfig(map[string]tftypes.Value{"oidc": terraformValue(t, block)})),
			})
			if err != nil {
				t.Fatal(err)
			}

			if got := strings.Contains(summaries(validated.Diagnostics), "ERROR Conflicting OIDC configuration"); got != tt.refused {
				t.Errorf("refused = %v, want %v: %s", got, tt.refused, summaries(validated.Diagnostics))
			}

			if !tt.refused && strings.Contains(summaries(validated.Diagnostics), "ERROR") {
				t.Errorf("the configuration is refused: %s", summaries(validated.Diagnostics))
			}
		})
	}
}

func mustFromTerraform(t *testing.T, valueType attr.Type, value any) attr.Value {
	t.Helper()

	out, err := valueType.ValueFromTerraform(context.Background(), tftypes.NewValue(tftypes.String, value))
	if err != nil {
		t.Fatal(err)
	}

	return out
}

func TestEtcdVersionValidator(t *testing.T) {
	t.Parallel()

	attribute, ok := genEtcdSchema(nil).Attributes[attrVersion].(rschema.StringAttribute)
	if !ok {
		t.Fatal("version is not a string attribute")
	}

	for value, refused := range map[string]bool{
		"3.6.11": false, "": true, "v3.6.11": true, "3.6": true, "3.6.11-rc.0": true, "3.6.11.1": true,
	} {
		var diags diag.Diagnostics

		for _, check := range attribute.Validators {
			var resp validator.StringResponse

			check.ValidateString(context.Background(), validator.StringRequest{
				Path: path.Root(attrVersion), ConfigValue: types.StringValue(value),
			}, &resp)
			diags.Append(resp.Diagnostics...)
		}

		if diags.HasError() != refused {
			t.Errorf("version %q refused = %v, want %v", value, diags.HasError(), refused)
		}
	}
}
