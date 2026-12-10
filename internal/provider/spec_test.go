package provider

import (
	"context"
	"reflect"
	"strings"
	"testing"

	"github.com/cozystack/terraform-provider-cozystack/internal/client"
	"github.com/hashicorp/terraform-plugin-framework-jsontypes/jsontypes"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	dsschema "github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	rschema "github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
)

// kernelModuleObjectType stands in for a nested-object spec entry whose empty
// form is meaningful, exercising the presence-preserving helpers end to end.
func kernelModuleObjectType() map[string]attr.Type {
	return map[string]attr.Type{
		attrName:     types.StringType,
		"parameters": types.ListType{ElemType: types.StringType},
	}
}

type kernelModuleData struct {
	Name       types.String `tfsdk:"name"`
	Parameters types.List   `tfsdk:"parameters"`
}

func buildKernelModule(module kernelModuleData) map[string]any {
	entry := map[string]any{attrName: module.Name.ValueString()}

	_ = setOptionalStringList(context.Background(), entry, "parameters", module.Parameters)

	return entry
}

func kernelModuleList(t *testing.T, modules ...attr.Value) types.List {
	t.Helper()

	return types.ListValueMust(types.ObjectType{AttrTypes: kernelModuleObjectType()}, modules)
}

func TestSetOptionalObjectList_NullOmitsKey(t *testing.T) {
	t.Parallel()

	spec := map[string]any{}

	diags := setOptionalObjectList(
		context.Background(),
		spec,
		"kernelModules",
		types.ListNull(types.ObjectType{AttrTypes: kernelModuleObjectType()}),
		buildKernelModule,
	)
	if diags.HasError() {
		t.Fatalf("diagnostics: %v", diags)
	}

	if _, ok := spec["kernelModules"]; ok {
		t.Errorf("kernelModules present for a null attribute, want the key omitted")
	}
}

func TestSetOptionalObjectList_UnknownOmitsKey(t *testing.T) {
	t.Parallel()

	spec := map[string]any{}

	diags := setOptionalObjectList(
		context.Background(),
		spec,
		"kernelModules",
		types.ListUnknown(types.ObjectType{AttrTypes: kernelModuleObjectType()}),
		buildKernelModule,
	)
	if diags.HasError() {
		t.Fatalf("diagnostics: %v", diags)
	}

	if _, ok := spec["kernelModules"]; ok {
		t.Errorf("kernelModules present for an unknown attribute, want the key omitted")
	}
}

func TestSetOptionalObjectList_EmptyWritesEmptyList(t *testing.T) {
	t.Parallel()

	spec := map[string]any{}

	diags := setOptionalObjectList(
		context.Background(),
		spec,
		"kernelModules",
		kernelModuleList(t),
		buildKernelModule,
	)
	if diags.HasError() {
		t.Fatalf("diagnostics: %v", diags)
	}

	raw, ok := spec["kernelModules"]
	if !ok {
		t.Fatalf("kernelModules absent for an empty list, want an explicit empty list")
	}

	items, ok := raw.([]any)
	if !ok || len(items) != 0 {
		t.Errorf("kernelModules = %#v, want an empty []any", raw)
	}
}

func TestSetOptionalObjectList_PopulatedWritesEntries(t *testing.T) {
	t.Parallel()

	module := types.ObjectValueMust(kernelModuleObjectType(), map[string]attr.Value{
		attrName:     types.StringValue("nvidia"),
		"parameters": types.ListValueMust(types.StringType, []attr.Value{types.StringValue("NVreg_NvLinkDisable=1")}),
	})

	spec := map[string]any{}

	diags := setOptionalObjectList(
		context.Background(),
		spec,
		"kernelModules",
		kernelModuleList(t, module),
		buildKernelModule,
	)
	if diags.HasError() {
		t.Fatalf("diagnostics: %v", diags)
	}

	items, _ := spec["kernelModules"].([]any)
	if len(items) != 1 {
		t.Fatalf("kernelModules has %d entries, want 1", len(items))
	}

	entry, _ := items[0].(map[string]any)
	if entry[attrName] != "nvidia" {
		t.Errorf("name = %v, want nvidia", entry[attrName])
	}

	parameters, _ := entry["parameters"].([]any)
	if len(parameters) != 1 || parameters[0] != "NVreg_NvLinkDisable=1" {
		t.Errorf("parameters = %v, want [NVreg_NvLinkDisable=1]", parameters)
	}
}

