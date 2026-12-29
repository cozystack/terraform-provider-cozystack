package provider

import (
	"maps"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework-jsontypes/jsontypes"
	rschema "github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-go/tfprotov6"
	"k8s.io/apimachinery/pkg/runtime"
)

// keptEntries lists the maps and lists that an update keeps as stored when the
// configuration leaves them out.
func keptEntries() map[string][]string {
	return map[string][]string{
		"bootbox":      {"machines", "whitelist"},
		"computeplane": {"node_groups"},
		"external_dns": {"domain_filters", "extra_args"},
		"foundationdb": {"custom_parameters"},
		"harbor":       {"management_whitelist"},
		"ingress":      {"whitelist"},
		"kafka":        {"topics"},
		"kubernetes": {
			"addons.ingress_nginx.hosts", "control_plane.api_server.admission_controllers", "control_plane.api_server.extra_args",
			"control_plane.api_server.extra_volume_mounts", "control_plane.api_server.extra_volumes",
			"control_plane.kubelet.preferred_address_types", "proxmox.allowed_nodes", "proxmox.csi.storage_classes",
			"proxmox.dns_servers", "proxmox.ipv4_config.addresses",
		},
		"kubernetes_nodes": {"gpus", "proxmox.dns_servers", "proxmox.template_tags", "roles"},
		"mariadb":          {"databases"},
		"mongodb":          {"databases", "sharding_config.shards"},
		"monitoring":       {"alerta.alerts.email.alertnames", "alerta.alerts.email.severities", "alerta.alerts.slack.disabled_severity", "alerta.alerts.telegram.disabled_severity", "logs_storages", "metrics_storages", "tracing_collector.redact_attributes", "tracing_storages"},
		"postgres":         {"databases", "databases.extensions", "postgresql.parameters", "postgresql.shared_preload_libraries"},
		"rabbitmq":         {"vhosts"},
		"seaweedfs":        {"volume.pools", "volume.zones"},
		"tcpbalancer":      {"http_and_https.endpoints", "whitelist"},
		"tenant":           {"allowed_scheduling_classes", "resource_quotas"},
		"vminstance":       {"disks", "external_ports", "gpus", "networks", "ssh_keys"},
		"vpc":              {"routes", "subnets"},
		"vpn":              {"external_ips"},
	}
}

// followingEntries lists the maps and lists that follow the configuration, and
// the lists that are required. A parent that keeps its stored value when it is
// left out keeps them too.
func followingEntries() map[string][]string {
	return map[string][]string{
		"bootbox":          {"machines.mac", "machines.name_servers", "machines.time_servers"},
		"bucket":           {"users"},
		"clickhouse":       {"users"},
		"computeplane":     {"node_groups.gpus", "node_groups.roles"},
		"kafka":            {"users"},
		"kubernetes":       {"oidc.users"},
		"kubernetes_nodes": {"kernel_modules", "kernel_modules.parameters"},
		"mariadb":          {"databases.roles.admin", "databases.roles.readonly", "users"},
		"mongodb":          {"databases.roles.admin", "databases.roles.readonly", "users"},
		"monitoring":       {"oidc.users"},
		"nats":             {"users"},
		"opensearch":       {"users", "users.roles"},
		"postgres":         {"databases.roles.admin", "databases.roles.readonly", "users"},
		"rabbitmq":         {"users", "vhosts.roles.admin", "vhosts.roles.readonly"},
		"seaweedfs":        {"filer.whitelist", "volume.zones.pools"},
		"tcpbalancer":      {"kubernetes_and_talos.endpoints"},
		"vpc":              {"peers", "subnets.allow_subnets"},
		"vpc_cozyplane":    {"cidrs", "peers"},
		"vpn":              {"users"},
	}
}

func isCollection(attribute any) bool {
	switch attribute.(type) {
	case rschema.MapAttribute, rschema.MapNestedAttribute, rschema.ListAttribute, rschema.ListNestedAttribute, rschema.SetAttribute, rschema.SetNestedAttribute:
		return true
	}

	return false
}

