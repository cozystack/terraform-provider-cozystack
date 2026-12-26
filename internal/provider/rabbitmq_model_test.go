package provider

import (
	"context"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/cozystack/cozystack/api/apps/v1alpha1/rabbitmq"
	"github.com/cozystack/terraform-provider-cozystack/internal/client"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tfprotov6"
)

func fullRabbitmqSpec() map[string]any {
	return map[string]any{
		"affinity": map[string]any{
			"podAntiAffinity": map[string]any{
				"requiredDuringSchedulingIgnoredDuringExecution": []any{map[string]any{"topologyKey": "kubernetes.io/hostname"}},
			},
		},
		"external":        true,
		"replicas":        int64(5),
		"resources":       map[string]any{"cpu": "500m", "memory": "512Mi"},
		"resourcesPreset": "t1.medium",
		"schedulingClass": "gpu-west",
		"size":            "20Gi",
		"storageClass":    "replicated",
		"tls":             map[string]any{"disableNonTLSListeners": false, "enabled": true},
		"users":           map[string]any{"app": map[string]any{"password": "example-password"}, "report": map[string]any{}},
		"version":         "v4.1",
		"vhosts": map[string]any{
			"app": map[string]any{"roles": map[string]any{"admin": []any{"app"}, "readonly": []any{"report"}}},
		},
	}
}

func fullRabbitmqModel() rabbitmqModel {
	var model rabbitmqModel

	diags := model.flatten(&client.Application{Name: "queue", Namespace: "tenant-root", Spec: fullRabbitmqSpec()})
	if diags.HasError() {
		panic(diags)
	}

	return model
}

func TestRabbitmqFlatten(t *testing.T) {
	t.Parallel()

	model := fullRabbitmqModel()

	if model.Replicas.ValueInt64() != 5 || model.Version.ValueString() != "v4.1" || !model.External.ValueBool() ||
		len(model.Vhosts.Elements()) != 1 || len(model.Users.Elements()) != 2 {
		t.Errorf("model = %v", model)
	}
}

func TestRabbitmqExpandKeysMatchConfigSpec(t *testing.T) {
	t.Parallel()

	model := fullRabbitmqModel()
	spec := expandSpec(t, &model)

	if want := fullRabbitmqSpec(); !reflect.DeepEqual(spec, want) {
		t.Errorf("spec = %#v, want %#v", spec, want)
	}

	assertManagedKeys(t, spec, client.RabbitMQResource())
	assertSpecCoverage(t, spec, rabbitmq.ConfigSpec{})
	assertSpecCoverage(t, nestedSpec(t, spec, "users", "app"), rabbitmq.User{})
	assertSpecCoverage(t, nestedSpec(t, spec, "vhosts", "app"), rabbitmq.Vhost{})
}

func storedRabbitmq() *rabbitmqResourceModel {
	prior := &rabbitmqResourceModel{
		rabbitmqModel: fullRabbitmqModel(),
		WaitForReady:  types.BoolValue(false),
		WaitTimeout:   types.StringValue("10m"),
	}
	prior.Ready = types.BoolValue(true)
	prior.ChartVersion = types.StringValue("1.0.0")
	prior.UID = types.StringValue("uid-1")

	return prior
}

// withoutRabbitmqSpecValues is the stored object's configuration after every
// attribute whose stored value the provider keeps is removed from it.
func withoutRabbitmqSpecValues(prior *rabbitmqResourceModel) *rabbitmqResourceModel {
	config := *prior
	config.ID, config.UID, config.ChartVersion = types.StringNull(), types.StringNull(), types.StringNull()
	config.Ready = types.BoolNull()
	withoutComputedValues(rabbitmqSchema(), &config.rabbitmqSpec)
	config.External, config.Users = prior.External, prior.Users
	withTypedNullsIn(context.Background(), rabbitmqSchema(), &config.rabbitmqModel)

	return &config
}

