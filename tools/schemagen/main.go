// Command schemagen derives Terraform schemas for the Cozystack provider from
// the openAPISchema of the ApplicationDefinitions.
//
//	schemagen inventory <definition.yaml>...
//	schemagen gen -out <dir> <definition.yaml>...
package main

import (
	"flag"
	"log/slog"
	"os"
	"path/filepath"

	"github.com/cockroachdb/errors"
)

func main() {
	if len(os.Args) < 2 {
		slog.Error("usage: schemagen inventory|gen [-out dir] <definition.yaml>...")
		os.Exit(2)
	}

	var err error

	switch os.Args[1] {
	case "inventory":
		err = runInventory(os.Args[2:])
	case "gen":
		err = runGen(os.Args[2:])
	default:
		err = errors.Newf("unknown command %q", os.Args[1])
	}

	if err != nil {
		slog.Error("schemagen failed", "error", err)
		os.Exit(1)
	}
}

func loadAll(paths []string) ([]*appDefinition, error) {
	defs := make([]*appDefinition, 0, len(paths))

	for _, path := range paths {
		def, err := loadDefinition(path)
		if err != nil {
			return nil, err
		}

		defs = append(defs, def)
	}

	return defs, nil
}

func runInventory(args []string) error {
	defs, err := loadAll(args)
	if err != nil {
		return err
	}

	writeInventory(os.Stdout, defs)

	return nil
}

func runGen(args []string) error {
	flags := flag.NewFlagSet("gen", flag.ContinueOnError)
	out := flags.String("out", ".", "directory the generated files are written to")
	source := flags.String("source", "", "label of the schema source for the file header, e.g. cozystack v1.8.0")

	err := flags.Parse(args)
	if err != nil {
		return errors.Wrap(err, "parse flags")
	}

	defs, err := loadAll(flags.Args())
	if err != nil {
		return err
	}

	for _, def := range defs {
		spec := kindSpec{
			Kind:       def.Spec.Application.Kind,
			TypeSuffix: typeSuffix(def),
			Source:     filepath.Base(def.path) + " (" + *source + ")",
			Root:       def.schema,
		}

		code, err := emitKind(spec, buildAttributes(def.schema, buildCtx{}))
		if err != nil {
			return err
		}

		target := filepath.Join(*out, "zz_schemagen_"+spec.TypeSuffix+".go")

		err = os.WriteFile(target, code, 0o600)
		if err != nil {
			return errors.Wrapf(err, "write %s", target)
		}

		slog.Info("generated", "kind", spec.Kind, "file", target)
	}

	return nil
}
