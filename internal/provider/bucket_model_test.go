package provider

import (
	"context"
	"encoding/json"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/cozystack/cozystack/api/apps/v1alpha1/bucket"
	"github.com/cozystack/terraform-provider-cozystack/internal/client"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tfprotov6"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
)

func bucketUsers(readonly map[string]types.Bool) types.Map {
	entries := map[string]map[string]attr.Value{}
	for name, value := range readonly {
		entries[name] = map[string]attr.Value{"readonly": value}
	}

	return schemaEntries(bucketSchema(), "users", entries)
}

func fullBucketUsers() map[string]map[string]attr.Value {
	return map[string]map[string]attr.Value{
		"reader": {"readonly": types.BoolValue(true)},
		"writer": {"readonly": types.BoolValue(false)},
	}
}

func fullBucketModel() bucketModel {
	yes, no := types.BoolValue(true), types.BoolValue(false)

	return bucketModel{
		Name:            types.StringValue("assets"),
		Namespace:       types.StringValue("tenant-root"),
		Credentials:     types.MapNull(types.ObjectType{AttrTypes: bucketCredentialsObjectType()}),
		PublicRead:      yes,
		SchedulingClass: types.StringValue("gpu-west"),
		bucketSpec: bucketSpec{
			Locking:                 yes,
			LockingDefaultRetention: no,
			StoragePool:             types.StringValue("fast"),
			UI:                      no,
			Users:                   schemaEntries(bucketSchema(), "users", fullBucketUsers()),
		},
	}
}

func fullBucketSpec() map[string]any {
	return map[string]any{
		"locking":                 true,
		"lockingDefaultRetention": false,
		"storagePool":             "fast",
		"ui":                      false,
		"users": map[string]any{
			"reader": map[string]any{"readonly": true},
			"writer": map[string]any{"readonly": false},
		},
		"publicRead":      true,
		"schedulingClass": "gpu-west",
	}
}

func TestBucketExpand(t *testing.T) {
	t.Parallel()

	model := fullBucketModel()

	got, diags := model.expand(context.Background())
	if diags.HasError() {
		t.Fatalf("expand diagnostics: %v", diags)
	}

	if want := fullBucketSpec(); !reflect.DeepEqual(got.Spec, want) {
		t.Errorf("spec = %#v, want %#v", got.Spec, want)
	}
}

func TestBucketFlatten_RoundTrip(t *testing.T) {
	t.Parallel()

	var model bucketModel

	app := &client.Application{Name: "assets", Namespace: "tenant-root", Spec: fullBucketSpec()}
	if diags := model.flatten(app); diags.HasError() {
		t.Fatalf("flatten diagnostics: %v", diags)
	}

	want := fullBucketModel()
	if !reflect.DeepEqual(model.bucketSpec, want.bucketSpec) || !model.PublicRead.Equal(want.PublicRead) ||
		!model.SchedulingClass.Equal(want.SchedulingClass) {
		t.Errorf("model = %v, want %v", model, want)
	}
}

func TestBucketFlattenReadsAnAbsentPublicReadAsNull(t *testing.T) {
	t.Parallel()

	var model bucketModel

	if diags := model.flatten(&client.Application{Spec: map[string]any{}}); diags.HasError() {
		t.Fatalf("flatten diagnostics: %v", diags)
	}

	if !model.PublicRead.IsNull() {
		t.Errorf("public_read = %v for an absent key, want null", model.PublicRead)
	}
}

func TestBucketFlattenReportsAValueOfAnotherType(t *testing.T) {
	t.Parallel()

	var model bucketModel

	if diags := model.flatten(&client.Application{Spec: map[string]any{"users": "reader"}}); !diags.HasError() {
		t.Error("no error for users that are not an object")
	}
}

func TestBucketFlattenReadsEmptyUsers(t *testing.T) {
	t.Parallel()

	var model bucketModel

	spec := emptyCollectionsSpec(bucketSchema(), bucketSpecKeys, &model.bucketSpec)
	if diags := model.flatten(&client.Application{Spec: spec}); diags.HasError() {
		t.Fatalf("flatten diagnostics: %v", diags)
	}

	if want := bucketUsers(nil); !model.Users.Equal(want) {
		t.Errorf("users = %v, want %v", model.Users, want)
	}
}

