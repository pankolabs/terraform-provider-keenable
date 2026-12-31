// Copyright (c) Saul O'Driscoll
// SPDX-License-Identifier: MPL-2.0

package provider

import (
	"context"
	"os"

	"github.com/hashicorp/terraform-plugin-framework-validators/int64validator"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/provider"
	"github.com/hashicorp/terraform-plugin-framework/provider/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-log/tflog"

	"github.com/pankolabs/terraform-provider-keenable/internal/client"
)

var _ provider.Provider = &KeenableProvider{}

// KeenableProvider defines the provider implementation.
type KeenableProvider struct {
	version string
}

// KeenableProviderModel describes the provider configuration block.
type KeenableProviderModel struct {
	APIKey         types.String `tfsdk:"api_key"`
	BaseURL        types.String `tfsdk:"base_url"`
	ClientSource   types.String `tfsdk:"client_source"`
	TimeoutSeconds types.Int64  `tfsdk:"timeout_seconds"`
	MaxRetries     types.Int64  `tfsdk:"max_retries"`
}

// New returns a provider constructor pinned to the given build version.
func New(version string) func() provider.Provider {
	return func() provider.Provider {
		return &KeenableProvider{
			version: version,
		}
	}
}

func (p *KeenableProvider) Metadata(_ context.Context, _ provider.MetadataRequest, resp *provider.MetadataResponse) {
	resp.TypeName = "keenable"
	resp.Version = p.version
}

func (p *KeenableProvider) Schema(_ context.Context, _ provider.SchemaRequest, resp *provider.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "Manage Keenable Live Monitors and query Keenable account, billing, search, and page fetch APIs.",
		Attributes: map[string]schema.Attribute{
			"api_key": schema.StringAttribute{
				MarkdownDescription: "Keenable API key (`keen_...`). May also be set via the `KEENABLE_API_KEY` environment variable. Required for `keenable_monitor`, `keenable_monitors`, and `keenable_user`; optional for keyless `keenable_search`, `keenable_fetch`, and `keenable_billing`.",
				Optional:            true,
				Sensitive:           true,
			},
			"base_url": schema.StringAttribute{
				MarkdownDescription: "Base URL for the Keenable API. May also be set via `KEENABLE_API_URL`. Defaults to `https://api.keenable.ai`. Must use `https://`, except `http://` for localhost, `127.0.0.1`, or `::1`.",
				Optional:            true,
			},
			"client_source": schema.StringAttribute{
				MarkdownDescription: "Application identifier sent in the `X-Keenable-Title` header (used for keyless traffic attribution). May also be set via `KEENABLE_CLIENT_SOURCE`. Defaults to `terraform-provider-keenable`.",
				Optional:            true,
			},
			"timeout_seconds": schema.Int64Attribute{
				MarkdownDescription: "Per-request HTTP timeout in seconds. Defaults to `30`.",
				Optional:            true,
				Validators: []validator.Int64{
					int64validator.AtLeast(1),
				},
			},
			"max_retries": schema.Int64Attribute{
				MarkdownDescription: "Maximum retry attempts for retryable connection, 408, 429, and 5xx errors. Defaults to `2`.",
				Optional:            true,
				Validators: []validator.Int64{
					int64validator.AtLeast(0),
				},
			},
		},
	}
}

func (p *KeenableProvider) Configure(ctx context.Context, req provider.ConfigureRequest, resp *provider.ConfigureResponse) {
	var config KeenableProviderModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &config)...)
	if resp.Diagnostics.HasError() {
		return
	}

	if config.APIKey.IsUnknown() {
		resp.Diagnostics.AddAttributeError(
			path.Root("api_key"),
			"Unknown Keenable API Key",
			"The provider cannot create the Keenable API client because api_key is unknown. Set a known value or export KEENABLE_API_KEY.",
		)
	}
	if config.BaseURL.IsUnknown() {
		resp.Diagnostics.AddAttributeError(
			path.Root("base_url"),
			"Unknown Keenable Base URL",
			"The provider cannot create the Keenable API client because base_url is unknown. Set a known value or export KEENABLE_API_URL.",
		)
	}
	if config.ClientSource.IsUnknown() {
		resp.Diagnostics.AddAttributeError(
			path.Root("client_source"),
			"Unknown Keenable Client Source",
			"The provider cannot create the Keenable API client because client_source is unknown.",
		)
	}
	if config.TimeoutSeconds.IsUnknown() {
		resp.Diagnostics.AddAttributeError(
			path.Root("timeout_seconds"),
			"Unknown Keenable Timeout",
			"The provider cannot create the Keenable API client because timeout_seconds is unknown.",
		)
	}
	if config.MaxRetries.IsUnknown() {
		resp.Diagnostics.AddAttributeError(
			path.Root("max_retries"),
			"Unknown Keenable Max Retries",
			"The provider cannot create the Keenable API client because max_retries is unknown.",
		)
	}
	if resp.Diagnostics.HasError() {
		return
	}

	apiKey := os.Getenv("KEENABLE_API_KEY")
	if !config.APIKey.IsNull() {
		apiKey = config.APIKey.ValueString()
	}

	baseURL := os.Getenv("KEENABLE_API_URL")
	if !config.BaseURL.IsNull() {
		baseURL = config.BaseURL.ValueString()
	}

	clientSource := os.Getenv("KEENABLE_CLIENT_SOURCE")
	if !config.ClientSource.IsNull() {
		clientSource = config.ClientSource.ValueString()
	}

	timeoutSeconds := int64(client.DefaultTimeoutSeconds)
	if !config.TimeoutSeconds.IsNull() {
		timeoutSeconds = config.TimeoutSeconds.ValueInt64()
	}

	maxRetries := int64(client.DefaultMaxRetries)
	if !config.MaxRetries.IsNull() {
		maxRetries = config.MaxRetries.ValueInt64()
	}

	tflog.Debug(ctx, "Configuring Keenable API client", map[string]any{
		"base_url":        baseURL,
		"client_source":   clientSource,
		"timeout_seconds": timeoutSeconds,
		"max_retries":     maxRetries,
		"keyless":         apiKey == "",
	})

	apiClient, err := client.New(client.Config{
		APIKey:         apiKey,
		BaseURL:        baseURL,
		ClientSource:   clientSource,
		TimeoutSeconds: timeoutSeconds,
		MaxRetries:     maxRetries,
		Version:        p.version,
	})
	if err != nil {
		resp.Diagnostics.AddError(
			"Unable to Create Keenable API Client",
			"An error occurred while initializing the Keenable API client: "+err.Error(),
		)
		return
	}

	resp.DataSourceData = apiClient
	resp.ResourceData = apiClient
}

func (p *KeenableProvider) Resources(_ context.Context) []func() resource.Resource {
	return []func() resource.Resource{
		NewMonitorResource,
	}
}

func (p *KeenableProvider) DataSources(_ context.Context) []func() datasource.DataSource {
	return []func() datasource.DataSource{
		NewMonitorDataSource,
		NewMonitorsDataSource,
		NewUserDataSource,
		NewBillingDataSource,
		NewSearchDataSource,
		NewFetchDataSource,
	}
}
