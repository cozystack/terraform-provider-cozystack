package main

import (
	"cmp"
	"encoding/json"
	"fmt"
	"maps"
	"slices"
	"strconv"
	"strings"
	"unicode"

	"github.com/cockroachdb/errors"
)

const (
	kindString = "string"
	kindInt64  = "int64"
	kindBool   = "bool"
	kindNumber = "float64"
	kindJSON   = "json"
	kindObject = "object"
	kindList   = "list"
	kindMap    = "map"
)

type attr struct {
	Name     string
	SpecKey  string
	SpecPath string
	Kind     string
	Elem     string
	Children []*attr

	Required  bool
	Optional  bool
	Computed  bool
	Sensitive bool

	Validators      []string
	PlanModifiers   []string
	Description     string
	CrossFieldRules []string
	Default         string
	// PlanDefault is the Go expression of the default the resource plans for an
	// attribute the configuration leaves out.
	PlanDefault string
	// PlannedAs is the value of PlanDefault for the description.
	PlannedAs string
	// ClearsSizing marks a preset next to a resources block that an update
	// drops when the last apply set it.
	ClearsSizing bool
}

const quantityPattern = `^(\+|-)?(([0-9]+(\.[0-9]*)?)|(\.[0-9]+))(([KMGTPE]i)|[numkMGTPE]|([eE](\+|-)?(([0-9]+(\.[0-9]*)?)|(\.[0-9]+))))?$`

type buildCtx struct {
	path []string
	// computedAncestor is set below an optional+computed nested attribute:
	// Terraform core proposes null for such a block whose stored value sets a
	// non-computed attribute, so every attribute below it must be computed.
	computedAncestor bool
}

func (c buildCtx) child(key string) buildCtx {
	return buildCtx{path: append(slices.Clone(c.path), key), computedAncestor: c.computedAncestor}
}

// buildRoot maps the properties of a definition's root schema. The root
// carries no attribute, so a constraint or CEL rule on it has nowhere to go.
func buildRoot(root *node) ([]*attr, error) {
	if problems := root.shapeProblems(roleRoot); len(problems) > 0 {
		return nil, errors.Newf("root: %s has no mapping", strings.Join(problems, "; "))
	}

	return buildAttributes(root, buildCtx{})
}

func buildAttributes(parent *node, ctx buildCtx) ([]*attr, error) {
	out := make([]*attr, 0, len(parent.Properties))

	for _, key := range parent.sortedKeys() {
		field, err := buildAttr(key, parent.Properties[key], parent.requires(key), ctx.child(key))
		if err != nil {
			return nil, err
		}

		out = append(out, field)
	}

	return out, nil
}

func buildAttr(key string, n *node, required bool, ctx buildCtx) (*attr, error) {
	field := &attr{Name: snake(key), SpecKey: key, SpecPath: strings.Join(ctx.path, ".")}

	if problems := n.shapeProblems(roleProperty); len(problems) > 0 {
		return nil, errors.Newf("%s: %s has no mapping", field.SpecPath, strings.Join(problems, "; "))
	}

	setMode(field, n, required, ctx)

	err := setKind(field, n, ctx)
	if err != nil {
		return nil, err
	}

	if unsupported := unsupportedConstraints(field.Kind, n); len(unsupported) > 0 {
		return nil, errors.Newf("%s: %s on a %s attribute has no mapping", field.SpecPath, strings.Join(unsupported, ", "), field.Kind)
	}

	if field.Kind == kindInt64 && (fractional(n.Minimum) || fractional(n.Maximum)) {
		return nil, errors.Newf("%s: a fractional bound on an integer has no mapping", field.SpecPath)
	}

	if field.Kind == kindInt64 && !integers(n.Enum) {
		return nil, errors.Newf("%s: an enum value that is not an integer on an integer has no mapping", field.SpecPath)
	}

	setConstraints(field, n)

	field.Description = describe(field, n)

	if n.hasDefault() {
		field.Default = cmp.Or(compactJSON(n.Default), `""`)
	}

	return field, nil
}

