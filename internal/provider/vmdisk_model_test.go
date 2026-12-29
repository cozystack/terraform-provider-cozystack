package provider

import (
	"context"
	"maps"
	"reflect"
	"strings"
	"testing"

	"github.com/cozystack/cozystack/api/apps/v1alpha1/vmdisk"
	"github.com/cozystack/terraform-provider-cozystack/internal/client"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
)

// vmdiskSourceOf is a source with the given blocks, each with its attributes.
func vmdiskSourceOf(blocks map[string]map[string]attr.Value) types.Object {
	values := map[string]attr.Value{}
	for name, attributes := range blocks {
		values[name] = schemaBlock(vmdiskSchema(), attributes, "source", name)
	}

	return schemaBlock(vmdiskSchema(), values, "source")
}

func vmdiskImageSource(name string) types.Object {
	return vmdiskSourceOf(map[string]map[string]attr.Value{"image": {"name": types.StringValue(name)}})
}

func vmdiskDiskSource(name types.String) types.Object {
	return vmdiskSourceOf(map[string]map[string]attr.Value{"disk": {"name": name}})
}

func vmdiskHTTPSource() types.Object {
	return vmdiskSourceOf(map[string]map[string]attr.Value{"http": {"url": types.StringValue("https://example.com/os.img")}})
}

func vmdiskUploadSource() types.Object {
	return vmdiskSourceOf(map[string]map[string]attr.Value{"upload": nil})
}

func fullVMDiskModel() vmdiskModel {
	model := vmdiskModel{
		Name:            types.StringValue("disk"),
		Namespace:       types.StringValue("tenant-root"),
		SchedulingClass: types.StringValue("gpu-west"),
	}
	model.BindImmediately = types.BoolValue(false)
	model.Optical = types.BoolValue(true)
	model.Source = vmdiskImageSource("ubuntu")
	model.Storage = types.StringValue("20Gi")
	model.StorageClass = types.StringValue("local")

	return model
}

func fullVMDiskSpec() map[string]any {
	return map[string]any{
		"bindImmediately": false,
		"optical":         true,
		"source":          map[string]any{"image": map[string]any{"name": "ubuntu"}},
		"storage":         "20Gi",
		"storageClass":    "local",
		"schedulingClass": "gpu-west",
	}
}

func TestVMDiskExpand(t *testing.T) {
	t.Parallel()

	model := fullVMDiskModel()

	got, diags := model.expand(context.Background())
	if diags.HasError() {
		t.Fatalf("expand diagnostics: %v", diags)
	}

	if want := fullVMDiskSpec(); !reflect.DeepEqual(got.Spec, want) {
		t.Errorf("spec = %v, want %v", got.Spec, want)
	}
}

func TestVMDiskFlatten_RoundTrip(t *testing.T) {
	t.Parallel()

	var got vmdiskModel
	if diags := got.flatten(&client.Application{Name: "disk", Namespace: "tenant-root", Spec: fullVMDiskSpec()}); diags.HasError() {
		t.Fatalf("flatten diagnostics: %v", diags)
	}

	want := fullVMDiskModel()
	want.ID, want.Ready = types.StringValue("tenant-root/disk"), types.BoolValue(false)
	want.ChartVersion, want.UID = types.StringValue(""), types.StringValue("")

	if !reflect.DeepEqual(got, want) {
		t.Errorf("model = %v, want %v", got, want)
	}
}

func TestVMDiskSourceRoundTrip(t *testing.T) {
	t.Parallel()

	for name, tt := range map[string]struct {
		source types.Object
		spec   map[string]any
	}{
		"blank":  {vmdiskSourceOf(nil), map[string]any{}},
		"disk":   {vmdiskDiskSource(types.StringValue("base")), map[string]any{"disk": map[string]any{"name": "base"}}},
		"http":   {vmdiskHTTPSource(), map[string]any{"http": map[string]any{"url": "https://example.com/os.img"}}},
		"image":  {vmdiskImageSource("ubuntu"), map[string]any{"image": map[string]any{"name": "ubuntu"}}},
		"upload": {vmdiskUploadSource(), map[string]any{"upload": map[string]any{}}},
	} {
		model := fullVMDiskModel()
		model.Source = tt.source

		app, diags := model.expand(context.Background())
		if diags.HasError() {
			t.Fatalf("%s: expand diagnostics: %v", name, diags)
		}

		if got := app.Spec["source"]; !reflect.DeepEqual(got, tt.spec) {
			t.Errorf("%s: spec source = %v, want %v", name, got, tt.spec)
		}

		var read vmdiskModel
		if diags := read.flatten(app); diags.HasError() {
			t.Fatalf("%s: flatten diagnostics: %v", name, diags)
		}

		if !read.Source.Equal(tt.source) {
			t.Errorf("%s: source read back = %v, want %v", name, read.Source, tt.source)
		}
	}
}

