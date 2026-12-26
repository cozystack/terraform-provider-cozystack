package main

import (
	"encoding/json"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
)

func TestSnake(t *testing.T) {
	t.Parallel()

	tests := map[string]string{
		"replicas":           "replicas",
		"storageClass":       "storage_class",
		"nextHopIP":          "next_hop_ip",
		"useSystemBucket":    "use_system_bucket",
		"s3AccessKey":        "s3_access_key",
		"endpointURL":        "endpoint_url",
		"TLSConfig":          "tls_config",
		"minReplicasToWrite": "min_replicas_to_write",
		"externalIPs":        "external_ips",
		"accessKeyIDKey":     "access_key_id_key",
		"volumeSizeLimitMB":  "volume_size_limit_mb",
		"deviceIDx":          "device_i_dx",
		"externalIPsAllowed": "external_ips_allowed",
	}

	for key, want := range tests {
		if got := snake(key); got != want {
			t.Errorf("snake(%q) = %q, want %q", key, got, want)
		}
	}
}

func mustSchema(t *testing.T, raw string) *node {
	t.Helper()

	n := &node{}

	err := json.Unmarshal([]byte(raw), n)
	if err != nil {
		t.Fatal(err)
	}

	return n
}

func mustBuild(t *testing.T, raw string) []*attr {
	t.Helper()

	attrs, err := buildAttributes(mustSchema(t, raw), buildCtx{})
	if err != nil {
		t.Fatal(err)
	}

	return attrs
}

func TestBuildAttributesAppliesTheMappingRules(t *testing.T) {
	t.Parallel()

	attrs := indexAttributes(mustBuild(t, `{"type":"object","required":["name","mode"],"properties":{
		"mode":{"type":"string","default":"a"},
		"replicas":{"type":"integer","default":2,"minimum":1},
		"name":{"type":"string"},
		"note":{"type":"string","enum":["b","a"]},
		"storageClass":{"type":"string","default":"","x-kubernetes-validations":[{"rule":"self == oldSelf"}]},
		"size":{"anyOf":[{"type":"integer"},{"type":"string"}],"x-kubernetes-int-or-string":true,"pattern":"^q$"},
		"affinity":{"type":"object","x-kubernetes-preserve-unknown-fields":true},
		"labels":{"type":"object","additionalProperties":{"type":"string"}},
		"users":{"type":"array","default":[],"items":{"type":"object","required":["email","role"],"properties":{"email":{"type":"string"},"nick":{"type":"string"},"role":{"type":"string","default":"r"}}}},
		"ratios":{"type":"array","items":{"type":"number"}},
		"flags":{"type":"object","additionalProperties":{"type":"boolean"}},
		"empty":{"type":"object","properties":{}},
		"plain":{"type":"object","properties":{"x":{"type":"string"}}},
		"quantity":{"x-kubernetes-int-or-string":true}
	}}`))

	tests := []struct {
		path                         string
		name                         string
		kind                         string
		elem                         string
		required, optional, computed bool
		validators                   []string
		planModifiers                []string
	}{
		{path: "replicas", name: "replicas", kind: kindInt64, optional: true, computed: true, validators: []string{"int64validator.AtLeast(1)"}},
		{path: "name", name: "name", kind: kindString, required: true},
		{path: "mode", name: "mode", kind: kindString, optional: true, computed: true},
		{path: "note", name: "note", kind: kindString, optional: true, validators: []string{`stringvalidator.OneOf("a", "b")`}},
		{
			path: "storageClass", name: "storage_class", kind: kindString, optional: true, computed: true,
			planModifiers: []string{"stringplanmodifier.RequiresReplaceIfConfigured()"},
		},
		{
			path: "size", name: "size", kind: kindString, optional: true,
			validators: []string{"stringvalidator.RegexMatches(regexp.MustCompile(`^q$`), \"must match `^q$`\")"},
		},
		{path: "affinity", name: "affinity", kind: kindJSON, optional: true},
		{path: "labels", name: "labels", kind: kindMap, elem: kindString, optional: true},
		{path: "users", name: "users", kind: kindList, optional: true, computed: true},
		{path: "users.email", name: "email", kind: kindString, optional: true, computed: true, validators: []string{"requiredInConfig()"}},
		{path: "users.nick", name: "nick", kind: kindString, optional: true, computed: true},
		{path: "users.role", name: "role", kind: kindString, optional: true, computed: true},
		{path: "ratios", name: "ratios", kind: kindList, elem: kindNumber, optional: true},
		{path: "flags", name: "flags", kind: kindMap, elem: kindBool, optional: true},
		{path: "empty", name: "empty", kind: kindObject, optional: true},
		{path: "plain", name: "plain", kind: kindObject, optional: true},
		{path: "plain.x", name: "x", kind: kindString, optional: true},
		{path: "quantity", name: "quantity", kind: kindString, optional: true},
	}

	if len(attrs) != len(tests) {
		t.Errorf("built %d attributes, want %d", len(attrs), len(tests))
	}

	for _, tt := range tests {
		got, ok := attrs[tt.path]
		if !ok {
			t.Errorf("attribute %s missing", tt.path)

			continue
		}

		if got.Name != tt.name || got.Kind != tt.kind || got.Elem != tt.elem || got.Required != tt.required ||
			got.Optional != tt.optional || got.Computed != tt.computed {
			t.Errorf("%s: name=%s kind=%s elem=%s required=%v optional=%v computed=%v, want %s %s %s %v %v %v", tt.path,
				got.Name, got.Kind, got.Elem, got.Required, got.Optional, got.Computed,
				tt.name, tt.kind, tt.elem, tt.required, tt.optional, tt.computed)
		}

		if !slices.Equal(got.Validators, tt.validators) {
			t.Errorf("%s: validators = %v, want %v", tt.path, got.Validators, tt.validators)
		}

		if !slices.Equal(got.PlanModifiers, tt.planModifiers) {
			t.Errorf("%s: plan modifiers = %v, want %v", tt.path, got.PlanModifiers, tt.planModifiers)
		}
	}
}

