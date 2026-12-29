data "keenable_monitors" "research_active" {
  status = "active"
  metadata = {
    team = "research"
  }
}

output "research_monitor_ids" {
  value = [for m in data.keenable_monitors.research_active.monitors : m.id]
}
