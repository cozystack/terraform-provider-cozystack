package provider

import (
	"context"
	"maps"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/cozystack/terraform-provider-cozystack/internal/client"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	rschema "github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-go/tfprotov6"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	"k8s.io/apimachinery/pkg/runtime"
)

// keepStoredKind describes a Kind with a generated spec model. Its specs hold
// together a value for each attribute that the API has no default for.
type keepStoredKind struct {
	res      client.Resource
	typeName string
	schema   func() rschema.Schema
	resource func() resource.Resource
	spec     generatedSpec
	specs    []map[string]any
}

func newKeepStoredKind[M any, PM interface {
	planModelPtr[M]
	generatedSpec
}](res client.Resource, typeSuffix string, schema func() rschema.Schema, specs ...map[string]any) keepStoredKind {
	return keepStoredKind{res, "cozystack_" + typeSuffix, schema, newAppResource[M, PM](res, typeSuffix, schema), PM(new(M)), specs}
}

func keepStoredKinds() map[string]keepStoredKind {
	return map[string]keepStoredKind{
		"bootbox": newKeepStoredKind[bootboxResourceModel](
			client.BootBoxResource(), "bootbox", moduleResourceSchema("bootbox", genBootboxSchema), moduleKinds()["bootbox"].spec),
		"computeplane": newKeepStoredKind[computeplaneResourceModel](
			client.ComputePlaneResource(), "computeplane", moduleResourceSchema("computeplane", genComputeplaneSchema), moduleKinds()["computeplane"].spec),
		"seaweedfs": newKeepStoredKind[seaweedfsResourceModel](
			client.SeaweedFSResource(), "seaweedfs", moduleResourceSchema("seaweedfs", genSeaweedfsSchema), fullSeaweedFSSpec()),
		"etcd": newKeepStoredKind[etcdResourceModel](
			client.EtcdResource(), "etcd", moduleResourceSchema("etcd", genEtcdSchema), moduleKinds()["etcd"].spec),
		"ingress": newKeepStoredKind[ingressResourceModel](
			client.IngressResource(), "ingress", moduleResourceSchema("ingress", genIngressSchema), moduleKinds()["ingress"].spec),
		"bucket":       newKeepStoredKind[bucketResourceModel](client.BucketResource(), "bucket", bucketSchema, fullBucketSpec()),
		"clickhouse":   newKeepStoredKind[clickhouseResourceModel](client.ClickHouseResource(), "clickhouse", clickhouseSchema, fullClickhouseSpec()),
		"external_dns": newKeepStoredKind[externalDNSResourceModel](client.ExternalDNSResource(), "external_dns", externalDNSSchema, fullExternalDNSSpec()),
		"foundationdb": newKeepStoredKind[foundationdbResourceModel](client.FoundationDBResource(), "foundationdb", foundationdbSchema, fullFoundationDBSpec()),
		"harbor":       newKeepStoredKind[harborResourceModel](client.HarborResource(), "harbor", harborSchema, fullHarborSpec()),
		"kafka":        newKeepStoredKind[kafkaResourceModel](client.KafkaResource(), "kafka", kafkaSchema, fullKafkaSpec()),
		"kubernetes":   newKeepStoredKind[kubernetesResourceModel](client.KubernetesResource(), "kubernetes", kubernetesSchema, fullKubernetesSpec()),
		"kubernetes_nodes": newKeepStoredKind[kubernetesNodesResourceModel](client.KubernetesNodesResource(), "kubernetes_nodes", kubernetesNodesSchema,
			withoutKey(fullKubernetesNodesSpec(), "routeTable"), withoutKey(kubernetesNodesSpecFromFactory(), "routeTable")),
		"mariadb": newKeepStoredKind[mariadbResourceModel](client.MariaDBResource(), "mariadb", mariadbSchema, fullMariadbSpec()),
		"mongodb": newKeepStoredKind[mongodbResourceModel](client.MongoDBResource(), "mongodb", mongodbSchema, fullMongodbSpec()),
		"monitoring": newKeepStoredKind[monitoringResourceModel](
			client.MonitoringResource(), "monitoring", moduleResourceSchema("monitoring", genMonitoringSchema), fullMonitoringSpec()),
		"nats":        newKeepStoredKind[natsResourceModel](client.NATSResource(), "nats", natsSchema, fullNatsSpec()),
		"openbao":     newKeepStoredKind[openbaoResourceModel](client.OpenBaoResource(), "openbao", openbaoSchema, fullOpenbaoSpec()),
		"opensearch":  newKeepStoredKind[opensearchResourceModel](client.OpenSearchResource(), "opensearch", opensearchSchema, fullOpensearchSpec()),
		"postgres":    newKeepStoredKind[postgresqlResourceModel](client.PostgresResource(), "postgres", postgresSchema, fullPostgresSpec()),
		"qdrant":      newKeepStoredKind[qdrantResourceModel](client.QdrantResource(), "qdrant", qdrantSchema, fullQdrantSpec()),
		"rabbitmq":    newKeepStoredKind[rabbitmqResourceModel](client.RabbitMQResource(), "rabbitmq", rabbitmqSchema, fullRabbitmqSpec()),
		"redis":       newKeepStoredKind[redisResourceModel](client.RedisResource(), "redis", redisSchema, fullRedisSpec()),
		"tcpbalancer": newKeepStoredKind[tcpbalancerResourceModel](client.TCPBalancerResource(), "tcpbalancer", tcpbalancerSchema, fullTCPBalancerSpec()),
		"tenant":      newKeepStoredKind[tenantResourceModel](client.TenantResource(), "tenant", tenantSchema, fullTenantSpec()),
		"valkey":      newKeepStoredKind[valkeyResourceModel](client.ValkeyResource(), "valkey", valkeySchema, fullValkeySpec()),
		"vmdisk": newKeepStoredKind[vmdiskResourceModel](client.VMDiskResource(), "vmdisk", vmdiskSchema, fullVMDiskSpec(),
			map[string]any{"source": map[string]any{"disk": map[string]any{"name": "base"}}},
			map[string]any{"source": map[string]any{"http": map[string]any{"url": "https://example.com/os.img"}}},
			map[string]any{"source": map[string]any{"upload": map[string]any{}}},
		),
		"vminstance":    newKeepStoredKind[vminstanceResourceModel](client.VMInstanceResource(), "vminstance", vminstanceSchema, fullVMInstanceSpec()),
		"vpc":           newKeepStoredKind[vpcResourceModel](client.VPCResource(), "vpc", vpcSchema, fullVPCSpec()),
		"vpc_cozyplane": newKeepStoredKind[vpcCozyplaneResourceModel](client.VPCCozyplaneResource(), "vpc_cozyplane", vpcCozyplaneSchema, fullVPCCozyplaneSpec()),
		"vpn":           newKeepStoredKind[vpnResourceModel](client.VPNResource(), "vpn", vpnSchema, fullVPNSpec()),
	}
}

