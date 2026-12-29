package provider

import (
	"context"
	"strings"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/cockroachdb/errors"

	"github.com/cozystack/terraform-provider-cozystack/internal/client"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/providerserver"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	rschema "github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tfprotov6"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/runtime/schema"
	dynamicfake "k8s.io/client-go/dynamic/fake"
	k8stesting "k8s.io/client-go/testing"
)

const testBucketInfo = `{"spec":{"bucketName":"bucket-abc","secretS3":{"endpoint":"https://s3.example.test",` +
	`"region":"us-east-1","accessKeyID":"AKIDEXAMPLE","accessSecretKey":"shhh"}}}`

func testSecretsGVR() schema.GroupVersionResource {
	return schema.GroupVersionResource{Group: "", Version: "v1", Resource: "secrets"}
}

// bucketWithUser is a bucket model expecting credentials for a single user.
func bucketWithUser() *bucketModel {
	return &bucketModel{
		Name:       types.StringValue("assets"),
		Namespace:  types.StringValue("tenant-root"),
		bucketSpec: bucketSpec{Users: bucketUsers(map[string]types.Bool{"reader": types.BoolValue(true)})},
	}
}

func TestPollOutputs_WaitsForLateSecret(t *testing.T) {
	dyn := fakeOutputsDynamic()
	api := client.New(dyn)
	model := bucketWithUser()

	created := make(chan error, 1)

	go func() {
		time.Sleep(20 * time.Millisecond)

		secret := fakeSecret("tenant-root", "bucket-assets-reader", map[string]string{"BucketInfo": testBucketInfo})
		_, err := dyn.Resource(testSecretsGVR()).Namespace("tenant-root").
			Create(context.Background(), secret, metav1.CreateOptions{})
		created <- err
	}()

	diags := pollOutputs(context.Background(), model, api, time.Now().Add(10*time.Second), 5*time.Millisecond)

	if err := <-created; err != nil {
		t.Fatalf("creating the secret: %v", err)
	}

	if diags.HasError() {
		t.Fatalf("pollOutputs diagnostics: %v", diags)
	}

	if diags.WarningsCount() != 0 {
		t.Errorf("warnings = %d, want none once the secret appears", diags.WarningsCount())
	}

	if model.outputsPending() {
		t.Errorf("credentials = %v, want the late secret picked up", model.Credentials)
	}
}

func TestPollOutputs_TimesOutWithWarning(t *testing.T) {
	t.Parallel()

	api := fakeOutputsClient()
	model := bucketWithUser()

	diags := pollOutputs(context.Background(), model, api, time.Now().Add(15*time.Millisecond), 5*time.Millisecond)

	if diags.HasError() {
		t.Fatalf("pollOutputs diagnostics: %v", diags)
	}

	if diags.WarningsCount() != 1 {
		t.Fatalf("warnings = %d, want one when outputs never appear", diags.WarningsCount())
	}

	// It can follow the warning that the workloads are not ready.
	if detail := diags[0].Detail(); strings.Contains(detail, "is ready") {
		t.Errorf("warning = %q, want no claim that the object is ready", detail)
	}

	if !model.Credentials.IsNull() {
		t.Errorf("credentials = %v, want null when the secret never appears", model.Credentials)
	}
}

func TestPollOutputs_StopsOnPersistentReadError(t *testing.T) {
	t.Parallel()

	dyn := fakeOutputsDynamic()
	dyn.PrependReactor("get", "secrets", func(k8stesting.Action) (bool, runtime.Object, error) {
		return true, nil, errors.New("boom")
	})

	model := bucketWithUser()

	start := time.Now()
	diags := pollOutputs(context.Background(), model, client.New(dyn), time.Now().Add(time.Minute), time.Millisecond)

	if !diags.HasError() {
		t.Fatal("pollOutputs diagnostics = none, want the read error reported")
	}

	if elapsed := time.Since(start); elapsed > 5*time.Second {
		t.Errorf("elapsed = %s, want a return well before the deadline", elapsed)
	}
}

