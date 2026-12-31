// Copyright (c) Saul O'Driscoll
// SPDX-License-Identifier: MPL-2.0

package provider

import (
	"context"
	"fmt"
	"regexp"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework-timetypes/timetypes"
	"github.com/hashicorp/terraform-plugin-framework-validators/int64validator"
	"github.com/hashicorp/terraform-plugin-framework-validators/mapvalidator"
	"github.com/hashicorp/terraform-plugin-framework-validators/setvalidator"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/booldefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/setdefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringdefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-framework/types/basetypes"
	"github.com/hashicorp/terraform-plugin-log/tflog"
	keenable "github.com/keenableai/keenable-sdk/go"

	"github.com/pankolabs/terraform-provider-keenable/internal/client"
)

var (
	_ resource.Resource                   = &MonitorResource{}
	_ resource.ResourceWithConfigure      = &MonitorResource{}
	_ resource.ResourceWithImportState    = &MonitorResource{}
	_ resource.ResourceWithValidateConfig = &MonitorResource{}
	_ resource.ResourceWithModifyPlan     = &MonitorResource{}
)

var (
	intervalRegex = regexp.MustCompile(`^[1-9][0-9]*[mhdw]$`)
	httpsURLRegex = regexp.MustCompile(`^https://[^\s]+$`)

	validWebhookEvents = []string{
		"monitor.delivered",
		"monitor.created",
		"monitor.updated",
		"monitor.deleted",
		"monitor.restored",
		"monitor.paused",
		"monitor.resumed",
	}

	forbiddenWebhookHeaders = map[string]struct{}{
		"host":              {},
		"content-type":      {},
		"content-length":    {},
		"connection":        {},
		"keep-alive":        {},
		"te":                {},
		"trailer":           {},
		"transfer-encoding": {},
		"upgrade":           {},
	}
)

// MonitorResource manages a Keenable Live Monitor (Monitors v2).
type MonitorResource struct {
	client *client.Client
}

// MonitorResourceModel describes the Terraform state of keenable_monitor.
// Nested objects use types.Object so Terraform Plugin Framework can represent
// unknown values during planning without conversion failures.
type MonitorResourceModel struct {
	ID               types.String      `tfsdk:"id"`
	Name             types.String      `tfsdk:"name"`
	Status           types.String      `tfsdk:"status"`
	PausedReason     types.String      `tfsdk:"paused_reason"`
	Search           types.Object      `tfsdk:"search"`
	Schedule         types.Object      `tfsdk:"schedule"`
	Webhook          types.Object      `tfsdk:"webhook"`
	MaxResults       types.Int64       `tfsdk:"max_results"`
	NoResultLimit    types.Bool        `tfsdk:"no_result_limit"`
	SnippetMaxLength types.Int64       `tfsdk:"snippet_max_length"`
	MinImportance    types.String      `tfsdk:"min_importance"`
	Deduplicate      types.Bool        `tfsdk:"deduplicate"`
	Metadata         types.Map         `tfsdk:"metadata"`
	CreatedAt        timetypes.RFC3339 `tfsdk:"created_at"`
	UpdatedAt        timetypes.RFC3339 `tfsdk:"updated_at"`
	LastDeliveryAt   timetypes.RFC3339 `tfsdk:"last_delivery_at"`
	NextDeliveryAt   timetypes.RFC3339 `tfsdk:"next_delivery_at"`
}

// NewMonitorResource constructs a new keenable_monitor resource.
func NewMonitorResource() resource.Resource {
	return &MonitorResource{}
}

func (r *MonitorResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_monitor"
}