func TestEveryGeneratedKindIsListed(t *testing.T) {
	t.Parallel()

	files, err := filepath.Glob("zz_*_gen.go")
	if err != nil {
		t.Fatal(err)
	}

	for _, file := range files {
		code, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}

		name := strings.TrimSuffix(strings.TrimPrefix(file, "zz_"), "_gen.go")
		if _, listed := keepStoredKinds()[name]; strings.Contains(string(code), "specDefaults()") && !listed {
			t.Errorf("keepStoredKinds lacks %s", name)
		}
	}
}

// optionalWithoutDefault lists the dotted paths of the attributes that an
// object can lack.
func (k keepStoredKind) optionalWithoutDefault() []string {
	var out []string

	for dotted := range k.spec.specKeys() {
		attribute := k.attribute(dotted)

		typed, _ := attribute.(rschema.Attribute)
		if typed.IsRequired() || hasField(attribute, "Default") || validatesRequiredInConfig(attribute) || slices.Contains(k.spec.specDefaults(), dotted) {
			continue
		}

		out = append(out, dotted)
	}

	slices.Sort(out)

	return out
}

func (k keepStoredKind) attribute(dotted string) any {
	parts := strings.Split(dotted, ".")

	var attribute any = k.schema().Attributes[parts[0]]
	for _, part := range parts[1:] {
		attribute = childAttribute(attribute, part)
	}

	return attribute
}

// followsConfiguredParent reports whether the attribute at dotted goes when a
// configured parent leaves it out.
func (k keepStoredKind) followsConfiguredParent(dotted string) bool {
	switch typed := k.attribute(dotted).(type) {
	case rschema.SingleNestedAttribute:
		return slices.Contains(typed.PlanModifiers, planmodifier.Object(nullWhenLeftOut()))
	case rschema.ListAttribute:
		return slices.Contains(typed.PlanModifiers, planmodifier.List(nullWhenLeftOut()))
	case rschema.BoolAttribute:
		return slices.Contains(typed.PlanModifiers, planmodifier.Bool(nullWhenLeftOut()))
	}

	return false
}

