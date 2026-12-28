package main

import (
	"bytes"
	"fmt"
	"go/format"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"github.com/cockroachdb/errors"
)

const (
	pkgRSchema   = `rschema "github.com/hashicorp/terraform-plugin-framework/resource/schema"`
	pkgDSSchema  = `dsschema "github.com/hashicorp/terraform-plugin-framework/datasource/schema"`
	pkgTypes     = `"github.com/hashicorp/terraform-plugin-framework/types"`
	pkgJSONTypes = `"github.com/hashicorp/terraform-plugin-framework-jsontypes/jsontypes"`
	pkgValidator = `"github.com/hashicorp/terraform-plugin-framework/schema/validator"`
	pkgPlanMod   = `"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"`
	pkgRegexp    = `"regexp"`
)

func generate(definitionsDir, overridesDir, source string) (map[string][]byte, error) {
	paths, err := filepath.Glob(filepath.Join(overridesDir, "*.yaml"))
	if err != nil {
		return nil, errors.Wrap(err, "list override files")
	}

	files := map[string][]byte{}
	kinds := make([]*kindOverrides, 0, len(paths))

	for _, path := range paths {
		overrides, err := loadOverrides(path)
		if err != nil {
			return nil, err
		}

		def, err := loadDefinition(filepath.Join(definitionsDir, overrides.Definition))
		if err != nil {
			return nil, err
		}

		if def.Spec.Application.Kind != overrides.Kind {
			return nil, errors.Newf("%s: definition %s is Kind %s, not %s",
				path, overrides.Definition, def.Spec.Application.Kind, overrides.Kind)
		}

		attrs, err := overrides.build(def.schema)
		if err != nil {
			return nil, err
		}

		code, err := emitKind(overrides, source, attrs, def.schema.CozyName)
		if err != nil {
			return nil, err
		}

		files["zz_"+overrides.Type+"_gen.go"] = code
		kinds = append(kinds, overrides)
	}

	err = checkEveryDefinitionIsUsed(definitionsDir, kinds)
	if err != nil {
		return nil, err
	}

	index, err := emitIndex(kinds)
	if err != nil {
		return nil, err
	}

	files["zz_schemagen_gen.go"] = index

	return files, nil
}

func checkEveryDefinitionIsUsed(definitionsDir string, kinds []*kindOverrides) error {
	paths, err := filepath.Glob(filepath.Join(definitionsDir, "*.yaml"))
	if err != nil {
		return errors.Wrap(err, "list definitions")
	}

	for _, path := range paths {
		used := slices.ContainsFunc(kinds, func(kind *kindOverrides) bool { return kind.Definition == filepath.Base(path) })
		if !used {
			return errors.Newf("%s: no override file names this definition", path)
		}
	}

	return nil
}

func writeFiles(dir string, files map[string][]byte) error {
	existing, err := filepath.Glob(filepath.Join(dir, "zz_*_gen.go"))
	if err != nil {
		return errors.Wrap(err, "list generated files")
	}

	for _, path := range existing {
		if _, ok := files[filepath.Base(path)]; ok {
			continue
		}

		err = os.Remove(path)
		if err != nil {
			return errors.Wrapf(err, "remove %s", filepath.Base(path))
		}
	}

	for name, code := range files {
		err := os.WriteFile(filepath.Join(dir, name), code, 0o600)
		if err != nil {
			return errors.Wrapf(err, "write %s", name)
		}
	}

	return nil
}

func goName(typeSuffix string) string {
	parts := strings.Split(typeSuffix, "_")
	for i, p := range parts {
		parts[i] = strings.ToUpper(p[:1]) + p[1:]
	}

	return strings.Join(parts, "")
}

type emitter struct {
	buf     bytes.Buffer
	imports map[string]bool
}

func newEmitter(imports ...string) *emitter {
	gen := &emitter{imports: map[string]bool{}}
	for _, imp := range imports {
		gen.imports[imp] = true
	}

	return gen
}

func (e *emitter) use(pkg string) { e.imports[pkg] = true }

func (e *emitter) printf(layout string, args ...any) { fmt.Fprintf(&e.buf, layout, args...) }

