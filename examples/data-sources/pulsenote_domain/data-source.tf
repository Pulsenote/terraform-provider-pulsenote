# A domain added in the dashboard: publish its records from Terraform.
data "pulsenote_domain" "mail" {
  domain = "mail.example.com"
}

output "records" {
  value = data.pulsenote_domain.mail.dns_records
}