// The budget counts consecutive failures: a read that succeeds between two
// failures puts the whole budget back.
func TestPollOutputs_RetryBudgetCountsConsecutiveFailures(t *testing.T) {
	t.Parallel()

	dyn := fakeOutputsDynamic()

	var reads atomic.Int32

	// Fail, succeed with the Secret still absent, then fail for good: the budget
	// is spent only by the last three.
	dyn.PrependReactor("get", "secrets", func(k8stesting.Action) (bool, runtime.Object, error) {
		if reads.Add(1) == 2 {
			return false, nil, nil
		}

		return true, nil, errors.New("boom")
	})

	model := bucketWithUser()

	diags := pollOutputs(context.Background(), model, client.New(dyn), time.Now().Add(10*time.Second), time.Millisecond)

	if !diags.HasError() {
		t.Fatalf("pollOutputs diagnostics = %v, want the error once failures ran consecutively", diags)
	}

	if got := reads.Load(); got != 5 {
		t.Errorf("reads = %d, want five: the successful read puts the budget back", got)
	}
}

// A read that fails as the deadline passes has not used up the retry budget, so
// it must not escape as an error either.
func TestPollOutputs_ReadErrorAtDeadlineOnlyWarns(t *testing.T) {
	t.Parallel()

	dyn := fakeOutputsDynamic()
	dyn.PrependReactor("get", "secrets", func(k8stesting.Action) (bool, runtime.Object, error) {
		return true, nil, errors.New("boom")
	})

	model := bucketWithUser()

	diags := pollOutputs(context.Background(), model, client.New(dyn), time.Now().Add(time.Millisecond), time.Millisecond)

	if diags.HasError() {
		t.Fatalf("pollOutputs diagnostics = %v, want the timeout warning alone", diags)
	}

	if diags.WarningsCount() != 2 {
		t.Fatalf("warnings = %d, want the timeout warning and the read failure behind it", diags.WarningsCount())
	}

	if detail := diags.Warnings()[1].Detail(); !strings.Contains(detail, "boom") {
		t.Errorf("second warning = %q, want the failing read reported", detail)
	}
}

// A converging cluster answers with the odd 5xx, and the object is already
// created by then, so a single failing read must not fail the apply.
func TestPollOutputs_SurvivesTransientReadError(t *testing.T) {
	t.Parallel()

	dyn := fakeOutputsDynamic(fakeSecret("tenant-root", "bucket-assets-reader", map[string]string{
		"BucketInfo": testBucketInfo,
	}))

	var reads atomic.Int32

	dyn.PrependReactor("get", "secrets", func(k8stesting.Action) (bool, runtime.Object, error) {
		if reads.Add(1) <= outputsReadAttempts-1 {
			return true, nil, errors.New("boom")
		}

		return false, nil, nil
	})

	model := bucketWithUser()

	diags := pollOutputs(context.Background(), model, client.New(dyn), time.Now().Add(10*time.Second), time.Millisecond)

	if diags.HasError() || diags.WarningsCount() != 0 {
		t.Fatalf("pollOutputs diagnostics: %v", diags)
	}

	if model.outputsPending() {
		t.Error("outputsPending() = true, want the credentials read after the failures stopped")
	}
}

func TestPollOutputs_RepeatsTransientErrorsUntilTheDeadline(t *testing.T) {
	t.Parallel()

	for name, test := range map[string]struct {
		failing  int32
		warnings int
		elapsed  time.Duration
	}{
		"API back in time":    {failing: 5, elapsed: 5 * time.Second},
		"API down for longer": {failing: 1 << 30, warnings: 2, elapsed: 10 * time.Second},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			synctest.Test(t, func(t *testing.T) {
				dyn := fakeOutputsDynamic(fakeSecret("tenant-root", "bucket-assets-reader", map[string]string{"BucketInfo": testBucketInfo}))

				var reads atomic.Int32

				dyn.PrependReactor("get", "secrets", func(k8stesting.Action) (bool, runtime.Object, error) {
					return reads.Add(1) <= test.failing, nil, apierrors.NewServiceUnavailable("not yet")
				})

				model, start := bucketWithUser(), time.Now()

				diags := pollOutputs(t.Context(), model, client.New(dyn), start.Add(10*time.Second), time.Second)
				if diags.HasError() || diags.WarningsCount() != test.warnings {
					t.Errorf("diagnostics = %v, want %d warnings", diags, test.warnings)
				}

				if test.warnings > 0 && !strings.Contains(diags[1].Detail(), "not yet") {
					t.Errorf("second warning = %v, want the failed read", diags[1])
				}

				if elapsed := time.Since(start); elapsed != test.elapsed || model.outputsPending() != (test.warnings > 0) {
					t.Errorf("outputs pending = %v after %v, want an end after %v", model.outputsPending(), elapsed, test.elapsed)
				}
			})
		})
	}
}

