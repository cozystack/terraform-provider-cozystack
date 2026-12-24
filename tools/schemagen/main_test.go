package main

import (
	"bytes"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func TestAPIVersionReadsTheRequirement(t *testing.T) {
	t.Parallel()

	tests := map[string]struct{ goMod, version, message string }{
		"require block": {
			"module x\n\nrequire (\n\tgithub.com/cockroachdb/errors v1.14.0\n\t" + apiModule + " v1.8.0\n)\n", "v1.8.0", "",
		},
		"single require":   {"module x\n\nrequire " + apiModule + " v1.9.0-rc.1\n", "v1.9.0-rc.1", ""},
		"indirect comment": {"module x\n\nrequire (\n\t" + apiModule + " v1.8.1 // indirect\n)\n", "v1.8.1", ""},
		"longer module":    {"module x\n\nrequire (\n\t" + apiModule + "/sub v1.0.0\n)\n", "", "does not require " + apiModule},
		"missing":          {"module x\n", "", "does not require " + apiModule},
	}

	for name, tt := range tests {
		path := filepath.Join(t.TempDir(), "go.mod")

		err := os.WriteFile(path, []byte(tt.goMod), 0o600)
		if err != nil {
			t.Fatal(err)
		}

		version, err := apiVersion(path)

		switch {
		case tt.message == "" && (err != nil || version != tt.version):
			t.Errorf("%s: version %q, error %v, want %q", name, version, err, tt.version)
		case tt.message != "" && (err == nil || !strings.Contains(err.Error(), tt.message)):
			t.Errorf("%s: error = %v, want one containing %q", name, err, tt.message)
		}
	}

	_, err := apiVersion(filepath.Join(t.TempDir(), "go.mod"))
	if err == nil || !strings.Contains(err.Error(), "read ") {
		t.Errorf("missing go.mod: error = %v, want the failed read reported", err)
	}
}

func generatedNames(t *testing.T, dir string) []string {
	t.Helper()

	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}

	names := make([]string, 0, len(entries))
	for _, entry := range entries {
		names = append(names, entry.Name())
	}

	return names
}

func assertMatchesCommitted(t *testing.T, written, committed string) {
	t.Helper()

	paths, err := filepath.Glob(filepath.Join(committed, "zz_*_gen.go"))
	if err != nil {
		t.Fatal(err)
	}

	want := make([]string, 0, len(paths))
	for _, path := range paths {
		want = append(want, filepath.Base(path))
	}

	if got := generatedNames(t, written); !slices.Equal(got, want) {
		t.Fatalf("generated %v, want %v", got, want)
	}

	for _, name := range want {
		got, err := os.ReadFile(filepath.Join(written, name))
		if err != nil {
			t.Fatal(err)
		}

		committedCode, err := os.ReadFile(filepath.Join(committed, name))
		if err != nil {
			t.Fatal(err)
		}

		if !bytes.Equal(got, committedCode) {
			t.Errorf("%s differs from the committed file", name)
		}
	}
}

func TestRunWithEveryPathNeedsNoGoMod(t *testing.T) {
	t.Parallel()

	version, err := apiVersion("../../go.mod")
	if err != nil {
		t.Fatal(err)
	}

	out := t.TempDir()

	err = run([]string{
		"-definitions", "definitions/" + version, "-overrides", "overrides", "-out", out, "-source", "cozystack " + version,
	}, &bytes.Buffer{})
	if err != nil {
		t.Fatal(err)
	}

	assertMatchesCommitted(t, out, providerDir)
}

func TestRunReadsGoModForAMissingPath(t *testing.T) {
	err := run(nil, &bytes.Buffer{})
	if err == nil || !strings.Contains(err.Error(), "read go.mod") {
		t.Errorf("without -definitions outside the repository root: error = %v, want the go.mod read reported", err)
	}

	t.Chdir("../..")

	out := t.TempDir()

	err = run([]string{"-out", out}, &bytes.Buffer{})
	if err != nil {
		t.Fatal(err)
	}

	assertMatchesCommitted(t, out, "internal/provider")
}

func TestRunDispatchesTheChangelog(t *testing.T) {
	t.Parallel()

	err := run([]string{"changelog"}, &bytes.Buffer{})
	if err == nil || !strings.Contains(err.Error(), "usage: schemagen changelog") {
		t.Errorf("changelog without directories: error = %v, want the changelog usage", err)
	}
}
