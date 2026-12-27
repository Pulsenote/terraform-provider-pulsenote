resource "pulsenote_template" "welcome_en" {
  name    = "Welcome"
  slug    = "welcome"
  subject = "Welcome to Acme, {{firstName}}"
  body    = file("${path.module}/templates/welcome.en.html")
}

# Another locale of the same template: same slug, its own resource.
resource "pulsenote_template" "welcome_pl" {
  name    = "Welcome"
  slug    = "welcome"
  locale  = "pl"
  subject = "Witamy w Acme, {{firstName}}"
  body    = file("${path.module}/templates/welcome.pl.html")
}
