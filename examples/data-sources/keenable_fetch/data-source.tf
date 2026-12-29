data "keenable_fetch" "release_notes" {
  urls               = ["https://docs.keenable.ai/"]
  max_chars          = 2000
  max_age_hours      = 24
  fail_on_page_error = true
}

output "fetched_title" {
  value = data.keenable_fetch.release_notes.results[0].title
}
