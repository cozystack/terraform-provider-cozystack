package main

import (
	"maps"
	"slices"
	"strings"
)

const (
	pkgContext = `"context"`
	pkgDiag    = `"github.com/hashicorp/terraform-plugin-framework/diag"`
)

type specField struct{ goName, goType, name string }

// specModel returns the fields of a Kind's generated spec model, one per
// spec attribute that the resource section does not replace, and the spec key
// of each of their attribute paths, list and map elements left out of the path,
// and those paths the API has a default for.
func (o *kindOverrides) specModel(attrs []*attr) ([]specField, map[string]string, []string) {
	var (
		fields   []specField
		defaults []string
	)

	keys := map[string]string{}

	for _, field := range attrs {
		if slices.Contains(o.Resource.Replace, field.SpecKey) {
			continue
		}

		goType := "types." + typeNames(field).valueType
		if field.Kind == kindJSON {
			goType = "jsontypes.Normalized"
		}

		fields = append(fields, specField{goFieldName(field.Name), goType, field.Name})
		defaults = append(defaults, addSpecKeys(keys, field, "")...)
	}

	slices.Sort(defaults)

	return fields, keys, defaults
}

// addSpecKeys adds the spec keys of field and the attributes below it, and
// returns the paths of those with a default.
func addSpecKeys(keys map[string]string, field *attr, parent string) []string {
	dotted := field.Name
	if parent != "" {
		dotted = parent + "." + field.Name
	}

	keys[dotted] = field.SpecKey

	var defaults []string
	if field.Default != "" {
		defaults = append(defaults, dotted)
	}

	for _, child := range field.Children {
		defaults = append(defaults, addSpecKeys(keys, child, dotted)...)
	}

	return defaults
}

func goFieldName(name string) string {
	initialisms := []string{"acl", "api", "cpu", "dns", "http", "https", "id", "ip", "json", "ssh", "tcp", "tls", "ttl", "udp", "ui", "uid", "uri", "url", "uuid", "vm"}

	parts := strings.Split(name, "_")
	for i, part := range parts {
		if slices.Contains(initialisms, part) {
			parts[i] = strings.ToUpper(part)
		} else {
			parts[i] = strings.ToUpper(part[:1]) + part[1:]
		}
	}

	return strings.Join(parts, "")
}

func (e *emitter) specModel(overrides *kindOverrides, attrs []*attr) {
	name := goName(overrides.Type)
	model := strings.ToLower(name[:1]) + name[1:] + "Spec"
	fields, keys, defaults := overrides.specModel(attrs)

	e.use(pkgContext)
	e.use(pkgDiag)
	e.printf("\ntype %s struct {\n", model)

	for _, field := range fields {
		if field.goType == "jsontypes.Normalized" {
			e.use(pkgJSONTypes)
		} else {
			e.use(pkgTypes)
		}

		e.printf("%s %s `tfsdk:%q`\n", field.goName, field.goType, field.name)
	}

	e.printf("}\n\nvar %sKeys = map[string]string{\n", model)

	for _, dotted := range slices.Sorted(maps.Keys(keys)) {
		e.printf("%q: %q,\n", dotted, keys[dotted])
	}

	e.printf("}\n\n")

	if overrides.DataSourceOnly {
		e.printf("func (s *%s) flattenSpec(ctx context.Context, spec map[string]any) diag.Diagnostics {\n"+
			"return flattenGeneratedDataSource(ctx, spec, s, gen%sDataSourceSchema(nil), %sKeys)\n}\n", model, name, model)

		return
	}

	e.printf("func (*%s) specKeys() map[string]string { return %sKeys }\n\n", model, model)
	e.printf("func (*%s) specDefaults() []string {\nreturn []string{\n", model)

	for _, dotted := range defaults {
		e.printf("%q,\n", dotted)
	}

	e.printf("}\n}\n\n")
	e.printf("func (s *%s) expandSpec(ctx context.Context) (map[string]any, diag.Diagnostics) {\n"+
		"return expandGeneratedSpec(ctx, s, gen%sSchema(nil), %sKeys)\n}\n\n", model, name, model)
	e.printf("func (s *%s) flattenSpec(ctx context.Context, spec map[string]any) diag.Diagnostics {\n"+
		"return flattenGeneratedSpec(ctx, spec, s, gen%sSchema(nil), %sKeys)\n}\n", model, name, model)
}
