package provider

import (
	"context"
	"errors"
	"fmt"

	"github.com/hashicorp/terraform-plugin-framework-nettypes/iptypes"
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
	_ resource.ResourceWithConfigure   = (*stubZoneResource)(nil)
	_ resource.ResourceWithImportState = (*stubZoneResource)(nil)
)

type stubZoneResource struct {
	client *client.Client
}

type stubZoneModel struct {
	Name      domainName `tfsdk:"name"`
	Addresses types.List `tfsdk:"addresses"`
}

func newStubZoneResource() resource.Resource { return &stubZoneResource{} }

func (r *stubZoneResource) Metadata(
	_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse,
) {
	resp.TypeName = req.ProviderTypeName + "_stub_zone"
}

func (r *stubZoneResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "A stub zone: queries for the zone go to its own servers, on port 53.\n\n" +
			"Unbound answers some names by itself, such as private reverse zones, `home.arpa` and names under " +
			"`test`, so a stub zone for one of them has no effect unless that built-in answer is turned off. " +
			"Unbound also doesn't query loopback addresses unless its configuration allows it.",
		Attributes: map[string]schema.Attribute{
			"name": schema.StringAttribute{
				CustomType: domainNameType{},
				MarkdownDescription: "Name of the zone, such as `corp.example.com`. Capitals and a trailing dot " +
					"make no difference. Internationalized names are written in their ASCII (`xn--`) form. " +
					"The root zone isn't accepted. Changing the name replaces the zone.",
				Required: true,
				PlanModifiers: []planmodifier.String{
					keepDomainName{},
					stringplanmodifier.RequiresReplace(),
				},
			},
			"addresses": schema.ListAttribute{
				ElementType: iptypes.IPAddressType{},
				MarkdownDescription: "IPv4 or IPv6 addresses of the servers for the zone, without a port. " +
					"At least one, and each one only once.",
				Required:      true,
				Validators:    []validator.List{serverAddresses{}},
				PlanModifiers: []planmodifier.List{keepServerAddresses{}},
			},
		},
	}
}

func (r *stubZoneResource) Configure(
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

func (r *stubZoneResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	zone, diags := plannedStubZone(ctx, req.Plan)
	resp.Diagnostics.Append(diags...)

	if resp.Diagnostics.HasError() {
		return
	}

	created, err := r.client.CreateStubZone(ctx, zone)
	if errors.Is(err, client.ErrAlreadyExists) {
		resp.Diagnostics.AddAttributeError(path.Root("name"),
			fmt.Sprintf("Stub zone %s not created", zone.Name), err.Error())

		return
	}

	if err != nil {
		resp.Diagnostics.AddError(fmt.Sprintf("Stub zone %s not created", zone.Name), err.Error())

		return
	}

	resp.Diagnostics.Append(setStubZone(ctx, &resp.State, created)...)
}

func (r *stubZoneResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state stubZoneModel

	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)

	if resp.Diagnostics.HasError() {
		return
	}

	zone, err := r.client.FindStubZone(ctx, state.Name.ValueString())
	if errors.Is(err, client.ErrNotFound) {
		resp.State.RemoveResource(ctx)

		return
	}

	if err != nil {
		resp.Diagnostics.AddError(fmt.Sprintf("Stub zone %s not read", state.Name.ValueString()), err.Error())

		return
	}

	resp.Diagnostics.Append(setStubZone(ctx, &resp.State, zone)...)
}

func (r *stubZoneResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	zone, diags := plannedStubZone(ctx, req.Plan)
	resp.Diagnostics.Append(diags...)

	if resp.Diagnostics.HasError() {
		return
	}

	updated, err := r.client.UpdateStubZone(ctx, zone)
	if err != nil {
		resp.Diagnostics.AddError(fmt.Sprintf("Stub zone %s not updated", zone.Name), err.Error())

		return
	}

	resp.Diagnostics.Append(setStubZone(ctx, &resp.State, updated)...)
}

func (r *stubZoneResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state stubZoneModel

	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)

	if resp.Diagnostics.HasError() {
		return
	}

	err := r.client.DeleteStubZone(ctx, state.Name.ValueString())
	if err != nil && !errors.Is(err, client.ErrNotFound) {
		resp.Diagnostics.AddError(fmt.Sprintf("Stub zone %s not deleted", state.Name.ValueString()), err.Error())
	}
}

func (r *stubZoneResource) ImportState(
	ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse,
) {
	// The name becomes part of the request path, so it is checked like a configured one.
	if !validDomainName(req.ID) {
		resp.Diagnostics.AddError("Invalid stub zone name", invalidDomainName(req.ID))

		return
	}

	resource.ImportStatePassthroughID(ctx, path.Root("name"), req, resp)
}

// plannedStubZone writes the addresses in their canonical form, because some accepted spellings, such
// as "::2:3:4:5:6:7:8", don't match the pattern the API requires.
func plannedStubZone(ctx context.Context, plan tfsdk.Plan) (client.StubZone, diag.Diagnostics) {
	var model stubZoneModel

	diags := plan.Get(ctx, &model)
	if diags.HasError() {
		return client.StubZone{}, diags
	}

	var addresses []iptypes.IPAddress

	diags.Append(model.Addresses.ElementsAs(ctx, &addresses, false)...)

	zone := client.StubZone{Name: model.Name.ValueString(), Addresses: make([]string, len(addresses))}

	for i, address := range addresses {
		parsed, parseDiags := address.ValueIPAddress()
		diags.Append(parseDiags...)

		zone.Addresses[i] = parsed.String()
	}

	return zone, diags
}

func setStubZone(ctx context.Context, state *tfsdk.State, zone client.StubZone) diag.Diagnostics {
	addresses, diags := types.ListValueFrom(ctx, iptypes.IPAddressType{}, zone.Addresses)
	if diags.HasError() {
		return diags
	}

	diags.Append(state.Set(ctx, stubZoneModel{
		Name:      domainName{types.StringValue(zone.Name)},
		Addresses: addresses,
	})...)

	return diags
}
