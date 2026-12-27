data "pulsenote_monitor" "website" {
  name = "www.example.com"
}

resource "pulsenote_status_page" "public" {
  title    = "Acme status"
  monitors = [{ monitor_id = data.pulsenote_monitor.website.id, display_name = "Website" }]
}