func TestVMDiskFlattenReportsAValueOfAnotherType(t *testing.T) {
	t.Parallel()

	var model vmdiskModel
	if diags := model.flatten(&client.Application{Spec: map[string]any{"source": "ubuntu"}}); !diags.HasError() {
		t.Error("no error for a string in the place of the source")
	}
}

// TestVMDiskExpandKeysMatchConfigSpec combines the mutually exclusive sources
// to cover every one of them.
func TestVMDiskExpandKeysMatchConfigSpec(t *testing.T) {
	t.Parallel()

	model := fullVMDiskModel()
	model.Source = vmdiskSourceOf(map[string]map[string]attr.Value{
		"disk":   {"name": types.StringValue("base")},
		"http":   {"url": types.StringValue("https://example.com/os.img")},
		"image":  {"name": types.StringValue("ubuntu")},
		"upload": nil,
	})

	got, diags := model.expand(context.Background())
	if diags.HasError() {
		t.Fatalf("expand diagnostics: %v", diags)
	}

	assertManagedKeys(t, got.Spec, client.VMDiskResource())
	assertSpecCoverage(t, got.Spec, vmdisk.ConfigSpec{})
}

func TestVMDiskModelFitsBothSchemas(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	model := fullVMDiskModel()

	dataSource := vmdiskDataSourceSchema()
	dataSourceState := tfsdk.State{Schema: dataSource, Raw: tftypes.NewValue(dataSource.Type().TerraformType(ctx), nil)}

	if diags := dataSourceState.Set(ctx, &model); diags.HasError() {
		t.Fatalf("data source state.Set: %v", diags)
	}

	resource := vmdiskSchema()
	resourceState := tfsdk.State{Schema: resource, Raw: tftypes.NewValue(resource.Type().TerraformType(ctx), nil)}

	if diags := resourceState.Set(ctx, &vmdiskResourceModel{vmdiskModel: model}); diags.HasError() {
		t.Fatalf("resource state.Set: %v", diags)
	}
}

func storedVMDisk() *vmdiskResourceModel {
	prior := &vmdiskResourceModel{
		vmdiskModel:  fullVMDiskModel(),
		WaitForReady: types.BoolValue(false),
		WaitTimeout:  types.StringValue("10m"),
	}
	prior.ID = types.StringValue("tenant-root/disk")
	prior.Ready = types.BoolValue(true)
	prior.ChartVersion = types.StringValue("1.0.0")
	prior.UID = types.StringValue("uid-1")

	return prior
}

// withoutVMDiskSpecValues is the stored object's configuration after every
// computed generated spec attribute is removed from it.
func withoutVMDiskSpecValues(prior *vmdiskResourceModel) *vmdiskResourceModel {
	config := *prior
	config.ID, config.UID, config.ChartVersion = types.StringNull(), types.StringNull(), types.StringNull()
	config.Ready = types.BoolNull()
	withoutVMDiskSpec(&config)

	return &config
}

func withoutVMDiskSpec(model *vmdiskResourceModel) {
	withoutComputedValues(vmdiskSchema(), &model.vmdiskSpec)
	withTypedNullsIn(context.Background(), vmdiskSchema(), &model.vmdiskModel)
}

func TestVMDiskRemovedValuesPlanNoChange(t *testing.T) {
	t.Parallel()

	prior := storedVMDisk()

	plan, replace := planUpdateReplacing(t, "cozystack_vmdisk", vmdiskSchema(), prior, withoutVMDiskSpecValues(prior))
	if want := modelRaw(context.Background(), t, vmdiskSchema(), prior); !plan.Raw.Equal(want) {
		t.Errorf("planned %v, want the stored object %v", plan.Raw, want)
	}

	if len(replace) > 0 {
		t.Errorf("replacement planned for %v", replace)
	}
}

