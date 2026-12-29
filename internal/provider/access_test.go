package provider

import (
	"context"
	"maps"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/cozystack/terraform-provider-cozystack/internal/client"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	"k8s.io/apimachinery/pkg/runtime"
)

// accessAttribute is an attribute that CHANGELOG.md names as following the
// configuration.
type accessAttribute struct {
	attribute, key string
	open           any
	// closed is what a request holds for an attribute that the configuration
	// leaves out of a block or an entry it sets; nil means that the key is
	// absent.
	closed any
}

func external() accessAttribute {
	return accessAttribute{"external", "external", true, false}
}

func authEnabled() accessAttribute {
	return accessAttribute{"auth_enabled", "authEnabled", false, true}
}

// roles are the attributes that name the users of a database or a virtual host.
// closed is what an entry holds without them.
func roles(parent string, closed any) []accessAttribute {
	return []accessAttribute{
		{parent + ".roles", parent + ".*.roles", map[string]any{"admin": []any{"app"}}, closed},
		{parent + ".roles.admin", parent + ".*.roles.admin", []any{"app"}, nil},
		{parent + ".roles.readonly", parent + ".*.roles.readonly", []any{"app"}, nil},
	}
}

func grafanaOIDC(mode string, users ...any) map[string]any {
	return map[string]any{
		"customConfig": map[string]any{"config": map[string]any{}, "secretRef": map[string]any{"name": ""}},
		"mode":         mode, "users": append([]any{}, users...),
	}
}

func accessFollowsConfig() map[string][]accessAttribute {
	return map[string][]accessAttribute{
		"bootbox": {{"whitelist_http", "whitelistHTTP", false, true}},
		"kafka":   {external()},
		"kubernetes": {
			{"oidc", "oidc", oidcWith("mode", "System"), defaultOIDC()},
			{"oidc.mode", "oidc.mode", "System", "None"},
			{"oidc.users", "oidc.users", oidcUsers(), []any{}},
		},
		"mariadb": append(roles("databases", nil), external()),
		"mongodb": append(roles("databases", map[string]any{}), external()),
		"monitoring": {
			{"oidc", "oidc", grafanaOIDC("System", map[string]any{"email": "a@example.com", "role": "Admin"}), grafanaOIDC("None")},
			{"oidc.mode", "oidc.mode", "System", "None"},
			{"oidc.users", "oidc.users", []any{map[string]any{"email": "a@example.com", "role": "Admin"}}, []any{}},
		},
		"nats":       {external()},
		"openbao":    {external()},
		"opensearch": {external(), {"users.roles", "users.*.roles", []any{"all_access"}, nil}},
		"postgres": append(roles("databases", nil), external(),
			accessAttribute{"users.bypass_rls", "users.*.bypassRls", true, nil},
			accessAttribute{"users.create_role", "users.*.createRole", true, nil},
			accessAttribute{"users.replication", "users.*.replication", true, nil},
		),
		"qdrant":      {external()},
		"rabbitmq":    append(roles("vhosts", nil)[1:], external()),
		"redis":       {external(), authEnabled()},
		"seaweedfs":   {{"filer.whitelist", "filer.whitelist", []any{"192.0.2.0/24"}, []any{}}},
		"tcpbalancer": {external(), {"kubernetes_and_talos", "kubernetesAndTalos", map[string]any{"endpoints": []any{"192.0.2.10"}}, nil}},
		"valkey":      {external(), authEnabled()},
		"vminstance":  {external(), {"external_method", "externalMethod", "WholeIP", "PortList"}},
		"vpc": {
			{"peers", "peers", []any{map[string]any{"tenantNamespace": "tenant-foo", "vpcName": "net"}}, []any{}},
			{"subnets.allow_subnets", "subnets.allowSubnets", []any{"192.0.2.0/24"}, nil},
		},
		"vpc_cozyplane": {
			{"peers", "peers", []any{map[string]any{"tenantNamespace": "tenant-foo", "vpcName": "net"}}, []any{}},
			{"gateway.ingress_load_balancer", "gateway.ingressLoadBalancer", true, false},
		},
		"vpn": {external()},
	}
}

