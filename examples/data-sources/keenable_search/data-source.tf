data "keenable_search" "battery_storage" {
  query              = "grid-scale battery storage"
  mode               = "pro"
  max_results        = 5
  snippet_max_length = 300
  published_after    = "30d"
}

output "top_result_url" {
  value = data.keenable_search.battery_storage.results[0].url
}
