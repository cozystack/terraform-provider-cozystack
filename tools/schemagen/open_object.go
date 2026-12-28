package main

import (
	"cmp"
	"encoding/json"
	"maps"
	"slices"
	"strings"

	"github.com/cockroachdb/errors"
)

// typeOpenObjects gives an object that accepts unknown fields the properties
// its override lists. The list has to match the keys of the default, the only
// place where such a definition names them. A path with json set becomes a
// JSON string. Attributes marked undeclared come last, because their parent can
// be an object that gets its properties here.
func (o *kindOverrides) typeOpenObjects(root *node) error {
	var problems []string

	for path := range o.Attributes {
		if o.Attributes[path].JSON {
			problems = append(problems, root.markJSON(path)...)
		}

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

	// In this order an undeclared object exists before its fields are added.
	paths := slices.Sorted(maps.Keys(o.Attributes))
	for _, path := range paths {
		if kind := o.Attributes[path].Undeclared; kind != "" {
			problems = append(problems, root.addUndeclared(path, kind, o.Attributes[path].ServerDefault)...)
		} else if o.Attributes[path].ServerDefault != nil {
			problems = append(problems, path+": serverDefault needs undeclared")
		}
	}

	for _, path := range paths {
		if o.Attributes[path].Undeclared != undeclaredObject {
			continue
		}

		if !slices.ContainsFunc(paths, func(other string) bool { return strings.HasPrefix(other, path+".") }) {
			problems = append(problems, path+": an undeclared object without undeclared fields")
		}

		// Below an optional and computed block it would have to be computed too.
		if dot := strings.LastIndex(path, "."); dot >= 0 && !o.inUndeclaredObject(path[:dot]) {
			problems = append(problems, path+": an undeclared object has to be at the top of the spec or in another one")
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

const undeclaredObject = "object"

func undeclaredNode(kind string) *node {
	switch kind {
	case "string", "boolean":
		return &node{Type: kind}
	case "strings":
		return &node{Type: "array", Items: &node{Type: "string"}}
	case undeclaredObject:
		return &node{Type: kind, Properties: map[string]*node{}}
	}

	return nil
}

func (n *node) addUndeclared(path, kind string, serverDefault json.RawMessage) []string {
	added := undeclaredNode(kind)
	if added == nil {
		return []string{path + ": undeclared takes string, boolean, strings or object, not " + kind}
	}

	object, key := n, path

	for {
		parent, rest, nested := strings.Cut(key, ".")
		if !nested {
			break
		}

		object, key = object.Properties[parent], rest
		if object == nil {
			return []string{path + ": undeclared needs a declared parent"}
		}

		object = cmp.Or(object.AdditionalProperties, object.Items, object)
	}

	switch {
	case object.Properties == nil:
		return []string{path + ": undeclared needs a parent with declared properties"}
	case object.Properties[key] != nil:
		return []string{path + ": undeclared, but the definition declares it"}
	}

	added.Default = serverDefault
	object.Properties[key] = added

	return nil
}

// markJSON looks through objects only, not into list and map elements.
func (n *node) markJSON(path string) []string {
	object := n
	for key := range strings.SplitSeq(path, ".") {
		object = object.Properties[key]
		if object == nil {
			return []string{path + ": not in the definition"}
		}
	}

	if object.Type != "object" || object.Properties != nil || object.AdditionalProperties != nil {
		return []string{path + ": json needs an object without declared properties"}
	}

	object.PreserveUnknown = true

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
