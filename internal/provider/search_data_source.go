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
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	keenable "github.com/keenableai/keenable-sdk/go"

	"github.com/pankolabs/terraform-provider-keenable/internal/client"
)

var (
	_ datasource.DataSource              = &SearchDataSource{}
	_ datasource.DataSourceWithConfigure = &SearchDataSource{}
)

// SearchDataSource runs a Keenable web search (/v1/search or /v1/search/public).
type SearchDataSource struct {
	client *client.Client
}

// SearchImageModel maps an image returned on a search or fetch result.
type SearchImageModel struct {
	URL types.String `tfsdk:"url"`
	Alt types.String `tfsdk:"alt"`
}

// SearchResultModel maps a single search result entry.
type SearchResultModel struct {
	ID          types.String       `tfsdk:"id"`
	Title       types.String       `tfsdk:"title"`
	URL         types.String       `tfsdk:"url"`
	Snippet     types.String       `tfsdk:"snippet"`
	PublishedAt types.String       `tfsdk:"published_at"`
	AcquiredAt  types.String       `tfsdk:"acquired_at"`
	Image       types.String       `tfsdk:"image"`
	Favicon     types.String       `tfsdk:"favicon"`
	Images      []SearchImageModel `tfsdk:"images"`
}

// SearchWarningModel maps a warning emitted by the Keenable search API.
type SearchWarningModel struct {
	Code    types.String `tfsdk:"code"`
	Path    types.String `tfsdk:"path"`
	Message types.String `tfsdk:"message"`
}

// SearchDataSourceModel describes the data.keenable_search schema model.
type SearchDataSourceModel struct {
	ID               types.String         `tfsdk:"id"`
	Query            types.String         `tfsdk:"query"`
	Mode             types.String         `tfsdk:"mode"`
	ModeUsed         types.String         `tfsdk:"mode_used"`
	Site             types.String         `tfsdk:"site"`
	ExcludeDomains   types.List           `tfsdk:"exclude_domains"`
	PublishedAfter   types.String         `tfsdk:"published_after"`
	PublishedBefore  types.String         `tfsdk:"published_before"`
	AcquiredAfter    types.String         `tfsdk:"acquired_after"`
	AcquiredBefore   types.String         `tfsdk:"acquired_before"`
	QueryTime        types.String         `tfsdk:"query_time"`
	Objective        types.String         `tfsdk:"objective"`
	MaxResults       types.Int64          `tfsdk:"max_results"`
	SnippetMaxLength types.Int64          `tfsdk:"snippet_max_length"`
	MaxImages        types.Int64          `tfsdk:"max_images"`
	DisableCards     types.Bool           `tfsdk:"disable_cards"`
	Moderation       types.String         `tfsdk:"moderation"`
	Results          []SearchResultModel  `tfsdk:"results"`
	Warnings         []SearchWarningModel `tfsdk:"warnings"`
}

// NewSearchDataSource constructs a new keenable_search data source.
func NewSearchDataSource() datasource.DataSource {
	return &SearchDataSource{}
}

func (d *SearchDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_search"
}