func TestPollOutputs_ReturnsEarlyOnCancelledContext(t *testing.T) {
	t.Parallel()

	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	model := bucketWithUser()

	start := time.Now()

	diags := pollOutputs(ctx, model, fakeOutputsClient(), time.Now().Add(time.Minute), 30*time.Second)
	if diags.HasError() {
		t.Fatalf("pollOutputs diagnostics: %v", diags)
	}

	if elapsed := time.Since(start); elapsed >= 30*time.Second {
		t.Errorf("elapsed = %s, want a return without sleeping out the interval", elapsed)
	}
}

// The wait is driven by the resource models registered in provider.go, which
// embed the plain models rather than being them.
var (
	_ outputsReader = (*bucketResourceModel)(nil)
	_ outputsReader = (*kubernetesResourceModel)(nil)
	_ outputsReader = (*postgresqlResourceModel)(nil)
	_ outputsReader = (*vminstanceResourceModel)(nil)
)

// modelWithoutOutputs stands in for the Kinds whose whole state comes from the
// aggregated API.
type modelWithoutOutputs struct{}

func TestReadOutputsAfterPersist_ModelWithoutOutputs(t *testing.T) {
	t.Parallel()

	var diags diag.Diagnostics

	readOutputsAfterPersist(
		context.Background(), &modelWithoutOutputs{}, fakeOutputsClient(), true, time.Now().Add(time.Minute), &diags,
	)

	if diags.HasError() || diags.WarningsCount() != 0 {
		t.Errorf("diagnostics = %v, want none for a model with no outputs", diags)
	}
}

func TestReadOutputsAfterPersist_WithoutWaitReadsOnce(t *testing.T) {
	t.Parallel()

	var diags diag.Diagnostics

	api := fakeOutputsClient(fakeSecret("tenant-root", "bucket-assets-reader", map[string]string{
		"BucketInfo": testBucketInfo,
	}))
	model := bucketWithUser()

	start := time.Now()
	readOutputsAfterPersist(context.Background(), model, api, false, time.Now().Add(time.Minute), &diags)

	if elapsed := time.Since(start); elapsed > 5*time.Second {
		t.Errorf("elapsed = %s, want a single read when wait_for_ready is off", elapsed)
	}

	if diags.WarningsCount() != 0 {
		t.Errorf("warnings = %d, want none when wait_for_ready is off", diags.WarningsCount())
	}

	if model.outputsPending() {
		t.Error("outputsPending() = true, want the existing credentials read even without waiting")
	}
}

// Adding a user to an existing bucket is the update form of the same race: the
// new user's Secret is published after the object is written.
func TestPollOutputs_UpdateWaitsForAddedUser(t *testing.T) {
	dyn := fakeOutputsDynamic(fakeSecret("tenant-root", "bucket-assets-reader", map[string]string{
		"BucketInfo": testBucketInfo,
	}))

	model := bucketWithUser()
	model.Users = bucketUsers(map[string]types.Bool{"reader": types.BoolValue(true), "writer": types.BoolValue(false)})

	created := make(chan error, 1)

	go func() {
		time.Sleep(20 * time.Millisecond)

		secret := fakeSecret("tenant-root", "bucket-assets-writer", map[string]string{"BucketInfo": testBucketInfo})
		_, err := dyn.Resource(testSecretsGVR()).Namespace("tenant-root").
			Create(context.Background(), secret, metav1.CreateOptions{})
		created <- err
	}()

	diags := pollOutputs(context.Background(), model, client.New(dyn), time.Now().Add(10*time.Second), 5*time.Millisecond)

	if err := <-created; err != nil {
		t.Fatalf("creating the secret: %v", err)
	}

	if diags.HasError() || diags.WarningsCount() != 0 {
		t.Fatalf("pollOutputs diagnostics: %v", diags)
	}

	if got := len(model.Credentials.Elements()); got != 2 {
		t.Errorf("credentials = %d entries, want both users", got)
	}
}