func TestSpecObjectListOrNull_AbsentKeyIsNull(t *testing.T) {
	t.Parallel()

	spec := map[string]any{}

	got, diags := specObjectListOrNull(spec["kernelModules"], kernelModuleObjectType(), flattenKernelModule)
	if diags.HasError() {
		t.Fatalf("diagnostics: %v", diags)
	}

	if !got.IsNull() {
		t.Errorf("kernelModules = %v for an absent key, want null", got)
	}
}

func TestSpecObjectListOrNull_EmptyListStaysEmpty(t *testing.T) {
	t.Parallel()

	spec := map[string]any{"kernelModules": []any{}}

	got, diags := specObjectListOrNull(spec["kernelModules"], kernelModuleObjectType(), flattenKernelModule)
	if diags.HasError() {
		t.Fatalf("diagnostics: %v", diags)
	}

	if got.IsNull() {
		t.Fatalf("kernelModules is null for a stored empty list, want an empty list")
	}

	if len(got.Elements()) != 0 {
		t.Errorf("kernelModules has %d elements, want 0", len(got.Elements()))
	}
}

func TestSpecObjectListOrNull_RoundTripsEntries(t *testing.T) {
	t.Parallel()

	spec := map[string]any{"kernelModules": []any{
		map[string]any{attrName: "nvidia", "parameters": []any{"NVreg_NvLinkDisable=1"}},
		map[string]any{attrName: "nvidia_uvm"},
	}}

	got, diags := specObjectListOrNull(spec["kernelModules"], kernelModuleObjectType(), flattenKernelModule)
	if diags.HasError() {
		t.Fatalf("diagnostics: %v", diags)
	}

	elements := got.Elements()
	if len(elements) != 2 {
		t.Fatalf("kernelModules has %d elements, want 2", len(elements))
	}

	var modules []kernelModuleData
	if diags := got.ElementsAs(context.Background(), &modules, false); diags.HasError() {
		t.Fatalf("diagnostics: %v", diags)
	}

	if modules[0].Name.ValueString() != "nvidia" || modules[0].Parameters.IsNull() {
		t.Errorf("first module = %+v, want nvidia with parameters", modules[0])
	}

	// A module carrying no parameters keeps the attribute null rather than
	// materialising an empty list the config never wrote.
	if !modules[1].Parameters.IsNull() {
		t.Errorf("second module parameters = %v, want null", modules[1].Parameters)
	}
}

func flattenKernelModule(entry map[string]any) map[string]attr.Value {
	return map[string]attr.Value{
		attrName:     types.StringValue(specString(entry, attrName)),
		"parameters": specStringListOrNull(entry["parameters"]),
	}
}

func TestSetOptionalStringList_ThreeStates(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		value   types.List
		present bool
		length  int
	}{
		{name: "null omits the key", value: types.ListNull(types.StringType)},
		{name: "unknown omits the key", value: types.ListUnknown(types.StringType)},
		{
			name:    "empty writes an empty list",
			value:   types.ListValueMust(types.StringType, []attr.Value{}),
			present: true,
		},
		{
			name:    "populated writes the entries",
			value:   types.ListValueMust(types.StringType, []attr.Value{types.StringValue("quiet")}),
			present: true,
			length:  1,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			spec := map[string]any{}

			if diags := setOptionalStringList(context.Background(), spec, "parameters", tt.value); diags.HasError() {
				t.Fatalf("diagnostics: %v", diags)
			}

			raw, ok := spec["parameters"]
			if ok != tt.present {
				t.Fatalf("parameters present = %v, want %v", ok, tt.present)
			}

			if !tt.present {
				return
			}

			items, _ := raw.([]any)
			if len(items) != tt.length {
				t.Errorf("parameters has %d entries, want %d", len(items), tt.length)
			}
		})
	}
}

