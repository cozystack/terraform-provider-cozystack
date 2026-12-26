package provider

import (
	"context"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/cozystack/terraform-provider-cozystack/internal/client"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"sigs.k8s.io/yaml"
)

func TestDescriptorsMatchTheDefinitions(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	prov := New("test")()
	checked := map[string]bool{}

	check := func(what, typeName string, registered any) {
		name := strings.TrimPrefix(typeName, "cozystack_")

		kind, plural, ok := definedNames(t, name)
		if !ok {
			return
		}

		checked[name] = true

		res := reflect.ValueOf(registered).Elem().FieldByName("res")
		if name == "redis" {
			res = reflect.ValueOf(client.RedisResource())
		}

		if !res.IsValid() {
			t.Fatalf("%s %s: no descriptor in %T", what, name, registered)
		}

		if got := res.FieldByName("Kind").String(); got != kind {
			t.Errorf("%s %s: kind = %q, want %q", what, name, got, kind)
		}

		if got := res.FieldByName("Resource").String(); got != plural {
			t.Errorf("%s %s: plural = %q, want %q", what, name, got, plural)
		}
	}

	for _, factory := range prov.Resources(ctx) {
		r := factory()

		var meta resource.MetadataResponse

		r.Metadata(ctx, resource.MetadataRequest{ProviderTypeName: "cozystack"}, &meta)
		check("resource", meta.TypeName, r)
	}

	for _, factory := range prov.DataSources(ctx) {
		d := factory()

		var meta datasource.MetadataResponse

		d.Metadata(ctx, datasource.MetadataRequest{ProviderTypeName: "cozystack"}, &meta)
		check("data source", meta.TypeName, d)
	}

	for _, kind := range generatedKinds() {
		if !checked[kind.typeName] {
			t.Errorf("%s: no definition to compare with", kind.typeName)
		}
	}
}

// definedNames returns the kind and the plural of the definition that the
// override of typeName names; ok is false without an override.
func definedNames(t *testing.T, typeName string) (string, string, bool) {
	t.Helper()

	raw, err := os.ReadFile(filepath.Join("../../tools/schemagen/overrides", typeName+".yaml"))
	if os.IsNotExist(err) {
		return "", "", false
	}

	var override struct {
		Definition string `json:"definition"`
	}

	var definition struct {
		Spec struct {
			Application struct {
				Kind   string `json:"kind"`
				Plural string `json:"plural"`
			} `json:"application"`
		} `json:"spec"`
	}

	if err == nil {
		err = yaml.Unmarshal(raw, &override)
	}

	if err != nil {
		t.Fatal(err)
	}

	paths, err := filepath.Glob(filepath.Join("../../tools/schemagen/definitions/*", override.Definition))
	if err != nil || len(paths) != 1 {
		t.Fatalf("definitions of %s = %v, %v; want one", typeName, paths, err)
	}

	raw, err = os.ReadFile(paths[0])
	if err == nil {
		err = yaml.Unmarshal(raw, &definition)
	}

	if err != nil {
		t.Fatal(err)
	}

	return definition.Spec.Application.Kind, definition.Spec.Application.Plural, true
}