func TestOutputsPending(t *testing.T) {
	t.Parallel()

	credentialsType := types.ObjectType{AttrTypes: bucketCredentialsObjectType()}
	filled := bucketWithUser()
	filled.Credentials = types.MapValueMust(credentialsType, map[string]attr.Value{
		"reader": types.ObjectValueMust(bucketCredentialsObjectType(), map[string]attr.Value{
			"bucket_name": types.StringValue("bucket-abc"),
			"endpoint":    types.StringValue("https://s3.example.test"),
			"region":      types.StringValue("us-east-1"),
			"access_key":  types.StringValue("AKIDEXAMPLE"),
			"secret_key":  types.StringValue("shhh"),
		}),
	})

	endpoints := &postgresqlModel{Endpoints: types.ObjectValueMust(pgConnectionObjectType(), map[string]attr.Value{
		"host":      types.StringValue("postgres-db-rw.tenant-root.svc"),
		"read_host": types.StringNull(),
		"port":      types.Int64Value(5432),
	})}

	tests := []struct {
		name  string
		model outputsReader
		want  bool
	}{
		{name: "bucket user without credentials", model: bucketWithUser(), want: true},
		{name: "bucket user with credentials", model: filled, want: false},
		{name: "bucket without users", model: &bucketModel{}, want: false},
		{name: "kubernetes without kubeconfig", model: &kubernetesModel{}, want: true},
		{name: "kubernetes with kubeconfig", model: &kubernetesModel{Kubeconfig: types.StringValue("apiVersion: v1")}, want: false},
		{name: "postgresql without endpoints", model: &postgresqlModel{}, want: true},
		{name: "postgresql with endpoints", model: endpoints, want: false},
		{
			name:  "vminstance running without address",
			model: &vminstanceModel{vminstanceSpec: vminstanceSpec{RunStrategy: types.StringValue("Always")}},
			want:  true,
		},
		{
			name:  "vminstance halted",
			model: &vminstanceModel{vminstanceSpec: vminstanceSpec{RunStrategy: types.StringValue("Halted")}},
			want:  false,
		},
		{
			name:  "vminstance run once",
			model: &vminstanceModel{vminstanceSpec: vminstanceSpec{RunStrategy: types.StringValue("Once")}},
			want:  true,
		},
		{
			name:  "vminstance rerun on failure",
			model: &vminstanceModel{vminstanceSpec: vminstanceSpec{RunStrategy: types.StringValue("RerunOnFailure")}},
			want:  true,
		},
		{
			name: "vminstance running with address",
			model: &vminstanceModel{
				vminstanceSpec: vminstanceSpec{RunStrategy: types.StringValue("Always")},
				IPAddress:      types.StringValue("192.0.2.10"),
			},
			want: false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			if got := tt.model.outputsPending(); got != tt.want {
				t.Errorf("outputsPending() = %v, want %v", got, tt.want)
			}
		})
	}
}

func TestWaitDuration(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name      string
		wait      bool
		timeout   types.String
		want      time.Duration
		wantError bool
	}{
		{name: "not waiting ignores the timeout", wait: false, timeout: types.StringValue("nonsense")},
		{name: "empty timeout falls back to the default", wait: true, timeout: types.StringNull(), want: defaultWaitTimeout},
		{name: "explicit timeout", wait: true, timeout: types.StringValue("90s"), want: 90 * time.Second},
		{name: "malformed timeout", wait: true, timeout: types.StringValue("soon"), wantError: true},
		{name: "zero timeout", wait: true, timeout: types.StringValue("0s"), wantError: true},
		{name: "negative timeout", wait: true, timeout: types.StringValue("-5m"), wantError: true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			got, diags := waitDuration(tt.wait, tt.timeout)

			if diags.HasError() != tt.wantError {
				t.Fatalf("diagnostics = %v, wantError %v", diags, tt.wantError)
			}

			if !tt.wantError && got != tt.want {
				t.Errorf("waitDuration() = %s, want %s", got, tt.want)
			}
		})
	}
}

