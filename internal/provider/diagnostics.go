// Copyright (c) Saul O'Driscoll
// SPDX-License-Identifier: MPL-2.0

package provider

import (
	"errors"
	"fmt"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework/diag"
	keenable "github.com/keenableai/keenable-sdk/go"
)

// addAPIError converts a Keenable SDK error into a structured Terraform error diagnostic
// that preserves the API error code, request ID, fix guidance, and documentation URL.
func addAPIError(diags *diag.Diagnostics, summary string, err error) {
	if err == nil {
		return
	}

	var apiErr *keenable.APIError
	if errors.As(err, &apiErr) {
		var parts []string
		switch {
		case apiErr.Body != "":
			parts = append(parts, apiErr.Body)
		case apiErr.Title != "":
			parts = append(parts, apiErr.Title)
		default:
			parts = append(parts, apiErr.Error())
		}

		var meta []string
		if apiErr.StatusCode > 0 {
			meta = append(meta, fmt.Sprintf("status=%d", apiErr.StatusCode))
		}
		if apiErr.APICode != "" {
			meta = append(meta, fmt.Sprintf("code=%s", apiErr.APICode))
		}
		if apiErr.Param != "" {
			meta = append(meta, fmt.Sprintf("param=%s", apiErr.Param))
		}
		if apiErr.RequestID != "" {
			meta = append(meta, fmt.Sprintf("request_id=%s", apiErr.RequestID))
		}
		if len(meta) > 0 {
			parts = append(parts, "("+strings.Join(meta, ", ")+")")
		}

		detail := strings.Join(parts, " ")
		if apiErr.Reason != "" {
			detail += "\nReason: " + apiErr.Reason
		}
		if apiErr.Fix != "" {
			detail += "\nFix: " + apiErr.Fix
		}
		if apiErr.DocsURL != "" {
			detail += "\nDocs: " + apiErr.DocsURL
		}

		diags.AddError(summary, detail)
		return
	}

	diags.AddError(summary, err.Error())
}

// requireAPIKey adds a clear error diagnostic if the client is operating without an API key.
func requireAPIKey(diags *diag.Diagnostics, resourceOrDataSource string, keyless bool) bool {
	if !keyless {
		return true
	}
	diags.AddError(
		"Missing Keenable API Key",
		fmt.Sprintf(
			"%s requires a Keenable API key. Set api_key in the provider configuration or export the KEENABLE_API_KEY environment variable.",
			resourceOrDataSource,
		),
	)
	return false
}