func (r *MonitorResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "Manages a Keenable Live Monitor (`/v2/monitors`). Requires a configured `api_key`. Destroying a monitor soft-deletes it on Keenable (restorable via API for 30 days).",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				MarkdownDescription: "Unique identifier of the monitor.",
				Computed:            true,
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.UseStateForUnknown(),
				},
			},
			"name": schema.StringAttribute{
				MarkdownDescription: "Display name for the monitor (up to 200 characters). Defaults to `search.query` on creation.",
				Optional:            true,
				Computed:            true,
				Validators: []validator.String{
					stringvalidator.LengthBetween(1, 200),
				},
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.UseStateForUnknown(),
				},
			},
			"status": schema.StringAttribute{
				MarkdownDescription: "Lifecycle status of the monitor: `active` or `paused`. Defaults to `active`.",
				Optional:            true,
				Computed:            true,
				Default:             stringdefault.StaticString("active"),
				Validators: []validator.String{
					stringvalidator.OneOf("active", "paused"),
				},
			},
			"paused_reason": schema.StringAttribute{
				MarkdownDescription: "Reason the monitor is paused (`client`, `internal_error`, or `insufficient_credits`). Null when active.",
				Computed:            true,
			},
			"search": schema.SingleNestedAttribute{
				MarkdownDescription: "Standing query configuration evaluated by the monitor.",
				Required:            true,
				Attributes: map[string]schema.Attribute{
					"query": schema.StringAttribute{
						MarkdownDescription: "Topic or query to watch, in plain language (1 to 2,000 characters).",
						Required:            true,
						Validators: []validator.String{
							stringvalidator.LengthBetween(1, 2000),
						},
					},
					"objective": schema.StringAttribute{
						MarkdownDescription: "Optional relevance criteria (up to 1,000 characters) read by the monitor judge to decide which pages match.",
						Optional:            true,
						Validators: []validator.String{
							stringvalidator.LengthBetween(1, 1000),
						},
					},
					"exclude_domains": schema.SetAttribute{
						MarkdownDescription: "Hosts, URLs, or public suffixes (such as `.gov`) to exclude from results (up to 2,000 entries).",
						Optional:            true,
						ElementType:         types.StringType,
						Validators: []validator.Set{
							setvalidator.SizeAtMost(2000),
							setvalidator.ValueStringsAre(stringvalidator.LengthBetween(1, 2048)),
						},
					},
					"moderation": schema.StringAttribute{
						MarkdownDescription: "Safety moderation level: `moderate` (default) or `strict`.",
						Optional:            true,
						Computed:            true,
						Default:             stringdefault.StaticString("moderate"),
						Validators: []validator.String{
							stringvalidator.OneOf("moderate", "strict"),
						},
					},
				},
			},
			"schedule": schema.SingleNestedAttribute{
				MarkdownDescription: "Delivery schedule. Specify exactly one of `live = true`, `interval`, or `cron`. When omitted, defaults to `interval = \"10m\"`.",
				Optional:            true,
				Computed:            true,
				Attributes: map[string]schema.Attribute{
					"live": schema.BoolAttribute{
						MarkdownDescription: "When `true`, deliver each matching result as soon as it is found. Mutually exclusive with `interval` and `cron`.",
						Optional:            true,
						Computed:            true,
					},
					"interval": schema.StringAttribute{
						MarkdownDescription: "Fixed delivery interval with a single unit `m`, `h`, `d`, or `w` (e.g. `10m`, `6h`, `1d`), from `5m` to `520w`. Mutually exclusive with `live` and `cron`.",
						Optional:            true,
						Computed:            true,
						Validators: []validator.String{
							stringvalidator.RegexMatches(intervalRegex, "must match ^[1-9][0-9]*[mhdw]$ (for example 10m, 6h, 1d, 2w)"),
						},
					},
					"cron": schema.StringAttribute{
						MarkdownDescription: "5-field cron expression (`minute hour day-of-month month day-of-week`), at least 5 minutes apart. Mutually exclusive with `live` and `interval`.",
						Optional:            true,
						Validators: []validator.String{
							stringvalidator.LengthAtLeast(9),
						},
					},
					"timezone": schema.StringAttribute{
						MarkdownDescription: "IANA timezone for `cron` (for example `Europe/Zurich`). Defaults to `UTC` when `cron` is set. Invalid with `live` or `interval`.",
						Optional:            true,
						Computed:            true,
					},
				},
			},
			"webhook": schema.SingleNestedAttribute{
				MarkdownDescription: "Webhook destination for monitor deliveries and lifecycle events. Omit to poll deliveries via API.",
				Optional:            true,
				Attributes: map[string]schema.Attribute{
					"url": schema.StringAttribute{
						MarkdownDescription: "Public `https://` endpoint URL.",
						Required:            true,
						Validators: []validator.String{
							stringvalidator.RegexMatches(httpsURLRegex, "must be a valid https:// URL"),
						},
					},
					"events": schema.SetAttribute{
						MarkdownDescription: "Event types to send. Defaults to `[\"monitor.delivered\"]`. Valid values: `monitor.delivered`, `monitor.created`, `monitor.updated`, `monitor.deleted`, `monitor.restored`, `monitor.paused`, `monitor.resumed`.",
						Optional:            true,
						Computed:            true,
						ElementType:         types.StringType,
						Default: setdefault.StaticValue(types.SetValueMust(
							types.StringType,
							[]attr.Value{types.StringValue("monitor.delivered")},
						)),
						Validators: []validator.Set{
							setvalidator.SizeAtLeast(1),
							setvalidator.ValueStringsAre(stringvalidator.OneOf(validWebhookEvents...)),
						},
					},
					"headers": schema.MapAttribute{
						MarkdownDescription: "Write-only custom HTTP headers sent with every webhook request (up to 10 headers, values printable ASCII up to 2,000 characters). Never returned by the API; cannot be read back on import.",
						Optional:            true,
						Sensitive:           true,
						ElementType:         types.StringType,
						Validators: []validator.Map{
							mapvalidator.SizeAtMost(10),
							mapvalidator.ValueStringsAre(stringvalidator.LengthBetween(1, 2000)),
						},
					},
					"secret": schema.StringAttribute{
						MarkdownDescription: "Standard Webhooks signing secret (`whsec_...`) returned once when the webhook is created. Preserved in Terraform state across reads; cannot be recovered on import.",
						Computed:            true,
						Sensitive:           true,
						PlanModifiers: []planmodifier.String{
							useNonNullStateForUnknown(),
						},
					},
				},
			},
			"max_results": schema.Int64Attribute{
				MarkdownDescription: "Maximum number of results per delivery (at least 1). Defaults to `10` unless `no_result_limit = true`. Conflicts with `no_result_limit = true`.",
				Optional:            true,
				Computed:            true,
				Validators: []validator.Int64{
					int64validator.AtLeast(1),
				},
			},
			"no_result_limit": schema.BoolAttribute{
				MarkdownDescription: "When `true`, sends `max_results = null` so every matching result is delivered without a cap. Defaults to `false`. Conflicts with `max_results`.",
				Optional:            true,
				Computed:            true,
				Default:             booldefault.StaticBool(false),
			},
			"snippet_max_length": schema.Int64Attribute{
				MarkdownDescription: "Maximum character length of each result snippet (180 to 10,000). Omit to use Keenable's default snippet length.",
				Optional:            true,
				Validators: []validator.Int64{
					int64validator.Between(180, 10000),
				},
			},
			"min_importance": schema.StringAttribute{
				MarkdownDescription: "Minimum importance threshold for delivered results: `regular` (default), `notable`, or `major`.",
				Optional:            true,
				Computed:            true,
				Default:             stringdefault.StaticString("regular"),
				Validators: []validator.String{
					stringvalidator.OneOf("regular", "notable", "major"),
				},
			},
			"deduplicate": schema.BoolAttribute{
				MarkdownDescription: "When `true` (default), deliver only the first page found for a story and count repeats in `duplicates`.",
				Optional:            true,
				Computed:            true,
				Default:             booldefault.StaticBool(true),
			},
			"metadata": schema.MapAttribute{
				MarkdownDescription: "Up to 50 custom string key-value tags attached to the monitor and every webhook event.",
				Optional:            true,
				ElementType:         types.StringType,
				Validators: []validator.Map{
					mapvalidator.SizeAtMost(50),
				},
			},
			"created_at": schema.StringAttribute{
				MarkdownDescription: "RFC 3339 UTC timestamp when the monitor was created.",
				CustomType:          timetypes.RFC3339Type{},
				Computed:            true,
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.UseStateForUnknown(),
				},
			},
			"updated_at": schema.StringAttribute{
				MarkdownDescription: "RFC 3339 UTC timestamp when the monitor was last updated.",
				CustomType:          timetypes.RFC3339Type{},
				Computed:            true,
			},
			"last_delivery_at": schema.StringAttribute{
				MarkdownDescription: "RFC 3339 UTC timestamp of the most recent delivery, or null before the first delivery.",
				CustomType:          timetypes.RFC3339Type{},
				Computed:            true,
			},
			"next_delivery_at": schema.StringAttribute{
				MarkdownDescription: "RFC 3339 UTC timestamp of the next scheduled delivery, or null when live or paused.",
				CustomType:          timetypes.RFC3339Type{},
				Computed:            true,
			},
		},
	}
}