func TestEveryCollectionIsListed(t *testing.T) {
	t.Parallel()

	for typeSuffix, kind := range keepStoredKinds() {
		var collections []string

		for dotted := range kind.spec.specKeys() {
			if isCollection(kind.attribute(dotted)) {
				collections = append(collections, dotted)
			}
		}

		for name, attribute := range kind.schema().Attributes {
			if _, generated := kind.spec.specKeys()[name]; !generated && isCollection(attribute) && (attribute.IsOptional() || attribute.IsRequired()) {
				collections = append(collections, name)
			}
		}

		slices.Sort(collections)

		listed := slices.Sorted(slices.Values(slices.Concat(keptEntries()[typeSuffix], followingEntries()[typeSuffix])))
		if !slices.Equal(collections, listed) {
			t.Errorf("%s has the maps and lists %v, listed are %v", typeSuffix, collections, listed)
		}
	}
}

// withAddedEntry returns a copy of spec with another entry in the collection at
// dotted, in every element or entry on the way, in place of one of its entries
// with replace.
func (k keepStoredKind) withAddedEntry(t *testing.T, spec map[string]any, dotted string, replace bool) map[string]any {
	t.Helper()

	out := runtime.DeepCopyJSON(spec)
	parts := strings.Split(dotted, ".")
	added := false

	var add func(value any, depth int) any

	add = func(value any, depth int) any {
		name := strings.Join(parts[:depth], ".")

		if depth == len(parts) {
			if reflect.ValueOf(value).Len() == 0 {
				return value
			}

			added = true

			switch typed := value.(type) {
			case map[string]any:
				name := slices.Sorted(maps.Keys(typed))[0]
				typed["added"] = typed[name]

				if replace {
					delete(typed, name)
				}
			case []any:
				keyed, _ := elementKeys(k.attribute(dotted))
				keys := make([]string, 0, len(keyed.keys))

				for _, key := range keyed.keys {
					keys = append(keys, k.spec.specKeys()[childPath(dotted, key)])
				}

				added := anotherElement(typed[0], keys)
				if replace {
					typed[0] = added

					return typed
				}

				return append(typed, added)
			}

			return value
		}

		descend := func(fields any) {
			block, _ := fields.(map[string]any)
			key := k.spec.specKeys()[childPath(name, parts[depth])]

			if child, found := block[key]; found {
				block[key] = add(child, depth+1)
			}
		}

		switch {
		case name != "" && reflect.TypeOf(k.attribute(name)) == reflect.TypeFor[rschema.MapNestedAttribute]():
			entries, _ := value.(map[string]any)
			for _, entry := range entries {
				descend(entry)
			}
		case reflect.TypeOf(value) == reflect.TypeFor[[]any]():
			elements, _ := value.([]any)
			for _, element := range elements {
				descend(element)
			}
		default:
			descend(value)
		}

		return value
	}

	add(out, 0)

	if !added {
		t.Fatalf("the spec lacks %s", dotted)
	}

	return out
}

// anotherElement returns a copy of element that differs in the fields keys, or in
// every text field when there are none.
func anotherElement(element any, keys []string) any {
	switch typed := element.(type) {
	case string:
		return typed + "-added"
	case int64:
		return typed + 1
	case map[string]any:
		out := runtime.DeepCopyJSON(typed)

		for name, value := range out {
			if text, isText := value.(string); isText && (len(keys) == 0 || slices.Contains(keys, name)) {
				out[name] = text + "-added"
			}
		}

		return out
	}

	return element
}