// A cluster slower than wait_timeout used to leave the object in Cozystack with
// no state at all, so the next apply hit AlreadyExists.
func TestPersistApplication_ReadinessTimeoutKeepsTheObject(t *testing.T) {
	t.Parallel()

	gvr := schema.GroupVersionResource{Group: "apps.cozystack.io", Version: "v1alpha1", Resource: "buckets"}
	dyn := dynamicfake.NewSimpleDynamicClientWithCustomListKinds(
		runtime.NewScheme(), map[schema.GroupVersionResource]string{gvr: "BucketList"},
	)

	var diags diag.Diagnostics

	app := &client.Application{Name: "assets", Namespace: "tenant-root", Spec: map[string]any{}}

	result, ok := persistApplication(
		context.Background(), client.New(dyn), client.BucketResource(), true, app, true, 50*time.Millisecond, &diags,
	)

	if !ok {
		t.Fatal("persistApplication() ok = false, want the created object reported back")
	}

	if result.Name != "assets" || result.Namespace != "tenant-root" {
		t.Errorf("result = %s/%s, want tenant-root/assets", result.Namespace, result.Name)
	}

	if !diags.HasError() {
		t.Error("diagnostics = none, want the readiness timeout reported")
	}
}

func TestPersistApplication_LateWorkloadsAreAWarning(t *testing.T) {
	t.Parallel()

	// An update also says that Ready did not change.
	for name, tt := range map[string]struct {
		create   bool
		existing string
		warnings int
	}{
		"create": {create: true, existing: "other", warnings: 1},
		"update": {existing: "assets", warnings: 2},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			dyn := applicationAPI(client.BucketResource(), tt.existing, map[string]any{})
			dyn.PrependReactor("get", "buckets", func(k8stesting.Action) (bool, runtime.Object, error) {
				return true, &unstructured.Unstructured{Object: map[string]any{
					"apiVersion": "apps.cozystack.io/v1alpha1", "kind": "Bucket",
					"metadata": map[string]any{"name": "assets", "namespace": "tenant-root"},
					"status": map[string]any{"conditions": []any{
						map[string]any{"type": "Ready", "status": "True", "lastTransitionTime": "2026-01-01T00:00:00Z"},
						map[string]any{"type": "WorkloadsReady", "status": "False"},
					}},
				}}, nil
			})

			var diags diag.Diagnostics

			app := &client.Application{Name: "assets", Namespace: "tenant-root", Spec: map[string]any{}}

			result, ok := persistApplication(
				t.Context(), client.New(dyn), client.BucketResource(), tt.create, app, true, 50*time.Millisecond, &diags,
			)
			if !ok || !result.Status.Ready {
				t.Errorf("result = %+v, %v, want the ready object", result, ok)
			}

			if diags.HasError() || diags.WarningsCount() != tt.warnings {
				t.Errorf("diagnostics = %v, want %d warnings", diags, tt.warnings)
			}
		})
	}
}

