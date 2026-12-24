package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func writeChangelogFixture(t *testing.T, files map[string]string) string {
	t.Helper()

	dir := t.TempDir()

	for name, content := range files {
		path := filepath.Join(dir, name)

		err := os.MkdirAll(filepath.Dir(path), 0o750)
		if err != nil {
			t.Fatal(err)
		}

		err = os.WriteFile(path, []byte(content), 0o600)
		if err != nil {
			t.Fatal(err)
		}
	}

	return dir
}

func definitionFile(kind, openAPISchema string) string {
	return "spec:\n  application:\n    kind: " + kind + "\n    openAPISchema: |-\n      " +
		strings.ReplaceAll(openAPISchema, "\n", "\n      ") + "\n"
}

func TestChangelogListsWhatTheNewDefinitionsChange(t *testing.T) {
	t.Parallel()

	dir := writeChangelogFixture(t, map[string]string{
		"old/widget.yaml": definitionFile("Widget", `{"type":"object","properties":{
			"size":{"type":"string","default":"1Gi"},"mode":{"type":"string","enum":["a"]},"gone":{"type":"string"},
			"provider":{"type":"string"},"skipped":{"type":"string"},"fixed":{"type":"string"},
			"level":{"type":"string"},"label":{"type":"string","default":""},
			"accounts":{"type":"object","additionalProperties":{"type":"object","properties":{"password":{"type":"string"}}}},
			"mood":{"type":"string"}}}`),
		"new/widget.yaml": definitionFile("Widget", `{"type":"object","required":["name"],"properties":{
			"size":{"type":"string","default":"2Gi"},"mode":{"type":"string","enum":["a","b"]},"name":{"type":"string"},
			"provider":{"type":"string","default":"x"},"skipped":{"type":"integer"},"code":{"type":"string","pattern":"^a$"},
			"fixed":{"type":"string","x-kubernetes-validations":[{"rule":"self == oldSelf"}]},
			"tls":{"type":"object","properties":{"key":{"type":"string"}}},
			"level":{"type":"integer"},"label":{"type":"string"},"vault":{"type":"string"},"mood":{"type":"integer"},
			"accounts":{"type":"object","additionalProperties":{"type":"object","properties":{"password":{"type":"string"},"probeTag":{"type":"string"}}}},
			"tlsConfig":{"type":"object","default":{},"required":["caCert"],
				"properties":{"caCert":{"type":"string"},"port":{"type":"integer","default":443}}}}}`),
		"old/same.yaml":   definitionFile("Same", `{"type":"object","properties":{"a":{"type":"string"}}}`),
		"new/same.yaml":   definitionFile("Same", `{"type":"object","properties":{"a":{"type":"string"}}}`),
		"new/gadget.yaml": definitionFile("Gadget", `{"type":"object","properties":{"count":{"type":"array","items":{"type":"integer"}}}}`),
		"overrides/widget.yaml": "kind: Widget\ntype: widget\ndefinition: widget.yaml\nskip: [\"skipped\"]\n" +
			"attributes:\n  provider: {name: dns_provider}\n" +
			"resource:\n  replace: [\"accounts\", \"level\", \"vault\"]\ndataSource:\n  replace: [\"accounts\", \"mood\", \"vault\"]\n",
		"overrides/same.yaml":   "kind: Same\ntype: same\ndefinition: same.yaml\n",
		"overrides/gadget.yaml": "kind: Gadget\ntype: gadget\ndefinition: gadget.yaml\n",
	})

	var out bytes.Buffer

	err := runChangelog([]string{"-overrides", filepath.Join(dir, "overrides"), filepath.Join(dir, "old"), filepath.Join(dir, "new")}, &out)
	if err != nil {
		t.Fatal(err)
	}

	want := "# Attribute changes from old to new\n\n" +
		"## cozystack_gadget\n\n" +
		"- Added `count`: list of int64, optional.\n\n" +
		"## cozystack_widget\n\n" +
		"- Added `code`: string, optional, validators `` stringvalidator.RegexMatches(regexp.MustCompile(`^a$`), \"must match `^a$`\") ``.\n" +
		"- Added `name`: string, required.\n" +
		"- Added `tls`: object, optional.\n" +
		"- Added `tls.key`: string, optional.\n" +
		"- Added `tls_config`: object, optional+computed, default `{}`.\n" +
		"- Added `tls_config.ca_cert`: string, optional+computed, validators `requiredInConfig()`.\n" +
		"- Added `tls_config.port`: int64, optional+computed, default `443`.\n" +
		"- Changed `dns_provider`: mode optional became optional+computed; default none became `x`.\n" +
		"- Changed `fixed`: plan modifiers none became `stringplanmodifier.RequiresReplaceIfConfigured()`.\n" +
		"- Changed `label`: mode optional+computed became optional; default `\"\"` became none.\n" +
		"- Changed `level`: type string became int64.\n" +
		"- Changed `mode`: validators `stringvalidator.OneOf(\"a\")` became `stringvalidator.OneOf(\"a\", \"b\")`.\n" +
		"- Changed `mood`: type string became int64.\n" +
		"- Changed `size`: default `1Gi` became `2Gi`.\n" +
		"- Removed `gone`.\n"

	if got := out.String(); got != want {
		t.Errorf("changelog =\n%s\nwant\n%s", got, want)
	}
}

func TestChangelogReportsBrokenInputs(t *testing.T) {
	t.Parallel()

	dir := writeChangelogFixture(t, map[string]string{
		"old/widget.yaml":       definitionFile("Widget", `{"type":"object","properties":{"a":{"type":"string"}}}`),
		"new/widget.yaml":       definitionFile("Widget", `{"type":"object","properties":{"a":{"type":"string","oneOf":[]}}}`),
		"unmapped/widget.yaml":  definitionFile("Widget", `{"type":"string"}`),
		"overrides/widget.yaml": "kind: Widget\ntype: widget\ndefinition: widget.yaml\n",
	})

	tests := map[string]struct {
		args    []string
		message string
	}{
		"broken definition": {
			[]string{"-overrides", filepath.Join(dir, "overrides"), filepath.Join(dir, "old"), filepath.Join(dir, "new")},
			"unsupported schema keywords oneOf",
		},
		"missing new definition": {
			[]string{"-overrides", filepath.Join(dir, "overrides"), filepath.Join(dir, "old"), filepath.Join(dir, "none")},
			"widget.yaml: no such file",
		},
		"unmappable definition": {
			[]string{"-overrides", filepath.Join(dir, "overrides"), filepath.Join(dir, "old"), filepath.Join(dir, "unmapped")},
			filepath.Join(dir, "unmapped", "widget.yaml") + ": root: a type other than object",
		},
		"missing old directory": {
			[]string{"-overrides", filepath.Join(dir, "overrides"), filepath.Join(dir, "nowhere"), filepath.Join(dir, "old")},
			"old definitions: stat " + filepath.Join(dir, "nowhere"),
		},
		"one directory":     {[]string{filepath.Join(dir, "old")}, "usage: schemagen changelog"},
		"three directories": {[]string{"a", "b", "c"}, "usage: schemagen changelog"},
		"unknown flag":      {[]string{"-bogus", "a", "b"}, "flag provided but not defined"},
	}

	for name, tt := range tests {
		err := runChangelog(tt.args, &bytes.Buffer{})
		if err == nil || !strings.Contains(err.Error(), tt.message) {
			t.Errorf("%s: error = %v, want one containing %q", name, err, tt.message)
		}
	}
}
