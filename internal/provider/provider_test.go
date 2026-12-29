// Copyright (c) Saul O'Driscoll
// SPDX-License-Identifier: MPL-2.0

package provider

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"sort"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/hashicorp/hc-install/product"
	"github.com/hashicorp/hc-install/releases"
	"github.com/hashicorp/terraform-plugin-framework/providerserver"
	"github.com/hashicorp/terraform-plugin-go/tfprotov6"
)

const testAPIKey = "keen_test_secret_key"

// testAccProtoV6ProviderFactories instantiates the provider for terraform-plugin-testing.
var testAccProtoV6ProviderFactories = map[string]func() (tfprotov6.ProviderServer, error){
	"keenable": providerserver.NewProtocol6WithError(New("test")()),
}

// TestMain installs a Terraform CLI binary once for the entire test binary when
// neither TF_ACC_TERRAFORM_PATH nor `terraform` on PATH is present, avoiding
// repeated checkpoint-api lookups across individual tests.
func TestMain(m *testing.M) {
	var cleanupDir string
	if os.Getenv("TF_ACC_TERRAFORM_PATH") == "" {
		if _, err := exec.LookPath("terraform"); err != nil {
			dir, err := os.MkdirTemp("", "keenable-tf-cli-*")
			if err == nil {
				cleanupDir = dir
				ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
				installer := &releases.LatestVersion{
					Product:    product.Terraform,
					InstallDir: dir,
					Timeout:    2 * time.Minute,
				}
				if binPath, installErr := installer.Install(ctx); installErr == nil {
					_ = os.Setenv("TF_ACC_TERRAFORM_PATH", binPath)
				}
				cancel()
			}
		}
	}

	code := m.Run()
	if cleanupDir != "" {
		_ = os.RemoveAll(cleanupDir)
	}
	os.Exit(code)
}

type mockMonitor struct {
	ID               string            `json:"id"`
	Name             string            `json:"name"`
	Search           mockSearch        `json:"search"`
	Status           string            `json:"status"`
	PausedReason     string            `json:"paused_reason,omitempty"`
	Schedule         any               `json:"schedule"`
	Webhook          *mockWebhook      `json:"webhook,omitempty"`
	MaxResults       *int              `json:"max_results"`
	SnippetMaxLength *int              `json:"snippet_max_length"`
	MinImportance    string            `json:"min_importance"`
	Deduplicate      bool              `json:"deduplicate"`
	Metadata         map[string]string `json:"metadata,omitempty"`
	LastDeliveryAt   *string           `json:"last_delivery_at"`
	NextDeliveryAt   *string           `json:"next_delivery_at"`
	CreatedAt        string            `json:"created_at"`
	UpdatedAt        string            `json:"updated_at"`
	DeletedAt        *string           `json:"deleted_at,omitempty"`
	RestorableUntil  *string           `json:"restorable_until,omitempty"`
	Activity         *mockActivity     `json:"activity,omitempty"`

	// Server-side write-only tracking (never serialized in GET responses).
	storedWebhookHeaders map[string]string
	storedWebhookSecret  string
}

type mockSearch struct {
	Query          string   `json:"query"`
	Objective      *string  `json:"objective"`
	ExcludeDomains []string `json:"exclude_domains"`
	Moderation     string   `json:"moderation"`
}

type mockWebhook struct {
	URL    string   `json:"url"`
	Events []string `json:"events"`
	Secret string   `json:"secret,omitempty"`
}

type mockActivity struct {
	Active       int               `json:"active"`
	Empty        int               `json:"empty"`
	WithMatches  int               `json:"with_matches"`
	ByImportance map[string]int    `json:"by_importance"`
	Days         []mockActivityDay `json:"days,omitempty"`
}

type mockActivityDay struct {
	Date       string    `json:"date"`
	Deliveries int       `json:"deliveries"`
	Results    int       `json:"results"`
	Spend      mockMoney `json:"spend"`
}