func TestPersistApplication_ReadinessFailure(t *testing.T) {
	t.Parallel()

	buckets := schema.GroupResource{Group: "apps.cozystack.io", Resource: "buckets"}

	for name, test := range map[string]struct {
		err     error
		summary string
	}{
		"API down until the deadline": {
			err: apierrors.NewServiceUnavailable("not yet"), summary: "Timed out waiting for Bucket to become ready",
		},
		"access denied": {
			err: apierrors.NewForbidden(buckets, "assets", nil), summary: "Unable to wait for Bucket to become ready",
		},
		"object deleted": {
			err: apierrors.NewNotFound(buckets, "assets"), summary: "Unable to wait for Bucket to become ready",
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			dyn := applicationAPI(client.BucketResource(), "other", map[string]any{})
			dyn.PrependReactor("get", "buckets", func(k8stesting.Action) (bool, runtime.Object, error) {
				return true, nil, test.err
			})

			var diags diag.Diagnostics

			app := &client.Application{Name: "assets", Namespace: "tenant-root", Spec: map[string]any{}}

			result, ok := persistApplication(
				t.Context(), client.New(dyn), client.BucketResource(), true, app, true, 50*time.Millisecond, &diags,
			)
			if !ok || result.Name != "assets" {
				t.Errorf("result = %+v, %v, want the created object", result, ok)
			}

			if got := diags.Errors(); len(got) != 1 || got[0].Summary() != test.summary || !strings.Contains(got[0].Detail(), test.err.Error()) {
				t.Errorf("errors = %v, want %q with the failed read", got, test.summary)
			}
		})
	}
}

// installationDefaultsClient answers every create by filling each top-level key
// of defaults that the request's spec leaves out, and each key missing inside a
// non-empty object the request sends, as the API completes objects.
func installationDefaultsClient(res client.Resource, defaults map[string]any) *client.Client {
	gvr := schema.GroupVersionResource{Group: "apps.cozystack.io", Version: "v1alpha1", Resource: res.Resource}
	dyn := dynamicfake.NewSimpleDynamicClientWithCustomListKinds(
		runtime.NewScheme(), map[schema.GroupVersionResource]string{gvr: res.Kind + "List"},
	)

	fill := func(action k8stesting.Action) (bool, runtime.Object, error) {
		object, _ := action.(interface{ GetObject() runtime.Object }).GetObject().(*unstructured.Unstructured)
		spec, _ := object.Object["spec"].(map[string]any)

		for key, value := range defaults {
			sent, set := spec[key]
			if !set {
				spec[key] = value

				continue
			}

			sentObject, sentIsObject := sent.(map[string]any)
			defaultObject, defaultIsObject := value.(map[string]any)

			if sentIsObject && len(sentObject) > 0 && defaultIsObject {
				for nested, nestedValue := range defaultObject {
					if _, nestedSet := sentObject[nested]; !nestedSet {
						sentObject[nested] = nestedValue
					}
				}
			}
		}

		return false, nil, nil
	}

	dyn.PrependReactor("create", res.Resource, fill)

	return client.New(dyn)
}

// plannedCreate runs the provider's real PlanResourceChange for creating the
// configured model and returns the configuration and the plan.
func plannedCreate(
	ctx context.Context,
	t *testing.T,
	typeName string,
	resourceSchema rschema.Schema,
	configured any,
) (tfsdk.Config, tfsdk.Plan) {
	t.Helper()

	objectType := resourceSchema.Type().TerraformType(ctx)
	absent := tftypes.NewValue(objectType, nil)

	config := tfsdk.State{Schema: resourceSchema, Raw: absent}
	if diags := config.Set(ctx, configured); diags.HasError() {
		t.Fatalf("encoding the configuration: %v", diags)
	}

	encode := func(value tftypes.Value) *tfprotov6.DynamicValue {
		dynamic, err := tfprotov6.NewDynamicValue(objectType, value)
		if err != nil {
			t.Fatalf("encoding a dynamic value: %v", err)
		}

		return &dynamic
	}

	response, err := providerserver.NewProtocol6(New("test")())().PlanResourceChange(ctx,
		&tfprotov6.PlanResourceChangeRequest{
			TypeName:         typeName,
			PriorState:       encode(absent),
			ProposedNewState: encode(config.Raw),
			Config:           encode(config.Raw),
		})
	if err != nil {
		t.Fatalf("PlanResourceChange: %v", err)
	}

	for _, diagnostic := range response.Diagnostics {
		if diagnostic.Severity == tfprotov6.DiagnosticSeverityError {
			t.Fatalf("PlanResourceChange: %s: %s", diagnostic.Summary, diagnostic.Detail)
		}
	}

	planned, err := response.PlannedState.Unmarshal(objectType)
	if err != nil {
		t.Fatalf("decoding the planned state: %v", err)
	}

	return tfsdk.Config{Schema: resourceSchema, Raw: config.Raw}, tfsdk.Plan{Schema: resourceSchema, Raw: planned}
}

