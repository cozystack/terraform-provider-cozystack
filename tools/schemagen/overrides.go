package main

import (
	"encoding/json"
	"maps"
	"os"
	"reflect"
	"slices"
	"strconv"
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
	// object name through x-cozystack-name and leaves that out of the name
	// attribute.
	IgnoreNameConstraints bool `json:"ignoreNameConstraints"`

	// KeepStored adds plan modifiers that keep stored values.
	KeepStored bool `json:"keepStored"`

	// DataSourceOnly gives the Kind a data source with a generated spec model
	// and no resource.
	DataSourceOnly bool `json:"dataSourceOnly"`

	Attributes map[string]attributeOverride `json:"attributes"`
	Resource   schemaOverride               `json:"resource"`
	DataSource schemaOverride               `json:"dataSource"`
}

// attributeOverride changes one generated attribute. Validators and
// PlanModifiers are Go expressions that replace the generated list when set,
// an empty list included. Key names the spec keys that identify an element of
// a list of objects; KeepWhole keeps such a list as one value instead.
// Required marks a top-level attribute that the definition leaves optional,
// although the default, or the lack of one, gives nothing that works.
// FieldsFromDefault lists the keys of an object that accepts unknown fields,
// to generate typed attributes instead of a JSON string.
// JSON makes a JSON string of an object that declares no properties and does
// not say either that it accepts unknown fields.
type attributeOverride struct {
	Name          string   `json:"name"`
	Sensitive     bool     `json:"sensitive"`
	Validators    []string `json:"validators"`
	PlanModifiers []string `json:"planModifiers"`
	Key           []string `json:"key"`
	KeepWhole     bool     `json:"keepWhole"`
	Required      bool     `json:"required"`

	FieldsFromDefault []string `json:"fieldsFromDefault"`
	JSON              bool     `json:"json"`

	// Undeclared is the type, string, boolean, strings or object, of an
	// attribute that the chart reads although the definition does not declare it.
	// It is optional and computed, but an object, which has to be at the top of
	// the spec or in another undeclared one, and everything below it is only
	// optional, so the plan holds what the configuration says, unless the object
	// has a ServerDefault.
	Undeclared string `json:"undeclared"`

	// ServerDefault is the default of an undeclared attribute in Cozystack
	// releases that already declare it. It makes the attribute the one that
	// their definition will give, because such a server reads the default back.
	ServerDefault json.RawMessage `json:"serverDefault"`

	// FollowConfig makes leaving the attribute out of the configuration plan
	// the default of the API, or null for an attribute without one, instead of
	// the stored value. A nested attribute does so only in a block or an entry
	// that the configuration sets. A block has to be at the top of the spec,
	// with an API default for every field.
	FollowConfig bool `json:"followConfig"`

	// PlanDefault is the integer planned for an attribute left out of the
	// configuration that the API requires or declares no default for.
	PlanDefault *int64 `json:"planDefault"`

	// CheckedRules repeats the CEL rules over several fields that the
	// hand-written code of the Kind checks.
	CheckedRules []string `json:"checkedRules"`
}

func (a attributeOverride) keepsList() bool { return len(a.Key) > 0 || a.KeepWhole }