func TestBuildAttributesEmitsWhatTheSchemaPins(t *testing.T) {
	t.Parallel()

	attrs := indexAttributes(mustBuild(t, `{"type":"object","properties":{
		"atLeast":{"type":"string","minLength":1},
		"atMost":{"type":"string","maxLength":3},
		"between":{"type":"string","minLength":1,"maxLength":3},
		"quantity":{"anyOf":[{"type":"integer"},{"type":"string"}],"x-kubernetes-int-or-string":true,"pattern":`+
		strconv.Quote(quantityPattern)+`},
		"intEnum":{"type":"integer","enum":[1,3]},
		"bigIntEnum":{"type":"integer","enum":[1000000,2]},
		"numericStringEnum":{"type":"string","enum":[1000000]},
		"intMax":{"type":"integer","maximum":5},
		"intBetween":{"type":"integer","minimum":1,"maximum":5},
		"numberMin":{"type":"number","minimum":0.5},
		"numberMax":{"type":"number","maximum":2},
		"listMin":{"type":"array","minItems":1,"items":{"type":"string"}},
		"listMax":{"type":"array","maxItems":2,"items":{"type":"string"}},
		"listEnum":{"type":"array","items":{"type":"string","enum":["a"]}},
		"mapPattern":{"type":"object","additionalProperties":{"type":"string","pattern":"^v$"}},
		"intFixed":{"type":"integer","x-kubernetes-validations":[{"rule":"self == oldSelf"}]},
		"objectFixed":{"type":"object","x-kubernetes-validations":[{"rule":"self == oldSelf"}],"properties":{"a":{"type":"string"}}},
		"listFixed":{"type":"array","x-kubernetes-validations":[{"rule":"self == oldSelf"}],"items":{"type":"string"}},
		"stringFixed":{"type":"string","x-kubernetes-validations":[{"rule":"self == oldSelf"}]},
		"boolFixed":{"type":"boolean","x-kubernetes-validations":[{"rule":"self == oldSelf"}]},
		"numberFixed":{"type":"number","x-kubernetes-validations":[{"rule":"self == oldSelf"}]},
		"mapFixed":{"type":"object","x-kubernetes-validations":[{"rule":"self == oldSelf"}],"additionalProperties":{"type":"string"}},
		"jsonFixed":{"type":"object","x-kubernetes-preserve-unknown-fields":true,"x-kubernetes-validations":[{"rule":"self == oldSelf"}]},
		"stringEnum":{"type":"string","enum":["b","a"]},
		"pattern":{"type":"string","pattern":"^p$"},
		"intMin":{"type":"integer","minimum":1},
		"numberBetween":{"type":"number","minimum":0.5,"maximum":2},
		"quantities":{"type":"array","items":{"anyOf":[{"type":"integer"},{"type":"string"}],"x-kubernetes-int-or-string":true,"pattern":`+
		strconv.Quote(quantityPattern)+`}}
	}}`))

	tests := map[string]struct{ validators, planModifiers []string }{
		"atLeast":           {validators: []string{"stringvalidator.LengthAtLeast(1)"}},
		"atMost":            {validators: []string{"stringvalidator.LengthAtMost(3)"}},
		"between":           {validators: []string{"stringvalidator.LengthBetween(1, 3)"}},
		"quantity":          {validators: []string{`stringvalidator.RegexMatches(quantityRegexp, "must be a Kubernetes quantity")`}},
		"intEnum":           {validators: []string{"int64validator.OneOf(1, 3)"}},
		"bigIntEnum":        {validators: []string{"int64validator.OneOf(1000000, 2)"}},
		"numericStringEnum": {validators: []string{`stringvalidator.OneOf("1000000")`}},
		"intMax":            {validators: []string{"int64validator.AtMost(5)"}},
		"intBetween":        {validators: []string{"int64validator.Between(1, 5)"}},
		"numberMin":         {validators: []string{"float64validator.AtLeast(0.5)"}},
		"numberMax":         {validators: []string{"float64validator.AtMost(2)"}},
		"listMin":           {validators: []string{"listvalidator.SizeAtLeast(1)"}},
		"listMax":           {validators: []string{"listvalidator.SizeAtMost(2)"}},
		"listEnum":          {validators: []string{"listvalidator.NoNullValues()", `listvalidator.ValueStringsAre(stringvalidator.OneOf("a"))`}},
		"mapPattern":        {validators: []string{"mapvalidator.NoNullValues()", "mapvalidator.ValueStringsAre(stringvalidator.RegexMatches(regexp.MustCompile(`^v$`), \"must match `^v$`\"))"}},
		"intFixed":          {planModifiers: []string{"int64planmodifier.RequiresReplaceIfConfigured()"}},
		"objectFixed":       {planModifiers: []string{"objectplanmodifier.RequiresReplaceIfConfigured()"}},
		"listFixed":         {planModifiers: []string{"listplanmodifier.RequiresReplaceIfConfigured()"}},
		"stringFixed":       {planModifiers: []string{"stringplanmodifier.RequiresReplaceIfConfigured()"}},
		"boolFixed":         {planModifiers: []string{"boolplanmodifier.RequiresReplaceIfConfigured()"}},
		"numberFixed":       {planModifiers: []string{"float64planmodifier.RequiresReplaceIfConfigured()"}},
		"mapFixed":          {planModifiers: []string{"mapplanmodifier.RequiresReplaceIfConfigured()"}},
		"jsonFixed":         {planModifiers: []string{"stringplanmodifier.RequiresReplaceIfConfigured()"}},
		"stringEnum":        {validators: []string{`stringvalidator.OneOf("a", "b")`}},
		"pattern":           {validators: []string{"stringvalidator.RegexMatches(regexp.MustCompile(`^p$`), \"must match `^p$`\")"}},
		"intMin":            {validators: []string{"int64validator.AtLeast(1)"}},
		"numberBetween":     {validators: []string{"float64validator.Between(0.5, 2)"}},
		"quantities": {validators: []string{
			"listvalidator.NoNullValues()",
			`listvalidator.ValueStringsAre(stringvalidator.RegexMatches(quantityRegexp, "must be a Kubernetes quantity"))`,
		}},
	}

	for path, tt := range tests {
		got := attrs[path]
		if !slices.Equal(got.Validators, tt.validators) {
			t.Errorf("%s: validators = %v, want %v", path, got.Validators, tt.validators)
		}

		if !slices.Equal(got.PlanModifiers, tt.planModifiers) {
			t.Errorf("%s: plan modifiers = %v, want %v", path, got.PlanModifiers, tt.planModifiers)
		}
	}
}