// createThrough plans a create of the configured model and applies it through
// the resource's own Create against api.
func createThrough(
	ctx context.Context,
	t *testing.T,
	typeName string,
	newResource func() resource.Resource,
	api *client.Client,
	configured any,
) (resource.Resource, tfsdk.State) {
	t.Helper()

	r := newResource()

	var schemaResponse resource.SchemaResponse

	r.Schema(ctx, resource.SchemaRequest{}, &schemaResponse)

	config, plan := plannedCreate(ctx, t, typeName, schemaResponse.Schema, configured)

	var configureResponse resource.ConfigureResponse

	r.(resource.ResourceWithConfigure).Configure(ctx, resource.ConfigureRequest{ProviderData: api}, &configureResponse)

	response := resource.CreateResponse{State: tfsdk.State{Schema: plan.Schema, Raw: tftypes.NewValue(plan.Raw.Type(), nil)}}

	r.Create(ctx, resource.CreateRequest{Config: config, Plan: plan}, &response)

	if response.Diagnostics.HasError() {
		t.Fatalf("Create: %v", response.Diagnostics)
	}

	if !response.State.Raw.IsFullyKnown() {
		t.Fatalf("Create left unknown values in state: %v", response.State.Raw)
	}

	return r, response.State
}

func natsCreateConfig(schedulingClass types.String) *natsResourceModel {
	model := natsResourceModel{natsModel: fullNatsModel()}
	model.SchedulingClass = schedulingClass
	model.WaitForReady = types.BoolValue(false)
	model.WaitTimeout = types.StringValue("10m")

	return &model
}

func newNATSResource() resource.Resource {
	return newAppResource[natsResourceModel, *natsResourceModel](client.NATSResource(), "nats", natsSchema)()
}

func TestCreateKeepsAnUnsetSchedulingClassNull(t *testing.T) {
	t.Parallel()

	for name, tt := range map[string]struct {
		configured types.String
		want       types.String
	}{
		"unset class filled by the installation": {configured: types.StringNull(), want: types.StringNull()},
		"configured class":                       {configured: types.StringValue("gpu-west"), want: types.StringValue("gpu-west")},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			ctx := context.Background()
			api := installationDefaultsClient(client.NATSResource(), map[string]any{specSchedulingClass: "from-defaults"})

			_, state := createThrough(ctx, t, "cozystack_nats", newNATSResource, api, natsCreateConfig(tt.configured))

			var got types.String
			if diags := state.GetAttribute(ctx, path.Root(attrSchedulingClass), &got); diags.HasError() {
				t.Fatalf("reading scheduling_class: %v", diags)
			}

			if !got.Equal(tt.want) {
				t.Errorf("scheduling_class = %v, want %v", got, tt.want)
			}
		})
	}
}

func TestReadReportsAnInstallationDefaultSchedulingClass(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	api := installationDefaultsClient(client.NATSResource(), map[string]any{specSchedulingClass: "from-defaults"})

	r, state := createThrough(ctx, t, "cozystack_nats", newNATSResource, api, natsCreateConfig(types.StringNull()))

	response := resource.ReadResponse{State: state}

	r.Read(ctx, resource.ReadRequest{State: state}, &response)

	if response.Diagnostics.HasError() {
		t.Fatalf("Read: %v", response.Diagnostics)
	}

	var got types.String
	if diags := response.State.GetAttribute(ctx, path.Root(attrSchedulingClass), &got); diags.HasError() {
		t.Fatalf("reading scheduling_class: %v", diags)
	}

	if got.ValueString() != "from-defaults" {
		t.Errorf("scheduling_class = %v, want the stored from-defaults", got)
	}
}

