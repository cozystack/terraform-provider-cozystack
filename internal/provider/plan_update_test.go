package provider

import (
	"context"
	"maps"
	"reflect"
	"slices"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework-jsontypes/jsontypes"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/providerserver"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	rschema "github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tfprotov6"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
)

func modelRaw(ctx context.Context, t *testing.T, schema rschema.Schema, model any) tftypes.Value {
	t.Helper()

	state := tfsdk.State{Schema: schema, Raw: tftypes.NewValue(schema.Type().TerraformType(ctx), nil)}
	if diags := state.Set(ctx, model); diags.HasError() {
		t.Fatalf("state.Set: %v", diags)
	}

	return state.Raw
}

// proposedNewState builds the proposed new state the way Terraform core does
// before it asks the provider for a plan: the configuration, with every
// computed attribute the configuration leaves null taken from prior state.
func proposedNewState(ctx context.Context, t *testing.T, schema rschema.Schema, prior, config tftypes.Value) tftypes.Value {
	t.Helper()

	proposed, err := tftypes.Transform(config, func(path *tftypes.AttributePath, value tftypes.Value) (tftypes.Value, error) {
		if !value.IsNull() || !computedAt(ctx, schema, path) {
			return value, nil
		}

		if stored, ok := valueAt(prior, path); ok {
			return stored, nil
		}

		return value, nil
	})
	if err != nil {
		t.Fatalf("proposed new state: %v", err)
	}

	return proposed
}

func computedAt(ctx context.Context, schema rschema.Schema, path *tftypes.AttributePath) bool {
	attribute, err := schema.AttributeAtTerraformPath(ctx, path)

	return err == nil && attribute.IsComputed()
}

func valueAt(root tftypes.Value, path *tftypes.AttributePath) (tftypes.Value, bool) {
	found, _, err := tftypes.WalkAttributePath(root, path)
	if err != nil {
		return tftypes.Value{}, false
	}

	value, ok := found.(tftypes.Value)

	return value, ok
}

// planUpdate plans an update through the provider's protocol server, the path
// a real plan takes: schema defaults, unknown-marking of computed attributes and
// every plan modifier run as they do under Terraform.
func planUpdate(t *testing.T, typeName string, schema rschema.Schema, prior, config any) tfsdk.Plan {
	t.Helper()

	plan, _ := planUpdateReplacing(t, typeName, schema, prior, config)

	return plan
}

// planUpdateReplacing is planUpdate that also returns the attribute paths
// whose change makes Terraform replace the object.
func planUpdateReplacing(
	t *testing.T,
	typeName string,
	schema rschema.Schema,
	prior, config any,
) (tfsdk.Plan, []*tftypes.AttributePath) {
	t.Helper()

	ctx := context.Background()
	objectType := schema.Type().TerraformType(ctx)

	priorRaw := modelRaw(ctx, t, schema, prior)
	configRaw := modelRaw(ctx, t, schema, config)

	proposedRaw := proposedNewState(ctx, t, schema, priorRaw, configRaw)

	dynamic := func(value tftypes.Value) *tfprotov6.DynamicValue {
		encoded, encodeErr := tfprotov6.NewDynamicValue(objectType, value)
		if encodeErr != nil {
			t.Fatalf("encode %s: %v", typeName, encodeErr)
		}

		return &encoded
	}

	server, err := providerserver.NewProtocol6WithError(New("test")())()
	if err != nil {
		t.Fatalf("provider server: %v", err)
	}

	resp, err := server.PlanResourceChange(ctx, &tfprotov6.PlanResourceChangeRequest{
		TypeName:         typeName,
		PriorState:       dynamic(priorRaw),
		ProposedNewState: dynamic(proposedRaw),
		Config:           dynamic(configRaw),
	})
	if err != nil {
		t.Fatalf("plan %s: %v", typeName, err)
	}

	for _, diagnostic := range resp.Diagnostics {
		if diagnostic.Severity == tfprotov6.DiagnosticSeverityError {
			t.Fatalf("plan %s: %s: %s", typeName, diagnostic.Summary, diagnostic.Detail)
		}
	}

	planned, err := resp.PlannedState.Unmarshal(objectType)
	if err != nil {
		t.Fatalf("decode planned %s: %v", typeName, err)
	}

	return tfsdk.Plan{Schema: schema, Raw: planned}, resp.RequiresReplace
}

