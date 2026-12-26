package main

import (
	"cmp"
	"flag"
	"io"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/cockroachdb/errors"
)

type changelogEntry struct {
	shape, mode, defaultValue, validators, planModifiers, rules string

	// handWritten names the hand-written schema that has the attribute.
	handWritten string
}

type changelogKind struct {
	attributes map[string]changelogEntry
	nameLimits string
}

func runChangelog(args []string, out io.Writer) error {
	flags := flag.NewFlagSet("changelog", flag.ContinueOnError)
	flags.SetOutput(io.Discard)
	overridesDir := flags.String("overrides", "tools/schemagen/overrides", "directory of override files")

	err := flags.Parse(args)
	if err != nil {
		return errors.Wrap(err, "parse arguments")
	}

	if flags.NArg() != 2 {
		return errors.New("usage: schemagen changelog [-overrides dir] <old definitions> <new definitions>")
	}

	oldDir, newDir := flags.Arg(0), flags.Arg(1)

	before, err := loadDefinitions(oldDir)
	if err != nil {
		return errors.Wrap(err, "old definitions")
	}

	after, err := loadDefinitions(newDir)
	if err != nil {
		return errors.Wrap(err, "new definitions")
	}

	paths, err := filepath.Glob(filepath.Join(*overridesDir, "*.yaml"))
	if err != nil {
		return errors.Wrap(err, "list override files")
	}

	sections, compared, err := changelogSections(before, after, paths)
	if err != nil {
		return err
	}

	_, err = io.WriteString(out, changelogText(filepath.Base(oldDir), filepath.Base(newDir), removedDefinitions(before, after, compared), sections))

	return errors.Wrap(err, "write changelog")
}

// changelogSections compares the definitions of each override file. The second
// result tells, by old file name, whether the new release has a counterpart.
func changelogSections(before, after definitionSet, paths []string) (map[string]string, map[string]bool, error) {
	kinds := make([]*kindOverrides, 0, len(paths))
	claimed := map[[2]string]bool{}

	for _, path := range paths {
		overrides, err := loadOverrides(path)
		if err != nil {
			return nil, nil, err
		}

		kinds = append(kinds, overrides)
		claimed[[2]string{overrides.Kind, overrides.Definition}] = true
	}

	sections, compared := map[string]string{}, map[string]bool{}

	for i, overrides := range kinds {
		oldName, err := before.find(overrides, claimed)
		if err != nil {
			return nil, nil, errors.Wrapf(err, "%s: old definitions", paths[i])
		}

		newName, err := after.find(overrides, claimed)
		if err != nil {
			return nil, nil, errors.Wrapf(err, "%s: new definitions", paths[i])
		}

		compared[oldName] = compared[oldName] || newName != ""

		lines, err := changelogLines(before[oldName], after[newName], overrides)
		if err != nil {
			return nil, nil, errors.Wrapf(err, "%s", paths[i])
		}

		if len(lines) > 0 {
			sections[overrides.Type] = "## cozystack_" + overrides.Type + "\n\n" + strings.Join(lines, "\n") + "\n"
		}
	}

	return sections, compared, nil
}

// definitionSet holds the definitions of one release by file name.
type definitionSet map[string]*appDefinition

func (s definitionSet) ofKind(kind string) []string {
	var names []string

	for _, name := range slices.Sorted(maps.Keys(s)) {
		if s[name].Spec.Application.Kind == kind {
			names = append(names, name)
		}
	}

	return names
}

// find returns the file name of the definition the overrides describe, empty
// when the release has none. A renamed file is found by its Kind, unless
// another override file claims it.
func (s definitionSet) find(overrides *kindOverrides, claimed map[[2]string]bool) (string, error) {
	names := s.ofKind(overrides.Kind)
	if slices.Contains(names, overrides.Definition) {
		return overrides.Definition, nil
	}

	names = slices.DeleteFunc(names, func(name string) bool { return claimed[[2]string{overrides.Kind, name}] })

	switch len(names) {
	case 0:
		return "", nil
	case 1:
		return names[0], nil
	}

	return "", errors.Newf("no %s, and %s all declare Kind %s", overrides.Definition, strings.Join(names, ", "), overrides.Kind)
}

func changelogText(oldName, newName string, removed []string, sections map[string]string) string {
	var text strings.Builder

	text.WriteString("# Attribute changes from " + oldName + " to " + newName + "\n")

	if len(removed) > 0 {
		text.WriteString("\n")
	}

	for _, line := range removed {
		text.WriteString(line + "\n")
	}

	for _, typeName := range slices.Sorted(maps.Keys(sections)) {
		text.WriteString("\n" + sections[typeName])
	}

	return text.String()
}

func loadDefinitions(dir string) (definitionSet, error) {
	_, err := os.Stat(dir)
	if err != nil {
		return nil, errors.Wrap(err, "read directory")
	}

	paths, err := filepath.Glob(filepath.Join(dir, "*.yaml"))
	if err != nil {
		return nil, errors.Wrap(err, "list files")
	}

	out := make(definitionSet, len(paths))

	for _, path := range paths {
		def, err := loadDefinition(path)
		if err != nil {
			return nil, err
		}

		out[filepath.Base(path)] = def
	}

	return out, nil
}

// changelogLines compares the definitions of one Terraform type; one that only
// the old release has is listed as removed instead.
func changelogLines(before, after *appDefinition, overrides *kindOverrides) ([]string, error) {
	if after == nil {
		if before == nil {
			return nil, errors.Newf("neither directory has a definition of Kind %s", overrides.Kind)
		}

		return nil, nil
	}

	was, err := newChangelogKind(before, overrides)
	if err != nil {
		return nil, errors.Wrap(err, "old definition")
	}

	now, err := newChangelogKind(after, overrides)
	if err != nil {
		return nil, errors.Wrap(err, "new definition")
	}

	return compareKinds(was, now), nil
}