// An entry added after the plan is one that the update would delete without the
// plan having shown it.
func TestAnUpdateStopsOverAnEntryAddedToALeftOutCollection(t *testing.T) {
	t.Parallel()

	for typeSuffix, kind := range keepStoredKinds() {
		for _, dotted := range keptEntries()[typeSuffix] {
			t.Run(typeSuffix+"/"+dotted, func(t *testing.T) {
				t.Parallel()
				checkAddedEntry(t, kind, dotted, dotted)
			})
		}

		for _, dotted := range slices.Concat(keptEntries()[typeSuffix], followingEntries()[typeSuffix]) {
			root, _, nested := strings.Cut(dotted, ".")
			if nested && kind.schema().Attributes[root].IsComputed() && !slices.Contains(followingEntries()[typeSuffix], root) &&
				!carriesModifier[defaultsWhenLeftOutModifier](kind.attribute(root)) {
				t.Run(typeSuffix+"/"+dotted+"/below a left out "+root, func(t *testing.T) {
					t.Parallel()
					checkAddedEntry(t, kind, dotted, root)
				})
			}
		}
	}
}

func checkAddedEntry(t *testing.T, kind keepStoredKind, dotted, omitted string) {
	t.Helper()

	for name, replace := range map[string]bool{"added": false, "replaced": true} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			checkUnseenEntry(t, kind, dotted, omitted, replace)
		})
	}
}

func checkUnseenEntry(t *testing.T, kind keepStoredKind, dotted, omitted string, replace bool) {
	t.Helper()

	spec := kind.specs[0]
	if _, found := kind.without(spec, dotted); !found {
		spec = kind.specs[len(kind.specs)-1]
	}

	api := applicationClient(kind.res, "demo-x", runtime.DeepCopyJSON(spec))
	h := newKindServer(t, kind.typeName, kind.schema(), api, kind.resource)
	state := h.read("demo-x")
	config := withWaitTimeout(t, leftOut(t, h.configurationOf(state), omitted))
	planned := h.plan("plan", state, config, nil)

	changed := kind.withAddedEntry(t, spec, dotted, replace)
	api = applicationClient(kind.res, "demo-x", runtime.DeepCopyJSON(changed))
	h = newKindServer(t, kind.typeName, kind.schema(), api, kind.resource)

	applied, _, _ := h.applyUnchecked(h.writing(state), config, planned)
	names := strings.Split(dotted, ".")

	if len(applied.Diagnostics) != 1 || !strings.Contains(applied.Diagnostics[0].Detail, names[len(names)-1]) ||
		!strings.Contains(applied.Diagnostics[0].Detail, errLiveValueNotRefreshed.Error()) {
		t.Errorf("diagnostics = %v, want one that names %s", applied.Diagnostics, dotted)
	}

	if got := liveSpec(t, api, kind.res, "demo-x"); !reflect.DeepEqual(got, changed) {
		t.Errorf("the refused update changed the spec to %v, want %v", got, changed)
	}

	state = h.read("demo-x")
	applied, _ = h.apply(h.writing(state), config, h.plan("plan after a refresh", state, config, nil))
	h.failOn("apply after a refresh", applied.Diagnostics)

	if got := liveSpec(t, api, kind.res, "demo-x"); !reflect.DeepEqual(got, changed) {
		t.Errorf("the update after a refresh changed the spec to %v, want %v", got, changed)
	}
}

