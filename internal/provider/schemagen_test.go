package provider

import (
	"context"
	"fmt"
	"maps"
	"reflect"
	"regexp"
	"slices"
	"strings"
	"testing"
	"unsafe"

	"github.com/hashicorp/terraform-plugin-framework-jsontypes/jsontypes"
	"github.com/hashicorp/terraform-plugin-framework-validators/int64validator"
	"github.com/hashicorp/terraform-plugin-framework-validators/listvalidator"
	"github.com/hashicorp/terraform-plugin-framework-validators/objectvalidator"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	dsschema "github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	rschema "github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/objectplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringdefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

var generatedTypeNames = []string{
	"bootbox", "bucket", "clickhouse", "computeplane", "etcd", "external_dns", "foundationdb", "harbor", "ingress", "kafka", "kubernetes", "kubernetes_nodes", "mariadb",
	"mongodb", "monitoring", "nats", "openbao", "opensearch", "postgres", "qdrant", "rabbitmq", "redis", "seaweedfs", "tcpbalancer",
	"tenant", "valkey", "vmdisk", "vminstance", "vpc", "vpc_cozyplane", "vpn",
}

// dataSourceOnlyTypeNames lists the generated Kinds without a resource.
var dataSourceOnlyTypeNames = []string{"info"}

func registeredSchemas(t *testing.T) (map[string]rschema.Schema, map[string]dsschema.Schema) {
	t.Helper()

	ctx := context.Background()
	prov := New("test")()
	resources := map[string]rschema.Schema{}
	dataSources := map[string]dsschema.Schema{}

	for _, factory := range prov.Resources(ctx) {
		r := factory()

		var meta resource.MetadataResponse

		r.Metadata(ctx, resource.MetadataRequest{ProviderTypeName: "cozystack"}, &meta)

		var resp resource.SchemaResponse

		r.Schema(ctx, resource.SchemaRequest{}, &resp)
		resources[strings.TrimPrefix(meta.TypeName, "cozystack_")] = resp.Schema
	}

	for _, factory := range prov.DataSources(ctx) {
		d := factory()

		var meta datasource.MetadataResponse

		d.Metadata(ctx, datasource.MetadataRequest{ProviderTypeName: "cozystack"}, &meta)

		var resp datasource.SchemaResponse

		d.Schema(ctx, datasource.SchemaRequest{}, &resp)
		dataSources[strings.TrimPrefix(meta.TypeName, "cozystack_")] = resp.Schema
	}

	return resources, dataSources
}

type described interface {
	Description(ctx context.Context) string
}

type fwAttribute interface {
	IsRequired() bool
	IsOptional() bool
	IsComputed() bool
	IsSensitive() bool
	IsWriteOnly() bool
	GetDescription() string
	GetMarkdownDescription() string
	GetDeprecationMessage() string
}

func dumpSchema(schema any) map[string]string {
	value := reflect.ValueOf(schema)
	header := make([]string, 0, 5)

	for _, name := range []string{"MarkdownDescription", "Description", "DeprecationMessage", "Version"} {
		if field := value.FieldByName(name); field.IsValid() {
			header = append(header, fmt.Sprintf("%s %v", name, field.Interface()))
		}
	}

	header = append(header, fmt.Sprintf("blocks %d", value.FieldByName("Blocks").Len()))

	out := map[string]string{"": strings.Join(header, "\n")}
	dumpAttributes(value.FieldByName("Attributes"), "", out)

	return out
}

func dumpAttributes(attributes reflect.Value, prefix string, out map[string]string) {
	for _, key := range attributes.MapKeys() {
		value := attributes.MapIndex(key).Elem()
		path := prefix + key.String()

		if !value.IsValid() {
			out[path] = "nil attribute"

			continue
		}

		attribute, ok := value.Interface().(fwAttribute)
		if !ok {
			out[path] = fmt.Sprintf("not an attribute: %T", value.Interface())

			continue
		}

		out[path] = strings.Join([]string{
			"type " + attributeType(value),
			fmt.Sprintf("required %t optional %t computed %t sensitive %t write-only %t", attribute.IsRequired(),
				attribute.IsOptional(), attribute.IsComputed(), attribute.IsSensitive(), attribute.IsWriteOnly()),
			"default " + describedField(value, "Default"),
			"validators " + describedList(value.FieldByName("Validators")),
			"plan modifiers " + describedList(value.FieldByName("PlanModifiers")),
			"deprecation " + attribute.GetDeprecationMessage(),
			"plain description " + attribute.GetDescription(),
			"description " + attribute.GetMarkdownDescription(),
			"nested object " + nestedObjectExtras(value),
		}, "\n")

		if children := value.FieldByName("Attributes"); children.IsValid() {
			dumpAttributes(children, path+".", out)
		}

		if nested := value.FieldByName("NestedObject"); nested.IsValid() {
			dumpAttributes(nested.FieldByName("Attributes"), path+".", out)
		}
	}
}

func nestedObjectExtras(value reflect.Value) string {
	nested := value.FieldByName("NestedObject")
	if !nested.IsValid() {
		return "none"
	}

	custom := "none"
	if field := nested.FieldByName("CustomType"); field.IsValid() && !field.IsNil() {
		custom = fmt.Sprintf("%T", field.Interface())
	}

	return "validators " + describedList(nested.FieldByName("Validators")) +
		"; plan modifiers " + describedList(nested.FieldByName("PlanModifiers")) + "; custom type " + custom
}

func attributeType(value reflect.Value) string {
	name := value.Type().Name()

	if custom := value.FieldByName("CustomType"); custom.IsValid() && !custom.IsNil() {
		name += fmt.Sprintf(" custom %T", custom.Interface())
	}

	if elem := value.FieldByName("ElementType"); elem.IsValid() && !elem.IsNil() {
		name += fmt.Sprintf(" of %v", elem.Interface())
	}

	return name
}

func describedField(value reflect.Value, field string) string {
	f := value.FieldByName(field)
	if !f.IsValid() || f.IsNil() {
		return "none"
	}

	return fmt.Sprintf("%T %s", f.Interface(), f.Interface().(described).Description(context.Background()))
}

func describedList(list reflect.Value) string {
	if !list.IsValid() || list.Len() == 0 {
		return "none"
	}

	items := make([]string, 0, list.Len())
	for i := range list.Len() {
		item := list.Index(i).Interface()
		items = append(items, fmt.Sprintf("%T %s%s", item, item.(described).Description(context.Background()), regexpsOf(item)))
	}

	return strings.Join(items, "; ")
}

// A RegexMatches validator with a message describes itself by the message,
// so two different patterns would otherwise compare equal.
func regexpsOf(item any) string {
	value := reflect.New(reflect.TypeOf(item)).Elem()
	value.Set(reflect.ValueOf(item))

	if value.Kind() != reflect.Struct {
		return ""
	}

	var patterns []string

	for i := range value.NumField() {
		field := reflect.NewAt(value.Field(i).Type(), unsafe.Pointer(value.Field(i).UnsafeAddr())).Elem()

		switch {
		case field.Type() == reflect.TypeFor[*regexp.Regexp]():
			patterns = append(patterns, " pattern "+field.Interface().(*regexp.Regexp).String())
		case field.Kind() == reflect.Slice:
			for j := range field.Len() {
				if inner := field.Index(j); inner.Kind() == reflect.Interface && !inner.IsNil() {
					patterns = append(patterns, regexpsOf(inner.Interface()))
				}
			}
		}
	}

	return strings.Join(patterns, "")
}

func schemaDifferences(want, got map[string]string) []string {
	var out []string

	for _, path := range slices.Sorted(maps.Keys(want)) {
		if gotLine, ok := got[path]; !ok {
			out = append(out, "missing "+path)
		} else if gotLine != want[path] {
			out = append(out, fmt.Sprintf("different %s:\nwant %s\ngot  %s", path, want[path], gotLine))
		}
	}

	for _, path := range slices.Sorted(maps.Keys(got)) {
		if _, ok := want[path]; !ok {
			out = append(out, "unexpected "+path)
		}
	}

	return out
}

var notFromApplicationDefinitions = []string{
	"application_definition", "backup", "backup_class", "backup_job", "backup_plan", "package", "package_source",
	"restore_job", "scheduling_class", "tenant_gateway", "tenant_secret",
}

// The API serves these kinds read-only, so a resource could not create or
// delete an object.
var readOnlyTypeNames = []string{"tenant_module", "tenant_namespace"}

func TestEveryRegisteredKindIsGeneratedOrListed(t *testing.T) {
	t.Parallel()

	var generated, dataSourceOnly []string

	for _, kind := range generatedKinds() {
		if kind.resource == nil {
			dataSourceOnly = append(dataSourceOnly, kind.typeName)
		} else {
			generated = append(generated, kind.typeName)
		}
	}

	slices.Sort(generated)
	slices.Sort(dataSourceOnly)

	if !slices.Equal(generated, generatedTypeNames) {
		t.Errorf("generated kinds = %v, want %v", generated, generatedTypeNames)
	}

	if !slices.Equal(dataSourceOnly, dataSourceOnlyTypeNames) {
		t.Errorf("kinds without a resource = %v, want %v", dataSourceOnly, dataSourceOnlyTypeNames)
	}

	known := slices.Sorted(slices.Values(slices.Concat(generatedTypeNames, notFromApplicationDefinitions)))
	resources, dataSources := registeredSchemas(t)

	if got := slices.Sorted(maps.Keys(resources)); !slices.Equal(got, known) {
		t.Errorf("registered resources = %v, want %v", got, known)
	}

	known = slices.Sorted(slices.Values(slices.Concat(known, dataSourceOnlyTypeNames, readOnlyTypeNames)))
	if got := slices.Sorted(maps.Keys(dataSources)); !slices.Equal(got, known) {
		t.Errorf("registered data sources = %v, want %v", got, known)
	}
}

func TestGeneratedSchemasMatchRegistered(t *testing.T) {
	t.Parallel()

	resources, dataSources := registeredSchemas(t)

	for _, kind := range generatedKinds() {
		if kind.resource != nil {
			hand, ok := resources[kind.typeName]
			if !ok {
				t.Errorf("no registered resource %s", kind.typeName)

				continue
			}

			gen := kind.resource(hand.Attributes)
			for _, diff := range schemaDifferences(dumpSchema(hand), dumpSchema(gen)) {
				t.Errorf("resource %s: %s", kind.typeName, diff)
			}
		}

		handDS, ok := dataSources[kind.typeName]
		if !ok {
			t.Errorf("no registered data source %s", kind.typeName)

			continue
		}

		genDS := kind.dataSource(handDS.Attributes)
		for _, diff := range schemaDifferences(dumpSchema(handDS), dumpSchema(genDS)) {
			t.Errorf("data source %s: %s", kind.typeName, diff)
		}
	}
}

func TestGeneratedSchemasPassFrameworkValidation(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	resources, dataSources := registeredSchemas(t)

	for _, kind := range generatedKinds() {
		if kind.resource != nil {
			for _, d := range kind.resource(resources[kind.typeName].Attributes).ValidateImplementation(ctx) {
				t.Errorf("resource %s: %s: %s", kind.typeName, d.Summary(), d.Detail())
			}
		}

		for _, d := range kind.dataSource(dataSources[kind.typeName].Attributes).ValidateImplementation(ctx) {
			t.Errorf("data source %s: %s: %s", kind.typeName, d.Summary(), d.Detail())
		}
	}
}

func TestSchemaDifferencesNameTheChangedPath(t *testing.T) {
	t.Parallel()

	base := func() rschema.Schema {
		return rschema.Schema{
			MarkdownDescription: "schema",
			Attributes: map[string]rschema.Attribute{
				"a": rschema.StringAttribute{
					Optional: true, MarkdownDescription: "a",
					Validators:    []validator.String{stringvalidator.RegexMatches(regexp.MustCompile(`^a$`), "pattern")},
					PlanModifiers: []planmodifier.String{stringplanmodifier.RequiresReplace()},
				},
				"n": rschema.ListNestedAttribute{Optional: true, NestedObject: rschema.NestedAttributeObject{
					Attributes: map[string]rschema.Attribute{"c": rschema.StringAttribute{Optional: true}},
				}},
				"l": rschema.ListAttribute{
					Optional: true, ElementType: types.StringType,
					Validators: []validator.List{
						listvalidator.ValueStringsAre(stringvalidator.RegexMatches(regexp.MustCompile(`^l$`), "pattern")),
					},
				},
				"s": rschema.SingleNestedAttribute{Optional: true, Attributes: map[string]rschema.Attribute{
					"d": rschema.Int64Attribute{Optional: true, Validators: []validator.Int64{int64validator.Between(1, 5)}},
				}},
			},
		}
	}
	changeL := func(change func(*rschema.ListAttribute)) func(*rschema.Schema) {
		return func(schema *rschema.Schema) {
			l, _ := schema.Attributes["l"].(rschema.ListAttribute)
			change(&l)
			schema.Attributes["l"] = l
		}
	}
	changeD := func(change func(*rschema.Int64Attribute)) func(*rschema.Schema) {
		return func(schema *rschema.Schema) {
			s, _ := schema.Attributes["s"].(rschema.SingleNestedAttribute)
			d, _ := s.Attributes["d"].(rschema.Int64Attribute)
			change(&d)
			s.Attributes = map[string]rschema.Attribute{"d": d}
			schema.Attributes["s"] = s
		}
	}
	changeA := func(change func(*rschema.StringAttribute)) func(*rschema.Schema) {
		return func(schema *rschema.Schema) {
			a, _ := schema.Attributes["a"].(rschema.StringAttribute)
			change(&a)
			schema.Attributes["a"] = a
		}
	}
	changeN := func(change func(*rschema.ListNestedAttribute)) func(*rschema.Schema) {
		return func(schema *rschema.Schema) {
			n, _ := schema.Attributes["n"].(rschema.ListNestedAttribute)
			change(&n)
			schema.Attributes["n"] = n
		}
	}

	tests := map[string]struct {
		change func(*rschema.Schema)
		want   []string
	}{
		"identical":                {func(*rschema.Schema) {}, nil},
		"schema description":       {func(s *rschema.Schema) { s.MarkdownDescription = "other" }, []string{"different "}},
		"version":                  {func(s *rschema.Schema) { s.Version = 1 }, []string{"different "}},
		"schema plain description": {func(s *rschema.Schema) { s.Description = "other" }, []string{"different "}},
		"schema deprecation":       {func(s *rschema.Schema) { s.DeprecationMessage = "gone" }, []string{"different "}},
		"blocks": {
			func(s *rschema.Schema) { s.Blocks = map[string]rschema.Block{"b": rschema.SingleNestedBlock{}} },
			[]string{"different "},
		},
		"mode":              {changeA(func(a *rschema.StringAttribute) { a.Optional, a.Required = false, true }), []string{"different a"}},
		"sensitive":         {changeA(func(a *rschema.StringAttribute) { a.Sensitive = true }), []string{"different a"}},
		"write-only":        {changeA(func(a *rschema.StringAttribute) { a.WriteOnly = true }), []string{"different a"}},
		"description":       {changeA(func(a *rschema.StringAttribute) { a.MarkdownDescription = "b" }), []string{"different a"}},
		"plain description": {changeA(func(a *rschema.StringAttribute) { a.Description = "b" }), []string{"different a"}},
		"deprecation":       {changeA(func(a *rschema.StringAttribute) { a.DeprecationMessage = "gone" }), []string{"different a"}},
		"custom type":       {changeA(func(a *rschema.StringAttribute) { a.CustomType = jsontypes.NormalizedType{} }), []string{"different a"}},
		"plan modifiers":    {changeA(func(a *rschema.StringAttribute) { a.PlanModifiers = nil }), []string{"different a"}},
		"default": {
			changeA(func(a *rschema.StringAttribute) { a.Default = stringdefault.StaticString("x") }),
			[]string{"different a"},
		},
		"regex pattern behind the same message": {
			changeA(func(a *rschema.StringAttribute) {
				a.Validators = []validator.String{stringvalidator.RegexMatches(regexp.MustCompile(`^b$`), "pattern")}
			}),
			[]string{"different a"},
		},
		"nested attribute": {
			changeN(func(n *rschema.ListNestedAttribute) {
				n.NestedObject.Attributes = map[string]rschema.Attribute{"c": rschema.Int64Attribute{Optional: true}}
			}),
			[]string{"different n.c"},
		},
		"nested object plan modifiers": {
			changeN(func(n *rschema.ListNestedAttribute) {
				n.NestedObject.PlanModifiers = []planmodifier.Object{objectplanmodifier.UseStateForUnknown()}
			}),
			[]string{"different n"},
		},
		"nested object validators": {
			changeN(func(n *rschema.ListNestedAttribute) {
				n.NestedObject.Validators = []validator.Object{objectvalidator.IsRequired()}
			}),
			[]string{"different n"},
		},
		"nested regex pattern behind the same message": {
			changeL(func(l *rschema.ListAttribute) {
				l.Validators = []validator.List{
					listvalidator.ValueStringsAre(stringvalidator.RegexMatches(regexp.MustCompile(`^m$`), "pattern")),
				}
			}),
			[]string{"different l"},
		},
		"element type": {changeL(func(l *rschema.ListAttribute) { l.ElementType = types.Int64Type }), []string{"different l"}},
		"nested object custom type": {
			changeN(func(n *rschema.ListNestedAttribute) {
				n.NestedObject.CustomType = types.ObjectType{AttrTypes: map[string]attr.Type{"c": types.StringType}}
			}),
			[]string{"different n"},
		},
		"single nested child flag": {changeD(func(d *rschema.Int64Attribute) { d.Computed = true }), []string{"different s.d"}},
		"validator argument": {
			changeD(func(d *rschema.Int64Attribute) { d.Validators = []validator.Int64{int64validator.Between(1, 6)} }),
			[]string{"different s.d"},
		},
		"removed":       {func(s *rschema.Schema) { delete(s.Attributes, "a") }, []string{"missing a"}},
		"added":         {func(s *rschema.Schema) { s.Attributes["z"] = rschema.BoolAttribute{Optional: true} }, []string{"unexpected z"}},
		"nil attribute": {func(s *rschema.Schema) { s.Attributes["a"] = nil }, []string{"different a"}},
	}

	for name, tt := range tests {
		changed := base()
		tt.change(&changed)

		diffs := schemaDifferences(dumpSchema(base()), dumpSchema(changed))

		got := make([]string, 0, len(diffs))
		for _, diff := range diffs {
			key, _, _ := strings.Cut(diff, ":")
			got = append(got, key)
		}

		if !slices.Equal(got, tt.want) {
			t.Errorf("%s: differences = %q, want %q", name, got, tt.want)
		}
	}
}
