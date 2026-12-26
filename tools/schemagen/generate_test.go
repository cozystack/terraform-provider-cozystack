package main

import (
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
)

const fixtureSchema = `{"type":"object","properties":{
        "size":{"type":"string","default":"1Gi","description":"Volume size."},
        "secret":{"type":"string"},
        "mode":{"type":"string","enum":["a","b"]},
        "users":{"type":"object","default":{},"additionalProperties":{"type":"object","properties":{"password":{"type":"string"}}}},
        "extra":{"type":"object","properties":{"one":{"type":"string"},"two":{"type":"string"}}}
      }}`

const fixtureIdentity = "kind: Widget\ntype: widget\ndefinition: widget.yaml\n"

func writeFixture(t *testing.T, openAPISchema, overrides string) (string, string) {
	t.Helper()

	dir := t.TempDir()
	definitions := filepath.Join(dir, "definitions")
	overridesDir := filepath.Join(dir, "overrides")

	for _, sub := range []string{definitions, overridesDir} {
		err := os.Mkdir(sub, 0o750)
		if err != nil {
			t.Fatal(err)
		}
	}

	definition := "spec:\n  application:\n    kind: Widget\n    openAPISchema: |-\n      " +
		strings.ReplaceAll(openAPISchema, "\n", "\n      ") + "\n"

	files := map[string]string{
		filepath.Join(definitions, "widget.yaml"):  definition,
		filepath.Join(overridesDir, "widget.yaml"): overrides,
	}

	for path, content := range files {
		err := os.WriteFile(path, []byte(content), 0o600)
		if err != nil {
			t.Fatal(err)
		}
	}

	return definitions, overridesDir
}

var topLevelAttribute = regexp.MustCompile(`(?m)^\t\t"(\w+)": (?:rschema|dsschema)\.`)

func topLevelAttributes(body string) []string {
	matches := topLevelAttribute.FindAllStringSubmatch(body, -1)

	names := make([]string, 0, len(matches))
	for _, match := range matches {
		names = append(names, match[1])
	}

	slices.Sort(names)

	return names
}

func TestOverridesShapeTheGeneratedCode(t *testing.T) {
	t.Parallel()

	overrides := fixtureIdentity + `skip: ["extra.two"]
attributes:
  secret: {name: token, sensitive: true}
  mode: {validators: [], planModifiers: ["stringplanmodifier.UseNonNullStateForUnknown()"]}
  users.password: {sensitive: true}
resource:
  description: "A widget."
  replace: ["size"]
  extra: ["id"]
  descriptions:
    secret: "The token."
dataSource:
  description: "Read a widget."
  descriptions:
    secret: "The stored token."
`

	definitions, overridesDir := writeFixture(t, fixtureSchema, overrides)

	files, err := generate(definitions, overridesDir, "fixture")
	if err != nil {
		t.Fatal(err)
	}

	code := string(files["zz_widget_gen.go"])
	resource, dataSource, found := strings.Cut(code, "func genWidgetDataSourceSchema(legacy map[string]dsschema.Attribute) dsschema.Schema {")

	if !found || !strings.Contains(resource, "func genWidgetSchema(legacy map[string]rschema.Attribute) rschema.Schema {") {
		t.Fatalf("generated functions missing:\n%s", code)
	}

	if got, want := topLevelAttributes(resource), []string{"extra", "mode", "token", "users"}; !slices.Equal(got, want) {
		t.Errorf("resource attributes = %v, want %v", got, want)
	}

	if got, want := topLevelAttributes(dataSource), []string{"extra", "mode", "size", "token", "users"}; !slices.Equal(got, want) {
		t.Errorf("data source attributes = %v, want %v", got, want)
	}

	for _, want := range []string{
		`for _, name := range []string{"id", "size"} {`,
		"Sensitive:           true,\n\t\t\tMarkdownDescription: \"The token.\"",
		"PlanModifiers:       []planmodifier.String{stringplanmodifier.UseNonNullStateForUnknown()}",
		`"one": rschema.StringAttribute{`,
		`return rschema.Schema{MarkdownDescription: "A widget.", Attributes: attributes}`,
	} {
		if !strings.Contains(resource, want) {
			t.Errorf("resource lacks %q:\n%s", want, resource)
		}
	}

	for _, want := range []string{
		"MarkdownDescription: \"The stored token.\"",
		`return dsschema.Schema{MarkdownDescription: "Read a widget.", Attributes: attributes}`,
	} {
		if !strings.Contains(dataSource, want) {
			t.Errorf("data source lacks %q:\n%s", want, dataSource)
		}
	}

	for _, unwanted := range []string{`"two"`, "OneOf", `"secret"`, "range []string{}"} {
		if strings.Contains(code, unwanted) {
			t.Errorf("generated code holds %q:\n%s", unwanted, code)
		}
	}

	if got := strings.Count(code, "Sensitive:"); got != 4 {
		t.Errorf("Sensitive appears %d times, want token and password in the resource and the data source:\n%s", got, code)
	}

	if !strings.Contains(string(files["zz_schemagen_gen.go"]),
		`{typeName: "widget", resource: genWidgetSchema, dataSource: genWidgetDataSourceSchema}`) {
		t.Errorf("index lacks the widget kind:\n%s", files["zz_schemagen_gen.go"])
	}
}

