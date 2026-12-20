package provider

import (
	"fmt"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
	"github.com/hashicorp/terraform-plugin-testing/terraform"

	miniflux "miniflux.app/v2/client"
)

func TestAccUserSettings(t *testing.T) {
	a := newAccount(t)
	const name = "miniflux_user_settings.me"
	me := func() *miniflux.User {
		user, err := a.client.Me()
		if err != nil {
			t.Fatal(err)
		}
		return user
	}
	change := func(changes *miniflux.UserModificationRequest) func() {
		return func() {
			if _, err := a.client.UpdateUser(me().ID, changes); err != nil {
				t.Fatal(err)
			}
		}
	}
	config := a.provider + `
resource "miniflux_user_settings" "me" {
  theme                    = "dark_serif"
  timezone                 = "Europe/Berlin"
  entries_per_page         = 50
  media_playback_rate      = 1.5
  keyboard_shortcuts       = false
  stylesheet               = "a {}\r\nb {}"
  external_font_hosts      = "fonts.example.com"
  block_filter_entry_rules = ["EntryTitle=(?i)sponsored"]
}`
	language, theme := "fr_FR", "light_serif"
	resource.ParallelTest(t, resource.TestCase{
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		// Destroying the resource leaves the user and the settings alone.
		CheckDestroy: func(*terraform.State) error {
			if u := me(); u.Theme != "dark_serif" || u.Language != language {
				return fmt.Errorf("settings changed on destroy: %+v", u)
			}
			return nil
		},
		Steps: []resource.TestStep{
			{
				Config: config,
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(name, "theme", "dark_serif"),
					resource.TestCheckResourceAttr(name, "block_filter_entry_rules.0", "EntryTitle=(?i)sponsored"),
					resource.TestCheckResourceAttr(name, "language", "en_US"),
				),
			},
			// An import has no configured value to keep the CRLF of.
			{ResourceName: name, ImportState: true, ImportStateVerify: true, ImportStateVerifyIgnore: []string{"stylesheet"}},
			{PreConfig: change(&miniflux.UserModificationRequest{Language: &language}), Config: config, PlanOnly: true},
			{
				PreConfig: change(&miniflux.UserModificationRequest{Theme: &theme}),
				Config:    config,
				ConfigPlanChecks: resource.ConfigPlanChecks{PreApply: []plancheck.PlanCheck{
					plancheck.ExpectResourceAction(name, plancheck.ResourceActionUpdate),
				}},
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(name, "theme", "dark_serif"),
					resource.TestCheckResourceAttr(name, "language", "fr_FR"),
				),
			},
		},
	})
}
