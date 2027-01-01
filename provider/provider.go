// Package provider implements the Unbound Terraform provider.
package provider

import (
	"context"
	"crypto/x509"
	"errors"
	"os"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/provider"
	"github.com/hashicorp/terraform-plugin-framework/provider/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/gringolito/terraform-provider-unbound/client"
)

const (
	addressEnv           = "UNBOUND_ADDRESS"
	tokenEnv             = "UNBOUND_TOKEN" //nolint:gosec // The variable's name, not a token.
	caCertificateEnv     = "UNBOUND_CA_CERTIFICATE"
	clientCertificateEnv = "UNBOUND_CLIENT_CERTIFICATE"
	clientKeyEnv         = "UNBOUND_CLIENT_KEY"
)

type unboundProvider struct {
	version string
}

type providerModel struct {
	Address           types.String `tfsdk:"address"`
	Token             types.String `tfsdk:"token"`
	CACertificate     types.String `tfsdk:"ca_certificate"`
	ClientCertificate types.String `tfsdk:"client_certificate"`
	ClientKey         types.String `tfsdk:"client_key"`
}

// New returns a constructor for the provider, reporting the given version to Terraform.
func New(version string) func() provider.Provider {
	return func() provider.Provider {
		return &unboundProvider{version: version}
	}
}

func (p *unboundProvider) Metadata(_ context.Context, _ provider.MetadataRequest, resp *provider.MetadataResponse) {
	resp.TypeName = "unbound"
	resp.Version = p.version
}

func (p *unboundProvider) Schema(_ context.Context, _ provider.SchemaRequest, resp *provider.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "Manages the configuration of an Unbound DNS resolver, through the HTTPS API of " +
			"[unbound-manager](https://github.com/gringolito/unbound-manager).",
		Attributes: map[string]schema.Attribute{
			"address": schema.StringAttribute{
				MarkdownDescription: "HTTPS address of unbound-manager, such as `https://resolver.example.com:8443`. " +
					"Defaults to the `" + addressEnv + "` environment variable. Required, here or there.",
				Optional: true,
			},
			"token": schema.StringAttribute{
				MarkdownDescription: "Bearer token for the service, with the `unbound:write` scope to make changes. " +
					"Defaults to the `" + tokenEnv + "` environment variable. Required, here or there. " +
					"To keep it out of saved plans, use the environment variable or an " +
					"[ephemeral variable](https://developer.hashicorp.com/terraform/language/values/variables#exclude-values-from-state).",
				Optional:  true,
				Sensitive: true,
			},
			"ca_certificate": schema.StringAttribute{
				MarkdownDescription: "Certificate of the private CA that issued the service's certificate, in PEM " +
					"format. When set, only this CA is trusted. Defaults to the `" + caCertificateEnv +
					"` environment variable, and without either to the system's CAs.",
				Optional: true,
			},
			"client_certificate": schema.StringAttribute{
				MarkdownDescription: "Certificate to present to a service that requires one, in PEM format, followed " +
					"by any intermediate certificates. It needs `client_key`. Defaults to the `" + clientCertificateEnv +
					"` environment variable, and without either none is presented.",
				Optional: true,
			},
			"client_key": schema.StringAttribute{
				MarkdownDescription: "Private key of `client_certificate`, in PEM format and without a passphrase. " +
					"Defaults to the `" + clientKeyEnv + "` environment variable. To keep it out of saved plans, " +
					"use the environment variable or an " +
					"[ephemeral variable](https://developer.hashicorp.com/terraform/language/values/variables#exclude-values-from-state).",
				Optional:  true,
				Sensitive: true,
			},
		},
	}
}

func (p *unboundProvider) Configure(ctx context.Context, req provider.ConfigureRequest, resp *provider.ConfigureResponse) {
	var config providerModel

	resp.Diagnostics.Append(req.Config.Get(ctx, &config)...)

	if resp.Diagnostics.HasError() {
		return
	}

	for _, setting := range []struct {
		name  string
		value types.String
	}{
		{"address", config.Address},
		{"token", config.Token},
		{"ca_certificate", config.CACertificate},
		{"client_certificate", config.ClientCertificate},
		{"client_key", config.ClientKey},
	} {
		if setting.value.IsUnknown() {
			resp.Diagnostics.AddAttributeError(path.Root(setting.name), "Unknown connection setting",
				"The provider can't connect with a value that is only known after apply. "+
					"Use a value that is known when planning.")
		}
	}

	if resp.Diagnostics.HasError() {
		return
	}

	address := valueOrEnv(config.Address, addressEnv)
	if address == "" {
		resp.Diagnostics.AddAttributeError(path.Root("address"), "Missing service address",
			"Set `address` or the "+addressEnv+" environment variable.")
	}

	token := valueOrEnv(config.Token, tokenEnv)
	if token == "" {
		resp.Diagnostics.AddAttributeError(path.Root("token"), "Missing bearer token",
			"Set `token` or the "+tokenEnv+" environment variable.")
	}

	opts, diags := clientCertificateOptions(config)
	resp.Diagnostics.Append(diags...)

	if ca := valueOrEnv(config.CACertificate, caCertificateEnv); ca != "" {
		roots := x509.NewCertPool()
		if !roots.AppendCertsFromPEM([]byte(ca)) {
			resp.Diagnostics.AddAttributeError(path.Root("ca_certificate"), "Invalid CA certificate",
				"`ca_certificate`, or the "+caCertificateEnv+" environment variable, has no certificate in PEM format.")
		}

		opts = append(opts, client.WithRootCAs(roots))
	}

	if resp.Diagnostics.HasError() {
		return
	}

	service, err := client.New(address, token, opts...)

	switch {
	case errors.Is(err, client.ErrInvalidAddress):
		resp.Diagnostics.AddAttributeError(path.Root("address"), "Invalid service address",
			"Check `address` or the "+addressEnv+" environment variable: "+err.Error()+".")
	case errors.Is(err, client.ErrInvalidToken):
		resp.Diagnostics.AddAttributeError(path.Root("token"), "Invalid bearer token",
			"Check `token` or the "+tokenEnv+" environment variable: "+err.Error()+".")
	case err != nil:
		resp.Diagnostics.AddError("Provider not configured", err.Error())
	default:
		resp.ResourceData = service
	}
}

// valueOrEnv reads the environment only for a setting left out, so that "" opts out of it.
func valueOrEnv(value types.String, env string) string {
	if value.IsNull() {
		return os.Getenv(env)
	}

	return value.ValueString()
}

func (p *unboundProvider) Resources(context.Context) []func() resource.Resource {
	return []func() resource.Resource{newStubZoneResource}
}

func (p *unboundProvider) DataSources(context.Context) []func() datasource.DataSource {
	return nil
}
