package provider

import (
	"context"
	"testing"

	"github.com/cozystack/cozystack/api/apps/v1alpha1/bucket"
	"github.com/cozystack/terraform-provider-cozystack/internal/client"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
)

func bucketUsersValue(t *testing.T, users map[string]bool) types.Map {
	t.Helper()

	elementType := types.ObjectType{AttrTypes: bucketUserObjectType()}
	elements := make(map[string]attr.Value, len(users))

	for name, readonly := range users {
		elements[name] = types.ObjectValueMust(bucketUserObjectType(), map[string]attr.Value{
			"readonly": types.BoolValue(readonly),
		})
	}

	return types.MapValueMust(elementType, elements)
}

func TestBucketExpand_Users(t *testing.T) {
	t.Parallel()

	model := bucketModel{
		Name:        types.StringValue("assets"),
		Namespace:   types.StringValue("tenant-root"),
		Locking:     types.BoolValue(true),
		StoragePool: types.StringValue(""),
		Users:       bucketUsersValue(t, map[string]bool{"reader": true, "writer": false}),
	}

	got, diags := model.expand(context.Background())
	if diags.HasError() {
		t.Fatalf("expand diagnostics: %v", diags)
	}

	if got.Spec["locking"] != true {
		t.Errorf("spec.locking = %v, want true", got.Spec["locking"])
	}

	users, ok := got.Spec["users"].(map[string]any)
	if !ok {
		t.Fatalf("spec.users type = %T, want map", got.Spec["users"])
	}

	reader, _ := users["reader"].(map[string]any)
	if reader["readonly"] != true {
		t.Errorf("users.reader.readonly = %v, want true", reader["readonly"])
	}

	writer, _ := users["writer"].(map[string]any)
	if writer["readonly"] != false {
		t.Errorf("users.writer.readonly = %v, want false", writer["readonly"])
	}
}

func TestBucketFlatten_RoundTrip(t *testing.T) {
	t.Parallel()

	app := &client.Application{
		Name:      "assets",
		Namespace: "tenant-root",
		Spec: map[string]any{
			"locking":     false,
			"storagePool": "pool-a",
			"users":       map[string]any{"reader": map[string]any{"readonly": true}},
		},
		Status: client.ApplicationStatus{Version: "1.0.0", Ready: true},
	}

	var model bucketModel

	if diags := model.flatten(app); diags.HasError() {
		t.Fatalf("flatten diagnostics: %v", diags)
	}

	if model.StoragePool.ValueString() != "pool-a" {
		t.Errorf("storage_pool = %q, want pool-a", model.StoragePool.ValueString())
	}

	users := model.Users.Elements()
	if _, ok := users["reader"]; !ok {
		t.Errorf("users missing reader: %v", users)
	}
}

func TestBucketFlatten_EmptyUsersIsNull(t *testing.T) {
	t.Parallel()

	app := &client.Application{
		Name:      "assets",
		Namespace: "tenant-root",
		Spec:      map[string]any{"users": map[string]any{}},
	}

	var model bucketModel

	if diags := model.flatten(app); diags.HasError() {
		t.Fatalf("flatten diagnostics: %v", diags)
	}

	if !model.Users.IsNull() {
		t.Errorf("empty users should flatten to null")
	}
}

// TestBucketExpandKeysMatchConfigSpec guards against field-name drift.
func TestBucketExpandKeysMatchConfigSpec(t *testing.T) {
	t.Parallel()

	model := bucketModel{
		Name:       types.StringValue("assets"),
		Namespace:  types.StringValue("tenant-root"),
		Users:      types.MapNull(types.ObjectType{AttrTypes: bucketUserObjectType()}),
		UI:         types.BoolValue(false),
		PublicRead: types.BoolValue(true),

		SchedulingClass: types.StringValue("gpu-west"),
	}

	got, diags := model.expand(context.Background())
	if diags.HasError() {
		t.Fatalf("expand diagnostics: %v", diags)
	}

	assertSpecCoverage(t, got.Spec, bucket.ConfigSpec{},
		"lockingDefaultRetention",
	)
}