func TestSpecStringListOrNull_DistinguishesAbsentFromEmpty(t *testing.T) {
	t.Parallel()

	if got := specStringListOrNull(nil); !got.IsNull() {
		t.Errorf("absent key = %v, want null", got)
	}

	got := specStringListOrNull([]any{})
	if got.IsNull() {
		t.Fatalf("stored empty list flattened to null, want an empty list")
	}

	if len(got.Elements()) != 0 {
		t.Errorf("stored empty list has %d elements, want 0", len(got.Elements()))
	}
}

// stringListOrNull is the collapsing counterpart: it is correct for keys whose
// empty and unset forms mean the same thing, and this pins the difference so the
// two helpers do not drift into each other.
func TestStringListOrNull_CollapsesEmptyToNull(t *testing.T) {
	t.Parallel()

	if got := stringListOrNull([]any{}); !got.IsNull() {
		t.Errorf("stored empty list = %v, want null for the collapsing helper", got)
	}
}

func TestSetOptionalString_ThreeStates(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		value   types.String
		present bool
		want    string
	}{
		{name: "null omits the key", value: types.StringNull()},
		{name: "unknown omits the key", value: types.StringUnknown()},
		{name: "empty writes an empty string", value: types.StringValue(""), present: true},
		{name: "set writes the value", value: types.StringValue("gpu/nvidia-open"), present: true, want: "gpu/nvidia-open"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			spec := map[string]any{}
			setOptionalString(spec, "schematicID", tt.value)

			raw, ok := spec["schematicID"]
			if ok != tt.present {
				t.Fatalf("schematicID present = %v, want %v", ok, tt.present)
			}

			if tt.present && raw != tt.want {
				t.Errorf("schematicID = %v, want %q", raw, tt.want)
			}
		})
	}
}

func TestSpecStringOrNull_DistinguishesAbsentFromEmpty(t *testing.T) {
	t.Parallel()

	if got := specStringOrNull(map[string]any{}, "schematicID"); !got.IsNull() {
		t.Errorf("absent key = %v, want null", got)
	}

	got := specStringOrNull(map[string]any{"schematicID": ""}, "schematicID")
	if got.IsNull() || got.ValueString() != "" {
		t.Errorf("stored empty string = %v, want an empty string value", got)
	}
}

// optionalSpecQuantity is the collapsing counterpart, reading a stored empty
// string back as null. Pinned so the presence-preserving reader is not swapped
// for it by mistake.
func TestOptionalSpecQuantity_CollapsesEmptyToNull(t *testing.T) {
	t.Parallel()

	if got := optionalSpecQuantity(map[string]any{attrCPU: ""}, attrCPU); !got.IsNull() {
		t.Errorf("stored empty string = %v, want null for the collapsing helper", got)
	}
}

// specModel is the expand/flatten pair every application model implements. It
// lets the shared-block tests below drive each kind through the same checks.
type specModel interface {
	expand(ctx context.Context) (*client.Application, diag.Diagnostics)
	flatten(app *client.Application) diag.Diagnostics
}

func expandSpec(t *testing.T, model specModel) map[string]any {
	t.Helper()

	app, diags := model.expand(context.Background())
	if diags.HasError() {
		t.Fatalf("expand diagnostics: %v", diags)
	}

	return app.Spec
}

func flattenSpec(t *testing.T, model specModel, spec map[string]any) {
	t.Helper()

	app := &client.Application{Name: "instance", Namespace: "tenant-root", Spec: spec}
	if diags := model.flatten(app); diags.HasError() {
		t.Fatalf("flatten diagnostics: %v", diags)
	}
}

// resourcesBlock exercises both resource fields in spec-coverage fixtures.
func resourcesBlock() types.Object {
	return types.ObjectValueMust(resourcesObjectType(), map[string]attr.Value{
		"cpu":    types.StringValue("500m"),
		"memory": types.StringValue("512Mi"),
	})
}