func TestDescribeStatesPathEnumAndDefault(t *testing.T) {
	t.Parallel()

	attrs := indexAttributes(mustBuild(t, `{"type":"object","properties":{
		"version":{"type":"string","description":"Major version. Picked once.","default":"v8","enum":["v8","v7"]},
		"storageClass":{"type":"string","default":""},
		"tls":{"type":"object","default":{},"properties":{"enabled":{"type":"boolean"}}},
		"bus":{"type":"string","description":"Disk bus type (e.g. `+"`virtio`"+`). Next sentence."},
		"module":{"type":"string","description":"Module name, e.g. `+"`nvidia`"+`. Next sentence."},
		"mirrors":{"type":"string","description":"Mirrors in `+"`a. B`"+` form [see. Notes] and so on... Then. Next."},
		"unfinished":{"type":"string","description":"Volume size"},
		"numbered":{"type":"string","description":"Sizes like 1. small apply. Next."},
		"eg":{"type":"string","description":"Use a name, e.g. Foo. Next."},
		"ie":{"type":"string","description":"The pool, i.e. Bar. Next."},
		"etc":{"type":"string","description":"Tags, labels etc. Then more. Next."},
		"vs":{"type":"string","description":"Pick one vs. Other. Next."},
		"listDefault":{"type":"array","default":[],"items":{"type":"string"}},
		"unbalanced":{"type":"string","description":"Values 1) and 2) apply. Next."},
		"unspaced":{"type":"string","description":"Reads config.YAML files. Next."},
		"leading":{"type":"string","description":". Leading dot. Next."},
		"bigEnum":{"type":"integer","enum":[1000000],"default":1000000}
	}}`))

	tests := map[string]string{
		"version":      "Major version. Written to `version`; one of `v8`, `v7`. The chart default is `v8`.",
		"storageClass": "Written to `storageClass`. The chart default is an empty string.",
		"tls":          "Written to `tls`.",
		"tls.enabled":  "Written to `tls.enabled`.",
		"bus":          "Disk bus type (e.g. `virtio`). Written to `bus`.",
		"module":       "Module name, e.g. `nvidia`. Written to `module`.",
		"mirrors":      "Mirrors in `a. B` form [see. Notes] and so on... Then. Written to `mirrors`.",
		"unfinished":   "Volume size. Written to `unfinished`.",
		"numbered":     "Sizes like 1. small apply. Written to `numbered`.",
		"eg":           "Use a name, e.g. Foo. Written to `eg`.",
		"ie":           "The pool, i.e. Bar. Written to `ie`.",
		"etc":          "Tags, labels etc. Then more. Written to `etc`.",
		"vs":           "Pick one vs. Other. Written to `vs`.",
		"listDefault":  "Written to `listDefault`.",
		"unbalanced":   "Values 1) and 2) apply. Written to `unbalanced`.",
		"unspaced":     "Reads config.YAML files. Written to `unspaced`.",
		"leading":      ". Written to `leading`.",
		"bigEnum":      "Written to `bigEnum`; one of `1000000`. The chart default is `1000000`.",
	}

	for path, want := range tests {
		if got := attrs[path].Description; got != want {
			t.Errorf("%s: description = %q, want %q", path, got, want)
		}
	}
}

