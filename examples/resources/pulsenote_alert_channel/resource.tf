resource "pulsenote_alert_channel" "slack" {
  type        = "slack"
  name        = "#ops-alerts"
  webhook_url = var.slack_webhook_url
}

resource "pulsenote_alert_channel" "oncall" {
  type   = "email"
  name   = "On-call"
  emails = ["oncall@example.com"]
}

variable "slack_webhook_url" {
  type      = string
  sensitive = true
}
