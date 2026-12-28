package provider

import (
	"strconv"
	"strings"
	"testing"

	"github.com/cozystack/terraform-provider-cozystack/internal/client"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	rschema "github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
)

// The API checks the length of a name only on create, so an object that holds
// a longer one keeps planning and updating.
func TestNameLimitAppliesToACreate(t *testing.T) {
	t.Parallel()

	kafka, kubernetes := client.KafkaResource(), client.KubernetesResource()

	t.Run("kafka", func(t *testing.T) {
		t.Parallel()
		checkNameLimit(t, 44, kafka, "cozystack_kafka", kafkaSchema(),
			newAppResource[kafkaResourceModel, *kafkaResourceModel](kafka, "kafka", kafkaSchema))
	})
	t.Run("kubernetes", func(t *testing.T) {
		t.Parallel()
		checkNameLimit(t, 32, kubernetes, "cozystack_kubernetes", kubernetesSchema(),
			newAppResource[kubernetesResourceModel, *kubernetesResourceModel](kubernetes, "kubernetes", kubernetesSchema))
	})
}

func checkNameLimit(t *testing.T, longest int, res client.Resource, typeName string, schema rschema.Schema, factory func() resource.Resource) {
	t.Helper()

	held := strings.Repeat("k", longest+1)
	api := applicationClient(res, held, map[string]any{})
	server := newKindServer(t, typeName, schema, api, factory)
	absent := tftypes.NewValue(server.objectType, nil)

	config := func(name tftypes.Value, timeout string) tftypes.Value {
		object, _ := server.objectType.(tftypes.Object)
		values := map[string]tftypes.Value{}

		for attribute, attributeType := range object.AttributeTypes {
			values[attribute] = tftypes.NewValue(attributeType, nil)
		}

		values[attrName] = name
		values[attrNamespace] = tftypes.NewValue(tftypes.String, "tenant-root")
		values["wait_timeout"] = tftypes.NewValue(tftypes.String, timeout)

		return tftypes.NewValue(server.objectType, values)
	}
	named := func(name string) tftypes.Value { return tftypes.NewValue(tftypes.String, name) }

	server.plan("create at the limit", absent, config(named(strings.Repeat("k", longest)), "10m"), nil)
	server.plan("create with an unknown name", absent, config(tftypes.NewValue(tftypes.String, tftypes.UnknownValue), "10m"), nil)

	refused := server.planUnchecked(absent, config(named(held), "10m"), nil).Diagnostics
	if len(refused) != 1 || !strings.Contains(refused[0].Detail, "at most "+strconv.Itoa(longest)+" characters") {
		t.Errorf("create over the limit: diagnostics %v, want one naming the limit", refused)
	}

	state := server.read(held)
	changed := withRawAttribute(t, config(named(held), "20m"), "scheduling_class", named("gpu-west"))
	update := server.plan("update", state, changed, nil)

	if len(update.RequiresReplace) != 0 {
		t.Errorf("update requires replacing %v", update.RequiresReplace)
	}

	_, state = server.apply(state, changed, update)
	server.apply(state, absent, server.plan("destroy", state, absent, nil))
}
