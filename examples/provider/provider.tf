terraform {
  required_providers {
    pulsenote = {
      source  = "pulsenote/pulsenote"
      version = "~> 0.1"
    }
  }
}

# Reads the key from PULSENOTE_API_KEY when api_key is not set.
provider "pulsenote" {}