// The server-defaulted toggles are written only when configured, so an unset
// attribute leaves the server's default in charge; a configured false is
// still written.
func TestBucketExpand_ServerDefaultedTogglesOnlyWhenSet(t *testing.T) {
	t.Parallel()

	toggles := map[string]func(*bucketModel) *types.Bool{
		"ui":         func(m *bucketModel) *types.Bool { return &m.UI },
		"publicRead": func(m *bucketModel) *types.Bool { return &m.PublicRead },
	}

	for key, field := range toggles {
		for name, value := range map[string]types.Bool{"null": types.BoolNull(), "unknown": types.BoolUnknown()} {
			model := bucketModel{Users: types.MapNull(types.ObjectType{AttrTypes: bucketUserObjectType()})}
			*field(&model) = value

			got, diags := model.expand(context.Background())
			if diags.HasError() {
				t.Fatalf("%s %s: expand diagnostics: %v", key, name, diags)
			}

			if _, ok := got.Spec[key]; ok {
				t.Errorf("%s present for a %s attribute, want omitted", key, name)
			}
		}

		model := bucketModel{Users: types.MapNull(types.ObjectType{AttrTypes: bucketUserObjectType()})}
		*field(&model) = types.BoolValue(false)

		got, diags := model.expand(context.Background())
		if diags.HasError() {
			t.Fatalf("%s: expand diagnostics: %v", key, diags)
		}

		if value, ok := got.Spec[key]; !ok || value != false {
			t.Errorf("%s = %#v for a configured false, want false", key, got.Spec[key])
		}
	}
}

// The toggles have server defaults the apiserver returns on every read, and
// ui defaults to true: an absent key must not read back as false.
func TestBucketFlatten_ServerDefaultedToggles(t *testing.T) {
	t.Parallel()

	toggles := map[string]func(*bucketModel) types.Bool{
		"ui":         func(m *bucketModel) types.Bool { return m.UI },
		"publicRead": func(m *bucketModel) types.Bool { return m.PublicRead },
	}

	for key, field := range toggles {
		var absent bucketModel

		if diags := absent.flatten(&client.Application{Spec: map[string]any{}}); diags.HasError() {
			t.Fatalf("%s: flatten diagnostics: %v", key, diags)
		}

		if !field(&absent).IsNull() {
			t.Errorf("%s = %v for an absent key, want null", key, field(&absent))
		}

		for _, want := range []bool{true, false} {
			var model bucketModel

			if diags := model.flatten(&client.Application{Spec: map[string]any{key: want}}); diags.HasError() {
				t.Fatalf("%s: flatten diagnostics: %v", key, diags)
			}

			if got := field(&model); !got.Equal(types.BoolValue(want)) {
				t.Errorf("%s = %v, want %v", key, got, want)
			}
		}
	}
}

// Computed without a provider default: the server's value is read back, and
// nothing the provider defaults is written in its place.
func TestBucketSchema_ServerDefaultedToggles(t *testing.T) {
	t.Parallel()

	for _, name := range []string{"ui", "public_read"} {
		attribute, ok := bucketSchema().Attributes[name].(schema.BoolAttribute)
		if !ok {
			t.Fatalf("%s is not a bool attribute", name)
		}

		if !attribute.Optional || !attribute.Computed || attribute.Default != nil {
			t.Errorf("%s optional=%v computed=%v default=%v, want optional and computed with no default",
				name, attribute.Optional, attribute.Computed, attribute.Default)
		}
	}
}

// The data source binds bucketModel to its own schema; a tfsdk tag missing
// there fails only at runtime.
func TestBucketModelFitsBothSchemas(t *testing.T) {
	t.Parallel()

	ctx := context.Background()

	var dataSource datasource.SchemaResponse

	(&bucketDataSource{}).Schema(ctx, datasource.SchemaRequest{}, &dataSource)

	model := bucketModel{
		Name:      types.StringValue("assets"),
		Namespace: types.StringValue("tenant-root"),
		Users:     types.MapNull(types.ObjectType{AttrTypes: bucketUserObjectType()}),
		Credentials: types.MapNull(types.ObjectType{
			AttrTypes: bucketCredentialsObjectType(),
		}),
		UI:         types.BoolValue(false),
		PublicRead: types.BoolValue(true),
	}

	dataSourceState := tfsdk.State{
		Schema: dataSource.Schema,
		Raw:    tftypes.NewValue(dataSource.Schema.Type().TerraformType(ctx), nil),
	}

	if diags := dataSourceState.Set(ctx, &model); diags.HasError() {
		t.Fatalf("data source state.Set: %v", diags)
	}

	resourceModel := bucketResourceModel{bucketModel: model}
	resourceState := tfsdk.State{
		Schema: bucketSchema(),
		Raw:    tftypes.NewValue(bucketSchema().Type().TerraformType(ctx), nil),
	}

	if diags := resourceState.Set(ctx, &resourceModel); diags.HasError() {
		t.Fatalf("resource state.Set: %v", diags)
	}
}