func emitKind(overrides *kindOverrides, source string, attrs []*attr, objectName *node) ([]byte, error) {
	nameLimit, err := overrides.nameLimit(objectName)
	if err != nil {
		return nil, err
	}

	gen := newEmitter(pkgDSSchema)
	name := goName(overrides.Type)

	if !overrides.DataSourceOnly {
		gen.use(pkgRSchema)
		gen.printf("func gen%sSchema(legacy map[string]rschema.Attribute) rschema.Schema {\n", name)
		gen.schemaBody("rschema", overrides.Resource, attrs, gen.resourceAttr, nameLimit)
		gen.printf("}\n\n")
	}

	gen.printf("func gen%sDataSourceSchema(legacy map[string]dsschema.Attribute) dsschema.Schema {\n", name)
	gen.schemaBody("dsschema", overrides.DataSource, attrs, gen.dataSourceAttr, 0)
	gen.printf("}\n")

	if overrides.KeepStored || overrides.DataSourceOnly {
		gen.specModel(overrides, attrs)
	}

	return gen.file(fmt.Sprintf("schemagen from %s (%s)", overrides.Definition, source))
}

func (e *emitter) schemaBody(pkg string, override schemaOverride, attrs []*attr, emitAttr func(*attr, schemaOverride), nameLimit int64) {
	replaced := slices.Clone(override.Extra)

	e.printf("attributes := map[string]%s.Attribute{\n", pkg)

	for _, field := range attrs {
		if slices.Contains(override.Replace, field.SpecKey) {
			replaced = append(replaced, field.Name)

			continue
		}

		e.printf("%q: ", field.Name)
		emitAttr(field, override)
		e.printf(",\n")
	}

	e.printf("}\n\n")

	if len(replaced) > 0 {
		slices.Sort(replaced)

		quoted := make([]string, 0, len(replaced))
		for _, attrName := range replaced {
			quoted = append(quoted, strconv.Quote(attrName))
		}

		e.printf("for _, name := range []string{%s} {\nattributes[name] = legacy[name]\n}\n\n", strings.Join(quoted, ", "))
	}

	if nameLimit != 0 {
		e.printf("attributes[\"name\"] = limitName(attributes[\"name\"], %d)\n\n", nameLimit)
	}

	e.printf("return %s.Schema{MarkdownDescription: %s, Attributes: attributes}\n", pkg, strconv.Quote(override.Description))
}

func (e *emitter) file(generator string) ([]byte, error) {
	var out bytes.Buffer

	fmt.Fprintf(&out, "// Code generated by %s. DO NOT EDIT.\n\npackage provider\n\nimport (\n", generator)

	// Standard library first, as goimports groups them.
	imports := slices.Sorted(maps.Keys(e.imports))
	stdlib := func(imp string) bool { return !strings.Contains(imp, ".") }

	for _, imp := range imports {
		if stdlib(imp) {
			fmt.Fprintf(&out, "\t%s\n", imp)
		}
	}

	out.WriteString("\n")

	for _, imp := range imports {
		if !stdlib(imp) {
			fmt.Fprintf(&out, "\t%s\n", imp)
		}
	}

	fmt.Fprintf(&out, ")\n\n")
	out.Write(e.buf.Bytes())

	formatted, err := format.Source(out.Bytes())
	if err != nil {
		return out.Bytes(), errors.Wrapf(err, "format code generated by %s", generator)
	}

	return formatted, nil
}

type typeInfo struct {
	attribute   string
	valueType   string
	planPackage string
}

func typeNames(field *attr) typeInfo {
	nested := field.Elem == ""

	switch field.Kind {
	case kindString, kindJSON:
		return typeInfo{"StringAttribute", "String", "stringplanmodifier"}
	case kindInt64:
		return typeInfo{"Int64Attribute", "Int64", "int64planmodifier"}
	case kindNumber:
		return typeInfo{"Float64Attribute", "Float64", "float64planmodifier"}
	case kindBool:
		return typeInfo{"BoolAttribute", "Bool", "boolplanmodifier"}
	case kindObject:
		return typeInfo{"SingleNestedAttribute", "Object", "objectplanmodifier"}
	case kindList:
		if nested {
			return typeInfo{"ListNestedAttribute", "List", "listplanmodifier"}
		}

		return typeInfo{"ListAttribute", "List", "listplanmodifier"}
	case kindMap:
		if nested {
			return typeInfo{"MapNestedAttribute", "Map", "mapplanmodifier"}
		}

		return typeInfo{"MapAttribute", "Map", "mapplanmodifier"}
	}

	panic("unknown attribute kind " + field.Kind)
}

