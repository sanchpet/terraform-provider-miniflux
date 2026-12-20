package provider

import (
	"fmt"
	"os"
	"reflect"
	"slices"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
)

// The reason this provider exists: an emptied instance is rebuilt by one apply,
// with the state file at hand or without it.
func TestAccRebuildAfterWipe(t *testing.T) {
	if os.Getenv("TF_ACC") == "" {
		t.Skip("acceptance tests need TF_ACC=1 and Docker")
	}
	t.Parallel()
	inst := &instance{project: fmt.Sprintf("tfacc-miniflux-wipe-%d", os.Getpid())}
	t.Cleanup(func() {
		if err := inst.remove(); err != nil {
			t.Error(err)
		}
	})
	inst.up(t)
	feeds := newFeedServer(t)

	config := inst.account("admin").provider + fmt.Sprintf(`
import {
  to = miniflux_category.all
  id = "All"
}
resource "miniflux_category" "all" { title = "All" }
resource "miniflux_category" "blogs" { title = "Blogs" }
resource "miniflux_category" "news" {
  title         = "News"
  hide_globally = true
}
resource "miniflux_feed" "plain" {
  feed_url    = %q
  category_id = miniflux_category.all.id
}
resource "miniflux_feed" "tuned" {
  feed_url                 = %q
  category_id              = miniflux_category.blogs.id
  title                    = "Tuned"
  scraper_rules            = "article"
  block_filter_entry_rules = ["EntryTitle=(?i)sponsored"]
}
resource "miniflux_feed" "moved" {
  feed_url    = %q
  category_id = miniflux_category.news.id
  disabled    = true
}
resource "miniflux_user_settings" "me" {
  theme                   = "dark_serif"
  keep_filter_entry_rules = ["EntryURL=.+"]
}`, feeds.feed("plain"), feeds.feed("tuned"), feeds.moved("moved"))

	var before []string
	record := func(*terraform.State) (err error) {
		before, err = snapshot(inst.account("admin"))
		if err == nil && len(before) != 7 {
			err = fmt.Errorf("expected 3 categories, 3 feeds and the settings, got %d: %v", len(before), before)
		}
		return err
	}
	compare := func(*terraform.State) error {
		after, err := snapshot(inst.account("admin"))
		if err == nil && !reflect.DeepEqual(before, after) {
			err = fmt.Errorf("rebuilt instance differs\nbefore: %v\nafter:  %v", before, after)
		}
		return err
	}
	wipe := func() {
		if err := inst.wipe(); err != nil {
			t.Fatal(err)
		}
		if empty, err := snapshot(inst.account("admin")); err != nil || len(empty) != 2 {
			t.Fatalf("the instance is not empty after the wipe: %v, %v", empty, err)
		}
	}
	created := resource.ConfigPlanChecks{PreApply: []plancheck.PlanCheck{
		plancheck.ExpectResourceAction("miniflux_category.blogs", plancheck.ResourceActionCreate),
		plancheck.ExpectResourceAction("miniflux_feed.tuned", plancheck.ResourceActionCreate),
	}}

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{Config: config, Check: record},
			{PreConfig: wipe, Config: config, ConfigPlanChecks: created, Check: compare},
		},
	})
	wipe()
	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps:                    []resource.TestStep{{Config: config, ConfigPlanChecks: created, Check: compare}},
	})
}

// snapshot describes everything the provider manages, without the IDs and
// timestamps that legitimately differ on a rebuilt instance.
func snapshot(a *account) ([]string, error) {
	user, err := a.client.Me()
	if err != nil {
		return nil, err
	}
	categories, err := a.client.Categories()
	if err != nil {
		return nil, err
	}
	feeds, err := a.client.Feeds()
	if err != nil {
		return nil, err
	}
	var lines []string
	for _, c := range categories {
		lines = append(lines, fmt.Sprintf("category %s hidden=%t", c.Title, c.HideGlobally))
	}
	for _, f := range feeds {
		var m feedModel
		m.apply(f)
		req := m.creationRequest()
		req.CategoryID = 0
		lines = append(lines, fmt.Sprintf("feed %q in %s: %+v", f.Title, f.Category.Title, *req))
	}
	slices.Sort(lines)
	settings := userSettingsFrom(user, userSettingsModel{})
	return append(lines, fmt.Sprintf("settings %+v", *settings)), nil
}
