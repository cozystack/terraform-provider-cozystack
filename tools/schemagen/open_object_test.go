package main

import (
	"strings"
	"testing"
)

const openObjectSchema = `{"type":"object","properties":{
	"cloud":{"type":"object","default":{"proxied":false,"token":""},"x-kubernetes-preserve-unknown-fields":true},
	"closed":{"type":"object","default":{},"properties":{"a":{"type":"string"}}},
	"bare":{"type":"object","x-kubernetes-preserve-unknown-fields":true},
	"counted":{"type":"object","default":{"n":1},"x-kubernetes-preserve-unknown-fields":true},
	"vendor":{"type":"string"}
}}`

func TestFieldsFromDefaultTypeAnOpenObject(t *testing.T) {
	t.Parallel()

	definitions, overridesDir := writeFixture(t, openObjectSchema, fixtureIdentity+`keepStored: true
attributes:
  cloud: {fieldsFromDefault: ["proxied", "token"]}
  cloud.token: {sensitive: true}
`)

	files, err := generate(definitions, overridesDir, "fixture")
	if err != nil {
		t.Fatal(err)
	}

	resource, dataSource, _ := strings.Cut(string(files["zz_widget_gen.go"]), "func genWidgetDataSourceSchema")

	for _, want := range []string{
		"\"cloud\": rschema.SingleNestedAttribute{",
		"\"proxied\": rschema.BoolAttribute{\n\t\t\t\t\tOptional: true,\n\t\t\t\t\tComputed: true,",
		"\"token\": rschema.StringAttribute{\n\t\t\t\t\tOptional: true,\n\t\t\t\t\tComputed: true,\n\t\t\t\t\tSensitive: true,",
		"PlanModifiers: []planmodifier.String{clearWhenLeftOut()}",
	} {
		if !strings.Contains(squeezed(resource), squeezed(want)) {
			t.Errorf("the resource lacks %q:\n%s", want, resource)
		}
	}

	if !strings.Contains(squeezed(dataSource), squeezed("\"token\": dsschema.StringAttribute{\nComputed: true,\nSensitive: true,")) {
		t.Errorf("the data source token is not sensitive:\n%s", dataSource)
	}
}

func squeezed(code string) string { return strings.Join(strings.Fields(code), " ") }

func TestFieldsFromDefaultFollowTheDefinition(t *testing.T) {
	t.Parallel()

	tests := map[string]struct{ override, message string }{
		"the default has another key":    {`cloud: {fieldsFromDefault: ["token"]}`, "cloud: the default has the keys proxied, token, fieldsFromDefault lists token"},
		"the default lost a key":         {`cloud: {fieldsFromDefault: ["proxied", "token", "zone"]}`, "fieldsFromDefault lists proxied, token, zone"},
		"the object declares properties": {`closed: {fieldsFromDefault: ["a"]}`, "closed: fieldsFromDefault needs an object that accepts unknown fields"},
		"the object has no default":      {`bare: {fieldsFromDefault: ["a"]}`, "bare: fieldsFromDefault needs a default that is an object"},
		"a value has no attribute type":  {`counted: {fieldsFromDefault: ["n"]}`, "counted.n: fieldsFromDefault cannot take a type from 1"},
		"the attribute is not an object": {`vendor: {fieldsFromDefault: ["a"]}`, "vendor: fieldsFromDefault needs an object that accepts unknown fields"},
		"the attribute is not top level": {`closed.a: {fieldsFromDefault: ["a"]}`, "closed.a: fieldsFromDefault takes top-level keys only"},
	}

	for name, tt := range tests {
		definitions, overridesDir := writeFixture(t, openObjectSchema, fixtureIdentity+"attributes:\n  "+tt.override+"\n")

		_, err := generate(definitions, overridesDir, "fixture")
		if err == nil || !strings.Contains(err.Error(), tt.message) {
			t.Errorf("%s: error = %v, want one containing %q", name, err, tt.message)
		}
	}
}

