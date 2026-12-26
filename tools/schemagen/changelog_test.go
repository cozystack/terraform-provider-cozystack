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
			"accounts":{"type":"object","additionalProperties":{"type":"object","properties":{"password":{"type":"string"},"level":{"type":"string"},"oldTag":{"type":"string"}}}},
			"mood":{"type":"string"},"quota":{"type":"string","x-kubernetes-validations":[{"rule":"self != ''"}]}}}`),
		"new/widget.yaml": definitionFile("Widget", `{"type":"object","required":["name"],"properties":{
			"size":{"type":"string","default":"2Gi"},"mode":{"type":"string","enum":["a","b"]},"name":{"type":"string"},
			"provider":{"type":"string","default":"x"},"skipped":{"type":"integer"},"code":{"type":"string","pattern":"^a$"},
			"fixed":{"type":"string","x-kubernetes-validations":[{"rule":"self == oldSelf"}]},
			"tls":{"type":"object","properties":{"key":{"type":"string"}}},
			"level":{"type":"integer","x-kubernetes-validations":[{"rule":"self >= oldSelf"}]},
			"quota":{"type":"string","x-kubernetes-validations":[{"rule":"self != '0'"},{"rule":"self.size() < 9"}]},
			"tags":{"type":"array","items":{"type":"string","x-kubernetes-validations":[{"rule":"self != ''"}]}},"label":{"type":"string"},"vault":{"type":"string"},"mood":{"type":"integer"},
			"accounts":{"type":"object","additionalProperties":{"type":"object","properties":{"password":{"type":"string"},"level":{"type":"integer"},"probeTag":{"type":"string"}}}},
			"tlsConfig":{"type":"object","default":{},"required":["caCert"],
				"properties":{"caCert":{"type":"string"},"port":{"type":"integer","default":443}}}}}`),
		"old/named.yaml":   definitionFile("Named", `{"type":"object","x-cozystack-name":{"type":"string","maxLength":44},"properties":{"a":{"type":"string"}}}`),
		"new/named.yaml":   definitionFile("Named", `{"type":"object","x-cozystack-name":{"type":"string","maxLength":32},"properties":{"a":{"type":"string"}}}`),
		"old/limited.yaml": definitionFile("Limited", `{"type":"object","properties":{"a":{"type":"string"}}}`),
		"new/limited.yaml": definitionFile("Limited",
			`{"type":"object","x-cozystack-name":{"type":"string","x-kubernetes-validations":[{"rule":"self != 'x'"}]},"properties":{"a":{"type":"string"}}}`),
		"old/dropped.yaml": definitionFile("Dropped", `{"type":"object","properties":{"a":{"type":"string"}}}`),
		"old/kept.yaml":    definitionFile("Kept", `{"type":"object","properties":{"a":{"type":"string"}}}`),
		"old/same.yaml":    definitionFile("Same", `{"type":"object","properties":{"a":{"type":"string"}}}`),
		"new/same.yaml":    definitionFile("Same", `{"type":"object","properties":{"a":{"type":"string"}}}`),
		"new/gadget.yaml":  definitionFile("Gadget", `{"type":"object","properties":{"count":{"type":"array","items":{"type":"integer"}}}}`),
		"overrides/widget.yaml": "kind: Widget\ntype: widget\ndefinition: widget.yaml\nskip: [\"skipped\"]\n" +
			"attributes:\n  provider: {name: dns_provider}\n" +
			"resource:\n  replace: [\"accounts\", \"level\", \"vault\"]\ndataSource:\n  replace: [\"accounts\", \"mood\", \"vault\"]\n",
		"old/moved.yaml":         definitionFile("Moved", `{"type":"object","properties":{"a":{"type":"string"}}}`),
		"new/moved-here.yaml":    definitionFile("Moved", `{"type":"object","properties":{"a":{"type":"integer"}}}`),
		"overrides/moved.yaml":   "kind: Moved\ntype: moved\ndefinition: moved-here.yaml\n",
		"old/twin.yaml":          definitionFile("Twin", `{"type":"object","properties":{"a":{"type":"string"}}}`),
		"new/twin.yaml":          definitionFile("Twin", `{"type":"object","properties":{"a":{"type":"integer"}}}`),
		"new/twin-variant.yaml":  definitionFile("Twin", `{"type":"object","properties":{"b":{"type":"string"}}}`),
		"overrides/twin.yaml":    "kind: Twin\ntype: twin\ndefinition: twin.yaml\n",
		"overrides/twin_v.yaml":  "kind: Twin\ntype: twin_variant\ndefinition: twin-variant.yaml\n",
		"old/pair.yaml":          definitionFile("Pair", `{"type":"object","properties":{"a":{"type":"string"}}}`),
		"old/pair-variant.yaml":  definitionFile("Pair", `{"type":"object","properties":{"b":{"type":"string"}}}`),
		"new/pair.yaml":          definitionFile("Pair", `{"type":"object","properties":{"a":{"type":"string"}}}`),
		"overrides/pair.yaml":    "kind: Pair\ntype: pair\ndefinition: pair.yaml\n",
		"overrides/pair_v.yaml":  "kind: Pair\ntype: pair_variant\ndefinition: pair-variant.yaml\n",
		"overrides/same.yaml":    "kind: Same\ntype: same\ndefinition: same.yaml\n",
		"overrides/named.yaml":   "kind: Named\ntype: named\ndefinition: named.yaml\n",
		"overrides/limited.yaml": "kind: Limited\ntype: limited\ndefinition: limited.yaml\n",
		"overrides/kept.yaml":    "kind: Kept\ntype: kept\ndefinition: kept.yaml\n",
		"overrides/gadget.yaml":  "kind: Gadget\ntype: gadget\ndefinition: gadget.yaml\n",
	})

	var out bytes.Buffer

	err := runChangelog([]string{"-overrides", filepath.Join(dir, "overrides"), filepath.Join(dir, "old"), filepath.Join(dir, "new")}, &out)
	if err != nil {
		t.Fatal(err)
	}

	want := "# Attribute changes from old to new\n\n" +
		"- Removed the Kind `Dropped`.\n" +
		"- Removed the Kind `Kept`.\n" +
		"- Removed the definition `pair-variant.yaml` of the Kind `Pair`.\n\n" +
		"## cozystack_gadget\n\n" +
		"- Added `count`: list of int64, optional.\n\n" +
		"## cozystack_limited\n\n" +
		"- Changed the limits on the object name: none became `self != 'x'`.\n\n" +
		"## cozystack_moved\n\n" +
		"- Changed `a`: type string became int64.\n\n" +
		"## cozystack_named\n\n" +
		"- Changed the limits on the object name: `stringvalidator.LengthAtMost(44)` became `stringvalidator.LengthAtMost(32)`.\n\n" +
		"## cozystack_twin\n\n" +
		"- Changed `a`: type string became int64.\n\n" +
		"## cozystack_twin_variant\n\n" +
		"- Added `b`: string, optional.\n\n" +
		"## cozystack_widget\n\n" +
		"- Added `accounts.probe_tag`: string, optional; check the hand-written schema.\n" +
		"- Added `code`: string, optional, validators `` stringvalidator.RegexMatches(regexp.MustCompile(`^a$`), \"must match `^a$`\") ``.\n" +
		"- Added `name`: string, required.\n" +
		"- Added `tags`: list of string, optional, CEL rules `element: self != ''`.\n" +
		"- Added `tls`: object, optional.\n" +
		"- Added `tls.key`: string, optional.\n" +
		"- Added `tls_config`: object, optional+computed, default `{}`.\n" +
		"- Added `tls_config.ca_cert`: string, optional+computed, validators `requiredInConfig()`.\n" +
		"- Added `tls_config.port`: int64, optional+computed, default `443`.\n" +
		"- Added `vault`: string, optional; check the hand-written schema.\n" +
		"- Changed `accounts.level`: type string became int64; check the hand-written schema.\n" +
		"- Changed `dns_provider`: mode optional became optional+computed; default none became `x`.\n" +
		"- Changed `fixed`: plan modifiers none became `stringplanmodifier.RequiresReplaceIfConfigured()`.\n" +
		"- Changed `label`: mode optional+computed became optional; default `\"\"` became none.\n" +
		"- Changed `level`: type string became int64; CEL rules none became `self >= oldSelf`; check the hand-written resource schema.\n" +
		"- Changed `mode`: validators `stringvalidator.OneOf(\"a\")` became `stringvalidator.OneOf(\"a\", \"b\")`.\n" +
		"- Changed `mood`: type string became int64.\n" +
		"- Changed `quota`: CEL rules `self != ''` became `self != '0'; self.size() < 9`.\n" +
		"- Changed `size`: default `1Gi` became `2Gi`.\n" +
		"- Removed `accounts.old_tag`; check the hand-written schema.\n" +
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
		"empty/README":          "",
		"unmapped/widget.yaml":  definitionFile("Widget", `{"type":"string"}`),
		"overrides/widget.yaml": "kind: Widget\ntype: widget\ndefinition: widget.yaml\n",
		"renamed/one.yaml":      definitionFile("Widget", `{"type":"object","properties":{"a":{"type":"string"}}}`),
		"renamed/two.yaml":      definitionFile("Widget", `{"type":"object","properties":{"b":{"type":"string"}}}`),
	})

	tests := map[string]struct {
		args    []string
		message string
	}{
		"broken definition": {
			[]string{"-overrides", filepath.Join(dir, "overrides"), filepath.Join(dir, "old"), filepath.Join(dir, "new")},
			"unsupported schema keywords oneOf",
		},
		"missing new directory": {
			[]string{"-overrides", filepath.Join(dir, "overrides"), filepath.Join(dir, "old"), filepath.Join(dir, "none")},
			"new definitions: read directory: stat " + filepath.Join(dir, "none"),
		},
		"definition in neither directory": {
			[]string{"-overrides", filepath.Join(dir, "overrides"), filepath.Join(dir, "empty"), filepath.Join(dir, "empty")},
			filepath.Join(dir, "overrides", "widget.yaml") + ": neither directory has a definition of Kind Widget",
		},
		"broken definition of a dropped kind": {
			[]string{"-overrides", filepath.Join(dir, "empty"), filepath.Join(dir, "new"), filepath.Join(dir, "empty")},
			"unsupported schema keywords oneOf",
		},
		"unmappable definition": {
			[]string{"-overrides", filepath.Join(dir, "overrides"), filepath.Join(dir, "old"), filepath.Join(dir, "unmapped")},
			"widget.yaml: new definition: root: a type other than object",
		},
		"several candidates for a renamed definition": {
			[]string{"-overrides", filepath.Join(dir, "overrides"), filepath.Join(dir, "old"), filepath.Join(dir, "renamed")},
			"widget.yaml: new definitions: no widget.yaml, and one.yaml, two.yaml all declare Kind Widget",
		},
		"missing old directory": {
			[]string{"-overrides", filepath.Join(dir, "overrides"), filepath.Join(dir, "nowhere"), filepath.Join(dir, "old")},
			"old definitions: read directory: stat " + filepath.Join(dir, "nowhere"),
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

func TestChangelogMatchesDefinitionsByKindAndFile(t *testing.T) {
	t.Parallel()

	withField := func(kind, field string) string {
		return definitionFile(kind, `{"type":"object","properties":{"`+field+`":{"type":"string"}}}`)
	}
	overrides := func(kind, typeName, definition string) string {
		return "kind: " + kind + "\ntype: " + typeName + "\ndefinition: " + definition + "\n"
	}

	for name, tt := range map[string]struct {
		files map[string]string
		want  string
	}{
		"another kind takes the file name": {
			map[string]string{
				"old/a.yaml": withField("X", "p"), "new/a.yaml": withField("Y", "r"), "new/b.yaml": withField("X", "q"),
				"overrides/x.yaml": overrides("X", "x", "b.yaml"), "overrides/y.yaml": overrides("Y", "z", "a.yaml"),
			},
			"\n## cozystack_x\n\n- Added `q`: string, optional.\n- Removed `p`.\n\n## cozystack_z\n\n- Added `r`: string, optional.\n",
		},
		"another kind takes the file name of a variant": {
			map[string]string{
				"old/x.yaml": withField("X", "p"), "old/a.yaml": withField("X", "q"),
				"new/x.yaml": withField("X", "p"), "new/a.yaml": withField("Y", "r"), "overrides/x.yaml": overrides("X", "x", "x.yaml"),
			},
			"\n- Removed the definition `a.yaml` of the Kind `X`.\n",
		},
		"a stale override file comes last": {
			map[string]string{
				"old/x.yaml": withField("X", "p"), "new/a.yaml": withField("X", "p"),
				"overrides/1.yaml": overrides("X", "one", "a.yaml"), "overrides/2.yaml": overrides("X", "two", "b.yaml"),
			},
			"",
		},
		"a kind drops both variants": {
			map[string]string{
				"old/a.yaml": withField("X", "p"), "old/b.yaml": withField("X", "q"), "old/c.yaml": withField("A", "p"), "new/d.yaml": withField("Y", "r"),
			},
			"\n- Removed the Kind `A`.\n- Removed the Kind `X`.\n",
		},
		"no override file for an unchanged definition": {
			map[string]string{"old/x.yaml": withField("X", "p"), "new/x.yaml": withField("X", "p")}, "",
		},
	} {
		dir := writeChangelogFixture(t, tt.files)

		var out bytes.Buffer

		err := runChangelog([]string{"-overrides", filepath.Join(dir, "overrides"), filepath.Join(dir, "old"), filepath.Join(dir, "new")}, &out)
		if err != nil {
			t.Errorf("%s: %v", name, err)
		}

		if got, want := out.String(), "# Attribute changes from old to new\n"+tt.want; got != want {
			t.Errorf("%s: changelog =\n%s\nwant\n%s", name, got, want)
		}
	}
}