func TestRabbitmqRemovedValuesPlanNoChange(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	prior := storedRabbitmq()

	var planned rabbitmqResourceModel
	if diags := planUpdate(t, "cozystack_rabbitmq", rabbitmqSchema(), prior, withoutRabbitmqSpecValues(prior)).Get(ctx, &planned); diags.HasError() {
		t.Fatalf("plan.Get: %v", diags)
	}

	if !reflect.DeepEqual(&planned, prior) {
		t.Errorf("planned = %v, want %v", planned, prior)
	}
}

func TestRabbitmqStorageClassReplaces(t *testing.T) {
	t.Parallel()

	for name, tt := range map[string]struct {
		class    types.String
		replaces bool
	}{
		"another class":  {types.StringValue("local"), true},
		"the same class": {types.StringValue("replicated"), false},
		"left out":       {types.StringNull(), false},
	} {
		prior := storedRabbitmq()
		config := withoutRabbitmqSpecValues(prior)
		config.StorageClass = tt.class

		if _, replaced := planUpdateReplacing(t, "cozystack_rabbitmq", rabbitmqSchema(), prior, config); (len(replaced) > 0) != tt.replaces {
			t.Errorf("%s: replaced by %v, want a replacement = %v", name, replaced, tt.replaces)
		}
	}
}

