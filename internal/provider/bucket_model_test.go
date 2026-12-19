package provider

import (
	"context"
	"testing"

	"github.com/cozystack/cozystack/api/apps/v1alpha1/bucket"
	"github.com/cozystack/terraform-provider-cozystack/internal/client"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/path"
	rschema "github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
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

		LockingDefaultRetention: types.BoolValue(false),

		SchedulingClass: types.StringValue("gpu-west"),
	}

	got, diags := model.expand(context.Background())
	if diags.HasError() {
		t.Fatalf("expand diagnostics: %v", diags)
	}

	assertSpecCoverage(t, got.Spec, bucket.ConfigSpec{})
}

func TestBucketExpand_ServerDefaultedTogglesOnlyWhenSet(t *testing.T) {
	t.Parallel()

	toggles := map[string]func(*bucketModel) *types.Bool{
		"ui":         func(m *bucketModel) *types.Bool { return &m.UI },
		"publicRead": func(m *bucketModel) *types.Bool { return &m.PublicRead },
		"lockingDefaultRetention": func(m *bucketModel) *types.Bool {
			return &m.LockingDefaultRetention
		},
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

		for _, configured := range []bool{false, true} {
			model := bucketModel{Users: types.MapNull(types.ObjectType{AttrTypes: bucketUserObjectType()})}
			*field(&model) = types.BoolValue(configured)

			got, diags := model.expand(context.Background())
			if diags.HasError() {
				t.Fatalf("%s %v: expand diagnostics: %v", key, configured, diags)
			}

			if value, ok := got.Spec[key]; !ok || value != configured {
				t.Errorf("%s = %#v for a configured %v, want %v", key, got.Spec[key], configured, configured)
			}
		}
	}
}