// TestBucketExpandKeysMatchConfigSpec guards a user's keys too, because
// ConfigSpec checks only collection names.
func TestBucketExpandKeysMatchConfigSpec(t *testing.T) {
	t.Parallel()

	model := fullBucketModel()

	got, diags := model.expand(context.Background())
	if diags.HasError() {
		t.Fatalf("expand diagnostics: %v", diags)
	}

	assertManagedKeys(t, got.Spec, client.BucketResource())
	assertSpecCoverage(t, got.Spec, bucket.ConfigSpec{})

	users, _ := got.Spec["users"].(map[string]any)
	reader, _ := users["reader"].(map[string]any)
	assertSpecCoverage(t, reader, bucket.User{})
}

func TestBucketModelFitsBothSchemas(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	model := fullBucketModel()

	dataSource := bucketDataSourceSchema()
	dataSourceState := tfsdk.State{Schema: dataSource, Raw: tftypes.NewValue(dataSource.Type().TerraformType(ctx), nil)}

	if diags := dataSourceState.Set(ctx, &model); diags.HasError() {
		t.Fatalf("data source state.Set: %v", diags)
	}

	resource := bucketSchema()
	resourceState := tfsdk.State{Schema: resource, Raw: tftypes.NewValue(resource.Type().TerraformType(ctx), nil)}

	if diags := resourceState.Set(ctx, &bucketResourceModel{bucketModel: model}); diags.HasError() {
		t.Fatalf("resource state.Set: %v", diags)
	}
}

// bucketPlanFixture returns a stored bucket and a configuration that sets every
// optional attribute to its stored value.
func bucketPlanFixture() (bucketResourceModel, bucketResourceModel) {
	prior := bucketResourceModel{
		bucketModel:  fullBucketModel(),
		WaitForReady: types.BoolValue(false),
		WaitTimeout:  types.StringValue("10m"),
	}
	prior.ID = types.StringValue("tenant-root/assets")
	prior.Ready = types.BoolValue(true)
	prior.ChartVersion = types.StringValue("1.0.0")
	prior.UID = types.StringValue("uid-1")

	config := prior
	config.ID, config.ChartVersion, config.UID = types.StringNull(), types.StringNull(), types.StringNull()
	config.Ready = types.BoolNull()

	return prior, config
}

// withoutBucketSpecValues removes every computed generated spec attribute from
// config.
func withoutBucketSpecValues(config *bucketResourceModel) {
	withoutComputedValues(bucketSchema(), &config.bucketSpec)
	withTypedNullsIn(context.Background(), bucketSchema(), &config.bucketModel)
}

func TestBucketRemovedValuesPlanNoChange(t *testing.T) {
	t.Parallel()

	prior, config := bucketPlanFixture()
	withoutBucketSpecValues(&config)
	config.Users = prior.Users

	plan, replace := planUpdateReplacing(t, "cozystack_bucket", bucketSchema(), &prior, &config)
	if want := modelRaw(context.Background(), t, bucketSchema(), &prior); !plan.Raw.Equal(want) {
		t.Errorf("planned %v, want the stored object %v", plan.Raw, want)
	}

	if len(replace) > 0 {
		t.Errorf("replacement planned for %v", replace)
	}
}

func newBucketServer(t *testing.T, api *client.Client) *kindServer {
	t.Helper()

	return newKindServer(t, "cozystack_bucket", bucketSchema(), api,
		newAppResource[bucketResourceModel, *bucketResourceModel](client.BucketResource(), "bucket", bucketSchema))
}

