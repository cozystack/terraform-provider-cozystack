package provider

import (
	"context"
	"math"
	"reflect"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework-jsontypes/jsontypes"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	rschema "github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

type widgetSpec struct {
	Size    types.String         `tfsdk:"size"`
	Count   types.Int64          `tfsdk:"count"`
	Ratio   types.Float64        `tfsdk:"ratio"`
	Enabled types.Bool           `tfsdk:"enabled"`
	Extra   jsontypes.Normalized `tfsdk:"extra"`
	Tags    types.List           `tfsdk:"tags"`
	Numbers types.List           `tfsdk:"numbers"`
	Labels  types.Map            `tfsdk:"labels"`
	Ports   types.Object         `tfsdk:"target_ports"`
	Disks   types.List           `tfsdk:"disks"`
}

var widgetSpecKeys = map[string]string{
	"size": "size", "count": "replicaCount", "ratio": "ratio", "enabled": "enabled", "extra": "extra",
	"tags": "tags", "numbers": "portNumbers", "labels": "labels",
	"target_ports": "targetPorts", "target_ports.http": "http", "target_ports.https_port": "https",
	"disks": "disks", "disks.disk_name": "diskName", "disks.size": "size",
}

var (
	widgetPortsType = types.ObjectType{AttrTypes: map[string]attr.Type{"http": types.Int64Type, "https_port": types.Int64Type}}
	widgetDiskType  = types.ObjectType{AttrTypes: map[string]attr.Type{"disk_name": types.StringType, "size": types.StringType}}
)

func widgetSpecSchema() rschema.Schema {
	return rschema.Schema{Attributes: map[string]rschema.Attribute{
		"size":    rschema.StringAttribute{Optional: true, Computed: true},
		"count":   rschema.Int64Attribute{Optional: true, Computed: true},
		"ratio":   rschema.Float64Attribute{Optional: true, Computed: true},
		"enabled": rschema.BoolAttribute{Optional: true, Computed: true},
		"extra":   rschema.StringAttribute{Optional: true, Computed: true, CustomType: jsontypes.NormalizedType{}},
		"tags":    rschema.ListAttribute{Optional: true, Computed: true, ElementType: types.StringType},
		"numbers": rschema.ListAttribute{Optional: true, Computed: true, ElementType: types.Int64Type},
		"labels":  rschema.MapAttribute{Optional: true, Computed: true, ElementType: types.StringType},
		"target_ports": rschema.SingleNestedAttribute{Optional: true, Computed: true, Attributes: map[string]rschema.Attribute{
			"http":       rschema.Int64Attribute{Optional: true, Computed: true},
			"https_port": rschema.Int64Attribute{Optional: true, Computed: true},
		}},
		"disks": rschema.ListNestedAttribute{Optional: true, Computed: true, NestedObject: rschema.NestedAttributeObject{
			Attributes: map[string]rschema.Attribute{
				"disk_name": rschema.StringAttribute{Required: true},
				"size":      rschema.StringAttribute{Optional: true, Computed: true},
			},
		}},
		"name": rschema.StringAttribute{Required: true},
	}}
}

func widgetPorts(http, https types.Int64) types.Object {
	return types.ObjectValueMust(widgetPortsType.AttrTypes, map[string]attr.Value{"http": http, "https_port": https})
}

func widgetDisk(name string, size types.String) attr.Value {
	return types.ObjectValueMust(widgetDiskType.AttrTypes, map[string]attr.Value{"disk_name": types.StringValue(name), "size": size})
}

func fullWidgetSpec() widgetSpec {
	return widgetSpec{
		Size:    types.StringValue("10Gi"),
		Count:   types.Int64Value(3),
		Ratio:   types.Float64Value(0.5),
		Enabled: types.BoolValue(false),
		Extra:   jsontypes.NewNormalizedValue(`{"a":[1,"b"]}`),
		Tags:    types.ListValueMust(types.StringType, []attr.Value{types.StringValue("x"), types.StringValue("y")}),
		Numbers: types.ListValueMust(types.Int64Type, []attr.Value{types.Int64Value(22), types.Int64Value(443)}),
		Labels:  types.MapValueMust(types.StringType, map[string]attr.Value{"team": types.StringValue("db"), "tier": types.StringValue("gold")}),
		Ports:   widgetPorts(types.Int64Value(80), types.Int64Value(443)),
		Disks:   types.ListValueMust(widgetDiskType, []attr.Value{widgetDisk("system", types.StringValue("5Gi")), widgetDisk("data", types.StringValue("20Gi"))}),
	}
}

func fullWidgetWire() map[string]any {
	return map[string]any{
		"size": "10Gi", "replicaCount": int64(3), "ratio": 0.5, "enabled": false,
		"extra":       map[string]any{"a": []any{float64(1), "b"}},
		"tags":        []any{"x", "y"},
		"portNumbers": []any{int64(22), int64(443)},
		"labels":      map[string]any{"team": "db", "tier": "gold"},
		"targetPorts": map[string]any{"http": int64(80), "https": int64(443)},
		"disks":       []any{map[string]any{"diskName": "system", "size": "5Gi"}, map[string]any{"diskName": "data", "size": "20Gi"}},
	}
}

func TestExpandGeneratedSpec(t *testing.T) {
	t.Parallel()

	unset := widgetSpec{
		Size:    types.StringUnknown(),
		Count:   types.Int64Null(),
		Ratio:   types.Float64Unknown(),
		Enabled: types.BoolNull(),
		Extra:   jsontypes.NewNormalizedNull(),
		Tags:    types.ListUnknown(types.StringType),
		Numbers: types.ListNull(types.Int64Type),
		Labels:  types.MapNull(types.StringType),
		Ports:   widgetPorts(types.Int64Unknown(), types.Int64Value(8443)),
		Disks:   types.ListValueMust(widgetDiskType, []attr.Value{widgetDisk("system", types.StringUnknown())}),
	}

	tests := map[string]struct {
		model widgetSpec
		want  map[string]any
	}{
		"every value set": {model: fullWidgetSpec(), want: fullWidgetWire()},
		"null and unknown values left out": {model: unset, want: map[string]any{
			"targetPorts": map[string]any{"https": int64(8443)},
			"disks":       []any{map[string]any{"diskName": "system"}},
		}},
		"empty collections and an object of nulls": {
			model: func() widgetSpec {
				model := unset
				model.Tags = types.ListValueMust(types.StringType, []attr.Value{})
				model.Numbers = types.ListValueMust(types.Int64Type, []attr.Value{})
				model.Labels = types.MapValueMust(types.StringType, map[string]attr.Value{})
				model.Ports = widgetPorts(types.Int64Null(), types.Int64Null())

				return model
			}(),
			want: map[string]any{
				"tags": []any{}, "portNumbers": []any{}, "labels": map[string]any{}, "targetPorts": map[string]any{},
				"disks": []any{map[string]any{"diskName": "system"}},
			},
		},
	}

	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			got, diags := expandGeneratedSpec(context.Background(), &tt.model, widgetSpecSchema(), widgetSpecKeys)
			if diags.HasError() {
				t.Fatalf("diagnostics: %v", diags)
			}

			if !reflect.DeepEqual(got, tt.want) {
				t.Errorf("spec = %#v, want %#v", got, tt.want)
			}
		})
	}
}