// removedDefinitions reports what only the old release has.
func removedDefinitions(before, after definitionSet, compared map[string]bool) []string {
	var kinds, definitions []string

	for _, name := range slices.Sorted(maps.Keys(before)) {
		kind := before[name].Spec.Application.Kind
		remaining := after.ofKind(kind)

		switch {
		case len(remaining) == 0:
			kinds = append(kinds, "- Removed the Kind `"+kind+"`.")
		case !slices.Contains(remaining, name) && !compared[name]:
			definitions = append(definitions, "- Removed the definition `"+name+"` of the Kind `"+kind+"`.")
		}
	}

	slices.Sort(kinds)

	return slices.Concat(slices.Compact(kinds), definitions)
}

// newChangelogKind reads what a definition declares; a nil one declares nothing.
func newChangelogKind(def *appDefinition, overrides *kindOverrides) (changelogKind, error) {
	if def == nil {
		return changelogKind{}, nil
	}

	attrs, err := buildRoot(def.schema)
	if err != nil {
		return changelogKind{}, err
	}

	index := indexAttributes(attrs)
	for specPath := range overrides.Attributes {
		if name := overrides.Attributes[specPath].Name; index[specPath] != nil && name != "" {
			index[specPath].Name = name
		}
	}

	kind := changelogKind{attributes: map[string]changelogEntry{}, nameLimits: nameLimits(def.schema.CozyName)}

	for _, field := range prune(attrs, overrides.Skip) {
		handWritten := ""

		switch {
		case !slices.Contains(overrides.Resource.Replace, field.SpecKey):
		case slices.Contains(overrides.DataSource.Replace, field.SpecKey):
			handWritten = "schema"
		default:
			handWritten = "resource schema"
		}

		addEntries([]*attr{field}, "", handWritten, kind.attributes)
	}

	return kind, nil
}

func nameLimits(name *node) string {
	if name == nil {
		return ""
	}

	limits := stringValidators(name)
	for _, rule := range name.Validations {
		limits = append(limits, rule.Rule)
	}

	return strings.Join(limits, ", ")
}

func addEntries(attrs []*attr, prefix, handWritten string, out map[string]changelogEntry) {
	for _, field := range attrs {
		shape := field.Kind
		if field.Kind == kindList || field.Kind == kindMap {
			shape += " of " + cmp.Or(field.Elem, kindObject)
		}

		mode := "optional"

		switch {
		case field.Required:
			mode = "required"
		case field.Optional && field.Computed:
			mode = "optional+computed"
		}

		out[prefix+field.Name] = changelogEntry{
			shape: shape, mode: mode, defaultValue: field.Default,
			validators: strings.Join(field.Validators, ", "), planModifiers: strings.Join(field.PlanModifiers, ", "),
			rules: strings.Join(field.CrossFieldRules, "; "), handWritten: handWritten,
		}

		addEntries(field.Children, prefix+field.Name+".", handWritten, out)
	}
}

func compareKinds(before, after changelogKind) []string {
	lines := compareEntries(before.attributes, after.attributes)

	if before.nameLimits != after.nameLimits {
		lines = append(lines, "- Changed the limits on the object name: "+quoted(before.nameLimits)+" became "+quoted(after.nameLimits)+".")
	}

	return lines
}

func compareEntries(before, after map[string]changelogEntry) []string {
	var added, changed, removed []string

	for _, path := range slices.Sorted(maps.Keys(after)) {
		now := after[path]

		was, ok := before[path]
		if !ok {
			added = append(added, "- Added `"+path+"`: "+strings.Join(now.details(), ", ")+now.lineEnd())

			continue
		}

		if differences := entryDifferences(was, now); len(differences) > 0 {
			changed = append(changed, "- Changed `"+path+"`: "+strings.Join(differences, "; ")+now.lineEnd())
		}
	}

	for _, path := range slices.Sorted(maps.Keys(before)) {
		if _, ok := after[path]; !ok {
			removed = append(removed, "- Removed `"+path+"`"+before[path].lineEnd())
		}
	}

	return slices.Concat(added, changed, removed)
}

// lineEnd marks an attribute that the generated resource schema lacks.
func (e changelogEntry) lineEnd() string {
	if e.handWritten != "" {
		return "; check the hand-written " + e.handWritten + "."
	}

	return "."
}

func (e changelogEntry) details() []string {
	out := []string{e.shape, e.mode}

	for _, field := range []struct{ name, value string }{
		{"default", e.defaultValue},
		{"validators", e.validators},
		{"plan modifiers", e.planModifiers},
		{"CEL rules", e.rules},
	} {
		if field.value != "" {
			out = append(out, field.name+" "+quoted(field.value))
		}
	}

	return out
}

func entryDifferences(was, now changelogEntry) []string {
	var out []string

	for _, field := range []struct{ name, was, now string }{
		{"type", was.shape, now.shape},
		{"mode", was.mode, now.mode},
		{"default", quoted(was.defaultValue), quoted(now.defaultValue)},
		{"validators", quoted(was.validators), quoted(now.validators)},
		{"plan modifiers", quoted(was.planModifiers), quoted(now.planModifiers)},
		{"CEL rules", quoted(was.rules), quoted(now.rules)},
	} {
		if field.was != field.now {
			out = append(out, field.name+" "+field.was+" became "+field.now)
		}
	}

	return out
}

func quoted(value string) string {
	switch {
	case value == "":
		return "none"
	case strings.Contains(value, "`"):
		return "`` " + value + " ``"
	}

	return "`" + value + "`"
}