// Harbor's host has no schema default, so a host the configuration leaves out
// is planned unknown unless state carries it into the plan. An empty host is
// the documented way back to the server's default and must still win.
func TestHarborHostKeptWhenUnconfigured(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name       string
		configHost types.String
		want       any
	}{
		{name: "unset host keeps the stored one", configHost: types.StringNull(), want: "registry.example.com"},
		{name: "empty host writes none", configHost: types.StringValue(""), want: nil},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			ctx := context.Background()

			prior := &harborResourceModel{
				harborModel:  fullHarborModel(),
				WaitForReady: types.BoolValue(false),
				WaitTimeout:  types.StringValue("10m"),
			}
			prior.ID = types.StringValue("tenant-root/registry")
			prior.Ready = types.BoolValue(true)
			prior.ChartVersion = types.StringValue("1.0.0")
			prior.UID = types.StringValue("uid-1")

			config := *prior
			config.ID, config.UID, config.ChartVersion = types.StringNull(), types.StringNull(), types.StringNull()
			config.Ready = types.BoolNull()
			config.Host = tt.configHost
			config.WaitTimeout = types.StringValue("20m")

			plan := planUpdate(t, "cozystack_harbor", harborSchema(), prior, &config)

			var planned harborResourceModel
			if diags := plan.Get(ctx, &planned); diags.HasError() {
				t.Fatalf("plan.Get: %v", diags)
			}

			app, diags := planned.expand(ctx)
			if diags.HasError() {
				t.Fatalf("expand: %v", diags)
			}

			if got := app.Spec[attrHost]; got != tt.want {
				t.Errorf("spec.host = %v, want %v", got, tt.want)
			}
		})
	}
}

func tenantSecretSchema() rschema.Schema {
	var resp resource.SchemaResponse

	NewTenantSecretResource().Schema(context.Background(), resource.SchemaRequest{}, &resp)

	return resp.Schema
}

// A Secret's type cannot change after creation, so an update that sends an
// empty type for a non-Opaque Secret is rejected by the API server.
func TestTenantSecretTypeKeptWhenUnconfigured(t *testing.T) {
	t.Parallel()

	ctx := context.Background()

	data := func(value string) types.Map {
		return types.MapValueMust(types.StringType, map[string]attr.Value{"config": types.StringValue(value)})
	}

	prior := &tenantSecretResourceModel{
		tenantSecretModel: tenantSecretModel{
			ID:        types.StringValue("tenant-root/pull"),
			Name:      types.StringValue("pull"),
			Namespace: types.StringValue("tenant-root"),
			Type:      types.StringValue("kubernetes.io/dockerconfigjson"),
			Data:      data("old"),
			UID:       types.StringValue("uid-1"),
		},
		DataWo:        types.MapNull(types.StringType),
		DataWoVersion: types.StringNull(),
	}

	config := *prior
	config.ID = types.StringNull()
	config.UID = types.StringNull()
	config.Type = types.StringNull()
	config.Data = data("new")

	plan := planUpdate(t, "cozystack_tenant_secret", tenantSecretSchema(), prior, &config)

	var planned tenantSecretResourceModel
	if diags := plan.Get(ctx, &planned); diags.HasError() {
		t.Fatalf("plan.Get: %v", diags)
	}

	if got := planned.toSecretObject(nil).Type; got != "kubernetes.io/dockerconfigjson" {
		t.Errorf("type = %q, want kubernetes.io/dockerconfigjson", got)
	}
}