func TestExpandGeneratedSpecRejectsANullElement(t *testing.T) {
	t.Parallel()

	for name, model := range map[string]widgetSpec{
		"list": func() widgetSpec {
			model := fullWidgetSpec()
			model.Tags = types.ListValueMust(types.StringType, []attr.Value{types.StringValue("x"), types.StringNull()})

			return model
		}(),
		"map": func() widgetSpec {
			model := fullWidgetSpec()
			model.Labels = types.MapValueMust(types.StringType, map[string]attr.Value{"team": types.StringNull()})

			return model
		}(),
	} {
		if spec, diags := expandGeneratedSpec(context.Background(), &model, widgetSpecSchema(), widgetSpecKeys); !diags.HasError() {
			t.Errorf("%s: no error, spec %#v", name, spec)
		}
	}
}

func TestFlattenGeneratedSpec(t *testing.T) {
	t.Parallel()

	tests := map[string]struct {
		spec map[string]any
		want widgetSpec
	}{
		"every value set": {spec: fullWidgetWire(), want: fullWidgetSpec()},
		"absent keys read as null, unknown spec keys are ignored": {
			spec: map[string]any{"targetPorts": map[string]any{"http": int64(80)}, "unmodelled": true},
			want: widgetSpec{
				Size: types.StringNull(), Count: types.Int64Null(), Ratio: types.Float64Null(), Enabled: types.BoolNull(),
				Extra: jsontypes.NewNormalizedNull(), Tags: types.ListNull(types.StringType), Numbers: types.ListNull(types.Int64Type),
				Labels: types.MapNull(types.StringType),
				Ports:  widgetPorts(types.Int64Value(80), types.Int64Null()), Disks: types.ListNull(widgetDiskType),
			},
		},
		"empty collections and an object of nulls": {
			spec: map[string]any{
				"tags": []any{}, "portNumbers": []any{}, "labels": map[string]any{}, "targetPorts": map[string]any{}, "disks": []any{},
			},
			want: widgetSpec{
				Size: types.StringNull(), Count: types.Int64Null(), Ratio: types.Float64Null(), Enabled: types.BoolNull(),
				Extra: jsontypes.NewNormalizedNull(), Tags: types.ListValueMust(types.StringType, []attr.Value{}),
				Numbers: types.ListValueMust(types.Int64Type, []attr.Value{}),
				Labels:  types.MapValueMust(types.StringType, map[string]attr.Value{}),
				Ports:   widgetPorts(types.Int64Null(), types.Int64Null()), Disks: types.ListValueMust(widgetDiskType, []attr.Value{}),
			},
		},
		"numbers in the forms the dynamic client decodes": {
			spec: func() map[string]any {
				spec := fullWidgetWire()
				spec["size"], spec["replicaCount"], spec["ratio"] = float64(1000000), float64(3), int64(2)
				spec["portNumbers"] = []any{float64(22), float64(443)}

				return spec
			}(),
			want: func() widgetSpec {
				model := fullWidgetSpec()
				model.Size, model.Ratio = types.StringValue("1000000"), types.Float64Value(2)

				return model
			}(),
		},
		"integers at the bounds in the float form": {
			spec: func() map[string]any {
				spec := fullWidgetWire()
				spec["replicaCount"] = float64(1<<63 - 1024)
				spec["targetPorts"] = map[string]any{"http": float64(-1 << 63), "https": int64(443)}
				spec["portNumbers"] = []any{float64(-1 << 63), float64(1<<63 - 1024)}

				return spec
			}(),
			want: func() widgetSpec {
				model := fullWidgetSpec()
				model.Count = types.Int64Value(1<<63 - 1024)
				model.Ports = widgetPorts(types.Int64Value(math.MinInt64), types.Int64Value(443))
				model.Numbers = types.ListValueMust(types.Int64Type, []attr.Value{types.Int64Value(math.MinInt64), types.Int64Value(1<<63 - 1024)})

				return model
			}(),
		},
	}

	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			var got widgetSpec
			if diags := flattenGeneratedSpec(context.Background(), tt.spec, &got, widgetSpecSchema(), widgetSpecKeys); diags.HasError() {
				t.Fatalf("diagnostics: %v", diags)
			}

			if !reflect.DeepEqual(got, tt.want) {
				t.Errorf("model = %+v, want %+v", got, tt.want)
			}
		})
	}
}

func TestFlattenGeneratedSpecRejectsAValueOfAnotherType(t *testing.T) {
	t.Parallel()

	for name, spec := range map[string]map[string]any{
		"string for an integer":       {"replicaCount": "3"},
		"fraction for an integer":     {"replicaCount": 2.5},
		"number for a bool":           {"enabled": int64(1)},
		"bool for a string":           {"size": true},
		"integer out of range":        {"replicaCount": float64(1e19)},
		"integer below range":         {"replicaCount": float64(-1e19)},
		"integer at 2^63":             {"replicaCount": float64(1 << 63)},
		"string for a list":           {"tags": "x"},
		"string in an integer list":   {"portNumbers": []any{int64(22), "443"}},
		"fraction in an integer list": {"portNumbers": []any{int64(22), 2.5}},
		"list for an object":          {"targetPorts": []any{}},
	} {
		var got widgetSpec
		if diags := flattenGeneratedSpec(context.Background(), spec, &got, widgetSpecSchema(), widgetSpecKeys); !diags.HasError() {
			t.Errorf("%s: no error, model %+v", name, got)
		}
	}
}
