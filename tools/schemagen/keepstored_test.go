package main

import (
	"regexp"
	"slices"
	"strings"
	"testing"
)

const keepStoredSchema = `{"type":"object","properties":{
		"size":{"type":"string","default":"1Gi"},
		"note":{"type":"string"},
		"fixed":{"type":"string","default":"a","x-kubernetes-validations":[{"rule":"self == oldSelf"}]},
		"tls":{"type":"object","default":{},"properties":{"enabled":{"type":"boolean","default":false}}},
		"resources":{"type":"object","default":{},"properties":{"cpu":{"type":"string"},"preset":{"type":"string","default":"s"},
			"peers":{"type":"array","items":{"type":"object","properties":{"name":{"type":"string"}}}}}},
		"users":{"type":"object","default":{},"additionalProperties":{"type":"object","properties":{"role":{"type":"string","default":"r"}}}},
		"tags":{"type":"array","default":[],"items":{"type":"string"}},
		"disks":{"type":"array","default":[],"items":{"type":"object","required":["name"],"properties":{
			"name":{"type":"string"},"size":{"type":"string","default":"1Gi"},"label":{"type":"string"},
			"limits":{"type":"object","properties":{"iops":{"type":"integer","default":100},"burst":{"type":"integer"}}},
			"parts":{"type":"array","items":{"type":"object","properties":{"label":{"type":"string"}}}}}}},
		"mounts":{"type":"array","default":[],"items":{"type":"object","required":["mountPath"],"properties":{
			"mountPath":{"type":"string"},"readOnly":{"type":"boolean","default":false}}}},
		"routes":{"type":"array","items":{"type":"object","properties":{"cidr":{"type":"string"},"via":{"type":"string"}}}},
		"legacy":{"type":"array","default":[],"items":{"type":"object","properties":{"name":{"type":"string"}}}}
	}}`

func keepStoredOverrides(body string) *kindOverrides {
	o := &kindOverrides{
		Kind: "Widget", Type: "widget", Definition: "widget.yaml", KeepStored: true,
		Attributes: map[string]attributeOverride{
			"disks":  {Key: []string{"name"}},
			"mounts": {Key: []string{"mountPath"}},
			"routes": {KeepWhole: true},
		},
		Resource: schemaOverride{Replace: []string{"legacy"}},
	}
	if body == "plan modifiers set" {
		o.Attributes["size"] = attributeOverride{PlanModifiers: []string{}}
		o.Attributes["routes"] = attributeOverride{PlanModifiers: []string{}}
	}

	return o
}

