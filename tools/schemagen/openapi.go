package main

import (
	"bytes"
	"encoding/json"
	"os"
	"reflect"
	"slices"
	"sort"
	"strings"

	"github.com/cockroachdb/errors"
	"sigs.k8s.io/yaml"
)

type node struct {
	Type        string          `json:"type"`
	Description string          `json:"description"`
	Default     json.RawMessage `json:"default"`
	Enum        []any           `json:"enum"`
	Pattern     string          `json:"pattern"`
	Minimum     *float64        `json:"minimum"`
	Maximum     *float64        `json:"maximum"`
	MinLength   *int64          `json:"minLength"`
	MaxLength   *int64          `json:"maxLength"`
	MinItems    *int64          `json:"minItems"`
	MaxItems    *int64          `json:"maxItems"`
	Required    []string        `json:"required"`

	Properties map[string]*node `json:"properties"`
	Items      *node            `json:"items"`
	// AdditionalProperties is the value schema of a map; the boolean form is
	// rejected because the definitions never use it.
	AdditionalProperties *node   `json:"-"`
	AnyOf                []*node `json:"anyOf"`

	PreserveUnknown bool      `json:"x-kubernetes-preserve-unknown-fields"`
	IntOrString     bool      `json:"x-kubernetes-int-or-string"`
	Validations     []celRule `json:"x-kubernetes-validations"`

	// CozyName is the schema of the object name a Cozystack definition
	// declares on its root; the API enforces it on create.
	CozyName *node `json:"x-cozystack-name"`
}

type celRule struct {
	Rule string `json:"rule"`
}

// annotations only describe or present a node, so they are safe to ignore
// wherever they appear.
func annotations() []string {
	return []string{"title", "description", "x-kubernetes-map-type", "x-cozystack-options", "x-cozystack-no-enable-switch"}
}

func knownKeywords() []string {
	return append(annotations(),
		"type", "default", "enum", "pattern",
		"minimum", "maximum", "minLength", "maxLength", "minItems", "maxItems", "required",
		"properties", "items", "additionalProperties", "anyOf",
		"x-kubernetes-preserve-unknown-fields", "x-kubernetes-int-or-string", "x-kubernetes-validations",
		"x-cozystack-name",
	)
}

func (n *node) UnmarshalJSON(data []byte) error {
	type plain node

	var raw map[string]json.RawMessage

	err := json.Unmarshal(data, &raw)
	if err != nil {
		return errors.Wrap(err, "schema node is not an object")
	}

	var unknown []string

	for key := range raw {
		if !slices.Contains(knownKeywords(), key) {
			unknown = append(unknown, key)
		}
	}

	if len(unknown) > 0 {
		sort.Strings(unknown)

		return errors.Newf("unsupported schema keywords %s", strings.Join(unknown, ", "))
	}

	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.UseNumber()

	err = decoder.Decode((*plain)(n))
	if err != nil {
		return errors.Wrap(err, "decode schema node")
	}

	if ap, ok := raw["additionalProperties"]; ok {
		err = json.Unmarshal(ap, &n.AdditionalProperties)
		if err != nil {
			return errors.Wrapf(err, "additionalProperties %s is not a schema", ap)
		}
	}

	return nil
}

// hasDefault reports whether the node carries a schema default, which the
// aggregated apiserver materialises on every read.
func (n *node) hasDefault() bool { return len(n.Default) > 0 }

const (
	roleProperty = "property"
	roleElement  = "collection element"
	roleRoot     = "root"
)

func (n *node) shapeProblems(role string) []string {
	out := n.structureProblems()

	if (len(n.AnyOf) > 0 || n.IntOrString) && !n.isQuantity() {
		out = append(out, "anyOf or x-kubernetes-int-or-string other than a bare int-or-string")
	}

	if role != roleRoot && n.CozyName != nil {
		out = append(out, "x-cozystack-name below the root")
	}

	if role == roleRoot && (n.Type != "object" || n.AdditionalProperties != nil) {
		out = append(out, "a type other than object, or additionalProperties, on the root")
	}

	if role == roleElement && n.hasDefault() {
		out = append(out, "a default")
	}

	if role == roleRoot && n.rootCarriesValueKeywords() {
		out = append(out, "a default, preserve-unknown-fields, CEL rule, anyOf or constraint on the root")
	}

	return out
}

func (n *node) structureProblems() []string {
	var out []string

	if n.Type != "object" && (n.Properties != nil || n.AdditionalProperties != nil || n.Required != nil || n.PreserveUnknown) {
		out = append(out, "properties, additionalProperties, required or x-kubernetes-preserve-unknown-fields outside an object")
	}

	if n.Type != "array" && n.Items != nil {
		out = append(out, "items outside an array")
	}

	if len(n.Properties) > 0 && n.AdditionalProperties != nil {
		out = append(out, "properties beside additionalProperties")
	}

	if n.PreserveUnknown && (len(n.Properties) > 0 || n.AdditionalProperties != nil) {
		out = append(out, "x-kubernetes-preserve-unknown-fields beside typed properties")
	}

	return append(out, n.requiredProblems()...)
}

func (n *node) requiredProblems() []string {
	if n.Required == nil {
		return nil
	}

	if len(n.Properties) == 0 {
		return []string{"required without properties"}
	}

	var out []string

	for _, key := range n.Required {
		if n.Properties[key] == nil {
			out = append(out, "required "+key+" that is not a property")
		}
	}

	return out
}

func (n *node) rootCarriesValueKeywords() bool {
	return n.hasDefault() || n.PreserveUnknown || len(n.Validations) > 0 || len(n.AnyOf) > 0 ||
		len(unsupportedConstraints(kindObject, n)) > 0
}

func (n *node) isQuantity() bool {
	if n.Type != "" {
		return false
	}

	if len(n.AnyOf) == 0 {
		return n.IntOrString
	}

	if len(n.AnyOf) != 2 {
		return false
	}

	types := []string{n.AnyOf[0].Type, n.AnyOf[1].Type}
	slices.Sort(types)

	for _, branch := range n.AnyOf {
		if !reflect.DeepEqual(*branch, node{Type: branch.Type}) {
			return false
		}
	}

	return slices.Equal(types, []string{"integer", "string"})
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

type appDefinition struct {
	Spec struct {
		Application struct {
			Kind          string `json:"kind"`
			OpenAPISchema string `json:"openAPISchema"`
		} `json:"application"`
	} `json:"spec"`

	schema *node
}

func loadDefinition(path string) (*appDefinition, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, errors.Wrapf(err, "read %s", path)
	}

	var def appDefinition

	err = yaml.Unmarshal(data, &def)
	if err != nil {
		return nil, errors.Wrapf(err, "decode %s", path)
	}

	def.schema = &node{}

	err = json.Unmarshal([]byte(def.Spec.Application.OpenAPISchema), def.schema)
	if err != nil {
		return nil, errors.Wrapf(err, "decode openAPISchema of %s", path)
	}

	return &def, nil
}
