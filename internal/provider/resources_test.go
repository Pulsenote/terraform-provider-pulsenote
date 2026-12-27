package provider

import (
	"fmt"
	"regexp"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
)

// Unit tests: real Terraform runs (create, refresh, update, import, destroy)
// against fakeAPI. They run without TF_ACC and touch no real account.

func TestDomain(t *testing.T) {
	f := newFakeAPI(t)
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: f.providerConfig() + `
resource "pulsenote_domain" "mail" {
  domain    = "mail.example.com"
  from_name = "Acme"
}`,
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttrSet("pulsenote_domain.mail", "id"),
					resource.TestCheckResourceAttr("pulsenote_domain.mail", "from_email", "noreply@mail.example.com"),
					resource.TestCheckResourceAttr("pulsenote_domain.mail", "status", "PENDING"),
					resource.TestCheckResourceAttr("pulsenote_domain.mail", "is_default", "true"),
					resource.TestCheckResourceAttr("pulsenote_domain.mail", "dns_records.#", "7"),
					resource.TestCheckResourceAttr("pulsenote_domain.mail", "dns_records.0.name", "_pulsenote.mail.example.com"),
					resource.TestCheckResourceAttr("pulsenote_domain.mail", "dns_records.4.type", "MX"),
					resource.TestCheckResourceAttr("pulsenote_domain.mail", "dns_records.4.priority", "10"),
					resource.TestCheckResourceAttr("pulsenote_domain.mail", "dns_record_map.%", "7"),
					resource.TestCheckResourceAttr("pulsenote_domain.mail", "dns_record_map.dkim_2.name", "bbb._domainkey.mail.example.com"),
					resource.TestCheckResourceAttr("pulsenote_domain.mail", "dns_record_map.mail_from_spf.value", "v=spf1 include:amazonses.com ~all"),
					resource.TestCheckResourceAttr("pulsenote_domain.mail", "dns_record_map.mail_from_mx.priority", "10"),
					resource.TestCheckResourceAttr("pulsenote_domain.mail", "dns_record_map.ownership.type", "TXT"),
					resource.TestCheckNoResourceAttr("pulsenote_domain.mail", "dns_records.0.priority"),
				),
			},
			{
				Config: f.providerConfig() + `
resource "pulsenote_domain" "mail" {
  domain     = "mail.example.com"
  from_email = "hello@mail.example.com"
  from_name  = "Acme Billing"
}`,
				ConfigPlanChecks: resource.ConfigPlanChecks{PreApply: []plancheck.PlanCheck{
					plancheck.ExpectResourceAction("pulsenote_domain.mail", plancheck.ResourceActionUpdate),
				}},
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("pulsenote_domain.mail", "from_email", "hello@mail.example.com"),
					resource.TestCheckResourceAttr("pulsenote_domain.mail", "from_name", "Acme Billing"),
				),
			},
			{
				ResourceName:      "pulsenote_domain.mail",
				ImportState:       true,
				ImportStateVerify: true,
			},
			{
				// Import by the domain name as well as by id.
				ResourceName:      "pulsenote_domain.mail",
				ImportState:       true,
				ImportStateId:     "mail.example.com",
				ImportStateVerify: true,
			},
			{
				Config: f.providerConfig() + `
resource "pulsenote_domain" "mail" {
  domain     = "news.example.com"
  from_email = "hello@news.example.com"
  from_name  = "Acme Billing"
}`,
				ConfigPlanChecks: resource.ConfigPlanChecks{PreApply: []plancheck.PlanCheck{
					plancheck.ExpectResourceAction("pulsenote_domain.mail", plancheck.ResourceActionReplace),
				}},
				Check: resource.TestCheckResourceAttr("pulsenote_domain.mail", "domain", "news.example.com"),
			},
		},
		CheckDestroy: func(*terraform.State) error {
			if n := len(f.domains); n != 0 {
				return fmt.Errorf("%d domains left after destroy", n)
			}
			return nil
		},
	})
}