// TestVMDiskReplacedOnlyForAnotherKnownSource plans each source alone and
// beside another change, which makes the framework plan every computed value
// the configuration leaves out as unknown.
func TestVMDiskReplacedOnlyForAnotherKnownSource(t *testing.T) {
	t.Parallel()

	null := types.ObjectNull(vmdiskImageSource("ubuntu").AttributeTypes(context.Background()))
	unknown := types.ObjectUnknown(null.AttributeTypes(context.Background()))
	base := vmdiskDiskSource(types.StringValue("base"))
	unknownDisk := vmdiskDiskSource(types.StringUnknown())
	unknownDiskBlock := schemaBlock(vmdiskSchema(), map[string]attr.Value{
		"disk": types.ObjectUnknown(schemaBlock(vmdiskSchema(), nil, "source", "disk").AttributeTypes(context.Background())),
	}, "source")
	unknownUpload := schemaBlock(vmdiskSchema(), map[string]attr.Value{
		"upload": types.ObjectUnknown(map[string]attr.Type{}),
	}, "source")

	for name, tt := range map[string]struct {
		stored, configured types.Object
		replaces           bool
	}{
		"image left out":                     {vmdiskImageSource("ubuntu"), null, false},
		"image emptied":                      {vmdiskImageSource("ubuntu"), vmdiskSourceOf(nil), false},
		"the same image":                     {vmdiskImageSource("ubuntu"), vmdiskImageSource("ubuntu"), false},
		"another image":                      {vmdiskImageSource("ubuntu"), vmdiskImageSource("debian"), true},
		"image to http":                      {vmdiskImageSource("ubuntu"), vmdiskHTTPSource(), true},
		"image to upload":                    {vmdiskImageSource("ubuntu"), vmdiskUploadSource(), true},
		"image to an unknown disk":           {vmdiskImageSource("ubuntu"), unknownDisk, false},
		"disk left out":                      {base, null, false},
		"disk emptied":                       {base, vmdiskSourceOf(nil), false},
		"the same disk":                      {base, base, false},
		"another disk":                       {base, vmdiskDiskSource(types.StringValue("other")), true},
		"disk to a name not known yet":       {base, unknownDisk, false},
		"disk to a disk block not known yet": {base, unknownDiskBlock, false},
		"disk to a source not known yet":     {base, unknown, false},
		"the same http source":               {vmdiskHTTPSource(), vmdiskHTTPSource(), false},
		"upload left out":                    {vmdiskUploadSource(), null, false},
		"upload emptied":                     {vmdiskUploadSource(), vmdiskSourceOf(nil), false},
		"the same upload":                    {vmdiskUploadSource(), vmdiskUploadSource(), false},
		"upload to image":                    {vmdiskUploadSource(), vmdiskImageSource("ubuntu"), true},
		"blank left out":                     {vmdiskSourceOf(nil), null, false},
		"blank stays empty":                  {vmdiskSourceOf(nil), vmdiskSourceOf(nil), false},
		"blank to image":                     {vmdiskSourceOf(nil), vmdiskImageSource("ubuntu"), true},
		"blank to upload":                    {vmdiskSourceOf(nil), vmdiskUploadSource(), false},
		"blank to an unknown upload":         {vmdiskSourceOf(nil), unknownUpload, false},
		"blank to http":                      {vmdiskSourceOf(nil), vmdiskHTTPSource(), true},
		"blank to disk":                      {vmdiskSourceOf(nil), base, true},
		"missing in state, to upload":        {null, vmdiskUploadSource(), false},
		"missing in state, to image":         {null, vmdiskImageSource("ubuntu"), true},
		"http to upload":                     {vmdiskHTTPSource(), vmdiskUploadSource(), true},
		"disk to upload":                     {base, vmdiskUploadSource(), true},
		"missing in state, left out":         {null, null, false},
		"missing in state, empty":            {null, vmdiskSourceOf(nil), false},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			for _, otherChange := range []bool{false, true} {
				prior := storedVMDisk()
				prior.Source = tt.stored
				config := withoutVMDiskSpecValues(prior)
				config.Source = tt.configured

				if otherChange {
					config.Storage = types.StringValue("30Gi")
				}

				_, replace := planUpdateReplacing(t, "cozystack_vmdisk", vmdiskSchema(), prior, config)
				if (len(replace) > 0) != tt.replaces {
					t.Errorf("other change %v: replacement planned for %v, want %v", otherChange, replace, tt.replaces)
				}
			}
		})
	}
}