func (a attributeOverride) shapesTheResource() bool {
	return a.Validators != nil || a.PlanModifiers != nil || a.keepsList() || a.FollowConfig || a.PlanDefault != nil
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

// nameLimit returns the longest object name that the definition allows, 0 for
// no limit.
func (o *kindOverrides) nameLimit(name *node) (int64, error) {
	switch {
	case name == nil && o.IgnoreNameConstraints:
		return 0, errors.Newf("%s: ignoreNameConstraints is set but the definition declares no x-cozystack-name", o.Type)
	case name == nil || o.IgnoreNameConstraints:
		return 0, nil
	case name.MaxLength == nil || !reflect.DeepEqual(*name, node{Type: "string", Description: name.Description, MaxLength: name.MaxLength}):
		return 0, errors.Newf("%s: x-cozystack-name declares something other than a maxLength, which has no mapping", o.Type)
	}

	return *name.MaxLength, nil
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

	if out.DataSourceOnly && (out.KeepStored || !reflect.DeepEqual(out.Resource, schemaOverride{}) || out.DataSource.Replace != nil) {
		return nil, errors.Newf("%s: dataSourceOnly excludes keepStored, the resource section and replace", path)
	}

	return &out, nil
}

// build maps a definition's schema to attributes with the overrides applied.
func (o *kindOverrides) build(root *node) ([]*attr, error) {
	err := o.typeOpenObjects(root)
	if err != nil {
		return nil, err
	}

	attrs, err := buildRoot(root)
	if err != nil {
		return nil, errors.Wrapf(err, "%s", o.Definition)
	}

	return o.apply(attrs)
}

func (o *kindOverrides) apply(attrs []*attr) ([]*attr, error) {
	index := indexAttributes(attrs)

	err := o.joinProblems(slices.Concat(o.referenceProblems(index), o.constraintProblems(index), o.skipProblems()))
	if err != nil {
		return nil, err
	}

	for path := range o.Attributes {
		field, override := index[path], o.Attributes[path]
		if override.Name != "" {
			field.Name = override.Name
		}

		field.Sensitive = override.Sensitive

		if override.Required {
			field.Required, field.Optional, field.Computed = true, false, false
		}

		if override.Undeclared != "" && !o.inUndeclaredObject(path) {
			field.Computed = true
		}

		if override.Validators != nil {
			field.Validators = override.Validators
		}

		if override.PlanModifiers != nil {
			field.PlanModifiers = override.PlanModifiers
		}
	}

	attrs = prune(attrs, o.Skip)

	err = o.joinProblems(slices.Concat(o.crossFieldProblems(attrs), o.replaceProblems(attrs), o.keepStored(attrs, false)))
	if err != nil {
		return nil, err
	}

	return attrs, nil
}

// inUndeclaredObject reports whether path is an undeclared object or below one.
func (o *kindOverrides) inUndeclaredObject(path string) bool {
	for at := range o.Attributes {
		if o.Attributes[at].Undeclared == undeclaredObject && (path == at || strings.HasPrefix(path, at+".")) {
			return true
		}
	}

	return false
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

func (o *kindOverrides) constraintProblems(index map[string]*attr) []string {
	var problems []string

	for path := range o.Attributes {
		field, override := index[path], o.Attributes[path]
		if override.Required && path != topLevelKey(path) {
			problems = append(problems, path+": required takes top-level keys only")
		}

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

	for path := range o.Attributes {
		override := o.Attributes[path]
		key := topLevelKey(path)

		switch {
		case slices.Contains(o.Resource.Replace, key) && slices.Contains(o.DataSource.Replace, key):
			problems = append(problems, path+": overridden but replaced in both schemas")
		case slices.Contains(o.Resource.Replace, key) && override.shapesTheResource():
			problems = append(problems, path+": validators, plan modifiers, key, keepWhole, followConfig or planDefault of an attribute the resource replaces")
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
			checked := o.Attributes[path].CheckedRules

			for _, rule := range inner.CrossFieldRules {
				if !slices.Contains(checked, rule) {
					problems = append(problems, path+": carries a CEL rule no attribute validator checks: "+rule)
				}
			}

			for _, rule := range checked {
				if !slices.Contains(inner.CrossFieldRules, rule) {
					problems = append(problems, path+": checkedRules names a rule the definition lacks: "+rule)
				}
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

func (o *kindOverrides) keepStored(attrs []*attr, belowList bool) []string {
	var problems []string

	for _, field := range attrs {
		if field.SpecPath == field.SpecKey && slices.Contains(o.Resource.Replace, field.SpecKey) {
			continue
		}

		override := o.Attributes[field.SpecPath]
		listOfObjects := field.Kind == kindList && field.Elem == ""
		problems = append(problems, o.declarationProblems(field, override, belowList, listOfObjects)...)

		var problem string

		switch {
		case override.PlanDefault != nil:
			problem = addPlanDefault(field, override)
		case override.FollowConfig:
			problem = o.addFollowConfig(field, override, belowList)
		case o.KeepStored && !belowList:
			problem = addKeepStored(field, override, listOfObjects)
		}

		if problem != "" {
			problems = append(problems, problem)
		}

		planned := override.FollowConfig && field.Kind == kindObject && field.SpecPath == field.SpecKey
		problems = append(problems, o.keepStored(field.Children, belowList || listOfObjects || planned)...)
	}

	markClearedSizing(attrs)

	return problems
}

func markClearedSizing(attrs []*attr) {
	clears := slices.ContainsFunc(attrs, func(field *attr) bool {
		return field.SpecKey == "resources" && slices.Contains(field.PlanModifiers, clearWhenLeftOut)
	})
	for _, field := range attrs {
		field.ClearsSizing = clears && field.SpecKey == presetKey
	}
}

func (o *kindOverrides) declarationProblems(field *attr, override attributeOverride, belowList, listOfObjects bool) []string {
	if !override.keepsList() {
		return nil
	}

	switch {
	case !o.KeepStored:
		return []string{field.SpecPath + ": key or keepWhole without keepStored"}
	case belowList:
		return []string{field.SpecPath + ": key or keepWhole below a list of objects"}
	case !listOfObjects:
		return []string{field.SpecPath + ": key or keepWhole on an attribute that is not a list of objects"}
	}

	return nil
}

const (
	clearWhenLeftOut = "clearWhenLeftOut()"
	emptyWhenLeftOut = "emptyWhenLeftOut()"
	falseWhenLeftOut = "falseWhenLeftOut()"
)

// blockDefaults returns the value of an object whose fields the API fills with
// their defaults, under the attribute names; ok is false when a field has none
// or a collection of objects is not empty.
func blockDefaults(field *attr) (map[string]any, bool) {
	if field.Default != "{}" {
		return nil, false
	}

	values := map[string]any{}

	for _, child := range field.Children {
		if child.Kind == kindObject {
			block, ok := blockDefaults(child)
			if !ok {
				return nil, false
			}

			values[child.Name] = block

			continue
		}

		if child.Default == "" || child.Children != nil && child.Default != "[]" && child.Default != "{}" {
			return nil, false
		}

		values[child.Name] = json.RawMessage(child.Default)
		if child.Kind == kindString {
			values[child.Name] = strings.Trim(child.Default, `"`)
		}
	}

	return values, true
}

func (o *kindOverrides) addFollowConfig(field *attr, override attributeOverride, belowList bool) string {
	switch {
	case !o.KeepStored:
		return field.SpecPath + ": followConfig without keepStored"
	case override.PlanModifiers != nil || override.keepsList():
		return field.SpecPath + ": followConfig excludes planModifiers, key and keepWhole"
	case field.SpecPath != field.SpecKey:
		return followConfigNested(field, belowList)
	case field.Default == "":
		return field.SpecPath + ": followConfig needs a default"
	}

	switch field.Kind {
	case kindList, kindMap:
		field.PlanModifiers = append(field.PlanModifiers, emptyWhenLeftOut)
	case kindBool:
		field.PlannedAs = field.Default
		field.PlanDefault = "booldefault.StaticBool(" + field.Default + ")"
	case kindString:
		field.PlannedAs = strings.Trim(field.Default, `"`)
		field.PlanDefault = "stringdefault.StaticString(" + strconv.Quote(field.PlannedAs) + ")"
	case kindObject:
		defaults, ok := blockDefaults(field)
		if !ok {
			return noFollowConfigRule(field)
		}

		block, err := json.Marshal(defaults)
		if err != nil {
			return field.SpecPath + ": " + err.Error()
		}

		field.PlanModifiers = append(field.PlanModifiers, "defaultsWhenLeftOut("+goRaw(string(block))+")")
	default:
		return noFollowConfigRule(field)
	}

	return ""
}

func noFollowConfigRule(field *attr) string {
	return field.SpecPath + ": followConfig has no rule for this attribute"
}

func addPlanDefault(field *attr, override attributeOverride) string {
	if field.Kind != kindInt64 || field.Default != "" || !field.Computed || override.FollowConfig || override.PlanModifiers != nil {
		return field.SpecPath + ": planDefault needs a computed integer without a default and excludes followConfig and planModifiers"
	}

	field.PlannedAs = strconv.FormatInt(*override.PlanDefault, 10)
	field.PlanDefault = "int64default.StaticInt64(" + field.PlannedAs + ")"
	field.Validators = slices.DeleteFunc(field.Validators, func(validator string) bool { return validator == "requiredInConfig()" })

	return ""
}

func followConfigNested(field *attr, belowList bool) string {
	switch {
	case (field.Kind == kindList || (field.Kind == kindObject || field.Kind == kindBool) && !belowList) && field.Default == "":
		field.PlanModifiers = append(field.PlanModifiers, "nullWhenLeftOut()")
	case field.Kind == kindBool && !belowList && field.Default == "false":
		field.PlanModifiers = append(field.PlanModifiers, falseWhenLeftOut)
	case field.Kind == kindList && !belowList && field.Default == "[]":
		field.PlanModifiers = append(field.PlanModifiers, emptyWhenLeftOut)
	default:
		return field.SpecPath + ": followConfig has no rule for this nested attribute"
	}

	return ""
}

func addKeepStored(field *attr, override attributeOverride, listOfObjects bool) string {
	modifier := typeNames(field).planPackage + ".UseNonNullStateForUnknown()"

	switch {
	case override.keepsList() && listOfObjects && (override.PlanModifiers != nil || field.Computed && field.Default == ""):
		return field.SpecPath + ": key or keepWhole on a list that gets another plan modifier"
	case override.PlanModifiers != nil:
		return ""
	case field.Computed && field.Default == "":
		modifier = clearWhenLeftOut
	case listOfObjects:
		var problem string

		modifier, problem = listModifier(field, override)
		if problem != "" {
			return problem
		}
	case !field.Optional || !field.Computed:
		return ""
	}

	field.PlanModifiers = append(field.PlanModifiers, modifier)

	return ""
}

func listModifier(field *attr, override attributeOverride) (string, string) {
	switch {
	case len(override.Key) > 0 && override.KeepWhole:
		return "", field.SpecPath + ": key and keepWhole exclude each other"
	case override.KeepWhole:
		return "listplanmodifier.UseNonNullStateForUnknown()", ""
	case len(override.Key) == 0:
		return "", field.SpecPath + ": a list of objects needs a key or keepWhole"
	}

	names := make([]string, 0, len(override.Key))

	for _, key := range override.Key {
		index := slices.IndexFunc(field.Children, func(child *attr) bool { return child.SpecKey == key })
		if index < 0 {
			return "", field.SpecPath + ": key " + key + " is not a property of the element"
		}

		names = append(names, strconv.Quote(field.Children[index].Name))
	}

	kept := keptPaths(field.Children, "")
	slices.Sort(kept)

	return "keepStoredElementsByKey(" + strings.Join(append([]string{"[]string{" + strings.Join(names, ", ") + "}"}, kept...), ", ") + ")", ""
}

// keptPaths lists the element paths with a schema default, which a list
// modifier keeps from the stored element; it does not descend into lists.
func keptPaths(children []*attr, parent string) []string {
	var out []string

	for _, child := range children {
		dotted := child.Name
		if parent != "" {
			dotted = parent + "." + child.Name
		}

		if child.Default != "" {
			out = append(out, strconv.Quote(dotted))
		}

		if child.Kind != kindList {
			out = append(out, keptPaths(child.Children, dotted)...)
		}
	}

	return out
}