func TestDomainDataSource(t *testing.T) {
	f := newFakeAPI(t)
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{{
			Config: f.providerConfig() + `
resource "pulsenote_domain" "mail" {
  domain = "mail.example.com"
}
data "pulsenote_domain" "by_name" {
  domain     = "mail.example.com"
  depends_on = [pulsenote_domain.mail]
}
data "pulsenote_domain" "by_id" {
  id = pulsenote_domain.mail.id
}`,
			Check: resource.ComposeAggregateTestCheckFunc(
				resource.TestCheckResourceAttrPair("data.pulsenote_domain.by_name", "id", "pulsenote_domain.mail", "id"),
				resource.TestCheckResourceAttr("data.pulsenote_domain.by_id", "domain", "mail.example.com"),
				resource.TestCheckResourceAttr("data.pulsenote_domain.by_id", "dns_records.#", "7"),
			),
		}},
	})
}

func TestMonitorHTTP(t *testing.T) {
	f := newFakeAPI(t)
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: f.providerConfig() + `
resource "pulsenote_monitor" "api" {
  url             = "https://api.example.com/health"
  expected_status = 204
}`,
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("pulsenote_monitor.api", "type", "http"),
					resource.TestCheckResourceAttr("pulsenote_monitor.api", "name", "api.example.com"),
					resource.TestCheckResourceAttr("pulsenote_monitor.api", "interval_seconds", "300"),
					resource.TestCheckResourceAttr("pulsenote_monitor.api", "expected_status", "204"),
					resource.TestCheckResourceAttr("pulsenote_monitor.api", "paused", "false"),
					resource.TestCheckNoResourceAttr("pulsenote_monitor.api", "ping_url"),
				),
			},
			{
				// Removing expected_status must clear it (an explicit null in the PATCH).
				Config: f.providerConfig() + `
resource "pulsenote_monitor" "api" {
  name             = "Public API"
  url              = "https://api.example.com/health"
  interval_seconds = 600
  paused           = true
}`,
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("pulsenote_monitor.api", "name", "Public API"),
					resource.TestCheckResourceAttr("pulsenote_monitor.api", "interval_seconds", "600"),
					resource.TestCheckNoResourceAttr("pulsenote_monitor.api", "expected_status"),
					resource.TestCheckResourceAttr("pulsenote_monitor.api", "paused", "true"),
					resource.TestCheckResourceAttr("pulsenote_monitor.api", "status", "paused"),
				),
			},
			{
				ResourceName:      "pulsenote_monitor.api",
				ImportState:       true,
				ImportStateVerify: true,
			},
			{
				// A plan-floor refusal surfaces the API's message.
				Config: f.providerConfig() + `
resource "pulsenote_monitor" "api" {
  name             = "Public API"
  url              = "https://api.example.com/health"
  interval_seconds = 60
  paused           = true
}`,
				ExpectError: regexp.MustCompile(`intervalSeconds must be at least 300 on this plan`),
			},
		},
	})
}

func TestMonitorHeartbeatAndDataSource(t *testing.T) {
	f := newFakeAPI(t)
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: f.providerConfig() + `
resource "pulsenote_monitor" "backup" {
  type             = "heartbeat"
  name             = "Nightly backup"
  interval_seconds = 86400
  grace_seconds    = 3600
}
data "pulsenote_monitor" "backup" {
  name       = "Nightly backup"
  depends_on = [pulsenote_monitor.backup]
}`,
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestMatchResourceAttr("pulsenote_monitor.backup", "ping_url", regexp.MustCompile(`^https://api\.pulsenote\.eu/ping/`)),
					resource.TestCheckResourceAttr("pulsenote_monitor.backup", "grace_seconds", "3600"),
					resource.TestCheckNoResourceAttr("pulsenote_monitor.backup", "url"),
					resource.TestCheckResourceAttrPair("data.pulsenote_monitor.backup", "id", "pulsenote_monitor.backup", "id"),
					resource.TestCheckResourceAttrPair("data.pulsenote_monitor.backup", "ping_url", "pulsenote_monitor.backup", "ping_url"),
				),
			},
			{
				ResourceName:      "pulsenote_monitor.backup",
				ImportState:       true,
				ImportStateVerify: true,
			},
		},
	})
}

func TestMonitorValidation(t *testing.T) {
	f := newFakeAPI(t)
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: f.providerConfig() + `resource "pulsenote_monitor" "x" {
  type = "http"
}`,
				ExpectError: regexp.MustCompile(`Missing url`),
			},
			{
				Config: f.providerConfig() + `resource "pulsenote_monitor" "x" {
  type = "heartbeat"
  url = "https://example.com"
}`,
				ExpectError: regexp.MustCompile(`url is not used by heartbeats`),
			},
		},
	})
}

