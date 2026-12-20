package provider

import (
	"encoding/json"
	"flag"
	"maps"
	"os"
	"slices"
	"strings"
	"testing"
)

var updateDump = flag.Bool("update-dump", false, "rewrite testdata/schema-dump.json from the registered schemas")

const dumpPath = "testdata/schema-dump.json"

func registeredDumps(t *testing.T) map[string]map[string]string {
	t.Helper()

	resources, dataSources := registeredSchemas(t)
	out := map[string]map[string]string{}

	for name, schema := range resources {
		out["resource "+name] = dumpSchema(schema)
	}

	for name, schema := range dataSources {
		out["data source "+name] = dumpSchema(schema)
	}

	return out
}

func TestSchemasMatchTheRecordedDump(t *testing.T) {
	current := registeredDumps(t)

	if *updateDump {
		data, err := json.MarshalIndent(current, "", "  ")
		if err != nil {
			t.Fatal(err)
		}

		err = os.WriteFile(dumpPath, append(data, '\n'), 0o600)
		if err != nil {
			t.Fatal(err)
		}

		return
	}

	data, err := os.ReadFile(dumpPath)
	if err != nil {
		t.Fatal(err)
	}

	var recorded map[string]map[string]string

	err = json.Unmarshal(data, &recorded)
	if err != nil {
		t.Fatal(err)
	}

	if diffs := dumpDifferences(recorded, current); len(diffs) > 0 {
		t.Errorf("registered schemas differ from %s:\n%s", dumpPath, strings.Join(diffs, "\n"))
	}
}

func dumpDifferences(recorded, current map[string]map[string]string) []string {
	var out []string

	for _, name := range slices.Sorted(maps.Keys(recorded)) {
		dump, ok := current[name]
		if !ok {
			out = append(out, name+": not registered")

			continue
		}

		for _, diff := range schemaDifferences(recorded[name], dump) {
			out = append(out, name+" "+diff)
		}
	}

	for _, name := range slices.Sorted(maps.Keys(current)) {
		if _, ok := recorded[name]; !ok {
			out = append(out, name+": not recorded")
		}
	}

	return out
}

func TestDumpDifferencesNameTheSchema(t *testing.T) {
	t.Parallel()

	recorded := map[string]map[string]string{
		"resource a":    {"": "schema", "x": "one"},
		"resource gone": {"": "schema"},
	}
	current := map[string]map[string]string{
		"resource a":   {"": "schema", "x": "two", "y": "three"},
		"resource new": {"": "schema"},
	}

	want := []string{
		"resource a different x:\nwant one\ngot  two",
		"resource a unexpected y",
		"resource gone: not registered",
		"resource new: not recorded",
	}

	if got := dumpDifferences(recorded, current); !slices.Equal(got, want) {
		t.Errorf("differences = %q, want %q", got, want)
	}
}