func TestBucketUpdateWritesTheLiveSpec(t *testing.T) {
	t.Parallel()

	unchanged := func(*bucketResourceModel) {}
	users := func(change func(map[string]map[string]attr.Value)) func(*bucketResourceModel) {
		return func(config *bucketResourceModel) {
			entries := fullBucketUsers()
			change(entries)
			config.Users = schemaEntries(bucketSchema(), "users", entries)
		}
	}
	otherChange := func(config *bucketResourceModel) { config.WaitTimeout = types.StringValue("20m") }

	for name, tt := range map[string]struct {
		prior, config func(*bucketResourceModel)
		want          func(spec map[string]any)
	}{
		"the configuration leaves everything out": {
			unchanged, unchanged, func(spec map[string]any) { spec["users"] = map[string]any{} },
		},
		"the configuration leaves everything but the users out": {
			unchanged,
			func(config *bucketResourceModel) {
				users(func(map[string]map[string]attr.Value) {})(config)
				otherChange(config)
			},
			func(map[string]any) {},
		},
		"state lacks the spec, the configuration has only the users": {
			withoutBucketSpecValues, users(func(map[string]map[string]attr.Value) {}), func(map[string]any) {},
		},
		"the configuration removes one user": {
			unchanged,
			users(func(entries map[string]map[string]attr.Value) { delete(entries, "writer") }),
			func(spec map[string]any) { delete(spec["users"].(map[string]any), "writer") },
		},
		"the configuration adds a user without readonly": {
			unchanged,
			users(func(entries map[string]map[string]attr.Value) { entries["backup"] = nil }),
			func(spec map[string]any) { spec["users"].(map[string]any)["backup"] = map[string]any{} },
		},
		"the configuration empties users": {
			unchanged,
			func(config *bucketResourceModel) { config.Users = bucketUsers(nil) },
			func(spec map[string]any) { spec["users"] = map[string]any{} },
		},
		"the configuration drops readonly from both users": {
			unchanged,
			users(func(entries map[string]map[string]attr.Value) {
				delete(entries["reader"], "readonly")
				delete(entries["writer"], "readonly")
			}),
			func(spec map[string]any) {
				for _, user := range spec["users"].(map[string]any) {
					delete(user.(map[string]any), "readonly")
				}
			},
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			ctx := context.Background()
			api := applicationClient(client.BucketResource(), "assets", fullBucketSpec())
			h := newBucketServer(t, api)

			prior, config := bucketPlanFixture()
			private := recordedConfiguration(t, bucketSchema(), &prior)

			tt.prior(&prior)
			withoutBucketSpecValues(&config)
			tt.config(&config)

			priorRaw, configRaw := modelRaw(ctx, t, h.schema, &prior), modelRaw(ctx, t, h.schema, &config)

			applied, state := h.apply(h.writing(priorRaw), configRaw, h.plan("plan", priorRaw, configRaw, private))
			h.failOn("apply", applied.Diagnostics)

			again, err := h.plan("plan again", state, configRaw, applied.Private).PlannedState.Unmarshal(h.objectType)
			if err != nil {
				t.Fatal(err)
			}

			if !again.Equal(state) {
				t.Errorf("the plan after the update changes %v to %v", state, again)
			}

			got, err := api.Get(ctx, client.BucketResource(), "tenant-root", "assets")
			if err != nil {
				t.Fatal(err)
			}

			want := fullBucketSpec()
			tt.want(want)

			if !reflect.DeepEqual(got.Spec, want) {
				t.Errorf("spec after update = %v, want %v", got.Spec, want)
			}
		})
	}
}