func (r *MonitorResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	if req.ProviderData == nil {
		return
	}
	c, ok := req.ProviderData.(*client.Client)
	if !ok {
		resp.Diagnostics.AddError(
			"Unexpected Resource Configure Type",
			fmt.Sprintf("Expected *client.Client, got %T.", req.ProviderData),
		)
		return
	}
	r.client = c
}

func (r *MonitorResource) ValidateConfig(ctx context.Context, req resource.ValidateConfigRequest, resp *resource.ValidateConfigResponse) {
	var config MonitorResourceModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &config)...)
	if resp.Diagnostics.HasError() {
		return
	}

	// Validate max_results vs no_result_limit.
	if !config.NoResultLimit.IsNull() && !config.NoResultLimit.IsUnknown() && config.NoResultLimit.ValueBool() {
		if !config.MaxResults.IsNull() {
			resp.Diagnostics.AddAttributeError(
				path.Root("max_results"),
				"Conflicting Result Limit Configuration",
				"max_results cannot be set when no_result_limit is true.",
			)
		}
	}

	// Validate schedule discriminated union.
	if !config.Schedule.IsNull() && !config.Schedule.IsUnknown() {
		var s MonitorScheduleModel
		resp.Diagnostics.Append(config.Schedule.As(ctx, &s, basetypes.ObjectAsOptions{})...)
		if !resp.Diagnostics.HasError() {
			liveSet := !s.Live.IsNull() && !s.Live.IsUnknown() && s.Live.ValueBool()
			liveExplicitFalse := !s.Live.IsNull() && !s.Live.IsUnknown() && !s.Live.ValueBool()
			intervalSet := !s.Interval.IsNull() && !s.Interval.IsUnknown()
			cronSet := !s.Cron.IsNull() && !s.Cron.IsUnknown()
			tzSet := !s.Timezone.IsNull() && !s.Timezone.IsUnknown()

			allKnown := !s.Live.IsUnknown() && !s.Interval.IsUnknown() && !s.Cron.IsUnknown()
			count := 0
			if liveSet {
				count++
			}
			if intervalSet {
				count++
			}
			if cronSet {
				count++
			}

			if count > 1 {
				resp.Diagnostics.AddAttributeError(
					path.Root("schedule"),
					"Conflicting Schedule Modes",
					"Specify only one of schedule.live = true, schedule.interval, or schedule.cron.",
				)
			} else if allKnown && count == 0 {
				if liveExplicitFalse || tzSet || (!s.Live.IsNull() || !s.Interval.IsNull() || !s.Cron.IsNull()) {
					resp.Diagnostics.AddAttributeError(
						path.Root("schedule"),
						"Incomplete Schedule Configuration",
						"When schedule is specified, set one of live = true, interval, or cron.",
					)
				}
			}

			if tzSet && (liveSet || intervalSet || (allKnown && !cronSet)) {
				resp.Diagnostics.AddAttributeError(
					path.Root("schedule").AtName("timezone"),
					"Invalid Schedule Timezone",
					"schedule.timezone is only valid when schedule.cron is set.",
				)
			}
		}
	}

	// Validate write-only webhook headers against Keenable's forbidden list and ASCII rule.
	if !config.Webhook.IsNull() && !config.Webhook.IsUnknown() {
		var wh MonitorWebhookResourceModel
		resp.Diagnostics.Append(config.Webhook.As(ctx, &wh, basetypes.ObjectAsOptions{})...)
		if !resp.Diagnostics.HasError() && !wh.Headers.IsNull() && !wh.Headers.IsUnknown() {
			var headers map[string]types.String
			resp.Diagnostics.Append(wh.Headers.ElementsAs(ctx, &headers, false)...)
			if !resp.Diagnostics.HasError() {
				for k, v := range headers {
					lower := strings.ToLower(strings.TrimSpace(k))
					if lower == "" {
						resp.Diagnostics.AddAttributeError(
							path.Root("webhook").AtName("headers"),
							"Invalid Webhook Header Name",
							"Webhook header names cannot be empty.",
						)
						continue
					}
					if _, forbidden := forbiddenWebhookHeaders[lower]; forbidden || strings.HasPrefix(lower, "webhook-") {
						resp.Diagnostics.AddAttributeError(
							path.Root("webhook").AtName("headers"),
							"Forbidden Webhook Header Name",
							fmt.Sprintf("Header %q is reserved by Keenable and cannot be set in webhook.headers.", k),
						)
					}
					if !v.IsNull() && !v.IsUnknown() && !isPrintableASCII(v.ValueString()) {
						resp.Diagnostics.AddAttributeError(
							path.Root("webhook").AtName("headers"),
							"Invalid Webhook Header Value",
							fmt.Sprintf("Header %q value must contain only single-line printable ASCII characters (0x20-0x7E).", k),
						)
					}
				}
			}
		}
	}
}

