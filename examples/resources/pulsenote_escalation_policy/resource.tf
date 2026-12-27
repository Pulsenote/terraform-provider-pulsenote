resource "pulsenote_escalation_policy" "oncall" {
  name       = "On-call"
  is_default = true

  steps = [
    # The first alert: Slack.
    { after_minutes = 0, alert_channel_ids = [pulsenote_alert_channel.slack.id] },
    # Nobody acknowledged within 15 minutes: e-mail on-call and the owners.
    { after_minutes = 15, alert_channel_ids = [pulsenote_alert_channel.oncall.id], notify_owners_and_admins = true },
  ]

  # Keep reminding every 30 minutes until somebody presses "I'm on it".
  repeat_last_step_minutes = 30
}
