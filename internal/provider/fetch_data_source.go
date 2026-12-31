// Copyright (c) Saul O'Driscoll
// SPDX-License-Identifier: MPL-2.0

package provider

import (
	"context"
	"fmt"

	"github.com/hashicorp/terraform-plugin-framework-validators/int64validator"
	"github.com/hashicorp/terraform-plugin-framework-validators/listvalidator"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	keenable "github.com/keenableai/keenable-sdk/go"

	"github.com/pankolabs/terraform-provider-keenable/internal/client"
)

var (
	_ datasource.DataSource                   = &FetchDataSource{}
	_ datasource.DataSourceWithConfigure      = &FetchDataSource{}
	_ datasource.DataSourceWithValidateConfig = &FetchDataSource{}
)

// FetchDataSource reads one or more web pages as markdown via Keenable (/v1/fetch or /v1/fetch/public).
type FetchDataSource struct {
	client *client.Client
}

// FetchLinkModel maps a link extracted from a fetched page.
type FetchLinkModel struct {
	URL  types.String `tfsdk:"url"`
	Text types.String `tfsdk:"text"`
}

// FetchErrorModel maps a per-URL error returned by the Keenable fetch API.
type FetchErrorModel struct {
	Status    types.Int64  `tfsdk:"status"`
	Error     types.String `tfsdk:"error"`
	Code      types.String `tfsdk:"code"`
	Type      types.String `tfsdk:"type"`
	Message   types.String `tfsdk:"message"`
	Fix       types.String `tfsdk:"fix"`
	Retryable types.Bool   `tfsdk:"retryable"`
}

// FetchPageModel maps a single page result in data.keenable_fetch.
type FetchPageModel struct {
	ID          types.String       `tfsdk:"id"`
	URL         types.String       `tfsdk:"url"`
	Status      types.String       `tfsdk:"status"`
	Title       types.String       `tfsdk:"title"`
	Content     types.String       `tfsdk:"content"`
	Description types.String       `tfsdk:"description"`
	Author      types.String       `tfsdk:"author"`
	PublishedAt types.String       `tfsdk:"published_at"`
	AcquiredAt  types.String       `tfsdk:"acquired_at"`
	Truncated   types.Bool         `tfsdk:"truncated"`
	TotalChars  types.Int64        `tfsdk:"total_chars"`
	Stale       types.Bool         `tfsdk:"stale"`
	Image       types.String       `tfsdk:"image"`
	Favicon     types.String       `tfsdk:"favicon"`
	Links       []FetchLinkModel   `tfsdk:"links"`
	Images      []SearchImageModel `tfsdk:"images"`
	Error       *FetchErrorModel   `tfsdk:"error"`
}

// FetchDataSourceModel describes the data.keenable_fetch schema model.
type FetchDataSourceModel struct {
	ID              types.String     `tfsdk:"id"`
	URLs            types.List       `tfsdk:"urls"`
	MaxChars        types.Int64      `tfsdk:"max_chars"`
	Prompt          types.String     `tfsdk:"prompt"`
	Links           types.Int64      `tfsdk:"links"`
	Images          types.Int64      `tfsdk:"images"`
	MaxAgeHours     types.Float64    `tfsdk:"max_age_hours"`
	FailOnPageError types.Bool       `tfsdk:"fail_on_page_error"`
	Status          types.String     `tfsdk:"status"`
	Results         []FetchPageModel `tfsdk:"results"`
}

// NewFetchDataSource constructs a new keenable_fetch data source.
func NewFetchDataSource() datasource.DataSource {
	return &FetchDataSource{}
}

func (d *FetchDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_fetch"
}

