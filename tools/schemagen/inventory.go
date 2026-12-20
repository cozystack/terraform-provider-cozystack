package main

import (
	"fmt"
	"io"
	"maps"
	"path/filepath"
	"slices"
	"strings"
)

// providerTypes maps each Kind the provider models today to its Terraform type
// suffix. A Kind missing here is not modelled. The suffixes are an override:
// they predate any naming rule a generator could apply (vpc, vmdisk,
// tcpbalancer) and renaming a type breaks every configuration.
func providerTypes() map[string]string {
	return map[string]string{
		"Bucket": "bucket", "ClickHouse": "clickhouse", "FoundationDB": "foundationdb", "Harbor": "harbor",
		"Kafka": "kafka", "Kubernetes": "kubernetes", "KubernetesNodes": "kubernetes_nodes", "MariaDB": "mariadb",
		"MongoDB": "mongodb", "NATS": "nats", "OpenBAO": "openbao", "OpenSearch": "opensearch",
		"Postgres": "postgres", "Qdrant": "qdrant", "RabbitMQ": "rabbitmq", "Redis": "redis",
		"TCPBalancer": "tcpbalancer", "Tenant": "tenant", "VirtualPrivateCloud": "vpc", "VMDisk": "vmdisk",
		"VMInstance": "vminstance", "VPN": "vpn",
	}
}

// typeSuffix returns the Terraform type suffix for a definition: the provider's
// existing name, or the definition name in snake case for a new Kind.
func typeSuffix(def *appDefinition) string {
	if suffix, ok := providerTypes()[def.Spec.Application.Kind]; ok {
		return suffix
	}

	return strings.ReplaceAll(def.Metadata.Name, "-", "_")
}

// stats counts the schema constructs of one definition.
type stats struct {
	nodes, leaves, defaults, enums, patterns, bounds, lengths, items int
	immutable, crossField, freeForm, quantities                      int
	listsOfObjects, listsOfScalars, mapsOfObjects, mapsOfScalars     int
	required, atomic, cozyOptions, noEnableSwitch                    int
	composition, unknownKeywords                                     int
}

func (s *stats) visit(n *node) {
	s.nodes++
	s.count(n)

	for _, key := range n.sortedKeys() {
		s.visit(n.Properties[key])
	}

	if n.Items != nil {
		s.visit(n.Items)
	}

	if n.AdditionalProperties != nil {
		s.visit(n.AdditionalProperties)
	}
}

func (s *stats) count(n *node) {
	add := func(cond bool, counter *int) {
		if cond {
			*counter++
		}
	}

	add(len(n.Properties) == 0, &s.leaves)
	add(n.hasDefault(), &s.defaults)
	add(len(n.Enum) > 0, &s.enums)
	add(n.Pattern != "", &s.patterns)
	add(n.Minimum != nil || n.Maximum != nil, &s.bounds)
	add(n.MinLength != nil || n.MaxLength != nil, &s.lengths)
	add(n.MinItems != nil || n.MaxItems != nil, &s.items)
	add(n.immutable(), &s.immutable)
	add(len(n.crossFieldRules()) > 0, &s.crossField)
	add(n.PreserveUnknown, &s.freeForm)
	add(n.isQuantity(), &s.quantities)
	add(n.Type == "array" && n.Items != nil && len(n.Items.Properties) > 0, &s.listsOfObjects)
	add(n.Type == "array" && (n.Items == nil || len(n.Items.Properties) == 0), &s.listsOfScalars)
	add(n.AdditionalProperties != nil && len(n.AdditionalProperties.Properties) > 0, &s.mapsOfObjects)
	add(n.AdditionalProperties != nil && len(n.AdditionalProperties.Properties) == 0, &s.mapsOfScalars)
	add(len(n.Required) > 0, &s.required)
	add(n.MapType != "", &s.atomic)
	add(len(n.CozyOptions) > 0, &s.cozyOptions)
	add(n.CozyNoEnableSwitch, &s.noEnableSwitch)
	add(len(n.OneOf)+len(n.AllOf) > 0 || n.Ref != "" || (len(n.AnyOf) > 0 && !n.isQuantity()), &s.composition)
	add(len(n.unknown) > 0, &s.unknownKeywords)
}

// reservedNames are the attributes every generated resource carries besides
// the spec; a spec key mapping onto one of them needs a rename override.
func reservedNames() []string {
	return []string{
		"id", "name", "namespace", "ready", "uid", "chart_version", "wait_for_ready", "wait_timeout",
		"count", "for_each", "depends_on", "lifecycle", "provider", "connection", "provisioner",
	}
}