// A spec left out of the configuration would otherwise be sent as an empty
// object, wiping the stored spec or failing the update on a required field.
func TestRawSpecKeptWhenUnconfigured(t *testing.T) {
	t.Parallel()

	const stored = `{"sourceRef":{"kind":"OCIRepository","name":"repo"}}`

	t.Run("cluster-scoped", func(t *testing.T) {
		t.Parallel()

		ctx := context.Background()

		prior := &rawSpecResourceModel{
			rawSpecModel: rawSpecModel{
				ID:           types.StringValue("source"),
				Name:         types.StringValue("source"),
				Spec:         jsontypes.NewNormalizedValue(stored),
				Ready:        types.BoolValue(true),
				UID:          types.StringValue("uid-1"),
				ChartVersion: types.StringValue("1.0.0"),
			},
			WaitForReady: types.BoolValue(false),
			WaitTimeout:  types.StringValue("10m"),
		}

		config := *prior
		config.ID, config.UID, config.ChartVersion = types.StringNull(), types.StringNull(), types.StringNull()
		config.Ready = types.BoolNull()
		config.Spec = jsontypes.NewNormalizedNull()
		config.WaitTimeout = types.StringValue("20m")

		plan := planUpdate(t, "cozystack_package_source", packageSourceSchema(), prior, &config)

		var planned rawSpecResourceModel
		if diags := plan.Get(ctx, &planned); diags.HasError() {
			t.Fatalf("plan.Get: %v", diags)
		}

		app, diags := planned.expand(ctx)
		if diags.HasError() {
			t.Fatalf("expand: %v", diags)
		}

		if _, ok := app.Spec["sourceRef"]; !ok {
			t.Errorf("spec = %v, want the stored spec", app.Spec)
		}
	})

	t.Run("namespaced", func(t *testing.T) {
		t.Parallel()

		ctx := context.Background()

		prior := &rawSpecNsResourceModel{
			rawSpecNsModel: rawSpecNsModel{
				ID:           types.StringValue("tenant-root/backup"),
				Name:         types.StringValue("backup"),
				Namespace:    types.StringValue("tenant-root"),
				Spec:         jsontypes.NewNormalizedValue(stored),
				Ready:        types.BoolValue(true),
				UID:          types.StringValue("uid-1"),
				ChartVersion: types.StringValue("1.0.0"),
			},
			WaitForReady: types.BoolValue(false),
			WaitTimeout:  types.StringValue("10m"),
		}

		config := *prior
		config.ID, config.UID, config.ChartVersion = types.StringNull(), types.StringNull(), types.StringNull()
		config.Ready = types.BoolNull()
		config.Spec = jsontypes.NewNormalizedNull()
		config.WaitTimeout = types.StringValue("20m")

		plan := planUpdate(t, "cozystack_backup", backupSchema(), prior, &config)

		var planned rawSpecNsResourceModel
		if diags := plan.Get(ctx, &planned); diags.HasError() {
			t.Fatalf("plan.Get: %v", diags)
		}

		app, diags := planned.expand(ctx)
		if diags.HasError() {
			t.Fatalf("expand: %v", diags)
		}

		if _, ok := app.Spec["sourceRef"]; !ok {
			t.Errorf("spec = %v, want the stored spec", app.Spec)
		}
	})

	// An object imported without a spec holds null in state. Planning that null
	// would send an empty spec that reads back as {}, an inconsistent result.
	t.Run("nothing stored", func(t *testing.T) {
		t.Parallel()

		ctx := context.Background()

		prior := &rawSpecResourceModel{
			rawSpecModel: rawSpecModel{
				ID:           types.StringValue("placement"),
				Name:         types.StringValue("placement"),
				Spec:         jsontypes.NewNormalizedNull(),
				Ready:        types.BoolValue(true),
				UID:          types.StringValue("uid-1"),
				ChartVersion: types.StringValue("1.0.0"),
			},
			WaitForReady: types.BoolValue(false),
			WaitTimeout:  types.StringValue("10m"),
		}

		config := *prior
		config.ID, config.UID, config.ChartVersion = types.StringNull(), types.StringNull(), types.StringNull()
		config.Ready = types.BoolNull()
		config.WaitTimeout = types.StringValue("20m")

		plan := planUpdate(t, "cozystack_scheduling_class", schedulingClassSchema(), prior, &config)

		var planned rawSpecResourceModel
		if diags := plan.Get(ctx, &planned); diags.HasError() {
			t.Fatalf("plan.Get: %v", diags)
		}

		if !planned.Spec.IsUnknown() {
			t.Errorf("planned spec = %v, want unknown", planned.Spec)
		}
	})
}