func TestBuildAttributesRejectsUnmappedConstructs(t *testing.T) {
	t.Parallel()

	tests := map[string]struct{ schema, message string }{
		"unknown keyword": {
			`{"type":"object","properties":{"a":{"type":"string","oneOf":[]}}}`, "unsupported schema keywords oneOf",
		},
		"unknown keywords": {
			`{"type":"object","properties":{"a":{"type":"string","oneOf":[],"allOf":[],"not":{}}}}`, "unsupported schema keywords allOf, not, oneOf",
		},
		"enum on an array": {
			`{"type":"object","properties":{"a":{"type":"array","enum":[["x"]],"items":{"type":"string"}}}}`,
			"a: enum on a list attribute has no mapping",
		},
		"anyOf beyond quantity": {
			`{"type":"object","properties":{"a":{"type":"string","anyOf":[{"type":"string"},{"type":"boolean"}]}}}`,
			"a: anyOf or x-kubernetes-int-or-string other than a bare int-or-string has no mapping",
		},
		"constrained anyOf branch": {
			`{"type":"object","properties":{"a":{"anyOf":[{"type":"integer","minimum":1},{"type":"string","pattern":"^x$"}],"x-kubernetes-int-or-string":true}}}`,
			"a: anyOf or x-kubernetes-int-or-string other than a bare int-or-string has no mapping",
		},
		"bounded integer elements": {
			`{"type":"object","properties":{"a":{"type":"array","items":{"type":"integer","minimum":1,"maximum":5}}}}`,
			"a: maximum, minimum on a collection element has no mapping",
		},
		"integer element enum": {
			`{"type":"object","properties":{"a":{"type":"array","items":{"type":"integer","enum":[1,2]}}}}`,
			"a: enum on a collection element has no mapping",
		},
		"boolean element enum": {
			`{"type":"object","properties":{"a":{"type":"object","additionalProperties":{"type":"boolean","enum":[true]}}}}`,
			"a: enum on a collection element has no mapping",
		},
		"constrained element anyOf": {
			`{"type":"object","properties":{"a":{"type":"array","items":{"anyOf":[{"type":"integer","minimum":1},{"type":"string"}],"x-kubernetes-int-or-string":true}}}}`,
			"a: anyOf or x-kubernetes-int-or-string other than a bare int-or-string on a collection element has no mapping",
		},
		"free-form element with typed properties": {
			`{"type":"object","properties":{"a":{"type":"array","items":{"type":"object","x-kubernetes-preserve-unknown-fields":true,"properties":{"b":{"type":"string"}}}}}}`,
			"a: x-kubernetes-preserve-unknown-fields beside typed properties on a collection element has no mapping",
		},
		"free-form map value with typed properties": {
			`{"type":"object","properties":{"a":{"type":"object","additionalProperties":{"type":"object","x-kubernetes-preserve-unknown-fields":true,"properties":{"b":{"type":"string"}}}}}}`,
			"a: x-kubernetes-preserve-unknown-fields beside typed properties on a collection element has no mapping",
		},
		"required on a free-form object": {
			`{"type":"object","properties":{"a":{"type":"object","x-kubernetes-preserve-unknown-fields":true,"required":["b"]}}}`,
			"a: required without properties has no mapping",
		},
		"required on a map": {
			`{"type":"object","properties":{"a":{"type":"object","required":["b"],"additionalProperties":{"type":"string"}}}}`,
			"a: required without properties has no mapping",
		},
		"undeclared required key": {
			`{"type":"object","properties":{"a":{"type":"object","required":["c"],"properties":{"b":{"type":"string"}}}}}`,
			"a: required c that is not a property has no mapping",
		},
		"int-or-string with a boolean branch": {
			`{"type":"object","properties":{"a":{"anyOf":[{"type":"boolean"}],"x-kubernetes-int-or-string":true}}}`,
			"a: anyOf or x-kubernetes-int-or-string other than a bare int-or-string has no mapping",
		},
		"properties on a string": {
			`{"type":"object","properties":{"a":{"type":"string","properties":{"b":{"type":"string"}}}}}`,
			"a: properties, additionalProperties, required or x-kubernetes-preserve-unknown-fields outside an object has no mapping",
		},
		"preserve-unknown-fields on a string": {
			`{"type":"object","properties":{"a":{"type":"string","x-kubernetes-preserve-unknown-fields":true}}}`,
			"a: properties, additionalProperties, required or x-kubernetes-preserve-unknown-fields outside an object has no mapping",
		},
		"additionalProperties on a string": {
			`{"type":"object","properties":{"a":{"type":"string","additionalProperties":{"type":"string"}}}}`,
			"a: properties, additionalProperties, required or x-kubernetes-preserve-unknown-fields outside an object has no mapping",
		},
		"items on a string": {
			`{"type":"object","properties":{"a":{"type":"string","items":{"type":"string"}}}}`,
			"a: items outside an array has no mapping",
		},
		"name schema below the root": {
			`{"type":"object","properties":{"a":{"type":"string","x-cozystack-name":{"type":"string","maxLength":3}}}}`,
			"a: x-cozystack-name below the root has no mapping",
		},
		"unknown keyword inside the name schema": {
			`{"type":"object","x-cozystack-name":{"type":"string","format":"x"},"properties":{"a":{"type":"string"}}}`,
			"unsupported schema keywords format",
		},
		"anyOf of other bare types": {
			`{"type":"object","properties":{"a":{"anyOf":[{"type":"boolean"},{"type":"string"}],"x-kubernetes-int-or-string":true}}}`,
			"a: anyOf or x-kubernetes-int-or-string other than a bare int-or-string has no mapping",
		},
		"typed int-or-string": {
			`{"type":"object","properties":{"a":{"type":"string","x-kubernetes-int-or-string":true}}}`,
			"a: anyOf or x-kubernetes-int-or-string other than a bare int-or-string has no mapping",
		},
		"free-form map": {
			`{"type":"object","properties":{"a":{"type":"object","x-kubernetes-preserve-unknown-fields":true,"additionalProperties":{"type":"string"}}}}`,
			"a: x-kubernetes-preserve-unknown-fields beside typed properties has no mapping",
		},
		"name schema on an element": {
			`{"type":"object","properties":{"a":{"type":"array","items":{"type":"string","x-cozystack-name":{"type":"string"}}}}}`,
			"a: x-cozystack-name below the root on a collection element has no mapping",
		},
		"node that is not an object": {
			`{"type":"object","properties":{"a":"string"}}`, "schema node is not an object",
		},
		"fractional integer maximum": {
			`{"type":"object","properties":{"a":{"type":"integer","maximum":-0.5}}}`,
			"a: a fractional bound on an integer has no mapping",
		},
		"properties beside additionalProperties": {
			`{"type":"object","properties":{"a":{"type":"object","properties":{"b":{"type":"string"}},"additionalProperties":{"type":"string"}}}}`,
			"a: properties beside additionalProperties has no mapping",
		},
		"list element default": {
			`{"type":"object","properties":{"a":{"type":"array","items":{"type":"string","default":"x"}}}}`,
			"a: a default on a collection element has no mapping",
		},
		"map value default": {
			`{"type":"object","properties":{"a":{"type":"object","additionalProperties":{"type":"object","default":{},"properties":{"b":{"type":"string"}}}}}}`,
			"a: a default on a collection element has no mapping",
		},
		"fractional integer enum": {
			`{"type":"object","properties":{"a":{"type":"integer","enum":[1,1.5]}}}`,
			"a: an enum value that is not an integer on an integer has no mapping",
		},
		"string in an integer enum": {
			`{"type":"object","properties":{"a":{"type":"integer","enum":["1"]}}}`,
			"a: an enum value that is not an integer on an integer has no mapping",
		},
		"fractional integer bound": {
			`{"type":"object","properties":{"a":{"type":"integer","minimum":0.5}}}`,
			"a: a fractional bound on an integer has no mapping",
		},
		"typed and free-form": {
			`{"type":"object","properties":{"a":{"type":"object","x-kubernetes-preserve-unknown-fields":true,"properties":{"b":{"type":"string"}}}}}`,
			"a: x-kubernetes-preserve-unknown-fields beside typed properties has no mapping",
		},
		"list without item schema": {
			`{"type":"object","properties":{"a":{"type":"array"}}}`, "a: collection without an item schema",
		},
		"list of lists": {
			`{"type":"object","properties":{"a":{"type":"array","items":{"type":"array","items":{"type":"string"}}}}}`,
			`a: unsupported item type "array"`,
		},
		"list of maps": {
			`{"type":"object","properties":{"a":{"type":"array","items":{"type":"object","additionalProperties":{"type":"string"}}}}}`,
			"a: a collection of maps has no mapping",
		},
		"map of maps": {
			`{"type":"object","properties":{"a":{"type":"object","additionalProperties":{"type":"object","additionalProperties":{"type":"string"}}}}}`,
			"a: a collection of maps has no mapping",
		},
		"boolean additionalProperties": {
			`{"type":"object","properties":{"a":{"type":"object","additionalProperties":true}}}`,
			"additionalProperties true is not a schema",
		},
		"node without a type": {
			`{"type":"object","properties":{"a":{"description":"untyped"}}}`, "a: node without a type",
		},
		"constraint the kind ignores": {
			`{"type":"object","properties":{"a":{"type":"integer","pattern":"^1$"}}}`,
			"a: pattern on a int64 attribute has no mapping",
		},
		"constraint on a free-form object": {
			`{"type":"object","properties":{"a":{"type":"object","x-kubernetes-preserve-unknown-fields":true,"maxLength":3}}}`,
			"a: maxLength on a json attribute has no mapping",
		},
	}

	for name, tt := range tests {
		n := &node{}

		err := json.Unmarshal([]byte(tt.schema), n)
		if err == nil {
			_, err = buildRoot(n)
		}

		if err == nil || !strings.Contains(err.Error(), tt.message) {
			t.Errorf("%s: error = %v, want one containing %q", name, err, tt.message)
		}
	}
}