func TestJSONOverridesAnObjectWithoutProperties(t *testing.T) {
	t.Parallel()

	schema := `{"type":"object","properties":{
		"outer":{"type":"object","default":{},"properties":{"labels":{"type":"object","default":{"a":"b"}},"mode":{"type":"string"}}}
	}}`

	generated := func(attributes string) (string, error) {
		definitions, overridesDir := writeFixture(t, schema, fixtureIdentity+"attributes:\n"+attributes)
		files, err := generate(definitions, overridesDir, "fixture")

		return squeezed(string(files["zz_widget_gen.go"])), err
	}

	code, err := generated("  outer.labels: {json: true, sensitive: true}\n")
	if err != nil {
		t.Fatal(err)
	}

	if want := `"labels": rschema.StringAttribute{ Optional: true, Computed: true, Sensitive: true, CustomType: sensitiveJSONType{},`; !strings.Contains(code, want) {
		t.Errorf("the generated code lacks %q:\n%s", want, code)
	}

	for path, message := range map[string]string{
		"outer":      "outer: json needs an object without declared properties",
		"outer.mode": "outer.mode: json needs an object without declared properties",
		"outer.nope": "outer.nope: not in the definition",
	} {
		_, err := generated("  " + path + ": {json: true}\n")
		if err == nil || !strings.Contains(err.Error(), message) {
			t.Errorf("%s: error = %v, want one containing %q", path, err, message)
		}
	}
}

func TestUndeclaredAddsAnAttribute(t *testing.T) {
	t.Parallel()

	schema := `{"type":"object","properties":{
		"outer":{"type":"object","default":{},"properties":{"mode":{"type":"string"}}},
		"open":{"type":"object","default":{"a":"b"}},
		"filled":{"type":"object","default":{"a":"b"},"x-kubernetes-preserve-unknown-fields":true},
		"pools":{"type":"object","default":{},"additionalProperties":{"type":"object","properties":{"size":{"type":"string"}}}},
		"disks":{"type":"array","items":{"type":"object","properties":{"name":{"type":"string"}}}}
	}}`

	generated := func(attributes string) (string, error) {
		definitions, overridesDir := writeFixture(t, schema, fixtureIdentity+"attributes:\n"+attributes)
		files, err := generate(definitions, overridesDir, "fixture")

		return squeezed(string(files["zz_widget_gen.go"])), err
	}

	code, err := generated("  pools.verbose: {undeclared: boolean}\n  disks.bus: {undeclared: string}\n  open: {json: true}\n  outer.scrapeConfig: {undeclared: string, sensitive: true}\n  extraKey: {undeclared: string}\n  filled: {fieldsFromDefault: [\"a\"]}\n  filled.more: {undeclared: string}\n")
	if err != nil {
		t.Fatal(err)
	}

	for _, want := range []string{
		`"scrape_config": rschema.StringAttribute{ Optional: true, Computed: true, Sensitive: true,`,
		`"scrape_config": dsschema.StringAttribute{ Computed: true, Sensitive: true,`,
		`"verbose": rschema.BoolAttribute{ Optional: true, Computed: true,`,
		`"bus": rschema.StringAttribute{ Optional: true, Computed: true,`,
		`"more": rschema.StringAttribute{ Optional: true, Computed: true,`,
		`"extra_key": rschema.StringAttribute{ Optional: true, Computed: true,`,
	} {
		if !strings.Contains(code, want) {
			t.Errorf("the generated code lacks %q:\n%s", want, code)
		}
	}

	for path, message := range map[string]string{
		"outer.mode": "outer.mode: undeclared, but the definition declares it",
		"nope.key":   "nope.key: undeclared needs a declared parent",
		"open.key":   "open.key: undeclared needs a parent with declared properties",
		"pools.size": "pools.size: undeclared, but the definition declares it",
	} {
		_, err := generated("  open: {json: true}\n  " + path + ": {undeclared: string}\n")
		if err == nil || !strings.Contains(err.Error(), message) {
			t.Errorf("%s: error = %v, want one containing %q", path, err, message)
		}
	}

	_, err = generated("  extraKey: {undeclared: integer}\n")
	if want := "extraKey: undeclared takes string, boolean, strings or object, not integer"; err == nil || !strings.Contains(err.Error(), want) {
		t.Errorf("error = %v, want one containing %q", err, want)
	}
}

