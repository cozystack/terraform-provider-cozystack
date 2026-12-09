package provider

import (
	"testing"

	"github.com/cozystack/terraform-provider-cozystack/internal/client"
)

func TestMarkerModel_Flatten(t *testing.T) {
	t.Parallel()

	var model markerModel

	out := &client.Application{Name: "tenant-team", UID: "uid-1", Status: client.ApplicationStatus{Ready: true}}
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