func TestBuildRootRejectsRootConstraints(t *testing.T) {
	t.Parallel()

	const (
		valueKeywords = "root: a default, preserve-unknown-fields, CEL rule, anyOf or constraint on the root has no mapping"
		notAnObject   = "root: a type other than object, or additionalProperties, on the root has no mapping"
	)

	for name, tt := range map[string]struct{ schema, message string }{
		"CEL rule": {`{"type":"object","x-kubernetes-validations":[{"rule":"has(self.a)"}],"properties":{"a":{"type":"string"}}}`, valueKeywords},
		"pattern":  {`{"type":"object","pattern":"^x$","properties":{"a":{"type":"string"}}}`, valueKeywords},
		"default":  {`{"type":"object","default":{},"properties":{"a":{"type":"string"}}}`, valueKeywords},
		"preserve": {`{"type":"object","x-kubernetes-preserve-unknown-fields":true}`, valueKeywords},
		"anyOf": {
			`{"type":"object","anyOf":[{"type":"object"}],"properties":{"a":{"type":"string"}}}`,
			"root: anyOf or x-kubernetes-int-or-string other than a bare int-or-string; " +
				"a default, preserve-unknown-fields, CEL rule, anyOf or constraint on the root has no mapping",
		},
		"undeclared key":     {`{"type":"object","required":["b"],"properties":{"a":{"type":"string"}}}`, "root: required b that is not a property has no mapping"},
		"string root":        {`{"type":"string"}`, notAnObject},
		"array root":         {`{"type":"array","items":{"type":"string"}}`, notAnObject},
		"map root":           {`{"type":"object","additionalProperties":{"type":"string"}}`, notAnObject},
		"int-or-string root": {`{"x-kubernetes-int-or-string":true}`, notAnObject},
	} {
		_, err := buildRoot(mustSchema(t, tt.schema))
		if err == nil || err.Error() != tt.message {
			t.Errorf("%s: error = %v, want %q", name, err, tt.message)
		}
	}

	attrs, err := buildRoot(mustSchema(t, `{"type":"object","x-cozystack-name":{"type":"string","maxLength":3},
		"properties":{"a":{"type":"string"}}}`))
	if err != nil || len(attrs) != 1 {
		t.Errorf("a root naming its objects: attrs %v, error %v", attrs, err)
	}
}

