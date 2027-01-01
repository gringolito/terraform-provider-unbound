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
	_ resource.ResourceWithConfigure   = (*localZoneResource)(nil)
	_ resource.ResourceWithImportState = (*localZoneResource)(nil)
)

// localZoneTypes are the values of LocalZoneType in the API specification.
var localZoneTypes = []string{
	"static", "deny", "refuse", "redirect", "transparent", "typetransparent", "nodefault", "inform",
	"inform_deny", "inform_redirect", "always_transparent", "block_a", "always_refuse", "always_nxdomain",
	"always_nodata", "always_deny", "always_null",
}

type localZoneResource struct {
	client *client.Client
}

type localZoneModel struct {
	Name domainName   `tfsdk:"name"`
	Type types.String `tfsdk:"type"`
}

func newLocalZoneResource() resource.Resource { return &localZoneResource{} }

func (r *localZoneResource) Metadata(
	_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse,
) {
	resp.TypeName = req.ProviderTypeName + "_local_zone"
}

func (r *localZoneResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "A local zone: how Unbound treats a name, and the names under it, before asking " +
			"any other server.\n\n" +
			"Unbound answers some names by itself, such as private reverse zones, so an " +
			"`unbound_stub_zone` for one of them is never asked. A local zone of type `nodefault` or " +
			"`transparent` with the same name lets those queries through.",
		Attributes: map[string]schema.Attribute{
			"name": schema.StringAttribute{
				CustomType: domainNameType{},
				MarkdownDescription: "Name of the zone, such as `ads.example.com`. Capitals and a trailing dot " +
					"make no difference. Internationalized names are written in their ASCII (`xn--`) form. " +
					"The root zone isn't accepted. Changing the name replaces the zone.",
				Required: true,
				PlanModifiers: []planmodifier.String{
					keepDomainName{},
					stringplanmodifier.RequiresReplace(),
				},
			},
			"type": schema.StringAttribute{
				MarkdownDescription: "How Unbound answers for the zone, as defined for `local-zone` in " +
					"[`unbound.conf`](https://unbound.docs.nlnetlabs.nl/en/latest/manpages/unbound.conf.html). " +
					"One of `" + strings.Join(localZoneTypes, "`, `") + "`. Older versions of Unbound don't have " +
					"all of them.",
				Required:   true,
				Validators: []validator.String{localZoneType{}},
			},
		},
	}
}

func (r *localZoneResource) Configure(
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

func (r *localZoneResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	zone, diags := plannedLocalZone(ctx, req.Plan)
	resp.Diagnostics.Append(diags...)

	if resp.Diagnostics.HasError() {
		return
	}

	created, err := r.client.CreateLocalZone(ctx, zone)
	if errors.Is(err, client.ErrAlreadyExists) {
		resp.Diagnostics.AddAttributeError(path.Root("name"),
			fmt.Sprintf("Local zone %s not created", zone.Name), err.Error())

		return
	}

	if err != nil {
		resp.Diagnostics.AddError(fmt.Sprintf("Local zone %s not created", zone.Name), err.Error())

		return
	}

	resp.Diagnostics.Append(setLocalZone(ctx, &resp.State, created)...)
}

func (r *localZoneResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state localZoneModel

	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)

	if resp.Diagnostics.HasError() {
		return
	}

	zone, err := r.client.FindLocalZone(ctx, state.Name.ValueString())
	if errors.Is(err, client.ErrNotFound) {
		resp.State.RemoveResource(ctx)

		return
	}

	if err != nil {
		resp.Diagnostics.AddError(fmt.Sprintf("Local zone %s not read", state.Name.ValueString()), err.Error())

		return
	}

	resp.Diagnostics.Append(setLocalZone(ctx, &resp.State, zone)...)
}

func (r *localZoneResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	zone, diags := plannedLocalZone(ctx, req.Plan)
	resp.Diagnostics.Append(diags...)

	if resp.Diagnostics.HasError() {
		return
	}

	updated, err := r.client.UpdateLocalZone(ctx, zone)
	if err != nil {
		resp.Diagnostics.AddError(fmt.Sprintf("Local zone %s not updated", zone.Name), err.Error())

		return
	}

	resp.Diagnostics.Append(setLocalZone(ctx, &resp.State, updated)...)
}

func (r *localZoneResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state localZoneModel

	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)

	if resp.Diagnostics.HasError() {
		return
	}

	err := r.client.DeleteLocalZone(ctx, state.Name.ValueString())
	if err != nil && !errors.Is(err, client.ErrNotFound) {
		resp.Diagnostics.AddError(fmt.Sprintf("Local zone %s not deleted", state.Name.ValueString()), err.Error())
	}
}

func (r *localZoneResource) ImportState(
	ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse,
) {
	// The name becomes part of the request path, so it is checked like a configured one.
	if !validDomainName(req.ID) {
		resp.Diagnostics.AddError("Invalid local zone name", invalidDomainName(req.ID))

		return
	}

	resource.ImportStatePassthroughID(ctx, path.Root("name"), req, resp)
}

func plannedLocalZone(ctx context.Context, plan tfsdk.Plan) (client.LocalZone, diag.Diagnostics) {
	var model localZoneModel

	diags := plan.Get(ctx, &model)

	return client.LocalZone{Name: model.Name.ValueString(), Type: model.Type.ValueString()}, diags
}

func setLocalZone(ctx context.Context, state *tfsdk.State, zone client.LocalZone) diag.Diagnostics {
	return state.Set(ctx, localZoneModel{
		Name: domainName{types.StringValue(zone.Name)},
		Type: types.StringValue(zone.Type),
	})
}

// localZoneType accepts the local zone types the API specification lists.
type localZoneType struct{}

func (localZoneType) Description(context.Context) string {
	return "Must be a local zone type that the service accepts."
}

func (v localZoneType) MarkdownDescription(ctx context.Context) string { return v.Description(ctx) }

func (localZoneType) ValidateString(
	_ context.Context, req validator.StringRequest, resp *validator.StringResponse,
) {
	if req.ConfigValue.IsNull() || req.ConfigValue.IsUnknown() ||
		slices.Contains(localZoneTypes, req.ConfigValue.ValueString()) {
		return
	}

	resp.Diagnostics.AddAttributeError(req.Path, "Invalid local zone type",
		fmt.Sprintf("%q isn't accepted. Use one of: %s.",
			req.ConfigValue.ValueString(), strings.Join(localZoneTypes, ", ")))
}
