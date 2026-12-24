package provider

import (
	"encoding/json"
	"flag"
	"maps"
	"os"
	"reflect"
	"slices"
	"strings"
	"testing"
)

var updateBaseline = flag.Bool("update-baseline", false, "rewrite testdata/schema-baseline.json from the registered schemas")

const baselinePath = "testdata/schema-baseline.json"

type baselineAttribute struct {
	Type      string `json:"type"`
	Mode      string `json:"mode"`
	Sensitive bool   `json:"sensitive,omitempty"`
	WriteOnly bool   `json:"writeOnly,omitempty"`
}

func schemaShapes(t *testing.T) map[string]map[string]baselineAttribute {
	t.Helper()

	resources, dataSources := registeredSchemas(t)
	out := map[string]map[string]baselineAttribute{}

	for name, schema := range resources {
		out["resource "+name] = attributeShapes(reflect.ValueOf(schema.Attributes), "")
	}

	for name, schema := range dataSources {
		out["data source "+name] = attributeShapes(reflect.ValueOf(schema.Attributes), "")
	}

	return out
}

func attributeShapes(attributes reflect.Value, prefix string) map[string]baselineAttribute {
	out := map[string]baselineAttribute{}

	for _, key := range attributes.MapKeys() {
		value := attributes.MapIndex(key).Elem()
		path := prefix + key.String()
		attribute := value.Interface().(fwAttribute)

		mode := "computed"

		switch {
		case attribute.IsRequired():
			mode = "required"
		case attribute.IsOptional() && attribute.IsComputed():
			mode = "optional+computed"
		case attribute.IsOptional():
			mode = "optional"
		}

		out[path] = baselineAttribute{
			Type: attributeType(value), Mode: mode, Sensitive: attribute.IsSensitive(), WriteOnly: attribute.IsWriteOnly(),
		}

		if children := value.FieldByName("Attributes"); children.IsValid() {
			maps.Copy(out, attributeShapes(children, path+"."))
		}

		if nested := value.FieldByName("NestedObject"); nested.IsValid() {
			maps.Copy(out, attributeShapes(nested.FieldByName("Attributes"), path+"."))
		}
	}

	return out
}

func baselineViolations(baseline, current map[string]map[string]baselineAttribute) []string {
	var out []string

	for _, schema := range slices.Sorted(maps.Keys(baseline)) {
		attributes, ok := current[schema]
		if !ok {
			out = append(out, schema+": removed")

			continue
		}

		for _, path := range slices.Sorted(maps.Keys(baseline[schema])) {
			was, now := baseline[schema][path], attributes[path]

			switch {
			case now.Type == "":
				out = append(out, schema+" "+path+": removed")
			case now.Type != was.Type:
				out = append(out, schema+" "+path+": type "+was.Type+" became "+now.Type)
			case now.Mode == "required" && was.Mode != "required":
				out = append(out, schema+" "+path+": became required")
			case now.Mode == "computed" && was.Mode != "computed":
				out = append(out, schema+" "+path+": no longer configurable")
			case strings.Contains(was.Mode, "computed") && !strings.Contains(now.Mode, "computed"):
				out = append(out, schema+" "+path+": no longer computed")
			case was.Sensitive && !now.Sensitive:
				out = append(out, schema+" "+path+": no longer sensitive")
			case was.WriteOnly && !now.WriteOnly:
				out = append(out, schema+" "+path+": no longer write-only")
			case now.Sensitive && !was.Sensitive:
				out = append(out, schema+" "+path+": became sensitive")
			case now.WriteOnly && !was.WriteOnly:
				out = append(out, schema+" "+path+": became write-only")
			}
		}
	}

	return out
}

func TestSchemaKeepsTheBaseline(t *testing.T) {
	current := schemaShapes(t)

	if *updateBaseline {
		data, err := json.MarshalIndent(current, "", "  ")
		if err != nil {
			t.Fatal(err)
		}

		err = os.WriteFile(baselinePath, append(data, '\n'), 0o600)
		if err != nil {
			t.Fatal(err)
		}

		return
	}

	data, err := os.ReadFile(baselinePath)
	if err != nil {
		t.Fatal(err)
	}

	var baseline map[string]map[string]baselineAttribute

	err = json.Unmarshal(data, &baseline)
	if err != nil {
		t.Fatal(err)
	}

	if len(baseline) == 0 {
		t.Fatal("the baseline is empty")
	}

	if violations := baselineViolations(baseline, current); len(violations) > 0 {
		t.Errorf("schema breaks the baseline:\n%s", strings.Join(violations, "\n"))
	}
}

func TestBaselineViolations(t *testing.T) {
	t.Parallel()

	shape := func(typ, mode string, sensitive bool) baselineAttribute {
		return baselineAttribute{Type: typ, Mode: mode, Sensitive: sensitive}
	}
	writeOnly := baselineAttribute{Type: "StringAttribute", Mode: "optional", WriteOnly: true}
	baseline := map[string]map[string]baselineAttribute{
		"resource a": {
			"kept":      shape("StringAttribute", "optional", false),
			"removed":   shape("StringAttribute", "optional", false),
			"retyped":   shape("StringAttribute", "optional", false),
			"required":  shape("StringAttribute", "optional", false),
			"readonly":  shape("StringAttribute", "optional+computed", false),
			"computed":  shape("StringAttribute", "optional+computed", false),
			"sensitive": shape("StringAttribute", "optional", true),
			"secret":    writeOnly,
			"hidden":    shape("StringAttribute", "optional", false),
			"vanishing": shape("StringAttribute", "optional", false),
		},
		"resource gone": {"x": shape("StringAttribute", "optional", false)},
	}
	current := map[string]map[string]baselineAttribute{
		"resource a": {
			"kept":      shape("StringAttribute", "optional+computed", false),
			"added":     shape("StringAttribute", "optional", false),
			"retyped":   shape("Int64Attribute", "optional", false),
			"required":  shape("StringAttribute", "required", false),
			"readonly":  shape("StringAttribute", "computed", false),
			"computed":  shape("StringAttribute", "optional", false),
			"sensitive": shape("StringAttribute", "optional", false),
			"secret":    shape("StringAttribute", "optional", false),
			"hidden":    shape("StringAttribute", "optional", true),
			"vanishing": writeOnly,
		},
	}

	want := []string{
		"resource a computed: no longer computed",
		"resource a hidden: became sensitive",
		"resource a readonly: no longer configurable",
		"resource a removed: removed",
		"resource a required: became required",
		"resource a retyped: type StringAttribute became Int64Attribute",
		"resource a secret: no longer write-only",
		"resource a sensitive: no longer sensitive",
		"resource a vanishing: became write-only",
		"resource gone: removed",
	}

	if got := baselineViolations(baseline, current); !slices.Equal(got, want) {
		t.Errorf("violations = %q, want %q", got, want)
	}
}
