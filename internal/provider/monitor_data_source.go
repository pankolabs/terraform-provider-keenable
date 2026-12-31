// Copyright (c) Saul O'Driscoll
// SPDX-License-Identifier: MPL-2.0

package provider

import (
	"context"
	"fmt"

	"github.com/hashicorp/terraform-plugin-framework-timetypes/timetypes"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/types"
	keenable "github.com/keenableai/keenable-sdk/go"

	"github.com/pankolabs/terraform-provider-keenable/internal/client"
)

var (
	_ datasource.DataSource              = &MonitorDataSource{}
	_ datasource.DataSourceWithConfigure = &MonitorDataSource{}
)

// MonitorDataSource reads a single Keenable Live Monitor by ID.
type MonitorDataSource struct {
	client *client.Client
}

// MonitorDataSourceModel describes the data.keenable_monitor schema model.
type MonitorDataSourceModel struct {
	ID               types.String             `tfsdk:"id"`
	IncludeActivity  types.Bool               `tfsdk:"include_activity"`
	Name             types.String             `tfsdk:"name"`
	Status           types.String             `tfsdk:"status"`
	PausedReason     types.String             `tfsdk:"paused_reason"`
	Search           *MonitorSearchModel      `tfsdk:"search"`
	Schedule         *MonitorScheduleModel    `tfsdk:"schedule"`
	Webhook          *MonitorWebhookReadModel `tfsdk:"webhook"`
	MaxResults       types.Int64              `tfsdk:"max_results"`
	NoResultLimit    types.Bool               `tfsdk:"no_result_limit"`
	SnippetMaxLength types.Int64              `tfsdk:"snippet_max_length"`
	MinImportance    types.String             `tfsdk:"min_importance"`
	Deduplicate      types.Bool               `tfsdk:"deduplicate"`
	Metadata         types.Map                `tfsdk:"metadata"`
	CreatedAt        timetypes.RFC3339        `tfsdk:"created_at"`
	UpdatedAt        timetypes.RFC3339        `tfsdk:"updated_at"`
	LastDeliveryAt   timetypes.RFC3339        `tfsdk:"last_delivery_at"`
	NextDeliveryAt   timetypes.RFC3339        `tfsdk:"next_delivery_at"`
	Activity         *MonitorActivityModel    `tfsdk:"activity"`
}

// NewMonitorDataSource constructs a new keenable_monitor data source.
func NewMonitorDataSource() datasource.DataSource {
	return &MonitorDataSource{}
}

func (d *MonitorDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_monitor"
}

func (d *MonitorDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "Reads a single Keenable Live Monitor (`/v2/monitors/{id}`). Requires an API key.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				MarkdownDescription: "Monitor ID to look up.",
				Required:            true,
			},
			"include_activity": schema.BoolAttribute{
				MarkdownDescription: "When `true`, requests 7-day summary counts and 14-day daily delivery and spend breakdown.",
				Optional:            true,
			},
			"name": schema.StringAttribute{
				MarkdownDescription: "Display name of the monitor.",
				Computed:            true,
			},
			"status": schema.StringAttribute{
				MarkdownDescription: "Monitor status (`active` or `paused`).",
				Computed:            true,
			},
			"paused_reason": schema.StringAttribute{
				MarkdownDescription: "Reason the monitor is paused, or null when active.",
				Computed:            true,
			},
			"search":             monitorSearchDataSourceSchema(),
			"schedule":           monitorScheduleDataSourceSchema(),
			"webhook":            monitorWebhookDataSourceSchema(),
			"max_results":        schema.Int64Attribute{MarkdownDescription: "Maximum results per delivery, or null when unlimited.", Computed: true},
			"no_result_limit":    schema.BoolAttribute{MarkdownDescription: "True when the monitor has no per-delivery result cap.", Computed: true},
			"snippet_max_length": schema.Int64Attribute{MarkdownDescription: "Maximum characters per result snippet, or null for server default.", Computed: true},
			"min_importance":     schema.StringAttribute{MarkdownDescription: "Minimum importance threshold (`regular`, `notable`, or `major`).", Computed: true},
			"deduplicate":        schema.BoolAttribute{MarkdownDescription: "Whether duplicate coverage of the same story is suppressed.", Computed: true},
			"metadata":           schema.MapAttribute{MarkdownDescription: "Custom key-value tags attached to the monitor.", Computed: true, ElementType: types.StringType},
			"created_at":         schema.StringAttribute{MarkdownDescription: "RFC 3339 creation timestamp.", CustomType: timetypes.RFC3339Type{}, Computed: true},
			"updated_at":         schema.StringAttribute{MarkdownDescription: "RFC 3339 last-update timestamp.", CustomType: timetypes.RFC3339Type{}, Computed: true},
			"last_delivery_at":   schema.StringAttribute{MarkdownDescription: "RFC 3339 timestamp of the last delivery.", CustomType: timetypes.RFC3339Type{}, Computed: true},
			"next_delivery_at":   schema.StringAttribute{MarkdownDescription: "RFC 3339 timestamp of the next scheduled delivery.", CustomType: timetypes.RFC3339Type{}, Computed: true},
			"activity": schema.SingleNestedAttribute{
				MarkdownDescription: "7-day delivery summary and 14-day daily breakdown. Populated only when `include_activity = true`.",
				Computed:            true,
				Attributes: map[string]schema.Attribute{
					"active":        schema.Int64Attribute{MarkdownDescription: "1 if active, 0 otherwise.", Computed: true},
					"empty":         schema.Int64Attribute{MarkdownDescription: "Deliveries with no results in the past 7 days.", Computed: true},
					"with_matches":  schema.Int64Attribute{MarkdownDescription: "Deliveries with at least one result in the past 7 days.", Computed: true},
					"by_importance": schema.MapAttribute{MarkdownDescription: "Delivered result count by importance level.", Computed: true, ElementType: types.Int64Type},
					"days": schema.ListNestedAttribute{
						MarkdownDescription: "Last 14 UTC days of deliveries, results, and spend, oldest first.",
						Computed:            true,
						NestedObject: schema.NestedAttributeObject{
							Attributes: map[string]schema.Attribute{
								"date":       schema.StringAttribute{MarkdownDescription: "UTC date (`YYYY-MM-DD`).", Computed: true},
								"deliveries": schema.Int64Attribute{MarkdownDescription: "Total deliveries that day.", Computed: true},
								"results":    schema.Int64Attribute{MarkdownDescription: "Total results delivered that day.", Computed: true},
								"spend":      moneyDataSourceSchema("Total delivery cost for that day."),
							},
						},
					},
				},
			},
		},
	}
}