// Create and Update both record the readonly flags the configuration sets, so
// a later plan can tell them from ones set outside Terraform.
func TestBucketRecordsTheConfiguredReadonly(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	h := newBucketServer(t, applicationClient(client.BucketResource(), "other", map[string]any{}))

	_, first := bucketPlanFixture()
	first.Users = bucketUsers(map[string]types.Bool{"reader": types.BoolValue(true), "writer": types.BoolNull()})
	second := first
	second.Users = bucketUsers(map[string]types.Bool{"reader": types.BoolNull(), "writer": types.BoolValue(true)})

	state := tftypes.NewValue(h.objectType, nil)

	var private []byte

	for _, step := range []struct {
		name   string
		config bucketResourceModel
		set    string
		unset  string
	}{
		{"create", first, `users["reader"].readonly`, `users["writer"].readonly`},
		{"update", second, `users["writer"].readonly`, `users["reader"].readonly`},
	} {
		config := modelRaw(ctx, t, h.schema, &step.config)
		applied, next := h.apply(state, config, h.plan("plan "+step.name, state, config, private))
		h.failOn("apply "+step.name, applied.Diagnostics)

		state, private = next, applied.Private

		var (
			entries  map[string][]byte
			recorded []string
		)

		if err := json.Unmarshal(private, &entries); err != nil {
			t.Fatal(err)
		}

		if err := json.Unmarshal(entries[configuredPathsKey], &recorded); err != nil {
			t.Fatal(err)
		}

		if !slices.Contains(recorded, step.set) || slices.Contains(recorded, step.unset) {
			t.Errorf("%s recorded %v, want %s in it and %s not", step.name, recorded, step.set, step.unset)
		}
	}
}

// Terraform plans a replacement as a create without prior state, so it cannot
// carry over a readonly flag that an update keeps.
func TestBucketReplacementDropsAnUnrecordedReadonly(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	api := applicationClient(client.BucketResource(), "other", map[string]any{})
	h := newBucketServer(t, api)

	prior, config := bucketPlanFixture()
	config.Users = bucketUsers(map[string]types.Bool{"reader": types.BoolNull(), "writer": types.BoolValue(false)})

	configRaw := modelRaw(ctx, t, h.schema, &config)

	update, _ := planUpdateWithPrivate(t, "cozystack_bucket", h.schema, &prior, &config, nil)
	if want := modelRaw(ctx, t, h.schema, &prior); !update.Raw.Equal(want) {
		t.Errorf("planned update %v, want the stored bucket %v", update.Raw, want)
	}

	absent := tftypes.NewValue(h.objectType, nil)
	applied, _ := h.apply(absent, configRaw, h.plan("plan the replacement", absent, configRaw, nil))
	h.failOn("apply the replacement", applied.Diagnostics)

	got, err := api.Get(ctx, client.BucketResource(), "tenant-root", "assets")
	if err != nil {
		t.Fatal(err)
	}

	want := map[string]any{"reader": map[string]any{}, "writer": map[string]any{"readonly": false}}
	if !reflect.DeepEqual(got.Spec["users"], want) {
		t.Errorf("users of the new bucket = %v, want %v", got.Spec["users"], want)
	}
}

