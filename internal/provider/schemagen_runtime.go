package provider

import (
	"context"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
)

// requiredInConfig stands in for Required on an attribute that has to be
// computed because it sits below an optional and computed block. It fails a
// configured object that leaves the attribute out; the framework does not
// validate the attributes of an object that is not configured.
func requiredInConfig() requiredInConfigValidator { return requiredInConfigValidator{} }

type requiredInConfigValidator struct{}

func (requiredInConfigValidator) Description(context.Context) string {
	return "must be set when the enclosing object is configured"
}

func (v requiredInConfigValidator) MarkdownDescription(ctx context.Context) string {
	return v.Description(ctx)
}

func (v requiredInConfigValidator) check(ctx context.Context, at path.Path, value attr.Value, diags *diag.Diagnostics) {
	if value.IsNull() {
		diags.AddAttributeError(at, "Missing required attribute", v.Description(ctx))
	}
}

func (v requiredInConfigValidator) ValidateString(ctx context.Context, req validator.StringRequest, resp *validator.StringResponse) {
	v.check(ctx, req.Path, req.ConfigValue, &resp.Diagnostics)
}

func (v requiredInConfigValidator) ValidateInt64(ctx context.Context, req validator.Int64Request, resp *validator.Int64Response) {
	v.check(ctx, req.Path, req.ConfigValue, &resp.Diagnostics)
}

func (v requiredInConfigValidator) ValidateFloat64(ctx context.Context, req validator.Float64Request, resp *validator.Float64Response) {
	v.check(ctx, req.Path, req.ConfigValue, &resp.Diagnostics)
}

func (v requiredInConfigValidator) ValidateBool(ctx context.Context, req validator.BoolRequest, resp *validator.BoolResponse) {
	v.check(ctx, req.Path, req.ConfigValue, &resp.Diagnostics)
}

func (v requiredInConfigValidator) ValidateObject(ctx context.Context, req validator.ObjectRequest, resp *validator.ObjectResponse) {
	v.check(ctx, req.Path, req.ConfigValue, &resp.Diagnostics)
}

func (v requiredInConfigValidator) ValidateList(ctx context.Context, req validator.ListRequest, resp *validator.ListResponse) {
	v.check(ctx, req.Path, req.ConfigValue, &resp.Diagnostics)
}

func (v requiredInConfigValidator) ValidateMap(ctx context.Context, req validator.MapRequest, resp *validator.MapResponse) {
	v.check(ctx, req.Path, req.ConfigValue, &resp.Diagnostics)
}
