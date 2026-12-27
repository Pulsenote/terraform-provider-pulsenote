# Your own Slack app (recommended): a bot token with chat:write, and a channel.
resource "pulsenote_destination" "ops" {
  type    = "slack"
  name    = "ops"
  token   = var.slack_bot_token
  channel = "#ops"
}

# A signed webhook to your own endpoint.
resource "pulsenote_destination" "billing" {
  type = "webhook"
  name = "billing-events"
  url  = "https://hooks.example.com/pulsenote"
}

# Verify X-Pulsenote-Signature with this secret. It is returned once, at
# creation; store it where your endpoint reads it.
output "billing_signing_secret" {
  value     = pulsenote_destination.billing.signing_secret
  sensitive = true
}

variable "slack_bot_token" {
  type      = string
  sensitive = true
}