func TestOverridesRejectWhatTheDefinitionLacks(t *testing.T) {
	t.Parallel()

	tests := map[string]struct{ body, message string }{
		"unknown skip path":        {"skip: [\"nope\"]\n", "nope: not in the definition"},
		"unknown attribute path":   {"attributes:\n  nope: {sensitive: true}\n", "nope: not in the definition"},
		"unknown replace key":      {"resource:\n  replace: [\"nope\"]\n", "nope: not in the definition"},
		"unknown description path": {"dataSource:\n  descriptions:\n    nope: \"x\"\n", "nope: not in the definition"},
		"nested replace key":       {"resource:\n  replace: [\"extra.one\"]\n", "extra.one: replace takes top-level keys only"},
		"overridden but skipped":   {"skip: [\"extra\"]\nattributes:\n  extra.one: {sensitive: true}\n", "extra.one: overridden but skipped"},
		"skipped path overridden":  {"skip: [\"extra\"]\nattributes:\n  extra: {sensitive: true}\n", "extra: overridden but skipped"},
		"expression that is not Go": {
			"attributes:\n  mode: {validators: [\"stringvalidator.OneOf(\"]}\n", "format code generated by schemagen from widget.yaml",
		},
		"unknown field":                          {"resource:\n  bogus: {}\n", `unknown field "bogus"`},
		"extra named like a generated attribute": {"resource:\n  extra: [\"mode\"]\n", "resource extra mode: collides with a generated attribute"},
		"description of a replaced attribute": {
			"resource:\n  replace: [\"extra\"]\n  descriptions:\n    extra.one: \"x\"\n", "resource description extra.one: the attribute is replaced",
		},
		"validators of a replaced resource attribute": {
			"attributes:\n  size: {validators: []}\nresource:\n  replace: [\"size\"]\n",
			"size: validators, plan modifiers, key, keepWhole, followConfig or planDefault of an attribute the resource replaces",
		},
		"plan modifiers below a replaced resource attribute": {
			"attributes:\n  extra.one: {planModifiers: []}\nresource:\n  replace: [\"extra\"]\n",
			"extra.one: validators, plan modifiers, key, keepWhole, followConfig or planDefault of an attribute the resource replaces",
		},
		"unknown data source replace key":   {"dataSource:\n  replace: [\"nope\"]\n", "nope: not in the definition"},
		"nested data source replace key":    {"dataSource:\n  replace: [\"extra.one\"]\n", "extra.one: replace takes top-level keys only"},
		"unknown resource description path": {"resource:\n  descriptions:\n    nope: \"x\"\n", "nope: not in the definition"},
		"data source description of a skipped path": {
			"skip: [\"extra\"]\ndataSource:\n  descriptions:\n    extra.one: \"x\"\n", "extra.one: overridden but skipped",
		},
		"data source extra named like a generated attribute": {
			"dataSource:\n  extra: [\"mode\"]\n", "dataSource extra mode: collides with a generated attribute",
		},
		"description of an attribute the data source replaces": {
			"dataSource:\n  replace: [\"extra\"]\n  descriptions:\n    extra.one: \"x\"\n", "dataSource description extra.one: the attribute is replaced",
		},
		"extra repeating a replaced attribute": {
			"resource:\n  replace: [\"extra\"]\n  extra: [\"extra\"]\n", "resource extra extra: repeats a replaced attribute",
		},
		"skip below a skipped path": {"skip: [\"extra\", \"extra.one\"]\n", "extra.one: below the skipped path extra"},
		"skip below a key replaced in both schemas": {
			"skip: [\"extra.one\"]\nresource:\n  replace: [\"extra\"]\ndataSource:\n  replace: [\"extra\"]\n",
			"extra.one: skipped but replaced in both schemas",
		},
		"attribute replaced in both schemas": {
			"attributes:\n  size: {sensitive: true}\nresource:\n  replace: [\"size\"]\ndataSource:\n  replace: [\"size\"]\n",
			"size: overridden but replaced in both schemas",
		},
	}

	for name, tt := range tests {
		definitions, overridesDir := writeFixture(t, fixtureSchema, fixtureIdentity+tt.body)

		_, err := generate(definitions, overridesDir, "fixture")
		if err == nil || !strings.Contains(err.Error(), tt.message) {
			t.Errorf("%s: error = %v, want one containing %q", name, err, tt.message)
		}
	}
}

