package main

import (
	"strings"
	"testing"
)

func TestDataSourceOnlyKindsGetNoResource(t *testing.T) {
	t.Parallel()

	definitions, overridesDir := writeFixture(t, fixtureSchema,
		fixtureIdentity+"dataSourceOnly: true\ndataSource:\n  description: \"Read a widget.\"\n")

	files, err := generate(definitions, overridesDir, "fixture")
	if err != nil {
		t.Fatal(err)
	}

	code := string(files["zz_widget_gen.go"])

	for _, unwanted := range []string{"rschema", "func genWidgetSchema", "expandSpec", "specDefaults", "validator", "planmodifier"} {
		if strings.Contains(code, unwanted) {
			t.Errorf("the code of a data source holds %q:\n%s", unwanted, code)
		}
	}

	for _, want := range []string{
		"func genWidgetDataSourceSchema(",
		"type widgetSpec struct",
		"return flattenGeneratedDataSource(ctx, spec, s, genWidgetDataSourceSchema(nil), widgetSpecKeys)",
	} {
		if !strings.Contains(code, want) {
			t.Errorf("the code lacks %q:\n%s", want, code)
		}
	}

	if index := string(files["zz_schemagen_gen.go"]); !strings.Contains(index, "{typeName: \"widget\", dataSource: genWidgetDataSourceSchema}") {
		t.Errorf("the index lists a resource:\n%s", index)
	}
}

func TestDataSourceOnlyExcludesTheResource(t *testing.T) {
	t.Parallel()

	for name, body := range map[string]string{
		"keepStored":         "keepStored: true\n",
		"a resource section": "resource:\n  description: \"A widget.\"\n",
		"replace":            "dataSource:\n  replace: [\"size\"]\n",
	} {
		definitions, overridesDir := writeFixture(t, fixtureSchema, fixtureIdentity+"dataSourceOnly: true\n"+body)

		_, err := generate(definitions, overridesDir, "fixture")
		if err == nil || !strings.Contains(err.Error(), "dataSourceOnly excludes keepStored, the resource section and replace") {
			t.Errorf("%s: error = %v", name, err)
		}
	}
}