func TestBucketFlatten_ServerDefaultedToggles(t *testing.T) {
	t.Parallel()

	toggles := map[string]func(*bucketModel) types.Bool{
		"ui":         func(m *bucketModel) types.Bool { return m.UI },
		"publicRead": func(m *bucketModel) types.Bool { return m.PublicRead },
		"lockingDefaultRetention": func(m *bucketModel) types.Bool {
			return m.LockingDefaultRetention
		},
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

func TestBucketSchema_ServerDefaultedToggles(t *testing.T) {
	t.Parallel()

	for _, name := range []string{"ui", "locking_default_retention"} {
		attribute, ok := bucketSchema().Attributes[name].(rschema.BoolAttribute)
		if !ok {
			t.Fatalf("%s is not a bool attribute", name)
		}

		if !attribute.Optional || !attribute.Computed || attribute.Default != nil {
			t.Errorf("%s optional=%v computed=%v default=%v, want optional and computed with no default",
				name, attribute.Optional, attribute.Computed, attribute.Default)
		}
	}
}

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

		LockingDefaultRetention: types.BoolValue(false),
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

func bucketRaw(ctx context.Context, t *testing.T, model bucketModel) tftypes.Value {
	t.Helper()

	schema := bucketSchema()
	state := tfsdk.State{Schema: schema, Raw: tftypes.NewValue(schema.Type().TerraformType(ctx), nil)}

	resourceModel := bucketResourceModel{
		bucketModel:  model,
		WaitForReady: types.BoolValue(false),
		WaitTimeout:  types.StringValue("10m"),
	}

	if diags := state.Set(ctx, &resourceModel); diags.HasError() {
		t.Fatalf("state.Set: %v", diags)
	}

	return state.Raw
}

func TestBucketLockingDefaultRetentionKeptOnUnrelatedUpdate(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	schema := bucketSchema()

	attribute, ok := schema.Attributes["locking_default_retention"].(rschema.BoolAttribute)
	if !ok {
		t.Fatalf("locking_default_retention is not a bool attribute")
	}

	before := bucketModel{
		Name:        types.StringValue("archive"),
		Namespace:   types.StringValue("tenant-root"),
		Locking:     types.BoolValue(true),
		StoragePool: types.StringValue(""),
		Users:       types.MapNull(types.ObjectType{AttrTypes: bucketUserObjectType()}),
		Credentials: types.MapNull(types.ObjectType{AttrTypes: bucketCredentialsObjectType()}),
		UI:          types.BoolValue(true),
		PublicRead:  types.BoolValue(false),

		LockingDefaultRetention: types.BoolValue(false),
	}

	plan := before
	plan.UI = types.BoolValue(false)
	plan.LockingDefaultRetention = types.BoolUnknown()

	config := plan
	config.LockingDefaultRetention = types.BoolNull()

	request := planmodifier.BoolRequest{
		Path:        path.Root("locking_default_retention"),
		State:       tfsdk.State{Schema: schema, Raw: bucketRaw(ctx, t, before)},
		StateValue:  before.LockingDefaultRetention,
		Plan:        tfsdk.Plan{Schema: schema, Raw: bucketRaw(ctx, t, plan)},
		PlanValue:   plan.LockingDefaultRetention,
		Config:      tfsdk.Config{Schema: schema, Raw: bucketRaw(ctx, t, config)},
		ConfigValue: config.LockingDefaultRetention,
	}

	response := &planmodifier.BoolResponse{PlanValue: request.PlanValue}

	for _, modifier := range attribute.PlanModifiers {
		modifier.PlanModifyBool(ctx, request, response)
		request.PlanValue = response.PlanValue
	}

	plan.LockingDefaultRetention = response.PlanValue

	app, diags := plan.expand(ctx)
	if diags.HasError() {
		t.Fatalf("expand diagnostics: %v", diags)
	}

	if got, ok := app.Spec["lockingDefaultRetention"]; !ok || got != false {
		t.Errorf("lockingDefaultRetention on the wire = %#v, want the stored false", app.Spec["lockingDefaultRetention"])
	}

	request.State = tfsdk.State{Schema: schema, Raw: tftypes.NewValue(schema.Type().TerraformType(ctx), nil)}
	request.StateValue = types.BoolNull()
	request.PlanValue = types.BoolUnknown()
	response = &planmodifier.BoolResponse{PlanValue: request.PlanValue}

	for _, modifier := range attribute.PlanModifiers {
		modifier.PlanModifyBool(ctx, request, response)
		request.PlanValue = response.PlanValue
	}

	plan.LockingDefaultRetention = response.PlanValue

	app, diags = plan.expand(ctx)
	if diags.HasError() {
		t.Fatalf("expand diagnostics: %v", diags)
	}

	if got, ok := app.Spec["lockingDefaultRetention"]; ok {
		t.Errorf("lockingDefaultRetention on a create = %#v, want omitted", got)
	}

	unread := before
	unread.LockingDefaultRetention = types.BoolNull()

	request.State = tfsdk.State{Schema: schema, Raw: bucketRaw(ctx, t, unread)}
	request.StateValue = unread.LockingDefaultRetention
	request.PlanValue = types.BoolUnknown()
	response = &planmodifier.BoolResponse{PlanValue: request.PlanValue}

	for _, modifier := range attribute.PlanModifiers {
		modifier.PlanModifyBool(ctx, request, response)
		request.PlanValue = response.PlanValue
	}

	if !response.PlanValue.IsUnknown() {
		t.Errorf("planned lockingDefaultRetention with a null stored value = %v, want unknown", response.PlanValue)
	}
}

// bucketPlanFixture returns a stored bucket and a configuration that sets every
// optional attribute to its stored value.
func bucketPlanFixture() (bucketResourceModel, bucketResourceModel) {
	prior := bucketResourceModel{
		bucketModel: bucketModel{
			ID:          types.StringValue("tenant-root/assets"),
			Name:        types.StringValue("assets"),
			Namespace:   types.StringValue("tenant-root"),
			Locking:     types.BoolValue(true),
			StoragePool: types.StringValue(""),
			UI:          types.BoolValue(true),
			PublicRead:  types.BoolValue(true),
			Users:       types.MapNull(types.ObjectType{AttrTypes: bucketUserObjectType()}),
			Credentials: types.MapNull(types.ObjectType{AttrTypes: bucketCredentialsObjectType()}),

			LockingDefaultRetention: types.BoolValue(true),

			SchedulingClass: types.StringNull(),
			Ready:           types.BoolValue(true),
			ChartVersion:    types.StringValue("1.0.0"),
			UID:             types.StringValue("uid-1"),
		},
		WaitForReady: types.BoolValue(false),
		WaitTimeout:  types.StringValue("10m"),
	}

	config := prior
	config.ID, config.ChartVersion, config.UID = types.StringNull(), types.StringNull(), types.StringNull()
	config.Ready = types.BoolNull()

	return prior, config
}

// Removing public_read = true from the configuration must plan false rather
// than keep the stored true, which would leave the objects readable without
// credentials. A configured true still plans and writes true.
func TestBucketPublicReadUnsetPlansFalse(t *testing.T) {
	t.Parallel()

	stored, _ := bucketPlanFixture()

	tests := []struct {
		name       string
		prior      any
		configured types.Bool
		want       bool
	}{
		{name: "removed from an existing bucket", prior: &stored, configured: types.BoolNull(), want: false},
		{name: "unset on create", prior: nil, configured: types.BoolNull(), want: false},
		{name: "kept on an existing bucket", prior: &stored, configured: types.BoolValue(true), want: true},
		{name: "set on create", prior: nil, configured: types.BoolValue(true), want: true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			ctx := context.Background()

			_, config := bucketPlanFixture()
			config.PublicRead = tt.configured

			var planned bucketResourceModel

			plan, _ := planUpdateReplacing(t, "cozystack_bucket", bucketSchema(), tt.prior, &config)
			if diags := plan.Get(ctx, &planned); diags.HasError() {
				t.Fatalf("plan.Get: %v", diags)
			}

			if !planned.PublicRead.Equal(types.BoolValue(tt.want)) {
				t.Errorf("planned public_read = %v, want %v", planned.PublicRead, tt.want)
			}

			app, diags := planned.expand(ctx)
			if diags.HasError() {
				t.Fatalf("expand diagnostics: %v", diags)
			}

			if got, ok := app.Spec["publicRead"]; !ok || got != tt.want {
				t.Errorf("publicRead on the wire = %#v, want %v", app.Spec["publicRead"], tt.want)
			}
		})
	}
}