func TestRequiredOverridesTheDefinition(t *testing.T) {
	t.Parallel()

	schema := `{"type":"object","properties":{
		"ranges":{"type":"array","default":[],"items":{"type":"string"}},
		"vendor":{"type":"string"},
		"block":{"type":"object","default":{},"properties":{"a":{"type":"string"}}}
	}}`

	definitions, overridesDir := writeFixture(t, schema, fixtureIdentity+
		"keepStored: true\nattributes:\n  vendor: {required: true}\n  ranges: {required: true, validators: []}\n")

	files, err := generate(definitions, overridesDir, "fixture")
	if err != nil {
		t.Fatal(err)
	}

	code := strings.Join(strings.Fields(string(files["zz_widget_gen.go"])), " ")
	for _, want := range []string{
		`"vendor": rschema.StringAttribute{ Required: true, MarkdownDescription:`,
		`"vendor": dsschema.StringAttribute{ Computed: true, MarkdownDescription:`,
		`"ranges": rschema.ListAttribute{ Required: true, ElementType: types.StringType, MarkdownDescription:`,
	} {
		if !strings.Contains(code, want) {
			t.Errorf("the generated code lacks %q:\n%s", want, code)
		}
	}

	definitions, overridesDir = writeFixture(t, schema, fixtureIdentity+"attributes:\n  block.a: {required: true}\n")

	_, err = generate(definitions, overridesDir, "fixture")
	if err == nil || !strings.Contains(err.Error(), "block.a: required takes top-level keys only") {
		t.Errorf("error = %v, want one about block.a", err)
	}
}

func TestOverridesRequireTheirIdentity(t *testing.T) {
	t.Parallel()

	tests := map[string]struct{ body, message string }{
		"missing kind":       {"type: widget\ndefinition: widget.yaml\n", "kind, type and definition are required"},
		"missing type":       {"kind: Widget\ndefinition: widget.yaml\n", "kind, type and definition are required"},
		"missing definition": {"kind: Widget\ntype: widget\n", "kind, type and definition are required"},
		"wrong kind":         {"kind: Gadget\ntype: widget\ndefinition: widget.yaml\n", "is Kind Widget, not Gadget"},
		"missing file":       {"kind: Widget\ntype: widget\ndefinition: nope.yaml\n", "nope.yaml: no such file"},
	}

	for name, tt := range tests {
		definitions, overridesDir := writeFixture(t, fixtureSchema, tt.body)

		_, err := generate(definitions, overridesDir, "fixture")
		if err == nil || !strings.Contains(err.Error(), tt.message) {
			t.Errorf("%s: error = %v, want one containing %q", name, err, tt.message)
		}
	}
}