func validatesRequiredInConfig(attribute any) bool {
	validators := reflect.ValueOf(attribute).FieldByName("Validators")
	if !validators.IsValid() {
		return false
	}

	for i := range validators.Len() {
		if _, ok := validators.Index(i).Interface().(requiredInConfigValidator); ok {
			return true
		}
	}

	return false
}

func (k keepStoredKind) belowList(dotted string) bool {
	parts := strings.Split(dotted, ".")

	var attribute any = k.schema().Attributes[parts[0]]

	for _, part := range parts[1:] {
		if _, isList := attribute.(rschema.ListNestedAttribute); isList {
			return true
		}

		attribute = childAttribute(attribute, part)
	}

	return false
}

// without returns a copy of spec lacking the attribute at dotted, in every
// element or entry of the collections on the way, and whether spec had it.
func (k keepStoredKind) without(spec map[string]any, dotted string) (map[string]any, bool) {
	out := runtime.DeepCopyJSON(spec)
	parts := strings.Split(dotted, ".")
	keys := k.spec.specKeys()

	if len(parts) == 1 {
		_, found := out[keys[dotted]]
		delete(out, keys[dotted])

		return out, found
	}

	var remove func(fields any, attribute any, depth int) bool

	remove = func(value any, attribute any, depth int) bool {
		found := false

		switch attribute.(type) {
		case rschema.ListNestedAttribute:
			elements, _ := value.([]any)
			for _, element := range elements {
				found = removeKey(element, keys, parts, depth, attribute, remove) || found
			}
		case rschema.MapNestedAttribute:
			entries, _ := value.(map[string]any)
			for _, entry := range entries {
				found = removeKey(entry, keys, parts, depth, attribute, remove) || found
			}
		default:
			found = removeKey(value, keys, parts, depth, attribute, remove)
		}

		return found
	}

	found := remove(out[keys[parts[0]]], k.schema().Attributes[parts[0]], 1)

	return out, found
}

func withoutKey(spec map[string]any, key string) map[string]any {
	delete(spec, key)

	return spec
}

func removeKey(value any, keys map[string]string, parts []string, depth int, attribute any, remove func(any, any, int) bool) bool {
	fields, _ := value.(map[string]any)
	key := keys[strings.Join(parts[:depth+1], ".")]

	child, found := fields[key]
	if depth+1 == len(parts) {
		delete(fields, key)

		return found
	}

	return remove(child, childAttribute(attribute, parts[depth]), depth+1)
}

// read refreshes the state of the object the API holds, as after an import.
func (h *kindServer) read(name string) tftypes.Value {
	h.t.Helper()

	object, _ := h.objectType.(tftypes.Object)
	values := map[string]tftypes.Value{}

	for attribute, attributeType := range object.AttributeTypes {
		values[attribute] = tftypes.NewValue(attributeType, nil)
	}

	values["namespace"] = tftypes.NewValue(tftypes.String, "tenant-root")
	values["name"] = tftypes.NewValue(tftypes.String, name)
	values["wait_for_ready"] = tftypes.NewValue(tftypes.Bool, false)
	values["wait_timeout"] = tftypes.NewValue(tftypes.String, "10m")

	current := h.dynamic(tftypes.NewValue(h.objectType, values))

	read, err := h.server.ReadResource(context.Background(), &tfprotov6.ReadResourceRequest{TypeName: h.typeName, CurrentState: current})
	if err != nil {
		h.t.Fatal(err)
	}

	h.failOn("read", read.Diagnostics)

	state, err := read.NewState.Unmarshal(h.objectType)
	if err != nil {
		h.t.Fatal(err)
	}

	return state
}

// unrelatedChange is a configuration that repeats state, or with leftOut only
// the attributes that are not computed and the maps, which leaving out empties,
// and changes wait_timeout.
func (h *kindServer) unrelatedChange(state tftypes.Value, leftOut bool) tftypes.Value {
	h.t.Helper()

	var values map[string]tftypes.Value
	if err := state.As(&values); err != nil {
		h.t.Fatal(err)
	}

	values = maps.Clone(values)

	for name, attribute := range h.schema.Attributes {
		_, isMap := attribute.(rschema.MapNestedAttribute)
		if attribute.IsComputed() && (leftOut && !isMap || !attribute.IsOptional()) {
			values[name] = tftypes.NewValue(values[name].Type(), nil)
		}
	}

	values["wait_timeout"] = tftypes.NewValue(tftypes.String, "21m")

	return tftypes.NewValue(h.objectType, values)
}