// setMode makes an attribute with a schema default optional and computed,
// with no provider default, because the server reads the default back; and
// makes everything below an optional and computed nested attribute computed.
func setMode(field *attr, n *node, required bool, ctx buildCtx) {
	switch {
	case ctx.computedAncestor:
		field.Optional, field.Computed = true, true

		// Required would make core propose null for the enclosing block, so the
		// requirement moves to a plan-time check that fires only where the
		// enclosing object is configured.
		if required && !n.hasDefault() {
			field.Validators = append(field.Validators, "requiredInConfig()")
		}
	case required && !n.hasDefault():
		field.Required = true
	case n.hasDefault():
		field.Optional, field.Computed = true, true
	default:
		field.Optional = true
	}
}

func setKind(field *attr, n *node, ctx buildCtx) error {
	childCtx := ctx
	childCtx.computedAncestor = ctx.computedAncestor || (field.Optional && field.Computed)

	switch n.Type {
	case "object":
		return setObjectKind(field, n, childCtx)
	case "array":
		field.Kind = kindList

		return setElement(field, n.Items, childCtx)
	case "integer":
		field.Kind = kindInt64
	case "number":
		field.Kind = kindNumber
	case "boolean":
		field.Kind = kindBool
	case "string":
		field.Kind = kindString
	case "":
		if !n.isQuantity() {
			return errors.Newf("%s: node without a type", field.SpecPath)
		}

		field.Kind = kindString
	default:
		return errors.Newf("%s: unsupported type %q", field.SpecPath, n.Type)
	}

	return nil
}

func setObjectKind(field *attr, n *node, ctx buildCtx) error {
	var err error

	switch {
	case len(n.Properties) > 0:
		field.Kind = kindObject
		field.Children, err = buildAttributes(n, ctx)
	case n.AdditionalProperties != nil:
		field.Kind = kindMap
		err = setElement(field, n.AdditionalProperties, ctx)
	case n.PreserveUnknown:
		field.Kind = kindJSON
	default:
		field.Kind = kindObject
	}

	return err
}

func setElement(field *attr, item *node, ctx buildCtx) error {
	err := setElementShape(field, item, ctx)
	if err != nil {
		return err
	}

	elemKind := kindObject
	if field.Elem == kindString {
		elemKind = kindString
	}

	if unsupported := unsupportedConstraints(elemKind, item); len(unsupported) > 0 {
		return errors.Newf("%s: %s on a collection element has no mapping", field.SpecPath, strings.Join(unsupported, ", "))
	}

	for _, rule := range item.Validations {
		field.CrossFieldRules = append(field.CrossFieldRules, "element: "+rule.Rule)
	}

	if field.Elem == kindString {
		field.Validators = append(field.Validators, elementValidators(field.Kind+"validator", item)...)
	}

	return nil
}

func setElementShape(field *attr, item *node, ctx buildCtx) error {
	var err error

	switch {
	case item == nil:
		return errors.Newf("%s: collection without an item schema", field.SpecPath)
	case len(item.shapeProblems(roleElement)) > 0:
		return errors.Newf("%s: %s on a collection element has no mapping", field.SpecPath,
			strings.Join(item.shapeProblems(roleElement), "; "))
	case item.isQuantity():
		field.Elem = kindString
	case item.Type == "object" && len(item.Properties) > 0:
		field.Children, err = buildAttributes(item, ctx)
	case item.Type == "object" && item.AdditionalProperties != nil:
		return errors.Newf("%s: a collection of maps has no mapping", field.SpecPath)
	case item.Type == "object" && !item.PreserveUnknown:
		field.Children = []*attr{}
	case item.Type == "object":
		field.Elem = kindJSON
	default:
		field.Elem = map[string]string{
			"integer": kindInt64, "boolean": kindBool, "number": kindNumber, "string": kindString,
		}[item.Type]

		if field.Elem == "" {
			return errors.Newf("%s: unsupported item type %q", field.SpecPath, item.Type)
		}
	}

	return err
}

func unsupportedConstraints(kind string, n *node) []string {
	allowed := map[string][]string{
		kindString: {"enum", "pattern", "minLength", "maxLength"},
		kindInt64:  {"enum", "minimum", "maximum"},
		kindNumber: {"minimum", "maximum"},
		kindList:   {"minItems", "maxItems"},
	}[kind]

	present := map[string]bool{
		"enum": len(n.Enum) > 0, "pattern": n.Pattern != "", "minLength": n.MinLength != nil, "maxLength": n.MaxLength != nil,
		"minimum": n.Minimum != nil, "maximum": n.Maximum != nil, "minItems": n.MinItems != nil, "maxItems": n.MaxItems != nil,
	}

	var out []string

	for _, keyword := range slices.Sorted(maps.Keys(present)) {
		if present[keyword] && !slices.Contains(allowed, keyword) {
			out = append(out, keyword)
		}
	}

	return out
}