func TestNameConstraintsReachTheNameAttribute(t *testing.T) {
	t.Parallel()

	const (
		limited   = `"x-cozystack-name":{"type":"string","description":"Short.","maxLength":3},`
		patterned = `"x-cozystack-name":{"type":"string","maxLength":3,"pattern":"^a"},`
		limit     = "attributes[\"name\"] = limitName(attributes[\"name\"], 3)"
		acked     = "ignoreNameConstraints: true\n"
	)

	tests := map[string]struct {
		constraint, body, message string
		limits                    int
	}{
		"a length limit":              {limited, "", "", 1},
		"a length limit, ignored":     {limited, acked, "", 0},
		"another constraint":          {patterned, "", "x-cozystack-name declares something other than a maxLength", 0},
		"another constraint, ignored": {patterned, acked, "", 0},
		"no constraint at all":        {`"x-cozystack-name":{"type":"string"},`, "", "x-cozystack-name declares something other than a maxLength", 0},
		"nothing declared":            {"", "", "", 0},
		"nothing to ignore":           {"", acked, "ignoreNameConstraints is set but the definition declares no x-cozystack-name", 0},
	}

	for name, tt := range tests {
		schema := `{"type":"object",` + tt.constraint + `"properties":{"a":{"type":"string"}}}`
		definitions, overridesDir := writeFixture(t, schema, fixtureIdentity+tt.body+"resource:\n  extra: [\"name\"]\n")

		files, err := generate(definitions, overridesDir, "fixture")

		switch {
		case tt.message == "" && err != nil:
			t.Errorf("%s: unexpected error %v", name, err)
		case tt.message != "" && (err == nil || !strings.Contains(err.Error(), tt.message)):
			t.Errorf("%s: error = %v, want one containing %q", name, err, tt.message)
		}

		if got := strings.Count(string(files["zz_widget_gen.go"]), limit); got != tt.limits {
			t.Errorf("%s: %d name limits generated, want %d", name, got, tt.limits)
		}
	}
}

func TestCrossFieldRulesNeedAnOverride(t *testing.T) {
	t.Parallel()

	schema := `{"type":"object","properties":{
        "backup":{"type":"object","x-kubernetes-validations":[{"rule":"has(self.a)"}],"properties":{"a":{"type":"string"}}}
      }}`

	tests := map[string]struct{ body, message string }{
		"generated": {"", "backup: carries a CEL rule no attribute validator checks: has(self.a)"},
		"checked":   {"attributes:\n  backup: {checkedRules: [\"has(self.a)\"]}\n", ""},
		"checked another rule": {
			"attributes:\n  backup: {checkedRules: [\"has(self.b)\"]}\n", "backup: checkedRules names a rule the definition lacks: has(self.b)",
		},
		"skipped":  {"skip: [\"backup\"]\n", ""},
		"replaced": {"resource:\n  replace: [\"backup\"]\n", ""},
		"replaced by the data source only": {
			"dataSource:\n  replace: [\"backup\"]\n", "backup: carries a CEL rule no attribute validator checks: has(self.a)",
		},
	}

	for name, tt := range tests {
		definitions, overridesDir := writeFixture(t, schema, fixtureIdentity+tt.body)

		_, err := generate(definitions, overridesDir, "fixture")

		switch {
		case tt.message == "" && err != nil:
			t.Errorf("%s: unexpected error %v", name, err)
		case tt.message != "" && (err == nil || !strings.Contains(err.Error(), tt.message)):
			t.Errorf("%s: error = %v, want one containing %q", name, err, tt.message)
		}
	}
}

func TestGenerateReportsBrokenInputs(t *testing.T) {
	t.Parallel()

	tests := map[string]struct {
		definition, message string
	}{
		"definition that is not YAML": {"spec: [", "widget.yaml: error converting YAML to JSON"},
		"schema that is not JSON": {
			"spec:\n  application:\n    kind: Widget\n    openAPISchema: \"{\"\n", "decode openAPISchema of ",
		},
		"schema with no mapping": {
			"spec:\n  application:\n    kind: Widget\n    openAPISchema: '{\"type\":\"object\",\"properties\":{\"a\":{\"type\":\"integer\",\"pattern\":\"^1$\"}}}'\n",
			"widget.yaml: a: pattern on a int64 attribute has no mapping",
		},
	}

	for name, tt := range tests {
		definitions, overridesDir := writeFixture(t, fixtureSchema, fixtureIdentity)

		err := os.WriteFile(filepath.Join(definitions, "widget.yaml"), []byte(tt.definition), 0o600)
		if err != nil {
			t.Fatal(err)
		}

		_, err = generate(definitions, overridesDir, "fixture")
		if err == nil || !strings.Contains(err.Error(), tt.message) {
			t.Errorf("%s: error = %v, want one containing %q", name, err, tt.message)
		}
	}
}

