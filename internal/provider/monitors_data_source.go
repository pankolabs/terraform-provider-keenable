// Copyright (c) Saul O'Driscoll
// SPDX-License-Identifier: MPL-2.0

package provider

import (
	"context"
	"fmt"

	"github.com/hashicorp/terraform-plugin-framework-timetypes/timetypes"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	keenable "github.com/keenableai/keenable-sdk/go"

	"github.com/pankolabs/terraform-provider-keenable/internal/client"
)

var (
	_ datasource.DataSource              = &MonitorsDataSource{}
	_ datasource.DataSourceWithConfigure = &MonitorsDataSource{}
)

// MonitorsDataSource lists Keenable Live Monitors with optional filters.
type MonitorsDataSource struct {
	client *client.Client
}

// MonitorsDataSourceModel describes the data.keenable_monitors schema model.
type MonitorsDataSourceModel struct {
	Status   types.String          `tfsdk:"status"`
	Name     types.String          `tfsdk:"name"`
	Metadata types.Map             `tfsdk:"metadata"`
	Monitors []MonitorSummaryModel `tfsdk:"monitors"`
}

// NewMonitorsDataSource constructs a new keenable_monitors data source.
func NewMonitorsDataSource() datasource.DataSource {
	return &MonitorsDataSource{}
}

func (d *MonitorsDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_monitors"
}

func (d *MonitorsDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "Lists Keenable Live Monitors (`/v2/monitors`), automatically following pagination cursors. Requires an API key.",
		Attributes: map[string]schema.Attribute{
			"status": schema.StringAttribute{
				MarkdownDescription: "Optional status filter: `active`, `paused`, or `deleted`. When omitted, returns active and paused monitors.",
				Optional:            true,
				Validators: []validator.String{
					stringvalidator.OneOf("active", "paused", "deleted"),
				},
			},
			"name": schema.StringAttribute{
				MarkdownDescription: "Optional substring filter matched against monitor names.",
				Optional:            true,
			},
			"metadata": schema.MapAttribute{
				MarkdownDescription: "Optional key-value metadata filter; only monitors matching all pairs are returned.",
				Optional:            true,
				ElementType:         types.StringType,
			},
			"monitors": schema.ListNestedAttribute{
				MarkdownDescription: "Matching Live Monitors, newest first.",
				Computed:            true,
				NestedObject: schema.NestedAttributeObject{
					Attributes: map[string]schema.Attribute{
						"id":                 schema.StringAttribute{MarkdownDescription: "Monitor ID.", Computed: true},
						"name":               schema.StringAttribute{MarkdownDescription: "Display name.", Computed: true},
						"status":             schema.StringAttribute{MarkdownDescription: "Status (`active`, `paused`, or `deleted`).", Computed: true},
						"paused_reason":      schema.StringAttribute{MarkdownDescription: "Reason paused, if any.", Computed: true},
						"search":             monitorSearchDataSourceSchema(),
						"schedule":           monitorScheduleDataSourceSchema(),
						"webhook":            monitorWebhookDataSourceSchema(),
						"max_results":        schema.Int64Attribute{MarkdownDescription: "Maximum results per delivery, or null when unlimited.", Computed: true},
						"no_result_limit":    schema.BoolAttribute{MarkdownDescription: "True when the monitor has no per-delivery result cap.", Computed: true},
						"snippet_max_length": schema.Int64Attribute{MarkdownDescription: "Maximum characters per result snippet.", Computed: true},
						"min_importance":     schema.StringAttribute{MarkdownDescription: "Minimum importance threshold.", Computed: true},
						"deduplicate":        schema.BoolAttribute{MarkdownDescription: "Whether duplicate story coverage is suppressed.", Computed: true},
						"metadata":           schema.MapAttribute{MarkdownDescription: "Custom key-value metadata tags.", Computed: true, ElementType: types.StringType},
						"created_at":         schema.StringAttribute{MarkdownDescription: "RFC 3339 creation timestamp.", CustomType: timetypes.RFC3339Type{}, Computed: true},
						"updated_at":         schema.StringAttribute{MarkdownDescription: "RFC 3339 last-update timestamp.", CustomType: timetypes.RFC3339Type{}, Computed: true},
						"last_delivery_at":   schema.StringAttribute{MarkdownDescription: "RFC 3339 timestamp of the last delivery.", CustomType: timetypes.RFC3339Type{}, Computed: true},
						"next_delivery_at":   schema.StringAttribute{MarkdownDescription: "RFC 3339 timestamp of the next scheduled delivery.", CustomType: timetypes.RFC3339Type{}, Computed: true},
						"deleted_at":         schema.StringAttribute{MarkdownDescription: "RFC 3339 soft-delete timestamp (only when `status = \"deleted\"`).", CustomType: timetypes.RFC3339Type{}, Computed: true},
						"restorable_until":   schema.StringAttribute{MarkdownDescription: "RFC 3339 deadline to restore a deleted monitor.", CustomType: timetypes.RFC3339Type{}, Computed: true},
					},
				},
			},
		},
	}
}

func (d *MonitorsDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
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

func (d *MonitorsDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	if !requireAPIKey(&resp.Diagnostics, "data.keenable_monitors", d.client.Keyless()) {
		return
	}

	var config MonitorsDataSourceModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &config)...)
	if resp.Diagnostics.HasError() {
		return
	}

	params := &keenable.MonitorListParams{}
	if !config.Status.IsNull() {
		params.Status = config.Status.ValueString()
	}
	if !config.Name.IsNull() {
		params.Name = config.Name.ValueString()
	}
	if !config.Metadata.IsNull() {
		var meta map[string]string
		resp.Diagnostics.Append(config.Metadata.ElementsAs(ctx, &meta, false)...)
		if resp.Diagnostics.HasError() {
			return
		}
		params.Metadata = meta
	}

	iter := d.client.SDK.Monitors.ListAll(ctx, params)
	monitors := []MonitorSummaryModel{}
	for iter.Next() {
		m := iter.Monitor()
		if m != nil {
			monitors = append(monitors, monitorSummaryFromAPI(ctx, m, &resp.Diagnostics))
		}
	}
	if err := iter.Err(); err != nil {
		addAPIError(&resp.Diagnostics, "Unable to List Keenable Monitors", err)
		return
	}
	if resp.Diagnostics.HasError() {
		return
	}

	config.Monitors = monitors
	resp.Diagnostics.Append(resp.State.Set(ctx, &config)...)
}
