resource "pulsenote_monitor" "api" {
  name            = "Public API"
  url             = "https://api.example.com/health"
  expected_status = 200
}

resource "pulsenote_monitor" "nightly_backup" {
  type             = "heartbeat"
  name             = "Nightly backup"
  interval_seconds = 86400 # the job runs once a day
  grace_seconds    = 3600  # and may be an hour late
}

# Call it at the end of the job: curl -fsS "$PING_URL" (or "$PING_URL/fail").
output "backup_ping_url" {
  value     = pulsenote_monitor.nightly_backup.ping_url
  sensitive = true
}
