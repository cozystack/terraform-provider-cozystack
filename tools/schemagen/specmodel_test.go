package main

import (
	"maps"
	"regexp"
	"slices"
	"strings"
	"testing"
)

const specModelSchema = `{"type":"object","properties":{
		"whitelistHTTP":{"type":"boolean","default":false},
		"httpAndHttps":{"type":"object","default":{},"properties":{
			"targetPorts":{"type":"object","default":{},"properties":{"http":{"type":"integer","default":80}}}}},
		"endpoints":{"type":"array","default":[],"items":{"type":"string"}},
		"disks":{"type":"array","default":[],"items":{"type":"object","properties":{"diskName":{"type":"string"}}}},
		"labels":{"type":"object","default":{},"additionalProperties":{"type":"object","properties":{"teamID":{"type":"string"}}}},
		"values":{"type":"object","x-kubernetes-preserve-unknown-fields":true},
		"ratio":{"type":"number","default":0.5},
		"legacy":{"type":"string","default":"x"}
	}}`

func TestSpecModelFieldsAndKeys(t *testing.T) {
	t.Parallel()

	overrides := &kindOverrides{
		Kind: "Widget", Type: "widget", Definition: "widget.yaml", KeepStored: true,
		Attributes: map[string]attributeOverride{"disks": {Key: []string{"diskName"}}},
		Resource:   schemaOverride{Replace: []string{"legacy"}},
	}

	attrs, err := overrides.apply(mustBuild(t, specModelSchema))
	if err != nil {
		t.Fatal(err)
	}

	fields, keys, defaults := overrides.specModel(attrs)

	wantFields := []string{
		"Disks types.List disks", "Endpoints types.List endpoints", "HTTPAndHTTPS types.Object http_and_https",
		"Labels types.Map labels", "Ratio types.Float64 ratio", "Values jsontypes.Normalized values",
		"WhitelistHTTP types.Bool whitelist_http",
	}

	gotFields := make([]string, 0, len(fields))
	for _, field := range fields {
		gotFields = append(gotFields, field.goName+" "+field.goType+" "+field.name)
	}

	if !slices.Equal(gotFields, wantFields) {
		t.Errorf("fields = %q, want %q", gotFields, wantFields)
	}

	wantKeys := map[string]string{
		"whitelist_http": "whitelistHTTP", "http_and_https": "httpAndHttps", "http_and_https.target_ports": "targetPorts",
		"http_and_https.target_ports.http": "http", "endpoints": "endpoints", "disks": "disks", "disks.disk_name": "diskName",
		"labels": "labels", "labels.team_id": "teamID", "values": "values", "ratio": "ratio",
	}

	if !maps.Equal(keys, wantKeys) {
		t.Errorf("keys = %v, want %v", keys, wantKeys)
	}

	wantDefaults := []string{
		"disks", "endpoints", "http_and_https", "http_and_https.target_ports", "http_and_https.target_ports.http",
		"labels", "ratio", "whitelist_http",
	}

	if !slices.Equal(defaults, wantDefaults) {
		t.Errorf("defaults = %q, want %q", defaults, wantDefaults)
	}
}

func TestGoFieldName(t *testing.T) {
	t.Parallel()

	for name, want := range map[string]string{
		"replicas": "Replicas", "resources_preset": "ResourcesPreset", "whitelist_http": "WhitelistHTTP",
		"http_and_https": "HTTPAndHTTPS", "team_id": "TeamID", "tls": "TLS", "ui": "UI",
	} {
		if got := goFieldName(name); got != want {
			t.Errorf("goFieldName(%q) = %q, want %q", name, got, want)
		}
	}
}

func TestSpecModelIsEmittedForAKindThatOptsIn(t *testing.T) {
	t.Parallel()

	schema := `{"type":"object","properties":{"whitelistHTTP":{"type":"boolean","default":false}}}`

	for overrides, want := range map[string]bool{fixtureIdentity + "keepStored: true\n": true, fixtureIdentity: false} {
		definitions, overridesDir := writeFixture(t, schema, overrides)

		files, err := generate(definitions, overridesDir, "fixture")
		if err != nil {
			t.Fatal(err)
		}

		code := string(files["zz_widget_gen.go"])
		for _, pattern := range []string{
			`type widgetSpec struct \{\s+WhitelistHTTP types\.Bool ` + "`" + `tfsdk:"whitelist_http"` + "`",
			`var widgetSpecKeys = map\[string\]string\{\s+"whitelist_http": "whitelistHTTP",`,
			`func \(\*widgetSpec\) specKeys\(\) map\[string\]string \{ return widgetSpecKeys \}`,
			`func \(\*widgetSpec\) specDefaults\(\) \[\]string \{\s+return \[\]string\{\s+"whitelist_http",\s+\}`,
			`func \(s \*widgetSpec\) expandSpec\(ctx context\.Context\) \(map\[string\]any, diag\.Diagnostics\) \{\s+` +
				`return expandGeneratedSpec\(ctx, s, genWidgetSchema\(nil\), widgetSpecKeys\)`,
			`func \(s \*widgetSpec\) flattenSpec\(ctx context\.Context, spec map\[string\]any\) diag\.Diagnostics \{\s+` +
				`return flattenGeneratedSpec\(ctx, spec, s, genWidgetSchema\(nil\), widgetSpecKeys\)`,
		} {
			if got := regexp.MustCompile(pattern).MatchString(code); got != want {
				t.Errorf("%q: generated code matches %s: %v, want %v", strings.TrimSpace(overrides), pattern, got, want)
			}
		}
	}
}
