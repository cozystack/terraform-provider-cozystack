package main

import (
	"maps"
	"os"
	"slices"
	"strings"

	"github.com/cockroachdb/errors"
	"sigs.k8s.io/yaml"
)

// kindOverrides is one override file: what the generator cannot derive from
// the ApplicationDefinition of a Kind. Paths are dotted spec paths, list and
// map elements transparent (`users.password`).
type kindOverrides struct {
	// Kind and Definition name the ApplicationDefinition; Type is the
	// Terraform type suffix, fixed by the provider's existing names.
	Kind       string `json:"kind"`
	Type       string `json:"type"`
	Definition string `json:"definition"`

	// Skip lists spec paths the provider does not model; a path removes its
	// whole subtree.
	Skip []string `json:"skip"`

	// IgnoreNameConstraints acknowledges that the definition limits the
	// object name through x-cozystack-name and that the generator does not
	// map that onto the name attribute.
	IgnoreNameConstraints bool `json:"ignoreNameConstraints"`

	Attributes map[string]attributeOverride `json:"attributes"`
	Resource   schemaOverride               `json:"resource"`
	DataSource schemaOverride               `json:"dataSource"`
}

// attributeOverride changes one generated attribute. Validators and
// PlanModifiers are Go expressions that replace the generated list when set,
// an empty list included.
type attributeOverride struct {
	Name          string   `json:"name"`
	Sensitive     bool     `json:"sensitive"`
	Validators    []string `json:"validators"`
	PlanModifiers []string `json:"planModifiers"`
}

// schemaOverride holds what differs between the resource and the data source.
type schemaOverride struct {
	Description string `json:"description"`
	// Replace lists top-level spec keys whose attribute is taken whole from
	// the hand-written schema passed to the generated function.
	Replace []string `json:"replace"`
	// Extra lists attributes that do not come from the spec, taken from the
	// hand-written schema as well.
	Extra []string `json:"extra"`
	// Descriptions replace the generated description of a spec path.
	Descriptions map[string]string `json:"descriptions"`
}

func loadOverrides(path string) (*kindOverrides, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, errors.Wrapf(err, "read %s", path)
	}

	var out kindOverrides

	err = yaml.UnmarshalStrict(data, &out)
	if err != nil {
		return nil, errors.Wrapf(err, "decode %s", path)
	}

	if out.Kind == "" || out.Type == "" || out.Definition == "" {
		return nil, errors.Newf("%s: kind, type and definition are required", path)
	}

	return &out, nil
}

func (o *kindOverrides) apply(attrs []*attr) ([]*attr, error) {
	index := indexAttributes(attrs)

	err := o.joinProblems(slices.Concat(o.referenceProblems(index), o.validatorProblems(index), o.skipProblems()))
	if err != nil {
		return nil, err
	}

	for path, override := range o.Attributes {
		field := index[path]
		if override.Name != "" {
			field.Name = override.Name
		}

		field.Sensitive = override.Sensitive

		if override.Validators != nil {
			field.Validators = override.Validators
		}

		if override.PlanModifiers != nil {
			field.PlanModifiers = override.PlanModifiers
		}
	}

	attrs = prune(attrs, o.Skip)

	err = o.joinProblems(slices.Concat(o.crossFieldProblems(attrs), o.replaceProblems(attrs)))
	if err != nil {
		return nil, err
	}

	return attrs, nil
}

func (o *kindOverrides) joinProblems(problems []string) error {
	if len(problems) == 0 {
		return nil
	}

	slices.Sort(problems)

	return errors.Newf("%s overrides: %s", o.Type, strings.Join(problems, "; "))
}

func (o *kindOverrides) referenceProblems(index map[string]*attr) []string {
	var problems []string

	for _, path := range o.referencedPaths() {
		if _, ok := index[path]; !ok {
			problems = append(problems, path+": not in the definition")
		}
	}

	overridden := slices.Concat(o.Resource.Replace, o.DataSource.Replace,
		slices.Collect(maps.Keys(o.Attributes)),
		slices.Collect(maps.Keys(o.Resource.Descriptions)),
		slices.Collect(maps.Keys(o.DataSource.Descriptions)))

	for _, skipped := range o.Skip {
		for _, path := range overridden {
			if path == skipped || strings.HasPrefix(path, skipped+".") {
				problems = append(problems, path+": overridden but skipped")
			}
		}
	}

	for _, key := range slices.Concat(o.Resource.Replace, o.DataSource.Replace) {
		if strings.Contains(key, ".") {
			problems = append(problems, key+": replace takes top-level keys only")
		}
	}

	return problems
}