func TestUndeclaredObjectFollowsTheConfiguration(t *testing.T) {
	t.Parallel()

	schema := `{"type":"object","properties":{"declared":{"type":"object","default":{},"properties":{"mode":{"type":"string"}}}}}`
	generated := func(attributes string) (string, error) {
		definitions, overridesDir := writeFixture(t, schema, fixtureIdentity+"keepStored: true\nattributes:\n"+attributes)
		files, err := generate(definitions, overridesDir, "fixture")

		return squeezed(string(files["zz_widget_gen.go"])), err
	}

	code, err := generated("  extra: {undeclared: object}\n  extra.mode: {undeclared: string}\n  extra.hosts: {undeclared: strings}\n  extra.deep: {undeclared: object}\n" +
		"  extra.deep.flag: {undeclared: boolean}\n  extraKey: {undeclared: string}\n  names: {undeclared: strings}\n")
	if err != nil {
		t.Fatal(err)
	}

	for _, want := range []string{
		`"extra": rschema.SingleNestedAttribute{ Optional: true, Attributes:`,
		`"hosts": rschema.ListAttribute{ Optional: true, ElementType: types.StringType, MarkdownDescription:`,
		`"mode": rschema.StringAttribute{ Optional: true, MarkdownDescription:`,
		`"flag": rschema.BoolAttribute{ Optional: true, MarkdownDescription:`,
		`"extra_key": rschema.StringAttribute{ Optional: true, Computed: true,`,
		`"names": rschema.ListAttribute{ Optional: true, Computed: true, ElementType: types.StringType, PlanModifiers: []planmodifier.List{clearWhenLeftOut()},`,
	} {
		if !strings.Contains(code, want) {
			t.Errorf("no %s in the generated code:\n%s", want, code)
		}
	}

	for attributes, message := range map[string]string{
		"  declared: {undeclared: object}\n": "declared: undeclared, but the definition declares it",
		"  extra: {undeclared: object}\n":    "extra: an undeclared object without undeclared fields",
		"  declared.extra: {undeclared: object}\n  declared.extra.mode: {undeclared: string}\n": "declared.extra: an undeclared object has to be at the top of the spec or in another one",
	} {
		_, err := generated(attributes)
		if err == nil || !strings.Contains(err.Error(), message) {
			t.Errorf("%s: error = %v, want one containing %q", attributes, err, message)
		}
	}
}

// A server that declares the object already fills it in, so the attributes have
// to be the ones that the definition will give.
func TestUndeclaredObjectWithAServerDefaultEqualsTheDeclaredOne(t *testing.T) {
	t.Parallel()

	const rest = `"other":{"type":"string"}`

	generated := func(properties, attributes string) (string, error) {
		definitions, overridesDir := writeFixture(t, `{"type":"object","properties":{`+properties+`}}`,
			fixtureIdentity+"keepStored: true\nattributes:\n"+attributes+"  other: {sensitive: true}\n")
		files, err := generate(definitions, overridesDir, "fixture")

		return string(files["zz_widget_gen.go"]), err
	}

	declared, err := generated(`"extra":{"type":"object","default":{},"properties":{"flag":{"type":"boolean","default":false},"mode":{"type":"string"}}},`+rest, "")
	if err != nil {
		t.Fatal(err)
	}

	undeclared, err := generated(rest,
		"  extra: {undeclared: object, serverDefault: {}}\n  extra.flag: {undeclared: boolean, serverDefault: false}\n  extra.mode: {undeclared: string}\n")
	if err != nil {
		t.Fatal(err)
	}

	if undeclared != declared {
		t.Errorf("undeclared:\n%s\ndeclared:\n%s", undeclared, declared)
	}

	_, err = generated(rest, "  extra: {serverDefault: {}}\n")
	if want := "extra: serverDefault needs undeclared"; err == nil || !strings.Contains(err.Error(), want) {
		t.Errorf("error = %v, want one containing %q", err, want)
	}
}