// tlsBlock builds a tls block with an explicit enabled flag.
func tlsBlock(enabled bool) types.Object {
	return types.ObjectValueMust(tlsObjectType(), map[string]attr.Value{attrEnabled: types.BoolValue(enabled)})
}

// backupBlock builds a backup block with both flags set.
func backupBlock(useSystemBucket, enabled bool) types.Object {
	return backupValue(types.BoolValue(useSystemBucket), types.BoolValue(enabled))
}

// backupValue builds a backup block whose flags may be null or unknown.
func backupValue(useSystemBucket, enabled types.Bool) types.Object {
	return types.ObjectValueMust(
		backupObjectType(),
		map[string]attr.Value{attrUseSystemBucket: useSystemBucket, attrEnabled: enabled},
	)
}

// blockCase wires one kind's model to a shared nested block: expand it with the
// block set to value, and flatten a server spec back to the block.
type blockCase struct {
	expand  func(t *testing.T, value types.Object) map[string]any
	flatten func(t *testing.T, spec map[string]any) types.Object
}

// tlsCases covers every kind carrying the v1.6 tls block.
func tlsCases() map[string]blockCase {
	return map[string]blockCase{
		"kafka": {
			expand: func(t *testing.T, value types.Object) map[string]any {
				t.Helper()

				model := fullKafkaModel()
				model.TLS = value

				return expandSpec(t, &model)
			},
			flatten: func(t *testing.T, spec map[string]any) types.Object {
				t.Helper()

				var model kafkaModel

				flattenSpec(t, &model, spec)

				return model.TLS
			},
		},
		"nats": {
			expand: func(t *testing.T, value types.Object) map[string]any {
				t.Helper()

				model := fullNatsModel()
				model.TLS = value

				return expandSpec(t, &model)
			},
			flatten: func(t *testing.T, spec map[string]any) types.Object {
				t.Helper()

				var model natsModel

				flattenSpec(t, &model, spec)

				return model.TLS
			},
		},
		"qdrant": {
			expand: func(t *testing.T, value types.Object) map[string]any {
				t.Helper()

				model := fullQdrantModel()
				model.TLS = value

				return expandSpec(t, &model)
			},
			flatten: func(t *testing.T, spec map[string]any) types.Object {
				t.Helper()

				var model qdrantModel

				flattenSpec(t, &model, spec)

				return model.TLS
			},
		},
		"postgresql": {
			expand: func(t *testing.T, value types.Object) map[string]any {
				t.Helper()

				model := fullPostgresqlModel()
				model.TLS = value

				return expandSpec(t, &model)
			},
			flatten: func(t *testing.T, spec map[string]any) types.Object {
				t.Helper()

				var model postgresqlModel

				flattenSpec(t, &model, spec)

				return model.TLS
			},
		},
	}
}

// TestTLSBlock_UnsetOmitsKey pins the tri-state contract: an unset block leaves
// the spec key out entirely, so the chart keeps inheriting `external`.
func TestTLSBlock_UnsetOmitsKey(t *testing.T) {
	t.Parallel()

	for name, kind := range tlsCases() {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			if _, ok := kind.expand(t, types.ObjectNull(tlsObjectType()))[specTLS]; ok {
				t.Errorf("null tls emits the %q key, want it omitted", specTLS)
			}

			if _, ok := kind.expand(t, types.ObjectUnknown(tlsObjectType()))[specTLS]; ok {
				t.Errorf("unknown tls emits the %q key, want it omitted", specTLS)
			}

			blockWithoutEnabled := types.ObjectValueMust(
				tlsObjectType(),
				map[string]attr.Value{attrEnabled: types.BoolNull()},
			)
			if _, ok := kind.expand(t, blockWithoutEnabled)[specTLS]; ok {
				t.Errorf("tls without enabled emits the %q key, want it omitted", specTLS)
			}
		})
	}
}