func (d *SearchDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "Executes a web search against Keenable (`/v1/search` with an API key, or `/v1/search/public` when keyless).",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				MarkdownDescription: "Unique search ID returned by Keenable (`srh_...`).",
				Computed:            true,
			},
			"query": schema.StringAttribute{
				MarkdownDescription: "Plain-language search query.",
				Required:            true,
				Validators: []validator.String{
					stringvalidator.LengthAtLeast(1),
				},
			},
			"mode": schema.StringAttribute{
				MarkdownDescription: "Search mode: `pro` (deeper retrieval) or `realtime` (lowest latency). Omit to use the organization default.",
				Optional:            true,
				Validators: []validator.String{
					stringvalidator.OneOf("pro", "realtime"),
				},
			},
			"mode_used": schema.StringAttribute{
				MarkdownDescription: "Actual search mode that served the request.",
				Computed:            true,
			},
			"site": schema.StringAttribute{
				MarkdownDescription: "Restrict results to a single domain or domain/path prefix (e.g. `arxiv.org` or `github.com/hashicorp`).",
				Optional:            true,
			},
			"exclude_domains": schema.ListAttribute{
				MarkdownDescription: "Hosts or public suffixes (e.g. `.gov`) to exclude from results (up to 2,000 entries).",
				Optional:            true,
				ElementType:         types.StringType,
				Validators: []validator.List{
					listvalidator.SizeAtMost(2000),
				},
			},
			"published_after": schema.StringAttribute{
				MarkdownDescription: "Include pages published at or after this date (`YYYY-MM-DD`, ISO 8601, or relative offset such as `7d`).",
				Optional:            true,
			},
			"published_before": schema.StringAttribute{
				MarkdownDescription: "Include pages published at or before this date (`YYYY-MM-DD`, ISO 8601, or relative offset).",
				Optional:            true,
			},
			"acquired_after": schema.StringAttribute{
				MarkdownDescription: "Include pages indexed at or after this date (`YYYY-MM-DD`, ISO 8601, or relative offset).",
				Optional:            true,
			},
			"acquired_before": schema.StringAttribute{
				MarkdownDescription: "Include pages indexed at or before this date (`YYYY-MM-DD`, ISO 8601, or relative offset).",
				Optional:            true,
			},
			"query_time": schema.StringAttribute{
				MarkdownDescription: "Time Machine cutoff: search the index as it stood at this timestamp (`YYYY-MM-DD`, ISO 8601, or relative offset).",
				Optional:            true,
			},
			"objective": schema.StringAttribute{
				MarkdownDescription: "Optional ranking objective (up to 1,000 characters) describing what makes a result relevant.",
				Optional:            true,
				Validators: []validator.String{
					stringvalidator.LengthAtMost(1000),
				},
			},
			"max_results": schema.Int64Attribute{
				MarkdownDescription: "Maximum number of results to return (1 to 50). Defaults to 10.",
				Optional:            true,
				Validators: []validator.Int64{
					int64validator.Between(1, 50),
				},
			},
			"snippet_max_length": schema.Int64Attribute{
				MarkdownDescription: "Maximum characters per result snippet (0 to 10,000).",
				Optional:            true,
				Validators: []validator.Int64{
					int64validator.Between(0, 10000),
				},
			},
			"max_images": schema.Int64Attribute{
				MarkdownDescription: "Maximum images to return per result (0 to 25).",
				Optional:            true,
				Validators: []validator.Int64{
					int64validator.Between(0, 25),
				},
			},
			"disable_cards": schema.BoolAttribute{
				MarkdownDescription: "When `true`, return only standard web pages without Keenable answer cards.",
				Optional:            true,
			},
			"moderation": schema.StringAttribute{
				MarkdownDescription: "Safety moderation filter: `moderate` or `strict`.",
				Optional:            true,
				Validators: []validator.String{
					stringvalidator.OneOf("moderate", "strict"),
				},
			},
			"results": schema.ListNestedAttribute{
				MarkdownDescription: "Ranked search results, most relevant first.",
				Computed:            true,
				NestedObject: schema.NestedAttributeObject{
					Attributes: map[string]schema.Attribute{
						"id":           schema.StringAttribute{MarkdownDescription: "Unique result ID (`<search_id>.<rank>`).", Computed: true},
						"title":        schema.StringAttribute{MarkdownDescription: "Page title.", Computed: true},
						"url":          schema.StringAttribute{MarkdownDescription: "Page URL.", Computed: true},
						"snippet":      schema.StringAttribute{MarkdownDescription: "Query-relevant page excerpt.", Computed: true},
						"published_at": schema.StringAttribute{MarkdownDescription: "ISO 8601 UTC publication timestamp, or null when unknown.", Computed: true},
						"acquired_at":  schema.StringAttribute{MarkdownDescription: "ISO 8601 UTC timestamp when Keenable indexed the page.", Computed: true},
						"image":        schema.StringAttribute{MarkdownDescription: "Page Open Graph image URL, if present.", Computed: true},
						"favicon":      schema.StringAttribute{MarkdownDescription: "Page favicon URL, if present.", Computed: true},
						"images": schema.ListNestedAttribute{
							MarkdownDescription: "Page images returned when `max_images` is set.",
							Computed:            true,
							NestedObject: schema.NestedAttributeObject{
								Attributes: map[string]schema.Attribute{
									"url": schema.StringAttribute{MarkdownDescription: "Image URL.", Computed: true},
									"alt": schema.StringAttribute{MarkdownDescription: "Image alt text, if present.", Computed: true},
								},
							},
						},
					},
				},
			},
			"warnings": schema.ListNestedAttribute{
				MarkdownDescription: "Non-fatal API warnings (such as deprecated parameters).",
				Computed:            true,
				NestedObject: schema.NestedAttributeObject{
					Attributes: map[string]schema.Attribute{
						"code":    schema.StringAttribute{MarkdownDescription: "Machine-readable warning code.", Computed: true},
						"path":    schema.StringAttribute{MarkdownDescription: "JSON pointer to the affected parameter.", Computed: true},
						"message": schema.StringAttribute{MarkdownDescription: "Human-readable guidance.", Computed: true},
					},
				},
			},
		},
	}
}