// A resource deleted outside Terraform is dropped from state on refresh, and
// the next plan creates it again rather than failing.
func TestMonitorDeletedOutsideTerraform(t *testing.T) {
	f := newFakeAPI(t)
	cfg := f.providerConfig() + `
resource "pulsenote_monitor" "api" {
  url = "https://api.example.com/health"
}`
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{Config: cfg},
			{
				PreConfig: func() {
					f.mu.Lock()
					defer f.mu.Unlock()
					for id := range f.monitors {
						delete(f.monitors, id)
					}
				},
				Config:             cfg,
				PlanOnly:           true,
				ExpectNonEmptyPlan: true,
			},
			{Config: cfg, Check: resource.TestCheckResourceAttrSet("pulsenote_monitor.api", "id")},
		},
	})
}

// 503s are retried with backoff rather than failing the apply.
func TestRetriesTransientErrors(t *testing.T) {
	f := newFakeAPI(t)
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{{
			PreConfig: func() {
				f.mu.Lock()
				f.flaky = 2
				f.mu.Unlock()
			},
			Config: f.providerConfig() + `
resource "pulsenote_monitor" "api" {
  url = "https://api.example.com/health"
}`,
			Check: func(*terraform.State) error {
				if n := f.count("POST /api/v1/monitors"); n != 3 {
					return fmt.Errorf("POST /api/v1/monitors sent %d times, want 3 (two 503s, then success)", n)
				}
				return nil
			},
		}},
	})
}

func TestAPIKeyRefused(t *testing.T) {
	f := newFakeAPI(t)
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{{
			Config: fmt.Sprintf(`
provider "pulsenote" {
  api_key  = "pk_live_wrong"
  base_url = %q
}
resource "pulsenote_monitor" "api" {
  url = "https://api.example.com/health"
}`, f.srv.URL),
			ExpectError: regexp.MustCompile(`(?s)returned 401: Invalid API key.*The API key was refused`),
		}},
	})
}

func TestAlertChannel(t *testing.T) {
	f := newFakeAPI(t)
	slack := f.providerConfig() + `
resource "pulsenote_alert_channel" "slack" {
  type        = "slack"
  name        = "#ops-alerts"
  webhook_url = "https://hooks.slack.com/services/T000/B000/XXXXWXYZ"
}`
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: slack + `
resource "pulsenote_alert_channel" "oncall" {
  type   = "email"
  emails = ["oncall@example.com", "cto@example.com"]
}`,
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("pulsenote_alert_channel.slack", "display_hint", "hooks.slack.com/…/WXYZ"),
					resource.TestCheckResourceAttr("pulsenote_alert_channel.slack", "webhook_url", "https://hooks.slack.com/services/T000/B000/XXXXWXYZ"),
					resource.TestCheckResourceAttr("pulsenote_alert_channel.oncall", "display_hint", "oncall@example.com +1"),
					resource.TestCheckResourceAttr("pulsenote_alert_channel.oncall", "name", "E-mail"),
				),
			},
			{
				// The API hides the URL: an import cannot verify it.
				ResourceName:            "pulsenote_alert_channel.slack",
				ImportState:             true,
				ImportStateVerify:       true,
				ImportStateVerifyIgnore: []string{"webhook_url"},
			},
			{
				// Changing a hidden field replaces the channel; there is no update endpoint.
				Config: slack + `
resource "pulsenote_alert_channel" "oncall" {
  type   = "email"
  emails = ["oncall@example.com"]
}`,
				ConfigPlanChecks: resource.ConfigPlanChecks{PreApply: []plancheck.PlanCheck{
					plancheck.ExpectResourceAction("pulsenote_alert_channel.oncall", plancheck.ResourceActionReplace),
					plancheck.ExpectResourceAction("pulsenote_alert_channel.slack", plancheck.ResourceActionNoop),
				}},
			},
		},
	})
}