// With the stored spec kept when the attribute is unset, an explicit empty
// object is the remaining way to empty a spec in place, so it has to read back
// as planned.
func TestRawSpecExplicitEmptySpecReadsBackAsPlanned(t *testing.T) {
	t.Parallel()

	ctx := context.Background()

	prior := &rawSpecResourceModel{
		rawSpecModel: rawSpecModel{
			ID:           types.StringValue("placement"),
			Name:         types.StringValue("placement"),
			Spec:         jsontypes.NewNormalizedValue(`{"nodeSelector":{"zone":"a"}}`),
			Ready:        types.BoolValue(true),
			UID:          types.StringValue("uid-1"),
			ChartVersion: types.StringValue("1.0.0"),
		},
		WaitForReady: types.BoolValue(false),
		WaitTimeout:  types.StringValue("10m"),
	}

	config := *prior
	config.ID, config.UID, config.ChartVersion = types.StringNull(), types.StringNull(), types.StringNull()
	config.Ready = types.BoolNull()
	config.Spec = jsontypes.NewNormalizedValue(`{}`)

	plan := planUpdate(t, "cozystack_scheduling_class", schedulingClassSchema(), prior, &config)

	var planned rawSpecResourceModel
	if diags := plan.Get(ctx, &planned); diags.HasError() {
		t.Fatalf("plan.Get: %v", diags)
	}

	app, diags := planned.expand(ctx)
	if diags.HasError() {
		t.Fatalf("expand: %v", diags)
	}

	if len(app.Spec) != 0 {
		t.Errorf("spec = %v, want it emptied", app.Spec)
	}

	var readBack rawSpecModel
	if diags := readBack.flatten(app); diags.HasError() {
		t.Fatalf("flatten: %v", diags)
	}

	equal, diags := planned.Spec.StringSemanticEquals(ctx, readBack.Spec)
	if diags.HasError() || !equal {
		t.Errorf("spec read back as %v, planned %v", readBack.Spec, planned.Spec)
	}
}

// clickhouseUsers builds a users map from per-user passwords; every user is
// read-only, which is not under test.
func clickhouseUsers(passwords map[string]types.String) types.Map {
	users := map[string]attr.Value{}
	for name, password := range passwords {
		users[name] = types.ObjectValueMust(clickhouseUserObjectType(), map[string]attr.Value{
			"password": password,
			"readonly": types.BoolValue(true),
		})
	}

	return types.MapValueMust(types.ObjectType{AttrTypes: clickhouseUserObjectType()}, users)
}

// An update replaces the whole spec, so a password the configuration leaves
// out is sent as stored. A user added without one has nothing stored: its
// password stays unknown for the chart to generate, because a known null would
// not match the empty string read back after the apply.
func TestClickhousePasswordKeptWhenUnconfigured(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name        string
		config      map[string]types.String
		wantOnWire  map[string]any
		wantUnknown string
	}{
		{
			name:       "unset password keeps the stored one",
			config:     map[string]types.String{"reader": types.StringNull()},
			wantOnWire: map[string]any{"reader": "stored"},
		},
		{
			name:       "configured password wins",
			config:     map[string]types.String{"reader": types.StringValue("rotated")},
			wantOnWire: map[string]any{"reader": "rotated"},
		},
		{
			name:        "new user without a password is left to the chart",
			config:      map[string]types.String{"reader": types.StringNull(), "writer": types.StringNull()},
			wantOnWire:  map[string]any{"reader": "stored", "writer": nil},
			wantUnknown: "writer",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			ctx := context.Background()

			prior := &clickhouseResourceModel{
				clickhouseModel: fullClickhouseModel(),
				WaitForReady:    types.BoolValue(false),
				WaitTimeout:     types.StringValue("10m"),
			}
			prior.ID = types.StringValue("tenant-root/ch")
			prior.Ready = types.BoolValue(true)
			prior.ChartVersion = types.StringValue("1.0.0")
			prior.UID = types.StringValue("uid-1")
			prior.Users = clickhouseUsers(map[string]types.String{"reader": types.StringValue("stored")})

			config := *prior
			config.ID, config.UID, config.ChartVersion = types.StringNull(), types.StringNull(), types.StringNull()
			config.Ready = types.BoolNull()
			config.Users = clickhouseUsers(tt.config)
			config.WaitTimeout = types.StringValue("20m")

			plan := planUpdate(t, "cozystack_clickhouse", clickhouseSchema(), prior, &config)

			var planned clickhouseResourceModel
			if diags := plan.Get(ctx, &planned); diags.HasError() {
				t.Fatalf("plan.Get: %v", diags)
			}

			if tt.wantUnknown != "" {
				users := map[string]clickhouseUserData{}
				if diags := planned.Users.ElementsAs(ctx, &users, false); diags.HasError() {
					t.Fatalf("users: %v", diags)
				}

				if !users[tt.wantUnknown].Password.IsUnknown() {
					t.Errorf("planned %s password = %v, want unknown", tt.wantUnknown, users[tt.wantUnknown].Password)
				}
			}

			app, diags := planned.expand(ctx)
			if diags.HasError() {
				t.Fatalf("expand: %v", diags)
			}

			sent, _ := app.Spec["users"].(map[string]any)
			for name, want := range tt.wantOnWire {
				user, ok := sent[name].(map[string]any)
				if !ok {
					t.Errorf("spec.users.%s is missing", name)

					continue
				}

				if got := user["password"]; got != want {
					t.Errorf("spec.users.%s.password = %v, want %v", name, got, want)
				}
			}
		})
	}
}

