# Terraform Provider for Pulsenote

The official Terraform provider for [Pulsenote](https://pulsenote.eu), the EU transactional e-mail API with uptime monitoring (Pulsecheck).

It manages what belongs in version control:

| Resource | What it is |
|---|---|
| `pulsenote_domain` | A sending domain, with the DNS records to publish (`dns_records`, and `dns_record_map` for `for_each`) and its verification status |
| `pulsenote_monitor` | A Pulsecheck HTTP or heartbeat monitor; heartbeats expose `ping_url` |
| `pulsenote_alert_channel` | A Slack webhook or a list of e-mail addresses for alerts |
| `pulsenote_escalation_policy` | Who gets an incident, and when, until somebody acknowledges it |
| `pulsenote_status_page` | A public status page at `pulsenote.eu/status/<slug>` |
| `pulsenote_destination` | A Slack, Teams, Discord, Google Chat or signed-webhook destination for `POST /api/v1/messages` |
| `pulsenote_template` | One locale variant of an e-mail template |

Data sources: `pulsenote_domain`, `pulsenote_monitor`.

Documentation: [registry.terraform.io/providers/pulsenote/pulsenote](https://registry.terraform.io/providers/pulsenote/pulsenote/latest/docs) (generated from [`docs/`](docs/)).

## Example: a domain with its DNS in Cloudflare, a heartbeat and a status page

```terraform
terraform {
  required_providers {
    pulsenote = {
      source  = "pulsenote/pulsenote"
      version = "~> 0.1"
    }
    cloudflare = {
      source  = "cloudflare/cloudflare"
      version = "~> 5.0"
    }
  }
}

# PULSENOTE_API_KEY and CLOUDFLARE_API_TOKEN come from the environment.
provider "pulsenote" {}
provider "cloudflare" {}

variable "cloudflare_zone_id" {
  type = string
}

# --- Sending domain --------------------------------------------------------

resource "pulsenote_domain" "mail" {
  domain    = "mail.example.com"
  from_name = "Acme"
}

# One apply: dns_record_map's keys (ownership, dkim_1..3, mail_from_mx,
# mail_from_spf, dmarc) are known before the domain exists.
resource "cloudflare_dns_record" "pulsenote" {
  for_each = pulsenote_domain.mail.dns_record_map

  zone_id  = var.cloudflare_zone_id
  name     = each.value.name
  type     = each.value.type
  content  = each.value.value
  priority = each.value.priority # MX only, null otherwise
  ttl      = 1                   # automatic
  proxied  = false               # mail records cannot be proxied
}

# --- Monitoring ------------------------------------------------------------

resource "pulsenote_monitor" "nightly_backup" {
  type             = "heartbeat"
  name             = "Nightly backup"
  interval_seconds = 86400 # the job runs once a day
  grace_seconds    = 3600  # and may be an hour late
}

resource "pulsenote_monitor" "website" {
  name = "Website"
  url  = "https://www.example.com"
}

resource "pulsenote_status_page" "public" {
  title        = "Acme status"
  slug         = "acme"
  is_published = true

  monitors = [
    { monitor_id = pulsenote_monitor.website.id },
    { monitor_id = pulsenote_monitor.nightly_backup.id, display_name = "Backups" },
  ]
}

# The backup job calls this at the end of every run: curl -fsS "$PING_URL"
output "backup_ping_url" {
  value     = pulsenote_monitor.nightly_backup.ping_url
  sensitive = true
}

output "status_page" {
  value = pulsenote_status_page.public.public_url
}

output "domain_status" {
  value = pulsenote_domain.mail.status # VERIFIED once the records are live
}
```

Pulsenote re-checks pending domains every few minutes on its own, so `domain_status` turns `VERIFIED` on a later `terraform refresh` or plan. Until then, sends from the domain are accepted in sandbox (stored, never delivered).

More examples, per resource, are under [`examples/`](examples/), including Route 53.

## Authentication

Create an API key under **Settings → API keys** in the [dashboard](https://app.pulsenote.eu) and export it:

```sh
export PULSENOTE_API_KEY=pk_live_...
```

`api_key` in the provider block works too, but keeps the key in your configuration. `base_url` (or `PULSENOTE_BASE_URL`) points the provider elsewhere than `https://api.pulsenote.eu`.

## Things to know

- **Secrets the API never returns** — alert-channel webhook URLs, destination URLs and Slack tokens — are kept in state from your configuration and marked sensitive. The API cannot tell Terraform they changed, so edits made in the dashboard go unnoticed. Changing them in Terraform replaces the resource: alert channels and destinations have no update endpoint.
- **Imports** accept the id; domains also take the domain name, destinations their name, templates `<slug>/<locale>`. After importing an alert channel or destination, the first apply records the hidden values from your configuration in state without recreating anything.
- **Plan limits** (monitors, status pages, templates, domains) apply as in the dashboard. A create over a limit fails with the API's explanation.
- **Deleted outside Terraform** — the resource is dropped from state on refresh and created again on the next apply.
- **Retries** — 429 and 5xx answers are retried with exponential backoff, honouring `Retry-After`. Creates are retried only on 429, 502 and 503, where the request cannot have been processed.

## Development

Requires Go (see `go.mod`) and Terraform ≥ 1.5.

```sh
go build ./...
go test ./...                 # unit tests: real Terraform runs against an in-process fake API
golangci-lint run ./...
go generate ./...             # terraform fmt on examples/, then regenerate docs/ (commit the result)
```

**Acceptance tests** create and destroy real resources. Run them against a test account, never a production one:

```sh
TF_ACC=1 PULSENOTE_API_KEY=pk_live_... go test ./internal/provider -run TestAcc -v
# optional: PULSENOTE_ACC_DOMAIN=<a domain you control>, PULSENOTE_ACC_WEBHOOK_URL=<public https endpoint>
```

Without `TF_ACC` and `PULSENOTE_API_KEY` they are skipped.

**Trying a local build with `terraform plan`**, with no account, against the fake API:

```sh
go build -o ./bin/ .
PULSENOTE_FAKE_API_ADDR=127.0.0.1:18080 go test ./internal/provider -run TestServeFakeAPI -timeout 0 &

cat > dev.tfrc <<HCL
provider_installation {
  dev_overrides { "pulsenote/pulsenote" = "$PWD/bin" }
  direct {}
}
HCL
export TF_CLI_CONFIG_FILE=$PWD/dev.tfrc
export PULSENOTE_API_KEY=pk_live_unit_test PULSENOTE_BASE_URL=http://127.0.0.1:18080
cd /path/to/a/configuration && terraform plan   # no `terraform init` with dev_overrides
```

Point `PULSENOTE_BASE_URL` at the real API (and use a real key) to try a local build against your account.

## Releasing

Commits follow [Conventional Commits](https://www.conventionalcommits.org). [release-please](https://github.com/googleapis/release-please) keeps a release PR open; merging it tags `vX.Y.Z`, and [GoReleaser](https://goreleaser.com) builds, signs (GPG, secrets `GPG_PRIVATE_KEY` and `PASSPHRASE`) and attaches the artifacts the Terraform Registry reads.

## License

[MIT](LICENSE)
