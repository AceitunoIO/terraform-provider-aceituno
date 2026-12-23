package provider

import (
	"context"
	"os"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/provider"
	"github.com/hashicorp/terraform-plugin-framework/provider/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/AceitunoIO/terraform-provider-aceituno/internal/client"
)

type aceitunoProvider struct {
	version string
}

type providerModel struct {
	Endpoint types.String `tfsdk:"endpoint"`
	APIKey   types.String `tfsdk:"api_key"`
}

func New(version string) func() provider.Provider {
	return func() provider.Provider {
		return &aceitunoProvider{version: version}
	}
}

func (p *aceitunoProvider) Metadata(_ context.Context, _ provider.MetadataRequest, resp *provider.MetadataResponse) {
	resp.TypeName = "aceituno"
	resp.Version = p.version
}

func (p *aceitunoProvider) Schema(_ context.Context, _ provider.SchemaRequest, resp *provider.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Manage the sources, destinations and signature checks of an Aceituno account.",
		Attributes: map[string]schema.Attribute{
			"endpoint": schema.StringAttribute{
				Optional:    true,
				Description: "Base URL of the Aceituno API. Defaults to " + client.DefaultEndpoint + ". Can also be set with the ACEITUNO_ENDPOINT environment variable.",
			},
			"api_key": schema.StringAttribute{
				Optional:    true,
				Sensitive:   true,
				Description: "API key of the account, created on its account page. Can also be set with the ACEITUNO_API_KEY environment variable.",
			},
		},
	}
}

func (p *aceitunoProvider) Configure(ctx context.Context, req provider.ConfigureRequest, resp *provider.ConfigureResponse) {
	var config providerModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &config)...)
	if resp.Diagnostics.HasError() {
		return
	}

	if config.APIKey.IsUnknown() {
		resp.Diagnostics.AddAttributeError(path.Root("api_key"), "Unknown API key", "The API key is not known yet. Set it to a value that does not depend on a resource.")
	}
	if config.Endpoint.IsUnknown() {
		resp.Diagnostics.AddAttributeError(path.Root("endpoint"), "Unknown endpoint", "The endpoint is not known yet. Set it to a value that does not depend on a resource.")
	}
	if resp.Diagnostics.HasError() {
		return
	}

	apiKey := valueOrEnvironment(config.APIKey, "ACEITUNO_API_KEY", "")
	if apiKey == "" {
		resp.Diagnostics.AddAttributeError(
			path.Root("api_key"),
			"Missing Aceituno API key",
			"Set api_key in the provider block or the ACEITUNO_API_KEY environment variable. Create a key on the account page of Aceituno.",
		)
		return
	}
	endpoint := valueOrEnvironment(config.Endpoint, "ACEITUNO_ENDPOINT", client.DefaultEndpoint)

	api := client.New(endpoint, apiKey, p.version)
	resp.ResourceData = api
	resp.DataSourceData = api
}

func (p *aceitunoProvider) Resources(_ context.Context) []func() resource.Resource {
	return []func() resource.Resource{
		NewSourceResource,
		NewDestinationResource,
		NewSignatureCheckResource,
	}
}

func (p *aceitunoProvider) DataSources(_ context.Context) []func() datasource.DataSource {
	return nil
}

func valueOrEnvironment(value types.String, name, fallback string) string {
	if !value.IsNull() && value.ValueString() != "" {
		return value.ValueString()
	}
	if fromEnvironment := os.Getenv(name); fromEnvironment != "" {
		return fromEnvironment
	}
	return fallback
}

func clientOf(data any, diags *diag.Diagnostics) *client.Client {
	if data == nil {
		return nil
	}
	api, ok := data.(*client.Client)
	if !ok {
		diags.AddError("Unexpected provider data", "The provider did not hand over an Aceituno client.")
		return nil
	}
	return api
}