// findings lists what a generator cannot map mechanically, as dotted spec
// paths with the reason.
func findings(def *appDefinition) []string {
	var out []string

	attrs := buildAttributes(def.schema, buildCtx{})
	walkAttrs(attrs, func(field *attr) {
		for _, note := range field.Notes {
			out = append(out, "`"+field.SpecPath+"`: "+note)
		}
	})

	for _, field := range attrs {
		if slices.Contains(reservedNames(), field.Name) {
			out = append(out, "`"+field.SpecPath+"`: attribute name collides with a provider attribute")
		}
	}

	walkNodes(def.schema, "", func(path string, n *node) {
		for _, kw := range n.unknown {
			out = append(out, "`"+path+"`: unknown keyword "+kw)
		}

		if n.MapType == "atomic" {
			out = append(out, "`"+path+"`: x-kubernetes-map-type atomic, sub-objects are alternatives only by description")
		}
	})

	if def.schema.CozyName != nil {
		out = append(out, "`metadata.name`: x-cozystack-name constrains the object name ("+
			strings.Join(stringValidators(def.schema.CozyName), ", ")+")")
	}

	return out
}

func walkAttrs(attrs []*attr, visit func(*attr)) {
	for _, field := range attrs {
		visit(field)
		walkAttrs(field.Children, visit)
	}
}

func walkNodes(n *node, path string, visit func(string, *node)) {
	visit(path, n)

	for _, key := range n.sortedKeys() {
		walkNodes(n.Properties[key], strings.TrimPrefix(path+"."+key, "."), visit)
	}

	if n.Items != nil {
		walkNodes(n.Items, path+"[]", visit)
	}

	if n.AdditionalProperties != nil {
		walkNodes(n.AdditionalProperties, path+"{}", visit)
	}
}

// writeInventory prints the inventory of every definition as Markdown.
func writeInventory(w io.Writer, defs []*appDefinition) {
	fmt.Fprintln(w, "| Definition | Kind | Provider type | Nodes | Leaves | Defaults | Enum | Pattern | Min/Max | Length | Items "+
		"| Immutable | Cross-field CEL | Free-form | Quantity | List obj | List scalar | Map obj | Map scalar | Required | Atomic | Composition |")
	fmt.Fprintln(w, "| --- | --- | --- | --- | --- | --- | --- | --- | --- | --- | --- | --- | --- | --- | --- | --- | --- | --- | --- | --- | --- | --- |")

	totals := &stats{}
	notes := map[string][]string{}

	for _, def := range defs {
		counts := &stats{}
		counts.visit(def.schema)

		kind := def.Spec.Application.Kind
		provider := "—"

		if suffix, ok := providerTypes()[kind]; ok {
			provider = "`cozystack_" + suffix + "`"
		}

		fmt.Fprintf(w, "| %s | %s | %s | %d | %d | %d | %d | %d | %d | %d | %d | %d | %d | %d | %d | %d | %d | %d | %d | %d | %d | %d |\n",
			filepath.Base(def.path), kind, provider, counts.nodes, counts.leaves, counts.defaults, counts.enums, counts.patterns, counts.bounds, counts.lengths,
			counts.items, counts.immutable, counts.crossField, counts.freeForm, counts.quantities, counts.listsOfObjects, counts.listsOfScalars,
			counts.mapsOfObjects, counts.mapsOfScalars, counts.required, counts.atomic, counts.composition)

		totals.add(counts)

		notes[filepath.Base(def.path)] = findings(def)
	}

	fmt.Fprintf(w, "| **total** | | | %d | %d | %d | %d | %d | %d | %d | %d | %d | %d | %d | %d | %d | %d | %d | %d | %d | %d | %d |\n\n",
		totals.nodes, totals.leaves, totals.defaults, totals.enums, totals.patterns, totals.bounds, totals.lengths,
		totals.items, totals.immutable, totals.crossField, totals.freeForm, totals.quantities, totals.listsOfObjects,
		totals.listsOfScalars, totals.mapsOfObjects, totals.mapsOfScalars, totals.required, totals.atomic, totals.composition)

	fmt.Fprintln(w, "## Constructs without a mechanical mapping")
	fmt.Fprintln(w)

	for _, name := range slices.Sorted(maps.Keys(notes)) {
		if len(notes[name]) == 0 {
			continue
		}

		fmt.Fprintf(w, "### %s\n\n", name)

		for _, note := range notes[name] {
			fmt.Fprintf(w, "- %s\n", note)
		}

		fmt.Fprintln(w)
	}
}

func (s *stats) add(other *stats) {
	for _, pair := range [][2]*int{
		{&s.nodes, &other.nodes},
		{&s.leaves, &other.leaves},
		{&s.defaults, &other.defaults},
		{&s.enums, &other.enums},
		{&s.patterns, &other.patterns},
		{&s.bounds, &other.bounds},
		{&s.lengths, &other.lengths},
		{&s.items, &other.items},
		{&s.immutable, &other.immutable},
		{&s.crossField, &other.crossField},
		{&s.freeForm, &other.freeForm},
		{&s.quantities, &other.quantities},
		{&s.listsOfObjects, &other.listsOfObjects},
		{&s.listsOfScalars, &other.listsOfScalars},
		{&s.mapsOfObjects, &other.mapsOfObjects},
		{&s.mapsOfScalars, &other.mapsOfScalars},
		{&s.required, &other.required},
		{&s.atomic, &other.atomic},
		{&s.composition, &other.composition},
	} {
		*pair[0] += *pair[1]
	}
}