func (r *MonitorResource) ModifyPlan(ctx context.Context, req resource.ModifyPlanRequest, resp *resource.ModifyPlanResponse) {
	// Skip destroy plans.
	if req.Plan.Raw.IsNull() {
		return
	}

	var config, plan MonitorResourceModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &config)...)
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}

	// Resolve max_results / no_result_limit defaults cleanly at plan time.
	if !plan.NoResultLimit.IsUnknown() {
		if plan.NoResultLimit.ValueBool() {
			plan.MaxResults = types.Int64Null()
		} else if config.MaxResults.IsNull() {
			plan.MaxResults = types.Int64Value(10)
		}
	}

	// Resolve schedule defaults so plan output matches server state with zero drift.
	if config.Schedule.IsNull() {
		defaultSched, d := types.ObjectValueFrom(ctx, monitorScheduleAttrTypes, MonitorScheduleModel{
			Live:     types.BoolValue(false),
			Interval: types.StringValue("10m"),
			Cron:     types.StringNull(),
			Timezone: types.StringNull(),
		})
		resp.Diagnostics.Append(d...)
		plan.Schedule = defaultSched
	} else if !plan.Schedule.IsNull() && !plan.Schedule.IsUnknown() {
		var cfgSched, planSched MonitorScheduleModel
		resp.Diagnostics.Append(config.Schedule.As(ctx, &cfgSched, basetypes.ObjectAsOptions{})...)
		resp.Diagnostics.Append(plan.Schedule.As(ctx, &planSched, basetypes.ObjectAsOptions{})...)
		if !resp.Diagnostics.HasError() {
			switch {
			case !planSched.Live.IsUnknown() && planSched.Live.ValueBool():
				planSched.Interval = types.StringNull()
				planSched.Cron = types.StringNull()
				planSched.Timezone = types.StringNull()
			case !planSched.Interval.IsNull() && !planSched.Interval.IsUnknown():
				planSched.Live = types.BoolValue(false)
				planSched.Cron = types.StringNull()
				planSched.Timezone = types.StringNull()
			case !planSched.Cron.IsNull() && !planSched.Cron.IsUnknown():
				planSched.Live = types.BoolValue(false)
				planSched.Interval = types.StringNull()
				if cfgSched.Timezone.IsNull() {
					planSched.Timezone = types.StringValue("UTC")
				}
			}
			schedObj, d := types.ObjectValueFrom(ctx, monitorScheduleAttrTypes, planSched)
			resp.Diagnostics.Append(d...)
			plan.Schedule = schedObj
		}
	}

	// Predict name default on Create when omitted and search.query is known.
	if req.State.Raw.IsNull() && config.Name.IsNull() && !plan.Search.IsNull() && !plan.Search.IsUnknown() {
		var search MonitorSearchModel
		resp.Diagnostics.Append(plan.Search.As(ctx, &search, basetypes.ObjectAsOptions{})...)
		if !resp.Diagnostics.HasError() && !search.Query.IsNull() && !search.Query.IsUnknown() {
			q := search.Query.ValueString()
			if len(q) <= 200 {
				plan.Name = types.StringValue(q)
			}
		}
	}

	if resp.Diagnostics.HasError() {
		return
	}

	resp.Diagnostics.Append(resp.Plan.Set(ctx, &plan)...)
}

