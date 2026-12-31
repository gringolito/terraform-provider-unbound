// Package provider implements the Unbound Terraform provider.
package provider

import (
	"context"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/provider"
	"github.com/hashicorp/terraform-plugin-framework/provider/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource"
)

type unboundProvider struct {
	version string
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
	resp.Schema = schema.Schema{MarkdownDescription: "Manages the configuration of an Unbound DNS resolver."}
}

func (p *unboundProvider) Configure(context.Context, provider.ConfigureRequest, *provider.ConfigureResponse) {
}

func (p *unboundProvider) Resources(context.Context) []func() resource.Resource {
	return nil
}

func (p *unboundProvider) DataSources(context.Context) []func() datasource.DataSource {
	return nil
}
