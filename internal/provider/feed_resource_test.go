package provider

import (
	"fmt"
	"regexp"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
	"github.com/hashicorp/terraform-plugin-testing/terraform"

	miniflux "miniflux.app/v2/client"
)

const feedName = "miniflux_feed.blog"

// feedConfig declares one feed in its own category, with extra attributes.
func feedConfig(a *account, url, extra string) string {
	return a.provider + fmt.Sprintf(`
resource "miniflux_category" "blogs" { title = "Blogs" }
resource "miniflux_feed" "blog" {
  feed_url    = %q
  category_id = miniflux_category.blogs.id
  %s
}`, url, extra)
}

func TestAccFeed_lifecycle(t *testing.T) {
	a, feeds := newAccount(t), newFeedServer(t)
	url := feeds.feed("blog")
	resource.ParallelTest(t, resource.TestCase{
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		CheckDestroy:             a.onlyDefaults,
		Steps: []resource.TestStep{
			{
				Config: feedConfig(a, url, ""),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(feedName, "title", "Feed blog"),
					resource.TestCheckResourceAttr(feedName, "crawler", "false"),
					resource.TestCheckResourceAttr(feedName, "block_filter_entry_rules.#", "0"),
				),
			},
			{ResourceName: feedName, ImportState: true, ImportStateVerify: true},
			{ResourceName: feedName, ImportState: true, ImportStateVerify: true, ImportStateId: url},
			{ResourceName: feedName, ImportState: true, ImportStateId: url + "x", ExpectError: regexp.MustCompile(`Feed not found`)},
			{
				Config: feedConfig(a, url, `
  title                          = "My blog"
  crawler                        = true
  disabled                       = true
  hide_globally                  = true
  ignore_entry_updates           = true
  no_media_player                = true
  scraper_rules                  = "article.post"
  rewrite_rules                  = "add_image_title"
  url_rewrite_rules              = "rewrite(\"^http:(.*)$\"|\"https:$1\")"
  blocklist_rules                = "(?i)sponsored"
  keeplist_rules                 = "(?i)kubernetes"
  block_filter_entry_rules       = ["EntryTitle=(?i)advert", "EntryURL=/promo/"]
  keep_filter_entry_rules        = ["EntryAuthor=.+"]
  user_agent                     = "reader/1.0"
  cookie                         = "session=synthetic"
  username                       = "reader"
  password                       = "synthetic"
  proxy_url                      = "http://proxy.example.com:3128"
  fetch_via_proxy                = true
  ignore_http_cache              = true
  allow_self_signed_certificates = true
  disable_http2                  = true`),
				ConfigPlanChecks: resource.ConfigPlanChecks{PreApply: []plancheck.PlanCheck{
					plancheck.ExpectResourceAction(feedName, plancheck.ResourceActionUpdate),
				}},
				Check: func(_ *terraform.State) error {
					f := a.feed(t, url)
					if f.Title != "My blog" || !f.Crawler || !f.Disabled || f.BlockFilterEntryRules != "EntryTitle=(?i)advert\nEntryURL=/promo/" || f.Cookie != "session=synthetic" {
						return fmt.Errorf("not stored on the server: %+v", f)
					}
					return nil
				},
			},
			{ResourceName: feedName, ImportState: true, ImportStateVerify: true},
			{
				// Removing an option resets it; the title has no default to go back to.
				Config: feedConfig(a, url, ""),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(feedName, "title", "My blog"),
					resource.TestCheckResourceAttr(feedName, "crawler", "false"),
					resource.TestCheckResourceAttr(feedName, "blocklist_rules", ""),
					resource.TestCheckResourceAttr(feedName, "block_filter_entry_rules.#", "0"),
					resource.TestCheckResourceAttr(feedName, "cookie", ""),
				),
			},
			{
				Config: feedConfig(a, feeds.feed("renamed"), ""),
				ConfigPlanChecks: resource.ConfigPlanChecks{PreApply: []plancheck.PlanCheck{
					plancheck.ExpectResourceAction(feedName, plancheck.ResourceActionUpdate),
				}},
			},
		},
	})
}