func (r *MonitorResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	if !requireAPIKey(&resp.Diagnostics, "keenable_monitor", r.client.Keyless()) {
		return
	}

	var plan MonitorResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}

	createParams, diags := buildCreateParams(ctx, &plan)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}

	tflog.Debug(ctx, "Creating Keenable monitor", map[string]any{
		"name":  createParams.Name,
		"query": createParams.Search.Query,
	})

	created, err := r.client.SDK.Monitors.Create(ctx, createParams)
	if err != nil {
		addAPIError(&resp.Diagnostics, "Unable to Create Keenable Monitor", err)
		return
	}

	// Capture the one-time webhook secret returned by Create.
	webhookSecret := ""
	if created.Webhook != nil {
		webhookSecret = created.Webhook.Secret
	}

	// Keenable creates monitors in "active" status; if the user requested "paused",
	// pause immediately while preserving the one-time webhook secret.
	finalMonitor := created
	if plan.Status.ValueString() == "paused" && created.Status != "paused" {
		paused, pauseErr := r.client.SDK.Monitors.Pause(ctx, created.ID, nil)
		if pauseErr != nil {
			// Save partial state so Terraform tracks the created monitor rather than orphaning it.
			r.applyMonitorToResourceModel(ctx, created, &plan, webhookSecret, &resp.Diagnostics)
			resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
			addAPIError(&resp.Diagnostics, "Monitor Created, but Unable to Pause Monitor", pauseErr)
			return
		}
		finalMonitor = paused
	}

	r.applyMonitorToResourceModel(ctx, finalMonitor, &plan, webhookSecret, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}

	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *MonitorResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	if !requireAPIKey(&resp.Diagnostics, "keenable_monitor", r.client.Keyless()) {
		return
	}

	var state MonitorResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	monitor, err := r.client.SDK.Monitors.Get(ctx, state.ID.ValueString(), nil)
	if err != nil {
		if client.IsNotFound(err) {
			tflog.Info(ctx, "Keenable monitor not found; removing from state", map[string]any{"id": state.ID.ValueString()})
			resp.State.RemoveResource(ctx)
			return
		}
		addAPIError(&resp.Diagnostics, "Unable to Read Keenable Monitor", err)
		return
	}

	if monitor.Status == "deleted" {
		tflog.Info(ctx, "Keenable monitor is soft-deleted; removing from state", map[string]any{"id": state.ID.ValueString()})
		resp.State.RemoveResource(ctx)
		return
	}

	priorSecret := extractWebhookSecret(ctx, state.Webhook, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}

	r.applyMonitorToResourceModel(ctx, monitor, &state, priorSecret, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}

	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

func (r *MonitorResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	if !requireAPIKey(&resp.Diagnostics, "keenable_monitor", r.client.Keyless()) {
		return
	}

	var plan, state MonitorResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	patch, diags := buildMonitorPatch(ctx, &plan, &state)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}

	priorSecret := extractWebhookSecret(ctx, state.Webhook, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}

	var updated *keenable.LiveMonitor
	var err error
	if len(patch) == 0 {
		updated, err = r.client.SDK.Monitors.Get(ctx, state.ID.ValueString(), nil)
	} else {
		updated, err = r.client.SDK.Monitors.Update(ctx, state.ID.ValueString(), patch, nil)
	}
	if err != nil {
		addAPIError(&resp.Diagnostics, "Unable to Update Keenable Monitor", err)
		return
	}

	secret := priorSecret
	if updated.Webhook == nil {
		secret = ""
	} else if updated.Webhook.Secret != "" {
		secret = updated.Webhook.Secret
	}

	r.applyMonitorToResourceModel(ctx, updated, &plan, secret, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}

	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *MonitorResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	if !requireAPIKey(&resp.Diagnostics, "keenable_monitor", r.client.Keyless()) {
		return
	}

	var state MonitorResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	if _, err := r.client.SDK.Monitors.Delete(ctx, state.ID.ValueString(), nil); err != nil {
		if client.IsNotFound(err) {
			return
		}
		addAPIError(&resp.Diagnostics, "Unable to Delete Keenable Monitor", err)
		return
	}
}

func (r *MonitorResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	resource.ImportStatePassthroughID(ctx, path.Root("id"), req, resp)
}

func extractWebhookSecret(ctx context.Context, whObj types.Object, diags *diag.Diagnostics) string {
	if whObj.IsNull() || whObj.IsUnknown() {
		return ""
	}
	var wh MonitorWebhookResourceModel
	diags.Append(whObj.As(ctx, &wh, basetypes.ObjectAsOptions{})...)
	if diags.HasError() || wh.Secret.IsNull() || wh.Secret.IsUnknown() {
		return ""
	}
	return wh.Secret.ValueString()
}

