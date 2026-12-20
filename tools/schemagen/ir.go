package main

import (
	"encoding/json"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"unicode"
)

// Attribute kinds of the intermediate representation. Nested kinds carry
// children; list and map of primitives carry elem.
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

// attr is one Terraform attribute derived from one schema node. It holds the
// decisions of the mapping rules; emit.go only prints them.
type attr struct {
	Name     string
	SpecKey  string
	SpecPath string
	Kind     string
	// Elem is the element kind of a list or map of primitives; empty for a
	// list or map of objects, whose shape is in Children.
	Elem     string
	Quantity bool
	Children []*attr

	Required bool
	Optional bool
	Computed bool

	Validators    []string
	PlanModifiers []string
	Description   string
	// SchemaDefault is the schema default as compact JSON, empty when the
	// schema has none.
	SchemaDefault string

	// Notes are mapping decisions the schema forced and a reader should see:
	// a dropped `required`, a construct with no mechanical mapping.
	Notes []string
}

// quantityPattern is the resource.Quantity pattern every int-or-string
// quantity in the definitions carries; the generated code shares one compiled
// copy of it.
const quantityPattern = `^(\+|-)?(([0-9]+(\.[0-9]*)?)|(\.[0-9]+))(([KMGTPE]i)|[numkMGTPE]|([eE](\+|-)?(([0-9]+(\.[0-9]*)?)|(\.[0-9]+))))?$`

// buildCtx carries what a child needs from its ancestors.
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

// buildAttributes maps every property of an object node.
func buildAttributes(parent *node, ctx buildCtx) []*attr {
	out := make([]*attr, 0, len(parent.Properties))

	for _, key := range parent.sortedKeys() {
		out = append(out, buildAttr(key, parent.Properties[key], parent.requires(key), ctx.child(key)))
	}

	return out
}

func buildAttr(key string, n *node, required bool, ctx buildCtx) *attr {
	field := &attr{Name: snake(key), SpecKey: key, SpecPath: strings.Join(ctx.path, ".")}

	setMode(field, n, required, ctx)
	setKind(field, n, ctx)
	setConstraints(field, n)

	field.Description = describe(field, n)

	if n.hasDefault() {
		field.SchemaDefault = canonicalJSON(n.Default)
	}

	return field
}

// setMode applies rule 1 (a schema default makes the attribute optional and
// computed, with no provider default) and rule 4 (everything below an
// optional+computed nested attribute is computed).
func setMode(field *attr, n *node, required bool, ctx buildCtx) {
	switch {
	case ctx.computedAncestor:
		field.Optional, field.Computed = true, true

		// Required would break rule 4, so the requirement moves to a plan-time
		// check that fires only where the enclosing object is configured.
		if required && !n.hasDefault() {
			field.Validators = append(field.Validators, "requiredInConfig()")
			field.Notes = append(field.Notes, "required below an optional+computed block: optional+computed with a plan-time required check")
		}
	case required && !n.hasDefault():
		field.Required = true
	case n.hasDefault():
		field.Optional, field.Computed = true, true
	default:
		field.Optional = true
	}
}

func setKind(field *attr, n *node, ctx buildCtx) {
	childCtx := ctx
	childCtx.computedAncestor = ctx.computedAncestor || (field.Optional && field.Computed)

	switch {
	case n.isQuantity():
		field.Kind, field.Quantity = kindString, true
	case n.Type == "object":
		setObjectKind(field, n, childCtx)
	case n.Type == "array":
		field.Kind = kindList
		setElement(field, n.Items, childCtx)
	default:
		field.Kind = map[string]string{
			"integer": kindInt64, "number": kindNumber, "boolean": kindBool, "string": kindString,
		}[n.Type]

		if field.Kind == "" {
			field.Kind = kindJSON
			field.Notes = append(field.Notes, "no type: mapped to JSON")
		}
	}

	if len(n.OneOf)+len(n.AllOf) > 0 || n.Ref != "" || (len(n.AnyOf) > 0 && !n.isQuantity()) {
		field.Notes = append(field.Notes, "oneOf/anyOf/allOf/$ref: no mechanical mapping")
	}
}

func setObjectKind(field *attr, n *node, ctx buildCtx) {
	switch {
	case len(n.Properties) > 0:
		field.Kind = kindObject
		field.Children = buildAttributes(n, ctx)

		if n.PreserveUnknown {
			field.Notes = append(field.Notes, "typed properties plus x-kubernetes-preserve-unknown-fields: the untyped remainder is dropped")
		}
	case n.AdditionalProperties != nil:
		field.Kind = kindMap
		setElement(field, n.AdditionalProperties, ctx)
	case n.PreserveUnknown:
		field.Kind = kindJSON
	default:
		field.Kind = kindJSON
		field.Notes = append(field.Notes, "object with no properties and no preserve-unknown-fields: a presence marker, mapped to JSON")
	}
}

