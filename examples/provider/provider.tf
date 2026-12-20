terraform {
  required_providers {
    miniflux = {
      source = "sanchpet/miniflux"
    }
  }
}

# Settings resolve from the configuration or the environment:
#   endpoint            -> MINIFLUX_ENDPOINT
#   api_key             -> MINIFLUX_API_KEY
#   username + password -> MINIFLUX_USERNAME / MINIFLUX_PASSWORD
#
# A freshly installed instance has no API key yet: use the administrator's
# username and password there.
provider "miniflux" {
  endpoint = "https://reader.example.com"
  api_key  = var.miniflux_api_key
}
