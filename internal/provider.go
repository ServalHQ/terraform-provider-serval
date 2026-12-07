package internal

import (
	"context"
	"fmt"

	"github.com/ServalHQ/terraform-provider-serval/internal/apiclient"
	"github.com/ServalHQ/terraform-provider-serval/internal/generatedtf"
	"github.com/ServalHQ/terraform-provider-serval/internal/tfruntime"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/provider"
	"github.com/hashicorp/terraform-plugin-framework/provider/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

var _ provider.ProviderWithConfigValidators = (*ServalProvider)(nil)

type ServalProvider struct {
	version string
	client  tfruntime.ClientHolder
}

type ServalProviderModel struct {
	BaseURL      types.String `tfsdk:"base_url" json:"base_url,optional"`
	ClientID     types.String `tfsdk:"client_id" json:"client_id,optional"`
	ClientSecret types.String `tfsdk:"client_secret" json:"client_secret,optional"`
	BearerToken  types.String `tfsdk:"bearer_token" json:"bearer_token,optional"`
}

func (p *ServalProvider) Metadata(ctx context.Context, req provider.MetadataRequest, resp *provider.MetadataResponse) {
	resp.TypeName = "serval"
	resp.Version = p.version
}

func ProviderSchema(ctx context.Context) schema.Schema {
	return schema.Schema{
		Attributes: map[string]schema.Attribute{
			"base_url": schema.StringAttribute{
				Description: "Set the base url that the provider connects to.",
				Optional:    true,
			},
			"client_id": schema.StringAttribute{
				Optional: true,
			},
			"client_secret": schema.StringAttribute{
				Optional: true,
			},
			"bearer_token": schema.StringAttribute{
				Optional: true,
			},
		},
	}
}

func (p *ServalProvider) Schema(ctx context.Context, req provider.SchemaRequest, resp *provider.SchemaResponse) {
	resp.Schema = ProviderSchema(ctx)
}

func (p *ServalProvider) Configure(ctx context.Context, req provider.ConfigureRequest, resp *provider.ConfigureResponse) {
	p.client.Set(nil)

	var data ServalProviderModel

	resp.Diagnostics.Append(req.Config.Get(ctx, &data)...)

	if resp.Diagnostics.HasError() {
		return
	}
	config, diags := resolveProviderSettings(data)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}
	config.UserAgent = fmt.Sprintf("terraform-provider-serval/%s Terraform/%s", p.version, req.TerraformVersion)
	generatedClient, err := apiclient.New(config)
	if err != nil {
		resp.Diagnostics.AddError("Invalid provider configuration", err.Error())
		return
	}
	p.client.Set(generatedClient.PAPI)
}

func (p *ServalProvider) ConfigValidators(_ context.Context) []provider.ConfigValidator {
	return []provider.ConfigValidator{}
}

func (p *ServalProvider) Resources(_ context.Context) []func() resource.Resource {
	return sortedFactories(generatedtf.Resources(&p.client))
}

func (p *ServalProvider) DataSources(_ context.Context) []func() datasource.DataSource {
	return sortedFactories(generatedtf.DataSources(&p.client))
}

func NewProvider(version string) func() provider.Provider {
	return func() provider.Provider {
		return &ServalProvider{
			version: version,
		}
	}
}
