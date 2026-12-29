// Copyright (c) Saul O'Driscoll
// SPDX-License-Identifier: MPL-2.0

package client

import (
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	keenable "github.com/keenableai/keenable-sdk/go"
)

const (
	// DefaultClientSource is sent in X-Keenable-Title when no custom source is configured.
	DefaultClientSource = "terraform-provider-keenable"

	// DefaultTimeoutSeconds is the default per-request HTTP timeout.
	DefaultTimeoutSeconds = 30

	// DefaultMaxRetries is the default retry budget for transient errors.
	DefaultMaxRetries = 2
)

// Config holds the settings required to construct a Keenable API client.
type Config struct {
	APIKey         string
	BaseURL        string
	ClientSource   string
	TimeoutSeconds int64
	MaxRetries     int64
	Version        string
	HTTPClient     *http.Client
}

// Client wraps the official Keenable Go SDK client with provider-specific helpers.
type Client struct {
	SDK *keenable.Client
}

// New creates a configured Keenable Client.
// When APIKey is empty, the SDK operates in keyless mode (using the /public endpoints
// for search and fetch, and returning public list prices for billing).
func New(cfg Config) (*Client, error) {
	apiKey := strings.TrimSpace(cfg.APIKey)
	baseURL := strings.TrimSpace(cfg.BaseURL)
	if baseURL == "" {
		baseURL = keenable.DefaultBaseURL
	}

	clientSource := strings.TrimSpace(cfg.ClientSource)
	if clientSource == "" {
		clientSource = DefaultClientSource
	}

	timeout := time.Duration(cfg.TimeoutSeconds) * time.Second
	if cfg.TimeoutSeconds <= 0 {
		timeout = DefaultTimeoutSeconds * time.Second
	}

	maxRetries := int(cfg.MaxRetries)
	if cfg.MaxRetries < 0 {
		maxRetries = DefaultMaxRetries
	}

	headers := map[string]string{}
	if cfg.Version != "" {
		headers["X-Terraform-Provider-Version"] = cfg.Version
	}

	// Pass an explicit pointer to apiKey (even when empty) so the SDK does not
	// silently re-read KEENABLE_API_KEY after provider configuration resolved it.
	opts := &keenable.Options{
		APIKey:       &apiKey,
		BaseURL:      &baseURL,
		ClientSource: clientSource,
		Timeout:      timeout,
		MaxRetries:   &maxRetries,
		Headers:      headers,
		HTTPClient:   cfg.HTTPClient,
	}

	sdkClient, err := keenable.New(opts)
	if err != nil {
		return nil, fmt.Errorf("create keenable client: %w", err)
	}

	return &Client{SDK: sdkClient}, nil
}

// Keyless reports whether the client is configured without an API key.
func (c *Client) Keyless() bool {
	if c == nil || c.SDK == nil {
		return true
	}
	return c.SDK.Keyless()
}

// IsNotFound reports whether err is a Keenable HTTP 404 API error.
func IsNotFound(err error) bool {
	var apiErr *keenable.APIError
	if errors.As(err, &apiErr) {
		return apiErr.StatusCode == http.StatusNotFound
	}
	return false
}