func TestVMDiskUpdateWritesTheLiveSpec(t *testing.T) {
	t.Parallel()

	source := func(value types.Object) func(*vmdiskResourceModel) {
		return func(config *vmdiskResourceModel) { config.Source = value }
	}

	image, empty := vmdiskImageSource("ubuntu"), vmdiskSourceOf(nil)

	for name, tt := range map[string]struct {
		live      map[string]any
		stale     *types.Object
		configure func(*vmdiskResourceModel)
		want      map[string]any
		refused   string
	}{
		"the configuration leaves the source out": {configure: func(*vmdiskResourceModel) {}},
		"the configuration empties the source":    {configure: source(vmdiskSourceOf(nil))},
		"the configuration repeats the source":    {configure: source(vmdiskImageSource("ubuntu"))},
		"an uploaded disk, the source left out":   {live: map[string]any{"upload": map[string]any{}}, configure: func(*vmdiskResourceModel) {}},
		"an uploaded disk, the source empty":      {live: map[string]any{"upload": map[string]any{}}, configure: source(vmdiskSourceOf(nil))},
		"an uploaded disk, upload configured":     {live: map[string]any{"upload": map[string]any{}}, configure: source(vmdiskUploadSource())},
		"a blank disk, the source empty":          {live: map[string]any{}, configure: source(vmdiskSourceOf(nil))},
		"an uploaded disk stored without its source": {
			live: map[string]any{}, configure: source(vmdiskUploadSource()),
			want: map[string]any{"source": map[string]any{"upload": map[string]any{}}},
		},
		"another live source, the stored one configured": {
			live: map[string]any{"disk": map[string]any{"name": "base"}}, stale: &image, configure: source(image), refused: "source.disk",
		},
		"another live source, the source left out": {
			live: map[string]any{"disk": map[string]any{"name": "base"}}, stale: &image, configure: func(*vmdiskResourceModel) {}, refused: "source.disk",
		},
		"another live source, upload over an empty stored one": {
			live: map[string]any{"image": map[string]any{"name": "ubuntu"}}, stale: &empty, configure: source(vmdiskUploadSource()), refused: "source.image",
		},
		"an uploaded disk, none stored, the source empty": {
			live: map[string]any{"upload": map[string]any{}}, stale: &empty, configure: source(empty), refused: "source.upload",
		},
		"an uploaded disk, none stored, the source left out": {
			live: map[string]any{"upload": map[string]any{}}, stale: &empty, configure: func(*vmdiskResourceModel) {}, refused: "source.upload",
		},
		"a disk not bound yet binds":          {configure: func(config *vmdiskResourceModel) { config.BindImmediately = types.BoolValue(true) }, want: map[string]any{"bindImmediately": true}},
		"an optical disk becomes a plain one": {configure: func(config *vmdiskResourceModel) { config.Optical = types.BoolValue(false) }, want: map[string]any{"optical": false}},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			ctx := context.Background()
			res := client.VMDiskResource()

			spec := fullVMDiskSpec()
			if tt.live != nil {
				spec["source"] = tt.live
			}

			api := applicationClient(res, "disk", spec)
			h := newKindServer(t, "cozystack_vmdisk", vmdiskSchema(), api,
				newAppResource[vmdiskResourceModel, *vmdiskResourceModel](res, "vmdisk", vmdiskSchema))

			prior := storedVMDisk()
			if diags := prior.flattenSpec(ctx, spec); diags.HasError() {
				t.Fatalf("flatten diagnostics: %v", diags)
			}

			if tt.stale != nil {
				prior.Source = *tt.stale
			}

			config := withoutVMDiskSpecValues(prior)
			config.Storage = types.StringValue("30Gi")
			tt.configure(config)

			priorRaw, configRaw := modelRaw(ctx, t, h.schema, prior), modelRaw(ctx, t, h.schema, config)

			planned := h.plan("plan", priorRaw, configRaw, nil)
			if len(planned.RequiresReplace) > 0 {
				t.Errorf("replacement planned for %v", planned.RequiresReplace)
			}

			applied, state := h.apply(h.writing(priorRaw), configRaw, planned)

			if tt.refused != "" {
				if len(applied.Diagnostics) != 1 || !strings.Contains(applied.Diagnostics[0].Detail, tt.refused+": ") {
					t.Errorf("diagnostics = %v, want one that names %s", applied.Diagnostics, tt.refused)
				}

				if got, err := api.Get(ctx, res, "tenant-root", "disk"); err != nil || !reflect.DeepEqual(got.Spec, spec) {
					t.Errorf("the refused update left the spec %v (%v), want %v", got.Spec, err, spec)
				}

				return
			}

			h.failOn("apply", applied.Diagnostics)

			again, err := h.plan("plan again", state, configRaw, applied.Private).PlannedState.Unmarshal(h.objectType)
			if err != nil {
				t.Fatal(err)
			}

			if !again.Equal(state) {
				t.Errorf("the plan after the update changes %v to %v", state, again)
			}

			got, err := api.Get(ctx, res, "tenant-root", "disk")
			if err != nil {
				t.Fatal(err)
			}

			want := maps.Clone(spec)
			want["storage"] = "30Gi"
			maps.Copy(want, tt.want)

			if !reflect.DeepEqual(got.Spec, want) {
				t.Errorf("spec after update = %v, want %v", got.Spec, want)
			}
		})
	}
}