// A collection that the configuration sets, or that follows it, is written as
// planned.
func TestAnUpdateReplacesACollectionTheConfigurationDecides(t *testing.T) {
	t.Parallel()

	subnets := func(allowed ...any) map[string]any {
		return map[string]any{
			"subnets": []any{map[string]any{"name": "web", "cidr": "10.0.0.0/24", "allowSubnets": append([]any{}, allowed...)}},
			"peers":   []any{map[string]any{"tenantNamespace": "tenant-foo", "vpcName": "net"}},
		}
	}

	admins := func(names ...any) map[string]any {
		return map[string]any{"databases": map[string]any{"d": map[string]any{"roles": map[string]any{"admin": names}}}}
	}

	for name, tt := range map[string]struct {
		typeSuffix         string
		omitted            []string
		stored, live, want map[string]any
	}{
		"configured": {
			"kafka", nil,
			map[string]any{"topics": []any{map[string]any{"name": "a"}}},
			map[string]any{"topics": []any{map[string]any{"name": "a"}, map[string]any{"name": "b"}}},
			map[string]any{"topics": []any{map[string]any{"name": "a"}}},
		},
		"configured in a map entry": {"mariadb", nil, admins("root"), admins("root", "app"), admins("root")},
		"empty when left out": {
			"vpn",
			[]string{"users"},
			map[string]any{"users": map[string]any{}},
			map[string]any{"users": map[string]any{"alice": map[string]any{}}},
			map[string]any{"users": map[string]any{}},
		},
		// Without another configured change, the plan keeps the stored empty list.
		"left out of a configured entry": {
			"vpc",
			[]string{"peers", "subnets.allow_subnets"},
			subnets(), subnets("192.0.2.0/24"),
			map[string]any{"subnets": subnets()["subnets"], "peers": []any{}},
		},
		"not computed": {
			"kubernetes_nodes",
			[]string{"kernel_modules"},
			map[string]any{"kernelModules": []any{map[string]any{"name": "a"}}},
			map[string]any{"kernelModules": []any{map[string]any{"name": "a"}, map[string]any{"name": "b"}}},
			map[string]any{},
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			applied, got := updateOver(t, tt.typeSuffix, !slices.Contains(tt.omitted, "peers"), tt.stored, tt.live, tt.omitted...)
			if len(applied.Diagnostics) != 0 {
				t.Fatalf("diagnostics = %v, want none", applied.Diagnostics)
			}

			for key := range tt.stored {
				if !reflect.DeepEqual(got[key], tt.want[key]) {
					t.Errorf("%s = %v, want %v", key, got[key], tt.want[key])
				}
			}
		})
	}
}

func TestAnUpdateComparesTheElementsOfALeftOutList(t *testing.T) {
	t.Parallel()

	gpu := map[string]any{"name": "nvidia.com/GA102GL_A10"}
	topic := func(partitions int64) map[string]any { return map[string]any{"name": "a", "partitions": partitions} }
	route := func(cidr, nextHop string) map[string]any { return map[string]any{"cidr": cidr, "nextHopIP": nextHop} }

	for name, tt := range map[string]struct {
		typeSuffix, attribute string
		stored, live          []any
		stops                 bool
	}{
		"a second equal one":        {"vminstance", "gpus", []any{gpu}, []any{gpu, gpu}, true},
		"another order":             {"vminstance", "ssh_keys", []any{"a", "b"}, []any{"b", "a"}, false},
		"one is gone":               {"vminstance", "ssh_keys", []any{"a", "b"}, []any{"b"}, false},
		"another value, same key":   {"kafka", "topics", []any{topic(1)}, []any{topic(3)}, false},
		"only the first key is new": {"vpc", "routes", []any{route("10.1.0.0/24", "10.0.0.1")}, []any{route("10.2.0.0/24", "10.0.0.1")}, true},
		"only the last key is new":  {"vpc", "routes", []any{route("10.1.0.0/24", "10.0.0.1")}, []any{route("10.1.0.0/24", "10.0.0.2")}, true},
		"no key":                    {"vminstance", "networks", []any{map[string]any{}}, []any{map[string]any{}}, false},
		"a new one without a key":   {"vminstance", "networks", []any{map[string]any{"name": "a"}}, []any{map[string]any{"name": "a"}, map[string]any{}}, true},
		"the key is gone":           {"vminstance", "networks", []any{map[string]any{"name": "a"}}, []any{map[string]any{}}, true},
		"no key any more":           {"vminstance", "networks", []any{map[string]any{}}, []any{map[string]any{"name": "a"}}, true},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			key := keepStoredKinds()[tt.typeSuffix].spec.specKeys()[tt.attribute]
			live := map[string]any{key: tt.live}
			applied, got := updateOver(t, tt.typeSuffix, true, map[string]any{key: tt.stored}, live, tt.attribute)

			if !tt.stops {
				if len(applied.Diagnostics) != 0 || !reflect.DeepEqual(got[key], tt.stored) {
					t.Errorf("%s = %v with diagnostics %v, want the stored %v", key, got[key], applied.Diagnostics, tt.stored)
				}

				return
			}

			if len(applied.Diagnostics) != 1 || !strings.Contains(applied.Diagnostics[0].Detail, tt.attribute+": "+errLiveValueNotRefreshed.Error()) {
				t.Errorf("diagnostics = %v, want one that names %s", applied.Diagnostics, tt.attribute)
			}

			if !reflect.DeepEqual(got, live) {
				t.Errorf("the refused update changed the spec to %v, want %v", got, live)
			}
		})
	}
}

