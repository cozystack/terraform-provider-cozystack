//go:build schemagen

package provider

import (
	"context"
	"flag"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"slices"
	"strings"
	"testing"
	"unsafe"

	dsschema "github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	rschema "github.com/hashicorp/terraform-plugin-framework/resource/schema"
)

var updateGolden = flag.Bool("update", false, "rewrite the golden comparison files")

const goldenDir = "../../tools/schemagen/testdata/golden"

type goldenKind struct {
	suffix        string
	hand, gen     func() rschema.Schema
	handDS, genDS func() dsschema.Schema
}

func goldenKinds() []goldenKind {
	return []goldenKind{
		{suffix: "redis", hand: redisSchema, gen: genRedisSchema, genDS: genRedisDataSourceSchema},
		{suffix: "harbor", hand: harborSchema, gen: genHarborSchema, handDS: harborDataSourceSchema, genDS: genHarborDataSourceSchema},
		{suffix: "kubernetes", hand: kubernetesSchema, gen: genKubernetesSchema, handDS: kubernetesDataSourceSchema, genDS: genKubernetesDataSourceSchema},
		{suffix: "bucket", hand: bucketSchema, gen: genBucketSchema},
		{suffix: "clickhouse", hand: clickhouseSchema, gen: genClickhouseSchema},
		{suffix: "foundationdb", hand: foundationdbSchema, gen: genFoundationdbSchema},
		{suffix: "kafka", hand: kafkaSchema, gen: genKafkaSchema},
		{suffix: "kubernetes_nodes", hand: kubernetesNodesSchema, gen: genKubernetesNodesSchema},
		{suffix: "mariadb", hand: mariadbSchema, gen: genMariadbSchema},
		{suffix: "mongodb", hand: mongodbSchema, gen: genMongodbSchema},
		{suffix: "nats", hand: natsSchema, gen: genNatsSchema},
		{suffix: "openbao", hand: openbaoSchema, gen: genOpenbaoSchema},
		{suffix: "opensearch", hand: opensearchSchema, gen: genOpensearchSchema},
		{suffix: "postgres", hand: postgresSchema, gen: genPostgresSchema},
		{suffix: "qdrant", hand: qdrantSchema, gen: genQdrantSchema},
		{suffix: "rabbitmq", hand: rabbitmqSchema, gen: genRabbitmqSchema},
		{suffix: "tcpbalancer", hand: tcpbalancerSchema, gen: genTcpbalancerSchema},
		{suffix: "tenant", hand: tenantSchema, gen: genTenantSchema},
		{suffix: "vmdisk", hand: vmdiskSchema, gen: genVmdiskSchema},
		{suffix: "vminstance", hand: vminstanceSchema, gen: genVminstanceSchema},
		{suffix: "vpc", hand: vpcSchema, gen: genVpcSchema},
		{suffix: "vpn", hand: vpnSchema, gen: genVpnSchema},
	}
}

// dumped is the comparable view of one attribute.
type dumped struct {
	Type          string
	Mode          string
	Sensitive     bool
	Default       string
	Validators    []string
	PlanModifiers []string
	Description   string
}

type fwAttribute interface {
	IsRequired() bool
	IsOptional() bool
	IsComputed() bool
	IsSensitive() bool
	GetMarkdownDescription() string
}

type described interface {
	Description(ctx context.Context) string
}

// dumpAttributes flattens a schema into dotted paths. It reads the framework
// attribute structs by reflection, so it serves resource and data source
// schemas, hand-written and generated, through one code path.
func dumpAttributes(attributes reflect.Value, prefix string, out map[string]dumped) {
	for _, key := range attributes.MapKeys() {
		value := attributes.MapIndex(key).Elem()
		path := prefix + key.String()

		attribute, ok := value.Interface().(fwAttribute)
		if !ok {
			panic("not an attribute: " + path)
		}

		out[path] = dumped{
			Type:          typeName(value),
			Mode:          mode(attribute),
			Sensitive:     attribute.IsSensitive(),
			Default:       describeField(value, "Default"),
			Validators:    canonicalList(value.FieldByName("Validators")),
			PlanModifiers: describeList(value.FieldByName("PlanModifiers")),
			Description:   attribute.GetMarkdownDescription(),
		}

		if children := value.FieldByName("Attributes"); children.IsValid() {
			dumpAttributes(children, path+".", out)
		}

		if nested := value.FieldByName("NestedObject"); nested.IsValid() {
			dumpAttributes(nested.FieldByName("Attributes"), path+".", out)
		}
	}
}

func typeName(value reflect.Value) string {
	name := strings.TrimSuffix(value.Type().Name(), "Attribute")

	if custom := value.FieldByName("CustomType"); custom.IsValid() && !custom.IsNil() {
		name += "(" + fmt.Sprintf("%T", custom.Interface()) + ")"
	}

	if elem := value.FieldByName("ElementType"); elem.IsValid() && !elem.IsNil() {
		name += "[" + fmt.Sprint(elem.Interface()) + "]"
	}

	return name
}