// After `terraform import` the state has no webhook URL (the API never returns
// it). The first apply must record it, not delete and recreate the channel,
// and the plan after that must be empty.
func TestAlertChannelImportRecordsWriteOnlyWithoutReplace(t *testing.T) {
	f := newFakeAPI(t)
	f.channels["00000000-0000-4000-8000-000000000999"] = &fakeChannel
	cfg := f.providerConfig() + `
resource "pulsenote_alert_channel" "slack" {
  type        = "slack"
  name        = "#ops-alerts"
  webhook_url = "https://hooks.slack.com/services/T000/B000/XXXXWXYZ"
}`
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config:             cfg,
				ResourceName:       "pulsenote_alert_channel.slack",
				ImportState:        true,
				ImportStateId:      "00000000-0000-4000-8000-000000000999",
				ImportStatePersist: true,
			},
			{
				Config: cfg,
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{plancheck.ExpectResourceAction("pulsenote_alert_channel.slack", plancheck.ResourceActionUpdate)},
				},
				Check: func(*terraform.State) error {
					if n := f.count("POST /api/v1/alert-channels"); n != 0 {
						return fmt.Errorf("channel was recreated (%d creates)", n)
					}
					return nil
				},
			},
			{Config: cfg, PlanOnly: true},
		},
	})
}

var fakeChannel = clientAlertChannel("00000000-0000-4000-8000-000000000999", "slack", "#ops-alerts", "hooks.slack.com/…/WXYZ")

func TestEscalationPolicy(t *testing.T) {
	f := newFakeAPI(t)
	base := f.providerConfig() + `
resource "pulsenote_alert_channel" "slack" {
  type        = "slack"
  webhook_url = "https://hooks.slack.com/services/T000/B000/XXXXWXYZ"
}
`
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: base + `
resource "pulsenote_escalation_policy" "oncall" {
  name       = "On-call"
  is_default = true
  steps = [
    { after_minutes = 0, alert_channel_ids = [pulsenote_alert_channel.slack.id] },
    { after_minutes = 15, notify_owners_and_admins = true },
  ]
  repeat_last_step_minutes = 30
}`,
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("pulsenote_escalation_policy.oncall", "steps.#", "2"),
					resource.TestCheckResourceAttrPair("pulsenote_escalation_policy.oncall", "steps.0.alert_channel_ids.0", "pulsenote_alert_channel.slack", "id"),
					resource.TestCheckResourceAttr("pulsenote_escalation_policy.oncall", "steps.0.notify_owners_and_admins", "false"),
					resource.TestCheckResourceAttr("pulsenote_escalation_policy.oncall", "steps.1.alert_channel_ids.#", "0"),
					resource.TestCheckResourceAttr("pulsenote_escalation_policy.oncall", "is_default", "true"),
					resource.TestCheckResourceAttr("pulsenote_escalation_policy.oncall", "repeat_last_step_minutes", "30"),
				),
			},
			{
				Config: base + `
resource "pulsenote_escalation_policy" "oncall" {
  name  = "On-call (business hours)"
  steps = [{ after_minutes = 0, notify_owners_and_admins = true }]
}
resource "pulsenote_monitor" "api" {
  url                  = "https://api.example.com/health"
  escalation_policy_id = pulsenote_escalation_policy.oncall.id
}`,
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("pulsenote_escalation_policy.oncall", "steps.#", "1"),
					resource.TestCheckResourceAttr("pulsenote_escalation_policy.oncall", "is_default", "false"),
					resource.TestCheckNoResourceAttr("pulsenote_escalation_policy.oncall", "repeat_last_step_minutes"),
					resource.TestCheckResourceAttrPair("pulsenote_monitor.api", "escalation_policy_id", "pulsenote_escalation_policy.oncall", "id"),
				),
			},
			{
				ResourceName:            "pulsenote_escalation_policy.oncall",
				ImportState:             true,
				ImportStateVerify:       true,
				ImportStateVerifyIgnore: []string{"monitor_count"},
			},
			{
				Config: base + `
resource "pulsenote_escalation_policy" "oncall" {
  name  = "Bad"
  steps = [{ after_minutes = 5 }]
}`,
				ExpectError: regexp.MustCompile(`The first step must be at 0 minutes`),
			},
		},
	})
}