type mockMoney struct {
	Amount        float64 `json:"amount"`
	AmountDecimal string  `json:"amount_decimal"`
	Currency      string  `json:"currency"`
}

type mockKeenableServer struct {
	server *httptest.Server

	mu            sync.Mutex
	seq           int
	secretSeq     int
	monitors      map[string]*mockMonitor
	monitorOrder  []string
	lastPatchBody map[string]any
}

func newMockKeenableServer(t *testing.T) *mockKeenableServer {
	t.Helper()
	m := &mockKeenableServer{
		monitors: map[string]*mockMonitor{},
	}
	m.server = httptest.NewServer(http.HandlerFunc(m.handle))
	t.Cleanup(m.server.Close)
	return m
}

func (m *mockKeenableServer) URL() string {
	return m.server.URL
}

func (m *mockKeenableServer) deleteOutOfBand(id string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if mon, ok := m.monitors[id]; ok {
		mon.Status = "deleted"
		now := "2026-12-29T16:30:00Z"
		until := "2027-01-28T16:30:00Z"
		mon.DeletedAt = &now
		mon.RestorableUntil = &until
		mon.NextDeliveryAt = nil
	}
}

func (m *mockKeenableServer) getStoredWebhookHeaders(id string) map[string]string {
	m.mu.Lock()
	defer m.mu.Unlock()
	mon, ok := m.monitors[id]
	if !ok || mon.storedWebhookHeaders == nil {
		return nil
	}
	cp := make(map[string]string, len(mon.storedWebhookHeaders))
	for k, v := range mon.storedWebhookHeaders {
		cp[k] = v
	}
	return cp
}

func (m *mockKeenableServer) handle(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("X-Request-Id", "req_test_12345")

	switch {
	case r.URL.Path == "/v1/auth/user" && r.Method == http.MethodGet:
		m.handleAuthUser(w, r)
	case r.URL.Path == "/v1/billing" && r.Method == http.MethodGet:
		m.handleBilling(w, r)
	case (r.URL.Path == "/v1/search" || r.URL.Path == "/v1/search/public") && r.Method == http.MethodPost:
		m.handleSearch(w, r)
	case (r.URL.Path == "/v1/fetch" || r.URL.Path == "/v1/fetch/public") && r.Method == http.MethodPost:
		m.handleFetch(w, r)
	case r.URL.Path == "/v2/monitors" && r.Method == http.MethodPost:
		m.handleMonitorCreate(w, r)
	case r.URL.Path == "/v2/monitors" && r.Method == http.MethodGet:
		m.handleMonitorList(w, r)
	case strings.HasPrefix(r.URL.Path, "/v2/monitors/"):
		id := strings.TrimPrefix(r.URL.Path, "/v2/monitors/")
		switch r.Method {
		case http.MethodGet:
			m.handleMonitorGet(w, r, id)
		case http.MethodPatch:
			m.handleMonitorPatch(w, r, id)
		case http.MethodDelete:
			m.handleMonitorDelete(w, r, id)
		default:
			writeAPIError(w, http.StatusMethodNotAllowed, "method_not_allowed", "Method not allowed")
		}
	default:
		writeAPIError(w, http.StatusNotFound, "not_found", "Endpoint not found: "+r.URL.Path)
	}
}

func requireTestAuth(w http.ResponseWriter, r *http.Request) bool {
	if r.Header.Get("X-API-Key") != testAPIKey {
		writeAPIError(w, http.StatusUnauthorized, "invalid_api_key", "Valid API key required")
		return false
	}
	return true
}

func (m *mockKeenableServer) handleAuthUser(w http.ResponseWriter, r *http.Request) {
	if !requireTestAuth(w, r) {
		return
	}
	_ = json.NewEncoder(w).Encode(map[string]any{
		"user_id":      "usr_123",
		"email":        "ada@example.com",
		"display_name": "Ada Lovelace",
		"org_id":       "org_456",
		"org_name":     "Analytical Engines",
	})
}