// backupPlanner plans an update from a stored backup block to a configured one,
// with another attribute changed when changeOther is set, and returns the
// planned block with the backup key the apply would send, nil when it is left
// out.
type backupPlanner func(t *testing.T, stored, configured types.Object, changeOther bool) (types.Object, any)

// backupPlanners holds a planner for each kind with a backup block.
func backupPlanners() map[string]backupPlanner {
	return map[string]backupPlanner{
		"cozystack_clickhouse": func(t *testing.T, stored, configured types.Object, changeOther bool) (types.Object, any) {
			t.Helper()

			ctx := context.Background()

			prior := &clickhouseResourceModel{
				clickhouseModel: fullClickhouseModel(),
				WaitForReady:    types.BoolValue(false),
				WaitTimeout:     types.StringValue("10m"),
			}
			prior.ID, prior.ChartVersion, prior.UID = types.StringValue("tenant-root/ch"), types.StringValue("1.0.0"), types.StringValue("uid-1")
			prior.Ready = types.BoolValue(true)
			prior.Backup = stored

			config := *prior
			config.ID, config.ChartVersion, config.UID = types.StringNull(), types.StringNull(), types.StringNull()
			config.Ready = types.BoolNull()
			config.Backup = configured

			if changeOther {
				config.WaitTimeout = types.StringValue("20m")
			}

			var planned clickhouseResourceModel
			if diags := planUpdate(t, "cozystack_clickhouse", clickhouseSchema(), prior, &config).Get(ctx, &planned); diags.HasError() {
				t.Fatalf("plan.Get: %v", diags)
			}

			app, diags := planned.expand(ctx)
			if diags.HasError() {
				t.Fatalf("expand: %v", diags)
			}

			return planned.Backup, app.Spec[specBackup]
		},
		"cozystack_postgres": func(t *testing.T, stored, configured types.Object, changeOther bool) (types.Object, any) {
			t.Helper()

			ctx := context.Background()

			prior := &postgresqlResourceModel{
				postgresqlModel: fullPostgresqlModel(),
				WaitForReady:    types.BoolValue(false),
				WaitTimeout:     types.StringValue("10m"),
			}
			prior.ID, prior.ChartVersion, prior.UID = types.StringValue("tenant-root/pg"), types.StringValue("1.0.0"), types.StringValue("uid-1")
			prior.Ready = types.BoolValue(true)
			prior.Endpoints = types.ObjectNull(pgConnectionObjectType())
			prior.Backup = stored

			config := *prior
			config.ID, config.ChartVersion, config.UID = types.StringNull(), types.StringNull(), types.StringNull()
			config.Ready = types.BoolNull()
			config.Backup = configured

			if changeOther {
				config.WaitTimeout = types.StringValue("20m")
			}

			var planned postgresqlResourceModel
			if diags := planUpdate(t, "cozystack_postgres", postgresSchema(), prior, &config).Get(ctx, &planned); diags.HasError() {
				t.Fatalf("plan.Get: %v", diags)
			}

			app, diags := planned.expand(ctx)
			if diags.HasError() {
				t.Fatalf("expand: %v", diags)
			}

			return planned.Backup, app.Spec[specBackup]
		},
	}
}

