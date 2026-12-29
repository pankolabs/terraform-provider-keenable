// Copyright (c) Saul O'Driscoll
// SPDX-License-Identifier: MPL-2.0

package provider

import (
	"fmt"
	"regexp"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
)

func TestMonitorResourceLifecycle(t *testing.T) {
	srv := newMockKeenableServer(t)

	var firstSecret string

	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			// 1. Create with minimal defaults.
			{
				Config: fmt.Sprintf(`
provider "keenable" {
  api_key  = %q
  base_url = %q
}

resource "keenable_monitor" "test" {
  search = {
    query = "grid-scale battery storage"
  }
}
`, testAPIKey, srv.URL()),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("keenable_monitor.test", "id", "mon_001"),
					resource.TestCheckResourceAttr("keenable_monitor.test", "name", "grid-scale battery storage"),
					resource.TestCheckResourceAttr("keenable_monitor.test", "status", "active"),
					resource.TestCheckResourceAttr("keenable_monitor.test", "search.query", "grid-scale battery storage"),
					resource.TestCheckResourceAttr("keenable_monitor.test", "search.moderation", "moderate"),
					resource.TestCheckResourceAttr("keenable_monitor.test", "schedule.live", "false"),
					resource.TestCheckResourceAttr("keenable_monitor.test", "schedule.interval", "10m"),
					resource.TestCheckResourceAttr("keenable_monitor.test", "max_results", "10"),
					resource.TestCheckResourceAttr("keenable_monitor.test", "no_result_limit", "false"),
					resource.TestCheckResourceAttr("keenable_monitor.test", "min_importance", "regular"),
					resource.TestCheckResourceAttr("keenable_monitor.test", "deduplicate", "true"),
					resource.TestCheckNoResourceAttr("keenable_monitor.test", "webhook"),
				),
			},
			// 2. Import verifies state fidelity.
			{
				ResourceName:      "keenable_monitor.test",
				ImportState:       true,
				ImportStateVerify: true,
			},
			// 3. Full update: live schedule, webhook + write-only headers, no_result_limit, metadata, paused.
			{
				Config: fmt.Sprintf(`
provider "keenable" {
  api_key  = %q
  base_url = %q
}

resource "keenable_monitor" "test" {
  name               = "Battery Funding Watch"
  status             = "paused"
  no_result_limit    = true
  snippet_max_length = 600
  min_importance     = "notable"
  deduplicate        = false

  search = {
    query           = "grid-scale battery storage funding"
    objective       = "Only funding rounds over $10M."
    exclude_domains = ["example.com", ".gov"]
    moderation      = "strict"
  }

  schedule = {
    live = true
  }

  webhook = {
    url    = "https://hooks.example.com/keenable"
    events = ["monitor.delivered", "monitor.paused"]
    headers = {
      Authorization = "Bearer receiver-secret"
    }
  }

  metadata = {
    team = "research"
    env  = "prod"
  }
}
`, testAPIKey, srv.URL()),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("keenable_monitor.test", "name", "Battery Funding Watch"),
					resource.TestCheckResourceAttr("keenable_monitor.test", "status", "paused"),
					resource.TestCheckResourceAttr("keenable_monitor.test", "paused_reason", "client"),
					resource.TestCheckResourceAttr("keenable_monitor.test", "no_result_limit", "true"),
					resource.TestCheckNoResourceAttr("keenable_monitor.test", "max_results"),
					resource.TestCheckResourceAttr("keenable_monitor.test", "snippet_max_length", "600"),
					resource.TestCheckResourceAttr("keenable_monitor.test", "min_importance", "notable"),
					resource.TestCheckResourceAttr("keenable_monitor.test", "deduplicate", "false"),
					resource.TestCheckResourceAttr("keenable_monitor.test", "search.objective", "Only funding rounds over $10M."),
					resource.TestCheckResourceAttr("keenable_monitor.test", "search.moderation", "strict"),
					resource.TestCheckResourceAttr("keenable_monitor.test", "search.exclude_domains.#", "2"),
					resource.TestCheckResourceAttr("keenable_monitor.test", "schedule.live", "true"),
					resource.TestCheckNoResourceAttr("keenable_monitor.test", "schedule.interval"),
					resource.TestCheckResourceAttr("keenable_monitor.test", "webhook.url", "https://hooks.example.com/keenable"),
					resource.TestCheckResourceAttr("keenable_monitor.test", "webhook.events.#", "2"),
					resource.TestCheckResourceAttr("keenable_monitor.test", "webhook.secret", "whsec_mock_001"),
					resource.TestCheckResourceAttr("keenable_monitor.test", "metadata.team", "research"),
					func(s *terraform.State) error {
						firstSecret = s.RootModule().Resources["keenable_monitor.test"].Primary.Attributes["webhook.secret"]
						hdrs := srv.getStoredWebhookHeaders("mon_001")
						if hdrs["Authorization"] != "Bearer receiver-secret" {
							return fmt.Errorf("expected stored Authorization header, got %v", hdrs)
						}
						return nil
					},
				),
			},
			// 4. Update cron schedule + resume + keep webhook secret preserved across update.
			{
				Config: fmt.Sprintf(`
provider "keenable" {
  api_key  = %q
  base_url = %q
}

resource "keenable_monitor" "test" {
  name        = "Battery Funding Watch"
  status      = "active"
  max_results = 25

  search = {
    query = "grid-scale battery storage funding"
  }

  schedule = {
    cron = "0 8 * * *"
  }

  webhook = {
    url = "https://hooks.example.com/keenable-v2"
  }
}
`, testAPIKey, srv.URL()),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("keenable_monitor.test", "status", "active"),
					resource.TestCheckNoResourceAttr("keenable_monitor.test", "paused_reason"),
					resource.TestCheckResourceAttr("keenable_monitor.test", "max_results", "25"),
					resource.TestCheckResourceAttr("keenable_monitor.test", "no_result_limit", "false"),
					resource.TestCheckNoResourceAttr("keenable_monitor.test", "snippet_max_length"),
					resource.TestCheckNoResourceAttr("keenable_monitor.test", "search.objective"),
					resource.TestCheckResourceAttr("keenable_monitor.test", "schedule.cron", "0 8 * * *"),
					resource.TestCheckResourceAttr("keenable_monitor.test", "schedule.timezone", "UTC"),
					resource.TestCheckResourceAttr("keenable_monitor.test", "webhook.url", "https://hooks.example.com/keenable-v2"),
					resource.TestCheckResourceAttr("keenable_monitor.test", "webhook.events.#", "1"),
					func(s *terraform.State) error {
						gotSecret := s.RootModule().Resources["keenable_monitor.test"].Primary.Attributes["webhook.secret"]
						if gotSecret != firstSecret {
							return fmt.Errorf("expected preserved webhook.secret %q, got %q", firstSecret, gotSecret)
						}
						if hdrs := srv.getStoredWebhookHeaders("mon_001"); len(hdrs) != 0 {
							return fmt.Errorf("expected webhook headers to be cleared on server, got %v", hdrs)
						}
						return nil
					},
				),
			},
			// 5. Remove webhook and verify clean state; then simulate out-of-band delete recovery.
			{
				Config: fmt.Sprintf(`
provider "keenable" {
  api_key  = %q
  base_url = %q
}

resource "keenable_monitor" "test" {
  name = "Battery Funding Watch"

  search = {
    query = "grid-scale battery storage funding"
  }

  schedule = {
    cron     = "0 8 * * *"
    timezone = "Europe/Zurich"
  }
}
`, testAPIKey, srv.URL()),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckNoResourceAttr("keenable_monitor.test", "webhook"),
					resource.TestCheckResourceAttr("keenable_monitor.test", "schedule.timezone", "Europe/Zurich"),
				),
			},
			// 6. Out-of-band soft delete causes Terraform to cleanly recreate the monitor.
			{
				PreConfig: func() {
					srv.deleteOutOfBand("mon_001")
				},
				Config: fmt.Sprintf(`
provider "keenable" {
  api_key  = %q
  base_url = %q
}

resource "keenable_monitor" "test" {
  name = "Battery Funding Watch"

  search = {
    query = "grid-scale battery storage funding"
  }

  schedule = {
    cron     = "0 8 * * *"
    timezone = "Europe/Zurich"
  }
}
`, testAPIKey, srv.URL()),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("keenable_monitor.test", "id", "mon_002"),
					resource.TestCheckResourceAttr("keenable_monitor.test", "status", "active"),
				),
			},
		},
	})
}