func TestRabbitmqRefusesWhatTheChartRefuses(t *testing.T) {
	t.Parallel()

	const (
		withoutTLS   = "Plaintext listeners closed without TLS"
		withTopology = "Plaintext listeners closed with users or vhosts"
	)

	schema := rabbitmqSchema()
	null, on, off, unknown := types.BoolNull(), types.BoolValue(true), types.BoolValue(false), types.BoolUnknown()
	entries := func(name string, keys ...string) types.Map {
		values := map[string]map[string]attr.Value{}
		for _, key := range keys {
			values[key] = nil
		}

		return schemaEntries(schema, name, values)
	}
	tls := func(enabled, closed types.Bool) types.Object {
		return schemaBlock(schema, map[string]attr.Value{attrEnabled: enabled, attrDisableNonTLSListeners: closed}, specTLS)
	}
	noTLS := types.ObjectNull(tls(null, null).AttributeTypes(context.Background()))
	noUsers, noVhosts := types.MapNull(entries(attrUsers).ElementType(context.Background())), types.MapNull(entries(attrVhosts).ElementType(context.Background()))
	users, vhosts := entries(attrUsers, "app"), entries(attrVhosts, "app")

	for name, tt := range map[string]struct {
		stored, configured types.Object
		storedVhosts       types.Map
		users, vhosts      types.Map
		want               []string
	}{
		"both flags":                     {tls(null, null), tls(on, on), entries(attrVhosts), noUsers, noVhosts, nil},
		"both flags and empty maps":      {tls(null, null), tls(on, on), entries(attrVhosts), entries(attrUsers), entries(attrVhosts), nil},
		"enabled off":                    {tls(null, null), tls(off, on), entries(attrVhosts), noUsers, noVhosts, []string{withoutTLS}},
		"enabled neither set nor stored": {tls(null, null), tls(null, on), entries(attrVhosts), noUsers, noVhosts, []string{withoutTLS}},
		"enabled stored on":              {tls(on, off), tls(null, on), entries(attrVhosts), noUsers, noVhosts, nil},
		"enabled not known":              {tls(null, null), tls(unknown, on), entries(attrVhosts), noUsers, noVhosts, nil},
		"users configured":               {tls(null, null), tls(on, on), entries(attrVhosts), users, noVhosts, []string{withTopology}},
		"vhosts configured":              {tls(null, null), tls(on, on), entries(attrVhosts), noUsers, vhosts, []string{withTopology}},
		"vhosts stored":                  {tls(null, null), tls(on, on), vhosts, noUsers, noVhosts, []string{withTopology}},
		"stored vhosts removed":          {tls(null, null), tls(on, on), vhosts, noUsers, entries(attrVhosts), nil},
		"users over a stored flag":       {tls(on, on), noTLS, entries(attrVhosts), users, noVhosts, []string{withTopology}},
		"vhosts over a stored flag":      {tls(on, on), noTLS, entries(attrVhosts), noUsers, vhosts, []string{withTopology}},
		"users not known":                {tls(null, null), tls(on, on), entries(attrVhosts), types.MapUnknown(users.ElementType(context.Background())), noVhosts, nil},
		"listeners open":                 {tls(null, null), tls(off, off), entries(attrVhosts), users, vhosts, nil},
		"flag not known":                 {tls(null, null), tls(off, unknown), entries(attrVhosts), users, vhosts, nil},
		"nothing involved is configured": {tls(off, on), noTLS, vhosts, noUsers, noVhosts, nil},
		"both reasons":                   {tls(null, null), tls(off, on), entries(attrVhosts), users, noVhosts, []string{withoutTLS, withTopology}},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			prior := storedRabbitmq()
			prior.TLS, prior.Users, prior.Vhosts = tt.stored, entries(attrUsers), tt.storedVhosts
			config := withoutRabbitmqSpecValues(prior)
			config.TLS, config.Users, config.Vhosts = tt.configured, tt.users, tt.vhosts
			config.WaitTimeout = types.StringValue("21m")

			if errs := planErrors(t, "cozystack_rabbitmq", schema, prior, config); !slices.Equal(errs, tt.want) {
				t.Errorf("errors = %v, want %v", errs, tt.want)
			}
		})
	}

	// Terraform plans a replacement over the stored state first, although the
	// new object gets none of the stored virtual hosts and flags.
	for name, tt := range map[string]struct {
		change             func(*rabbitmqResourceModel)
		stored, configured types.Object
		users, vhosts      types.Map
		want               []string
	}{
		"another name":                  {func(m *rabbitmqResourceModel) { m.Name = types.StringValue("other") }, tls(null, null), tls(on, on), noUsers, noVhosts, nil},
		"another namespace":             {func(m *rabbitmqResourceModel) { m.Namespace = types.StringValue("other") }, tls(null, null), tls(on, on), noUsers, noVhosts, nil},
		"another class":                 {func(m *rabbitmqResourceModel) { m.StorageClass = types.StringValue("other") }, tls(null, null), tls(on, on), noUsers, noVhosts, nil},
		"another class, stored flags":   {func(m *rabbitmqResourceModel) { m.StorageClass = types.StringValue("other") }, tls(on, on), noTLS, users, noVhosts, nil},
		"another class, stored enabled": {func(m *rabbitmqResourceModel) { m.StorageClass = types.StringValue("other") }, tls(on, off), tls(null, on), noUsers, noVhosts, []string{withoutTLS}},
		"another class, vhosts set":     {func(m *rabbitmqResourceModel) { m.StorageClass = types.StringValue("other") }, tls(null, null), tls(on, on), noUsers, vhosts, []string{withTopology}},
		"another class, users set":      {func(m *rabbitmqResourceModel) { m.StorageClass = types.StringValue("other") }, tls(null, null), tls(on, on), users, noVhosts, []string{withTopology}},
		"class neither set nor stored":  {func(*rabbitmqResourceModel) {}, tls(null, null), tls(on, on), noUsers, noVhosts, []string{withTopology}},
		"class set, not known":          {func(m *rabbitmqResourceModel) { m.StorageClass = types.StringUnknown() }, tls(null, null), tls(on, on), noUsers, noVhosts, nil},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			prior := storedRabbitmq()
			prior.StorageClass = types.StringNull()
			prior.TLS, prior.Users, prior.Vhosts = tt.stored, entries(attrUsers), vhosts
			config := withoutRabbitmqSpecValues(prior)
			config.TLS, config.Users, config.Vhosts = tt.configured, tt.users, tt.vhosts
			tt.change(config)

			if errs := planErrors(t, "cozystack_rabbitmq", schema, prior, config); !slices.Equal(errs, tt.want) {
				t.Errorf("errors = %v, want %v", errs, tt.want)
			}
		})
	}

	created := withoutRabbitmqSpecValues(storedRabbitmq())
	created.Users, created.TLS = noUsers, tls(null, on)

	if errs := planErrors(t, "cozystack_rabbitmq", schema, nil, created); !slices.Equal(errs, []string{withoutTLS}) {
		t.Errorf("create without enabled: errors = %v, want %q", errs, withoutTLS)
	}
}

