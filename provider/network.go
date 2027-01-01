package provider

import (
	"context"
	"fmt"
	"net/netip"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/attr/xattr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/types/basetypes"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
)

// parseNetwork returns the network as the service writes it: the host bits are zero, and an address
// without a prefix length is a single host. cidrtypes requires the prefix length and keeps the host
// bits, so it can't be used here.
func parseNetwork(text string) (netip.Prefix, bool) {
	if !strings.Contains(text, "/") {
		address, err := netip.ParseAddr(text)
		if err != nil || address.Zone() != "" {
			return netip.Prefix{}, false
		}

		return netip.PrefixFrom(address, address.BitLen()), true
	}

	network, err := netip.ParsePrefix(text)

	return network.Masked(), err == nil
}

func sameNetwork(a, b string) bool {
	first, firstOK := parseNetwork(a)
	second, secondOK := parseNetwork(b)

	return firstOK && secondOK && first == second
}

func invalidNetwork(text string) string {
	return fmt.Sprintf("%q isn't accepted. Use an IPv4 or IPv6 address, without a zone identifier, "+
		"optionally followed by a prefix length, such as 10.0.0.0/8 or 2001:db8::/32.", text)
}

// networkType is a string whose values are equal when they name the same IP network.
type networkType struct {
	basetypes.StringType
}

func (t networkType) String() string { return "networkType" }

func (t networkType) Equal(o attr.Type) bool {
	_, ok := o.(networkType)

	return ok
}

func (t networkType) ValueType(context.Context) attr.Value { return networkValue{} }

func (t networkType) ValueFromString(
	_ context.Context, value basetypes.StringValue,
) (basetypes.StringValuable, diag.Diagnostics) {
	return networkValue{value}, nil
}

func (t networkType) ValueFromTerraform(ctx context.Context, value tftypes.Value) (attr.Value, error) {
	base, err := t.StringType.ValueFromTerraform(ctx, value)
	if err != nil {
		return nil, err
	}

	text, ok := base.(basetypes.StringValue)
	if !ok {
		return nil, fmt.Errorf("unexpected value type %T", base)
	}

	return networkValue{text}, nil
}

type networkValue struct {
	basetypes.StringValue
}

func (v networkValue) Type(context.Context) attr.Type { return networkType{} }

func (v networkValue) Equal(o attr.Value) bool {
	other, ok := o.(networkValue)

	return ok && v.StringValue.Equal(other.StringValue)
}

func (v networkValue) StringSemanticEquals(
	_ context.Context, other basetypes.StringValuable,
) (bool, diag.Diagnostics) {
	network, ok := other.(networkValue)

	return ok && sameNetwork(v.ValueString(), network.ValueString()), nil
}

func (v networkValue) ValidateAttribute(
	_ context.Context, req xattr.ValidateAttributeRequest, resp *xattr.ValidateAttributeResponse,
) {
	if v.IsNull() || v.IsUnknown() {
		return
	}

	if _, ok := parseNetwork(v.ValueString()); !ok {
		resp.Diagnostics.AddAttributeError(req.Path, "Invalid network", invalidNetwork(v.ValueString()))
	}
}

// keepNetwork does for a network what keepDomainName does for a name.
type keepNetwork struct{}

func (keepNetwork) Description(context.Context) string {
	return "Keeps the state's spelling of an unchanged network."
}

func (m keepNetwork) MarkdownDescription(ctx context.Context) string { return m.Description(ctx) }

func (keepNetwork) PlanModifyString(
	_ context.Context, req planmodifier.StringRequest, resp *planmodifier.StringResponse,
) {
	if req.StateValue.IsNull() || req.PlanValue.IsUnknown() || req.PlanValue.IsNull() {
		return
	}

	if sameNetwork(req.StateValue.ValueString(), req.PlanValue.ValueString()) {
		resp.PlanValue = req.StateValue
	}
}