func (d *FetchDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "Fetches one or more public URLs as clean Markdown via Keenable (`/v1/fetch` up to 20 URLs with an API key, or `/v1/fetch/public` up to 10 URLs when keyless).",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				MarkdownDescription: "Unique fetch ID returned by Keenable (`fch_...`).",
				Computed:            true,
			},
			"urls": schema.ListAttribute{
				MarkdownDescription: "Public HTTP/HTTPS URLs to fetch (1 to 20 with an API key, 1 to 10 when keyless).",
				Required:            true,
				ElementType:         types.StringType,
				Validators: []validator.List{
					listvalidator.SizeBetween(1, 20),
					listvalidator.ValueStringsAre(stringvalidator.LengthAtLeast(1)),
				},
			},
			"max_chars": schema.Int64Attribute{
				MarkdownDescription: "Maximum characters of Markdown content returned per page.",
				Optional:            true,
				Validators: []validator.Int64{
					int64validator.AtLeast(1),
				},
			},
			"prompt": schema.StringAttribute{
				MarkdownDescription: "Optional extraction prompt; when set, each page's `content` is an LLM answer grounded in that page.",
				Optional:            true,
			},
			"links": schema.Int64Attribute{
				MarkdownDescription: "Return up to this many links extracted from each page (1 to 1,000).",
				Optional:            true,
				Validators: []validator.Int64{
					int64validator.Between(1, 1000),
				},
			},
			"images": schema.Int64Attribute{
				MarkdownDescription: "Return up to this many images extracted from each page (0 to 25).",
				Optional:            true,
				Validators: []validator.Int64{
					int64validator.Between(0, 25),
				},
			},
			"max_age_hours": schema.Float64Attribute{
				MarkdownDescription: "Cache freshness limit in hours: `0` forces a live fetch, `0` to `720` allows cached copies up to that age, and `-1` reads only stored copies without live fetching.",
				Optional:            true,
			},
			"fail_on_page_error": schema.BoolAttribute{
				MarkdownDescription: "When `true`, fail the Terraform read if any individual URL returns a per-page error. Defaults to `false`.",
				Optional:            true,
			},
			"status": schema.StringAttribute{
				MarkdownDescription: "Overall fetch outcome: `ok`, `partial`, or `failed`.",
				Computed:            true,
			},
			"results": schema.ListNestedAttribute{
				MarkdownDescription: "Fetched page entries, in the same order as `urls`.",
				Computed:            true,
				NestedObject: schema.NestedAttributeObject{
					Attributes: map[string]schema.Attribute{
						"id":           schema.StringAttribute{MarkdownDescription: "Unique result ID (`<fetch_id>.<index>`).", Computed: true},
						"url":          schema.StringAttribute{MarkdownDescription: "Requested URL.", Computed: true},
						"status":       schema.StringAttribute{MarkdownDescription: "Per-URL status (`ok`, `invalid_url`, `no_content`, or `failed`).", Computed: true},
						"title":        schema.StringAttribute{MarkdownDescription: "Extracted page title.", Computed: true},
						"content":      schema.StringAttribute{MarkdownDescription: "Extracted Markdown content or prompt answer.", Computed: true},
						"description":  schema.StringAttribute{MarkdownDescription: "Page meta description, if present.", Computed: true},
						"author":       schema.StringAttribute{MarkdownDescription: "Page author, if detected.", Computed: true},
						"published_at": schema.StringAttribute{MarkdownDescription: "ISO 8601 UTC publication timestamp, if known.", Computed: true},
						"acquired_at":  schema.StringAttribute{MarkdownDescription: "ISO 8601 UTC capture timestamp.", Computed: true},
						"truncated":    schema.BoolAttribute{MarkdownDescription: "True when content was truncated to `max_chars`.", Computed: true},
						"total_chars":  schema.Int64Attribute{MarkdownDescription: "Full extracted character count before truncation.", Computed: true},
						"stale":        schema.BoolAttribute{MarkdownDescription: "True when an older cached copy was served because live refresh failed.", Computed: true},
						"image":        schema.StringAttribute{MarkdownDescription: "Open Graph image URL, if present.", Computed: true},
						"favicon":      schema.StringAttribute{MarkdownDescription: "Page favicon URL, if present.", Computed: true},
						"links": schema.ListNestedAttribute{
							MarkdownDescription: "Links found on the page when `links` is set.",
							Computed:            true,
							NestedObject: schema.NestedAttributeObject{
								Attributes: map[string]schema.Attribute{
									"url":  schema.StringAttribute{MarkdownDescription: "Link target URL.", Computed: true},
									"text": schema.StringAttribute{MarkdownDescription: "Anchor text, if present.", Computed: true},
								},
							},
						},
						"images": schema.ListNestedAttribute{
							MarkdownDescription: "Images found on the page when `images` is set.",
							Computed:            true,
							NestedObject: schema.NestedAttributeObject{
								Attributes: map[string]schema.Attribute{
									"url": schema.StringAttribute{MarkdownDescription: "Image URL.", Computed: true},
									"alt": schema.StringAttribute{MarkdownDescription: "Image alt text, if present.", Computed: true},
								},
							},
						},
						"error": schema.SingleNestedAttribute{
							MarkdownDescription: "Error details if this URL could not be read, otherwise null.",
							Computed:            true,
							Attributes: map[string]schema.Attribute{
								"status":    schema.Int64Attribute{MarkdownDescription: "HTTP-like error status code.", Computed: true},
								"error":     schema.StringAttribute{MarkdownDescription: "Short error title.", Computed: true},
								"code":      schema.StringAttribute{MarkdownDescription: "Stable machine-readable error code (e.g. `target_paywalled`).", Computed: true},
								"type":      schema.StringAttribute{MarkdownDescription: "Error category.", Computed: true},
								"message":   schema.StringAttribute{MarkdownDescription: "Error explanation.", Computed: true},
								"fix":       schema.StringAttribute{MarkdownDescription: "Suggested remediation, if any.", Computed: true},
								"retryable": schema.BoolAttribute{MarkdownDescription: "Whether retrying the fetch may succeed.", Computed: true},
							},
						},
					},
				},
			},
		},
	}
}

func (d *FetchDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	if req.ProviderData == nil {
		return
	}
	c, ok := req.ProviderData.(*client.Client)
	if !ok {
		resp.Diagnostics.AddError(
			"Unexpected Data Source Configure Type",
			fmt.Sprintf("Expected *client.Client, got %T.", req.ProviderData),
		)
		return
	}
	d.client = c
}