func TestGenerateReportsADefinitionWithoutAnOverride(t *testing.T) {
	t.Parallel()

	definitions, overridesDir := writeFixture(t, fixtureSchema, fixtureIdentity)

	err := os.WriteFile(filepath.Join(definitions, "gadget.yaml"), []byte(definitionFile("Gadget", fixtureSchema)), 0o600)
	if err != nil {
		t.Fatal(err)
	}

	_, err = generate(definitions, overridesDir, "fixture")
	if want := filepath.Join(definitions, "gadget.yaml") + ": no override file names this definition"; err == nil || err.Error() != want {
		t.Errorf("error = %v, want %q", err, want)
	}
}

func TestGenerateReportsUnreadableOverrides(t *testing.T) {
	t.Parallel()

	definitions, overridesDir := writeFixture(t, fixtureSchema, fixtureIdentity)

	err := os.Mkdir(filepath.Join(overridesDir, "broken.yaml"), 0o750)
	if err != nil {
		t.Fatal(err)
	}

	_, err = generate(definitions, overridesDir, "fixture")
	if err == nil || !strings.Contains(err.Error(), "read "+filepath.Join(overridesDir, "broken.yaml")) {
		t.Errorf("error = %v, want the unreadable override file named", err)
	}

	_, err = generate(definitions, filepath.Join(t.TempDir(), "["), "fixture")
	if err == nil || !strings.Contains(err.Error(), "list override files") {
		t.Errorf("error = %v, want the bad override directory pattern reported", err)
	}
}

func TestApplyReplacesOnlyTheListsAnOverrideSets(t *testing.T) {
	t.Parallel()

	attrs := mustBuild(t, `{"type":"object","properties":{
		"kept":{"type":"string","enum":["a"],"x-kubernetes-validations":[{"rule":"self == oldSelf"}]},
		"cleared":{"type":"string","enum":["a"],"x-kubernetes-validations":[{"rule":"self == oldSelf"}]}
	}}`)

	overrides := &kindOverrides{Type: "widget", Attributes: map[string]attributeOverride{
		"kept":    {Sensitive: true},
		"cleared": {Validators: []string{}, PlanModifiers: []string{}},
	}}

	attrs, err := overrides.apply(attrs)
	if err != nil {
		t.Fatal(err)
	}

	index := indexAttributes(attrs)

	if got := index["kept"]; !slices.Equal(got.Validators, []string{`stringvalidator.OneOf("a")`}) ||
		!slices.Equal(got.PlanModifiers, []string{"stringplanmodifier.RequiresReplaceIfConfigured()"}) || !got.Sensitive {
		t.Errorf("kept = %+v, want the generated validators and plan modifier, sensitive", got)
	}

	if got := index["cleared"]; len(got.Validators) != 0 || len(got.PlanModifiers) != 0 {
		t.Errorf("cleared = %+v, want no validators and no plan modifiers", got)
	}
}

func TestSensitiveJSONTakesItsOwnType(t *testing.T) {
	t.Parallel()

	definitions, overridesDir := writeFixture(t,
		`{"type":"object","properties":{"free":{"type":"object","x-kubernetes-preserve-unknown-fields":true}}}`,
		fixtureIdentity+"attributes:\n  free: {sensitive: true}\n")

	files, err := generate(definitions, overridesDir, "fixture")
	if err != nil {
		t.Fatal(err)
	}

	code := string(files["zz_widget_gen.go"])
	if got := strings.Count(code, "sensitiveJSONType{}"); got != 2 || strings.Contains(code, "jsontypes") {
		t.Errorf("sensitiveJSONType{} appears %d times, want once in each schema and no jsontypes:\n%s", got, code)
	}
}