// The server reads back both backup flags on every instance, false by default,
// so state cannot tell a stored false from the default. A stored true is an
// opt-in and is carried into a plan whose configuration omits it, whether the
// whole block or only enabled is left out. On a plan that changes something
// else a stored false stays unknown, leaving the flag out of the spec to follow
// the platform default; a plan with no change keeps the stored block and applies
// nothing. A known null would not match the block read back after the apply,
// and expand cannot tell null from unknown, so the plan is checked too.
func TestBackupOptInKeptWhenUnconfigured(t *testing.T) {
	t.Parallel()

	omitted := types.ObjectNull(backupObjectType())
	enabledOmitted := backupValue(types.BoolValue(true), types.BoolNull())

	tests := []struct {
		name        string
		stored      types.Object
		configured  types.Object
		unchanged   bool
		wantUnknown bool
		want        any
	}{
		{
			name: "omitted block keeps both stored flags", stored: backupBlock(true, true), configured: omitted,
			want: map[string]any{specUseSystemBucket: true, attrEnabled: true},
		},
		{
			name: "omitted block keeps a stored opt-in only", stored: backupBlock(true, false), configured: omitted,
			want: map[string]any{specUseSystemBucket: true},
		},
		{
			name: "omitted block keeps a stored enabled only", stored: backupBlock(false, true), configured: omitted,
			want: map[string]any{attrEnabled: true},
		},
		{
			name: "omitted block leaves stored defaults to the server", stored: backupBlock(false, false), configured: omitted,
			wantUnknown: true, want: nil,
		},
		{
			name: "omitted enabled keeps a stored true", stored: backupBlock(true, true), configured: enabledOmitted,
			want: map[string]any{specUseSystemBucket: true, attrEnabled: true},
		},
		{
			name: "omitted enabled leaves a stored false to the server", stored: backupBlock(true, false),
			configured: enabledOmitted, want: map[string]any{specUseSystemBucket: true},
		},
		{
			name: "enabled unknown in the configuration is left alone", stored: backupBlock(true, true),
			configured: backupValue(types.BoolValue(true), types.BoolUnknown()),
			want:       map[string]any{specUseSystemBucket: true},
		},
		{
			name: "configured flags replace stored ones", stored: backupBlock(true, true), configured: backupBlock(false, false),
			want: map[string]any{specUseSystemBucket: false, attrEnabled: false},
		},
		{
			name: "configured opt-ins replace stored defaults", stored: backupBlock(false, false), configured: backupBlock(true, true),
			want: map[string]any{specUseSystemBucket: true, attrEnabled: true},
		},
		{
			name: "plan without changes keeps a stored block with an opt-out", stored: backupBlock(true, false),
			configured: omitted, unchanged: true, want: map[string]any{specUseSystemBucket: true, attrEnabled: false},
		},
		{
			name: "plan without changes keeps a stored block with enabled only", stored: backupBlock(false, true),
			configured: omitted, unchanged: true, want: map[string]any{specUseSystemBucket: false, attrEnabled: true},
		},
		{
			name: "block unknown in the configuration is left alone", stored: backupBlock(true, true),
			configured: types.ObjectUnknown(backupObjectType()), wantUnknown: true, want: nil,
		},
	}

	planners := backupPlanners()

	covered := slices.Sorted(maps.Keys(planners))
	withBlock := slices.Sorted(maps.Keys(namedAttributes(t, attrUseSystemBucket)))

	if !slices.Equal(covered, withBlock) {
		t.Fatalf("kinds planned here = %v, kinds with a backup opt-in = %v", covered, withBlock)
	}

	for kind, plan := range planners {
		for _, tt := range tests {
			t.Run(kind+"/"+tt.name, func(t *testing.T) {
				t.Parallel()

				planned, got := plan(t, tt.stored, tt.configured, !tt.unchanged)
				if tt.unchanged && !planned.Equal(tt.stored) {
					t.Errorf("planned backup = %v without changes, want the stored %v", planned, tt.stored)
				}

				if planned.IsUnknown() != tt.wantUnknown {
					t.Errorf("planned backup = %v, want unknown: %v", planned, tt.wantUnknown)
				}

				if !reflect.DeepEqual(got, tt.want) {
					t.Errorf("spec.backup = %v, want %v", got, tt.want)
				}

				if planned.IsUnknown() || planned.IsNull() {
					return
				}

				sent, _ := got.(map[string]any)
				for name, key := range map[string]string{attrUseSystemBucket: specUseSystemBucket, attrEnabled: attrEnabled} {
					if _, written := sent[key]; !written && !planned.Attributes()[name].IsUnknown() {
						t.Errorf("planned %s = %v while %s is not written, want unknown", name, planned.Attributes()[name], key)
					}
				}
			})
		}
	}
}