func buildCreateParams(ctx context.Context, plan *MonitorResourceModel) (*keenable.LiveCreateParams, diag.Diagnostics) {
	var diags diag.Diagnostics

	var searchModel MonitorSearchModel
	diags.Append(plan.Search.As(ctx, &searchModel, basetypes.ObjectAsOptions{})...)
	if diags.HasError() {
		return nil, diags
	}

	search := keenable.LiveSearch{
		Query:      searchModel.Query.ValueString(),
		Moderation: searchModel.Moderation.ValueString(),
	}
	if !searchModel.Objective.IsNull() && !searchModel.Objective.IsUnknown() {
		search.Objective = searchModel.Objective.ValueString()
	}
	if !searchModel.ExcludeDomains.IsNull() && !searchModel.ExcludeDomains.IsUnknown() {
		var domains []string
		diags.Append(searchModel.ExcludeDomains.ElementsAs(ctx, &domains, false)...)
		if len(domains) > 0 {
			search.ExcludeDomains = domains
		}
	}

	params := &keenable.LiveCreateParams{
		Search:        search,
		MinImportance: plan.MinImportance.ValueString(),
	}

	if !plan.Name.IsNull() && !plan.Name.IsUnknown() {
		params.Name = plan.Name.ValueString()
	}
	if !plan.Deduplicate.IsNull() && !plan.Deduplicate.IsUnknown() {
		v := plan.Deduplicate.ValueBool()
		params.Deduplicate = &v
	}

	if !plan.Schedule.IsNull() && !plan.Schedule.IsUnknown() {
		var schedModel MonitorScheduleModel
		diags.Append(plan.Schedule.As(ctx, &schedModel, basetypes.ObjectAsOptions{})...)
		if !diags.HasError() {
			params.Schedule = scheduleToSDK(&schedModel)
		}
	}

	if plan.NoResultLimit.ValueBool() {
		params.NoResultLimit = true
	} else if !plan.MaxResults.IsNull() && !plan.MaxResults.IsUnknown() {
		params.MaxResults = int(plan.MaxResults.ValueInt64())
	}

	if !plan.SnippetMaxLength.IsNull() && !plan.SnippetMaxLength.IsUnknown() {
		v := int(plan.SnippetMaxLength.ValueInt64())
		params.SnippetMaxLength = &v
	}

	if !plan.Metadata.IsNull() && !plan.Metadata.IsUnknown() {
		var meta map[string]string
		diags.Append(plan.Metadata.ElementsAs(ctx, &meta, false)...)
		if len(meta) > 0 {
			params.Metadata = meta
		}
	}

	if !plan.Webhook.IsNull() && !plan.Webhook.IsUnknown() {
		var whModel MonitorWebhookResourceModel
		diags.Append(plan.Webhook.As(ctx, &whModel, basetypes.ObjectAsOptions{})...)
		if !diags.HasError() {
			wh := &keenable.LiveWebhook{
				URL: whModel.URL.ValueString(),
			}
			if !whModel.Events.IsNull() && !whModel.Events.IsUnknown() {
				var events []string
				diags.Append(whModel.Events.ElementsAs(ctx, &events, false)...)
				wh.Events = events
			}
			if !whModel.Headers.IsNull() && !whModel.Headers.IsUnknown() {
				var headers map[string]string
				diags.Append(whModel.Headers.ElementsAs(ctx, &headers, false)...)
				if len(headers) > 0 {
					wh.Headers = headers
				}
			}
			params.Webhook = wh
		}
	}

	return params, diags
}

