resource "keenable_monitor" "battery_funding" {
  name               = "Grid-Scale Battery Funding"
  status             = "active"
  max_results        = 20
  snippet_max_length = 600
  min_importance     = "notable"
  deduplicate        = true

  search = {
    query           = "grid-scale battery storage project financing"
    objective       = "Match announcements of utility-scale battery deployments or financings over $25M."
    exclude_domains = ["press-release-spam.example.com"]
    moderation      = "moderate"
  }

  schedule = {
    cron     = "0 8 * * *"
    timezone = "Europe/Zurich"
  }

  webhook = {
    url    = "https://hooks.example.com/keenable"
    events = ["monitor.delivered", "monitor.paused"]
    headers = {
      Authorization = "Bearer ${var.webhook_receiver_token}"
    }
  }

  metadata = {
    team = "research"
    env  = "prod"
  }
}

output "webhook_signing_secret" {
  value     = keenable_monitor.battery_funding.webhook.secret
  sensitive = true
}
