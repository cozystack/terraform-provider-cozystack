package provider

import (
	"context"
	"fmt"
	"net"

	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
)

// canonicalCIDR repeats the check of validateVPCSpec in
// pkg/registry/sdn/vpc/strategy.go of lllamnyp/cozyplane.
func canonicalCIDR() canonicalCIDRValidator { return canonicalCIDRValidator{} }

type canonicalCIDRValidator struct{}

func (canonicalCIDRValidator) Description(context.Context) string {
	return "must be a CIDR in canonical form, such as 10.0.0.0/24 or 2001:db8::/64"
}

func (v canonicalCIDRValidator) MarkdownDescription(ctx context.Context) string {
	return v.Description(ctx)
}

func (v canonicalCIDRValidator) ValidateString(ctx context.Context, req validator.StringRequest, resp *validator.StringResponse) {
	if req.ConfigValue.IsNull() || req.ConfigValue.IsUnknown() {
		return
	}

	value := req.ConfigValue.ValueString()

	_, network, err := net.ParseCIDR(value)
	if err != nil {
		resp.Diagnostics.AddAttributeError(req.Path, "Invalid CIDR", fmt.Sprintf("%q: %s.", value, v.Description(ctx)))

		return
	}

	if canonical := network.String(); canonical != value {
		resp.Diagnostics.AddAttributeError(req.Path, "Invalid CIDR", fmt.Sprintf("%q: %s; write %q.", value, v.Description(ctx), canonical))
	}
}