// TestTLSBlock_SetEmitsEnabled checks both explicit states reach the spec — an
// explicit false is the whole point of the override.
func TestTLSBlock_SetEmitsEnabled(t *testing.T) {
	t.Parallel()

	for name, kind := range tlsCases() {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			for _, want := range []bool{true, false} {
				block, ok := kind.expand(t, tlsBlock(want))[specTLS].(map[string]any)
				if !ok {
					t.Fatalf("tls enabled=%v did not emit a %q object", want, specTLS)
				}

				if block[attrEnabled] != want {
					t.Errorf("tls.enabled = %v, want %v", block[attrEnabled], want)
				}
			}
		})
	}
}

// TestTLSBlock_Flatten covers the read direction, including the `tls: {}` form
// the upstream schema default produces, which must stay null rather than drift.
func TestTLSBlock_Flatten(t *testing.T) {
	t.Parallel()

	for name, kind := range tlsCases() {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			if got := kind.flatten(t, map[string]any{}); !got.IsNull() {
				t.Errorf("absent tls flattens to %v, want null", got)
			}

			if got := kind.flatten(t, map[string]any{specTLS: map[string]any{}}); !got.IsNull() {
				t.Errorf("empty tls flattens to %v, want null", got)
			}

			got := kind.flatten(t, map[string]any{specTLS: map[string]any{attrEnabled: false}})
			if got.IsNull() {
				t.Fatalf("tls.enabled=false flattens to null, want an object")
			}

			enabled, _ := got.Attributes()[attrEnabled].(types.Bool)
			if enabled.IsNull() || enabled.ValueBool() {
				t.Errorf("tls.enabled = %v, want false", enabled)
			}
		})
	}
}

// backupCases covers the kinds carrying the minimal backup block.
func backupCases() map[string]blockCase {
	return map[string]blockCase{
		"postgresql": {
			expand: func(t *testing.T, value types.Object) map[string]any {
				t.Helper()

				model := fullPostgresqlModel()
				model.Backup = value

				return expandSpec(t, &model)
			},
			flatten: func(t *testing.T, spec map[string]any) types.Object {
				t.Helper()

				var model postgresqlModel

				flattenSpec(t, &model, spec)

				return model.Backup
			},
		},
		"clickhouse": {
			expand: func(t *testing.T, value types.Object) map[string]any {
				t.Helper()

				model := fullClickhouseModel()
				model.Backup = value

				return expandSpec(t, &model)
			},
			flatten: func(t *testing.T, spec map[string]any) types.Object {
				t.Helper()

				var model clickhouseModel

				flattenSpec(t, &model, spec)

				return model.Backup
			},
		},
	}
}

// TestBackupBlock_UnsetOmitsKey keeps the block presence-preserving: the rest of
// the backup spec is deliberately unmanaged, so an unset block must leave the
// key out rather than pin a partial backup object the chart would then honour.
func TestBackupBlock_UnsetOmitsKey(t *testing.T) {
	t.Parallel()

	for name, kind := range backupCases() {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			if _, ok := kind.expand(t, types.ObjectNull(backupObjectType()))[specBackup]; ok {
				t.Errorf("null backup emits the %q key, want it omitted", specBackup)
			}

			if _, ok := kind.expand(t, backupValue(types.BoolNull(), types.BoolNull()))[specBackup]; ok {
				t.Errorf("backup without a flag emits the %q key, want it omitted", specBackup)
			}
		})
	}
}