func TestKeepStoredAddsThePlanModifiers(t *testing.T) {
	t.Parallel()

	for _, tt := range []struct {
		name string
		want map[string][]string
	}{
		{"opted in", map[string][]string{
			"size":             {"stringplanmodifier.UseNonNullStateForUnknown()"},
			"fixed":            {"stringplanmodifier.RequiresReplaceIfConfigured()", "stringplanmodifier.UseNonNullStateForUnknown()"},
			"tls":              {"objectplanmodifier.UseNonNullStateForUnknown()"},
			"tls.enabled":      {"boolplanmodifier.UseNonNullStateForUnknown()"},
			"resources":        {"objectplanmodifier.UseNonNullStateForUnknown()"},
			"resources.preset": {"stringplanmodifier.UseNonNullStateForUnknown()"},
			"resources.cpu":    {"clearWhenLeftOut()"},
			"resources.peers":  {"clearWhenLeftOut()"},
			"users":            {"mapplanmodifier.UseNonNullStateForUnknown()"},
			"users.role":       {"stringplanmodifier.UseNonNullStateForUnknown()"},
			"tags":             {"listplanmodifier.UseNonNullStateForUnknown()"},
			"disks":            {`keepStoredElementsByKey([]string{"name"}, "limits.iops", "size")`},
			"mounts":           {`keepStoredElementsByKey([]string{"mount_path"}, "read_only")`},
			"routes":           {"listplanmodifier.UseNonNullStateForUnknown()"},
		}},
		{"plan modifiers set", map[string][]string{
			"fixed":            {"stringplanmodifier.RequiresReplaceIfConfigured()", "stringplanmodifier.UseNonNullStateForUnknown()"},
			"tls":              {"objectplanmodifier.UseNonNullStateForUnknown()"},
			"tls.enabled":      {"boolplanmodifier.UseNonNullStateForUnknown()"},
			"resources":        {"objectplanmodifier.UseNonNullStateForUnknown()"},
			"resources.preset": {"stringplanmodifier.UseNonNullStateForUnknown()"},
			"resources.cpu":    {"clearWhenLeftOut()"},
			"resources.peers":  {"clearWhenLeftOut()"},
			"users":            {"mapplanmodifier.UseNonNullStateForUnknown()"},
			"users.role":       {"stringplanmodifier.UseNonNullStateForUnknown()"},
			"tags":             {"listplanmodifier.UseNonNullStateForUnknown()"},
			"disks":            {`keepStoredElementsByKey([]string{"name"}, "limits.iops", "size")`},
			"mounts":           {`keepStoredElementsByKey([]string{"mount_path"}, "read_only")`},
		}},
	} {
		attrs, err := keepStoredOverrides(tt.name).apply(mustBuild(t, keepStoredSchema))
		if err != nil {
			t.Fatalf("%s: %v", tt.name, err)
		}

		got := map[string][]string{}
		for path, field := range indexAttributes(attrs) {
			if len(field.PlanModifiers) > 0 {
				got[path] = field.PlanModifiers
			}
		}

		for path := range union(got, tt.want) {
			if !slices.Equal(got[path], tt.want[path]) {
				t.Errorf("%s: %s plan modifiers = %v, want %v", tt.name, path, got[path], tt.want[path])
			}
		}
	}
}

func union(a, b map[string][]string) map[string]bool {
	out := map[string]bool{}
	for key := range a {
		out[key] = true
	}

	for key := range b {
		out[key] = true
	}

	return out
}

func TestKeepStoredRejectsWhatItCannotKeep(t *testing.T) {
	t.Parallel()

	tests := map[string]struct {
		change  func(*kindOverrides)
		message string
	}{
		"list without a key": {
			func(o *kindOverrides) { delete(o.Attributes, "disks") },
			"disks: a list of objects needs a key or keepWhole",
		},
		"key and keepWhole": {
			func(o *kindOverrides) {
				o.Attributes["disks"] = attributeOverride{Key: []string{"name"}, KeepWhole: true}
			},
			"disks: key and keepWhole exclude each other",
		},
		"key naming no child": {
			func(o *kindOverrides) { o.Attributes["disks"] = attributeOverride{Key: []string{"nope"}} },
			"disks: key nope is not a property of the element",
		},
		"key on a list that is not of objects": {
			func(o *kindOverrides) { o.Attributes["tags"] = attributeOverride{KeepWhole: true} },
			"tags: key or keepWhole on an attribute that is not a list of objects",
		},
		"key below a list of objects": {
			func(o *kindOverrides) { o.Attributes["disks.parts"] = attributeOverride{KeepWhole: true} },
			"disks.parts: key or keepWhole below a list of objects",
		},
		"key on a list the resource replaces": {
			func(o *kindOverrides) { o.Attributes["legacy"] = attributeOverride{Key: []string{"name"}} },
			"legacy: validators, plan modifiers, key, keepWhole, followConfig or planDefault of an attribute the resource replaces",
		},
		"keepWhole on a list the resource replaces": {
			func(o *kindOverrides) { o.Attributes["legacy"] = attributeOverride{KeepWhole: true} },
			"legacy: validators, plan modifiers, key, keepWhole, followConfig or planDefault of an attribute the resource replaces",
		},
		"key on a list cleared when left out": {
			func(o *kindOverrides) { o.Attributes["resources.peers"] = attributeOverride{Key: []string{"name"}} },
			"resources.peers: key or keepWhole on a list that gets another plan modifier",
		},
		"keepWhole on a list cleared when left out": {
			func(o *kindOverrides) { o.Attributes["resources.peers"] = attributeOverride{KeepWhole: true} },
			"resources.peers: key or keepWhole on a list that gets another plan modifier",
		},
		"key on a list with its own plan modifiers": {
			func(o *kindOverrides) {
				o.Attributes["disks"] = attributeOverride{Key: []string{"name"}, PlanModifiers: []string{}}
			},
			"disks: key or keepWhole on a list that gets another plan modifier",
		},
		"key without keepStored": {
			func(o *kindOverrides) { o.KeepStored = false },
			"disks: key or keepWhole without keepStored",
		},
	}

	for name, tt := range tests {
		o := keepStoredOverrides("")
		tt.change(o)

		_, err := o.apply(mustBuild(t, keepStoredSchema))
		if err == nil || !strings.Contains(err.Error(), tt.message) {
			t.Errorf("%s: error = %v, want one containing %q", name, err, tt.message)
		}
	}
}

