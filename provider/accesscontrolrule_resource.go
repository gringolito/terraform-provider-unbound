package provider

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/gringolito/terraform-provider-unbound/client"
)

var (
	_ resource.ResourceWithConfigure   = (*accessControlRuleResource)(nil)
	_ resource.ResourceWithImportState = (*accessControlRuleResource)(nil)
)

// accessControlActions is the AccessControlAction enum of the API specification.
var accessControlActions = []string{
	"deny", "refuse", "deny_non_local", "refuse_non_local", "allow", "allow_setrd", "allow_snoop", "allow_cookie",
}

type accessControlRuleResource struct {
	client *client.Client
}

type accessControlRuleModel struct {
	Network networkValue `tfsdk:"network"`
	Action  types.String `tfsdk:"action"`
}

func newAccessControlRuleResource() resource.Resource { return &accessControlRuleResource{} }

func (r *accessControlRuleResource) Metadata(
	_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse,
) {
	resp.TypeName = req.ProviderTypeName + "_access_control_rule"
}

func (r *accessControlRuleResource) Schema(
	_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse,
) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "An access control rule: what Unbound does with the queries of the clients in a " +
			"network. Where networks overlap, the most specific rule that covers a client's address applies.",
		Attributes: map[string]schema.Attribute{
			"network": schema.StringAttribute{
				CustomType: networkType{},
				MarkdownDescription: "IPv4 or IPv6 network of the clients, such as `192.168.0.0/16` or " +
					"`2001:db8::/32`. An address without a prefix length is a single host. Host bits are ignored, " +
					"so `10.1.2.3/8` is the same network as `10.0.0.0/8`. Changing the network replaces the rule.",
				Required: true,
				PlanModifiers: []planmodifier.String{
					keepNetwork{},
					stringplanmodifier.RequiresReplace(),
				},
			},
			"action": schema.StringAttribute{
				MarkdownDescription: "What Unbound does with the queries, as defined for `access-control` in " +
					"[`unbound.conf`](https://unbound.docs.nlnetlabs.nl/en/latest/manpages/unbound.conf.html):\n" +
					"  - `allow` answers them.\n" +
					"  - `allow_setrd` answers them, treating every query as asking for recursion.\n" +
					"  - `allow_snoop` also answers queries that don't ask for recursion, which reveals what is cached.\n" +
					"  - `allow_cookie` answers clients that send a valid DNS cookie or use TCP.\n" +
					"  - `deny` drops them without an answer.\n" +
					"  - `refuse` answers with `REFUSED`.\n" +
					"  - `deny_non_local` and `refuse_non_local` answer queries for the resolver's local data, and " +
					"drop or refuse the rest.",
				Required:   true,
				Validators: []validator.String{accessControlAction{}},
			},
		},
	}
}

func (r *accessControlRuleResource) Configure(
	_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse,
) {
	if req.ProviderData == nil {
		return
	}

	service, ok := req.ProviderData.(*client.Client)
	if !ok {
		resp.Diagnostics.AddError("Unexpected provider data",
			fmt.Sprintf("Expected *client.Client, got %T. Report this to the provider's developers.", req.ProviderData))

		return
	}

	r.client = service
}

func (r *accessControlRuleResource) Create(
	ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse,
) {
	rule, diags := plannedAccessControlRule(ctx, req.Plan)
	resp.Diagnostics.Append(diags...)

	if resp.Diagnostics.HasError() {
		return
	}

	summary := fmt.Sprintf("Access control rule %s not created", rule.Network)

	created, err := r.client.CreateAccessControlRule(ctx, rule)
	if errors.Is(err, client.ErrAlreadyExists) {
		resp.Diagnostics.AddAttributeError(path.Root("network"), summary, err.Error())

		return
	}

	if err != nil {
		resp.Diagnostics.AddError(summary, err.Error())

		return
	}

	resp.Diagnostics.Append(setAccessControlRule(ctx, &resp.State, created)...)
}

func (r *accessControlRuleResource) Read(
	ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse,
) {
	var state accessControlRuleModel

	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)

	if resp.Diagnostics.HasError() {
		return
	}

	network, _ := parseNetwork(state.Network.ValueString())

	rule, err := r.client.FindAccessControlRule(ctx, network)
	if errors.Is(err, client.ErrNotFound) {
		resp.State.RemoveResource(ctx)

		return
	}

	if err != nil {
		resp.Diagnostics.AddError(fmt.Sprintf("Access control rule %s not read", network), err.Error())

		return
	}

	resp.Diagnostics.Append(setAccessControlRule(ctx, &resp.State, rule)...)
}

func (r *accessControlRuleResource) Update(
	ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse,
) {
	rule, diags := plannedAccessControlRule(ctx, req.Plan)
	resp.Diagnostics.Append(diags...)

	if resp.Diagnostics.HasError() {
		return
	}

	updated, err := r.client.UpdateAccessControlRule(ctx, rule)
	if err != nil {
		resp.Diagnostics.AddError(fmt.Sprintf("Access control rule %s not updated", rule.Network), err.Error())

		return
	}

	resp.Diagnostics.Append(setAccessControlRule(ctx, &resp.State, updated)...)
}

func (r *accessControlRuleResource) Delete(
	ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse,
) {
	var state accessControlRuleModel

	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)

	if resp.Diagnostics.HasError() {
		return
	}

	network, _ := parseNetwork(state.Network.ValueString())

	err := r.client.DeleteAccessControlRule(ctx, network)
	if err != nil && !errors.Is(err, client.ErrNotFound) {
		resp.Diagnostics.AddError(fmt.Sprintf("Access control rule %s not deleted", network), err.Error())
	}
}

func (r *accessControlRuleResource) ImportState(
	ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse,
) {
	// Read can't report an unreadable network, so it is checked like a configured one.
	if _, ok := parseNetwork(req.ID); !ok {
		resp.Diagnostics.AddError("Invalid network", invalidNetwork(req.ID))

		return
	}

	resource.ImportStatePassthroughID(ctx, path.Root("network"), req, resp)
}

func plannedAccessControlRule(ctx context.Context, plan tfsdk.Plan) (client.AccessControlRule, diag.Diagnostics) {
	var model accessControlRuleModel

	diags := plan.Get(ctx, &model)
	network, _ := parseNetwork(model.Network.ValueString())

	return client.AccessControlRule{Network: network, Action: model.Action.ValueString()}, diags
}

func setAccessControlRule(ctx context.Context, state *tfsdk.State, rule client.AccessControlRule) diag.Diagnostics {
	return state.Set(ctx, accessControlRuleModel{
		Network: networkValue{types.StringValue(rule.Network.String())},
		Action:  types.StringValue(rule.Action),
	})
}

type accessControlAction struct{}

func (accessControlAction) Description(context.Context) string {
	return "One of " + strings.Join(accessControlActions, ", ") + "."
}

func (v accessControlAction) MarkdownDescription(ctx context.Context) string {
	return v.Description(ctx)
}

func (v accessControlAction) ValidateString(
	ctx context.Context, req validator.StringRequest, resp *validator.StringResponse,
) {
	if req.ConfigValue.IsNull() || req.ConfigValue.IsUnknown() {
		return
	}

	if !slices.Contains(accessControlActions, req.ConfigValue.ValueString()) {
		resp.Diagnostics.AddAttributeError(req.Path, "Invalid action",
			fmt.Sprintf("%s isn't accepted. %s", req.ConfigValue, v.Description(ctx)))
	}
}