// earlierValue returns a value other than current that holds everything current
// does, so that no guard takes the object for changed since the read.
func earlierValue(t *testing.T, current tftypes.Value) tftypes.Value {
	t.Helper()

	typ := current.Type()

	switch composite := typ.(type) {
	case tftypes.List:
		var elements []tftypes.Value

		if !current.IsNull() {
			if err := current.As(&elements); err != nil {
				t.Fatal(err)
			}
		}

		return tftypes.NewValue(typ, append(slices.Clone(elements), sampleValue(composite.ElementType, 1)))
	case tftypes.Map:
		entries := map[string]tftypes.Value{}

		if !current.IsNull() {
			entries = valuesOf(t, current)
		}

		entries["earlier"] = sampleValue(composite.ElementType, 1)

		return tftypes.NewValue(typ, entries)
	}

	return changedValue(typ, current)
}

// earlierAttributes names the spec attributes writing may change, the first one
// that state holds being taken.
func earlierAttributes(typeName string) []string {
	switch typeName {
	case "cozystack_vpc":
		return []string{"routes"}
	case "cozystack_vpc_cozyplane":
		return []string{"mtu"}
	case "cozystack_computeplane":
		return []string{"node_groups"}
	case "cozystack_kubernetes_nodes":
		return []string{"version"}
	case "cozystack_vmdisk":
		// A disk can hold nothing but its source, which the tests are about.
		return []string{attrSchedulingClass, "optical"}
	default:
		return []string{attrSchedulingClass}
	}
}

// writing returns state with an earlier value of one spec attribute, so that an
// apply over it has a change to write: an update that plans no change of the
// spec sends nothing.
func (h *kindServer) writing(state tftypes.Value) tftypes.Value {
	h.t.Helper()

	if state.IsNull() {
		return state
	}

	values := valuesOf(h.t, state)

	for _, name := range earlierAttributes(h.typeName) {
		if current := values[name]; !current.IsNull() || current.Type().Is(tftypes.Bool) {
			values[name] = earlierValue(h.t, current)

			return tftypes.NewValue(h.objectType, values)
		}
	}

	// Nothing to have changed from: the apply is left as the plan has it.
	return state
}

func rawAttribute(t *testing.T, object tftypes.Value, name string) tftypes.Value {
	t.Helper()

	var values map[string]tftypes.Value
	if err := object.As(&values); err != nil {
		t.Fatal(err)
	}

	return values[name]
}

// Each attribute without an API default is taken from the object in turn, so
// configuration and state both lack it.
func TestUnrelatedUpdateOverAMissingValue(t *testing.T) {
	t.Parallel()

	for typeSuffix, kind := range keepStoredKinds() {
		for _, dotted := range kind.optionalWithoutDefault() {
			// The update keeps the live values instead of stopping.
			if plansEmptyObject(kind.attribute(dotted)) {
				continue
			}

			covered := false

			for _, full := range kind.specs {
				lacking, found := kind.without(full, dotted)
				if !found {
					continue
				}

				covered = true

				for name, leftOut := range map[string]bool{"configured": false, "left out": true} {
					t.Run(typeSuffix+"/"+dotted+"/"+name, func(t *testing.T) {
						t.Parallel()
						checkUnrelatedUpdate(t, kind, dotted, lacking, full, leftOut)
					})
				}

				t.Run(typeSuffix+"/"+dotted+"/unknown", func(t *testing.T) {
					t.Parallel()
					checkUnknownStaysPlanned(t, kind, dotted, lacking)
				})
			}

			if !covered {
				t.Errorf("no spec of %s holds %s", typeSuffix, dotted)
			}
		}
	}
}