func TestKeepStoredIsOffByDefault(t *testing.T) {
	t.Parallel()

	attrs, err := (&kindOverrides{Kind: "Widget", Type: "widget", Definition: "widget.yaml"}).apply(
		mustBuild(t, `{"type":"object","properties":{"size":{"type":"string","default":"1Gi"},
		"disks":{"type":"array","items":{"type":"object","properties":{"name":{"type":"string"}}}}}}`))
	if err != nil {
		t.Fatal(err)
	}

	for path, field := range indexAttributes(attrs) {
		if len(field.PlanModifiers) > 0 {
			t.Errorf("%s plan modifiers = %v, want none", path, field.PlanModifiers)
		}
	}
}

func TestKeepStoredOverridesDecodeAndEmit(t *testing.T) {
	t.Parallel()

	schema := `{"type":"object","properties":{
        "size":{"type":"string","default":"1Gi"},
        "disks":{"type":"array","default":[],"items":{"type":"object","properties":{"name":{"type":"string"}}}}
      }}`

	definitions, overridesDir := writeFixture(t, schema,
		fixtureIdentity+"keepStored: true\nattributes:\n  disks: {key: [\"name\"]}\n")

	files, err := generate(definitions, overridesDir, "fixture")
	if err != nil {
		t.Fatal(err)
	}

	code := string(files["zz_widget_gen.go"])
	for _, want := range []string{
		`PlanModifiers:\s+\[\]planmodifier\.List\{keepStoredElementsByKey\(\[\]string\{"name"\}\)\}`,
		`PlanModifiers:\s+\[\]planmodifier\.String\{stringplanmodifier\.UseNonNullStateForUnknown\(\)\}`,
		`"github\.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"`,
	} {
		if !regexp.MustCompile(want).MatchString(code) {
			t.Errorf("generated code lacks %s", want)
		}
	}
}

func TestKeepStoredBlocksAndPresetsAreDescribed(t *testing.T) {
	t.Parallel()

	schema := `{"type":"object","properties":{
		"resourcesPreset":{"type":"string","default":"s","description":"Preset used when omitted."},
		"resources":{"type":"object","default":{},"description":"CPU.","properties":{"cpu":{"type":"string"}}},
		"pools":{"type":"object","default":{},"additionalProperties":{"type":"object","properties":{
			"resourcesPreset":{"type":"string","description":"Preset."},"resources":{"type":"object","properties":{"cpu":{"type":"string"}}}}}},
		"mixed":{"type":"object","default":{},"description":"Mixed.","properties":{"cpu":{"type":"string"},"size":{"type":"string","default":"1Gi"}}}
	}}`

	const (
		preset   = "Sizing preset for the `resources` fields the spec does not hold. "
		written  = "Written to `resourcesPreset`. The chart default is `s`."
		keeps    = " On an in-place update, leaving `resources` out of the configuration keeps the stored values, which still override the preset."
		drops    = "Written to `pools.resourcesPreset`. On an in-place update, leaving `resources` out of a configured entry removes the whole stored block when the last apply set it,"
		clearing = "CPU. Written to `resources`. On an in-place update, leaving a field out of a configured `resources` clears its stored value"
	)

	for name, tt := range map[string]struct {
		overrides  string
		want, lack []string
	}{
		"kept": {
			fixtureIdentity + "keepStored: true\n",
			[]string{
				preset + written + keeps + `"`, drops, clearing, "Mixed. Written to `mixed`.\"", "CPU. Read from `resources`.\"",
				preset + "Read from `resourcesPreset`. The chart default is `s`.\"",
			},
			nil,
		},
		"not kept": {
			fixtureIdentity,
			[]string{preset + written + `"`, "CPU. Written to `resources`.\""},
			[]string{keeps, drops, clearing},
		},
		"kept, described by hand": {
			fixtureIdentity + "keepStored: true\nresource:\n  descriptions:\n    resources: \"By hand.\"\n",
			[]string{`"By hand."`},
			[]string{clearing},
		},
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

		for _, lack := range tt.lack {
			if strings.Contains(code, lack) {
				t.Errorf("%s: generated code has %s", name, lack)
			}
		}
	}
}

