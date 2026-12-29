// Copyright (c) Saul O'Driscoll
// SPDX-License-Identifier: MPL-2.0

package provider

import (
	"context"

	"github.com/hashicorp/terraform-plugin-framework-timetypes/timetypes"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/types"
	keenable "github.com/keenableai/keenable-sdk/go"
)

var (
	monitorSearchAttrTypes = map[string]attr.Type{
		"query":           types.StringType,
		"objective":       types.StringType,
		"exclude_domains": types.SetType{ElemType: types.StringType},
		"moderation":      types.StringType,
	}

	monitorScheduleAttrTypes = map[string]attr.Type{
		"live":     types.BoolType,
		"interval": types.StringType,
		"cron":     types.StringType,
		"timezone": types.StringType,
	}

	monitorWebhookResourceAttrTypes = map[string]attr.Type{
		"url":     types.StringType,
		"events":  types.SetType{ElemType: types.StringType},
		"headers": types.MapType{ElemType: types.StringType},
		"secret":  types.StringType,
	}
)

// MonitorSearchModel maps the nested search configuration of a Live Monitor.
type MonitorSearchModel struct {
	Query          types.String `tfsdk:"query"`
	Objective      types.String `tfsdk:"objective"`
	ExcludeDomains types.Set    `tfsdk:"exclude_domains"`
	Moderation     types.String `tfsdk:"moderation"`
}

// MonitorScheduleModel maps the delivery schedule of a Live Monitor.
type MonitorScheduleModel struct {
	Live     types.Bool   `tfsdk:"live"`
	Interval types.String `tfsdk:"interval"`
	Cron     types.String `tfsdk:"cron"`
	Timezone types.String `tfsdk:"timezone"`
}

// MonitorWebhookResourceModel maps the webhook configuration of a keenable_monitor resource.
type MonitorWebhookResourceModel struct {
	URL     types.String `tfsdk:"url"`
	Events  types.Set    `tfsdk:"events"`
	Headers types.Map    `tfsdk:"headers"`
	Secret  types.String `tfsdk:"secret"`
}

// MonitorWebhookReadModel maps the read-only webhook fields returned by GET /v2/monitors.
type MonitorWebhookReadModel struct {
	URL    types.String `tfsdk:"url"`
	Events types.Set    `tfsdk:"events"`
}

// MoneyModel maps Keenable's Money object.
type MoneyModel struct {
	Amount        types.Float64 `tfsdk:"amount"`
	AmountDecimal types.String  `tfsdk:"amount_decimal"`
	Currency      types.String  `tfsdk:"currency"`
}

// MonitorActivityDayModel maps one UTC day in a monitor's 14-day activity breakdown.
type MonitorActivityDayModel struct {
	Date       types.String `tfsdk:"date"`
	Deliveries types.Int64  `tfsdk:"deliveries"`
	Results    types.Int64  `tfsdk:"results"`
	Spend      MoneyModel   `tfsdk:"spend"`
}

// MonitorActivityModel maps a monitor's 7-day summary and 14-day daily breakdown.
type MonitorActivityModel struct {
	Active       types.Int64               `tfsdk:"active"`
	Empty        types.Int64               `tfsdk:"empty"`
	WithMatches  types.Int64               `tfsdk:"with_matches"`
	ByImportance types.Map                 `tfsdk:"by_importance"`
	Days         []MonitorActivityDayModel `tfsdk:"days"`
}

// MonitorSummaryModel maps a monitor item in data.keenable_monitors.
type MonitorSummaryModel struct {
	ID               types.String             `tfsdk:"id"`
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
	DeletedAt        timetypes.RFC3339        `tfsdk:"deleted_at"`
	RestorableUntil  timetypes.RFC3339        `tfsdk:"restorable_until"`
}

func rfc3339FromString(val string, diags *diag.Diagnostics) timetypes.RFC3339 {
	if val == "" {
		return timetypes.NewRFC3339Null()
	}
	parsed, d := timetypes.NewRFC3339Value(val)
	diags.Append(d...)
	return parsed
}

func rfc3339FromPtr(val *string, diags *diag.Diagnostics) timetypes.RFC3339 {
	if val == nil || *val == "" {
		return timetypes.NewRFC3339Null()
	}
	return rfc3339FromString(*val, diags)
}

func stringOrNull(val string) types.String {
	if val == "" {
		return types.StringNull()
	}
	return types.StringValue(val)
}

func stringPtrOrNull(val *string) types.String {
	if val == nil {
		return types.StringNull()
	}
	return types.StringValue(*val)
}

func intPtrOrNull(val *int) types.Int64 {
	if val == nil {
		return types.Int64Null()
	}
	return types.Int64Value(int64(*val))
}

func boolPtrOrNull(val *bool) types.Bool {
	if val == nil {
		return types.BoolNull()
	}
	return types.BoolValue(*val)
}

func setFromStrings(ctx context.Context, values []string, keepEmpty bool, diags *diag.Diagnostics) types.Set {
	if len(values) == 0 && !keepEmpty {
		return types.SetNull(types.StringType)
	}
	if values == nil {
		values = []string{}
	}
	s, d := types.SetValueFrom(ctx, types.StringType, values)
	diags.Append(d...)
	return s
}

func mapFromStrings(ctx context.Context, values map[string]string, keepEmpty bool, diags *diag.Diagnostics) types.Map {
	if len(values) == 0 && !keepEmpty {
		return types.MapNull(types.StringType)
	}
	if values == nil {
		values = map[string]string{}
	}
	m, d := types.MapValueFrom(ctx, types.StringType, values)
	diags.Append(d...)
	return m
}