// Every option must also survive creation, which uses a different request.
func TestAccFeed_createWithOptions(t *testing.T) {
	a, feeds := newAccount(t), newFeedServer(t)
	resource.ParallelTest(t, resource.TestCase{
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		CheckDestroy:             a.onlyDefaults,
		Steps: []resource.TestStep{{
			Config: feedConfig(a, feeds.feed("blog"), `
  title                          = "My blog"
  crawler                        = true
  disabled                       = true
  hide_globally                  = true
  ignore_entry_updates           = true
  no_media_player                = true
  scraper_rules                  = "article.post"
  rewrite_rules                  = "add_image_title"
  url_rewrite_rules              = "rewrite(\"^http:(.*)$\"|\"https:$1\")"
  blocklist_rules                = "(?i)sponsored"
  keeplist_rules                 = "(?i)kubernetes"
  block_filter_entry_rules       = ["EntryTitle=(?i)advert", "EntryURL=/promo/"]
  keep_filter_entry_rules        = ["EntryAuthor=.+"]
  user_agent                     = "reader/1.0"
  cookie                         = "session=synthetic"
  username                       = "reader"
  password                       = "synthetic"
  ignore_http_cache              = true
  allow_self_signed_certificates = true
  disable_http2                  = true`),
		}},
	})
}

func TestAccFeed_drift(t *testing.T) {
	a, feeds := newAccount(t), newFeedServer(t)
	url := feeds.feed("blog")
	config := feedConfig(a, url, `block_filter_entry_rules = ["EntryTitle=a", "EntryTitle=b"]`)
	change := func(changes *miniflux.FeedModificationRequest) func() {
		return func() {
			if _, err := a.client.UpdateFeed(a.feed(t, url).ID, changes); err != nil {
				t.Fatal(err)
			}
		}
	}
	crawler, browserRules := true, "EntryTitle=a\r\nEntryTitle=b"
	resource.ParallelTest(t, resource.TestCase{
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		CheckDestroy:             a.onlyDefaults,
		Steps: []resource.TestStep{
			{Config: config},
			{
				// Saving the edit page unchanged only turns the line endings into CRLF.
				PreConfig: change(&miniflux.FeedModificationRequest{BlockFilterEntryRules: &browserRules}),
				Config:    config,
				PlanOnly:  true,
			},
			{
				PreConfig: change(&miniflux.FeedModificationRequest{Crawler: &crawler}),
				Config:    config,
				ConfigPlanChecks: resource.ConfigPlanChecks{PreApply: []plancheck.PlanCheck{
					plancheck.ExpectResourceAction(feedName, plancheck.ResourceActionUpdate),
				}},
				Check: resource.TestCheckResourceAttr(feedName, "crawler", "false"),
			},
			{
				PreConfig: func() {
					if err := a.client.DeleteFeed(a.feed(t, url).ID); err != nil {
						t.Fatal(err)
					}
				},
				Config: config,
				ConfigPlanChecks: resource.ConfigPlanChecks{PreApply: []plancheck.PlanCheck{
					plancheck.ExpectResourceAction(feedName, plancheck.ResourceActionCreate),
				}},
			},
		},
	})
}

// In an emptied database a feed added by hand can get the ID of a declared one.
// To the provider that looks like a feed whose URL and title both changed.
func TestAccFeed_reusedID(t *testing.T) {
	a, feeds := newAccount(t), newFeedServer(t)
	url, foreignURL, foreignTitle := feeds.feed("blog"), feeds.feed("tryout"), "Added by hand"
	all := a.category(t, "All").ID
	var foreignID int64
	resource.ParallelTest(t, resource.TestCase{
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		CheckDestroy: func(*terraform.State) error {
			if f := a.feed(t, foreignURL); f.ID != foreignID || f.Title != foreignTitle || f.Category.ID != all {
				return fmt.Errorf("the foreign feed changed: %+v", f)
			}
			return nil
		},
		Steps: []resource.TestStep{
			{Config: feedConfig(a, url, "")},
			{
				PreConfig: func() {
					foreignID = a.feed(t, url).ID
					if _, err := a.client.UpdateFeed(foreignID, &miniflux.FeedModificationRequest{
						FeedURL: &foreignURL, Title: &foreignTitle, CategoryID: &all,
					}); err != nil {
						t.Fatal(err)
					}
				},
				Config: feedConfig(a, url, ""),
				ConfigPlanChecks: resource.ConfigPlanChecks{PreApply: []plancheck.PlanCheck{
					plancheck.ExpectResourceAction(feedName, plancheck.ResourceActionCreate),
				}},
			},
		},
	})
}

func TestAccFeed_crlfInConfig(t *testing.T) {
	a, feeds := newAccount(t), newFeedServer(t)
	resource.ParallelTest(t, resource.TestCase{
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		CheckDestroy:             a.onlyDefaults,
		Steps:                    []resource.TestStep{{Config: feedConfig(a, feeds.feed("blog"), `scraper_rules = "article\r\n.post"`)}},
	})
}