func (d *FetchDataSource) ValidateConfig(ctx context.Context, req datasource.ValidateConfigRequest, resp *datasource.ValidateConfigResponse) {
	var config FetchDataSourceModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &config)...)
	if resp.Diagnostics.HasError() {
		return
	}

	if !config.MaxAgeHours.IsNull() && !config.MaxAgeHours.IsUnknown() {
		v := config.MaxAgeHours.ValueFloat64()
		if v != -1 && (v < 0 || v > 720) {
			resp.Diagnostics.AddAttributeError(
				path.Root("max_age_hours"),
				"Invalid max_age_hours Value",
				"max_age_hours must be -1 (cache only) or between 0 and 720.",
			)
		}
	}
}

func (d *FetchDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var config FetchDataSourceModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &config)...)
	if resp.Diagnostics.HasError() {
		return
	}

	var urls []string
	resp.Diagnostics.Append(config.URLs.ElementsAs(ctx, &urls, false)...)
	if resp.Diagnostics.HasError() {
		return
	}

	if d.client.Keyless() && len(urls) > 10 {
		resp.Diagnostics.AddAttributeError(
			path.Root("urls"),
			"Keyless Fetch URL Limit Exceeded",
			fmt.Sprintf("Keyless fetch accepts at most 10 URLs (got %d). Configure api_key or KEENABLE_API_KEY to fetch up to 20 URLs per call.", len(urls)),
		)
		return
	}

	opts := &keenable.FetchOptions{}
	if !config.MaxChars.IsNull() {
		opts.MaxChars = int(config.MaxChars.ValueInt64())
	}
	if !config.Prompt.IsNull() {
		opts.Prompt = config.Prompt.ValueString()
	}
	if !config.Links.IsNull() {
		opts.Links = int(config.Links.ValueInt64())
	}
	if !config.Images.IsNull() {
		v := int(config.Images.ValueInt64())
		opts.Images = &v
	}
	if !config.MaxAgeHours.IsNull() {
		v := config.MaxAgeHours.ValueFloat64()
		opts.MaxAgeHours = &v
	}

	res, err := d.client.SDK.FetchWithOptions(ctx, urls, opts)
	if err != nil {
		addAPIError(&resp.Diagnostics, "Unable to Execute Keenable Fetch", err)
		return
	}

	failOnPageError := !config.FailOnPageError.IsNull() && config.FailOnPageError.ValueBool()
	results := make([]FetchPageModel, 0, len(res.Results))
	for _, page := range res.Results {
		links := make([]FetchLinkModel, 0, len(page.Links))
		for _, l := range page.Links {
			links = append(links, FetchLinkModel{
				URL:  types.StringValue(l.URL),
				Text: stringPtrOrNull(l.Text),
			})
		}

		imgs := make([]SearchImageModel, 0, len(page.Images))
		for _, img := range page.Images {
			imgs = append(imgs, SearchImageModel{
				URL: types.StringValue(img.URL),
				Alt: stringPtrOrNull(img.Alt),
			})
		}

		var pageErr *FetchErrorModel
		if page.Error != nil {
			pageErr = &FetchErrorModel{
				Status:    types.Int64Value(int64(page.Error.Status)),
				Error:     stringOrNull(page.Error.Error),
				Code:      stringOrNull(page.Error.Code),
				Type:      stringOrNull(page.Error.Type),
				Message:   stringOrNull(page.Error.Message),
				Fix:       stringOrNull(page.Error.Fix),
				Retryable: boolPtrOrNull(page.Error.Retryable),
			}
			if failOnPageError {
				resp.Diagnostics.AddError(
					fmt.Sprintf("Keenable Fetch Failed for %s", page.URL),
					fmt.Sprintf("status=%d code=%s message=%s", page.Error.Status, page.Error.Code, page.Error.Message),
				)
			}
		}

		results = append(results, FetchPageModel{
			ID:          stringOrNull(page.ID),
			URL:         types.StringValue(page.URL),
			Status:      stringOrNull(page.Status),
			Title:       stringOrNull(page.Title),
			Content:     stringOrNull(page.Content),
			Description: stringPtrOrNull(page.Description),
			Author:      stringPtrOrNull(page.Author),
			PublishedAt: stringPtrOrNull(page.PublishedAt),
			AcquiredAt:  stringPtrOrNull(page.AcquiredAt),
			Truncated:   boolPtrOrNull(page.Truncated),
			TotalChars:  intPtrOrNull(page.TotalChars),
			Stale:       boolPtrOrNull(page.Stale),
			Image:       stringPtrOrNull(page.Image),
			Favicon:     stringPtrOrNull(page.Favicon),
			Links:       links,
			Images:      imgs,
			Error:       pageErr,
		})
	}

	if resp.Diagnostics.HasError() {
		return
	}

	config.ID = stringOrNull(res.ID)
	config.Status = stringOrNull(res.Status)
	config.Results = results

	resp.Diagnostics.Append(resp.State.Set(ctx, &config)...)
}
