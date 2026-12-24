// Command schemagen generates the Terraform schemas of the Cozystack
// application Kinds from the openAPISchema of their ApplicationDefinitions and
// one override file per Kind.
package main

import (
	"flag"
	"log/slog"
	"os"
)

const definitionsVersion = "v1.8.0"

func main() {
	definitions := flag.String("definitions", "tools/schemagen/definitions/"+definitionsVersion, "directory of ApplicationDefinition files")
	overrides := flag.String("overrides", "tools/schemagen/overrides", "directory of override files")
	out := flag.String("out", "internal/provider", "directory the generated files are written to")
	source := flag.String("source", "cozystack "+definitionsVersion, "schema source named in the generated file header")

	flag.Parse()

	files, err := generate(*definitions, *overrides, *source)
	if err == nil {
		err = writeFiles(*out, files)
	}

	if err != nil {
		slog.Error("schemagen failed", "error", err)
		os.Exit(1)
	}
}