// accessKeepsStored lists the access attributes that keep their stored value,
// and the blocks around an attribute that follows the configuration.
func accessKeepsStored() map[string][]string {
	return map[string][]string{
		"bootbox":       {"whitelist"},
		"harbor":        {"management_whitelist"},
		"ingress":       {"whitelist"},
		"kubernetes":    {"addons.ingress_nginx", "addons.ingress_nginx.enabled", "addons.ingress_nginx.expose_method", "addons.ingress_nginx.hosts", "proxmox.insecure"},
		"openbao":       {"ui"},
		"tcpbalancer":   {"whitelist", "whitelist_http"},
		"tenant":        {"allowed_scheduling_classes", "gateway", "ingress"},
		"vminstance":    {"external_allow_icmp", "external_ports", "ssh_keys"},
		"vpc":           {"subnets"},
		"vpc_cozyplane": {"gateway", "gateway.enabled", "gateway.nat"},
	}
}

func TestEveryAccessAttributeIsListed(t *testing.T) {
	t.Parallel()

	resources, _ := registeredSchemas(t)
	for typeSuffix, schema := range resources {
		for name := range schema.Attributes {
			if name != "external" && name != "auth_enabled" {
				continue
			}

			if !slices.ContainsFunc(accessFollowsConfig()[typeSuffix], func(a accessAttribute) bool { return a.attribute == name }) {
				t.Errorf("accessFollowsConfig lacks %s of %s", name, typeSuffix)
			}
		}
	}
}

// atAttribute reports whether at names the attribute at dotted, in whatever
// element of the collections on the way.
func atAttribute(at *tftypes.AttributePath, dotted string) bool {
	var names []string

	for _, step := range at.Steps() {
		if name, isName := step.(tftypes.AttributeName); isName {
			names = append(names, string(name))
		}
	}

	_, isName := at.LastStep().(tftypes.AttributeName)

	return isName && strings.Join(names, ".") == dotted
}

// leftOut returns object with the attribute at dotted null.
func leftOut(t *testing.T, object tftypes.Value, dotted string) tftypes.Value {
	t.Helper()

	out, err := tftypes.Transform(object, func(at *tftypes.AttributePath, value tftypes.Value) (tftypes.Value, error) {
		if atAttribute(at, dotted) {
			return tftypes.NewValue(value.Type(), nil), nil
		}

		return value, nil
	})
	if err != nil {
		t.Fatal(err)
	}

	return out
}

// withWaitTimeout returns object with another wait_timeout.
func withWaitTimeout(t *testing.T, object tftypes.Value) tftypes.Value {
	t.Helper()

	out, err := tftypes.Transform(object, func(at *tftypes.AttributePath, value tftypes.Value) (tftypes.Value, error) {
		if atAttribute(at, "wait_timeout") {
			return tftypes.NewValue(tftypes.String, "7m"), nil
		}

		return value, nil
	})
	if err != nil {
		t.Fatal(err)
	}

	return out
}

// valuesAt returns the values of the attribute at dotted, in every element of
// the collections on the way, as text by path.
func valuesAt(t *testing.T, object tftypes.Value, dotted string) map[string]string {
	t.Helper()

	found := map[string]string{}

	err := tftypes.Walk(object, func(at *tftypes.AttributePath, value tftypes.Value) (bool, error) {
		if atAttribute(at, dotted) {
			found[at.String()] = value.String()
		}

		return true, nil
	})
	if err != nil {
		t.Fatal(err)
	}

	if len(found) == 0 {
		t.Fatalf("no value at %s", dotted)
	}

	return found
}

