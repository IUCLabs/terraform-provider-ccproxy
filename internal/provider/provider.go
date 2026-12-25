package provider

import (
	"context"
	"net/http"
	"os"
	"strings"
	"time"

	"github.com/IUCLabs/ccproxy/adminapi"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/provider"
	"github.com/hashicorp/terraform-plugin-framework/provider/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

const (
	envEndpoint   = "CCPROXY_ENDPOINT"
	envToken      = "CCPROXY_TOKEN"
	clientTimeout = 30 * time.Second
)

var _ provider.Provider = &ccproxyProvider{}

type ccproxyProvider struct {
	version string
}

type ccproxyProviderModel struct {
	Endpoint types.String `tfsdk:"endpoint"`
	Token    types.String `tfsdk:"token"`
}

// New returns the provider constructor.
func New(version string) func() provider.Provider {
	return func() provider.Provider {
		return &ccproxyProvider{version: version}
	}
}

func (p *ccproxyProvider) Metadata(_ context.Context, _ provider.MetadataRequest, resp *provider.MetadataResponse) {
	resp.TypeName = "ccproxy"
	resp.Version = p.version
}

func (p *ccproxyProvider) Schema(_ context.Context, _ provider.SchemaRequest, resp *provider.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Manage ccproxy subscriptions and roles through the ccproxy admin API.",
		Attributes: map[string]schema.Attribute{
			"endpoint": schema.StringAttribute{
				Description: "The ccproxy admin API base URL, e.g. `https://ccproxy.example.com`. Must use https unless the host is loopback. Defaults to the `" + envEndpoint + "` environment variable.",
				Optional:    true,
			},
			"token": schema.StringAttribute{
				Description: "Vault identity token for the ccproxy admin audience, sent as a bearer token. Defaults to the `" + envToken + "` environment variable.",
				Optional:    true,
				Sensitive:   true,
			},
		},
	}
}

func (p *ccproxyProvider) Configure(ctx context.Context, req provider.ConfigureRequest, resp *provider.ConfigureResponse) {
	var config ccproxyProviderModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &config)...)
	if resp.Diagnostics.HasError() {
		return
	}

	if config.Endpoint.IsUnknown() || config.Token.IsUnknown() {
		resp.Diagnostics.AddWarning("Provider configuration unknown",
			"endpoint or token is not known until apply; the ccproxy client is not configured yet.")
		return
	}

	endpoint := config.Endpoint.ValueString()
	if endpoint == "" {
		endpoint = os.Getenv(envEndpoint)
	}
	token := config.Token.ValueString()
	if token == "" {
		token = os.Getenv(envToken)
	}
	token = strings.TrimSpace(token)

	if endpoint == "" {
		resp.Diagnostics.AddAttributeError(path.Root("endpoint"), "Missing ccproxy endpoint",
			"Set endpoint in the provider block or the "+envEndpoint+" environment variable.")
	} else if err := adminapi.ValidateEndpoint(endpoint); err != nil {
		resp.Diagnostics.AddAttributeError(path.Root("endpoint"), "Invalid ccproxy endpoint", err.Error())
	}
	if token == "" {
		resp.Diagnostics.AddAttributeError(path.Root("token"), "Missing ccproxy token",
			"Set token in the provider block or the "+envToken+" environment variable.")
	}
	if resp.Diagnostics.HasError() {
		return
	}

	client := &adminapi.Client{
		Endpoint:   endpoint,
		Token:      token,
		HTTPClient: &http.Client{Timeout: clientTimeout},
	}
	resp.DataSourceData = client
	resp.ResourceData = client
}

func (p *ccproxyProvider) Resources(_ context.Context) []func() resource.Resource {
	return []func() resource.Resource{
		NewSubscriptionResource,
		NewRoleResource,
	}
}

func (p *ccproxyProvider) DataSources(_ context.Context) []func() datasource.DataSource {
	return nil
}
