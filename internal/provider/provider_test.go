package provider_test

import (
	"context"
	"testing"

	"github.com/cozystack/terraform-provider-cozystack/internal/provider"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	fwprovider "github.com/hashicorp/terraform-plugin-framework/provider"
	"github.com/hashicorp/terraform-plugin-framework/resource"
)

func TestProviderMetadata(t *testing.T) {
	t.Parallel()

	p := provider.New("1.2.3")()

	var resp fwprovider.MetadataResponse

	p.Metadata(context.Background(), fwprovider.MetadataRequest{}, &resp)

	if resp.TypeName != "cozystack" {
		t.Errorf("TypeName = %q, want cozystack", resp.TypeName)
	}
	if resp.Version != "1.2.3" {
		t.Errorf("Version = %q, want 1.2.3", resp.Version)
	}
}

func TestProviderSchema(t *testing.T) {
	t.Parallel()

	p := provider.New("test")()

	var resp fwprovider.SchemaResponse

	p.Schema(context.Background(), fwprovider.SchemaRequest{}, &resp)

	if resp.Diagnostics.HasError() {
		t.Fatalf("Schema produced diagnostics: %v", resp.Diagnostics)
	}

	want := []string{
		"host",
		"token",
		"cluster_ca_certificate",
		"insecure",
		"config_path",
		"config_context",
		"in_cluster",
	}

	for _, name := range want {
		if _, ok := resp.Schema.Attributes[name]; !ok {
			t.Errorf("provider schema missing attribute %q", name)
		}
	}

	token, ok := resp.Schema.Attributes["token"]
	if !ok || !token.IsSensitive() {
		t.Errorf("token attribute should be marked sensitive")
	}
}

// TestReadOnlyKindsAreDataSourcesOnly pins kinds the Cozystack API serves
// read-only: a managed resource for them could never be created or destroyed.
func TestReadOnlyKindsAreDataSourcesOnly(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	p := provider.New("test")()

	resources := map[string]bool{}

	for _, factory := range p.Resources(ctx) {
		var metadata resource.MetadataResponse

		factory().Metadata(ctx, resource.MetadataRequest{ProviderTypeName: "cozystack"}, &metadata)
		resources[metadata.TypeName] = true
	}

	if !resources["cozystack_tenant"] {
		t.Fatal("cozystack_tenant is missing from the resources: the enumeration is broken")
	}

	dataSources := map[string]bool{}

	for _, factory := range p.DataSources(ctx) {
		var metadata datasource.MetadataResponse

		factory().Metadata(ctx, datasource.MetadataRequest{ProviderTypeName: "cozystack"}, &metadata)
		dataSources[metadata.TypeName] = true
	}

	for _, name := range []string{"cozystack_tenant_namespace", "cozystack_tenant_module"} {
		if resources[name] {
			t.Errorf("%s is registered as a managed resource", name)
		}

		if !dataSources[name] {
			t.Errorf("%s is not registered as a data source", name)
		}
	}
}