// setElement fills the element shape of a list or a map.
func setElement(field *attr, item *node, ctx buildCtx) {
	switch {
	case item == nil:
		field.Elem = kindString
		field.Notes = append(field.Notes, "collection without an item schema: elements mapped to string")
	case item.isQuantity():
		field.Elem, field.Quantity = kindString, true
	case item.Type == "object" && len(item.Properties) > 0:
		field.Children = buildAttributes(item, ctx)
	case item.Type == "object" && !item.PreserveUnknown:
		// An object that admits no keys: the collection is a set of names, a
		// nested attribute without attributes.
		field.Children = []*attr{}
	case item.Type == "object":
		field.Elem = kindJSON
	case item.Type == "integer":
		field.Elem = kindInt64
	case item.Type == "boolean":
		field.Elem = kindBool
	case item.Type == "number":
		field.Elem = kindNumber
	case item.Type == "array":
		field.Elem = kindJSON
		field.Notes = append(field.Notes, "list of lists: elements mapped to JSON")
	default:
		field.Elem = kindString
	}

	if item != nil && field.Elem != "" {
		field.Validators = append(field.Validators, elementValidators(field.Kind+"validator", item)...)
	}
}

// setConstraints applies rules 2 and 3: validators only for what the schema
// pins, and an immutability rule as a configured-only replacement.
func setConstraints(field *attr, n *node) {
	switch field.Kind {
	case kindString, kindJSON:
		field.Validators = append(field.Validators, stringValidators(n)...)
	case kindInt64:
		field.Validators = append(field.Validators, intValidators(n)...)
	case kindList:
		field.Validators = append(field.Validators, sizeValidators("listvalidator", n)...)
	}

	if n.immutable() {
		field.PlanModifiers = append(field.PlanModifiers, "RequiresReplaceIfConfigured")
	}

	for _, rule := range n.crossFieldRules() {
		field.Notes = append(field.Notes, "cross-field CEL rule, needs a plan-time check: "+rule.Rule)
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

// elementValidators lifts string constraints of collection items into a
// ValueStringsAre wrapper.
func elementValidators(pkg string, item *node) []string {
	if item.Type != "string" && !item.isQuantity() {
		return nil
	}

	inner := stringValidators(item)
	if len(inner) == 0 {
		return nil
	}

	return []string{pkg + ".ValueStringsAre(" + strings.Join(inner, ", ") + ")"}
}

// describe applies rule 6: the first sentence of the API description, where
// the value is written, the enum, and the schema default.
func describe(field *attr, n *node) string {
	var b strings.Builder

	if first := firstSentence(n.Description); first != "" {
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
	case !n.hasDefault() || isEmptyDefault(n.Default):
	case def == "":
		b.WriteString(" The chart default is an empty string.")
	default:
		b.WriteString(" The chart default is `" + def + "`.")
	}

	return b.String()
}

func firstSentence(text string) string {
	text = strings.TrimSpace(text)
	if i := strings.Index(text, ". "); i >= 0 {
		text = text[:i+1]
	}

	if text != "" && !strings.HasSuffix(text, ".") {
		text += "."
	}

	return text
}

func isEmptyDefault(raw json.RawMessage) bool {
	switch compactJSON(raw) {
	case "{}", "[]":
		return true
	}

	return false
}

// canonicalJSON re-encodes raw compactly, strings quoted.
func canonicalJSON(raw json.RawMessage) string {
	var v any

	err := json.Unmarshal(raw, &v)
	if err != nil {
		return string(raw)
	}

	out, _ := json.Marshal(v)

	return string(out)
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

// snake converts a camelCase spec key to the attribute name (rule 7). A run
// of capitals is one word: nextHopIP becomes next_hop_ip, externalIPs becomes
// external_ips.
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

// pluralSuffix reports a lone "s" that pluralises the acronym before it, as
// in externalIPs, rather than starting a word.
func pluralSuffix(runes []rune, i int) bool {
	return runes[i] == 's' && (i+1 == len(runes) || unicode.IsUpper(runes[i+1]))
}

// goRaw quotes s as a Go raw string literal when it holds no backquote.
func goRaw(s string) string {
	if strings.Contains(s, "`") {
		return strconv.Quote(s)
	}

	return "`" + s + "`"
}