func TestBackupBlock_RoundTrip(t *testing.T) {
	t.Parallel()

	for name, kind := range backupCases() {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			block, ok := kind.expand(t, backupBlock(true, true))[specBackup].(map[string]any)
			if !ok {
				t.Fatalf("backup block did not emit a %q object", specBackup)
			}

			if block[specUseSystemBucket] != true || block[attrEnabled] != true {
				t.Errorf("backup = %v, want useSystemBucket and enabled true", block)
			}

			if got := kind.expand(t, backupValue(types.BoolValue(true), types.BoolUnknown()))[specBackup]; !reflect.DeepEqual(
				got, map[string]any{specUseSystemBucket: true},
			) {
				t.Errorf("backup with enabled unknown = %v, want only useSystemBucket", got)
			}

			if got := kind.flatten(t, map[string]any{specBackup: map[string]any{}}); !got.IsNull() {
				t.Errorf("backup without a flag flattens to %v, want null", got)
			}

			// The shape an untouched instance actually reads back as: the
			// aggregated apiserver materialises the upstream schema defaults,
			// so both flags are present and false even though nobody set them.
			// Only the modelled leaves may reach state.
			served := kind.flatten(t, map[string]any{specBackup: map[string]any{
				"enabled":           false,
				specUseSystemBucket: false,
				"retentionPolicy":   "30d",
			}})
			if served.IsNull() {
				t.Fatalf("server-defaulted backup flattens to null, want an object")
			}

			if !served.Equal(backupBlock(false, false)) {
				t.Errorf("server-defaulted backup flattens to %v, want both flags false", served)
			}

			if got := kind.flatten(t, map[string]any{specBackup: block}); !got.Equal(backupBlock(true, true)) {
				t.Errorf("backup flattens to %v, want both flags true", got)
			}
		})
	}
}

// The data sources bind the same models to their own schemas, where a flag the
// resource block models but the data-source block lacks fails at runtime.
func TestBackupBlock_DataSourceSchemas(t *testing.T) {
	t.Parallel()

	roundTrip := func(t *testing.T, schema dsschema.Schema, in, out any) {
		t.Helper()

		ctx := context.Background()
		state := tfsdk.State{Schema: schema, Raw: tftypes.NewValue(schema.Type().TerraformType(ctx), nil)}

		if diags := state.Set(ctx, in); diags.HasError() {
			t.Fatalf("state.Set: %v", diags)
		}

		if diags := state.Get(ctx, out); diags.HasError() {
			t.Fatalf("state.Get: %v", diags)
		}
	}

	t.Run("clickhouse", func(t *testing.T) {
		t.Parallel()

		in := fullClickhouseModel()

		var out clickhouseModel

		roundTrip(t, clickhouseDataSourceSchema(), &in, &out)

		if !out.Backup.Equal(backupBlock(true, true)) {
			t.Errorf("backup = %v, want both flags true", out.Backup)
		}
	})

	t.Run("postgresql", func(t *testing.T) {
		t.Parallel()

		in := fullPostgresqlModel()
		in.Endpoints = types.ObjectNull(pgConnectionObjectType())

		var out postgresqlModel

		roundTrip(t, postgresDataSourceSchema(), &in, &out)

		if !out.Backup.Equal(backupBlock(true, true)) {
			t.Errorf("backup = %v, want both flags true", out.Backup)
		}
	})
}

// TestBackupBlockIsComputed pins the backup block as computed. The aggregated
// apiserver materialises the upstream schema defaults on every read, and the
// upstream backup schema defaults both flags, so an instance that never asked
// for backups still reads back as `backup: {useSystemBucket: false, enabled:
// false}`. An optional-only block has nowhere to put that value when the
// practitioner omits the block, and every update then fails with an
// inconsistent-result error. The same default makes enabled computed, while the
// configuration must still be able to set it.
func TestBackupBlockIsComputed(t *testing.T) {
	t.Parallel()

	ctx := context.Background()

	kinds := map[string]bool{"cozystack_postgres": true, "cozystack_clickhouse": true}
	seen := 0

	for _, factory := range New("test")().Resources(ctx) {
		res := factory()

		var metadata resource.MetadataResponse

		res.Metadata(ctx, resource.MetadataRequest{ProviderTypeName: "cozystack"}, &metadata)

		if !kinds[metadata.TypeName] {
			continue
		}

		seen++

		var schemaResp resource.SchemaResponse

		res.Schema(ctx, resource.SchemaRequest{}, &schemaResp)

		backup, ok := schemaResp.Schema.Attributes[specBackup]
		if !ok {
			t.Errorf("%s has no backup block", metadata.TypeName)

			continue
		}

		if !backup.IsComputed() {
			t.Errorf("%s: backup block is not computed", metadata.TypeName)
		}

		nested, _ := backup.(rschema.SingleNestedAttribute)
		if enabled := nested.Attributes[attrEnabled]; enabled == nil || !enabled.IsOptional() || !enabled.IsComputed() {
			t.Errorf("%s: backup.enabled is not optional and computed", metadata.TypeName)
		}
	}

	if seen != len(kinds) {
		t.Errorf("checked %d kinds, want %d", seen, len(kinds))
	}
}

