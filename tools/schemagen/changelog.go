package main

import (
	"cmp"
	"flag"
	"io"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/cockroachdb/errors"
)

type changelogEntry struct {
	shape, mode, defaultValue, validators, planModifiers string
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

	_, err = os.Stat(flags.Arg(0))
	if err != nil {
		return errors.Wrap(err, "old definitions")
	}

	paths, err := filepath.Glob(filepath.Join(*overridesDir, "*.yaml"))
	if err != nil {
		return errors.Wrap(err, "list override files")
	}

	sections := map[string]string{}

	for _, path := range paths {
		overrides, err := loadOverrides(path)
		if err != nil {
			return err
		}

		before, err := changelogEntries(filepath.Join(flags.Arg(0), overrides.Definition), overrides, true)
		if err != nil {
			return err
		}

		after, err := changelogEntries(filepath.Join(flags.Arg(1), overrides.Definition), overrides, false)
		if err != nil {
			return err
		}

		if lines := compareEntries(before, after); len(lines) > 0 {
			sections[overrides.Type] = "## cozystack_" + overrides.Type + "\n\n" + strings.Join(lines, "\n") + "\n"
		}
	}

	var text strings.Builder

	text.WriteString("# Attribute changes from " + filepath.Base(flags.Arg(0)) + " to " + filepath.Base(flags.Arg(1)) + "\n")

	for _, typeName := range slices.Sorted(maps.Keys(sections)) {
		text.WriteString("\n" + sections[typeName])
	}

	_, err = io.WriteString(out, text.String())

	return errors.Wrap(err, "write changelog")
}

func changelogEntries(path string, overrides *kindOverrides, missingIsEmpty bool) (map[string]changelogEntry, error) {
	def, err := loadDefinition(path)
	if missingIsEmpty && errors.Is(err, fs.ErrNotExist) {
		return map[string]changelogEntry{}, nil
	}

	if err != nil {
		return nil, err
	}

	attrs, err := buildRoot(def.schema)
	if err != nil {
		return nil, errors.Wrapf(err, "%s", path)
	}

	index := indexAttributes(attrs)
	for specPath, override := range overrides.Attributes {
		if field, ok := index[specPath]; ok && override.Name != "" {
			field.Name = override.Name
		}
	}

	hidden := slices.Clone(overrides.Skip)

	for _, key := range overrides.Resource.Replace {
		if slices.Contains(overrides.DataSource.Replace, key) {
			hidden = append(hidden, key)
		}
	}

	out := map[string]changelogEntry{}
	addEntries(prune(attrs, hidden), "", out)

	return out, nil
}

func addEntries(attrs []*attr, prefix string, out map[string]changelogEntry) {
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
		}

		addEntries(field.Children, prefix+field.Name+".", out)
	}
}

func compareEntries(before, after map[string]changelogEntry) []string {
	var added, changed, removed []string

	for _, path := range slices.Sorted(maps.Keys(after)) {
		now := after[path]

		was, ok := before[path]
		if !ok {
			added = append(added, "- Added `"+path+"`: "+strings.Join(now.details(), ", ")+".")

			continue
		}

		if differences := entryDifferences(was, now); len(differences) > 0 {
			changed = append(changed, "- Changed `"+path+"`: "+strings.Join(differences, "; ")+".")
		}
	}

	for _, path := range slices.Sorted(maps.Keys(before)) {
		if _, ok := after[path]; !ok {
			removed = append(removed, "- Removed `"+path+"`.")
		}
	}

	return slices.Concat(added, changed, removed)
}

func (e changelogEntry) details() []string {
	out := []string{e.shape, e.mode}

	for _, field := range []struct{ name, value string }{
		{"default", e.defaultValue}, {"validators", e.validators}, {"plan modifiers", e.planModifiers},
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