func TestElementRulesBecomeCollectionRules(t *testing.T) {
	t.Parallel()

	attrs := indexAttributes(mustBuild(t, `{"type":"object","properties":{
		"names":{"type":"array","items":{"type":"string","x-kubernetes-validations":[{"rule":"self.size() > 1"}]}},
		"pools":{"type":"array","items":{"type":"object","x-kubernetes-validations":[{"rule":"has(self.b) || has(self.c)"}],
			"properties":{"b":{"type":"string"},"c":{"type":"string"}}}},
		"labels":{"type":"object","additionalProperties":{"type":"string","x-kubernetes-validations":[{"rule":"self == oldSelf"}]}}
	}}`))

	tests := map[string][]string{
		"names":  {"element: self.size() > 1"},
		"pools":  {"element: has(self.b) || has(self.c)"},
		"labels": {"element: self == oldSelf"},
	}

	for path, want := range tests {
		if got := attrs[path].CrossFieldRules; !slices.Equal(got, want) {
			t.Errorf("%s: rules = %v, want %v", path, got, want)
		}
	}
}

func TestBuildAttributesMapsNumberBounds(t *testing.T) {
	t.Parallel()

	attrs := indexAttributes(mustBuild(t, `{"type":"object","properties":{
		"ratio":{"type":"number","minimum":0.5,"maximum":2}
	}}`))

	if got, want := attrs["ratio"].Validators, []string{"float64validator.Between(0.5, 2)"}; !slices.Equal(got, want) {
		t.Errorf("ratio validators = %v, want %v", got, want)
	}
}

