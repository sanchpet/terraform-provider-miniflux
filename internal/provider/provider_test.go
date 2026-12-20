package provider

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
)

func TestAccProvider_apiKey(t *testing.T) {
	a := newAccount(t)
	key, err := a.client.CreateAPIKey("terraform")
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("MINIFLUX_ENDPOINT", shared.endpoint+"/")
	t.Setenv("MINIFLUX_API_KEY", key.Token)
	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		CheckDestroy:             a.onlyDefaults,
		Steps: []resource.TestStep{{
			Config: `resource "miniflux_category" "blogs" { title = "Blogs" }`,
			Check:  resource.TestCheckResourceAttrSet("miniflux_category.blogs", "id"),
		}},
	})
}

func TestAccProvider_conflictingCredentials(t *testing.T) {
	a := newAccount(t)
	resource.ParallelTest(t, resource.TestCase{
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{{
			Config: `
provider "miniflux" {
  endpoint = "` + shared.endpoint + `"
  api_key  = "key"
  username = "` + a.username + `"
}
resource "miniflux_category" "blogs" { title = "Blogs" }`,
			ExpectError: regexp.MustCompile(`Invalid Attribute Combination`),
		}},
	})
}

// Another server behind the endpoint answers 404 to everything. That must fail
// the plan, not read as "the feed was deleted, create it again".
func TestAccProvider_wrongEndpointIsNotDeletion(t *testing.T) {
	a, feeds := newAccount(t), newFeedServer(t)
	other := httptest.NewServer(http.NotFoundHandler())
	t.Cleanup(other.Close)
	body := fmt.Sprintf(`
resource "miniflux_feed" "blog" {
  feed_url    = %q
  category_id = %d
}`, feeds.feed("blog"), a.category(t, "All").ID)
	resource.ParallelTest(t, resource.TestCase{
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		CheckDestroy:             a.onlyDefaults,
		Steps: []resource.TestStep{
			{Config: a.provider + body},
			{
				Config:      strings.Replace(a.provider, shared.endpoint, other.URL, 1) + body,
				ExpectError: regexp.MustCompile(`checking\s+that\s+it\s+is\s+Miniflux\s+failed`),
			},
			{Config: a.provider + body, PlanOnly: true},
		},
	})
}