func elemType(kind string) string {
	switch kind {
	case kindInt64:
		return "types.Int64Type"
	case kindBool:
		return "types.BoolType"
	case kindNumber:
		return "types.Float64Type"
	case kindJSON:
		return "jsontypes.NormalizedType{}"
	}

	return "types.StringType"
}

func (e *emitter) resourceAttr(field *attr, override schemaOverride) {
	info := typeNames(field)

	e.printf("rschema.%s{\n", info.attribute)
	e.flags(field.Required, field.Optional, field.Computed, field.Sensitive)
	e.shape(field, "rschema", override, e.resourceAttr)

	if len(field.Validators) > 0 {
		e.use(pkgValidator)
		e.useReferencedPackages(field.Validators)
		e.printf("Validators: []validator.%s{%s},\n", info.valueType, strings.Join(field.Validators, ", "))
	}

	if field.PlanDefault != "" {
		e.useReferencedPackages([]string{field.PlanDefault})
		e.printf("Default: %s,\n", field.PlanDefault)
	}

	if len(field.PlanModifiers) > 0 {
		e.use(pkgPlanMod)
		e.useReferencedPackages(field.PlanModifiers)
		e.printf("PlanModifiers: []planmodifier.%s{%s},\n", info.valueType, strings.Join(field.PlanModifiers, ", "))
	}

	e.printf("MarkdownDescription: %s,\n}", strconv.Quote(description(field, override)))
}

func (e *emitter) dataSourceAttr(field *attr, override schemaOverride) {
	e.printf("dsschema.%s{\n", typeNames(field).attribute)
	e.flags(false, false, true, field.Sensitive)
	e.shape(field, "dsschema", override, e.dataSourceAttr)
	e.printf("MarkdownDescription: %s,\n}", strconv.Quote(dataSourceDescription(field, override)))
}

func description(field *attr, override schemaOverride) string {
	text, ok := override.Descriptions[field.SpecPath]
	if !ok {
		text = field.Description + keepStoredDescription(field)
	}

	switch {
	case field.PlanDefault != "":
		text += " Left out of the configuration, it is planned as `" + field.PlannedAs + "`."
	case slices.Contains(field.PlanModifiers, falseWhenLeftOut):
		text += " Left out of a configured `" + strings.TrimSuffix(field.SpecPath, "."+field.SpecKey) + "`, it is planned as `false`."
	case field.Kind == kindList && slices.Contains(field.PlanModifiers, emptyWhenLeftOut):
		where := "the configuration"
		if parent, nested := strings.CutSuffix(field.SpecPath, "."+field.SpecKey); nested {
			where = "a configured `" + parent + "`"
		}

		text += " Left out of " + where + ", it is planned as an empty list."
	}

	// The docs list such an attribute as optional, so the description carries
	// the requirement the validator enforces.
	if slices.Contains(field.Validators, "requiredInConfig()") {
		text += " Required when the enclosing object is configured."
	}

	return text
}

// keepStoredDescription says what the plan modifiers of a Kind that keeps
// stored values do to a block that clears them and to a sizing preset.
func keepStoredDescription(field *attr) string {
	switch {
	case field.ClearsSizing:
		return " On an in-place update, leaving `resources` out of a configured entry removes the whole stored block when the last apply set it, and the preset applies again;" +
			" otherwise the stored values stay and still override the preset."
	case field.SpecKey == presetKey && len(field.PlanModifiers) > 0:
		return " On an in-place update, leaving `resources` out of the configuration keeps the stored values, which still override the preset."
	case len(field.Children) > 0 && field.Kind == kindObject && !slices.ContainsFunc(field.Children, func(child *attr) bool {
		return !slices.Contains(child.PlanModifiers, clearWhenLeftOut)
	}):
		return " On an in-place update, leaving a field out of a configured `" + field.Name + "` clears its stored value, so `" + field.Name + " = {}` clears every one," +
			" but only when the configuration set the value in the last apply of provider 1.8.0 or later that created or updated the resource." +
			" On an upgraded or imported object, or once an update ran with the block left out," +
			" first apply the block with its values together with a change to another attribute, such as `wait_timeout`." +
			" A replacement writes only the configured fields."
	}

	return ""
}