func checkUnrelatedUpdate(t *testing.T, kind keepStoredKind, dotted string, lacking, full map[string]any, leftOut bool) {
	t.Helper()

	root, _, _ := strings.Cut(dotted, ".")
	open := func(spec map[string]any) (*client.Client, *kindServer) {
		api := applicationClient(kind.res, "demo-x", runtime.DeepCopyJSON(spec))

		return api, newKindServer(t, kind.typeName, kind.schema(), api, kind.resource)
	}
	live := func(api *client.Client) map[string]any {
		got, err := api.Get(context.Background(), kind.res, "tenant-root", "demo-x")
		if err != nil {
			t.Fatal(err)
		}

		return got.Spec
	}

	_, server := open(lacking)
	state := server.read("demo-x")
	config := server.unrelatedChange(state, leftOut)
	// A disk can hold nothing but its source, and then only a configured value
	// makes the update a change of the spec.
	if kind.typeName == "cozystack_vmdisk" {
		values := valuesOf(t, config)
		values[attrSchedulingClass] = tftypes.NewValue(tftypes.String, "gpu")
		config = tftypes.NewValue(server.objectType, values)
	}

	planned := server.plan("plan", state, config, nil)

	proposed, err := planned.PlannedState.Unmarshal(server.objectType)
	if err != nil {
		t.Fatal(err)
	}

	if got, want := rawAttribute(t, proposed, root), rawAttribute(t, state, root); !got.Equal(want) {
		t.Errorf("planned %s = %v, want the stored %v", root, got, want)
	}

	api, server := open(full)

	applied, _, _ := server.applyUnchecked(server.writing(state), config, planned)
	if len(applied.Diagnostics) != 1 || !strings.Contains(applied.Diagnostics[0].Detail, strings.Split(dotted, ".")[strings.Count(dotted, ".")]) {
		t.Errorf("diagnostics = %v, want one that names %s", applied.Diagnostics, dotted)
	}

	if got := live(api); !reflect.DeepEqual(got, full) {
		t.Errorf("the refused update changed the spec to %v, want %v", got, full)
	}

	state = server.read("demo-x")
	planned = server.plan("plan after a refresh", state, config, nil)

	proposed, err = planned.PlannedState.Unmarshal(server.objectType)
	if err != nil {
		t.Fatal(err)
	}

	// A configured list is written whole and an attribute that follows the
	// configuration goes, so the plan shows the removal. Every map stays
	// configured, the lists only without leftOut.
	attribute := kind.schema().Attributes[root]
	if kind.belowList(dotted) && !leftOut || kind.followsConfiguredParent(dotted) && !kind.belowList(dotted) || !attribute.IsComputed() {
		if rawAttribute(t, proposed, root).Equal(rawAttribute(t, state, root)) {
			t.Errorf("the plan after a refresh does not show that %s goes", dotted)
		}

		return
	}

	applied, _ = server.apply(server.writing(state), config, planned)
	server.failOn("apply after a refresh", applied.Diagnostics)

	key := kind.spec.specKeys()[root]
	if got := live(api)[key]; !reflect.DeepEqual(got, full[key]) {
		t.Errorf("%s after a refresh and an update = %v, want %v", key, got, full[key])
	}
}

// checkUnknownStaysPlanned configures a value that state lacks and that is
// known only at apply. Planned as null, it would fail that apply.
func checkUnknownStaysPlanned(t *testing.T, kind keepStoredKind, dotted string, lacking map[string]any) {
	t.Helper()

	server := newKindServer(t, kind.typeName, kind.schema(), applicationClient(kind.res, "demo-x", runtime.DeepCopyJSON(lacking)), kind.resource)
	state := server.read("demo-x")
	configured := 0

	config, err := tftypes.Transform(server.unrelatedChange(state, false), func(at *tftypes.AttributePath, value tftypes.Value) (tftypes.Value, error) {
		if !atAttribute(at, dotted) {
			return value, nil
		}

		configured++

		return tftypes.NewValue(value.Type(), tftypes.UnknownValue), nil
	})
	if err != nil {
		t.Fatal(err)
	}

	proposed, err := server.plan("plan", state, config, nil).PlannedState.Unmarshal(server.objectType)
	if err != nil {
		t.Fatal(err)
	}

	planned := 0

	err = tftypes.Walk(proposed, func(at *tftypes.AttributePath, value tftypes.Value) (bool, error) {
		if atAttribute(at, dotted) {
			planned++

			if value.IsKnown() {
				t.Errorf("planned %s = %v, want unknown", at, value)
			}
		}

		return value.IsKnown(), nil
	})
	if err != nil {
		t.Fatal(err)
	}

	if configured == 0 || planned != configured {
		t.Errorf("the plan holds %d of %d configured values", planned, configured)
	}
}