func (d *MonitorDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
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

func (d *MonitorDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	if !requireAPIKey(&resp.Diagnostics, "data.keenable_monitor", d.client.Keyless()) {
		return
	}

	var config MonitorDataSourceModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &config)...)
	if resp.Diagnostics.HasError() {
		return
	}

	includeActivity := !config.IncludeActivity.IsNull() && config.IncludeActivity.ValueBool()

	var (
		m   *keenable.LiveMonitor
		err error
	)
	if includeActivity {
		m, err = d.client.SDK.Monitors.GetWithOptions(ctx, config.ID.ValueString(), &keenable.LiveGetParams{
			Activity: true,
		})
	} else {
		m, err = d.client.SDK.Monitors.Get(ctx, config.ID.ValueString(), nil)
	}
	if err != nil {
		addAPIError(&resp.Diagnostics, "Unable to Read Keenable Monitor", err)
		return
	}

	summary := monitorSummaryFromAPI(ctx, m, &resp.Diagnostics)
	config.ID = summary.ID
	config.Name = summary.Name
	config.Status = summary.Status
	config.PausedReason = summary.PausedReason
	config.Search = summary.Search
	config.Schedule = summary.Schedule
	config.Webhook = summary.Webhook
	config.MaxResults = summary.MaxResults
	config.NoResultLimit = summary.NoResultLimit
	config.SnippetMaxLength = summary.SnippetMaxLength
	config.MinImportance = summary.MinImportance
	config.Deduplicate = summary.Deduplicate
	config.Metadata = summary.Metadata
	config.CreatedAt = summary.CreatedAt
	config.UpdatedAt = summary.UpdatedAt
	config.LastDeliveryAt = summary.LastDeliveryAt
	config.NextDeliveryAt = summary.NextDeliveryAt
	config.Activity = monitorActivityFromAPI(ctx, m.Activity, &resp.Diagnostics)

	if resp.Diagnostics.HasError() {
		return
	}

	resp.Diagnostics.Append(resp.State.Set(ctx, &config)...)
}

func monitorSearchDataSourceSchema() schema.SingleNestedAttribute {
	return schema.SingleNestedAttribute{
		MarkdownDescription: "Standing query evaluated by the monitor.",
		Computed:            true,
		Attributes: map[string]schema.Attribute{
			"query":           schema.StringAttribute{MarkdownDescription: "Search query text.", Computed: true},
			"objective":       schema.StringAttribute{MarkdownDescription: "Relevance objective, if set.", Computed: true},
			"exclude_domains": schema.SetAttribute{MarkdownDescription: "Excluded hosts or public suffixes.", Computed: true, ElementType: types.StringType},
			"moderation":      schema.StringAttribute{MarkdownDescription: "Moderation level (`moderate` or `strict`).", Computed: true},
		},
	}
}

func monitorScheduleDataSourceSchema() schema.SingleNestedAttribute {
	return schema.SingleNestedAttribute{
		MarkdownDescription: "Delivery schedule of the monitor.",
		Computed:            true,
		Attributes: map[string]schema.Attribute{
			"live":     schema.BoolAttribute{MarkdownDescription: "True when delivering results live as found.", Computed: true},
			"interval": schema.StringAttribute{MarkdownDescription: "Fixed delivery interval, if interval-scheduled.", Computed: true},
			"cron":     schema.StringAttribute{MarkdownDescription: "5-field cron expression, if cron-scheduled.", Computed: true},
			"timezone": schema.StringAttribute{MarkdownDescription: "IANA timezone for cron schedule.", Computed: true},
		},
	}
}

func monitorWebhookDataSourceSchema() schema.SingleNestedAttribute {
	return schema.SingleNestedAttribute{
		MarkdownDescription: "Webhook destination, or null when polling only.",
		Computed:            true,
		Attributes: map[string]schema.Attribute{
			"url":    schema.StringAttribute{MarkdownDescription: "Webhook HTTPS URL.", Computed: true},
			"events": schema.SetAttribute{MarkdownDescription: "Subscribed webhook event types.", Computed: true, ElementType: types.StringType},
		},
	}
}

func moneyDataSourceSchema(description string) schema.SingleNestedAttribute {
	return schema.SingleNestedAttribute{
		MarkdownDescription: description,
		Computed:            true,
		Attributes: map[string]schema.Attribute{
			"amount":         schema.Float64Attribute{MarkdownDescription: "Numeric amount in the currency's major unit.", Computed: true},
			"amount_decimal": schema.StringAttribute{MarkdownDescription: "Exact decimal string representation (use for precise arithmetic).", Computed: true},
			"currency":       schema.StringAttribute{MarkdownDescription: "Lowercase ISO 4217 currency code (e.g. `usd`).", Computed: true},
		},
	}
}
