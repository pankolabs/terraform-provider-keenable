// Copyright (c) Saul O'Driscoll
// SPDX-License-Identifier: MPL-2.0

package provider

import (
	"fmt"
	"regexp"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
)

func TestDataSourcesAuthenticated(t *testing.T) {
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

resource "keenable_monitor" "m1" {
  name = "Alpha Monitor"
  search = { query = "quantum networking" }
  metadata = { team = "research" }
}

resource "keenable_monitor" "m2" {
  name = "Beta Monitor"
  search = { query = "solid state batteries" }
  metadata = { team = "research" }
}

data "keenable_monitor" "single" {
  id               = keenable_monitor.m1.id
  include_activity = true
}

data "keenable_monitors" "filtered" {
  metadata = { team = "research" }
  depends_on = [keenable_monitor.m1, keenable_monitor.m2]
}

data "keenable_user" "me" {}

data "keenable_billing" "current" {}

data "keenable_search" "batteries" {
  query       = "grid-scale battery storage"
  mode        = "pro"
  max_results = 5
  max_images  = 1
}

data "keenable_fetch" "pages" {
  urls   = ["https://example.com/article", "https://paywalled.example.com/secret"]
  links  = 5
  images = 2
}
`, testAPIKey, srv.URL()),
				Check: resource.ComposeAggregateTestCheckFunc(
					// keenable_monitor data source + activity
					resource.TestCheckResourceAttr("data.keenable_monitor.single", "name", "Alpha Monitor"),
					resource.TestCheckResourceAttr("data.keenable_monitor.single", "activity.active", "1"),
					resource.TestCheckResourceAttr("data.keenable_monitor.single", "activity.with_matches", "3"),
					resource.TestCheckResourceAttr("data.keenable_monitor.single", "activity.by_importance.notable", "5"),
					resource.TestCheckResourceAttr("data.keenable_monitor.single", "activity.days.#", "1"),
					resource.TestCheckResourceAttr("data.keenable_monitor.single", "activity.days.0.spend.amount_decimal", "0.004"),
					// keenable_monitors data source (verifies cursor pagination across 2 items!)
					resource.TestCheckResourceAttr("data.keenable_monitors.filtered", "monitors.#", "2"),
					// keenable_user data source
					resource.TestCheckResourceAttr("data.keenable_user.me", "user_id", "usr_123"),
					resource.TestCheckResourceAttr("data.keenable_user.me", "email", "ada@example.com"),
					resource.TestCheckResourceAttr("data.keenable_user.me", "org_id", "org_456"),
					resource.TestCheckResourceAttr("data.keenable_user.me", "org_name", "Analytical Engines"),
					// keenable_billing data source (authenticated)
					resource.TestCheckResourceAttr("data.keenable_billing.current", "prices.#", "2"),
					resource.TestCheckResourceAttr("data.keenable_billing.current", "prices.0.sku", "search.pro"),
					resource.TestCheckResourceAttr("data.keenable_billing.current", "prices.0.variants.#", "1"),
					resource.TestCheckResourceAttr("data.keenable_billing.current", "account.available_balance.amount_decimal", "42.5"),
					// keenable_search data source
					resource.TestCheckResourceAttr("data.keenable_search.batteries", "id", "srh_alpha-beta-gamma-delta"),
					resource.TestCheckResourceAttr("data.keenable_search.batteries", "mode_used", "pro"),
					resource.TestCheckResourceAttr("data.keenable_search.batteries", "results.#", "1"),
					resource.TestCheckResourceAttr("data.keenable_search.batteries", "results.0.title", "Grid-Scale Battery Storage Report"),
					// keenable_fetch data source (partial result without failing)
					resource.TestCheckResourceAttr("data.keenable_fetch.pages", "status", "partial"),
					resource.TestCheckResourceAttr("data.keenable_fetch.pages", "results.#", "2"),
					resource.TestCheckResourceAttr("data.keenable_fetch.pages", "results.0.status", "ok"),
					resource.TestCheckResourceAttr("data.keenable_fetch.pages", "results.0.links.#", "1"),
					resource.TestCheckResourceAttr("data.keenable_fetch.pages", "results.1.status", "failed"),
					resource.TestCheckResourceAttr("data.keenable_fetch.pages", "results.1.error.code", "target_paywalled"),
				),
			},
		},
	})
}

func TestDataSourcesKeyless(t *testing.T) {
	srv := newMockKeenableServer(t)

	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: fmt.Sprintf(`
provider "keenable" {
  api_key       = ""
  base_url      = %q
  client_source = "terraform-test-suite"
}

data "keenable_billing" "public" {}

data "keenable_search" "public" {
  query = "keyless search"
}

data "keenable_fetch" "public" {
  urls = ["https://example.com/public"]
}
`, srv.URL()),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("data.keenable_billing.public", "prices.#", "2"),
					resource.TestCheckNoResourceAttr("data.keenable_billing.public", "account"),
					resource.TestCheckResourceAttr("data.keenable_search.public", "results.#", "1"),
					resource.TestCheckResourceAttr("data.keenable_fetch.public", "status", "ok"),
				),
			},
		},
	})
}

func TestFetchDataSourceFailOnPageError(t *testing.T) {
	srv := newMockKeenableServer(t)

	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: fmt.Sprintf(`
provider "keenable" {
  api_key  = ""
  base_url = %q
}

data "keenable_fetch" "strict" {
  urls               = ["https://paywalled.example.com/secret"]
  fail_on_page_error = true
}
`, srv.URL()),
				ExpectError: regexp.MustCompile("target_paywalled"),
			},
		},
	})
}
