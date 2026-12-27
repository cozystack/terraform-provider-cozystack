package provider

import (
	"context"
	"strconv"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

// Attribute and spec-key names shared across resource kinds. Where a spec key
// equals the Terraform attribute name, one constant serves schema, expand, and
// flatten alike.
const (
	attrID        = "id"
	attrName      = "name"
	attrNamespace = "namespace"
	attrReady     = "ready"
	attrVersion   = "version"
)

const (
	attrStorageClass = "storage_class"
	attrChartVersion = "chart_version"
	attrUID          = "uid"
)

// Attribute and spec-key names of the tls and backup blocks.
const (
	attrEnabled         = "enabled"
	attrUseSystemBucket = "use_system_bucket"

	specTLS    = "tls"
	specBackup = "backup"
)

// Attribute and spec-key names of the per-application scheduling class.
const (
	attrSchedulingClass = "scheduling_class"
	specSchedulingClass = "schedulingClass"
)

// Shared helpers for reading and writing the free-form application spec across
// Cozystack resource kinds.

func specString(spec map[string]any, key string) string {
	if v, ok := spec[key].(string); ok {
		return v
	}

	return ""
}

// rawStatusString reads a string field from an application's raw status object.
func rawStatusString(raw map[string]any, key string) string {
	if v, ok := raw[key].(string); ok {
		return v
	}

	return ""
}

// quantityString renders a quantity read from spec. The schemas declare
// quantities int-or-string, so an object written outside Terraform can hold a
// JSON number, which the dynamic client decodes as int64 when it is written as
// an integer that fits, and as float64 otherwise.
func quantityString(value any) (string, bool) {
	switch v := value.(type) {
	case string:
		return v, true
	case int64:
		return strconv.FormatInt(v, 10), true
	case float64:
		// Not %v, which prints a million as 1e+06.
		return strconv.FormatFloat(v, 'f', -1, 64), true
	default:
		return "", false
	}
}

// expandStringList renders a list of strings into a spec value.
func expandStringList(ctx context.Context, value types.List) ([]any, diag.Diagnostics) {
	var diags diag.Diagnostics

	out := []any{}

	if value.IsNull() || value.IsUnknown() {
		return out, diags
	}

	var items []string
	diags.Append(value.ElementsAs(ctx, &items, false)...)

	for _, item := range items {
		out = append(out, item)
	}

	return out, diags
}

// flattenStringList builds a string list from a spec value, null for an absent
// one. An empty list stays empty, as a configuration may set it.
func flattenStringList(raw any) types.List {
	if items, ok := raw.([]any); ok && len(items) == 0 {
		return types.ListValueMust(types.StringType, []attr.Value{})
	}

	return stringListOrNull(raw)
}

// stringListOrNull converts a spec []any into a Terraform string list, or null
// when empty. It is diagnostic-free for use inside object builders.
func stringListOrNull(raw any) types.List {
	items, ok := raw.([]any)
	if !ok || len(items) == 0 {
		return types.ListNull(types.StringType)
	}

	elements := make([]attr.Value, 0, len(items))
	for _, item := range items {
		text, _ := item.(string)
		elements = append(elements, types.StringValue(text))
	}

	return types.ListValueMust(types.StringType, elements)
}

func stringsToAny(items []string) []any {
	out := make([]any, len(items))
	for i, item := range items {
		out[i] = item
	}

	return out
}

// Presence-preserving spec fields.
//
// Most optional spec keys treat "absent" and "empty" alike, so the helpers above
// deliberately collapse the two: a null attribute expands to an empty value and
// an empty value flattens back to null. A few upstream keys instead give the
// empty form its own meaning — the chart substitutes its own value when the key
// is absent, and an explicitly empty value opts out of that substitution. For
// those, collapsing the states silently reinstates the substitution the operator
// opted out of, and flattening a stored empty value back to null makes every
// apply report drift. The helpers below carry the distinction through both
// directions: they write a key only when the attribute is set, and they read a
// key back as null only when it is absent.

// setOptionalString writes a string into spec under key. A null or unknown
// attribute leaves the key out; an explicit empty string is written.
func setOptionalString(spec map[string]any, key string, value types.String) {
	if value.IsNull() || value.IsUnknown() {
		return
	}

	spec[key] = value.ValueString()
}

// specStringOrNull reads a string from spec, flattening an absent key to null
// and a present empty string to an empty string value.
func specStringOrNull(spec map[string]any, key string) types.String {
	text, ok := spec[key].(string)
	if !ok {
		return types.StringNull()
	}

	return types.StringValue(text)
}

// specNonEmptyStringOrNull reads a string from spec, flattening an absent key
// and an empty string alike to null.
func specNonEmptyStringOrNull(spec map[string]any, key string) types.String {
	if text := specString(spec, key); text != "" {
		return types.StringValue(text)
	}

	return types.StringNull()
}

// setOptionalBool writes a boolean into spec under key. A null or unknown
// attribute leaves the key out; an explicit false is written.
func setOptionalBool(spec map[string]any, key string, value types.Bool) {
	if value.IsNull() || value.IsUnknown() {
		return
	}

	spec[key] = value.ValueBool()
}

// specBoolOrNull reads a boolean from spec, flattening an absent key to null.
func specBoolOrNull(spec map[string]any, key string) types.Bool {
	value, ok := spec[key].(bool)
	if !ok {
		return types.BoolNull()
	}

	return types.BoolValue(value)
}
