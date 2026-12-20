package main

import (
	"encoding/json"
	"os"
	"slices"
	"sort"

	"github.com/cockroachdb/errors"
	"sigs.k8s.io/yaml"
)

// node is one OpenAPI v3 schema node as the ApplicationDefinitions write it.
// Keywords outside this set are collected in unknown so the inventory can flag
// them instead of silently dropping them.
type node struct {
	Type        string          `json:"type"`
	Title       string          `json:"title"`
	Description string          `json:"description"`
	Default     json.RawMessage `json:"default"`
	Enum        []any           `json:"enum"`
	Pattern     string          `json:"pattern"`
	Format      string          `json:"format"`
	Minimum     *float64        `json:"minimum"`
	Maximum     *float64        `json:"maximum"`
	MinLength   *int64          `json:"minLength"`
	MaxLength   *int64          `json:"maxLength"`
	MinItems    *int64          `json:"minItems"`
	MaxItems    *int64          `json:"maxItems"`
	Required    []string        `json:"required"`

	Properties map[string]*node `json:"properties"`
	Items      *node            `json:"items"`
	// AdditionalProperties is the map value schema; additionalProperties: true
	// or false never occurs in the v1.8.0 definitions and is reported as unknown.
	AdditionalProperties *node   `json:"-"`
	AnyOf                []*node `json:"anyOf"`
	OneOf                []*node `json:"oneOf"`
	AllOf                []*node `json:"allOf"`
	Ref                  string  `json:"$ref"`

	PreserveUnknown bool      `json:"x-kubernetes-preserve-unknown-fields"`
	IntOrString     bool      `json:"x-kubernetes-int-or-string"`
	MapType         string    `json:"x-kubernetes-map-type"`
	Validations     []celRule `json:"x-kubernetes-validations"`

	CozyOptions        json.RawMessage `json:"x-cozystack-options"`
	CozyName           *node           `json:"x-cozystack-name"`
	CozyNoEnableSwitch bool            `json:"x-cozystack-no-enable-switch"`

	unknown []string
}

type celRule struct {
	Rule    string `json:"rule"`
	Message string `json:"message"`
}

func knownKeywords() []string {
	return []string{
		"type", "title", "description", "default", "enum", "pattern", "format",
		"minimum", "maximum", "minLength", "maxLength", "minItems", "maxItems", "required",
		"properties", "items", "additionalProperties", "anyOf", "oneOf", "allOf", "$ref",
		"x-kubernetes-preserve-unknown-fields", "x-kubernetes-int-or-string", "x-kubernetes-map-type",
		"x-kubernetes-validations", "x-cozystack-options", "x-cozystack-name", "x-cozystack-no-enable-switch",
	}
}

func (n *node) UnmarshalJSON(data []byte) error {
	type plain node

	var raw map[string]json.RawMessage

	err := json.Unmarshal(data, &raw)
	if err != nil {
		return errors.Wrap(err, "schema node is not an object")
	}

	err = json.Unmarshal(data, (*plain)(n))
	if err != nil {
		return errors.Wrap(err, "decode schema node")
	}

	if ap, ok := raw["additionalProperties"]; ok {
		err = json.Unmarshal(ap, &n.AdditionalProperties)
		if err != nil {
			n.unknown = append(n.unknown, "additionalProperties:"+string(ap))
		}
	}

	for key := range raw {
		if !slices.Contains(knownKeywords(), key) {
			n.unknown = append(n.unknown, key)
		}
	}

	sort.Strings(n.unknown)

	return nil
}

// hasDefault reports whether the node carries a schema default, which the
// aggregated apiserver materialises on every read.
func (n *node) hasDefault() bool { return len(n.Default) > 0 }

// isQuantity reports the int-or-string shape Kubernetes uses for quantities.
func (n *node) isQuantity() bool {
	return n.IntOrString || (len(n.AnyOf) == 2 && n.AnyOf[0].Type == "integer" && n.AnyOf[1].Type == "string")
}

// immutable reports a `self == oldSelf` rule; cross-field rules are returned
// separately because no attribute-level mapping exists for them.
func (n *node) immutable() bool {
	return slices.ContainsFunc(n.Validations, func(r celRule) bool { return r.Rule == "self == oldSelf" })
}

func (n *node) crossFieldRules() []celRule {
	var out []celRule

	for _, r := range n.Validations {
		if r.Rule != "self == oldSelf" {
			out = append(out, r)
		}
	}

	return out
}

func (n *node) requires(key string) bool { return slices.Contains(n.Required, key) }

func (n *node) sortedKeys() []string {
	keys := make([]string, 0, len(n.Properties))
	for k := range n.Properties {
		keys = append(keys, k)
	}

	sort.Strings(keys)

	return keys
}

// appDefinition is the part of an ApplicationDefinition the generator reads.
type appDefinition struct {
	Metadata struct {
		Name string `json:"name"`
	} `json:"metadata"`
	Spec struct {
		Application struct {
			Kind          string `json:"kind"`
			Plural        string `json:"plural"`
			OpenAPISchema string `json:"openAPISchema"`
		} `json:"application"`
		Release struct {
			Prefix string `json:"prefix"`
		} `json:"release"`
		Secrets  json.RawMessage `json:"secrets"`
		Services json.RawMessage `json:"services"`
	} `json:"spec"`

	path   string
	schema *node
}

func loadDefinition(path string) (*appDefinition, error) {
	data, err := os.ReadFile(path) //nolint:gosec // the definition path is a command-line argument by design
	if err != nil {
		return nil, errors.Wrapf(err, "read %s", path)
	}

	var def appDefinition

	err = yaml.Unmarshal(data, &def)
	if err != nil {
		return nil, errors.Wrapf(err, "decode %s", path)
	}

	def.path = path
	def.schema = &node{}

	err = json.Unmarshal([]byte(def.Spec.Application.OpenAPISchema), def.schema)
	if err != nil {
		return nil, errors.Wrapf(err, "decode openAPISchema of %s", path)
	}

	return &def, nil
}
