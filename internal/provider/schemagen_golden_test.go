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
	"strconv"
	"strings"
	"testing"
	"unsafe"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	dsschema "github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	rschema "github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/defaults"
	"github.com/hashicorp/terraform-plugin-framework/types/basetypes"
)

var updateGolden = flag.Bool("update", false, "rewrite the golden comparison files")

const goldenDir = "../../tools/schemagen/testdata/golden"

type goldenKind struct {
	suffix        string
	hand, gen     func() rschema.Schema
	handDS, genDS func() dsschema.Schema
	fields        []specField
}

func goldenKinds() []goldenKind {
	return []goldenKind{
		{suffix: "redis", hand: redisSchema, gen: genRedisSchema, fields: genRedisFields, genDS: genRedisDataSourceSchema},
		{suffix: "harbor", hand: harborSchema, gen: genHarborSchema, fields: genHarborFields, handDS: harborDataSourceSchema, genDS: genHarborDataSourceSchema},
		{suffix: "kubernetes", hand: kubernetesSchema, gen: genKubernetesSchema, fields: genKubernetesFields, handDS: kubernetesDataSourceSchema, genDS: genKubernetesDataSourceSchema},
		{suffix: "bucket", hand: bucketSchema, gen: genBucketSchema, fields: genBucketFields},
		{suffix: "clickhouse", hand: clickhouseSchema, gen: genClickhouseSchema, fields: genClickhouseFields},
		{suffix: "foundationdb", hand: foundationdbSchema, gen: genFoundationdbSchema, fields: genFoundationdbFields},
		{suffix: "kafka", hand: kafkaSchema, gen: genKafkaSchema, fields: genKafkaFields},
		{suffix: "kubernetes_nodes", hand: kubernetesNodesSchema, gen: genKubernetesNodesSchema, fields: genKubernetesNodesFields},
		{suffix: "mariadb", hand: mariadbSchema, gen: genMariadbSchema, fields: genMariadbFields},
		{suffix: "mongodb", hand: mongodbSchema, gen: genMongodbSchema, fields: genMongodbFields},
		{suffix: "nats", hand: natsSchema, gen: genNatsSchema, fields: genNatsFields},
		{suffix: "openbao", hand: openbaoSchema, gen: genOpenbaoSchema, fields: genOpenbaoFields},
		{suffix: "opensearch", hand: opensearchSchema, gen: genOpensearchSchema, fields: genOpensearchFields},
		{suffix: "postgres", hand: postgresSchema, gen: genPostgresSchema, fields: genPostgresFields},
		{suffix: "qdrant", hand: qdrantSchema, gen: genQdrantSchema, fields: genQdrantFields},
		{suffix: "rabbitmq", hand: rabbitmqSchema, gen: genRabbitmqSchema, fields: genRabbitmqFields},
		{suffix: "tcpbalancer", hand: tcpbalancerSchema, gen: genTcpbalancerSchema, fields: genTcpbalancerFields},
		{suffix: "tenant", hand: tenantSchema, gen: genTenantSchema, fields: genTenantFields},
		{suffix: "vmdisk", hand: vmdiskSchema, gen: genVmdiskSchema, fields: genVmdiskFields},
		{suffix: "vminstance", hand: vminstanceSchema, gen: genVminstanceSchema, fields: genVminstanceFields},
		{suffix: "vpc", hand: vpcSchema, gen: genVpcSchema, fields: genVpcFields},
		{suffix: "vpn", hand: vpnSchema, gen: genVpnSchema, fields: genVpnFields},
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

// staticDefaults renders a provider-side static default as compact JSON, the
// form specField.Default holds, so the two compare directly. An object default
// is split into its fields, keyed by their paths below path.
func staticDefaults(value reflect.Value, path string, out map[string]string) {
	field := value.FieldByName("Default")
	if !field.IsValid() || field.IsNil() {
		return
	}

	ctx := context.Background()

	var planned attr.Value

	switch def := field.Interface().(type) {
	case defaults.String:
		var resp defaults.StringResponse

		def.DefaultString(ctx, defaults.StringRequest{}, &resp)
		planned = resp.PlanValue
	case defaults.Int64:
		var resp defaults.Int64Response

		def.DefaultInt64(ctx, defaults.Int64Request{}, &resp)
		planned = resp.PlanValue
	case defaults.Bool:
		var resp defaults.BoolResponse

		def.DefaultBool(ctx, defaults.BoolRequest{}, &resp)
		planned = resp.PlanValue
	case defaults.Object:
		var resp defaults.ObjectResponse

		def.DefaultObject(ctx, defaults.ObjectRequest{}, &resp)
		planned = resp.PlanValue
	case defaults.List:
		var resp defaults.ListResponse

		def.DefaultList(ctx, defaults.ListRequest{}, &resp)
		planned = resp.PlanValue
	case defaults.Map:
		var resp defaults.MapResponse

		def.DefaultMap(ctx, defaults.MapRequest{}, &resp)
		planned = resp.PlanValue
	default:
		out[path] = fmt.Sprintf("<%T>", field.Interface())

		return
	}

	recordDefault(planned, path, out)
}

func recordDefault(value attr.Value, path string, out map[string]string) {
	if object, ok := value.(basetypes.ObjectValue); ok && !object.IsNull() {
		for name, child := range object.Attributes() {
			recordDefault(child, path+"."+name, out)
		}

		return
	}

	if rendered := valueJSON(value); rendered != "" {
		out[path] = rendered
	}
}

// valueJSON renders a known scalar, list or map value as compact JSON; null
// renders empty, since a null default writes nothing.
func valueJSON(value attr.Value) string {
	if value.IsNull() || value.IsUnknown() {
		return ""
	}

	switch v := value.(type) {
	case basetypes.StringValue:
		return strconv.Quote(v.ValueString())
	case basetypes.Int64Value:
		return strconv.FormatInt(v.ValueInt64(), 10)
	case basetypes.BoolValue:
		return strconv.FormatBool(v.ValueBool())
	case basetypes.ListValue:
		items := make([]string, 0, len(v.Elements()))
		for _, element := range v.Elements() {
			items = append(items, valueJSON(element))
		}

		return "[" + strings.Join(items, ",") + "]"
	case basetypes.MapValue:
		entries := make([]string, 0, len(v.Elements()))
		for _, key := range slices.Sorted(maps.Keys(v.Elements())) {
			entries = append(entries, strconv.Quote(key)+":"+valueJSON(v.Elements()[key]))
		}

		return "{" + strings.Join(entries, ",") + "}"
	}

	return value.String()
}

// specPlacement records, per attribute path, its schema default and where it
// sits: at the top of the spec, inside objects only, or inside a list or map,
// which installation defaults fill only as a whole.
type specPlacement struct {
	chartDefault string
	placement    string
}

func schemaDefaults(fields []specField, prefix, placement string, out map[string]specPlacement) {
	for _, field := range fields {
		path := prefix + field.Attr
		out[path] = specPlacement{chartDefault: field.Default, placement: placement}

		inner := placement
		switch {
		case field.Kind == fieldList || field.Kind == fieldMap:
			inner = "collection"
		case placement == "top":
			inner = "object"
		}

		schemaDefaults(field.Children, path+".", inner, out)
	}
}

// migrationEffect says what dropping a provider-side static default does to
// an existing object whose state holds that default, and to a new one.
func migrationEffect(provider, chart, genMode, placement string) string {
	var existing string

	switch {
	case chart == "" && genMode == "optional":
		existing = "one-time diff: the plan removes the value and the key leaves the spec"
	case chart == "":
		existing = "no diff; the next update made for another reason leaves the key out and it reads back null"
	case chart == provider:
		existing = "no diff; the value stays, shown as known after apply on updates made for another reason"
	default:
		existing = "no diff; the next update made for another reason moves the value from " + provider + " to " + chart
	}

	create := map[string]string{
		"top":        "installation default applies on create",
		"object":     "installation default applies on create unless the configuration sets its block to {}",
		"collection": "no change: installation defaults fill a list or map only as a whole",
	}[placement]

	return existing + " | " + create
}

// TestStaticDefaultMigration lists every provider-side static default with the
// schema default it stands in for and what dropping it does.
func TestStaticDefaultMigration(t *testing.T) {
	var report strings.Builder

	report.WriteString("| Kind | Attribute | Provider default | Schema default | Existing object after the switch | New object |\n")
	report.WriteString("| --- | --- | --- | --- | --- | --- |\n")

	for _, kind := range goldenKinds() {
		gen := dumpResource(kind.gen())
		spec := map[string]specPlacement{}
		schemaDefaults(kind.fields, "", "top", spec)

		static := map[string]string{}
		collectStaticDefaults(reflect.ValueOf(kind.hand().Attributes), "", static)

		for _, path := range slices.Sorted(maps.Keys(static)) {
			provider := static[path]
			at, isSpec := spec[path]

			if !isSpec {
				continue
			}

			fmt.Fprintf(&report, "| %s | `%s` | `%s` | `%s` | %s |\n", kind.suffix, path, provider, orNone(at.chartDefault),
				migrationEffect(provider, at.chartDefault, gen[path].Mode, at.placement))
		}
	}

	checkGolden(t, "static_defaults.md", report.String())
}

func collectStaticDefaults(attributes reflect.Value, prefix string, out map[string]string) {
	for _, key := range attributes.MapKeys() {
		value := attributes.MapIndex(key).Elem()
		path := prefix + key.String()

		staticDefaults(value, path, out)

		if children := value.FieldByName("Attributes"); children.IsValid() {
			collectStaticDefaults(children, path+".", out)
		}

		if nested := value.FieldByName("NestedObject"); nested.IsValid() {
			collectStaticDefaults(nested.FieldByName("Attributes"), path+".", out)
		}
	}
}