func (m *mockKeenableServer) handleBilling(w http.ResponseWriter, r *http.Request) {
	authed := r.Header.Get("X-API-Key") == testAPIKey
	prices := []map[string]any{
		{
			"sku":  "search.pro",
			"unit": "search",
			"unit_price": map[string]any{
				"amount":         0.004,
				"amount_decimal": "0.004",
				"currency":       "usd",
			},
		},
		{
			"sku":  "fetch",
			"unit": "page",
			"unit_price": map[string]any{
				"amount":         0.004,
				"amount_decimal": "0.004",
				"currency":       "usd",
			},
		},
	}

	resp := map[string]any{
		"object":  "billing",
		"prices":  prices,
		"account": nil,
	}

	if authed {
		prices[0]["list_unit_price"] = map[string]any{
			"amount":         0.004,
			"amount_decimal": "0.004",
			"currency":       "usd",
		}
		prices[0]["source"] = "list"
		prices[0]["variants"] = []map[string]any{
			{
				"snippets":    true,
				"data_policy": "zdr",
				"unit_price": map[string]any{
					"amount":         0.006,
					"amount_decimal": "0.006",
					"currency":       "usd",
				},
				"source": "contract",
			},
		}
		resp["account"] = map[string]any{
			"balance": map[string]any{
				"available": map[string]any{
					"amount":         42.5,
					"amount_decimal": "42.5",
					"currency":       "usd",
				},
			},
			"billing_url": "https://app.keenable.ai/console/billing",
			"as_of":       "2026-12-29T16:00:00Z",
		}
	}

	_ = json.NewEncoder(w).Encode(resp)
}

func (m *mockKeenableServer) handleSearch(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path == "/v1/search" && !requireTestAuth(w, r) {
		return
	}
	if r.URL.Path == "/v1/search/public" && r.Header.Get("X-Keenable-Title") == "" {
		writeAPIError(w, http.StatusBadRequest, "missing_title", "X-Keenable-Title header is required for public endpoints")
		return
	}

	var body map[string]any
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeAPIError(w, http.StatusBadRequest, "invalid_request", err.Error())
		return
	}

	query, _ := body["query"].(string)
	mode, _ := body["mode"].(string)
	if mode == "" {
		mode = "pro"
	}

	_ = json.NewEncoder(w).Encode(map[string]any{
		"id":    "srh_alpha-beta-gamma-delta",
		"query": query,
		"mode":  mode,
		"results": []map[string]any{
			{
				"id":           "srh_alpha-beta-gamma-delta.1",
				"title":        "Grid-Scale Battery Storage Report",
				"url":          "https://energy.example.com/batteries",
				"snippet":      "Utility-scale LFP installations doubled in 2026.",
				"published_at": "2026-10-30T00:00:00Z",
				"acquired_at":  "2026-11-01T12:00:00Z",
				"image":        "https://energy.example.com/og.png",
				"favicon":      "https://energy.example.com/favicon.ico",
				"images": []map[string]any{
					{"url": "https://energy.example.com/chart.png", "alt": "Storage chart"},
				},
			},
		},
		"warnings": []map[string]any{},
	})
}