func (o *kindOverrides) validatorProblems(index map[string]*attr) []string {
	var problems []string

	for path, override := range o.Attributes {
		field := index[path]
		if field != nil && override.Validators != nil && slices.Contains(field.Validators, "requiredInConfig()") &&
			!slices.Contains(override.Validators, "requiredInConfig()") {
			problems = append(problems, path+": the validators drop requiredInConfig()")
		}
	}

	return problems
}

func (o *kindOverrides) skipProblems() []string {
	var problems []string

	for _, path := range o.Skip {
		key := topLevelKey(path)
		if slices.Contains(o.Resource.Replace, key) && slices.Contains(o.DataSource.Replace, key) {
			problems = append(problems, path+": skipped but replaced in both schemas")
		}

		for _, other := range o.Skip {
			if strings.HasPrefix(path, other+".") {
				problems = append(problems, path+": below the skipped path "+other)
			}
		}
	}

	return problems
}

func (o *kindOverrides) replaceProblems(attrs []*attr) []string {
	var problems []string

	for _, schema := range []struct {
		name     string
		override schemaOverride
	}{{"resource", o.Resource}, {"dataSource", o.DataSource}} {
		for _, field := range attrs {
			switch {
			case !slices.Contains(schema.override.Extra, field.Name):
			case slices.Contains(schema.override.Replace, field.SpecKey):
				problems = append(problems, schema.name+" extra "+field.Name+": repeats a replaced attribute")
			default:
				problems = append(problems, schema.name+" extra "+field.Name+": collides with a generated attribute")
			}
		}

		for path := range schema.override.Descriptions {
			if slices.Contains(schema.override.Replace, topLevelKey(path)) {
				problems = append(problems, schema.name+" description "+path+": the attribute is replaced")
			}
		}
	}

	for path, override := range o.Attributes {
		key := topLevelKey(path)

		switch {
		case slices.Contains(o.Resource.Replace, key) && slices.Contains(o.DataSource.Replace, key):
			problems = append(problems, path+": overridden but replaced in both schemas")
		case slices.Contains(o.Resource.Replace, key) && (override.Validators != nil || override.PlanModifiers != nil):
			problems = append(problems, path+": validators or plan modifiers of an attribute the resource replaces")
		}
	}

	return problems
}

func topLevelKey(path string) string {
	key, _, _ := strings.Cut(path, ".")

	return key
}

func (o *kindOverrides) crossFieldProblems(attrs []*attr) []string {
	var problems []string

	for _, field := range attrs {
		if slices.Contains(o.Resource.Replace, field.SpecKey) {
			continue
		}

		for path, inner := range indexAttributes([]*attr{field}) {
			if len(inner.CrossFieldRules) > 0 {
				problems = append(problems, path+": carries a CEL rule no attribute validator checks: "+
					strings.Join(inner.CrossFieldRules, "; "))
			}
		}
	}

	return problems
}

func (o *kindOverrides) referencedPaths() []string {
	paths := slices.Concat(o.Skip, o.Resource.Replace, o.DataSource.Replace,
		slices.Collect(maps.Keys(o.Attributes)),
		slices.Collect(maps.Keys(o.Resource.Descriptions)),
		slices.Collect(maps.Keys(o.DataSource.Descriptions)))
	slices.Sort(paths)

	return slices.Compact(paths)
}

func indexAttributes(attrs []*attr) map[string]*attr {
	index := map[string]*attr{}

	var walk func([]*attr)

	walk = func(level []*attr) {
		for _, field := range level {
			index[field.SpecPath] = field
			walk(field.Children)
		}
	}

	walk(attrs)

	return index
}

func prune(attrs []*attr, skip []string) []*attr {
	kept := make([]*attr, 0, len(attrs))

	for _, field := range attrs {
		if slices.Contains(skip, field.SpecPath) {
			continue
		}

		if field.Children != nil {
			field.Children = prune(field.Children, skip)
		}

		kept = append(kept, field)
	}

	return kept
}
