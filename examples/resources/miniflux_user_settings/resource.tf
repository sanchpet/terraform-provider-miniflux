resource "miniflux_user_settings" "me" {
  timezone                = "Europe/Berlin"
  entry_sorting_direction = "desc"

  # Applied to every feed.
  block_filter_entry_rules = [
    "EntryTitle=(?i)sponsored",
  ]
}
