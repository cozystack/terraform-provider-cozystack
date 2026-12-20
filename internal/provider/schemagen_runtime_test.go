//go:build schemagen

package provider

import (
	"context"
	"reflect"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework-jsontypes/jsontypes"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-framework/types/basetypes"
)

// redisServerSpec is what the aggregated apiserver returns for a Redis created
// with an empty spec: every schema default materialised.
func redisServerSpec() map[string]any {
	return map[string]any{
		"replicas": int64(2), "resources": map[string]any{}, "resourcesPreset": "t1.nano",
		"affinity": map[string]any{"redis": map[string]any{}, "sentinel": map[string]any{}},
		"size":     "1Gi", "storageClass": "", "external": false, "version": "v8", "tls": map[string]any{},
		"authEnabled": true, "maxmemoryPolicy": "noeviction", "snapshots": true,
		"sentinel": map[string]any{}, "schedulingClass": "",
	}
}

func redisAttrTypes(t *testing.T) map[string]attr.Type {
	t.Helper()

	objectType, ok := genRedisSchema().Type().(basetypes.ObjectType)
	if !ok {
		t.Fatal("schema type is not an object")
	}

	return objectType.AttrTypes
}

func TestGenericFlattenKeepsEmptyApartFromNull(t *testing.T) {
	t.Parallel()

	values, diags := flattenFields(genRedisFields, redisServerSpec(), redisAttrTypes(t))
	if diags.HasError() {
		t.Fatal(diags)
	}

	tls, _ := values["tls"].(types.Object)
	if tls.IsNull() || !tls.Attributes()["enabled"].IsNull() {
		t.Errorf("tls = %v, want the empty server block as a known object with null fields", tls)
	}

	if !values["maxmemory"].IsNull() || !values["min_replicas_to_write"].IsNull() {
		t.Errorf("keys absent from the spec must flatten to null: maxmemory=%v min_replicas_to_write=%v",
			values["maxmemory"], values["min_replicas_to_write"])
	}

	affinity, _ := values["affinity"].(types.Object)
	if got := affinity.Attributes()["redis"]; !got.Equal(jsontypes.NewNormalizedValue("{}")) {
		t.Errorf("affinity.redis = %v, want the empty free-form object", got)
	}
}

func TestGenericExpandRoundTripsTheServerSpec(t *testing.T) {
	t.Parallel()

	values, diags := flattenFields(genRedisFields, redisServerSpec(), redisAttrTypes(t))
	if diags.HasError() {
		t.Fatal(diags)
	}

	spec, diags := expandFields(genRedisFields, values)
	if diags.HasError() {
		t.Fatal(diags)
	}

	if !reflect.DeepEqual(spec, redisServerSpec()) {
		t.Errorf("expand(flatten(spec)) = %#v, want %#v", spec, redisServerSpec())
	}
}

func TestGenericExpandLeavesUnsetValuesOut(t *testing.T) {
	t.Parallel()

	values, diags := flattenFields(genRedisFields, redisServerSpec(), redisAttrTypes(t))
	if diags.HasError() {
		t.Fatal(diags)
	}

	attrTypes := redisAttrTypes(t)
	values["replicas"] = basetypes.NewInt64Unknown()
	values["sentinel"], _ = nullValueOf(attrTypes["sentinel"])

	spec, diags := expandFields(genRedisFields, values)
	if diags.HasError() {
		t.Fatal(diags)
	}

	for _, key := range []string{"replicas", "sentinel", "maxmemory"} {
		if _, ok := spec[key]; ok {
			t.Errorf("spec[%q] = %v, want the key left out", key, spec[key])
		}
	}

	if got := spec["tls"]; !reflect.DeepEqual(got, map[string]any{}) {
		t.Errorf("spec[tls] = %#v, want the configured empty block written as {}", got)
	}
}

func TestRequiredInConfigFailsOnlyOnNull(t *testing.T) {
	t.Parallel()

	for _, tt := range []struct {
		value types.String
		fails bool
	}{
		{value: types.StringNull(), fails: true},
		{value: types.StringValue("a@example.com"), fails: false},
		{value: types.StringUnknown(), fails: false},
	} {
		var resp validator.StringResponse

		requiredInConfig().ValidateString(context.Background(), validator.StringRequest{ConfigValue: tt.value}, &resp)

		if resp.Diagnostics.HasError() != tt.fails {
			t.Errorf("requiredInConfig(%v) failed = %v, want %v", tt.value, resp.Diagnostics.HasError(), tt.fails)
		}
	}
}
