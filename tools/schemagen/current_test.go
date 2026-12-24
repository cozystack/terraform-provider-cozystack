package main

import (
	"bytes"
	"os"
	"path/filepath"
	"slices"
	"testing"
)

const providerDir = "../../internal/provider"

func TestGeneratedFilesAreCurrent(t *testing.T) {
	t.Parallel()

	files, err := generate("definitions/"+definitionsVersion, "overrides", "cozystack "+definitionsVersion)
	if err != nil {
		t.Fatal(err)
	}

	committed, err := filepath.Glob(filepath.Join(providerDir, "zz_*_gen.go"))
	if err != nil {
		t.Fatal(err)
	}

	names := make([]string, 0, len(committed))
	for _, path := range committed {
		names = append(names, filepath.Base(path))
	}

	want := make([]string, 0, len(files))
	for name := range files {
		want = append(want, name)
	}

	slices.Sort(want)

	if !slices.Equal(names, want) {
		t.Errorf("generated files in %s = %v, want %v", providerDir, names, want)
	}

	for name, code := range files {
		onDisk, err := os.ReadFile(filepath.Join(providerDir, name))
		if err == nil && !bytes.Equal(onDisk, code) {
			t.Errorf("%s is stale; run go run ./tools/schemagen from the repository root", name)
		}
	}
}