func TestStatusPage(t *testing.T) {
	f := newFakeAPI(t)
	mons := f.providerConfig() + `
resource "pulsenote_monitor" "api" {
  name = "API"
  url  = "https://api.example.com/health"
}
resource "pulsenote_monitor" "web" {
  name = "Website"
  url  = "https://www.example.com"
}
`
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: mons + `
resource "pulsenote_status_page" "public" {
  title        = "Acme Status"
  is_published = true
  monitors = [
    { monitor_id = pulsenote_monitor.web.id },
    { monitor_id = pulsenote_monitor.api.id, display_name = "Public API" },
  ]
}`,
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("pulsenote_status_page.public", "slug", "acme-status"),
					resource.TestCheckResourceAttr("pulsenote_status_page.public", "public_url", "https://pulsenote.eu/status/acme-status"),
					resource.TestCheckResourceAttrPair("pulsenote_status_page.public", "monitors.0.monitor_id", "pulsenote_monitor.web", "id"),
					resource.TestCheckResourceAttr("pulsenote_status_page.public", "monitors.0.display_name", "Website"),
					resource.TestCheckResourceAttr("pulsenote_status_page.public", "monitors.1.display_name", "Public API"),
				),
			},
			{
				// Reorder, rename the slug, add a description.
				Config: mons + `
resource "pulsenote_status_page" "public" {
  title        = "Acme Status"
  slug         = "acme"
  description  = "Live status of Acme services"
  is_published = true
  monitors = [
    { monitor_id = pulsenote_monitor.api.id, display_name = "Public API" },
    { monitor_id = pulsenote_monitor.web.id },
  ]
}`,
				ConfigPlanChecks: resource.ConfigPlanChecks{PreApply: []plancheck.PlanCheck{
					plancheck.ExpectResourceAction("pulsenote_status_page.public", plancheck.ResourceActionUpdate),
				}},
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("pulsenote_status_page.public", "slug", "acme"),
					resource.TestCheckResourceAttrPair("pulsenote_status_page.public", "monitors.0.monitor_id", "pulsenote_monitor.api", "id"),
					resource.TestCheckResourceAttr("pulsenote_status_page.public", "monitors.1.display_name", "Website"),
					resource.TestCheckResourceAttr("pulsenote_status_page.public", "description", "Live status of Acme services"),
				),
			},
			{
				ResourceName:      "pulsenote_status_page.public",
				ImportState:       true,
				ImportStateVerify: true,
			},
			{
				// Dropping the monitors list empties the page; dropping description clears it.
				Config: mons + `
resource "pulsenote_status_page" "public" {
  title = "Acme Status"
  slug  = "acme"
}`,
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("pulsenote_status_page.public", "monitors.#", "0"),
					resource.TestCheckNoResourceAttr("pulsenote_status_page.public", "description"),
					resource.TestCheckResourceAttr("pulsenote_status_page.public", "is_published", "false"),
				),
			},
		},
	})
}

func TestDestination(t *testing.T) {
	f := newFakeAPI(t)
	cfg := f.providerConfig() + `
resource "pulsenote_destination" "hook" {
  type = "webhook"
  name = "billing-events"
  url  = "https://hooks.example.com/pulsenote"
}
resource "pulsenote_destination" "slack" {
  type    = "slack"
  name    = "ops"
  token   = "xoxb-123-456-abc"
  channel = "#ops-alerts"
}`
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: cfg,
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestMatchResourceAttr("pulsenote_destination.hook", "signing_secret", regexp.MustCompile(`^whsec_`)),
					resource.TestCheckResourceAttr("pulsenote_destination.hook", "display_hint", "hooks.example.com/…"),
					resource.TestCheckResourceAttr("pulsenote_destination.slack", "display_hint", "Acme · #ops-alerts"),
					resource.TestCheckNoResourceAttr("pulsenote_destination.slack", "signing_secret"),
				),
			},
			{
				// Refresh must keep the signing secret, which the list never returns.
				Config:   cfg,
				PlanOnly: true,
			},
			{
				ResourceName:            "pulsenote_destination.hook",
				ImportState:             true,
				ImportStateVerify:       true,
				ImportStateVerifyIgnore: []string{"url", "signing_secret"},
			},
			{
				ResourceName:            "pulsenote_destination.slack",
				ImportState:             true,
				ImportStateId:           "ops",
				ImportStateVerify:       true,
				ImportStateVerifyIgnore: []string{"token", "channel"},
			},
			{
				Config: f.providerConfig() + `
resource "pulsenote_destination" "hook" {
  type = "webhook"
  name = "billing-events"
  url  = "https://hooks.example.com/pulsenote-v2"
}
resource "pulsenote_destination" "slack" {
  type    = "slack"
  name    = "ops"
  token   = "xoxb-123-456-abc"
  channel = "#ops-alerts"
}`,
				ConfigPlanChecks: resource.ConfigPlanChecks{PreApply: []plancheck.PlanCheck{
					plancheck.ExpectResourceAction("pulsenote_destination.hook", plancheck.ResourceActionReplace),
					plancheck.ExpectResourceAction("pulsenote_destination.slack", plancheck.ResourceActionNoop),
				}},
			},
		},
	})
}

