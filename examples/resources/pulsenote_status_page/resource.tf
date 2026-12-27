resource "pulsenote_status_page" "public" {
  title        = "Acme status"
  slug         = "acme"
  description  = "Live status of Acme's API and website."
  is_published = true

  # In display order. display_name is what the public sees; it defaults to
  # the monitor's own name.
  monitors = [
    { monitor_id = pulsenote_monitor.api.id, display_name = "API" },
    { monitor_id = pulsenote_monitor.nightly_backup.id, display_name = "Backups" },
  ]
}

output "status_page_url" {
  value = pulsenote_status_page.public.public_url
}