// configurationOf repeats state without the attributes only the provider sets.
func (h *kindServer) configurationOf(state tftypes.Value) tftypes.Value {
	h.t.Helper()

	var values map[string]tftypes.Value
	if err := state.As(&values); err != nil {
		h.t.Fatal(err)
	}

	values = maps.Clone(values)

	for name, attribute := range h.schema.Attributes {
		if !attribute.IsOptional() && !attribute.IsRequired() {
			values[name] = tftypes.NewValue(values[name].Type(), nil)
		}
	}

	return tftypes.NewValue(h.objectType, values)
}

// setKey sets the dotted key of spec, in every element of a list and, for a `*`,
// every entry of a map on the way, or with a nil value removes it.
func setKey(spec map[string]any, dotted string, value any) {
	key, rest, nested := strings.Cut(dotted, ".")

	if key == "*" {
		for _, entry := range spec {
			fields, _ := entry.(map[string]any)
			setKey(fields, rest, value)
		}

		return
	}

	switch child := spec[key].(type) {
	case map[string]any:
		if nested {
			setKey(child, rest, value)

			return
		}
	case []any:
		if nested {
			for _, element := range child {
				fields, _ := element.(map[string]any)
				setKey(fields, rest, value)
			}

			return
		}
	}

	if value == nil {
		delete(spec, key)
	} else {
		spec[key] = value
	}
}

func liveSpec(t *testing.T, api *client.Client, res client.Resource, name string) map[string]any {
	t.Helper()

	got, err := api.Get(context.Background(), res, "tenant-root", name)
	if err != nil {
		t.Fatal(err)
	}

	return got.Spec
}

func eachAccessAttribute(t *testing.T, check func(t *testing.T, kind keepStoredKind, access accessAttribute, openSpec map[string]any)) {
	t.Helper()

	for typeSuffix, attributes := range accessFollowsConfig() {
		for _, access := range attributes {
			t.Run(typeSuffix+"/"+access.attribute, func(t *testing.T) {
				t.Parallel()

				kind := keepStoredKinds()[typeSuffix]
				spec := runtime.DeepCopyJSON(kind.specs[0])
				setKey(spec, access.key, access.open)
				check(t, kind, access, spec)
			})
		}
	}
}

func (h *kindServer) plannedValue(prior, config tftypes.Value) tftypes.Value {
	h.t.Helper()

	planned, err := h.plan("plan", prior, config, nil).PlannedState.Unmarshal(h.objectType)
	if err != nil {
		h.t.Fatal(err)
	}

	return planned
}

func TestAccessLeftOutOnCreateIsClosed(t *testing.T) {
	t.Parallel()

	eachAccessAttribute(t, func(t *testing.T, kind keepStoredKind, access accessAttribute, openSpec map[string]any) {
		t.Helper()

		if kind.schema().Attributes[attrName].IsComputed() {
			t.Skip("creating the resource of a module changes an existing object")
		}

		stored := newKindServer(t, kind.typeName, kind.schema(), applicationClient(kind.res, "demo-x", openSpec), kind.resource)
		config := leftOut(t, stored.configurationOf(stored.read("demo-x")), access.attribute)

		installationDefaults := map[string]any{}
		if access.closed != nil {
			root, _, _ := strings.Cut(access.key, ".")
			installationDefaults[root] = openSpec[root]
		}

		api := installationDefaultsClient(kind.res, installationDefaults)
		h := newKindServer(t, kind.typeName, kind.schema(), api, kind.resource)
		none := tftypes.NewValue(h.objectType, nil)

		created, _ := h.apply(none, config, h.plan("plan create", none, config, nil))
		h.failOn("create", created.Diagnostics)

		got := liveSpec(t, api, kind.res, "demo-x")
		want := runtime.DeepCopyJSON(got)
		setKey(want, access.key, access.closed)

		if !reflect.DeepEqual(got, want) {
			t.Errorf("spec after the create = %v, want %s = %v", got, access.key, access.closed)
		}
	})
}