func TestDestinationValidation(t *testing.T) {
	f := newFakeAPI(t)
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: f.providerConfig() + `resource "pulsenote_destination" "x" {
  type = "slack"
  name = "ops"
  token = "xoxb-1"
}`,
				ExpectError: regexp.MustCompile(`Missing channel`),
			},
			{
				Config: f.providerConfig() + `resource "pulsenote_destination" "x" {
  type = "discord"
  name = "ops"
}`,
				ExpectError: regexp.MustCompile(`Missing url`),
			},
			{
				Config: f.providerConfig() + `resource "pulsenote_destination" "x" {
  type = "discord"
  name = "Ops!"
  url = "https://discord.com/api/webhooks/1/2"
}`,
				ExpectError: regexp.MustCompile(`lower-case letters`),
			},
		},
	})
}

func TestTemplate(t *testing.T) {
	f := newFakeAPI(t)
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: f.providerConfig() + `
resource "pulsenote_template" "welcome_en" {
  name    = "Welcome"
  slug    = "welcome"
  subject = "Welcome, {{firstName}}"
  body    = "<p>Hi {{firstName}}</p>"
}
resource "pulsenote_template" "welcome_pl" {
  name   = "Welcome"
  slug   = "welcome"
  locale = "pl"
  body   = "<p>Cześć {{firstName}}</p>"
}`,
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("pulsenote_template.welcome_en", "locale", "en"),
					resource.TestCheckResourceAttr("pulsenote_template.welcome_en", "is_active", "true"),
					resource.TestCheckResourceAttr("pulsenote_template.welcome_pl", "locale", "pl"),
					resource.TestCheckNoResourceAttr("pulsenote_template.welcome_pl", "subject"),
				),
			},
			{
				Config: f.providerConfig() + `
resource "pulsenote_template" "welcome_en" {
  name = "Welcome (v2)"
  slug = "welcome"
  body = "<p>Hello {{firstName}}</p>"
}
resource "pulsenote_template" "welcome_pl" {
  name   = "Welcome"
  slug   = "welcome"
  locale = "pl"
  body   = "<p>Cześć {{firstName}}</p>"
}`,
				ConfigPlanChecks: resource.ConfigPlanChecks{PreApply: []plancheck.PlanCheck{
					plancheck.ExpectResourceAction("pulsenote_template.welcome_en", plancheck.ResourceActionUpdate),
				}},
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("pulsenote_template.welcome_en", "name", "Welcome (v2)"),
					resource.TestCheckNoResourceAttr("pulsenote_template.welcome_en", "subject"),
				),
			},
			{
				ResourceName:      "pulsenote_template.welcome_en",
				ImportState:       true,
				ImportStateVerify: true,
			},
			{
				// slug/locale is the template's identity in export files.
				ResourceName:      "pulsenote_template.welcome_pl",
				ImportState:       true,
				ImportStateId:     "welcome/pl",
				ImportStateVerify: true,
			},
			{
				ResourceName:  "pulsenote_template.welcome_pl",
				ImportState:   true,
				ImportStateId: "welcome/de",
				ExpectError:   regexp.MustCompile(`No template with slug "welcome" and locale "de"`),
			},
		},
	})
}

// The README's pattern: the domain and its DNS records in one apply. for_each
// needs keys at plan time, before the domain exists; dns_record_map has them,
// so this plan succeeds (over dns_records it fails with "Invalid for_each
// argument"). Planned only: the testing framework's legacy state shim cannot
// read for_each instances after an apply. That the applied map matches the
// planned keys is covered by TestDomain, which plans the keys the same way.
func TestDomainRecordsInOneApply(t *testing.T) {
	f := newFakeAPI(t)
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{{
			Config: f.providerConfig() + `
resource "pulsenote_domain" "mail" {
  domain = "mail.example.com"
}
resource "terraform_data" "record" {
  for_each = pulsenote_domain.mail.dns_record_map
  input    = "${each.value.type} ${each.value.name} ${each.value.value}"
}`,
			PlanOnly:           true,
			ExpectNonEmptyPlan: true,
		}},
	})
}
