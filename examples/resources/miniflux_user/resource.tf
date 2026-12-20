resource "miniflux_user" "reader" {
  username            = "reader"
  password_wo         = var.reader_password
  password_wo_version = 1 # increase it after changing the password

  # `sub` of the account at the identity provider. This user then signs in
  # through OpenID Connect without linking the account in Settings.
  openid_connect_id = "248289761001"

  # Deleting a user deletes its feeds, entries and stars.
  lifecycle {
    prevent_destroy = true
  }
}

# Feeds and categories belong to the account the provider signs in as.
provider "miniflux" {
  alias    = "reader"
  endpoint = "https://reader.example.com"
  username = "reader"
  password = var.reader_password
}

resource "miniflux_category" "blogs" {
  provider   = miniflux.reader
  depends_on = [miniflux_user.reader]
  title      = "Blogs"
}
