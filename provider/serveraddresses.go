package provider

import (
	"context"
	"fmt"
	"net/netip"

	"github.com/hashicorp/terraform-plugin-framework-nettypes/iptypes"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
)

// parseServerAddress reports whether the value is known and an IP address without a zone identifier.
func parseServerAddress(value attr.Value) (netip.Addr, bool) {
	address, ok := value.(iptypes.IPAddress)
	if !ok || address.IsNull() || address.IsUnknown() {
		return netip.Addr{}, false
	}

	parsed, err := netip.ParseAddr(address.ValueString())

	return parsed, err == nil && parsed.Zone() == ""
}

// serverAddresses requires at least one address, each one different.
type serverAddresses struct{}

func (serverAddresses) Description(context.Context) string {
	return "At least one IP address, without repetitions."
}

func (v serverAddresses) MarkdownDescription(ctx context.Context) string { return v.Description(ctx) }

func (serverAddresses) ValidateList(
	_ context.Context, req validator.ListRequest, resp *validator.ListResponse,
) {
	if req.ConfigValue.IsNull() || req.ConfigValue.IsUnknown() {
		return
	}

	elements := req.ConfigValue.Elements()
	if len(elements) == 0 {
		resp.Diagnostics.AddAttributeError(req.Path, "No server address", "Set at least one server address.")

		return
	}

	seen := map[netip.Addr]bool{}

	for i, element := range elements {
		if element.IsUnknown() {
			continue
		}

		address, ok := parseServerAddress(element)

		switch {
		case !ok:
			resp.Diagnostics.AddAttributeError(req.Path.AtListIndex(i), "Invalid server address",
				fmt.Sprintf("%s isn't an IPv4 or IPv6 address, without a port or zone identifier.", element))
		case seen[address]:
			resp.Diagnostics.AddAttributeError(req.Path.AtListIndex(i), "Repeated server address",
				fmt.Sprintf("%s is already in the list.", element))
		default:
			seen[address] = true
		}
	}
}

// keepServerAddresses does for the address list what keepDomainName does for a name.
type keepServerAddresses struct{}

func (keepServerAddresses) Description(context.Context) string {
	return "Keeps the state's spelling of unchanged server addresses."
}

func (m keepServerAddresses) MarkdownDescription(ctx context.Context) string {
	return m.Description(ctx)
}

func (keepServerAddresses) PlanModifyList(
	_ context.Context, req planmodifier.ListRequest, resp *planmodifier.ListResponse,
) {
	if req.StateValue.IsNull() || req.PlanValue.IsUnknown() || req.PlanValue.IsNull() {
		return
	}

	state, planned := req.StateValue.Elements(), req.PlanValue.Elements()
	if len(state) != len(planned) {
		return
	}

	for i := range state {
		old, oldOK := parseServerAddress(state[i])

		next, nextOK := parseServerAddress(planned[i])
		if !oldOK || !nextOK || old != next {
			return
		}
	}

	resp.PlanValue = req.StateValue
}
