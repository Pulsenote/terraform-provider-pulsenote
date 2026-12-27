package provider

import (
	"fmt"
	"os"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/acctest"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
)

// Acceptance tests run against a real Pulsenote account and create real
// resources (which they destroy again). They need TF_ACC=1 and
// PULSENOTE_API_KEY; PULSENOTE_BASE_URL is honoured. Use a test account, not a
// production one: monitors and templates count against the plan.
//
//	TF_ACC=1 PULSENOTE_API_KEY=pk_live_… go test ./internal/provider -run TestAcc -v
//
// Two of them need more than a key and are skipped otherwise:
//   - PULSENOTE_ACC_DOMAIN: a domain you control; the test adds it (creating an
//     SES identity) and removes it again.
//   - PULSENOTE_ACC_WEBHOOK_URL: a public HTTPS endpoint for a webhook
//     destination.

func TestAccPulsecheck(t *testing.T) {
	suffix := acctest.RandStringFromCharSet(8, acctest.CharSetAlphaNum)
	config := func(title string) string {
		return fmt.Sprintf(`
resource "pulsenote_alert_channel" "mail" {
  type   = "email"
  name   = "tf-acc-%[1]s"
  emails = ["tf-acc-%[1]s@example.com"]
}

resource "pulsenote_escalation_policy" "p" {
  name = "tf-acc-%[1]s"
  steps = [
    { after_minutes = 0, alert_channel_ids = [pulsenote_alert_channel.mail.id] },
    { after_minutes = 30, notify_owners_and_admins = true },
  ]
}

resource "pulsenote_monitor" "http" {
  name                 = "tf-acc-%[1]s"
  url                  = "https://pulsenote.eu"
  escalation_policy_id = pulsenote_escalation_policy.p.id
}

resource "pulsenote_monitor" "beat" {
  type             = "heartbeat"
  name             = "tf-acc-beat-%[1]s"
  interval_seconds = 3600
}

resource "pulsenote_status_page" "page" {
  title = %[2]q
  slug  = "tf-acc-%[1]s"
  monitors = [
    { monitor_id = pulsenote_monitor.http.id, display_name = "Website" },
    { monitor_id = pulsenote_monitor.beat.id },
  ]
}
`, suffixLower(suffix), title)
	}
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: config("Terraform acceptance"),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttrSet("pulsenote_monitor.beat", "ping_url"),
					resource.TestCheckResourceAttr("pulsenote_status_page.page", "monitors.#", "2"),
					resource.TestCheckResourceAttr("pulsenote_status_page.page", "monitors.0.display_name", "Website"),
				),
			},
			{Config: config("Terraform acceptance (renamed)")},
			{ResourceName: "pulsenote_monitor.http", ImportState: true, ImportStateVerify: true},
			{ResourceName: "pulsenote_status_page.page", ImportState: true, ImportStateVerify: true},
			{ResourceName: "pulsenote_escalation_policy.p", ImportState: true, ImportStateVerify: true, ImportStateVerifyIgnore: []string{"monitor_count"}},
			{ResourceName: "pulsenote_alert_channel.mail", ImportState: true, ImportStateVerify: true, ImportStateVerifyIgnore: []string{"emails"}},
		},
	})
}

func TestAccTemplate(t *testing.T) {
	slug := "tf-acc-" + suffixLower(acctest.RandStringFromCharSet(8, acctest.CharSetAlphaNum))
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{Config: fmt.Sprintf(`
resource "pulsenote_template" "t" {
  name    = "Terraform acceptance"
  slug    = %q
  subject = "Hello {{name}}"
  body    = "<p>Hello {{name}}</p>"
}`, slug)},
			{ResourceName: "pulsenote_template.t", ImportState: true, ImportStateId: slug + "/en", ImportStateVerify: true},
		},
	})
}

func TestAccDomain(t *testing.T) {
	domain := os.Getenv("PULSENOTE_ACC_DOMAIN")
	if domain == "" {
		t.Skip("PULSENOTE_ACC_DOMAIN not set")
	}
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: fmt.Sprintf(`resource "pulsenote_domain" "d" {
  domain = %q
}`, domain),
				Check: resource.TestCheckResourceAttrSet("pulsenote_domain.d", "dns_records.0.value"),
			},
			{ResourceName: "pulsenote_domain.d", ImportState: true, ImportStateId: domain, ImportStateVerify: true, ImportStateVerifyIgnore: []string{"status", "spf_verified", "dkim_verified", "dmarc_verified", "verified_at"}},
		},
	})
}

func TestAccWebhookDestination(t *testing.T) {
	url := os.Getenv("PULSENOTE_ACC_WEBHOOK_URL")
	if url == "" {
		t.Skip("PULSENOTE_ACC_WEBHOOK_URL not set")
	}
	name := "tf-acc-" + suffixLower(acctest.RandStringFromCharSet(8, acctest.CharSetAlphaNum))
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: fmt.Sprintf(`
resource "pulsenote_destination" "d" {
  type = "webhook"
  name = %q
  url  = %q
}`, name, url),
				Check: resource.TestCheckResourceAttrSet("pulsenote_destination.d", "signing_secret"),
			},
			{ResourceName: "pulsenote_destination.d", ImportState: true, ImportStateVerify: true, ImportStateVerifyIgnore: []string{"url", "signing_secret"}},
		},
	})
}

func suffixLower(s string) string {
	out := []byte(s)
	for i, c := range out {
		if c >= 'A' && c <= 'Z' {
			out[i] = c + 'a' - 'A'
		}
	}
	return string(out)
}