func mode(attribute fwAttribute) string {
	switch {
	case attribute.IsRequired():
		return "required"
	case attribute.IsOptional() && attribute.IsComputed():
		return "optional+computed"
	case attribute.IsOptional():
		return "optional"
	}

	return "computed"
}

func describeField(value reflect.Value, field string) string {
	f := value.FieldByName(field)
	if !f.IsValid() || f.IsNil() {
		return ""
	}

	return f.Interface().(described).Description(context.Background())
}

func describeList(list reflect.Value) []string {
	if !list.IsValid() {
		return nil
	}

	var out []string

	for i := range list.Len() {
		item := list.Index(i).Interface()
		out = append(out, fmt.Sprintf("%T: %s", item, item.(described).Description(context.Background())))
	}

	return out
}

// canonicalList renders validators so that equal constraints compare equal:
// a regex by its pattern, not by its message; a OneOf by its sorted values.
func canonicalList(list reflect.Value) []string {
	if !list.IsValid() {
		return nil
	}

	var out []string

	for i := range list.Len() {
		out = append(out, canonicalValidator(list.Index(i).Interface()))
	}

	slices.Sort(out)

	return out
}

func canonicalValidator(v any) string {
	copied := reflect.New(reflect.TypeOf(v)).Elem()
	copied.Set(reflect.ValueOf(v))

	if copied.Kind() == reflect.Struct {
		if field := copied.FieldByName("regexp"); field.IsValid() {
			re := reflect.NewAt(field.Type(), unsafe.Pointer(field.UnsafeAddr())).Elem().Interface().(*regexp.Regexp)

			return "RegexMatches(" + re.String() + ")"
		}

		if field := copied.FieldByName("values"); field.IsValid() && field.Kind() == reflect.Slice {
			values := reflect.NewAt(field.Type(), unsafe.Pointer(field.UnsafeAddr())).Elem()
			items := make([]string, 0, values.Len())

			for i := range values.Len() {
				items = append(items, fmt.Sprint(values.Index(i).Interface()))
			}

			slices.Sort(items)

			return "OneOf(" + strings.Join(items, ", ") + ")"
		}
	}

	return fmt.Sprintf("%T: %s", v, v.(described).Description(context.Background()))
}

type comparison struct {
	identical, added, missing []string
	different                 map[string][]string
	descriptionOnly           []string
	hand, gen                 map[string]dumped
}

func compareSchemas(hand, gen map[string]dumped) comparison {
	c := comparison{different: map[string][]string{}, hand: hand, gen: gen}

	for _, path := range slices.Sorted(maps.Keys(gen)) {
		if _, ok := hand[path]; !ok {
			c.added = append(c.added, path)
		}
	}

	for _, path := range slices.Sorted(maps.Keys(hand)) {
		g, ok := gen[path]
		if !ok {
			c.missing = append(c.missing, path)

			continue
		}

		diffs := fieldDiffs(hand[path], g)

		switch {
		case len(diffs) == 0:
			c.identical = append(c.identical, path)
		case len(diffs) == 1 && strings.HasPrefix(diffs[0], "description"):
			c.descriptionOnly = append(c.descriptionOnly, path)
		default:
			c.different[path] = diffs
		}
	}

	return c
}

func fieldDiffs(h, g dumped) []string {
	var diffs []string

	add := func(field, hv, gv string) {
		if hv != gv {
			diffs = append(diffs, fmt.Sprintf("%s: hand-written `%s`, generated `%s`", field, orNone(hv), orNone(gv)))
		}
	}

	add("type", h.Type, g.Type)
	add("mode", h.Mode, g.Mode)
	add("sensitive", fmt.Sprint(h.Sensitive), fmt.Sprint(g.Sensitive))
	add("default", h.Default, g.Default)
	add("validators", strings.Join(h.Validators, "; "), strings.Join(g.Validators, "; "))
	add("plan modifiers", strings.Join(h.PlanModifiers, "; "), strings.Join(g.PlanModifiers, "; "))

	if h.Description != g.Description {
		diffs = append(diffs, "description")
	}

	return diffs
}

func orNone(s string) string {
	if s == "" {
		return "none"
	}

	return s
}

func dumpResource(s rschema.Schema) map[string]dumped {
	out := map[string]dumped{}
	dumpAttributes(reflect.ValueOf(s.Attributes), "", out)

	return out
}

func dumpDataSource(s dsschema.Schema) map[string]dumped {
	out := map[string]dumped{}
	dumpAttributes(reflect.ValueOf(s.Attributes), "", out)

	return out
}

func (c comparison) summary() string {
	return fmt.Sprintf("| %d | %d | %d | %d | %d |", len(c.identical), len(c.descriptionOnly), len(c.different), len(c.added), len(c.missing))
}

