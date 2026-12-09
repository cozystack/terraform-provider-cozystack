package provider

import (
	"context"
	"testing"

	"github.com/cozystack/terraform-provider-cozystack/internal/client"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
)

func TestMarkerModel_Flatten(t *testing.T) {
	t.Parallel()

	var model markerModel

	out := &client.Application{Name: "tenant-team", UID: "uid-1"}
	if diags := model.flatten(out); diags.HasError() {
		t.Fatalf("flatten diagnostics: %v", diags)
	}

	if model.ID.ValueString() != "tenant-team" || model.UID.ValueString() != "uid-1" {
		t.Errorf("id/uid = %q/%q, want tenant-team/uid-1 (cluster marker)", model.ID.ValueString(), model.UID.ValueString())
	}

	if namespace, name := model.identity(); namespace != "" || name != "tenant-team" {
		t.Errorf("identity = %q/%q, want cluster-scoped tenant-team", namespace, name)
	}
}

// TestTenantNamespaceDataSource_HasNoStatus pins the data source to what the
// object carries: a TenantNamespace has no status, so ready and chart_version
// could only ever read false and empty.
func TestTenantNamespaceDataSource_HasNoStatus(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	schema := tenantNamespaceDataSourceSchema()

	for _, name := range []string{attrReady, attrChartVersion} {
		if _, ok := schema.Attributes[name]; ok {
			t.Errorf("tenant_namespace data source has %q", name)
		}
	}

	var model markerModel

	if diags := model.flatten(&client.Application{Name: "tenant-team", UID: "uid-1"}); diags.HasError() {
		t.Fatalf("flatten diagnostics: %v", diags)
	}

	state := tfsdk.State{Schema: schema, Raw: tftypes.NewValue(schema.Type().TerraformType(ctx), nil)}
	if diags := state.Set(ctx, &model); diags.HasError() {
		t.Fatalf("model does not match the schema: %v", diags)
	}
}

func TestMarkerNsModel_Flatten(t *testing.T) {
	t.Parallel()

	var model markerNsModel

	out := &client.Application{Name: "etcd", Namespace: "tenant-root", UID: "uid-2"}
	if diags := model.flatten(out); diags.HasError() {
		t.Fatalf("flatten diagnostics: %v", diags)
	}

	if model.ID.ValueString() != "tenant-root/etcd" {
		t.Errorf("id = %q, want tenant-root/etcd", model.ID.ValueString())
	}

	if namespace, name := model.identity(); namespace != "tenant-root" || name != "etcd" {
		t.Errorf("identity = %q/%q, want tenant-root/etcd", namespace, name)
	}
}
