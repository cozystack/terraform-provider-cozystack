package provider

import (
	"context"
	"iter"
	"slices"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

const attrUsers = "users"

// checkRoles compares the names in the roles of the planned entries of a map
// attribute with the planned users. A name that the plan drops from users is
// an error, any other missing one that is not built in a warning.
func checkRoles(ctx context.Context, state tfsdk.State, attribute string, entries, users types.Map, builtIn ...string) diag.Diagnostics {
	var diags diag.Diagnostics

	if users.IsNull() || users.IsUnknown() {
		return diags
	}

	stored := types.MapNull(users.ElementType(ctx))
	if !state.Raw.IsNull() {
		diags.Append(state.GetAttribute(ctx, path.Root(attrUsers), &stored)...)
	}

	after, before := users.Elements(), stored.Elements()

	var removed, missing []string

	for key, name := range roleMembers(entries) {
		_, planned := after[name]
		_, existed := before[name]

		switch entry := name + " (" + key + ")"; {
		case planned || slices.Contains(builtIn, name):
		case existed:
			removed = append(removed, entry)
		default:
			missing = append(missing, entry)
		}
	}

	slices.Sort(removed)
	slices.Sort(missing)

	if len(removed) > 0 {
		diags.AddAttributeError(path.Root(attribute), "A removed user keeps a role",
			"The plan removes users whom the roles of "+attribute+" still name: "+strings.Join(slices.Compact(removed), ", ")+". "+
				"Remove the names from the roles too. When the configuration leaves "+attribute+" out, the stored roles stay, "+
				"so set "+attribute+" without these names, or keep the users.")
	}

	if len(missing) > 0 {
		diags.AddAttributeWarning(path.Root(attribute), "A role names a user that users lacks",
			"The roles of "+attribute+" name users without an entry in users: "+strings.Join(slices.Compact(missing), ", ")+". "+
				"Add the users or remove the names.")
	}

	return diags
}

// roleMembers yields the key of an entry and each known name in its roles.
func roleMembers(entries types.Map) iter.Seq2[string, string] {
	return func(yield func(string, string) bool) {
		for key, element := range entries.Elements() {
			entry, _ := element.(types.Object)
			roles, _ := entry.Attributes()["roles"].(types.Object)

			for _, role := range roles.Attributes() {
				list, _ := role.(types.List)

				for _, member := range list.Elements() {
					name, _ := member.(types.String)
					if name.ValueString() != "" && !yield(key, name.ValueString()) {
						return
					}
				}
			}
		}
	}
}