func (d *SearchDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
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

func (d *SearchDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var config SearchDataSourceModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &config)...)
	if resp.Diagnostics.HasError() {
		return
	}

	opts := &keenable.SearchOptions{}
	if !config.Mode.IsNull() {
		opts.Mode = config.Mode.ValueString()
	}
	if !config.Site.IsNull() {
		opts.Site = config.Site.ValueString()
	}
	if !config.ExcludeDomains.IsNull() {
		var domains []string
		resp.Diagnostics.Append(config.ExcludeDomains.ElementsAs(ctx, &domains, false)...)
		if resp.Diagnostics.HasError() {
			return
		}
		opts.ExcludeDomains = domains
	}
	if !config.PublishedAfter.IsNull() {
		opts.PublishedAfter = config.PublishedAfter.ValueString()
	}
	if !config.PublishedBefore.IsNull() {
		opts.PublishedBefore = config.PublishedBefore.ValueString()
	}
	if !config.AcquiredAfter.IsNull() {
		opts.AcquiredAfter = config.AcquiredAfter.ValueString()
	}
	if !config.AcquiredBefore.IsNull() {
		opts.AcquiredBefore = config.AcquiredBefore.ValueString()
	}
	if !config.QueryTime.IsNull() {
		opts.QueryTime = config.QueryTime.ValueString()
	}
	if !config.Objective.IsNull() {
		opts.Objective = config.Objective.ValueString()
	}
	if !config.MaxResults.IsNull() {
		opts.MaxResults = int(config.MaxResults.ValueInt64())
	}
	if !config.SnippetMaxLength.IsNull() {
		v := int(config.SnippetMaxLength.ValueInt64())
		opts.SnippetMaxLength = &v
	}
	if !config.MaxImages.IsNull() {
		v := int(config.MaxImages.ValueInt64())
		opts.MaxImages = &v
	}
	if !config.DisableCards.IsNull() {
		opts.DisableCards = config.DisableCards.ValueBool()
	}
	if !config.Moderation.IsNull() {
		opts.Moderation = config.Moderation.ValueString()
	}

	res, err := d.client.SDK.Search(ctx, config.Query.ValueString(), opts)
	if err != nil {
		addAPIError(&resp.Diagnostics, "Unable to Execute Keenable Search", err)
		return
	}

	config.ID = stringOrNull(res.ID)
	config.ModeUsed = stringPtrOrNull(res.Mode)

	results := make([]SearchResultModel, 0, len(res.Results))
	for _, item := range res.Results {
		imgs := make([]SearchImageModel, 0, len(item.Images))
		for _, img := range item.Images {
			imgs = append(imgs, SearchImageModel{
				URL: types.StringValue(img.URL),
				Alt: stringPtrOrNull(img.Alt),
			})
		}
		results = append(results, SearchResultModel{
			ID:          stringOrNull(item.ID),
			Title:       types.StringValue(item.Title),
			URL:         types.StringValue(item.URL),
			Snippet:     stringOrNull(item.Snippet),
			PublishedAt: stringPtrOrNull(item.PublishedAt),
			AcquiredAt:  stringPtrOrNull(item.AcquiredAt),
			Image:       stringPtrOrNull(item.Image),
			Favicon:     stringPtrOrNull(item.Favicon),
			Images:      imgs,
		})
	}
	config.Results = results

	warnings := make([]SearchWarningModel, 0, len(res.Warnings))
	for _, w := range res.Warnings {
		warnings = append(warnings, SearchWarningModel{
			Code:    types.StringValue(w.Code),
			Path:    stringOrNull(w.Path),
			Message: types.StringValue(w.Message),
		})
	}
	config.Warnings = warnings

	resp.Diagnostics.Append(resp.State.Set(ctx, &config)...)
}