// dataSourceDescription is the description of a data source attribute, which
// reads the spec value that the resource writes.
func dataSourceDescription(field *attr, override schemaOverride) string {
	if text, ok := override.Descriptions[field.SpecPath]; ok {
		return text
	}

	return strings.Replace(field.Description, "Written to `"+field.SpecPath+"`", "Read from `"+field.SpecPath+"`", 1)
}

func (e *emitter) flags(required, optional, computed, sensitive bool) {
	for _, flag := range []struct {
		name string
		set  bool
	}{{"Required", required}, {"Optional", optional}, {"Computed", computed}, {"Sensitive", sensitive}} {
		if flag.set {
			e.printf("%s: true,\n", flag.name)
		}
	}
}

func (e *emitter) shape(field *attr, pkg string, override schemaOverride, child func(*attr, schemaOverride)) {
	switch {
	case field.Kind == kindJSON && field.Sensitive:
		e.printf("CustomType: sensitiveJSONType{},\n")
	case field.Kind == kindJSON:
		e.use(pkgJSONTypes)
		e.printf("CustomType: jsontypes.NormalizedType{},\n")
	case field.Kind == kindObject:
		e.printf("Attributes: map[string]%s.Attribute{\n", pkg)
		e.children(field, override, child)
		e.printf("},\n")
	case (field.Kind == kindList || field.Kind == kindMap) && field.Elem == "":
		e.printf("NestedObject: %s.NestedAttributeObject{Attributes: map[string]%s.Attribute{\n", pkg, pkg)
		e.children(field, override, child)
		e.printf("}},\n")
	case field.Kind == kindList || field.Kind == kindMap:
		if field.Elem == kindJSON {
			e.use(pkgJSONTypes)
		} else {
			e.use(pkgTypes)
		}

		e.printf("ElementType: %s,\n", elemType(field.Elem))
	}
}

func (e *emitter) children(field *attr, override schemaOverride, child func(*attr, schemaOverride)) {
	for _, c := range field.Children {
		e.printf("%q: ", c.Name)
		child(c, override)
		e.printf(",\n")
	}
}

func (e *emitter) useReferencedPackages(expressions []string) {
	joined := strings.Join(expressions, " ")

	for _, pkg := range []string{
		"stringvalidator", "int64validator", "float64validator", "listvalidator", "mapvalidator", "objectvalidator",
	} {
		if strings.Contains(joined, pkg+".") {
			e.use(`"github.com/hashicorp/terraform-plugin-framework-validators/` + pkg + `"`)
		}
	}

	for _, pkg := range []string{
		"stringplanmodifier", "int64planmodifier", "float64planmodifier", "boolplanmodifier",
		"objectplanmodifier", "listplanmodifier", "mapplanmodifier", "booldefault", "int64default", "stringdefault",
	} {
		if strings.Contains(joined, pkg+".") {
			e.use(`"github.com/hashicorp/terraform-plugin-framework/resource/schema/` + pkg + `"`)
		}
	}

	if strings.Contains(joined, "regexp.") {
		e.use(pkgRegexp)
	}
}

func emitIndex(kinds []*kindOverrides) ([]byte, error) {
	gen := newEmitter(pkgRSchema, pkgDSSchema, pkgRegexp)

	gen.printf("// quantityRegexp is the resource.Quantity pattern the API schemas put on every\n"+
		"// int-or-string quantity.\nvar quantityRegexp = regexp.MustCompile(%s)\n\n", goRaw(quantityPattern))

	gen.printf(`// generatedKind ties a Terraform type suffix to its generated schemas; resource
// is nil for a Kind that has only a data source.
type generatedKind struct {
	typeName   string
	resource   func(legacy map[string]rschema.Attribute) rschema.Schema
	dataSource func(legacy map[string]dsschema.Attribute) dsschema.Schema
}

func generatedKinds() []generatedKind {
	return []generatedKind{
`)

	for _, kind := range kinds {
		name := goName(kind.Type)

		if kind.DataSourceOnly {
			gen.printf("{typeName: %q, dataSource: gen%sDataSourceSchema},\n", kind.Type, name)

			continue
		}

		gen.printf("{typeName: %q, resource: gen%sSchema, dataSource: gen%sDataSourceSchema},\n", kind.Type, name, name)
	}

	gen.printf("}\n}\n")

	return gen.file("schemagen")
}