func TestMonitorResourceCreatePausedPreservesWebhookSecret(t *testing.T) {
	srv := newMockKeenableServer(t)

	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: fmt.Sprintf(`
provider "keenable" {
  api_key  = %q
  base_url = %q
}

resource "keenable_monitor" "paused" {
  name   = "Paused On Create"
  status = "paused"

  search = {
    query = "european ai regulation"
  }

  webhook = {
    url = "https://hooks.example.com/paused"
  }
}
`, testAPIKey, srv.URL()),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("keenable_monitor.paused", "status", "paused"),
					resource.TestCheckResourceAttr("keenable_monitor.paused", "paused_reason", "client"),
					resource.TestCheckResourceAttr("keenable_monitor.paused", "webhook.secret", "whsec_mock_001"),
				),
			},
		},
	})
}

func TestMonitorResourceValidationErrors(t *testing.T) {
	srv := newMockKeenableServer(t)

	cases := []struct {
		name      string
		config    string
		expectErr *regexp.Regexp
	}{
		{
			name: "conflicting_schedule_modes",
			config: fmt.Sprintf(`
provider "keenable" {
  api_key  = %q
  base_url = %q
}
resource "keenable_monitor" "bad" {
  search = { query = "test" }
  schedule = {
    live     = true
    interval = "10m"
  }
}
`, testAPIKey, srv.URL()),
			expectErr: regexp.MustCompile("Conflicting Schedule Modes"),
		},
		{
			name: "timezone_with_interval",
			config: fmt.Sprintf(`
provider "keenable" {
  api_key  = %q
  base_url = %q
}
resource "keenable_monitor" "bad" {
  search = { query = "test" }
  schedule = {
    interval = "10m"
    timezone = "Europe/Zurich"
  }
}
`, testAPIKey, srv.URL()),
			expectErr: regexp.MustCompile("Invalid Schedule Timezone"),
		},
		{
			name: "no_result_limit_with_max_results",
			config: fmt.Sprintf(`
provider "keenable" {
  api_key  = %q
  base_url = %q
}
resource "keenable_monitor" "bad" {
  search          = { query = "test" }
  no_result_limit = true
  max_results     = 20
}
`, testAPIKey, srv.URL()),
			expectErr: regexp.MustCompile("Conflicting Result Limit Configuration"),
		},
		{
			name: "forbidden_webhook_header",
			config: fmt.Sprintf(`
provider "keenable" {
  api_key  = %q
  base_url = %q
}
resource "keenable_monitor" "bad" {
  search = { query = "test" }
  webhook = {
    url = "https://hooks.example.com/events"
    headers = {
      "Webhook-Signature" = "forged"
    }
  }
}
`, testAPIKey, srv.URL()),
			expectErr: regexp.MustCompile("Forbidden Webhook Header Name"),
		},
		{
			name: "keyless_monitor_rejected",
			config: fmt.Sprintf(`
provider "keenable" {
  api_key  = ""
  base_url = %q
}
resource "keenable_monitor" "bad" {
  search = { query = "test" }
}
`, srv.URL()),
			expectErr: regexp.MustCompile("Missing Keenable API Key"),
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			resource.UnitTest(t, resource.TestCase{
				ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
				Steps: []resource.TestStep{
					{
						Config:      tc.config,
						ExpectError: tc.expectErr,
					},
				},
			})
		})
	}
}
