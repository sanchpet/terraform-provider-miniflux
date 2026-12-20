// Package provider implements the Terraform provider for Miniflux, built on the
// Terraform Plugin Framework over the official client miniflux.app/v2/client.
package provider

import (
	"context"
	"net/http"
	"os"
	"time"

	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/provider"
	"github.com/hashicorp/terraform-plugin-framework/provider/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"

	miniflux "miniflux.app/v2/client"
)

// requestTimeout is generous because creating a feed with the crawler enabled
// makes the server download every entry before it answers.
const requestTimeout = 5 * time.Minute

// New returns the provider factory used by providerserver.Serve.
func New(version string) func() provider.Provider {
	return func() provider.Provider { return &minifluxProvider{version: version} }
}

type minifluxProvider struct{ version string }

type providerModel struct {
	Endpoint types.String `tfsdk:"endpoint"`
	APIKey   types.String `tfsdk:"api_key"`
	Username types.String `tfsdk:"username"`
	Password types.String `tfsdk:"password"`
}

func (p *minifluxProvider) Metadata(_ context.Context, _ provider.MetadataRequest, resp *provider.MetadataResponse) {
	resp.TypeName = "miniflux"
	resp.Version = p.version
}

func (p *minifluxProvider) Schema(_ context.Context, _ provider.SchemaRequest, resp *provider.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Manage the categories, feeds and user settings of a Miniflux instance.",
		Attributes: map[string]schema.Attribute{
			"endpoint": schema.StringAttribute{
				Optional:    true,
				Description: "Base URL of the instance, e.g. `https://reader.example.com`. Falls back to $MINIFLUX_ENDPOINT.",
			},
			"api_key": schema.StringAttribute{
				Optional:    true,
				Sensitive:   true,
				Description: "API key. Falls back to $MINIFLUX_API_KEY. Conflicts with `username` and `password`.",
				Validators: []validator.String{
					stringvalidator.ConflictsWith(path.MatchRoot("username"), path.MatchRoot("password")),
				},
			},
			"username": schema.StringAttribute{
				Optional:    true,
				Description: "Username for HTTP basic authentication. Falls back to $MINIFLUX_USERNAME.",
			},
			"password": schema.StringAttribute{
				Optional:    true,
				Sensitive:   true,
				Description: "Password for HTTP basic authentication. Falls back to $MINIFLUX_PASSWORD.",
			},
		},
	}
}

func (p *minifluxProvider) Configure(ctx context.Context, req provider.ConfigureRequest, resp *provider.ConfigureResponse) {
	var cfg providerModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &cfg)...)
	if resp.Diagnostics.HasError() {
		return
	}

	// Falling back to the environment here could silently target another instance.
	for name, value := range map[string]types.String{
		"endpoint": cfg.Endpoint, "api_key": cfg.APIKey, "username": cfg.Username, "password": cfg.Password,
	} {
		if value.IsUnknown() {
			resp.Diagnostics.AddAttributeError(path.Root(name), "Unknown provider setting",
				"The value is only known after apply. Set it to a value known at plan time, or use the environment variable.")
		}
	}
	if resp.Diagnostics.HasError() {
		return
	}

	endpoint := firstNonEmpty(cfg.Endpoint.ValueString(), os.Getenv("MINIFLUX_ENDPOINT"))
	if endpoint == "" {
		resp.Diagnostics.AddAttributeError(path.Root("endpoint"), "Missing Miniflux endpoint",
			"Set `endpoint` or $MINIFLUX_ENDPOINT.")
		return
	}

	auth := resolveAuth(cfg, os.Getenv)
	if auth == nil {
		resp.Diagnostics.AddError("Missing Miniflux credentials",
			"Set `api_key` (or $MINIFLUX_API_KEY), or `username` and `password` (or $MINIFLUX_USERNAME and $MINIFLUX_PASSWORD).")
		return
	}

	client := miniflux.NewClientWithOptions(endpoint, auth, miniflux.WithHTTPClient(&http.Client{Timeout: requestTimeout}))
	resp.ResourceData = client
	resp.DataSourceData = client
}

// resolveAuth picks exactly one authentication method, or nil when there is none.
// The server rejects a request carrying an invalid API key even if its basic auth
// is valid, so a stale $MINIFLUX_API_KEY must not override an explicit username.
func resolveAuth(cfg providerModel, getenv func(string) string) miniflux.Option {
	apiKey := cfg.APIKey.ValueString()
	if apiKey == "" && cfg.Username.ValueString() == "" && cfg.Password.ValueString() == "" {
		apiKey = getenv("MINIFLUX_API_KEY")
	}
	if apiKey != "" {
		return miniflux.WithAPIKey(apiKey)
	}

	username := firstNonEmpty(cfg.Username.ValueString(), getenv("MINIFLUX_USERNAME"))
	password := firstNonEmpty(cfg.Password.ValueString(), getenv("MINIFLUX_PASSWORD"))
	if username == "" || password == "" {
		return nil
	}
	return miniflux.WithCredentials(username, password)
}

func (p *minifluxProvider) Resources(_ context.Context) []func() resource.Resource {
	return []func() resource.Resource{NewCategoryResource, NewFeedResource, NewUserSettingsResource}
}

func (p *minifluxProvider) DataSources(_ context.Context) []func() datasource.DataSource {
	return nil
}

func firstNonEmpty(vals ...string) string {
	for _, v := range vals {
		if v != "" {
			return v
		}
	}
	return ""
}