// Clearing readonly is an update that only a plan modifier makes, so the
// framework itself leaves the server-set attributes known.
func TestBucketClearedReadonlyPlansServerAttributesUnknown(t *testing.T) {
	t.Parallel()

	prior, config := bucketPlanFixture()
	config.Users = bucketUsers(map[string]types.Bool{"reader": types.BoolNull(), "writer": types.BoolValue(false)})

	plan, _ := planUpdateWithPrivate(t, "cozystack_bucket", bucketSchema(), &prior, &config, recordedConfiguration(t, bucketSchema(), &prior))

	var planned bucketResourceModel
	if diags := plan.Get(context.Background(), &planned); diags.HasError() {
		t.Fatalf("plan.Get: %v", diags)
	}

	for name, want := range map[string]types.Bool{"reader": types.BoolUnknown(), "writer": types.BoolValue(false)} {
		user, _ := planned.Users.Elements()[name].(types.Object)
		if got := user.Attributes()["readonly"]; !want.Equal(got) {
			t.Errorf("planned readonly of %s = %v, want %v", name, got, want)
		}
	}

	if !planned.Ready.IsUnknown() || !planned.ChartVersion.IsUnknown() || !planned.Credentials.IsUnknown() {
		t.Errorf("planned ready %v, chart_version %v and credentials %v, want all unknown",
			planned.Ready, planned.ChartVersion, planned.Credentials)
	}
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

// The API reads lockingDefaultRetention only when it creates a bucket, so a
// change on an existing bucket is planned with a warning instead of silently.
func TestBucketLockingDefaultRetentionChangeWarns(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name     string
		create   bool
		edit     func(prior, config *bucketResourceModel)
		warnings int
		planned  types.Bool
		replace  string
	}{
		{
			name:     "changed on an existing bucket",
			edit:     func(_, config *bucketResourceModel) { config.LockingDefaultRetention = types.BoolValue(true) },
			warnings: 1,
			planned:  types.BoolValue(true),
		},
		{
			name:    "unchanged",
			edit:    func(_, _ *bucketResourceModel) {},
			planned: types.BoolValue(false),
		},
		{
			name: "left out of the configuration while another attribute changes",
			edit: func(_, config *bucketResourceModel) {
				config.UI = types.BoolValue(true)
				config.LockingDefaultRetention = types.BoolNull()
			},
			planned: types.BoolValue(false),
		},
		{
			name:    "planned unknown",
			edit:    func(_, config *bucketResourceModel) { config.LockingDefaultRetention = types.BoolUnknown() },
			planned: types.BoolUnknown(),
		},
		{
			name: "nothing stored",
			edit: func(prior, config *bucketResourceModel) {
				prior.LockingDefaultRetention = types.BoolNull()
				config.LockingDefaultRetention = types.BoolValue(true)
			},
			planned: types.BoolValue(true),
		},
		{
			name:    "set on create",
			create:  true,
			edit:    func(_, config *bucketResourceModel) { config.LockingDefaultRetention = types.BoolValue(true) },
			planned: types.BoolValue(true),
		},
		{
			name: "changed together with a new name",
			edit: func(_, config *bucketResourceModel) {
				config.Name = types.StringValue("archive")
				config.LockingDefaultRetention = types.BoolValue(true)
			},
			planned: types.BoolValue(true),
			replace: attrName,
		},
		{
			name: "changed together with a new namespace",
			edit: func(_, config *bucketResourceModel) {
				config.Namespace = types.StringValue("tenant-other")
				config.LockingDefaultRetention = types.BoolValue(true)
			},
			planned: types.BoolValue(true),
			replace: attrNamespace,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			ctx := context.Background()
			schema := bucketSchema()

			prior, config := bucketPlanFixture()
			tt.edit(&prior, &config)

			var priorModel any = &prior
			if tt.create {
				priorModel = nil
			}

			resp := planResourceChange(t, "cozystack_bucket", schema, priorModel, &config, nil)

			var warnings []*tfprotov6.Diagnostic

			for _, diagnostic := range resp.Diagnostics {
				if diagnostic.Severity == tfprotov6.DiagnosticSeverityError {
					t.Fatalf("plan error: %s: %s", diagnostic.Summary, diagnostic.Detail)
				}

				if diagnostic.Severity == tfprotov6.DiagnosticSeverityWarning {
					warnings = append(warnings, diagnostic)
				}
			}

			if len(warnings) != tt.warnings {
				t.Fatalf("got %d warnings %v, want %d", len(warnings), warnings, tt.warnings)
			}

			for _, warning := range warnings {
				want := tftypes.NewAttributePath().WithAttributeName("locking_default_retention")
				if !warning.Attribute.Equal(want) {
					t.Errorf("warning attribute = %v, want %v", warning.Attribute, want)
				}

				if !strings.Contains(warning.Summary, "bucket creation") {
					t.Errorf("warning summary = %q, want it to name bucket creation", warning.Summary)
				}

				if !strings.Contains(warning.Detail, "does not change a bucket whose provisioning has started") {
					t.Errorf("warning detail = %q, want it limited to a bucket whose provisioning has started", warning.Detail)
				}
			}

			raw, err := resp.PlannedState.Unmarshal(schema.Type().TerraformType(ctx))
			if err != nil {
				t.Fatalf("decode the planned state: %v", err)
			}

			var planned bucketResourceModel
			if diags := (tfsdk.Plan{Schema: schema, Raw: raw}).Get(ctx, &planned); diags.HasError() {
				t.Fatalf("plan.Get: %v", diags)
			}

			if !planned.LockingDefaultRetention.Equal(tt.planned) {
				t.Errorf("planned locking_default_retention = %v, want %v", planned.LockingDefaultRetention, tt.planned)
			}

			var wantReplace []*tftypes.AttributePath
			if tt.replace != "" {
				wantReplace = append(wantReplace, tftypes.NewAttributePath().WithAttributeName(tt.replace))
			}

			if len(resp.RequiresReplace) != len(wantReplace) {
				t.Fatalf("requires replace = %v, want %v", resp.RequiresReplace, wantReplace)
			}

			for i, replaced := range resp.RequiresReplace {
				if !replaced.Equal(wantReplace[i]) {
					t.Errorf("requires replace = %v, want %v", resp.RequiresReplace, wantReplace)
				}
			}
		})
	}
}