func TestAnUpdateDoesNotStopOverWhatStateWasReadFrom(t *testing.T) {
	t.Parallel()

	for name, tt := range map[string]struct {
		typeSuffix, attribute string
		live                  []any
	}{
		"a field the schema lacks":           {"vminstance", "gpus", []any{map[string]any{"name": "a", "vendor": "x"}}},
		"only fields the schema lacks":       {"kubernetes_nodes", "gpus", []any{map[string]any{"vendor": "x"}}},
		"a null field":                       {"vminstance", "gpus", []any{map[string]any{"name": nil}}},
		"a number for a string":              {"vminstance", "ssh_keys", []any{int64(5)}},
		"a number for a key":                 {"vminstance", "disks", []any{map[string]any{"name": int64(5)}}},
		"a field the schema lacks and a key": {"kafka", "topics", []any{map[string]any{"name": "a", "vendor": "x"}}},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			spec := map[string]any{keepStoredKinds()[tt.typeSuffix].spec.specKeys()[tt.attribute]: tt.live}
			if applied, _ := updateOver(t, tt.typeSuffix, true, spec, spec, tt.attribute); len(applied.Diagnostics) != 0 {
				t.Errorf("diagnostics = %v, want none", applied.Diagnostics)
			}
		})
	}
}

func TestReadsAsComparesJSONByContent(t *testing.T) {
	t.Parallel()

	stored := jsontypes.NewNormalizedValue(`{ "name": "a" }`)

	for name, want := range map[string]bool{"a": true, "b": false} {
		if got := readsAs(t.Context(), stored, map[string]any{"name": name}, "", nil); got != want {
			t.Errorf("readsAs(%s, name %q) = %v, want %v", stored, name, got, want)
		}
	}
}

// updateOver updates an object whose spec went from stored to live after the
// plan, with the omitted attributes left out of the configuration and, with
// unrelated, another wait_timeout. It returns the resulting spec.
func updateOver(t *testing.T, typeSuffix string, unrelated bool, stored, live map[string]any, omitted ...string) (*tfprotov6.ApplyResourceChangeResponse, map[string]any) {
	t.Helper()

	kind := keepStoredKinds()[typeSuffix]
	h := newKindServer(t, kind.typeName, kind.schema(), applicationClient(kind.res, "demo-x", runtime.DeepCopyJSON(stored)), kind.resource)
	state := h.read("demo-x")
	config := h.configurationOf(state)

	if unrelated {
		config = withWaitTimeout(t, config)
	}

	for _, dotted := range omitted {
		config = leftOut(t, config, dotted)
	}

	planned := h.plan("plan", state, config, nil)
	api := applicationClient(kind.res, "demo-x", runtime.DeepCopyJSON(live))
	h = newKindServer(t, kind.typeName, kind.schema(), api, kind.resource)
	applied, _, _ := h.applyUnchecked(h.writing(state), config, planned)

	return applied, liveSpec(t, api, kind.res, "demo-x")
}