const followConfigSchema = `{"type":"object","properties":{
	"open":{"type":"boolean","default":false},
	"method":{"type":"string","default":"PortList"},
	"note":{"type":"string"},
	"count":{"type":"integer","default":1},
	"peers":{"type":"array","default":[],"items":{"type":"object","properties":{"name":{"type":"string"},"open":{"type":"boolean","default":false}}}},
	"users":{"type":"object","default":{},"additionalProperties":{"type":"object","required":["limit"],"properties":{"role":{"type":"string"},"super":{"type":"boolean"},"limit":{"type":"integer"},"grants":{"type":"object","properties":{"admin":{"type":"array","items":{"type":"string"}}}}}}},
	"disks":{"type":"array","default":[],"items":{"type":"object","properties":{"name":{"type":"string"},"allow":{"type":"array","items":{"type":"string"}}}}},
	"gateway":{"type":"object","default":{},"properties":{"open":{"type":"boolean","default":false},"nat":{"type":"boolean","default":true},"clients":{"type":"array","default":[],"items":{"type":"string"}},"class":{"type":"string"}}},
	"identity":{"type":"object","default":{},"properties":{
		"mode":{"type":"string","default":"None"},
		"admins":{"type":"array","default":[],"items":{"type":"object","required":["email"],"properties":{"email":{"type":"string"}}}},
		"custom":{"type":"object","default":{},"properties":{"secretRef":{"type":"object","default":{},"properties":{"name":{"type":"string","default":""}}}}}}},
	"preset":{"type":"object","default":{"on":true},"properties":{"on":{"type":"boolean","default":false}}}
}}`

