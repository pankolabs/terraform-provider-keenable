data "keenable_monitor" "battery_funding" {
  id               = keenable_monitor.battery_funding.id
  include_activity = true
}

output "deliveries_with_matches_7d" {
  value = data.keenable_monitor.battery_funding.activity.with_matches
}