func TestAccessRemovedFromTheConfigurationIsClosed(t *testing.T) {
	t.Parallel()

	eachAccessAttribute(t, func(t *testing.T, kind keepStoredKind, access accessAttribute, openSpec map[string]any) {
		t.Helper()

		api := applicationClient(kind.res, "demo-x", openSpec)
		h := newKindServer(t, kind.typeName, kind.schema(), api, kind.resource)
		imported := h.read("demo-x")
		configured := h.configurationOf(imported)

		applied, state := h.apply(imported, configured, h.plan("plan configured", imported, configured, nil))
		h.failOn("apply configured", applied.Diagnostics)

		if again := h.plannedValue(state, configured); !again.Equal(state) {
			t.Errorf("the plan over the configured value changes %v to %v", state, again)
		}

		before := runtime.DeepCopyJSON(liveSpec(t, api, kind.res, "demo-x"))
		config := leftOut(t, configured, access.attribute)

		planned := valuesAt(t, h.plannedValue(state, config), access.attribute)
		besideAnother := valuesAt(t, h.plannedValue(state, withWaitTimeout(t, config)), access.attribute)

		applied, closed := h.apply(state, config, h.plan("plan", state, config, applied.Private))
		h.failOn("apply", applied.Diagnostics)

		want := valuesAt(t, closed, access.attribute)
		if !reflect.DeepEqual(planned, want) {
			t.Errorf("planned %s = %v, want the closed value %v", access.attribute, planned, want)
		}

		if !reflect.DeepEqual(besideAnother, want) {
			t.Errorf("planned %s beside another change = %v, want the closed value %v", access.attribute, besideAnother, want)
		}

		setKey(before, access.key, access.closed)

		if got := liveSpec(t, api, kind.res, "demo-x"); !reflect.DeepEqual(got, before) {
			t.Errorf("spec after the removal = %v, want %v", got, before)
		}

		if again := h.plannedValue(closed, config); !again.Equal(closed) {
			t.Errorf("the plan after the removal changes %v to %v", closed, again)
		}
	})
}

// An update from a state that lacks a grant the server holds must not take it
// away, because the plan cannot show that; it may stop instead.
func TestAnUpdateKeepsAGrantThatStateLacks(t *testing.T) {
	t.Parallel()

	eachAccessAttribute(t, func(t *testing.T, kind keepStoredKind, access accessAttribute, openSpec map[string]any) {
		t.Helper()

		if _, isList := access.closed.([]any); access.closed != nil && !isList {
			t.Skip("the state of this attribute is never null")
		}

		api := applicationClient(kind.res, "demo-x", openSpec)
		h := newKindServer(t, kind.typeName, kind.schema(), api, kind.resource)
		before := runtime.DeepCopyJSON(liveSpec(t, api, kind.res, "demo-x"))
		state := leftOut(t, h.read("demo-x"), access.attribute)

		config := withWaitTimeout(t, h.configurationOf(state))
		h.apply(h.writing(state), config, h.plan("plan", state, config, nil))

		if got := liveSpec(t, api, kind.res, "demo-x"); !reflect.DeepEqual(got, before) {
			t.Errorf("spec after the update = %v, want %v", got, before)
		}
	})
}

func TestAccessRemovedFromTheConfigurationIsKept(t *testing.T) {
	t.Parallel()

	for typeSuffix, attributes := range accessKeepsStored() {
		for _, attribute := range attributes {
			t.Run(typeSuffix+"/"+attribute, func(t *testing.T) {
				t.Parallel()

				kind := keepStoredKinds()[typeSuffix]
				if _, found := kind.without(kind.specs[0], attribute); !found {
					t.Fatalf("the spec lacks %s", attribute)
				}

				h := newKindServer(t, kind.typeName, kind.schema(), applicationClient(kind.res, "demo-x", runtime.DeepCopyJSON(kind.specs[0])), kind.resource)
				state := h.read("demo-x")
				config := leftOut(t, h.configurationOf(state), attribute)

				if planned := h.plannedValue(state, config); !planned.Equal(state) {
					t.Errorf("the plan changes %v to %v", state, planned)
				}
			})
		}
	}
}
