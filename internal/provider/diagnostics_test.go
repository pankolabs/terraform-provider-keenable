// Copyright (c) Saul O'Driscoll
// SPDX-License-Identifier: MPL-2.0

package provider

import (
	"errors"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/diag"
	keenable "github.com/keenableai/keenable-sdk/go"
)

func TestAddAPIErrorStructured(t *testing.T) {
	var diags diag.Diagnostics
	addAPIError(&diags, "Failed Request", &keenable.APIError{
		StatusCode: 400,
		Body:       "Invalid exclude_domains entry",
		APICode:    "invalid_parameter",
		Param:      "exclude_domains",
		RequestID:  "req_abc123",
		Reason:     "paths are not allowed",
		Fix:        "Pass only the host name.",
		DocsURL:    "https://docs.keenable.ai/errors#invalid-parameter",
	})

	if !diags.HasError() || len(diags) != 1 {
		t.Fatalf("expected 1 error diagnostic, got %d", len(diags))
	}
	detail := diags[0].Detail()
	for _, want := range []string{
		"Invalid exclude_domains entry",
		"status=400",
		"code=invalid_parameter",
		"param=exclude_domains",
		"request_id=req_abc123",
		"Reason: paths are not allowed",
		"Fix: Pass only the host name.",
		"Docs: https://docs.keenable.ai/errors#invalid-parameter",
	} {
		if !strings.Contains(detail, want) {
			t.Errorf("expected diagnostic detail to contain %q, got:\n%s", want, detail)
		}
	}
}

func TestAddAPIErrorPlain(t *testing.T) {
	var diags diag.Diagnostics
	addAPIError(&diags, "Network Error", errors.New("connection refused"))
	if !diags.HasError() || diags[0].Detail() != "connection refused" {
		t.Fatalf("unexpected diagnostic: %+v", diags)
	}
}
