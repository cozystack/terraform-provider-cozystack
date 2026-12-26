package provider

import (
	"context"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/cozystack/terraform-provider-cozystack/internal/client"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

type expandableModel interface {
	readModel
	expand(ctx context.Context) (*client.Application, diag.Diagnostics)
}

// schedulingClassKinds lists every modelled Kind whose API carries an
// application-level schedulingClass, keyed by the Terraform type-name suffix.
var schedulingClassKinds = map[string]func() expandableModel{
	"bucket":       func() expandableModel { m := fullBucketModel(); return &m },
	"clickhouse":   func() expandableModel { m := fullClickhouseModel(); return &m },
	"external_dns": func() expandableModel { m := fullExternalDNSModel(); return &m },
	"foundationdb": func() expandableModel { m := fullFoundationDBModel(); return &m },
	"harbor":       func() expandableModel { m := fullHarborModel(); return &m },
	"kafka":        func() expandableModel { m := fullKafkaModel(); return &m },
	"kubernetes":   func() expandableModel { m := fullKubernetesModel(); return &m },
	"mariadb":      func() expandableModel { m := fullMariadbModel(); return &m },
	"mongodb":      func() expandableModel { m := fullMongodbModel(); return &m },
	"nats":         func() expandableModel { m := fullNatsModel(); return &m },
	"openbao":      func() expandableModel { m := fullOpenbaoModel(); return &m },
	"opensearch":   func() expandableModel { m := fullOpensearchModel(); return &m },
	"postgres":     func() expandableModel { m := fullPostgresqlModel(); return &m },
	"qdrant":       func() expandableModel { m := fullQdrantModel(); return &m },
	"rabbitmq":     func() expandableModel { m := fullRabbitmqModel(); return &m },
	"redis":        func() expandableModel { m := fullRedisModel(); return &m },
	"tcpbalancer":  func() expandableModel { m := fullTCPBalancerModel(); return &m },
	"valkey":       func() expandableModel { m := fullValkeyModel(); return &m },
	"vmdisk":       func() expandableModel { m := fullVMDiskModel(); return &m },
	"vminstance":   func() expandableModel { m := fullVMInstanceModel(); return &m },
	"vpn":          func() expandableModel { m := fullVPNModel(); return &m },
}

// schedulingClassField reaches the model's SchedulingClass field by name, so
// one table serves every Kind's model type.
func schedulingClassField(t *testing.T, model expandableModel) reflect.Value {
	t.Helper()

	field, ok := reflect.TypeOf(model).Elem().FieldByName("SchedulingClass")
	if !ok {
		t.Fatalf("%T has no SchedulingClass field", model)
	}

	if tag := field.Tag.Get("tfsdk"); tag != attrSchedulingClass {
		t.Fatalf("%T.SchedulingClass is tagged %q, want %q", model, tag, attrSchedulingClass)
	}

	return reflect.ValueOf(model).Elem().FieldByIndex(field.Index)
}

func TestSchedulingClass_ExpandAndFlatten(t *testing.T) {
	t.Parallel()

	for kind, newModel := range schedulingClassKinds {
		t.Run(kind, func(t *testing.T) {
			t.Parallel()

			model := newModel()
			schedulingClassField(t, model).Set(reflect.ValueOf(types.StringValue("gpu-west")))

			app, diags := model.expand(context.Background())
			if diags.HasError() {
				t.Fatalf("expand diagnostics: %v", diags)
			}

			if got := app.Spec[specSchedulingClass]; got != "gpu-west" {
				t.Errorf("schedulingClass = %v, want gpu-west", got)
			}

			read := newModel()
			if diags := read.flatten(app); diags.HasError() {
				t.Fatalf("flatten diagnostics: %v", diags)
			}

			if got := schedulingClassField(t, read).Interface(); !got.(types.String).Equal(types.StringValue("gpu-west")) {
				t.Errorf("scheduling_class = %v after flatten, want gpu-west", got)
			}
		})
	}
}

// An unset attribute leaves the key out of the spec, and the empty string the
// server defaults it to reads back as null, so an unset attribute does not
// drift.
func TestSchedulingClass_UnsetLeavesTheKeyOut(t *testing.T) {
	t.Parallel()

	for kind, newModel := range schedulingClassKinds {
		t.Run(kind, func(t *testing.T) {
			t.Parallel()

			model := newModel()
			schedulingClassField(t, model).Set(reflect.ValueOf(types.StringNull()))

			app, diags := model.expand(context.Background())
			if diags.HasError() {
				t.Fatalf("expand diagnostics: %v", diags)
			}

			if got, ok := app.Spec[specSchedulingClass]; ok {
				t.Errorf("schedulingClass = %v for an unset attribute, want the key left out", got)
			}

			app.Spec[specSchedulingClass] = ""

			read := newModel()
			if diags := read.flatten(app); diags.HasError() {
				t.Fatalf("flatten diagnostics: %v", diags)
			}

			if got := schedulingClassField(t, read).Interface(); !got.(types.String).IsNull() {
				t.Errorf("scheduling_class = %v for the server's empty default, want null", got)
			}
		})
	}
}

// Every Kind in the table exposes the attribute on its resource and its data
// source; the other Kinds with a scheduling_class are the tenant and the modules.
func TestSchedulingClass_SchemaCoverage(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	p := New("test")()

	resources := map[string]bool{}

	for _, factory := range p.Resources(ctx) {
		res := factory()

		var meta resource.MetadataResponse
		res.Metadata(ctx, resource.MetadataRequest{ProviderTypeName: "cozystack"}, &meta)

		var schemaResp resource.SchemaResponse
		res.Schema(ctx, resource.SchemaRequest{}, &schemaResp)

		if _, ok := schemaResp.Schema.Attributes[attrSchedulingClass]; ok {
			resources[strings.TrimPrefix(meta.TypeName, "cozystack_")] = true
		}
	}

	dataSources := map[string]bool{}

	for _, factory := range p.DataSources(ctx) {
		ds := factory()

		var meta datasource.MetadataResponse
		ds.Metadata(ctx, datasource.MetadataRequest{ProviderTypeName: "cozystack"}, &meta)

		var schemaResp datasource.SchemaResponse
		ds.Schema(ctx, datasource.SchemaRequest{}, &schemaResp)

		if _, ok := schemaResp.Schema.Attributes[attrSchedulingClass]; ok {
			dataSources[strings.TrimPrefix(meta.TypeName, "cozystack_")] = true
		}
	}

	// The tenant's own scheduling_class predates the per-application one.
	want := map[string]bool{"tenant": true}
	for kind := range schedulingClassKinds {
		want[kind] = true
	}

	for kind, module := range moduleKinds() {
		if module.keys[attrSchedulingClass] != "" && !slices.Contains(dataSourceOnlyTypeNames, kind) {
			want[kind] = true
		}
	}

	if !reflect.DeepEqual(resources, want) {
		t.Errorf("resources with scheduling_class = %v, want %v", resources, want)
	}

	for kind, module := range moduleKinds() {
		if module.keys[attrSchedulingClass] != "" {
			want[kind] = true
		}
	}

	if !reflect.DeepEqual(dataSources, want) {
		t.Errorf("data sources with scheduling_class = %v, want %v", dataSources, want)
	}
}

// The API caps the field at 63 characters, and an empty value would read back
// as null.
func TestSchedulingClassAttribute_Validation(t *testing.T) {
	t.Parallel()

	attribute := appSchedulingClassAttribute()

	if attribute.Computed || attribute.Default != nil || len(attribute.PlanModifiers) != 0 {
		t.Errorf("scheduling_class must be plain optional: computed=%v default=%v modifiers=%d",
			attribute.Computed, attribute.Default, len(attribute.PlanModifiers))
	}

	for value, wantError := range map[string]bool{
		"":                      true,
		"gpu-west":              false,
		strings.Repeat("a", 63): false,
		strings.Repeat("a", 64): true,
	} {
		failed := false

		for _, check := range attribute.Validators {
			response := &validator.StringResponse{}
			check.ValidateString(context.Background(), validator.StringRequest{
				Path:        path.Root(attrSchedulingClass),
				ConfigValue: types.StringValue(value),
			}, response)

			if response.Diagnostics.HasError() {
				failed = true
			}
		}

		if failed != wantError {
			t.Errorf("scheduling_class %q rejected = %v, want %v", value, failed, wantError)
		}
	}
}
