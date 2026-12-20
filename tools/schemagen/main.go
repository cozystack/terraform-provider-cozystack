// Command schemagen generates the Terraform schemas of the Cozystack
// application Kinds from the openAPISchema of their ApplicationDefinitions and
// one override file per Kind.
package main

import (
	"cmp"
	"flag"
	"io"
	"log/slog"
	"os"
	"strings"

	"github.com/cockroachdb/errors"
)

const apiModule = "github.com/cozystack/cozystack/api/apps/v1alpha1"

func main() {
	err := run(os.Args[1:], os.Stdout)
	if err != nil {
		slog.Error("schemagen failed", "error", err)
		os.Exit(1)
	}
}

func run(args []string, out io.Writer) error {
	if len(args) > 0 && args[0] == "changelog" {
		return runChangelog(args[1:], out)
	}

	flags := flag.NewFlagSet("schemagen", flag.ContinueOnError)

	definitions := flags.String("definitions", "",
		"directory of ApplicationDefinition files (default tools/schemagen/definitions/<the Cozystack API version go.mod requires>)")
	overrides := flags.String("overrides", "tools/schemagen/overrides", "directory of override files")
	outDir := flags.String("out", "internal/provider", "directory the generated files are written to")
	source := flags.String("source", "", "schema source named in the generated file header (default cozystack <that version>)")

	err := flags.Parse(args)
	if errors.Is(err, flag.ErrHelp) {
		return nil
	}

	if err != nil {
		return errors.Wrap(err, "parse arguments")
	}

	if *definitions == "" || *source == "" {
		version, err := apiVersion("go.mod")
		if err != nil {
			return err
		}

		*definitions = cmp.Or(*definitions, "tools/schemagen/definitions/"+version)
		*source = cmp.Or(*source, "cozystack "+version)
	}

	files, err := generate(*definitions, *overrides, *source)
	if err != nil {
		return err
	}

	return writeFiles(*outDir, files)
}

func apiVersion(goMod string) (string, error) {
	data, err := os.ReadFile(goMod)
	if err != nil {
		return "", errors.Wrapf(err, "read %s", goMod)
	}

	for line := range strings.Lines(string(data)) {
		fields := strings.Fields(strings.TrimPrefix(strings.TrimSpace(line), "require "))
		if len(fields) >= 2 && fields[0] == apiModule {
			return fields[1], nil
		}
	}

	return "", errors.Newf("%s does not require %s", goMod, apiModule)
}