func TestAccFeed_redirect(t *testing.T) {
	a, feeds := newAccount(t), newFeedServer(t)
	url := feeds.moved("blog")
	resource.ParallelTest(t, resource.TestCase{
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		CheckDestroy:             a.onlyDefaults,
		Steps: []resource.TestStep{
			{
				Config: feedConfig(a, url, ""),
				Check:  resource.TestCheckResourceAttr(feedName, "feed_url", url),
			},
			{
				PreConfig: func() {
					if err := a.client.ForceRefreshFeed(a.feed(t, url).ID); err != nil {
						t.Fatal(err)
					}
				},
				Config:   feedConfig(a, url, ""),
				PlanOnly: true,
			},
		},
	})
}

// A feed that is down fails alone, and the next apply picks it up.
func TestAccFeed_unreachable(t *testing.T) {
	a, feeds := newAccount(t), newFeedServer(t)
	feeds.down.Store("blog", true)
	config := feedConfig(a, feeds.feed("blog"), "") + fmt.Sprintf(`
resource "miniflux_feed" "healthy" {
  feed_url    = %q
  category_id = miniflux_category.blogs.id
}`, feeds.feed("healthy"))
	resource.ParallelTest(t, resource.TestCase{
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		CheckDestroy:             a.onlyDefaults,
		Steps: []resource.TestStep{
			{Config: config, ExpectError: regexp.MustCompile(`(?s)Failed to create feed.*temporarily\s+down`)},
			{
				PreConfig: func() { feeds.down.Delete("blog") },
				Config:    config,
				ConfigPlanChecks: resource.ConfigPlanChecks{PreApply: []plancheck.PlanCheck{
					plancheck.ExpectResourceAction(feedName, plancheck.ResourceActionCreate),
					plancheck.ExpectResourceAction("miniflux_feed.healthy", plancheck.ResourceActionNoop),
				}},
			},
		},
	})
}

func TestAccFeed_duplicate(t *testing.T) {
	a, feeds := newAccount(t), newFeedServer(t)
	url := feeds.feed("blog")
	id := a.addFeed(t, url, a.category(t, "All").ID)
	resource.ParallelTest(t, resource.TestCase{
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		CheckDestroy:             a.onlyDefaults,
		Steps: []resource.TestStep{
			{
				Config:      feedConfig(a, url, ""),
				ExpectError: regexp.MustCompile(fmt.Sprintf(`already\s+exists\s+with\s+ID\s+%d`, id)),
			},
			{
				Config: feedConfig(a, url, "") + fmt.Sprintf(`
import {
  to = miniflux_feed.blog
  id = %q
}`, url),
				ConfigPlanChecks: resource.ConfigPlanChecks{PreApply: []plancheck.PlanCheck{
					plancheck.ExpectResourceAction(feedName, plancheck.ResourceActionUpdate),
				}},
			},
		},
	})
}

func TestAccFeed_ignoresForeignFeeds(t *testing.T) {
	a, feeds := newAccount(t), newFeedServer(t)
	tryout := feeds.feed("tryout")
	id := a.addFeed(t, tryout, a.category(t, "All").ID)
	before := *a.feed(t, tryout)
	resource.ParallelTest(t, resource.TestCase{
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		CheckDestroy: func(*terraform.State) error {
			after := *a.feed(t, tryout)
			before.Icon, after.Icon = nil, nil
			if fmt.Sprintf("%+v", *before.Category) != fmt.Sprintf("%+v", *after.Category) {
				return fmt.Errorf("category changed")
			}
			before.Category, after.Category = nil, nil
			if after.ID != id || before != after {
				return fmt.Errorf("feed changed from %+v to %+v", before, after)
			}
			return nil
		},
		Steps: []resource.TestStep{
			{Config: feedConfig(a, feeds.feed("blog"), "")},
			{Config: feedConfig(a, feeds.feed("blog"), "crawler = true")},
		},
	})
}

func TestAccFeed_invalidRule(t *testing.T) {
	a, feeds := newAccount(t), newFeedServer(t)
	resource.ParallelTest(t, resource.TestCase{
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config:      feedConfig(a, feeds.feed("blog"), `block_filter_entry_rules = ["EntryTitle=a\nEntryTitle=b"]`),
				ExpectError: regexp.MustCompile(`without\s+line\s+breaks`),
			},
			{
				Config:      feedConfig(a, feeds.feed("blog"), `block_filter_entry_rules = ["Title=a"]`),
				ExpectError: regexp.MustCompile(`(?s)Failed to create feed.*EntryTitle`),
			},
		},
	})
}
