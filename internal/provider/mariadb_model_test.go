package provider

import (
	"context"
	"testing"

	"github.com/cozystack/cozystack/api/apps/v1alpha1/mariadb"
	"github.com/cozystack/terraform-provider-cozystack/internal/client"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

func fullMariadbModel() mariadbModel {
	usersType := types.ObjectType{AttrTypes: mariadbUserObjectType()}

	return mariadbModel{
		Name:            types.StringValue("db"),
		Namespace:       types.StringValue("tenant-root"),
		Replicas:        types.Int64Value(2),
		Resources:       resourcesBlock(),
		ResourcesPreset: types.StringValue("t1.nano"),
		Size:            types.StringValue("10Gi"),
		StorageClass:    types.StringValue(""),
		External:        types.BoolValue(false),
		Version:         types.StringValue("v11.8"),
		Users: types.MapValueMust(usersType, map[string]attr.Value{
			"app": types.ObjectValueMust(mariadbUserObjectType(), map[string]attr.Value{
				"max_user_connections": types.Int64Value(10),
			}),
		}),
		Databases: types.MapNull(types.ObjectType{AttrTypes: rolesEntryObjectType()}),

		SchedulingClass: types.StringValue("gpu-west"),
	}
}

func TestMariadbExpand_Users(t *testing.T) {
	t.Parallel()

	model := fullMariadbModel()

	got, diags := model.expand(context.Background())
	if diags.HasError() {
		t.Fatalf("expand diagnostics: %v", diags)
	}

	users, _ := got.Spec["users"].(map[string]any)
	app, _ := users["app"].(map[string]any)
	if app["maxUserConnections"] != int64(10) {
		t.Errorf("users.app.maxUserConnections = %v, want 10", app["maxUserConnections"])
	}
}

// Map entries are outside the recursive ConfigSpec guard, so check a user
// explicitly to catch fields added to or removed from the API.
func TestMariadbExpandUserKeysMatchUserSpec(t *testing.T) {
	t.Parallel()

	model := fullMariadbModel()

	got, diags := model.expand(context.Background())
	if diags.HasError() {
		t.Fatalf("expand diagnostics: %v", diags)
	}

	assertSpecCoverage(t, nestedSpec(t, got.Spec, "users", "app"), mariadb.User{})
}

func TestMariadbFlatten_RoundTrip(t *testing.T) {
	t.Parallel()

	app := &client.Application{
		Name:      "db",
		Namespace: "tenant-root",
		Spec: map[string]any{
			"replicas":        int64(2),
			"resourcesPreset": "t1.nano",
			"size":            "10Gi",
			"storageClass":    "",
			"external":        false,
			"version":         "v10.11",
			"resources":       map[string]any{},
			"users":           map[string]any{"app": map[string]any{"maxUserConnections": int64(5)}},
			"databases":       map[string]any{"appdb": map[string]any{"roles": map[string]any{"admin": []any{"app"}}}},
		},
		Status: client.ApplicationStatus{Version: "1.0.0", Ready: true},
	}

	var model mariadbModel

	if diags := model.flatten(app); diags.HasError() {
		t.Fatalf("flatten diagnostics: %v", diags)
	}

	if model.Version.ValueString() != "v10.11" {
		t.Errorf("version = %q, want v10.11", model.Version.ValueString())
	}
	if _, ok := model.Databases.Elements()["appdb"]; !ok {
		t.Errorf("databases missing appdb")
	}
}

// TestMariadbExpandKeysMatchConfigSpec excludes the deprecated inline backup
// block and the pinned API's unmodelled TLS block.
func TestMariadbExpandKeysMatchConfigSpec(t *testing.T) {
	t.Parallel()

	model := fullMariadbModel()

	got, diags := model.expand(context.Background())
	if diags.HasError() {
		t.Fatalf("expand diagnostics: %v", diags)
	}

	assertSpecCoverage(t, got.Spec, mariadb.ConfigSpec{}, "backup", "tls")
}
