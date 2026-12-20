package main

import (
	"encoding/json"
	"slices"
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
	if err := json.Unmarshal([]byte(raw), n); err != nil {
		t.Fatal(err)
	}

	return n
}

func byName(attrs []*attr, name string) *attr {
	for _, a := range attrs {
		if a.Name == name {
			return a
		}
	}

	return nil
}

func TestBuildAttributesAppliesTheMappingRules(t *testing.T) {
	t.Parallel()

	root := mustSchema(t, `{"type":"object","required":["name"],"properties":{
		"replicas":{"type":"integer","default":2,"minimum":1},
		"name":{"type":"string"},
		"note":{"type":"string","enum":["b","a"]},
		"storageClass":{"type":"string","default":"","x-kubernetes-validations":[{"rule":"self == oldSelf"}]},
		"size":{"anyOf":[{"type":"integer"},{"type":"string"}],"x-kubernetes-int-or-string":true,"pattern":"^q$"},
		"affinity":{"type":"object","x-kubernetes-preserve-unknown-fields":true},
		"users":{"type":"array","default":[],"items":{"type":"object","required":["email"],"properties":{"email":{"type":"string"}}}}
	}}`)

	attrs := buildAttributes(root, buildCtx{})

	tests := []struct {
		name                         string
		kind                         string
		required, optional, computed bool
		validators                   []string
		planModifiers                []string
	}{
		{name: "replicas", kind: kindInt64, optional: true, computed: true, validators: []string{"int64validator.AtLeast(1)"}},
		{name: "name", kind: kindString, required: true},
		{name: "note", kind: kindString, optional: true, validators: []string{`stringvalidator.OneOf("a", "b")`}},
		{
			name: "storage_class", kind: kindString, optional: true, computed: true,
			planModifiers: []string{"RequiresReplaceIfConfigured"},
		},
		{
			name: "size", kind: kindString, optional: true,
			validators: []string{"stringvalidator.RegexMatches(regexp.MustCompile(`^q$`), \"must match `^q$`\")"},
		},
		{name: "affinity", kind: kindJSON, optional: true},
		{name: "users", kind: kindList, optional: true, computed: true},
	}

	for _, tt := range tests {
		got := byName(attrs, tt.name)
		if got == nil {
			t.Fatalf("attribute %s missing", tt.name)
		}

		if got.Kind != tt.kind || got.Required != tt.required || got.Optional != tt.optional || got.Computed != tt.computed {
			t.Errorf("%s: kind=%s required=%v optional=%v computed=%v, want %s %v %v %v", tt.name,
				got.Kind, got.Required, got.Optional, got.Computed, tt.kind, tt.required, tt.optional, tt.computed)
		}

		if !slices.Equal(got.Validators, tt.validators) {
			t.Errorf("%s: validators = %v, want %v", tt.name, got.Validators, tt.validators)
		}

		if !slices.Equal(got.PlanModifiers, tt.planModifiers) {
			t.Errorf("%s: plan modifiers = %v, want %v", tt.name, got.PlanModifiers, tt.planModifiers)
		}
	}

	email := byName(attrs, "users").Children[0]
	if email.Required || !email.Optional || !email.Computed || !slices.Equal(email.Validators, []string{"requiredInConfig()"}) {
		t.Errorf("users.email below an optional+computed list = %+v, want optional+computed with a required check", email)
	}
}