// jsonList builds a list of JSON documents in the shape the schema declares.
func jsonList(t *testing.T, documents ...string) types.List {
	t.Helper()

	elements := make([]attr.Value, 0, len(documents))
	for _, document := range documents {
		elements = append(elements, jsontypes.NewNormalizedValue(document))
	}

	return types.ListValueMust(jsontypes.NormalizedType{}, elements)
}

func TestSetOptionalJSONList_ThreeStates(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		value   types.List
		present bool
		length  int
	}{
		{name: "null omits the key", value: types.ListNull(jsontypes.NormalizedType{})},
		{name: "unknown omits the key", value: types.ListUnknown(jsontypes.NormalizedType{})},
		{name: "empty writes an empty list", value: jsonList(t), present: true},
		{
			name:    "populated writes the documents",
			value:   jsonList(t, `{"name":"auth-config"}`),
			present: true,
			length:  1,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			spec := map[string]any{}

			if diags := setOptionalJSONList(context.Background(), spec, "extraVolumes", tt.value); diags.HasError() {
				t.Fatalf("diagnostics: %v", diags)
			}

			raw, ok := spec["extraVolumes"]
			if ok != tt.present {
				t.Fatalf("extraVolumes present = %v, want %v", ok, tt.present)
			}

			if !tt.present {
				return
			}

			items, _ := raw.([]any)
			if len(items) != tt.length {
				t.Errorf("extraVolumes has %d entries, want %d", len(items), tt.length)
			}
		})
	}
}

// A list element that is not a JSON document is reachable from configuration —
// `extra_volumes = [null]` is enough — so the diagnostic has to say which
// element, not just which key.
func TestSetOptionalJSONList_ReportsTheOffendingElement(t *testing.T) {
	t.Parallel()

	value := types.ListValueMust(jsontypes.NormalizedType{}, []attr.Value{
		jsontypes.NewNormalizedValue(`{"name":"auth-config"}`),
		jsontypes.NewNormalizedNull(),
	})

	spec := map[string]any{}

	diags := setOptionalJSONList(context.Background(), spec, "extraVolumes", value)
	if !diags.HasError() {
		t.Fatalf("a null element produced no error")
	}

	detail := diags.Errors()[0].Detail()
	if !strings.Contains(detail, "Element 1") {
		t.Errorf("detail = %q, want it to name element 1", detail)
	}

	if _, ok := spec["extraVolumes"]; ok {
		t.Errorf("extraVolumes written despite the error")
	}
}

func TestSpecJSONListOrNull_DistinguishesAbsentFromEmpty(t *testing.T) {
	t.Parallel()

	absent, diags := specJSONListOrNull(nil)
	if diags.HasError() {
		t.Fatalf("diagnostics: %v", diags)
	}

	if !absent.IsNull() {
		t.Errorf("absent key = %v, want null", absent)
	}

	empty, diags := specJSONListOrNull([]any{})
	if diags.HasError() {
		t.Fatalf("diagnostics: %v", diags)
	}

	if empty.IsNull() || len(empty.Elements()) != 0 {
		t.Errorf("stored empty list = %v, want an empty list", empty)
	}

	got, diags := specJSONListOrNull([]any{map[string]any{"name": "auth-config"}})
	if diags.HasError() {
		t.Fatalf("diagnostics: %v", diags)
	}

	document, _ := got.Elements()[0].(jsontypes.Normalized)
	if document.ValueString() != `{"name":"auth-config"}` {
		t.Errorf("document = %s, want the auth-config volume", document.ValueString())
	}
}