func TestUpdateLeavesAnUnsetSchedulingClassOut(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	api := installationDefaultsClient(client.NATSResource(), map[string]any{specSchedulingClass: "from-defaults"})

	r, state := createThrough(ctx, t, "cozystack_nats", newNATSResource, api, natsCreateConfig(types.StringNull()))

	config, plan := plannedCreate(ctx, t, "cozystack_nats", natsSchema(), natsCreateConfig(types.StringNull()))

	// An earlier scheduling class in the prior state, so that the update has a change to write.
	prior := state
	if diags := prior.SetAttribute(ctx, path.Root(attrSchedulingClass), "previous"); diags.HasError() {
		t.Fatalf("SetAttribute: %v", diags)
	}

	response := resource.UpdateResponse{State: prior}

	r.Update(ctx, resource.UpdateRequest{Config: config, Plan: plan, State: prior}, &response)

	if response.Diagnostics.HasError() {
		t.Fatalf("Update: %v", response.Diagnostics)
	}

	var got, namespace, name types.String
	for attribute, target := range map[string]*types.String{attrSchedulingClass: &got, attrNamespace: &namespace, attrName: &name} {
		if diags := response.State.GetAttribute(ctx, path.Root(attribute), target); diags.HasError() {
			t.Fatalf("reading %s: %v", attribute, diags)
		}
	}

	if !got.IsNull() {
		t.Errorf("scheduling_class = %v, want null", got)
	}

	live, err := api.Get(ctx, client.NATSResource(), namespace.ValueString(), name.ValueString())
	if err != nil {
		t.Fatal(err)
	}

	if value, set := live.Spec[specSchedulingClass]; set {
		t.Errorf("spec schedulingClass = %v after the update, want it left out", value)
	}
}

func TestKeepPlannedNullsLeavesAnAbsentStateAbsent(t *testing.T) {
	t.Parallel()

	ctx := context.Background()

	_, plan := plannedCreate(ctx, t, "cozystack_nats", natsSchema(), natsCreateConfig(types.StringNull()))
	state := tfsdk.State{Schema: plan.Schema, Raw: tftypes.NewValue(plan.Raw.Type(), nil)}

	var diags diag.Diagnostics

	keepPlannedNulls(ctx, plan, &state, &diags)

	if !state.Raw.IsNull() || diags.HasError() {
		t.Errorf("state = %v, diagnostics = %v, want an absent state and none", state.Raw, diags)
	}
}

func TestParseTenantImportID(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name      string
		id        string
		namespace string
		tenant    string
		ok        bool
	}{
		{name: "valid", id: "tenant-root/dev", namespace: "tenant-root", tenant: "dev", ok: true},
		{name: "no separator", id: "dev", ok: false},
		{name: "empty namespace", id: "/dev", ok: false},
		{name: "empty name", id: "tenant-root/", ok: false},
		{name: "empty", id: "", ok: false},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			namespace, name, ok := parseImportID(tc.id)
			if ok != tc.ok {
				t.Fatalf("ok = %v, want %v", ok, tc.ok)
			}

			if !tc.ok {
				return
			}

			if namespace != tc.namespace || name != tc.tenant {
				t.Errorf("got %s/%s, want %s/%s", namespace, name, tc.namespace, tc.tenant)
			}
		})
	}
}

func TestParseWaitTimeout(t *testing.T) {
	t.Parallel()

	t.Run("valid duration", func(t *testing.T) {
		t.Parallel()

		got, diags := parseWaitTimeout(types.StringValue("10m"))
		if diags.HasError() {
			t.Fatalf("unexpected diagnostics: %v", diags)
		}

		if got != 10*time.Minute {
			t.Errorf("duration = %s, want 10m", got)
		}
	})

	t.Run("empty falls back to default", func(t *testing.T) {
		t.Parallel()

		got, diags := parseWaitTimeout(types.StringValue(""))
		if diags.HasError() {
			t.Fatalf("unexpected diagnostics: %v", diags)
		}

		if got != defaultWaitTimeout {
			t.Errorf("duration = %s, want %s", got, defaultWaitTimeout)
		}
	})

	t.Run("invalid duration", func(t *testing.T) {
		t.Parallel()

		_, diags := parseWaitTimeout(types.StringValue("not-a-duration"))
		if !diags.HasError() {
			t.Error("expected diagnostics for an invalid duration")
		}
	})
}
