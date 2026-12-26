package provider

import (
	"context"
	"reflect"
	"testing"

	"github.com/cozystack/cozystack/api/apps/v1alpha1/opensearch"
	"github.com/cozystack/terraform-provider-cozystack/internal/client"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

func fullOpensearchSpec() map[string]any {
	return map[string]any{
		"dashboards": map[string]any{
			"enabled": true, "replicas": int64(2), "resources": map[string]any{"cpu": "250m", "memory": "1Gi"}, "resourcesPreset": "s1.small",
		},
		"external":             true,
		"nodeRoles":            map[string]any{"data": true, "ingest": false, "master": true, "ml": true},
		"replicas":             int64(5),
		"resources":            map[string]any{"cpu": "1", "memory": "4Gi"},
		"resourcesPreset":      "t1.medium",
		"schedulingClass":      "gpu-west",
		"size":                 "20Gi",
		"storageClass":         "replicated",
		"tls":                  map[string]any{"issuer": "operator"},
		"topologySpreadPolicy": "hard",
		"users": map[string]any{
			"app": map[string]any{"password": "example-password", "roles": []any{"all_access"}}, "report": map[string]any{},
		},
		"version": "v3",
	}
}

func fullOpensearchModel() opensearchModel {
	var model opensearchModel

	diags := model.flatten(&client.Application{Name: "search", Namespace: "tenant-root", Spec: fullOpensearchSpec()})
	if diags.HasError() {
		panic(diags)
	}

	return model
}

func TestOpensearchFlatten(t *testing.T) {
	t.Parallel()

	model := fullOpensearchModel()

	if model.Replicas.ValueInt64() != 5 || model.Version.ValueString() != "v3" || model.TopologySpreadPolicy.ValueString() != "hard" ||
		len(model.Users.Elements()) != 2 {
		t.Errorf("model = %v", model)
	}
}

func TestOpensearchExpandKeysMatchConfigSpec(t *testing.T) {
	t.Parallel()

	model := fullOpensearchModel()
	spec := expandSpec(t, &model)

	if want := fullOpensearchSpec(); !reflect.DeepEqual(spec, want) {
		t.Errorf("spec = %#v, want %#v", spec, want)
	}

	assertManagedKeys(t, spec, client.OpenSearchResource())
	assertSpecCoverage(t, spec, opensearch.ConfigSpec{})
	assertSpecCoverage(t, nestedSpec(t, spec, "users", "app"), opensearch.User{})
}

func storedOpensearch() *opensearchResourceModel {
	prior := &opensearchResourceModel{
		opensearchModel: fullOpensearchModel(),
		WaitForReady:    types.BoolValue(false),
		WaitTimeout:     types.StringValue("10m"),
	}
	prior.Ready = types.BoolValue(true)
	prior.ChartVersion = types.StringValue("1.0.0")
	prior.UID = types.StringValue("uid-1")

	return prior
}

// withoutOpensearchSpecValues is the stored object's configuration after every
// attribute whose stored value the provider keeps is removed from it.
func withoutOpensearchSpecValues(prior *opensearchResourceModel) *opensearchResourceModel {
	config := *prior
	config.ID, config.UID, config.ChartVersion = types.StringNull(), types.StringNull(), types.StringNull()
	config.Ready = types.BoolNull()
	withoutComputedValues(opensearchSchema(), &config.opensearchSpec)
	config.External, config.Users = prior.External, prior.Users
	withTypedNullsIn(context.Background(), opensearchSchema(), &config.opensearchModel)

	return &config
}

func TestOpensearchRemovedValuesPlanNoChange(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	prior := storedOpensearch()

	var planned opensearchResourceModel
	if diags := planUpdate(t, "cozystack_opensearch", opensearchSchema(), prior, withoutOpensearchSpecValues(prior)).Get(ctx, &planned); diags.HasError() {
		t.Fatalf("plan.Get: %v", diags)
	}

	if !reflect.DeepEqual(&planned, prior) {
		t.Errorf("planned = %v, want %v", planned, prior)
	}
}

func TestOpensearchStorageClassReplaces(t *testing.T) {
	t.Parallel()

	for name, tt := range map[string]struct {
		class    types.String
		replaces bool
	}{
		"another class":  {types.StringValue("local"), true},
		"the same class": {types.StringValue("replicated"), false},
		"left out":       {types.StringNull(), false},
	} {
		prior := storedOpensearch()
		config := withoutOpensearchSpecValues(prior)
		config.StorageClass = tt.class

		if _, replaced := planUpdateReplacing(t, "cozystack_opensearch", opensearchSchema(), prior, config); (len(replaced) > 0) != tt.replaces {
			t.Errorf("%s: replaced by %v, want a replacement = %v", name, replaced, tt.replaces)
		}
	}
}