func TestGeneratedCodeImportsWhatItUses(t *testing.T) {
	t.Parallel()

	schema := `{"type":"object","properties":{
        "name":{"type":"string","pattern":"^n$"},
        "fixed":{"type":"string","x-kubernetes-validations":[{"rule":"self == oldSelf"}]},
        "tags":{"type":"array","items":{"type":"string"}},
        "free":{"type":"object","x-kubernetes-preserve-unknown-fields":true},
        "count":{"type":"integer","minimum":1,"x-kubernetes-validations":[{"rule":"self == oldSelf"}]},
        "ratio":{"type":"number","maximum":2,"x-kubernetes-validations":[{"rule":"self == oldSelf"}]},
        "on":{"type":"boolean","x-kubernetes-validations":[{"rule":"self == oldSelf"}]},
        "labels":{"type":"object","additionalProperties":{"type":"string","pattern":"^v$"},"x-kubernetes-validations":[{"rule":"self == oldSelf"}]},
        "hosts":{"type":"array","minItems":1,"items":{"type":"string"},"x-kubernetes-validations":[{"rule":"self == oldSelf"}]},
        "block":{"type":"object","properties":{"x":{"type":"string"}},"x-kubernetes-validations":[{"rule":"self == oldSelf"}]}
      }}`

	definitions, overridesDir := writeFixture(t, schema,
		fixtureIdentity+"attributes:\n  block: {validators: [\"objectvalidator.IsRequired()\"]}\n")

	files, err := generate(definitions, overridesDir, "fixture")
	if err != nil {
		t.Fatal(err)
	}

	parsed, err := parser.ParseFile(token.NewFileSet(), "zz_widget_gen.go", files["zz_widget_gen.go"], parser.ImportsOnly)
	if err != nil {
		t.Fatal(err)
	}

	got := make([]string, 0, len(parsed.Imports))
	for _, imp := range parsed.Imports {
		got = append(got, strings.Trim(imp.Path.Value, `"`))
	}

	slices.Sort(got)

	want := []string{
		"github.com/hashicorp/terraform-plugin-framework-jsontypes/jsontypes",
		"github.com/hashicorp/terraform-plugin-framework-validators/float64validator",
		"github.com/hashicorp/terraform-plugin-framework-validators/int64validator",
		"github.com/hashicorp/terraform-plugin-framework-validators/listvalidator",
		"github.com/hashicorp/terraform-plugin-framework-validators/mapvalidator",
		"github.com/hashicorp/terraform-plugin-framework-validators/objectvalidator",
		"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator",
		"github.com/hashicorp/terraform-plugin-framework/datasource/schema",
		"github.com/hashicorp/terraform-plugin-framework/resource/schema",
		"github.com/hashicorp/terraform-plugin-framework/resource/schema/boolplanmodifier",
		"github.com/hashicorp/terraform-plugin-framework/resource/schema/float64planmodifier",
		"github.com/hashicorp/terraform-plugin-framework/resource/schema/int64planmodifier",
		"github.com/hashicorp/terraform-plugin-framework/resource/schema/listplanmodifier",
		"github.com/hashicorp/terraform-plugin-framework/resource/schema/mapplanmodifier",
		"github.com/hashicorp/terraform-plugin-framework/resource/schema/objectplanmodifier",
		"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier",
		"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier",
		"github.com/hashicorp/terraform-plugin-framework/schema/validator",
		"github.com/hashicorp/terraform-plugin-framework/types",
		"regexp",
	}

	if !slices.Equal(got, want) {
		t.Errorf("imports = %v, want %v", got, want)
	}
}

func TestWriteFiles(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()

	for _, name := range []string{"zz_stale_gen.go", "zz_a_gen.go", "kept.go", "zz_kept.go"} {
		err := os.WriteFile(filepath.Join(dir, name), []byte("package old\n"), 0o600)
		if err != nil {
			t.Fatal(err)
		}
	}

	err := writeFiles(dir, map[string][]byte{"zz_a_gen.go": []byte("package a\n"), "zz_b_gen.go": []byte("package b\n")})
	if err != nil {
		t.Fatal(err)
	}

	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}

	names := make([]string, 0, len(entries))
	for _, entry := range entries {
		names = append(names, entry.Name())
	}

	if want := []string{"kept.go", "zz_a_gen.go", "zz_b_gen.go", "zz_kept.go"}; !slices.Equal(names, want) {
		t.Errorf("files = %v, want %v", names, want)
	}

	for name, want := range map[string]string{"zz_a_gen.go": "package a\n", "zz_b_gen.go": "package b\n"} {
		data, err := os.ReadFile(filepath.Join(dir, name))
		if err != nil || string(data) != want {
			t.Errorf("%s = %q, %v", name, data, err)
		}
	}

	err = writeFiles(filepath.Join(dir, "missing"), map[string][]byte{"zz_a_gen.go": nil})
	if err == nil || !strings.Contains(err.Error(), "write zz_a_gen.go") {
		t.Errorf("error = %v, want the failed write reported", err)
	}
}