func setConstraints(field *attr, n *node) {
	switch field.Kind {
	case kindString:
		field.Validators = append(field.Validators, stringValidators(n)...)
	case kindInt64:
		field.Validators = append(field.Validators, intValidators(n)...)
	case kindNumber:
		field.Validators = append(field.Validators, numberValidators(n)...)
	case kindList:
		field.Validators = append(field.Validators, sizeValidators("listvalidator", n)...)
	}

	for _, rule := range n.Validations {
		if rule.Rule == "self == oldSelf" {
			field.PlanModifiers = append(field.PlanModifiers, typeNames(field).planPackage+".RequiresReplaceIfConfigured()")
		} else {
			field.CrossFieldRules = append(field.CrossFieldRules, rule.Rule)
		}
	}
}

func stringValidators(n *node) []string {
	var out []string

	if len(n.Enum) > 0 {
		values := make([]string, 0, len(n.Enum))
		for _, v := range n.Enum {
			values = append(values, strconv.Quote(fmt.Sprint(v)))
		}

		slices.Sort(values)
		out = append(out, "stringvalidator.OneOf("+strings.Join(values, ", ")+")")
	}

	switch {
	case n.MinLength != nil && n.MaxLength != nil:
		out = append(out, fmt.Sprintf("stringvalidator.LengthBetween(%d, %d)", *n.MinLength, *n.MaxLength))
	case n.MaxLength != nil:
		out = append(out, fmt.Sprintf("stringvalidator.LengthAtMost(%d)", *n.MaxLength))
	case n.MinLength != nil:
		out = append(out, fmt.Sprintf("stringvalidator.LengthAtLeast(%d)", *n.MinLength))
	}

	switch {
	case n.Pattern == quantityPattern:
		out = append(out, `stringvalidator.RegexMatches(quantityRegexp, "must be a Kubernetes quantity")`)
	case n.Pattern != "":
		out = append(out, fmt.Sprintf("stringvalidator.RegexMatches(regexp.MustCompile(%s), %s)",
			goRaw(n.Pattern), strconv.Quote("must match `"+n.Pattern+"`")))
	}

	return out
}

func intValidators(n *node) []string {
	var out []string

	if len(n.Enum) > 0 {
		values := make([]string, 0, len(n.Enum))
		for _, v := range n.Enum {
			values = append(values, fmt.Sprint(v))
		}

		out = append(out, "int64validator.OneOf("+strings.Join(values, ", ")+")")
	}

	switch {
	case n.Minimum != nil && n.Maximum != nil:
		out = append(out, fmt.Sprintf("int64validator.Between(%d, %d)", int64(*n.Minimum), int64(*n.Maximum)))
	case n.Minimum != nil:
		out = append(out, fmt.Sprintf("int64validator.AtLeast(%d)", int64(*n.Minimum)))
	case n.Maximum != nil:
		out = append(out, fmt.Sprintf("int64validator.AtMost(%d)", int64(*n.Maximum)))
	}

	return out
}

func fractional(bound *float64) bool {
	return bound != nil && *bound != float64(int64(*bound))
}

func integers(values []any) bool {
	for _, v := range values {
		number, ok := v.(json.Number)
		if !ok {
			return false
		}

		_, err := number.Int64()
		if err != nil {
			return false
		}
	}

	return true
}

func numberValidators(n *node) []string {
	switch {
	case n.Minimum != nil && n.Maximum != nil:
		return []string{fmt.Sprintf("float64validator.Between(%g, %g)", *n.Minimum, *n.Maximum)}
	case n.Minimum != nil:
		return []string{fmt.Sprintf("float64validator.AtLeast(%g)", *n.Minimum)}
	case n.Maximum != nil:
		return []string{fmt.Sprintf("float64validator.AtMost(%g)", *n.Maximum)}
	}

	return nil
}

