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
	"github.com/hashicorp/terraform-plugin-framework/resource"
	rschema "github.com/hashicorp/terraform-plugin-framework/resource/schema"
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
	mapEntries  = "a create stops over a left out key"
	whitelisted = "a create stops over a left out value"
	follows     = "a create stops when left out over another value"
	wholeList   = "a create replaces the list"
)

// moduleCollections says what a create of each settings resource does with every
// list and map, and with every attribute that follows the configuration. A list
// of objects has the attribute that names its entries.
func moduleCollections() map[string]map[string]string {
	return map[string]map[string]string{
		"cozystack_bootbox": {
			"machines": "hostname", "machines.mac": wholeList, "machines.name_servers": wholeList, "machines.time_servers": wholeList,
			"whitelist": whitelisted, "whitelist_http": follows,
		},
		"cozystack_etcd":    {},
		"cozystack_ingress": {"whitelist": whitelisted},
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
			if isWhitelist(attribute, dotted) {
				found[dotted] = whitelisted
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

		if test.configured == nil {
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

	api := applicationAPI(client.EtcdResource(), "etcd", map[string]any{"replicas": "many"})
	h, _ := moduleServer(t, "etcd", api)
	none, config := tftypes.NewValue(h.objectType, nil), h.moduleConfig(map[string]tftypes.Value{"size": tftypes.NewValue(tftypes.String, "5Gi")})

	applied, _ := h.apply(none, config, h.plan("plan", none, config, nil))
	if got := summaries(applied.Diagnostics); !strings.Contains(got, "ERROR ") || !strings.Contains(got, "replicas") {
		t.Errorf("create diagnostics = %q, want an error about replicas", got)
	}

	if got := writes(api); len(got) > 0 {
		t.Errorf("the create sent %v", got)
	}
}

func TestModuleClearsTheSchedulingClass(t *testing.T) {
	t.Parallel()

	for _, name := range []string{"etcd", "ingress", "bootbox"} {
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

	for name, test := range map[string]struct {
		missing int
		err     error
		wantErr error
	}{
		"appears later":     {missing: 2},
		"never appears":     {missing: 1 << 30, wantErr: errModuleMissing},
		"the request fails": {err: errForbidden, wantErr: errForbidden},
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

				return false, nil, nil
			})

			_, err := waitForModule(context.Background(), client.New(api), client.EtcdResource(), "tenant-root", "etcd", 200*time.Millisecond, time.Millisecond)
			if !errors.Is(err, test.wantErr) || (err == nil) != (test.wantErr == nil) {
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