func buildMonitorPatch(ctx context.Context, plan, state *MonitorResourceModel) (map[string]any, diag.Diagnostics) {
	var diags diag.Diagnostics
	patch := map[string]any{}

	if !plan.Name.Equal(state.Name) && !plan.Name.IsNull() && !plan.Name.IsUnknown() {
		patch["name"] = plan.Name.ValueString()
	}

	if !plan.Status.Equal(state.Status) && !plan.Status.IsNull() && !plan.Status.IsUnknown() {
		patch["status"] = plan.Status.ValueString()
	}

	// Search sub-patch.
	if !plan.Search.Equal(state.Search) && !plan.Search.IsNull() && !state.Search.IsNull() {
		var planSearch, stateSearch MonitorSearchModel
		diags.Append(plan.Search.As(ctx, &planSearch, basetypes.ObjectAsOptions{})...)
		diags.Append(state.Search.As(ctx, &stateSearch, basetypes.ObjectAsOptions{})...)
		if !diags.HasError() {
			searchPatch := map[string]any{}
			if !planSearch.Query.Equal(stateSearch.Query) {
				searchPatch["query"] = planSearch.Query.ValueString()
			}
			if !planSearch.Objective.Equal(stateSearch.Objective) {
				if planSearch.Objective.IsNull() {
					searchPatch["objective"] = nil
				} else {
					searchPatch["objective"] = planSearch.Objective.ValueString()
				}
			}
			if !planSearch.ExcludeDomains.Equal(stateSearch.ExcludeDomains) {
				if planSearch.ExcludeDomains.IsNull() {
					searchPatch["exclude_domains"] = nil
				} else {
					var domains []string
					diags.Append(planSearch.ExcludeDomains.ElementsAs(ctx, &domains, false)...)
					if domains == nil {
						domains = []string{}
					}
					searchPatch["exclude_domains"] = domains
				}
			}
			if !planSearch.Moderation.Equal(stateSearch.Moderation) {
				searchPatch["moderation"] = planSearch.Moderation.ValueString()
			}
			if len(searchPatch) > 0 {
				patch["search"] = searchPatch
			}
		}
	}

	// Schedule.
	if !plan.Schedule.Equal(state.Schedule) {
		var planSched *MonitorScheduleModel
		if !plan.Schedule.IsNull() && !plan.Schedule.IsUnknown() {
			var s MonitorScheduleModel
			diags.Append(plan.Schedule.As(ctx, &s, basetypes.ObjectAsOptions{})...)
			planSched = &s
		}
		patch["schedule"] = scheduleToPatchValue(planSched)
	}

	// Webhook.
	var planWH, stateWH *MonitorWebhookResourceModel
	if !plan.Webhook.IsNull() && !plan.Webhook.IsUnknown() {
		var w MonitorWebhookResourceModel
		diags.Append(plan.Webhook.As(ctx, &w, basetypes.ObjectAsOptions{})...)
		planWH = &w
	}
	if !state.Webhook.IsNull() && !state.Webhook.IsUnknown() {
		var w MonitorWebhookResourceModel
		diags.Append(state.Webhook.As(ctx, &w, basetypes.ObjectAsOptions{})...)
		stateWH = &w
	}
	if !diags.HasError() && !webhooksEqual(planWH, stateWH) {
		if planWH == nil {
			patch["webhook"] = nil
		} else {
			whPatch := map[string]any{
				"url": planWH.URL.ValueString(),
			}
			if !planWH.Events.IsNull() && !planWH.Events.IsUnknown() {
				var events []string
				diags.Append(planWH.Events.ElementsAs(ctx, &events, false)...)
				whPatch["events"] = events
			}
			if planWH.Headers.IsNull() {
				if stateWH != nil && !stateWH.Headers.IsNull() {
					whPatch["headers"] = nil
				}
			} else if !planWH.Headers.IsUnknown() {
				var headers map[string]string
				diags.Append(planWH.Headers.ElementsAs(ctx, &headers, false)...)
				whPatch["headers"] = headers
			}
			patch["webhook"] = whPatch
		}
	}

	// Max results / no_result_limit.
	if !plan.NoResultLimit.Equal(state.NoResultLimit) || !plan.MaxResults.Equal(state.MaxResults) {
		if plan.NoResultLimit.ValueBool() {
			patch["max_results"] = nil
		} else if !plan.MaxResults.IsNull() && !plan.MaxResults.IsUnknown() {
			patch["max_results"] = int(plan.MaxResults.ValueInt64())
		}
	}

	// Snippet max length.
	if !plan.SnippetMaxLength.Equal(state.SnippetMaxLength) {
		if plan.SnippetMaxLength.IsNull() {
			patch["snippet_max_length"] = nil
		} else {
			patch["snippet_max_length"] = int(plan.SnippetMaxLength.ValueInt64())
		}
	}

	if !plan.MinImportance.Equal(state.MinImportance) {
		patch["min_importance"] = plan.MinImportance.ValueString()
	}

	if !plan.Deduplicate.Equal(state.Deduplicate) {
		patch["deduplicate"] = plan.Deduplicate.ValueBool()
	}

	if !plan.Metadata.Equal(state.Metadata) {
		if plan.Metadata.IsNull() {
			patch["metadata"] = map[string]string{}
		} else {
			var meta map[string]string
			diags.Append(plan.Metadata.ElementsAs(ctx, &meta, false)...)
			if meta == nil {
				meta = map[string]string{}
			}
			patch["metadata"] = meta
		}
	}

	return patch, diags
}