// Every user that a role names needs an entry in users. The stored roles count
// while an update keeps them, but not in an object that is replaced.
func TestRabbitmqRolesNeedTheirUsers(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	schema := rabbitmqSchema()
	users := func(names ...string) types.Map {
		values := map[string]map[string]attr.Value{}
		for _, name := range names {
			values[name] = nil
		}

		return schemaEntries(schema, attrUsers, values)
	}
	noVhosts := types.MapNull(schemaEntries(schema, attrVhosts, nil).ElementType(ctx))
	vhost, _ := noVhosts.ElementType(ctx).(types.ObjectType)
	roles, _ := vhost.AttrTypes["roles"].(types.ObjectType)
	vhosts := func(admin, readonly types.List) types.Map {
		return schemaEntries(schema, attrVhosts, map[string]map[string]attr.Value{
			"main": {"roles": objectWithNulls(roles, map[string]attr.Value{"admin": admin, "readonly": readonly})},
		})
	}
	names := mariadbNames
	leftOut := types.MapNull(users().ElementType(ctx))
	both := vhosts(names("app"), names("report"))
	same := func(*rabbitmqResourceModel) {}
	class := func(m *rabbitmqResourceModel) { m.StorageClass = types.StringValue("other") }

	for name, tt := range map[string]struct {
		storedUsers   types.Map
		users, vhosts types.Map
		change        func(*rabbitmqResourceModel)
		severity      tfprotov6.DiagnosticSeverity
		names         string
	}{
		"one user goes, vhosts left out":  {users("app", "report"), users("report"), noVhosts, same, tfprotov6.DiagnosticSeverityError, "app (main)"},
		"users left out, vhosts left out": {users("app", "report"), leftOut, noVhosts, same, tfprotov6.DiagnosticSeverityError, "app (main), report (main)"},
		"one user goes, role configured":  {users("app", "report"), users("app"), both, same, tfprotov6.DiagnosticSeverityError, "report (main)"},
		"the user goes with its role":     {users("app", "report"), users("app"), vhosts(names("app"), names()), same, 0, ""},
		"the user goes with every vhost":  {users("app", "report"), users(), schemaEntries(schema, attrVhosts, nil), same, 0, ""},
		"every user is there":             {users("app", "report"), users("app", "report"), noVhosts, same, 0, ""},
		"never declared, vhosts left out": {users("app"), users("app"), noVhosts, same, tfprotov6.DiagnosticSeverityWarning, "report (main)"},
		"never declared, role configured": {users("app"), users("app"), both, same, tfprotov6.DiagnosticSeverityWarning, "report (main)"},
		"unknown users":                   {users("app"), types.MapUnknown(leftOut.ElementType(ctx)), noVhosts, same, 0, ""},
		"replaced, vhosts left out":       {users("app", "report"), leftOut, noVhosts, class, 0, ""},
		"replaced, role configured":       {users("app", "report"), users("app"), both, class, tfprotov6.DiagnosticSeverityError, "report (main)"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			prior := storedRabbitmq()
			prior.Users, prior.Vhosts = tt.storedUsers, both
			config := withoutRabbitmqSpecValues(prior)
			config.Users, config.Vhosts = tt.users, tt.vhosts
			config.WaitTimeout = types.StringValue("21m")
			tt.change(config)

			diags := planResourceChange(t, "cozystack_rabbitmq", schema, prior, config, nil).Diagnostics
			if tt.names == "" {
				if len(diags) != 0 {
					t.Fatalf("diagnostics = %v, want none", diags)
				}

				return
			}

			if len(diags) != 1 || diags[0].Severity != tt.severity || !strings.Contains(diags[0].Detail, ": "+tt.names+". ") {
				t.Errorf("diagnostics = %v, want one %s that names %s", diags, tt.severity, tt.names)
			}
		})
	}
}
