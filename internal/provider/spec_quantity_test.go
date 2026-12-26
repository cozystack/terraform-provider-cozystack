package provider

import (
	"testing"

	"github.com/cozystack/terraform-provider-cozystack/internal/client"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

func TestQuantityString(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name   string
		value  any
		want   string
		wantOK bool
	}{
		{name: "string", value: "500m", want: "500m", wantOK: true},
		{name: "int64", value: int64(4), want: "4", wantOK: true},
		{name: "float64 whole", value: float64(4), want: "4", wantOK: true},
		{name: "float64 fractional", value: 0.5, want: "0.5", wantOK: true},
		{name: "float64 beyond int64", value: 1e21, want: "1000000000000000000000", wantOK: true},
		{name: "float64 a million", value: float64(1000000), want: "1000000", wantOK: true},
		{name: "absent", value: nil, want: "", wantOK: false},
		{name: "wrong type", value: true, want: "", wantOK: false},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			got, ok := quantityString(tt.value)
			if got != tt.want || ok != tt.wantOK {
				t.Errorf("quantityString(%#v) = (%q, %v), want (%q, %v)", tt.value, got, ok, tt.want, tt.wantOK)
			}
		})
	}
}

func objectString(t *testing.T, object types.Object, diags diag.Diagnostics, key string) string {
	t.Helper()

	if diags.HasError() {
		t.Fatalf("flatten diagnostics: %v", diags)
	}

	value, ok := object.Attributes()[key].(types.String)
	if !ok {
		t.Fatalf("attribute %q = %#v, want a string", key, object.Attributes()[key])
	}

	return value.ValueString()
}

// An object written outside Terraform can hold its quantities as JSON numbers;
// reading them back empty would make the next apply rewrite them.
func TestFlatten_ReadsIntegerQuantities(t *testing.T) {
	t.Parallel()

	const want = "10737418240"

	number := int64(10737418240)
	app := &client.Application{Spec: map[string]any{
		"size": number, "logStorageSize": number, "diskSize": number, "storage": number,
	}}

	flattened := func(flatten func(*client.Application) diag.Diagnostics, value *types.String) func(t *testing.T) string {
		return func(t *testing.T) string {
			t.Helper()

			if diags := flatten(app); diags.HasError() {
				t.Fatalf("flatten diagnostics: %v", diags)
			}

			return value.ValueString()
		}
	}

	var (
		clickhouse, clickhouseLogs clickhouseModel
		mariadb                    mariadbModel
		mongodb                    mongodbModel
		openbao                    openbaoModel
		opensearch                 opensearchModel
		postgresql                 postgresqlModel
		qdrant                     qdrantModel
		rabbitmq                   rabbitmqModel
		redis                      redisModel
		foundationdb               foundationdbModel
		vmdisk                     vmdiskModel
		kubernetesNodes            kubernetesNodesModel
		kafka                      kafkaModel
	)

	readers := map[string]func(t *testing.T) string{
		"clickhouse size":             flattened(clickhouse.flatten, &clickhouse.Size),
		"clickhouse log storage size": flattened(clickhouseLogs.flatten, &clickhouseLogs.LogStorageSize),
		"mariadb size":                flattened(mariadb.flatten, &mariadb.Size),
		"mongodb size":                flattened(mongodb.flatten, &mongodb.Size),
		"openbao size":                flattened(openbao.flatten, &openbao.Size),
		"opensearch size":             flattened(opensearch.flatten, &opensearch.Size),
		"postgresql size":             flattened(postgresql.flatten, &postgresql.Size),
		"qdrant size":                 flattened(qdrant.flatten, &qdrant.Size),
		"rabbitmq size":               flattened(rabbitmq.flatten, &rabbitmq.Size),
		"redis size":                  flattened(redis.flatten, &redis.Size),
		"foundationdb storage size": func(t *testing.T) string {
			t.Helper()

			flattenSpec(t, &foundationdb, map[string]any{"storage": map[string]any{"size": number}})

			return objectString(t, foundationdb.Storage, nil, "size")
		},
		"vmdisk storage":             flattened(vmdisk.flatten, &vmdisk.Storage),
		"kubernetes nodes disk size": flattened(kubernetesNodes.flatten, &kubernetesNodes.DiskSize),
		"kafka broker size": func(t *testing.T) string {
			t.Helper()

			flattenSpec(t, &kafka, map[string]any{"kafka": map[string]any{"size": number}})

			return objectString(t, kafka.Kafka, nil, "size")
		},
	}

	for name, read := range readers {
		if got := read(t); got != want {
			t.Errorf("%s = %q, want %q", name, got, want)
		}
	}
}

func TestFlattenResources_ReadsNumbers(t *testing.T) {
	t.Parallel()

	resources, diags := flattenResources(map[string]any{attrCPU: int64(4), attrMemory: float64(1073741824)})

	if got := objectString(t, resources, diags, attrCPU); got != "4" {
		t.Errorf("cpu = %q, want 4", got)
	}

	if got := objectString(t, resources, diags, attrMemory); got != "1073741824" {
		t.Errorf("memory = %q, want 1073741824", got)
	}
}

func TestVMInstanceFlattenReadsResourceNumbers(t *testing.T) {
	t.Parallel()

	var model vminstanceModel

	diags := model.flatten(&client.Application{Name: "vm", Namespace: "tenant-root", Spec: map[string]any{
		attrResources: map[string]any{attrCPU: int64(4), attrMemory: int64(1073741824), "sockets": int64(2)},
	}})

	want := map[string]string{attrCPU: "4", attrMemory: "1073741824", "sockets": "2"}
	for key, value := range want {
		if got := objectString(t, model.Resources, diags, key); got != value {
			t.Errorf("%s = %q, want %q", key, got, value)
		}
	}
}

func TestFlattenQuotas_FormatsNumbersWithoutExponent(t *testing.T) {
	t.Parallel()

	quotas, diags := flattenQuotas(map[string]any{"memory": float64(1e9), attrCPU: int64(4)})
	if diags.HasError() {
		t.Fatalf("flattenQuotas diagnostics: %v", diags)
	}

	want := map[string]attr.Value{"memory": types.StringValue("1000000000"), attrCPU: types.StringValue("4")}
	if got := quotas.Elements(); len(got) != len(want) || !got["memory"].Equal(want["memory"]) || !got[attrCPU].Equal(want[attrCPU]) {
		t.Errorf("quotas = %v, want %v", got, want)
	}
}