// Each planned entry of a list goes with the configured, stored and live entry
// of the same name, wherever that one stands.
func TestListEntriesAreMatchedByName(t *testing.T) {
	t.Parallel()

	kind := keepStoredKinds()["vminstance"]
	bare := func(name string) map[string]any { return map[string]any{"name": name} }
	full := map[string]any{"name": "b", "bus": "sata", "bootOrder": int64(1)}
	open := func(disks ...any) *kindServer {
		return newKindServer(t, kind.typeName, kind.schema(), applicationClient(kind.res, "demo-x", map[string]any{"disks": disks}), kind.resource)
	}
	disk := func(object tftypes.Value, index int, attribute string) tftypes.Value {
		var (
			disks  []tftypes.Value
			values map[string]tftypes.Value
		)

		if err := rawAttribute(t, object, "disks").As(&disks); err != nil {
			t.Fatal(err)
		}

		if err := disks[index].As(&values); err != nil {
			t.Fatal(err)
		}

		return values[attribute]
	}

	for name, tt := range map[string]struct {
		configured, live []any
		unknownBus       bool
		wantKnown        bool
		refused          string
	}{
		"reordered":                       {configured: []any{full, bare("a")}, live: []any{bare("a"), full}, wantKnown: true},
		"reordered over a live value":     {configured: []any{full, bare("a")}, live: []any{map[string]any{"name": "a", "bus": "scsi"}, full}, wantKnown: true, refused: "disks[1].bus"},
		"reordered with an unknown value": {configured: []any{full, bare("a")}, live: []any{bare("a"), full}, unknownBus: true},
		"an entry that state lacks":       {configured: []any{bare("a"), full, bare("c")}, live: []any{bare("a"), full}},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			state := open(bare("a"), full).read("demo-x")
			wanted := open(tt.configured...)
			last := len(tt.configured) - 1

			config, err := tftypes.Transform(wanted.unrelatedChange(wanted.read("demo-x"), false), func(at *tftypes.AttributePath, value tftypes.Value) (tftypes.Value, error) {
				if tt.unknownBus && at.Equal(tftypes.NewAttributePath().WithAttributeName("disks").WithElementKeyInt(last).WithAttributeName("bus")) {
					return tftypes.NewValue(value.Type(), tftypes.UnknownValue), nil
				}

				return value, nil
			})
			if err != nil {
				t.Fatal(err)
			}

			server := open(tt.live...)
			planned := server.plan("plan", state, config, nil)

			proposed, err := planned.PlannedState.Unmarshal(server.objectType)
			if err != nil {
				t.Fatal(err)
			}

			if bus := disk(proposed, last, "bus"); bus.IsKnown() != tt.wantKnown {
				t.Errorf("planned bus of the last disk = %v, want known: %v", bus, tt.wantKnown)
			}

			applied, _, _ := server.applyUnchecked(state, config, planned)

			switch {
			case tt.unknownBus:
			case tt.refused == "":
				server.failOn("apply", applied.Diagnostics)
			case len(applied.Diagnostics) != 1 || !strings.Contains(applied.Diagnostics[0].Detail, tt.refused):
				t.Errorf("diagnostics = %v, want one that names %s", applied.Diagnostics, tt.refused)
			}
		})
	}
}

func TestRefusedUpdateNamesThePathAndNotTheValue(t *testing.T) {
	t.Parallel()

	kind := keepStoredKinds()["vpn"]
	users := func(user map[string]any) map[string]any {
		return map[string]any{"users": map[string]any{"alice": user}}
	}

	server := newKindServer(t, kind.typeName, kind.schema(), applicationClient(kind.res, "demo-x", users(map[string]any{})), kind.resource)
	state := server.read("demo-x")
	config := server.unrelatedChange(state, false)
	planned := server.plan("plan", state, config, nil)

	server = newKindServer(t, kind.typeName, kind.schema(),
		applicationClient(kind.res, "demo-x", users(map[string]any{"password": "hunter2"})), kind.resource)
	applied, _, _ := server.applyUnchecked(server.writing(state), config, planned)

	if len(applied.Diagnostics) != 1 {
		t.Fatalf("diagnostics = %v, want one", applied.Diagnostics)
	}

	text := applied.Diagnostics[0].Summary + applied.Diagnostics[0].Detail
	if !regexp.MustCompile(`users\["alice"\]\.password: .*refresh`).MatchString(text) || strings.Contains(text, "hunter2") {
		t.Errorf("error = %q, want the path and no value", text)
	}
}
