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

	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	rschema "github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
)

var updateBaseline = flag.Bool("update-baseline", false, "rewrite testdata/schema-baseline.json from the registered schemas")

const baselinePath = "testdata/schema-baseline.json"

type baselineAttribute struct {
	Type      string `json:"type"`
	Mode      string `json:"mode"`
	Sensitive bool   `json:"sensitive,omitempty"`
	WriteOnly bool   `json:"writeOnly,omitempty"`

	RequiredInConfig bool `json:"requiredInConfig,omitempty"`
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
			RequiredInConfig: hasRequiredInConfig(value),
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

func hasRequiredInConfig(attribute reflect.Value) bool {
	validators := attribute.FieldByName("Validators")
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

func (a baselineAttribute) mustBeSet() bool { return a.Mode == "required" || a.RequiredInConfig }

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
			case now.mustBeSet() && !was.mustBeSet():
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

		for _, path := range slices.Sorted(maps.Keys(attributes)) {
			if _, existed := baseline[schema][path]; existed {
				continue
			}

			parent := path[:max(0, strings.LastIndex(path, "."))]
			_, parentExisted := baseline[schema][parent]

			if attributes[path].mustBeSet() && (parent == "" || parentExisted) {
				out = append(out, schema+" "+path+": added as required")
			} else {
				out = append(out, schema+" "+path+": not recorded")
			}
		}
	}

	for schema := range current {
		if _, recorded := baseline[schema]; !recorded {
			out = append(out, schema+": not recorded")
		}
	}

	slices.Sort(out)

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
		t.Errorf("schema breaks the baseline; run this test with -update-baseline after an addition or for a deliberate break:\n%s", strings.Join(violations, "\n"))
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
			"kept":       shape("StringAttribute", "optional", false),
			"removed":    shape("StringAttribute", "optional", false),
			"retyped":    shape("StringAttribute", "optional", false),
			"required":   shape("StringAttribute", "optional", false),
			"readonly":   shape("StringAttribute", "optional+computed", false),
			"computed":   shape("StringAttribute", "optional+computed", false),
			"sensitive":  shape("StringAttribute", "optional", true),
			"secret":     writeOnly,
			"hidden":     shape("StringAttribute", "optional", false),
			"vanishing":  shape("StringAttribute", "optional", false),
			"block":      shape("SingleNestedAttribute", "optional+computed", false),
			"block.gate": shape("StringAttribute", "optional+computed", false),
			"served":     shape("StringAttribute", "computed", false),
			"pinned":     shape("StringAttribute", "required", false),
			"defaulted":  shape("StringAttribute", "optional+computed", false),
		},
		"resource gone": {"x": shape("StringAttribute", "optional", false)},
	}
	inConfig := baselineAttribute{Type: "StringAttribute", Mode: "optional+computed", RequiredInConfig: true}
	current := map[string]map[string]baselineAttribute{
		"resource a": {
			"kept":           shape("StringAttribute", "optional+computed", false),
			"added":          shape("StringAttribute", "optional", false),
			"retyped":        shape("Int64Attribute", "optional", false),
			"required":       shape("StringAttribute", "required", false),
			"readonly":       shape("StringAttribute", "computed", false),
			"computed":       shape("StringAttribute", "optional", false),
			"sensitive":      shape("StringAttribute", "optional", false),
			"secret":         shape("StringAttribute", "optional", false),
			"hidden":         shape("StringAttribute", "optional", true),
			"vanishing":      writeOnly,
			"block":          shape("SingleNestedAttribute", "optional+computed", false),
			"block.gate":     inConfig,
			"served":         shape("StringAttribute", "optional", false),
			"pinned":         shape("StringAttribute", "computed", false),
			"defaulted":      shape("StringAttribute", "required", false),
			"block.new":      inConfig,
			"block.must":     shape("StringAttribute", "required", false),
			"block.opt":      shape("StringAttribute", "optional", false),
			"block.mid":      shape("SingleNestedAttribute", "optional", false),
			"block.mid.deep": shape("StringAttribute", "required", false),
			"must":           shape("StringAttribute", "required", false),
			"fresh":          shape("SingleNestedAttribute", "optional", false),
			"fresh.must":     shape("StringAttribute", "required", false),
			"fresh.new":      inConfig,
			"strict":         shape("SingleNestedAttribute", "required", false),
			"strict.must":    shape("StringAttribute", "required", false),
		},
		"resource new": {"must": shape("StringAttribute", "required", false)},
	}

	want := []string{
		"resource a added: not recorded",
		"resource a block.gate: became required",
		"resource a block.mid.deep: not recorded",
		"resource a block.mid: not recorded",
		"resource a block.must: added as required",
		"resource a block.new: added as required",
		"resource a block.opt: not recorded",
		"resource a computed: no longer computed",
		"resource a defaulted: became required",
		"resource a fresh.must: not recorded",
		"resource a fresh.new: not recorded",
		"resource a fresh: not recorded",
		"resource a hidden: became sensitive",
		"resource a must: added as required",
		"resource a pinned: no longer configurable",
		"resource a readonly: no longer configurable",
		"resource a removed: removed",
		"resource a required: became required",
		"resource a retyped: type StringAttribute became Int64Attribute",
		"resource a secret: no longer write-only",
		"resource a sensitive: no longer sensitive",
		"resource a served: no longer computed",
		"resource a strict.must: not recorded",
		"resource a strict: added as required",
		"resource a vanishing: became write-only",
		"resource gone: removed",
		"resource new: not recorded",
	}

	if got := baselineViolations(baseline, current); !slices.Equal(got, want) {
		t.Errorf("violations = %q, want %q", got, want)
	}
}

func TestAttributeShapesRecordRequiredInConfig(t *testing.T) {
	t.Parallel()

	attributes := map[string]rschema.Attribute{
		"block": rschema.SingleNestedAttribute{
			Optional: true, Computed: true,
			Attributes: map[string]rschema.Attribute{
				"gate":  rschema.StringAttribute{Optional: true, Computed: true, Validators: []validator.String{requiredInConfig()}},
				"other": rschema.StringAttribute{Optional: true, Computed: true, Validators: []validator.String{stringvalidator.LengthAtLeast(1)}},
			},
		},
		"items": rschema.ListNestedAttribute{
			Optional: true, Computed: true,
			NestedObject: rschema.NestedAttributeObject{Attributes: map[string]rschema.Attribute{
				"key": rschema.Int64Attribute{Optional: true, Computed: true, Validators: []validator.Int64{requiredInConfig()}},
			}},
		},
	}

	want := map[string]baselineAttribute{
		"block":       {Type: "SingleNestedAttribute", Mode: "optional+computed"},
		"block.gate":  {Type: "StringAttribute", Mode: "optional+computed", RequiredInConfig: true},
		"block.other": {Type: "StringAttribute", Mode: "optional+computed"},
		"items":       {Type: "ListNestedAttribute", Mode: "optional+computed"},
		"items.key":   {Type: "Int64Attribute", Mode: "optional+computed", RequiredInConfig: true},
	}

	if got := attributeShapes(reflect.ValueOf(attributes), ""); !maps.Equal(got, want) {
		t.Errorf("shapes = %v, want %v", got, want)
	}
}