func TestDefinitionsHoldOnlyComputedBelowOptionalComputed(t *testing.T) {
	t.Parallel()

	paths, err := filepath.Glob("definitions/*/*.yaml")
	if err != nil || len(paths) == 0 {
		t.Fatalf("no definitions found: %v", err)
	}

	var blocks int

	for _, path := range paths {
		def, err := loadDefinition(path)
		if err != nil {
			t.Fatal(err)
		}

		attrs, err := buildRoot(def.schema)
		if err != nil {
			t.Fatal(err)
		}

		for _, field := range indexAttributes(attrs) {
			if field.Children == nil || !field.Optional || !field.Computed {
				continue
			}

			blocks++

			for childPath, child := range indexAttributes(field.Children) {
				if !child.Computed {
					t.Errorf("%s: %s is not computed below optional computed %s", path, childPath, field.SpecPath)
				}
			}
		}
	}

	if blocks == 0 {
		t.Error("no optional computed nested attribute found; the walk checked nothing")
	}
}

func TestQuantityPatternIsTheOneTheDefinitionsPin(t *testing.T) {
	t.Parallel()

	paths, err := filepath.Glob("definitions/*/*.yaml")
	if err != nil || len(paths) == 0 {
		t.Fatalf("no definitions found: %v", err)
	}

	var (
		found bool
		walk  func(path string, n *node)
	)

	walk = func(path string, n *node) {
		if n == nil {
			return
		}

		if n.IntOrString && n.Pattern != "" {
			found = true

			if n.Pattern != quantityPattern {
				t.Errorf("%s: int-or-string pattern %s, want %s", path, n.Pattern, quantityPattern)
			}
		}

		for key, child := range n.Properties {
			walk(path+"."+key, child)
		}

		walk(path+"[]", n.Items)
		walk(path+"{}", n.AdditionalProperties)
	}

	for _, path := range paths {
		def, err := loadDefinition(path)
		if err != nil {
			t.Fatal(err)
		}

		walk(path+": ", def.schema)
	}

	if !found {
		t.Error("no int-or-string pattern found; the walk checked nothing")
	}
}

