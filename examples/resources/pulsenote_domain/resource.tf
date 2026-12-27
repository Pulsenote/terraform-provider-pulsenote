resource "pulsenote_domain" "mail" {
  domain    = "mail.example.com"
  from_name = "Acme"
}

# Publish the records with your DNS provider, e.g. Cloudflare (provider v5).
# dns_record_map has its keys at plan time, so this works in the same apply
# that adds the domain.
resource "cloudflare_dns_record" "pulsenote" {
  for_each = pulsenote_domain.mail.dns_record_map

  zone_id  = var.cloudflare_zone_id
  name     = each.value.name
  type     = each.value.type
  content  = each.value.value
  priority = each.value.priority
  ttl      = 1 # automatic
  proxied  = false
}

variable "cloudflare_zone_id" {
  type = string
}

output "verification_status" {
  value = pulsenote_domain.mail.status
}