func sizeValidators(pkg string, n *node) []string {
	var out []string

	if n.MinItems != nil {
		out = append(out, fmt.Sprintf("%s.SizeAtLeast(%d)", pkg, *n.MinItems))
	}

	if n.MaxItems != nil {
		out = append(out, fmt.Sprintf("%s.SizeAtMost(%d)", pkg, *n.MaxItems))
	}

	return out
}

func elementValidators(pkg string, item *node) []string {
	if item.Type != "string" && !item.isQuantity() {
		return nil
	}

	inner := stringValidators(item)
	if len(inner) == 0 {
		return nil
	}

	return []string{pkg + ".NoNullValues()", pkg + ".ValueStringsAre(" + strings.Join(inner, ", ") + ")"}
}

const presetKey = "resourcesPreset"

func describe(field *attr, n *node) string {
	var b strings.Builder

	first := firstSentence(n.Description)
	if field.SpecKey == presetKey {
		// The definitions say the preset applies when `resources` is omitted,
		// but the charts merge the values the spec holds over it.
		first = "Sizing preset for the `resources` fields the spec does not hold."
	}

	if first != "" {
		b.WriteString(first + " ")
	}

	b.WriteString("Written to `" + field.SpecPath + "`")

	if len(n.Enum) > 0 {
		values := make([]string, 0, len(n.Enum))
		for _, v := range n.Enum {
			values = append(values, "`"+fmt.Sprint(v)+"`")
		}

		b.WriteString("; one of " + strings.Join(values, ", "))
	}

	b.WriteString(".")

	switch def := compactJSON(n.Default); {
	case !n.hasDefault() || def == "{}" || def == "[]":
	case def == "":
		b.WriteString(" The chart default is an empty string.")
	default:
		b.WriteString(" The chart default is `" + def + "`.")
	}

	return b.String()
}

func firstSentence(text string) string {
	text = strings.TrimSpace(text)
	runes := []rune(text)
	inCode, depth := false, 0

	for i, r := range runes {
		switch {
		case r == '`':
			inCode = !inCode
		case inCode:
		case r == '(' || r == '[':
			depth++
		case (r == ')' || r == ']') && depth > 0:
			depth--
		case r == '.' && depth == 0 && sentenceEnds(runes, i):
			return string(runes[:i+1])
		}
	}

	if text != "" && !strings.HasSuffix(text, ".") {
		text += "."
	}

	return text
}

func sentenceEnds(runes []rune, i int) bool {
	if i+2 >= len(runes) || runes[i+1] != ' ' || !unicode.IsUpper(runes[i+2]) || (i > 0 && runes[i-1] == '.') {
		return false
	}

	word := strings.ToLower(string(runes[max(0, i-3) : i+1]))

	return !strings.HasSuffix(word, "e.g.") && !strings.HasSuffix(word, "i.e.") &&
		!strings.HasSuffix(word, "etc.") && !strings.HasSuffix(word, " vs.")
}

func compactJSON(raw json.RawMessage) string {
	var v any

	err := json.Unmarshal(raw, &v)
	if err != nil {
		return string(raw)
	}

	if s, ok := v.(string); ok {
		return s
	}

	out, _ := json.Marshal(v)

	return string(out)
}

func snake(key string) string {
	runes := []rune(key)

	var b strings.Builder

	for i, r := range runes {
		if unicode.IsUpper(r) {
			prevLower := i > 0 && (unicode.IsLower(runes[i-1]) || unicode.IsDigit(runes[i-1]))
			nextLower := i > 0 && i+1 < len(runes) && unicode.IsLower(runes[i+1]) && unicode.IsUpper(runes[i-1]) &&
				!pluralSuffix(runes, i+1)

			if prevLower || nextLower {
				b.WriteByte('_')
			}

			b.WriteRune(unicode.ToLower(r))

			continue
		}

		b.WriteRune(r)
	}

	return b.String()
}

func pluralSuffix(runes []rune, i int) bool {
	return runes[i] == 's' && (i+1 == len(runes) || unicode.IsUpper(runes[i+1]))
}

func goRaw(s string) string {
	if strings.Contains(s, "`") {
		return strconv.Quote(s)
	}

	return "`" + s + "`"
}
