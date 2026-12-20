# terraform-provider-miniflux

Terraform provider for [Miniflux](https://miniflux.app), the minimalist feed reader. It keeps categories, feeds, filter rules and user settings in code, so that an instance with an empty database is rebuilt with one `terraform apply`.

Built on the [Terraform Plugin Framework](https://developer.hashicorp.com/terraform/plugin/framework) over the [official Go client](https://pkg.go.dev/miniflux.app/v2/client). Tested against Miniflux 2.3.5.

## Usage

```hcl
provider "miniflux" {
  endpoint = "https://reader.example.com" # or $MINIFLUX_ENDPOINT
  api_key  = var.miniflux_api_key         # or $MINIFLUX_API_KEY
}

resource "miniflux_category" "blogs" {
  title = "Blogs"
}

resource "miniflux_feed" "example" {
  feed_url    = "https://blog.example.com/feed.xml"
  category_id = miniflux_category.blogs.id
  crawler     = true

  block_filter_entry_rules = ["EntryTitle=(?i)sponsored"]
}
```

| Resource | Manages | Import by |
|---|---|---|
| [`miniflux_category`](docs/resources/category.md) | a category | ID or title |
| [`miniflux_feed`](docs/resources/feed.md) | a feed and its options | ID or feed URL |
| [`miniflux_user_settings`](docs/resources/user_settings.md) | global filter rules and display settings of the authenticated user | any value |

### Authentication

Use an API key (Settings > API Keys), or `username` and `password` (or `$MINIFLUX_USERNAME` and `$MINIFLUX_PASSWORD`). A freshly installed instance has no API key yet, so rebuilding one starts with the username and password. Miniflux rejects them when `DISABLE_LOCAL_AUTH` is set.

## Behaviour worth knowing

- **Undeclared objects are left alone.** Feeds and categories added in the web page are never changed or deleted.
- **Deleted objects come back.** A declared feed or category deleted in the web page is planned for creation.
- **Creating a feed downloads it.** A feed that is down fails to create; the other resources are still applied, and the next `terraform apply` tries it again.
- **The configured `feed_url` is kept.** When a URL redirects, Miniflux stores the final address at creation; the provider puts yours back, and Miniflux follows the redirect on every refresh.
- **A category with feeds is not deleted.** Miniflux would delete the feeds and their entries with it. To move the feeds and remove the category in one apply, set `create_before_destroy` on the category beforehand; otherwise use two applies.
- **After a wipe, apply before adding categories by hand.** IDs start over in an empty database, so with an old state file a category added by hand can get the ID of a declared one; the plan then shows it being renamed. A feed in that position is recognised by its URL and title and left alone.
- **Secrets end up in the state.** A feed's `cookie`, `password` and `proxy_url` are marked sensitive but stored in the state file in plain text, like any Terraform attribute. `feed_url` is not marked sensitive: a token inside it shows up in plans.

## Not covered

The Miniflux API does not expose the integrations page (webhook, Telegram and others), the notification options of a feed, passkeys, or the link to an OpenID Connect account. After a rebuild, set those up in the web page. Entries, read marks and stars are data, not configuration: back up the database if you need them.

## Development

```sh
mise install        # Go, golangci-lint, terraform, pre-commit, tfplugindocs
mise run ci         # lint and unit tests
mise run testacc    # acceptance tests against a throwaway Miniflux, needs Docker
mise run docs       # regenerate docs/ from the schema and examples/
```

`MINIFLUX_VERSION=2.3.6 mise run testacc` tests another server version.

## License

MIT © Aleksandr Petrov