func TestOverridesKeepRequiredInConfig(t *testing.T) {
	t.Parallel()

	schema := `{"type":"object","properties":{
        "tls":{"type":"object","default":{},"required":["key"],"properties":{"key":{"type":"string"}}}
      }}`

	tests := map[string]struct{ body, message string }{
		"kept":      {"attributes:\n  tls.key: {validators: [\"requiredInConfig()\", \"stringvalidator.LengthAtLeast(1)\"]}\n", ""},
		"replaced":  {"attributes:\n  tls.key: {validators: [\"stringvalidator.LengthAtLeast(1)\"]}\n", "tls.key: the validators drop requiredInConfig()"},
		"cleared":   {"attributes:\n  tls.key: {validators: []}\n", "tls.key: the validators drop requiredInConfig()"},
		"untouched": {"attributes:\n  tls.key: {sensitive: true}\n", ""},
	}

	for name, tt := range tests {
		definitions, overridesDir := writeFixture(t, schema, fixtureIdentity+tt.body)

		_, err := generate(definitions, overridesDir, "fixture")

		switch {
		case tt.message == "" && err != nil:
			t.Errorf("%s: unexpected error %v", name, err)
		case tt.message != "" && (err == nil || !strings.Contains(err.Error(), tt.message)):
			t.Errorf("%s: error = %v, want one containing %q", name, err, tt.message)
		}
	}
}

func TestDataSourceDescriptionsSayWhereAValueIsRead(t *testing.T) {
	t.Parallel()

	definitions, overridesDir := writeFixture(t, `{"type":"object","properties":{"size":{"type":"string","description":"Volume size."}}}`, fixtureIdentity)

	files, err := generate(definitions, overridesDir, "fixture")
	if err != nil {
		t.Fatal(err)
	}

	code := string(files["zz_widget_gen.go"])
	for _, want := range []string{
		`"size": rschema\.StringAttribute\{[^}]*MarkdownDescription: "Volume size\. Written to ` + "`size`" + `\."`,
		`"size": dsschema\.StringAttribute\{[^}]*MarkdownDescription: "Volume size\. Read from ` + "`size`" + `\."`,
	} {
		if !regexp.MustCompile(want).MatchString(code) {
			t.Errorf("generated code lacks %s", want)
		}
	}
}

func TestRequiredInConfigIsDescribed(t *testing.T) {
	t.Parallel()

	schema := `{"type":"object","properties":{"tls":{"type":"object","default":{},"required":["key"],"properties":{` +
		`"key":{"type":"string","description":"Key name."},"cert":{"type":"string","description":"Cert name."}}}}}`

	for name, tt := range map[string]struct {
		overrides string
		want      []string
	}{
		"generated description": {overrides: fixtureIdentity, want: []string{
			"MarkdownDescription: \"Key name. Written to `tls.key`. Required when the enclosing object is configured.\",",
			"MarkdownDescription: \"Cert name. Written to `tls.cert`.\",",
			"MarkdownDescription: \"Key name. Read from `tls.key`.\",",
		}},
		"overlay": {overrides: fixtureIdentity + "resource:\n  descriptions:\n    tls.key: \"The key.\"\n", want: []string{
			"MarkdownDescription: \"The key. Required when the enclosing object is configured.\",",
		}},
	} {
		definitions, overridesDir := writeFixture(t, schema, tt.overrides)

		files, err := generate(definitions, overridesDir, "fixture")
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}

		code := string(files["zz_widget_gen.go"])
		for _, want := range tt.want {
			if !strings.Contains(code, want) {
				t.Errorf("%s: generated code lacks %s", name, want)
			}
		}
	}
}