func (c comparison) render(kind string) string {
	var b strings.Builder

	fmt.Fprintf(&b, "# %s: hand-written vs generated resource schema\n\n", kind)
	b.WriteString("| Identical | Description only | Different | Added | Missing |\n| --- | --- | --- | --- | --- |\n")
	b.WriteString(c.summary() + "\n\n")

	b.WriteString("## Added (in the API, not modelled by hand)\n\n")

	for _, path := range c.added {
		g := c.gen[path]
		fmt.Fprintf(&b, "- `%s` %s, %s\n", path, g.Type, g.Mode)
	}

	b.WriteString("\n## Missing (hand-written only)\n\n")

	for _, path := range c.missing {
		h := c.hand[path]
		fmt.Fprintf(&b, "- `%s` %s, %s\n", path, h.Type, h.Mode)
	}

	b.WriteString("\n## Different\n\n")

	for _, path := range slices.Sorted(maps.Keys(c.different)) {
		fmt.Fprintf(&b, "### `%s`\n\n", path)

		for _, diff := range c.different[path] {
			if diff == "description" {
				continue
			}

			fmt.Fprintf(&b, "- %s\n", diff)
		}

		b.WriteString("\n")
	}

	b.WriteString("## Descriptions that differ\n\n")

	for _, path := range slices.Sorted(maps.Keys(c.hand)) {
		g, ok := c.gen[path]
		if !ok || g.Description == c.hand[path].Description {
			continue
		}

		fmt.Fprintf(&b, "- `%s`\n  - hand-written: %s\n  - generated: %s\n", path, c.hand[path].Description, g.Description)
	}

	return b.String()
}

func checkGolden(t *testing.T, name, got string) {
	t.Helper()

	path := filepath.Join(goldenDir, name)

	if *updateGolden {
		if err := os.MkdirAll(goldenDir, 0o750); err != nil {
			t.Fatal(err)
		}

		if err := os.WriteFile(path, []byte(got), 0o600); err != nil {
			t.Fatal(err)
		}

		return
	}

	want, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read %s (run with -update to create it): %v", path, err)
	}

	if string(want) != got {
		t.Errorf("%s is stale; run go test -tags schemagen -run TestSchemagenGolden ./internal/provider/ -update", path)
	}
}

func TestSchemagenGolden(t *testing.T) {
	var summary strings.Builder

	summary.WriteString("| Kind | Identical | Description only | Different | Added | Missing |\n")
	summary.WriteString("| --- | --- | --- | --- | --- | --- |\n")

	for _, kind := range goldenKinds() {
		c := compareSchemas(dumpResource(kind.hand()), dumpResource(kind.gen()))
		fmt.Fprintf(&summary, "| %s %s\n", kind.suffix, c.summary())

		checkGolden(t, kind.suffix+".md", c.render(kind.suffix))

		if kind.handDS != nil {
			ds := compareSchemas(dumpDataSource(kind.handDS()), dumpDataSource(kind.genDS()))
			checkGolden(t, kind.suffix+"_data_source.md", ds.render(kind.suffix+" data source"))
		}
	}

	checkGolden(t, "summary.md", summary.String())
}

// TestGeneratedSchemasPassFrameworkValidation runs the framework's own
// implementation checks, which reject reserved attribute names.
func TestGeneratedSchemasPassFrameworkValidation(t *testing.T) {
	ctx := context.Background()

	var report strings.Builder

	schemas := map[string]rschema.Schema{
		"external_dns": genExternalDnsSchema(), "seaweedfs": genSeaweedfsSchema(), "monitoring": genMonitoringSchema(),
		"bootbox": genBootboxSchema(), "computeplane": genComputeplaneSchema(), "etcd": genEtcdSchema(),
		"info": genInfoSchema(), "ingress": genIngressSchema(), "valkey": genValkeySchema(),
	}

	for _, kind := range goldenKinds() {
		schemas[kind.suffix] = kind.gen()
	}

	for _, name := range slices.Sorted(maps.Keys(schemas)) {
		for _, d := range schemas[name].ValidateImplementation(ctx) {
			fmt.Fprintf(&report, "%s: %s: %s\n", name, d.Summary(), d.Detail())
		}
	}

	checkGolden(t, "framework_validation.txt", report.String())
}

// supersetViolations lists what would break a configuration or a stored state
// if the generated schema replaced the hand-written one: a removed or retyped
// attribute, an attribute that becomes required, a secret that stops being
// sensitive. Everything else, added attributes included, is compatible.
func supersetViolations(hand, gen map[string]dumped) []string {
	var out []string

	for _, path := range slices.Sorted(maps.Keys(hand)) {
		h := hand[path]
		g, ok := gen[path]

		switch {
		case !ok:
			out = append(out, path+": removed")
		case h.Type != g.Type:
			out = append(out, path+": type "+h.Type+" -> "+g.Type)
		case g.Mode == "required" && h.Mode != "required":
			out = append(out, path+": becomes required")
		case h.Sensitive && !g.Sensitive:
			out = append(out, path+": no longer sensitive")
		}
	}

	return out
}

// TestGeneratedSchemaIsSupersetOfHandwritten is the guard a migration would
// keep: today it records the violations the override layer has to close.
func TestGeneratedSchemaIsSupersetOfHandwritten(t *testing.T) {
	var report strings.Builder

	for _, kind := range goldenKinds() {
		for _, violation := range supersetViolations(dumpResource(kind.hand()), dumpResource(kind.gen())) {
			fmt.Fprintf(&report, "%s.%s\n", kind.suffix, violation)
		}
	}

	checkGolden(t, "superset_violations.txt", report.String())
}
