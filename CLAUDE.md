# terraform-provider-miniflux: instructions for Claude Code

Terraform provider for [Miniflux](https://miniflux.app), built on the Terraform Plugin Framework over the official client `miniflux.app/v2/client`. The repository set-up mirrors `sanchpet/terraform-provider-sweb`.

## Architecture

The provider maps the Terraform lifecycle onto the REST API; transport and types come from the client.

- `internal/provider/provider.go`: provider schema, credentials, resource registry. A new resource is a new file registered here.
- `internal/provider/common.go`: what resources share (client wiring, the 404 check, entry rule conversion).
- `internal/provider/api.go`: the client the resources use: the official one plus a request it cannot make.
- `internal/provider/{category,feed,user,user_settings}_resource.go`: one resource each.

### API behaviour the provider works around

1. Deleting a category cascades to its feeds in the database, so `Delete` refuses while the category has feeds. Terraform deletes a removed category before it updates the feeds leaving it, so waiting in `Delete` does not help.
2. Creating a feed downloads it and stores the URL after redirects. `Create` writes the configured URL back; a refresh does not rewrite it.
3. Creation takes no title, so `Create` sets it with a second request.
4. An endpoint that is not Miniflux answers 404 to everything. A 404 counts as "deleted" only after `/v1/me` succeeds.
5. An invalid API key is rejected even when valid basic auth is sent along, so only one method is sent.
6. The web page saves multi-line fields with CRLF. Values that differ only in line endings are equal.
7. IDs start over in an emptied database. A feed whose URL and title both differ from the state is another feed: it is left alone and the declared one is created. The same goes for a user whose username and OpenID Connect ID both differ.
8. `openid_connect_id` is accepted only when a user is created; a later update ignores it and still answers with success. Changing it therefore replaces the user. `CreateUser` of the official client does not send it, hence `createUser`.

A feed option left out of the configuration resets to its default. A user setting left out is not managed.

## Build and test

```sh
mise install
mise run ci         # lint and unit tests
mise run testacc    # real Miniflux and Postgres in throwaway containers
mise run docs       # after any schema or example change
```

Acceptance tests give each test its own Miniflux user. Only a test that wipes the database needs its own `instance`. Serve feeds from `feedServer`, never from a real site.

## Conventions

- English for all repository artifacts.
- Branch and pull request. Small commits with `--signoff`.
- Conventional Commits: pull requests are squash-merged and the title becomes the release commit. release-please owns versions, tags and `CHANGELOG.md`; never edit them by hand. See `CONTRIBUTING.md`.
- No real instance addresses, feeds or credentials in the repository; fixtures are synthetic.