func (m *mockKeenableServer) handleFetch(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path == "/v1/fetch" && !requireTestAuth(w, r) {
		return
	}
	if r.URL.Path == "/v1/fetch/public" && r.Header.Get("X-Keenable-Title") == "" {
		writeAPIError(w, http.StatusBadRequest, "missing_title", "X-Keenable-Title header is required")
		return
	}

	var body struct {
		URLs []string `json:"urls"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeAPIError(w, http.StatusBadRequest, "invalid_request", err.Error())
		return
	}

	results := make([]map[string]any, 0, len(body.URLs))
	okCount := 0
	for i, u := range body.URLs {
		if strings.Contains(u, "paywalled.example.com") {
			results = append(results, map[string]any{
				"id":     fmt.Sprintf("fch_mock-fetch.%d", i+1),
				"url":    u,
				"status": "failed",
				"error": map[string]any{
					"status":    422,
					"error":     "Paywalled",
					"code":      "target_paywalled",
					"type":      "target_error",
					"message":   "Page requires a subscription",
					"retryable": false,
				},
			})
			continue
		}
		okCount++
		results = append(results, map[string]any{
			"id":          fmt.Sprintf("fch_mock-fetch.%d", i+1),
			"url":         u,
			"status":      "ok",
			"title":       "Example Page Title",
			"content":     "# Example Markdown\n\nClean content extracted.",
			"description": "An example description.",
			"author":      "Jane Doe",
			"truncated":   false,
			"total_chars": 46,
			"stale":       false,
			"links": []map[string]any{
				{"url": "https://example.com/docs", "text": "Docs"},
			},
			"images": []map[string]any{
				{"url": "https://example.com/hero.png", "alt": "Hero"},
			},
		})
	}

	status := "ok"
	if okCount == 0 {
		status = "failed"
	} else if okCount < len(body.URLs) {
		status = "partial"
	}

	_ = json.NewEncoder(w).Encode(map[string]any{
		"id":      "fch_mock-fetch",
		"status":  status,
		"results": results,
	})
}

func (m *mockKeenableServer) handleMonitorCreate(w http.ResponseWriter, r *http.Request) {
	if !requireTestAuth(w, r) {
		return
	}

	var raw map[string]any
	if err := json.NewDecoder(r.Body).Decode(&raw); err != nil {
		writeAPIError(w, http.StatusBadRequest, "invalid_request", err.Error())
		return
	}

	searchMap, _ := raw["search"].(map[string]any)
	query, _ := searchMap["query"].(string)
	if query == "" {
		writeAPIError(w, http.StatusBadRequest, "invalid_request", "search.query is required")
		return
	}

	m.mu.Lock()
	defer m.mu.Unlock()

	m.seq++
	id := fmt.Sprintf("mon_%03d", m.seq)

	name, _ := raw["name"].(string)
	if name == "" {
		name = query
	}

	ms := mockSearch{
		Query:      query,
		Moderation: "moderate",
	}
	if obj, ok := searchMap["objective"].(string); ok && obj != "" {
		ms.Objective = &obj
	}
	if ex, ok := searchMap["exclude_domains"].([]any); ok {
		for _, item := range ex {
			if s, ok := item.(string); ok {
				ms.ExcludeDomains = append(ms.ExcludeDomains, s)
			}
		}
	}
	if mod, ok := searchMap["moderation"].(string); ok && mod != "" {
		ms.Moderation = mod
	}

	schedule := normalizeMockSchedule(raw["schedule"])

	defaultMax := 10
	maxResults := &defaultMax
	if val, present := raw["max_results"]; present {
		if val == nil {
			maxResults = nil
		} else if f, ok := val.(float64); ok {
			n := int(f)
			maxResults = &n
		}
	}

	var snippetMax *int
	if val, ok := raw["snippet_max_length"].(float64); ok {
		n := int(val)
		snippetMax = &n
	}

	minImportance, _ := raw["min_importance"].(string)
	if minImportance == "" {
		minImportance = "regular"
	}

	dedup := true
	if val, ok := raw["deduplicate"].(bool); ok {
		dedup = val
	}

	var metadata map[string]string
	if rawMeta, ok := raw["metadata"].(map[string]any); ok {
		metadata = map[string]string{}
		for k, v := range rawMeta {
			if sv, ok := v.(string); ok {
				metadata[k] = sv
			}
		}
	}

	var wh *mockWebhook
	var storedHeaders map[string]string
	var storedSecret string
	if rawWH, ok := raw["webhook"].(map[string]any); ok && rawWH != nil {
		urlStr, _ := rawWH["url"].(string)
		events := extractStringSlice(rawWH["events"])
		if len(events) == 0 {
			events = []string{"monitor.delivered"}
		}
		if rawHdrs, ok := rawWH["headers"].(map[string]any); ok {
			storedHeaders = map[string]string{}
			for k, v := range rawHdrs {
				if sv, ok := v.(string); ok {
					storedHeaders[k] = sv
				}
			}
		}
		m.secretSeq++
		storedSecret = fmt.Sprintf("whsec_mock_%03d", m.secretSeq)
		wh = &mockWebhook{
			URL:    urlStr,
			Events: events,
		}
	}

	var nextDelivery *string
	if schedule != "live" {
		ts := "2026-12-29T16:40:00Z"
		nextDelivery = &ts
	}

	mon := &mockMonitor{
		ID:                   id,
		Name:                 name,
		Search:               ms,
		Status:               "active",
		Schedule:             schedule,
		Webhook:              wh,
		MaxResults:           maxResults,
		SnippetMaxLength:     snippetMax,
		MinImportance:        minImportance,
		Deduplicate:          dedup,
		Metadata:             metadata,
		NextDeliveryAt:       nextDelivery,
		CreatedAt:            "2026-12-29T16:30:00Z",
		UpdatedAt:            "2026-12-29T16:30:00Z",
		storedWebhookHeaders: storedHeaders,
		storedWebhookSecret:  storedSecret,
	}

	m.monitors[id] = mon
	m.monitorOrder = append([]string{id}, m.monitorOrder...)

	w.WriteHeader(http.StatusCreated)
	_ = json.NewEncoder(w).Encode(cloneMonitorForResponse(mon, true, false))
}

func (m *mockKeenableServer) handleMonitorGet(w http.ResponseWriter, r *http.Request, id string) {
	if !requireTestAuth(w, r) {
		return
	}

	m.mu.Lock()
	defer m.mu.Unlock()

	mon, ok := m.monitors[id]
	if !ok || mon.Status == "deleted" {
		writeAPIError(w, http.StatusNotFound, "not_found", "Monitor not found")
		return
	}

	includeActivity := r.URL.Query().Get("activity") == "true"
	_ = json.NewEncoder(w).Encode(cloneMonitorForResponse(mon, false, includeActivity))
}

func (m *mockKeenableServer) handleMonitorPatch(w http.ResponseWriter, r *http.Request, id string) {
	if !requireTestAuth(w, r) {
		return
	}

	var raw map[string]any
	if err := json.NewDecoder(r.Body).Decode(&raw); err != nil {
		writeAPIError(w, http.StatusBadRequest, "invalid_request", err.Error())
		return
	}

	m.mu.Lock()
	defer m.mu.Unlock()

	mon, ok := m.monitors[id]
	if !ok || mon.Status == "deleted" {
		writeAPIError(w, http.StatusNotFound, "not_found", "Monitor not found")
		return
	}
	m.lastPatchBody = raw

	if v, ok := raw["name"].(string); ok {
		mon.Name = v
	}
	if v, ok := raw["status"].(string); ok {
		mon.Status = v
		if v == "paused" {
			mon.PausedReason = "client"
			mon.NextDeliveryAt = nil
		} else {
			mon.PausedReason = ""
			if mon.Schedule != "live" {
				ts := "2026-12-29T16:45:00Z"
				mon.NextDeliveryAt = &ts
			}
		}
	}
	if searchPatch, ok := raw["search"].(map[string]any); ok {
		if q, ok := searchPatch["query"].(string); ok {
			mon.Search.Query = q
		}
		if obj, present := searchPatch["objective"]; present {
			if obj == nil {
				mon.Search.Objective = nil
			} else if s, ok := obj.(string); ok {
				mon.Search.Objective = &s
			}
		}
		if ex, present := searchPatch["exclude_domains"]; present {
			if ex == nil {
				mon.Search.ExcludeDomains = nil
			} else {
				mon.Search.ExcludeDomains = extractStringSlice(ex)
			}
		}
		if mod, ok := searchPatch["moderation"].(string); ok {
			if mod == "" {
				mon.Search.Moderation = "moderate"
			} else {
				mon.Search.Moderation = mod
			}
		}
	}
	if sched, present := raw["schedule"]; present {
		if sched == nil {
			writeAPIError(w, http.StatusBadRequest, "invalid_request", "schedule cannot be null")
			return
		}
		mon.Schedule = normalizeMockSchedule(sched)
		if mon.Schedule == "live" || mon.Status == "paused" {
			mon.NextDeliveryAt = nil
		} else {
			ts := "2026-12-29T16:45:00Z"
			mon.NextDeliveryAt = &ts
		}
	}

	issuedNewSecret := false
	if whVal, present := raw["webhook"]; present {
		if whVal == nil {
			mon.Webhook = nil
			mon.storedWebhookHeaders = nil
			mon.storedWebhookSecret = ""
		} else if whMap, ok := whVal.(map[string]any); ok {
			urlStr, _ := whMap["url"].(string)
			events := extractStringSlice(whMap["events"])
			if len(events) == 0 {
				events = []string{"monitor.delivered"}
			}
			if hdrVal, hdrPresent := whMap["headers"]; hdrPresent {
				if hdrVal == nil {
					mon.storedWebhookHeaders = nil
				} else if hdrMap, ok := hdrVal.(map[string]any); ok {
					mon.storedWebhookHeaders = map[string]string{}
					for k, v := range hdrMap {
						if sv, ok := v.(string); ok {
							mon.storedWebhookHeaders[k] = sv
						}
					}
				}
			}
			if mon.Webhook == nil {
				m.secretSeq++
				mon.storedWebhookSecret = fmt.Sprintf("whsec_mock_%03d", m.secretSeq)
				issuedNewSecret = true
			}
			mon.Webhook = &mockWebhook{
				URL:    urlStr,
				Events: events,
			}
		}
	}

	if val, present := raw["max_results"]; present {
		if val == nil {
			mon.MaxResults = nil
		} else if f, ok := val.(float64); ok {
			n := int(f)
			mon.MaxResults = &n
		}
	}
	if val, present := raw["snippet_max_length"]; present {
		if val == nil {
			mon.SnippetMaxLength = nil
		} else if f, ok := val.(float64); ok {
			n := int(f)
			mon.SnippetMaxLength = &n
		}
	}
	if val, ok := raw["min_importance"].(string); ok {
		mon.MinImportance = val
	}
	if val, ok := raw["deduplicate"].(bool); ok {
		mon.Deduplicate = val
	}
	if rawMeta, present := raw["metadata"]; present {
		if metaMap, ok := rawMeta.(map[string]any); ok {
			mon.Metadata = map[string]string{}
			for k, v := range metaMap {
				if sv, ok := v.(string); ok {
					mon.Metadata[k] = sv
				}
			}
		}
	}

	mon.UpdatedAt = "2026-12-29T16:35:00Z"
	_ = json.NewEncoder(w).Encode(cloneMonitorForResponse(mon, issuedNewSecret, false))
}

func (m *mockKeenableServer) handleMonitorDelete(w http.ResponseWriter, r *http.Request, id string) {
	if !requireTestAuth(w, r) {
		return
	}

	m.mu.Lock()
	defer m.mu.Unlock()

	mon, ok := m.monitors[id]
	if !ok || mon.Status == "deleted" {
		writeAPIError(w, http.StatusNotFound, "not_found", "Monitor not found")
		return
	}
	mon.Status = "deleted"
	now := "2026-12-29T16:40:00Z"
	until := "2027-01-28T16:40:00Z"
	mon.DeletedAt = &now
	mon.RestorableUntil = &until
	mon.NextDeliveryAt = nil

	_ = json.NewEncoder(w).Encode(cloneMonitorForResponse(mon, false, false))
}

func (m *mockKeenableServer) handleMonitorList(w http.ResponseWriter, r *http.Request) {
	if !requireTestAuth(w, r) {
		return
	}

	m.mu.Lock()
	defer m.mu.Unlock()

	q := r.URL.Query()
	statusFilter := q.Get("status")
	nameFilter := strings.ToLower(q.Get("name"))
	metaFilters := map[string]string{}
	for key, vals := range q {
		if strings.HasPrefix(key, "metadata[") && strings.HasSuffix(key, "]") && len(vals) > 0 {
			mk := strings.TrimSuffix(strings.TrimPrefix(key, "metadata["), "]")
			metaFilters[mk] = vals[0]
		}
	}

	var matched []*mockMonitor
	for _, id := range m.monitorOrder {
		mon := m.monitors[id]
		if statusFilter == "" {
			if mon.Status == "deleted" {
				continue
			}
		} else if mon.Status != statusFilter {
			continue
		}
		if nameFilter != "" && !strings.Contains(strings.ToLower(mon.Name), nameFilter) {
			continue
		}
		metaOK := true
		for k, v := range metaFilters {
			if mon.Metadata[k] != v {
				metaOK = false
				break
			}
		}
		if !metaOK {
			continue
		}
		matched = append(matched, cloneMonitorForResponse(mon, false, false))
	}

	// Simulate cursor pagination (page size 1) so ListAll pagination is exercised.
	start := 0
	if cur := q.Get("cursor"); cur != "" {
		for idx, mon := range matched {
			if mon.ID == cur {
				start = idx + 1
				break
			}
		}
	}

	page := []*mockMonitor{}
	var nextCursor *string
	hasMore := false
	if start < len(matched) {
		end := start + 1
		if end > len(matched) {
			end = len(matched)
		}
		page = matched[start:end]
		if end < len(matched) {
			hasMore = true
			lastID := page[len(page)-1].ID
			nextCursor = &lastID
		}
	}

	_ = json.NewEncoder(w).Encode(map[string]any{
		"data":        page,
		"has_more":    hasMore,
		"next_cursor": nextCursor,
	})
}

func cloneMonitorForResponse(mon *mockMonitor, includeSecret bool, includeActivity bool) *mockMonitor {
	cp := *mon
	cp.storedWebhookHeaders = nil
	cp.storedWebhookSecret = ""
	if mon.Webhook != nil {
		whCopy := *mon.Webhook
		whCopy.Events = append([]string(nil), mon.Webhook.Events...)
		sort.Strings(whCopy.Events)
		if includeSecret {
			whCopy.Secret = mon.storedWebhookSecret
		} else {
			whCopy.Secret = ""
		}
		cp.Webhook = &whCopy
	}
	if includeActivity {
		cp.Activity = &mockActivity{
			Active:       1,
			Empty:        4,
			WithMatches:  3,
			ByImportance: map[string]int{"notable": 5, "major": 1},
			Days: []mockActivityDay{
				{
					Date:       "2026-12-28",
					Deliveries: 2,
					Results:    4,
					Spend: mockMoney{
						Amount:        0.004,
						AmountDecimal: "0.004",
						Currency:      "usd",
					},
				},
			},
		}
	}
	return &cp
}

func normalizeMockSchedule(raw any) any {
	if raw == nil {
		return map[string]any{"interval": "10m"}
	}
	if s, ok := raw.(string); ok && s == "live" {
		return "live"
	}
	if m, ok := raw.(map[string]any); ok {
		if cron, ok := m["cron"].(string); ok && cron != "" {
			tz, _ := m["timezone"].(string)
			if tz == "" {
				tz = "UTC"
			}
			return map[string]any{"cron": cron, "timezone": tz}
		}
		if iv, ok := m["interval"].(string); ok && iv != "" {
			return map[string]any{"interval": iv}
		}
	}
	return map[string]any{"interval": "10m"}
}

func extractStringSlice(raw any) []string {
	arr, ok := raw.([]any)
	if !ok {
		return nil
	}
	out := make([]string, 0, len(arr))
	for _, v := range arr {
		if s, ok := v.(string); ok {
			out = append(out, s)
		}
	}
	return out
}

func writeAPIError(w http.ResponseWriter, status int, code, msg string) {
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(map[string]any{
		"error":      code,
		"code":       code,
		"message":    msg,
		"request_id": "req_err_test",
	})
}
