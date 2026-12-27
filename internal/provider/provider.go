// Package provider implements the Pulsenote Terraform provider.
package provider

import (
	"context"
	"os"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/provider"
	"github.com/hashicorp/terraform-plugin-framework/provider/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/Pulsenote/terraform-provider-pulsenote/internal/client"
)

var _ provider.Provider = &pulsenoteProvider{}

type pulsenoteProvider struct {
	version string
}

type providerModel struct {
	APIKey  types.String `tfsdk:"api_key"`
	BaseURL types.String `tfsdk:"base_url"`
}

// New returns a constructor for the provider at the given version.
func New(version string) func() provider.Provider {
	return func() provider.Provider {
		return &pulsenoteProvider{version: version}
	}
}

func (p *pulsenoteProvider) Metadata(_ context.Context, _ provider.MetadataRequest, resp *provider.MetadataResponse) {
	resp.TypeName = "pulsenote"
	resp.Version = p.version
}

func (p *pulsenoteProvider) Schema(_ context.Context, _ provider.SchemaRequest, resp *provider.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "Manage [Pulsenote](https://pulsenote.eu) sending domains, Pulsecheck monitors, alerting, status pages, chat destinations and e-mail templates.",
		Attributes: map[string]schema.Attribute{
			"api_key": schema.StringAttribute{
				MarkdownDescription: "A Pulsenote API key (`pk_live_…`), sent as `X-API-Key`. Defaults to the `PULSENOTE_API_KEY` environment variable. Create one under Settings → API keys in the dashboard.",
				Optional:            true,
				Sensitive:           true,
			},
			"base_url": schema.StringAttribute{
				MarkdownDescription: "API base URL. Defaults to the `PULSENOTE_BASE_URL` environment variable, then `" + client.DefaultBaseURL + "`.",
				Optional:            true,
			},
		},
	}
}

func (p *pulsenoteProvider) Configure(ctx context.Context, req provider.ConfigureRequest, resp *provider.ConfigureResponse) {
	var cfg providerModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &cfg)...)
	if resp.Diagnostics.HasError() {
		return
	}
	if cfg.APIKey.IsUnknown() {
		resp.Diagnostics.AddAttributeError(path.Root("api_key"), "Unknown Pulsenote API key",
			"The api_key depends on a value that is not known until apply. Set it to a static value or use the PULSENOTE_API_KEY environment variable.")
	}
	if cfg.BaseURL.IsUnknown() {
		resp.Diagnostics.AddAttributeError(path.Root("base_url"), "Unknown Pulsenote base URL",
			"The base_url depends on a value that is not known until apply. Set it to a static value or use the PULSENOTE_BASE_URL environment variable.")
	}
	if resp.Diagnostics.HasError() {
		return
	}

	apiKey := os.Getenv("PULSENOTE_API_KEY")
	if !cfg.APIKey.IsNull() {
		apiKey = cfg.APIKey.ValueString()
	}
	baseURL := os.Getenv("PULSENOTE_BASE_URL")
	if !cfg.BaseURL.IsNull() {
		baseURL = cfg.BaseURL.ValueString()
	}
	if apiKey == "" {
		resp.Diagnostics.AddAttributeError(path.Root("api_key"), "Missing Pulsenote API key",
			"Set api_key in the provider block or the PULSENOTE_API_KEY environment variable. Create a key under Settings → API keys in the Pulsenote dashboard.")
		return
	}

	c, err := client.New(client.Options{
		BaseURL:   baseURL,
		APIKey:    apiKey,
		UserAgent: "terraform-provider-pulsenote/" + p.version + " (+https://registry.terraform.io/providers/pulsenote/pulsenote)",
	})
	if err != nil {
		resp.Diagnostics.AddError("Invalid Pulsenote provider configuration", err.Error())
		return
	}
	resp.DataSourceData = c
	resp.ResourceData = c
}

func (p *pulsenoteProvider) Resources(_ context.Context) []func() resource.Resource {
	return []func() resource.Resource{
		NewDomainResource,
		NewMonitorResource,
		NewAlertChannelResource,
		NewEscalationPolicyResource,
		NewStatusPageResource,
		NewDestinationResource,
		NewTemplateResource,
	}
}

func (p *pulsenoteProvider) DataSources(_ context.Context) []func() datasource.DataSource {
	return []func() datasource.DataSource{
		NewDomainDataSource,
		NewMonitorDataSource,
	}
}
