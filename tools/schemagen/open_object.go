package main

import (
	"encoding/json"
	"maps"
	"slices"
	"strings"

	"github.com/cockroachdb/errors"
)

// typeOpenObjects gives an object that accepts unknown fields the properties
// its override lists. The list has to match the keys of the default, the only
// place where such a definition names them.
func (o *kindOverrides) typeOpenObjects(root *node) error {
	var problems []string

	for path := range o.Attributes {
		listed := o.Attributes[path].FieldsFromDefault
		if listed == nil {
			continue
		}

		if strings.Contains(path, ".") {
			problems = append(problems, path+": fieldsFromDefault takes top-level keys only")

			continue
		}

		if object := root.Properties[path]; object != nil {
			problems = append(problems, object.fieldsFromDefault(path, listed)...)
		}
	}

	return o.joinProblems(problems)
}

func (n *node) fieldsFromDefault(path string, listed []string) []string {
	if !n.PreserveUnknown {
		return []string{path + ": fieldsFromDefault needs an object that accepts unknown fields"}
	}

	var defaults map[string]json.RawMessage

	err := json.Unmarshal(n.Default, &defaults)
	if err != nil || len(defaults) == 0 {
		return []string{path + ": fieldsFromDefault needs a default that is an object"}
	}

	keys, want := slices.Sorted(maps.Keys(defaults)), slices.Sorted(slices.Values(listed))
	if !slices.Equal(keys, want) {
		return []string{path + ": the default has the keys " + strings.Join(keys, ", ") +
			", fieldsFromDefault lists " + strings.Join(want, ", ")}
	}

	properties := make(map[string]*node, len(defaults))

	for key, value := range defaults {
		kind, err := scalarType(value)
		if err != nil {
			return []string{path + "." + key + ": " + err.Error()}
		}

		properties[key] = &node{Type: kind}
	}

	n.Properties, n.PreserveUnknown = properties, false

	return nil
}

func scalarType(value json.RawMessage) (string, error) {
	var decoded any

	err := json.Unmarshal(value, &decoded)
	if err != nil {
		return "", errors.Wrap(err, "decode the default")
	}

	switch decoded.(type) {
	case string:
		return "string", nil
	case bool:
		return "boolean", nil
	}

	return "", errors.Newf("fieldsFromDefault cannot take a type from %s", value)
}