// The claim class is built from locking and storage_pool, and a bound claim is
// not reprovisioned, so a change on an existing bucket warns like
// locking_default_retention does and never replaces the bucket.
func TestBucketClaimClassChangeWarns(t *testing.T) {
	t.Parallel()

	attributes := []struct {
		attribute string
		change    func(config *bucketResourceModel)
		unknown   func(config *bucketResourceModel)
	}{
		{
			"locking",
			func(config *bucketResourceModel) { config.Locking = types.BoolValue(false) },
			func(config *bucketResourceModel) { config.Locking = types.BoolUnknown() },
		},
		{
			"storage_pool",
			func(config *bucketResourceModel) { config.StoragePool = types.StringValue("slow") },
			func(config *bucketResourceModel) { config.StoragePool = types.StringUnknown() },
		},
	}

	cases := []struct {
		name     string
		create   bool
		rename   bool
		changed  bool
		unknown  bool
		notReady bool
		unstored bool
		warnings int
	}{
		{name: "changed on an existing bucket", changed: true, warnings: 1},
		{name: "changed on a bucket that is not ready", notReady: true, changed: true, warnings: 1},
		{name: "unchanged", changed: false},
		{name: "planned unknown", unknown: true},
		{name: "set on create", create: true, changed: true},
		{name: "changed together with a new name", rename: true, changed: true},
		{name: "nothing stored", unstored: true, changed: true},
	}

	for _, attr := range attributes {
		for _, tc := range cases {
			t.Run(attr.attribute+"/"+tc.name, func(t *testing.T) {
				t.Parallel()

				prior, config := bucketPlanFixture()
				prior.Ready = types.BoolValue(!tc.notReady)

				if tc.unstored {
					prior.Locking, prior.StoragePool = types.BoolNull(), types.StringNull()
				}

				if tc.changed {
					attr.change(&config)
				}

				if tc.unknown {
					attr.unknown(&config)
				}

				if tc.rename {
					config.Name = types.StringValue("archive")
				}

				var priorModel any = &prior
				if tc.create {
					priorModel = nil
				}

				resp := planResourceChange(t, "cozystack_bucket", bucketSchema(), priorModel, &config, nil)

				var warnings []*tfprotov6.Diagnostic

				for _, diagnostic := range resp.Diagnostics {
					if diagnostic.Severity == tfprotov6.DiagnosticSeverityError {
						t.Fatalf("plan error: %s: %s", diagnostic.Summary, diagnostic.Detail)
					}

					if diagnostic.Severity == tfprotov6.DiagnosticSeverityWarning {
						warnings = append(warnings, diagnostic)
					}
				}

				if len(warnings) != tc.warnings {
					t.Fatalf("got %d warnings %v, want %d", len(warnings), warnings, tc.warnings)
				}

				for _, warning := range warnings {
					want := tftypes.NewAttributePath().WithAttributeName(attr.attribute)
					if !warning.Attribute.Equal(want) {
						t.Errorf("warning attribute = %v, want %v", warning.Attribute, want)
					}

					if !strings.Contains(warning.Summary, "bucket creation") {
						t.Errorf("warning summary = %q, want it to name bucket creation", warning.Summary)
					}

					// A bucket whose class was never found takes the new value, and
					// state cannot tell it from one still being provisioned.
					if !strings.Contains(warning.Detail, "does not change a bucket whose provisioning has started") {
						t.Errorf("warning detail = %q, want it limited to a bucket whose provisioning has started", warning.Detail)
					}
				}

				wantReplace := 0
				if tc.rename {
					wantReplace = 1
				}

				if len(resp.RequiresReplace) != wantReplace {
					t.Errorf("requires replace = %v, want %d path", resp.RequiresReplace, wantReplace)
				}
			})
		}
	}
}

