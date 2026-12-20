package provider

import (
	"fmt"
	"regexp"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
)

func TestAccCategory_lifecycle(t *testing.T) {
	a := newAccount(t)
	const name = "miniflux_category.blogs"
	resource.ParallelTest(t, resource.TestCase{
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		CheckDestroy:             a.onlyDefaults,
		Steps: []resource.TestStep{
			{
				Config: a.provider + `resource "miniflux_category" "blogs" { title = "Blogs" }`,
				Check:  resource.TestCheckResourceAttr(name, "hide_globally", "false"),
			},
			{ResourceName: name, ImportState: true, ImportStateVerify: true},
			{ResourceName: name, ImportState: true, ImportStateVerify: true, ImportStateId: "Blogs"},
			{ResourceName: name, ImportState: true, ImportStateId: "Nope", ExpectError: regexp.MustCompile(`Category not found`)},
			{
				Config: a.provider + `resource "miniflux_category" "blogs" {
  title         = "Weblogs"
  hide_globally = true
}`,
				ConfigPlanChecks: resource.ConfigPlanChecks{PreApply: []plancheck.PlanCheck{
					plancheck.ExpectResourceAction(name, plancheck.ResourceActionUpdate),
				}},
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(name, "title", "Weblogs"),
					resource.TestCheckResourceAttr(name, "hide_globally", "true"),
				),
			},
			{
				PreConfig: func() {
					if err := a.client.DeleteCategory(a.category(t, "Weblogs").ID); err != nil {
						t.Fatal(err)
					}
				},
				Config: a.provider + `resource "miniflux_category" "blogs" { title = "Weblogs" }`,
				ConfigPlanChecks: resource.ConfigPlanChecks{PreApply: []plancheck.PlanCheck{
					plancheck.ExpectResourceAction(name, plancheck.ResourceActionCreate),
				}},
			},
		},
	})
}

func TestAccCategory_default(t *testing.T) {
	a := newAccount(t)
	config := a.provider + `resource "miniflux_category" "all" { title = "All" }`
	resource.ParallelTest(t, resource.TestCase{
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config:      config,
				ExpectError: regexp.MustCompile(fmt.Sprintf(`already exists with ID\s+%d`, a.category(t, "All").ID)),
			},
			{
				Config: config + `
import {
  to = miniflux_category.all
  id = "All"
}`,
				ConfigPlanChecks: resource.ConfigPlanChecks{PreApply: []plancheck.PlanCheck{
					plancheck.ExpectResourceAction("miniflux_category.all", plancheck.ResourceActionNoop),
				}},
			},
		},
	})
}

func TestAccCategory_importNumericTitle(t *testing.T) {
	a := newAccount(t)
	const name = "miniflux_category.year"
	resource.ParallelTest(t, resource.TestCase{
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		CheckDestroy:             a.onlyDefaults,
		Steps: []resource.TestStep{
			{Config: a.provider + `resource "miniflux_category" "year" { title = "20260" }`},
			{ResourceName: name, ImportState: true, ImportStateVerify: true, ImportStateId: "20260"},
		},
	})
}

// Miniflux deletes the feeds of a deleted category, declared or not.
func TestAccCategory_deleteKeepsForeignFeeds(t *testing.T) {
	a, feeds := newAccount(t), newFeedServer(t)
	config := a.provider + `resource "miniflux_category" "blogs" { title = "Blogs" }`
	resource.ParallelTest(t, resource.TestCase{
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		CheckDestroy:             a.onlyDefaults,
		Steps: []resource.TestStep{
			{Config: config},
			{
				PreConfig:   func() { a.addFeed(t, feeds.feed("tryout"), a.category(t, "Blogs").ID) },
				Config:      config,
				Destroy:     true,
				ExpectError: regexp.MustCompile(`(?s)would delete these feeds.*Feed tryout`),
			},
			{
				PreConfig: func() {
					if err := a.client.DeleteFeed(a.feed(t, feeds.feed("tryout")).ID); err != nil {
						t.Fatal(err)
					}
				},
				Config: config,
			},
		},
	})
}

// Terraform deletes a removed category before it updates the feeds leaving it.
func TestAccCategory_moveFeedsAndDelete(t *testing.T) {
	config := func(a *account, url, category, old string) string {
		return a.provider + fmt.Sprintf(`
resource "miniflux_category" "new" { title = "New" }
resource "miniflux_feed" "blog" {
  feed_url    = %q
  category_id = miniflux_category.%s.id
}
`, url, category) + old
	}

	t.Run("in two applies", func(t *testing.T) {
		a, url := newAccount(t), newFeedServer(t).feed("blog")
		const old = `resource "miniflux_category" "old" { title = "Old" }`
		resource.ParallelTest(t, resource.TestCase{
			ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
			CheckDestroy:             a.onlyDefaults,
			Steps: []resource.TestStep{
				{Config: config(a, url, "old", old)},
				{Config: config(a, url, "new", ""), ExpectError: regexp.MustCompile(`would\s+delete\s+these\s+feeds`)},
				{Config: config(a, url, "new", old)},
				{Config: config(a, url, "new", "")},
			},
		})
	})
	t.Run("in one apply", func(t *testing.T) {
		a, url := newAccount(t), newFeedServer(t).feed("blog")
		const old = `resource "miniflux_category" "old" {
  title = "Old"
  lifecycle { create_before_destroy = true }
}`
		resource.ParallelTest(t, resource.TestCase{
			ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
			CheckDestroy:             a.onlyDefaults,
			Steps: []resource.TestStep{
				{Config: config(a, url, "old", old)},
				{Config: config(a, url, "new", "")},
			},
		})
	})
}