func monitorSearchFromAPI(ctx context.Context, s keenable.LiveSearch, keepEmptyExclude bool, diags *diag.Diagnostics) *MonitorSearchModel {
	moderation := s.Moderation
	if moderation == "" {
		moderation = "moderate"
	}
	return &MonitorSearchModel{
		Query:          types.StringValue(s.Query),
		Objective:      stringOrNull(s.Objective),
		ExcludeDomains: setFromStrings(ctx, s.ExcludeDomains, keepEmptyExclude, diags),
		Moderation:     types.StringValue(moderation),
	}
}

func monitorScheduleFromAPI(s *keenable.LiveSchedule) *MonitorScheduleModel {
	if s == nil {
		return &MonitorScheduleModel{
			Live:     types.BoolValue(false),
			Interval: types.StringValue("10m"),
			Cron:     types.StringNull(),
			Timezone: types.StringNull(),
		}
	}
	if s.IsLive() {
		return &MonitorScheduleModel{
			Live:     types.BoolValue(true),
			Interval: types.StringNull(),
			Cron:     types.StringNull(),
			Timezone: types.StringNull(),
		}
	}
	if s.Cron != "" {
		tz := s.Timezone
		if tz == "" {
			tz = "UTC"
		}
		return &MonitorScheduleModel{
			Live:     types.BoolValue(false),
			Interval: types.StringNull(),
			Cron:     types.StringValue(s.Cron),
			Timezone: types.StringValue(tz),
		}
	}
	interval := s.Interval
	if interval == "" {
		interval = "10m"
	}
	return &MonitorScheduleModel{
		Live:     types.BoolValue(false),
		Interval: types.StringValue(interval),
		Cron:     types.StringNull(),
		Timezone: types.StringNull(),
	}
}

func monitorWebhookReadFromAPI(ctx context.Context, w *keenable.LiveWebhook, diags *diag.Diagnostics) *MonitorWebhookReadModel {
	if w == nil {
		return nil
	}
	events := w.Events
	if len(events) == 0 {
		events = []string{"monitor.delivered"}
	}
	return &MonitorWebhookReadModel{
		URL:    types.StringValue(w.URL),
		Events: setFromStrings(ctx, events, true, diags),
	}
}

func moneyFromAPI(m keenable.Money) MoneyModel {
	return MoneyModel{
		Amount:        types.Float64Value(m.Amount),
		AmountDecimal: types.StringValue(m.AmountDecimal),
		Currency:      types.StringValue(m.Currency),
	}
}

func monitorActivityFromAPI(ctx context.Context, a *keenable.LiveActivity, diags *diag.Diagnostics) *MonitorActivityModel {
	if a == nil {
		return nil
	}
	byImp := map[string]int64{}
	for k, v := range a.ByImportance {
		byImp[k] = int64(v)
	}
	byImpMap, d := types.MapValueFrom(ctx, types.Int64Type, byImp)
	diags.Append(d...)

	days := make([]MonitorActivityDayModel, 0, len(a.Days))
	for _, day := range a.Days {
		days = append(days, MonitorActivityDayModel{
			Date:       types.StringValue(day.Date),
			Deliveries: types.Int64Value(int64(day.Deliveries)),
			Results:    types.Int64Value(int64(day.Results)),
			Spend:      moneyFromAPI(day.Spend),
		})
	}

	return &MonitorActivityModel{
		Active:       types.Int64Value(int64(a.Active)),
		Empty:        types.Int64Value(int64(a.Empty)),
		WithMatches:  types.Int64Value(int64(a.WithMatches)),
		ByImportance: byImpMap,
		Days:         days,
	}
}

func monitorSummaryFromAPI(ctx context.Context, m *keenable.LiveMonitor, diags *diag.Diagnostics) MonitorSummaryModel {
	dedup := true
	if m.Deduplicate != nil {
		dedup = *m.Deduplicate
	}
	minImportance := m.MinImportance
	if minImportance == "" {
		minImportance = "regular"
	}

	return MonitorSummaryModel{
		ID:               types.StringValue(m.ID),
		Name:             types.StringValue(m.Name),
		Status:           types.StringValue(m.Status),
		PausedReason:     stringOrNull(m.PausedReason),
		Search:           monitorSearchFromAPI(ctx, m.Search, false, diags),
		Schedule:         monitorScheduleFromAPI(m.Schedule),
		Webhook:          monitorWebhookReadFromAPI(ctx, m.Webhook, diags),
		MaxResults:       intPtrOrNull(m.MaxResults),
		NoResultLimit:    types.BoolValue(m.MaxResults == nil),
		SnippetMaxLength: intPtrOrNull(m.SnippetMaxLength),
		MinImportance:    types.StringValue(minImportance),
		Deduplicate:      types.BoolValue(dedup),
		Metadata:         mapFromStrings(ctx, m.Metadata, false, diags),
		CreatedAt:        rfc3339FromString(m.CreatedAt, diags),
		UpdatedAt:        rfc3339FromString(m.UpdatedAt, diags),
		LastDeliveryAt:   rfc3339FromPtr(m.LastDeliveryAt, diags),
		NextDeliveryAt:   rfc3339FromPtr(m.NextDeliveryAt, diags),
		DeletedAt:        rfc3339FromPtr(m.DeletedAt, diags),
		RestorableUntil:  rfc3339FromPtr(m.RestorableUntil, diags),
	}
}