func TestPruneDropsSkippedSubtrees(t *testing.T) {
	t.Parallel()

	attrs := prune(mustBuild(t, `{"type":"object","properties":{
		"a":{"type":"string"},
		"b":{"type":"object","properties":{"c":{"type":"string"},"d":{"type":"string"}}}
	}}`), []string{"a", "b.c"})

	got := make([]string, 0, len(attrs))
	for path := range indexAttributes(attrs) {
		got = append(got, path)
	}

	slices.Sort(got)

	if want := []string{"b", "b.d"}; !slices.Equal(got, want) {
		t.Errorf("kept %v, want %v", got, want)
	}
}

func TestGoRaw(t *testing.T) {
	t.Parallel()

	for in, want := range map[string]string{"^a$": "`^a$`", "a`b": `"a` + "`" + `b"`} {
		if got := goRaw(in); got != want {
			t.Errorf("goRaw(%q) = %s, want %s", in, got, want)
		}
	}
}

func TestGoName(t *testing.T) {
	t.Parallel()

	for suffix, want := range map[string]string{"redis": "Redis", "kubernetes_nodes": "KubernetesNodes", "vpc": "Vpc"} {
		if got := goName(suffix); got != want {
			t.Errorf("goName(%q) = %q, want %q", suffix, got, want)
		}
	}
}

func TestPropertyRulesOtherThanImmutabilityAreRecorded(t *testing.T) {
	t.Parallel()

	attrs := indexAttributes(mustBuild(t, `{"type":"object","properties":{
		"floor":{"type":"integer","x-kubernetes-validations":[{"rule":"self >= oldSelf"}]},
		"tls":{"type":"object","properties":{"key":{"type":"string","x-kubernetes-validations":[{"rule":"self != ''"}]}}}
	}}`))

	tests := map[string][]string{"floor": {"self >= oldSelf"}, "tls": nil, "tls.key": {"self != ''"}}

	for path, want := range tests {
		if got := attrs[path]; !slices.Equal(got.CrossFieldRules, want) || len(got.PlanModifiers) != 0 {
			t.Errorf("%s: rules = %v, plan modifiers = %v, want rules %v and no plan modifiers", path, got.CrossFieldRules, got.PlanModifiers, want)
		}
	}
}

func TestElementTypes(t *testing.T) {
	t.Parallel()

	tests := map[string]string{
		kindString: "types.StringType", kindInt64: "types.Int64Type", kindBool: "types.BoolType",
		kindNumber: "types.Float64Type", kindJSON: "jsontypes.NormalizedType{}",
	}

	for kind, want := range tests {
		if got := elemType(kind); got != want {
			t.Errorf("elemType(%s) = %s, want %s", kind, got, want)
		}
	}
}