// The API grants a user's access once, so a changed readonly flag on an
// existing user warns, and a user added in the same plan does not.
func TestBucketUserReadonlyChangeWarns(t *testing.T) {
	t.Parallel()

	yes, no, null, unknown := types.BoolValue(true), types.BoolValue(false), types.BoolNull(), types.BoolUnknown()

	tests := []struct {
		name     string
		stored   types.Bool
		config   map[string]types.Bool
		recorded bool
		notReady bool
		rename   bool
		warnings int
	}{
		{name: "changed on an existing user", stored: no, config: map[string]types.Bool{"reader": yes}, warnings: 1},
		{name: "changed on a bucket that is not ready", stored: no, config: map[string]types.Bool{"reader": yes}, notReady: true, warnings: 1},
		{name: "changed together with a new name", stored: no, config: map[string]types.Bool{"reader": yes}, rename: true},
		{name: "unchanged", stored: no, config: map[string]types.Bool{"reader": no}},
		{name: "user added", stored: no, config: map[string]types.Bool{"reader": no, "writer": yes}},
		{name: "user removed", stored: no, config: map[string]types.Bool{}},
		{name: "set where none was stored", stored: null, config: map[string]types.Bool{"reader": yes}, warnings: 1},
		{name: "false where none was stored", stored: null, config: map[string]types.Bool{"reader": no}},
		{name: "true cleared", stored: yes, config: map[string]types.Bool{"reader": null}, recorded: true, warnings: 1},
		{name: "false cleared", stored: no, config: map[string]types.Bool{"reader": null}, recorded: true},
		{name: "true kept", stored: yes, config: map[string]types.Bool{"reader": null}},
		{name: "known after apply", stored: yes, config: map[string]types.Bool{"reader": unknown}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			prior, config := bucketPlanFixture()
			prior.Ready = types.BoolValue(!tt.notReady)
			prior.Users = bucketUsers(map[string]types.Bool{"reader": tt.stored})
			config.Users = bucketUsers(tt.config)

			if tt.rename {
				config.Name = types.StringValue("archive")
			}

			var private []byte
			if tt.recorded {
				private = recordedConfiguration(t, bucketSchema(), &prior)
			}

			resp := planResourceChange(t, "cozystack_bucket", bucketSchema(), &prior, &config, private)

			var warnings []*tfprotov6.Diagnostic

			for _, diagnostic := range resp.Diagnostics {
				if diagnostic.Severity == tfprotov6.DiagnosticSeverityError {
					t.Fatalf("plan error: %s: %s", diagnostic.Summary, diagnostic.Detail)
				}

				if diagnostic.Severity == tfprotov6.DiagnosticSeverityWarning {
					warnings = append(warnings, diagnostic)
				}
			}

			if len(warnings) != tt.warnings {
				t.Fatalf("got %d warnings %v, want %d", len(warnings), warnings, tt.warnings)
			}

			for _, warning := range warnings {
				want := tftypes.NewAttributePath().WithAttributeName("users").
					WithElementKeyString("reader").WithAttributeName("readonly")
				if !warning.Attribute.Equal(want) {
					t.Errorf("warning attribute = %v, want %v", warning.Attribute, want)
				}

				if !strings.Contains(warning.Summary, "access is granted") {
					t.Errorf("warning summary = %q, want it to name the grant", warning.Summary)
				}

				// A user of a bucket never provisioned has no access yet.
				if !strings.Contains(warning.Detail, "does not change access that is already granted") {
					t.Errorf("warning detail = %q, want it limited to a granted access", warning.Detail)
				}
			}
		})
	}
}