func (r *MonitorResource) applyMonitorToResourceModel(
	ctx context.Context,
	m *keenable.LiveMonitor,
	model *MonitorResourceModel,
	webhookSecret string,
	diags *diag.Diagnostics,
) {
	keepEmptyExclude := false
	if !model.Search.IsNull() && !model.Search.IsUnknown() {
		var prevSearch MonitorSearchModel
		if d := model.Search.As(ctx, &prevSearch, basetypes.ObjectAsOptions{}); !d.HasError() {
			keepEmptyExclude = !prevSearch.ExcludeDomains.IsNull() && !prevSearch.ExcludeDomains.IsUnknown() && len(prevSearch.ExcludeDomains.Elements()) == 0
		}
	}
	keepEmptyMetadata := !model.Metadata.IsNull() && !model.Metadata.IsUnknown() && len(model.Metadata.Elements()) == 0

	priorHeaders := types.MapNull(types.StringType)
	if !model.Webhook.IsNull() && !model.Webhook.IsUnknown() {
		var prevWH MonitorWebhookResourceModel
		if d := model.Webhook.As(ctx, &prevWH, basetypes.ObjectAsOptions{}); !d.HasError() {
			priorHeaders = prevWH.Headers
		}
	}

	model.ID = types.StringValue(m.ID)
	model.Name = types.StringValue(m.Name)
	model.Status = types.StringValue(m.Status)
	model.PausedReason = stringOrNull(m.PausedReason)

	searchObj, d := types.ObjectValueFrom(ctx, monitorSearchAttrTypes, monitorSearchFromAPI(ctx, m.Search, keepEmptyExclude, diags))
	diags.Append(d...)
	model.Search = searchObj

	schedObj, d := types.ObjectValueFrom(ctx, monitorScheduleAttrTypes, monitorScheduleFromAPI(m.Schedule))
	diags.Append(d...)
	model.Schedule = schedObj

	if m.Webhook == nil {
		model.Webhook = types.ObjectNull(monitorWebhookResourceAttrTypes)
	} else {
		events := m.Webhook.Events
		if len(events) == 0 {
			events = []string{"monitor.delivered"}
		}
		secretVal := types.StringNull()
		if webhookSecret != "" {
			secretVal = types.StringValue(webhookSecret)
		}
		whObj, whDiags := types.ObjectValueFrom(ctx, monitorWebhookResourceAttrTypes, MonitorWebhookResourceModel{
			URL:     types.StringValue(m.Webhook.URL),
			Events:  setFromStrings(ctx, events, true, diags),
			Headers: priorHeaders,
			Secret:  secretVal,
		})
		diags.Append(whDiags...)
		model.Webhook = whObj
	}

	model.MaxResults = intPtrOrNull(m.MaxResults)
	model.NoResultLimit = types.BoolValue(m.MaxResults == nil)
	model.SnippetMaxLength = intPtrOrNull(m.SnippetMaxLength)

	minImportance := m.MinImportance
	if minImportance == "" {
		minImportance = "regular"
	}
	model.MinImportance = types.StringValue(minImportance)

	dedup := true
	if m.Deduplicate != nil {
		dedup = *m.Deduplicate
	}
	model.Deduplicate = types.BoolValue(dedup)
	model.Metadata = mapFromStrings(ctx, m.Metadata, keepEmptyMetadata, diags)

	model.CreatedAt = rfc3339FromString(m.CreatedAt, diags)
	model.UpdatedAt = rfc3339FromString(m.UpdatedAt, diags)
	model.LastDeliveryAt = rfc3339FromPtr(m.LastDeliveryAt, diags)
	model.NextDeliveryAt = rfc3339FromPtr(m.NextDeliveryAt, diags)
}

func scheduleToSDK(s *MonitorScheduleModel) *keenable.LiveSchedule {
	if s == nil {
		return nil
	}
	if !s.Live.IsNull() && !s.Live.IsUnknown() && s.Live.ValueBool() {
		return keenable.ScheduleLive()
	}
	if !s.Cron.IsNull() && !s.Cron.IsUnknown() && s.Cron.ValueString() != "" {
		sched := &keenable.LiveSchedule{Cron: s.Cron.ValueString()}
		if !s.Timezone.IsNull() && !s.Timezone.IsUnknown() && s.Timezone.ValueString() != "" {
			sched.Timezone = s.Timezone.ValueString()
		}
		return sched
	}
	if !s.Interval.IsNull() && !s.Interval.IsUnknown() && s.Interval.ValueString() != "" {
		return &keenable.LiveSchedule{Interval: s.Interval.ValueString()}
	}
	return nil
}

func scheduleToPatchValue(s *MonitorScheduleModel) any {
	if s == nil {
		return map[string]any{"interval": "10m"}
	}
	if !s.Live.IsNull() && !s.Live.IsUnknown() && s.Live.ValueBool() {
		return "live"
	}
	if !s.Cron.IsNull() && !s.Cron.IsUnknown() && s.Cron.ValueString() != "" {
		obj := map[string]any{"cron": s.Cron.ValueString()}
		if !s.Timezone.IsNull() && !s.Timezone.IsUnknown() && s.Timezone.ValueString() != "" {
			obj["timezone"] = s.Timezone.ValueString()
		}
		return obj
	}
	interval := "10m"
	if !s.Interval.IsNull() && !s.Interval.IsUnknown() && s.Interval.ValueString() != "" {
		interval = s.Interval.ValueString()
	}
	return map[string]any{"interval": interval}
}

func webhooksEqual(a, b *MonitorWebhookResourceModel) bool {
	if a == nil && b == nil {
		return true
	}
	if a == nil || b == nil {
		return false
	}
	return a.URL.Equal(b.URL) &&
		a.Events.Equal(b.Events) &&
		a.Headers.Equal(b.Headers)
}

func isPrintableASCII(s string) bool {
	for i := 0; i < len(s); i++ {
		if s[i] < 0x20 || s[i] > 0x7E {
			return false
		}
	}
	return true
}

// useNonNullStateForUnknown preserves a known, non-null prior state value across
// updates while keeping the attribute unknown when prior state was null (for example
// when adding a webhook to an existing monitor so the newly issued secret is allowed).
func useNonNullStateForUnknown() planmodifier.String {
	return nonNullStateForUnknownModifier{}
}

type nonNullStateForUnknownModifier struct{}

func (m nonNullStateForUnknownModifier) Description(_ context.Context) string {
	return "Once set to a non-null value, keep the prior state value when the planned value is unknown."
}

func (m nonNullStateForUnknownModifier) MarkdownDescription(ctx context.Context) string {
	return m.Description(ctx)
}

func (m nonNullStateForUnknownModifier) PlanModifyString(_ context.Context, req planmodifier.StringRequest, resp *planmodifier.StringResponse) {
	if req.State.Raw.IsNull() || !req.PlanValue.IsUnknown() || !req.ConfigValue.IsNull() {
		return
	}
	if req.StateValue.IsNull() || req.StateValue.IsUnknown() {
		return
	}
	resp.PlanValue = req.StateValue
}