// Terraform plans a create twice when a value becomes known only at apply, and
// refuses a second plan that differs from the first beyond that value.
func TestVMDiskCreatePlansTheSourceTheSameTwice(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	diskType := schemaBlock(vmdiskSchema(), nil, "source", "disk").AttributeTypes(ctx)

	for name, disk := range map[string]types.Object{"unknown": types.ObjectUnknown(diskType), "null": types.ObjectNull(diskType)} {
		config := withoutVMDiskSpecValues(storedVMDisk())
		config.Source = schemaBlock(vmdiskSchema(), map[string]attr.Value{"disk": disk}, "source")

		_, plan := plannedCreate(ctx, t, "cozystack_vmdisk", vmdiskSchema(), config)

		var planned vmdiskResourceModel
		if diags := plan.Get(ctx, &planned); diags.HasError() {
			t.Fatalf("%s disk: %v", name, diags)
		}

		if !planned.Source.Equal(config.Source) {
			t.Errorf("%s disk: planned source %v, want %v", name, planned.Source, config.Source)
		}
	}
}

// A disk block not known yet can resolve to null, which keeps the stored
// source, so the plan must leave the stored member open.
func TestVMDiskUpdateLeavesTheStoredSourceOpenBesideAnUnknownOne(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	prior := storedVMDisk()
	config := withoutVMDiskSpecValues(prior)
	config.Storage = types.StringValue("30Gi")
	config.Source = schemaBlock(vmdiskSchema(), map[string]attr.Value{
		"disk": types.ObjectUnknown(schemaBlock(vmdiskSchema(), nil, "source", "disk").AttributeTypes(ctx)),
	}, "source")

	plan, _ := planUpdateReplacing(t, "cozystack_vmdisk", vmdiskSchema(), prior, config)

	var planned vmdiskResourceModel
	if diags := plan.Get(ctx, &planned); diags.HasError() {
		t.Fatal(diags)
	}

	if image := planned.Source.Attributes()["image"]; !image.IsUnknown() {
		t.Errorf("planned source.image = %v, want unknown", image)
	}
}

func TestVMDiskStorageClassReplaces(t *testing.T) {
	t.Parallel()

	for name, tt := range map[string]struct {
		configured types.String
		replaces   bool
	}{
		"another class": {types.StringValue("replicated"), true},
		"the same":      {types.StringValue("local"), false},
		"left out":      {types.StringNull(), false},
	} {
		prior := storedVMDisk()
		config := withoutVMDiskSpecValues(prior)
		config.StorageClass = tt.configured

		if _, replace := planUpdateReplacing(t, "cozystack_vmdisk", vmdiskSchema(), prior, config); (len(replace) > 0) != tt.replaces {
			t.Errorf("%s: replacement planned for %v, want %v", name, replace, tt.replaces)
		}
	}
}

func TestVMDiskTakesAtMostOneSource(t *testing.T) {
	t.Parallel()

	image := map[string]attr.Value{"name": types.StringValue("ubuntu")}

	for name, tt := range map[string]struct {
		source  types.Object
		refused bool
	}{
		"none":             {vmdiskSourceOf(nil), false},
		"one":              {vmdiskImageSource("ubuntu"), false},
		"image and upload": {vmdiskSourceOf(map[string]map[string]attr.Value{"image": image, "upload": nil}), true},
		"image and an unknown disk block": {
			schemaBlock(vmdiskSchema(), map[string]attr.Value{
				"image": schemaBlock(vmdiskSchema(), image, "source", "image"),
				"disk":  types.ObjectUnknown(schemaBlock(vmdiskSchema(), nil, "source", "disk").AttributeTypes(context.Background())),
			}, "source"), false,
		},
	} {
		var resp validator.ObjectResponse

		vmdiskSource{}.ValidateObject(context.Background(), validator.ObjectRequest{ConfigValue: tt.source}, &resp)

		if resp.Diagnostics.HasError() != tt.refused {
			t.Errorf("%s: diagnostics %v, want refused %v", name, resp.Diagnostics, tt.refused)
		}
	}
}