func TestFollowConfigPlansTheDefault(t *testing.T) {
	t.Parallel()

	definitions, overridesDir := writeFixture(t, followConfigSchema, fixtureIdentity+`keepStored: true
attributes:
  open: {followConfig: true}
  method: {followConfig: true}
  peers: {followConfig: true}
  users: {followConfig: true}
  users.limit: {planDefault: 0}
  users.grants: {followConfig: true}
  users.grants.admin: {followConfig: true}
  users.super: {followConfig: true}
  disks: {key: ["name"]}
  disks.allow: {followConfig: true}
  gateway.open: {followConfig: true}
  gateway.clients: {followConfig: true}
  identity: {followConfig: true}
`)

	files, err := generate(definitions, overridesDir, "fixture")
	if err != nil {
		t.Fatal(err)
	}

	code := string(files["zz_widget_gen.go"])
	for _, want := range []string{
		"Left out of the configuration, it is planned as `false`\\.\"",
		`Default:\s+booldefault\.StaticBool\(false\),`,
		"Left out of the configuration, it is planned as `PortList`\\.\"",
		`Default:\s+stringdefault\.StaticString\("PortList"\),`,
		`Left out of the configuration, it is planned as an empty list\."`,
		`planmodifier\.List\{emptyWhenLeftOut\(\)\}`,
		`planmodifier\.Map\{emptyWhenLeftOut\(\)\}`,
		`planmodifier\.List\{nullWhenLeftOut\(\)\}`,
		`planmodifier\.Object\{nullWhenLeftOut\(\)\}`,
		`planmodifier\.Bool\{nullWhenLeftOut\(\)\}`,
		`Default:\s+int64default\.StaticInt64\(0\),`,
		"Left out of the configuration, it is planned as `0`\\.\"",
		"Left out of a configured `gateway`, it is planned as `false`\\.\"",
		`planmodifier\.Bool\{falseWhenLeftOut\(\)\}`,
		"Left out of a configured `gateway`, it is planned as an empty list\\.\"",
		"planmodifier\\.Object\\{defaultsWhenLeftOut\\(`\\{\"admins\":\\[\\],\"custom\":\\{\"secret_ref\":\\{\"name\":\"\"\\}\\},\"mode\":\"None\"\\}`\\)\\}",
		`"mode": rschema\.StringAttribute\{\s+Optional: +true,\s+Computed: +true,\s+MarkdownDescription`,
		`"github\.com/hashicorp/terraform-plugin-framework/resource/schema/booldefault"`,
		`"github\.com/hashicorp/terraform-plugin-framework/resource/schema/stringdefault"`,
	} {
		if !regexp.MustCompile(want).MatchString(code) {
			t.Errorf("generated code lacks %s", want)
		}
	}
}

func TestFollowConfigIsRefusedWithoutARule(t *testing.T) {
	t.Parallel()

	const noRule, noNestedRule = "followConfig has no rule for this attribute", "followConfig has no rule for this nested attribute"

	for name, tt := range map[string]struct{ overrides, message string }{
		"without keepStored": {"attributes: {open: {followConfig: true}}", "open: followConfig without keepStored"},
		"with plan modifiers": {
			"keepStored: true\nattributes: {open: {followConfig: true, planModifiers: []}}",
			"open: followConfig excludes planModifiers, key and keepWhole",
		},
		"with a key": {
			"keepStored: true\nattributes: {peers: {followConfig: true, key: [\"name\"]}}",
			"peers: followConfig excludes planModifiers, key and keepWhole",
		},
		"planDefault over a default": {
			"keepStored: true\nattributes: {count: {planDefault: 0}}",
			"count: planDefault needs a computed integer without a default",
		},
		"planDefault of a string": {
			"keepStored: true\nattributes: {gateway.class: {planDefault: 0}}",
			"gateway.class: planDefault needs a computed integer without a default",
		},
		"no default": {"keepStored: true\nattributes: {note: {followConfig: true}}", "note: followConfig needs a default"},
		"number":     {"keepStored: true\nattributes: {count: {followConfig: true}}", "count: " + noRule},
		"block":      {"keepStored: true\nattributes: {gateway: {followConfig: true}}", "gateway: " + noRule},
		"block with a default": {
			"keepStored: true\nattributes: {preset: {followConfig: true}}", "preset: " + noRule,
		},
		"nested true":       {"keepStored: true\nattributes: {gateway.nat: {followConfig: true}}", "gateway.nat: " + noNestedRule},
		"nested no default": {"keepStored: true\nattributes: {gateway.class: {followConfig: true}}", "gateway.class: " + noNestedRule},
		"switch in a list":  {"keepStored: true\nattributes: {peers.open: {followConfig: true}}", "peers.open: " + noNestedRule},
		"replaced": {
			"keepStored: true\nattributes: {open: {followConfig: true}}\nresource: {replace: [\"open\"]}",
			"open: validators, plan modifiers, key, keepWhole, followConfig or planDefault of an attribute the resource replaces",
		},
	} {
		definitions, overridesDir := writeFixture(t, followConfigSchema, fixtureIdentity+tt.overrides+"\n")

		_, err := generate(definitions, overridesDir, "fixture")
		if err == nil || !strings.Contains(err.Error(), tt.message) {
			t.Errorf("%s: error = %v, want one containing %q", name, err, tt.message)
		}
	}
}
