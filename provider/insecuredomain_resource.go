package provider

import (
	"context"
	"errors"
	"fmt"

	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/gringolito/terraform-provider-unbound/client"
)

var (
	_ resource.ResourceWithConfigure   = (*insecureDomainResource)(nil)
	_ resource.ResourceWithImportState = (*insecureDomainResource)(nil)
)

type insecureDomainResource struct {
	client *client.Client
}

type insecureDomainModel struct {
	Name domainName `tfsdk:"name"`
}

func newInsecureDomainResource() resource.Resource { return &insecureDomainResource{} }

func (r *insecureDomainResource) Metadata(
	_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse,
) {
	resp.TypeName = req.ProviderTypeName + "_insecure_domain"
}

func (r *insecureDomainResource) Schema(
	_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse,
) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "An insecure domain: Unbound skips DNSSEC validation for the domain and the names " +
			"under it.\n\n" +
			"A private zone usually isn't signed. When its public parent zone is signed, Unbound rejects the " +
			"private zone's answers unless its domain is declared insecure.",
		Attributes: map[string]schema.Attribute{
			"name": schema.StringAttribute{
				CustomType: domainNameType{},
				MarkdownDescription: "Domain to exempt, such as `corp.example.com`. Capitals and a trailing dot " +
					"make no difference. Internationalized names are written in their ASCII (`xn--`) form. " +
					"The root zone isn't accepted. Changing the name replaces the entry.",
				Required: true,
				PlanModifiers: []planmodifier.String{
					keepDomainName{},
					stringplanmodifier.RequiresReplace(),
				},
			},
		},
	}
}

func (r *insecureDomainResource) Configure(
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

func (r *insecureDomainResource) Create(
	ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse,
) {
	var plan insecureDomainModel

	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)

	if resp.Diagnostics.HasError() {
		return
	}

	name := plan.Name.ValueString()

	created, err := r.client.CreateInsecureDomain(ctx, client.InsecureDomain{Name: name})
	if errors.Is(err, client.ErrAlreadyExists) {
		resp.Diagnostics.AddAttributeError(path.Root("name"),
			fmt.Sprintf("Insecure domain %s not created", name), err.Error())

		return
	}

	if err != nil {
		resp.Diagnostics.AddError(fmt.Sprintf("Insecure domain %s not created", name), err.Error())

		return
	}

	resp.Diagnostics.Append(resp.State.Set(ctx, newInsecureDomainModel(created))...)
}

func (r *insecureDomainResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state insecureDomainModel

	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)

	if resp.Diagnostics.HasError() {
		return
	}

	domain, err := r.client.FindInsecureDomain(ctx, state.Name.ValueString())
	if errors.Is(err, client.ErrNotFound) {
		resp.State.RemoveResource(ctx)

		return
	}

	if err != nil {
		resp.Diagnostics.AddError(
			fmt.Sprintf("Insecure domain %s not read", state.Name.ValueString()), err.Error())

		return
	}

	resp.Diagnostics.Append(resp.State.Set(ctx, newInsecureDomainModel(domain))...)
}

// Update is never called, because a change to the only argument replaces the resource.
func (r *insecureDomainResource) Update(
	context.Context, resource.UpdateRequest, *resource.UpdateResponse,
) {
}

func (r *insecureDomainResource) Delete(
	ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse,
) {
	var state insecureDomainModel

	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)

	if resp.Diagnostics.HasError() {
		return
	}

	err := r.client.DeleteInsecureDomain(ctx, state.Name.ValueString())
	if err != nil && !errors.Is(err, client.ErrNotFound) {
		resp.Diagnostics.AddError(
			fmt.Sprintf("Insecure domain %s not deleted", state.Name.ValueString()), err.Error())
	}
}

func (r *insecureDomainResource) ImportState(
	ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse,
) {
	// The name becomes part of the request path, so it is checked like a configured one.
	if !validDomainName(req.ID) {
		resp.Diagnostics.AddError("Invalid insecure domain name", invalidDomainName(req.ID))

		return
	}

	resource.ImportStatePassthroughID(ctx, path.Root("name"), req, resp)
}

func newInsecureDomainModel(domain client.InsecureDomain) insecureDomainModel {
	return insecureDomainModel{Name: domainName{types.StringValue(domain.Name)}}
}
