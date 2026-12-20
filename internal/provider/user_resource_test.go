package provider

import (
	"errors"
	"fmt"
	"os"
	"regexp"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/providerserver"
	"github.com/hashicorp/terraform-plugin-go/tfprotov6"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/hashicorp/terraform-plugin-testing/tfversion"

	miniflux "miniflux.app/v2/client"
)

// writeOnly is the first Terraform version with write-only attributes.
var writeOnly = []tfversion.TerraformVersionCheck{tfversion.SkipBelow(tfversion.Version1_11_0)}

// newAdmin returns the administrator of the shared instance and a free username.
func newAdmin(t *testing.T) (*account, string) {
	t.Helper()
	if os.Getenv("TF_ACC") == "" {
		t.Skip("acceptance tests need TF_ACC=1 and Docker")
	}
	shared.up(t)
	return shared.account("admin"), fmt.Sprintf("declared%d", accountSeq.Add(1))
}

func (a *account) user(t *testing.T, username string) *miniflux.User {
	t.Helper()
	user, err := a.client.UserByUsername(username)
	if err != nil {
		t.Fatal(err)
	}
	return user
}

func (a *account) noUser(username string) resource.TestCheckFunc {
	return func(*terraform.State) error {
		if _, err := a.client.UserByUsername(username); !errors.Is(err, miniflux.ErrNotFound) {
			return fmt.Errorf("user %q is still there: %v", username, err)
		}
		return nil
	}
}

// signsIn checks the password by using it.
func signsIn(username, password string, want bool) resource.TestCheckFunc {
	return func(*terraform.State) error {
		_, err := miniflux.NewClient(shared.endpoint, username, password).Me()
		if (err == nil) != want {
			return fmt.Errorf("signing in as %q with %q: want success %t, got %v", username, password, want, err)
		}
		return nil
	}
}

func TestAccUser_lifecycle(t *testing.T) {
	a, username := newAdmin(t)
	renamed, subject := username+"-renamed", "subject-of-"+username
	const name = "miniflux_user.reader"
	config := func(username, password, rest string) string {
		return a.provider + fmt.Sprintf("resource \"miniflux_user\" \"reader\" {\n  username    = %q\n  password_wo = %q\n%s\n}\n",
			username, password, rest)
	}
	link := fmt.Sprintf("  openid_connect_id = %q", subject)
	action := func(a plancheck.ResourceActionType) resource.ConfigPlanChecks {
		return resource.ConfigPlanChecks{PreApply: []plancheck.PlanCheck{plancheck.ExpectResourceAction(name, a)}}
	}

	resource.ParallelTest(t, resource.TestCase{
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		TerraformVersionChecks:   writeOnly,
		CheckDestroy:             resource.ComposeAggregateTestCheckFunc(a.noUser(username), a.noUser(renamed)),
		Steps: []resource.TestStep{
			{
				Config: config(username, "first-password", link),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(name, "is_admin", "false"),
					resource.TestCheckResourceAttr(name, "openid_connect_id", subject),
					resource.TestCheckNoResourceAttr(name, "password_wo"),
					signsIn(username, "first-password", true),
					func(*terraform.State) error {
						if got := a.user(t, username).OpenIDConnectID; got != subject {
							return fmt.Errorf("the server has the OpenID Connect ID %q", got)
						}
						return nil
					},
				),
			},
			{ResourceName: name, ImportState: true, ImportStateVerify: true},
			{ResourceName: name, ImportState: true, ImportStateVerify: true, ImportStateId: username},
			{ResourceName: name, ImportState: true, ImportStateId: "nobody", ExpectError: regexp.MustCompile(`Failed to read user`)},
			// The password alone is no change: Terraform cannot see it.
			{Config: config(username, "second-password", link), PlanOnly: true},
			{
				Config:           config(renamed, "second-password", link+"\n  is_admin = true\n  password_wo_version = 2"),
				ConfigPlanChecks: action(plancheck.ResourceActionUpdate),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(name, "is_admin", "true"),
					signsIn(renamed, "second-password", true),
					signsIn(renamed, "first-password", false),
				),
			},
			// Left out, the link stays and is not managed.
			{Config: config(renamed, "second-password", "  is_admin = true\n  password_wo_version = 2"), PlanOnly: true},
			{
				Config:           config(renamed, "third-password", "  openid_connect_id = \"other-"+subject+"\""),
				ConfigPlanChecks: action(plancheck.ResourceActionReplace),
				Check:            signsIn(renamed, "third-password", true),
			},
			{
				PreConfig: func() {
					if err := a.client.DeleteUser(a.user(t, renamed).ID); err != nil {
						t.Fatal(err)
					}
				},
				Config:           config(renamed, "third-password", "  openid_connect_id = \"other-"+subject+"\""),
				ConfigPlanChecks: action(plancheck.ResourceActionCreate),
			},
		},
	})
}

// A user and what it owns are declared together: the second provider signs in as
// a user that does not exist until the first one creates it.
func TestAccUser_withOwnCategories(t *testing.T) {
	a, username := newAdmin(t)
	config := a.provider + fmt.Sprintf(`
provider "reader" {
  endpoint = %q
  username = %q
  password = "password"
}
resource "miniflux_user" "reader" {
  username    = %q
  password_wo = "password"
}
resource "miniflux_category" "blogs" {
  provider   = reader
  depends_on = [miniflux_user.reader]
  title      = "Blogs"
}`, shared.endpoint, username, username)
	resource.ParallelTest(t, resource.TestCase{
		// Two names, because the test framework serves all aliases of a provider from
		// one process, where the last configuration wins. Terraform starts one for each.
		ProtoV6ProviderFactories: map[string]func() (tfprotov6.ProviderServer, error){
			"miniflux": providerserver.NewProtocol6WithError(New("test")()),
			"reader":   providerserver.NewProtocol6WithError(New("test")()),
		},
		TerraformVersionChecks: writeOnly,
		CheckDestroy:           a.noUser(username),
		Steps: []resource.TestStep{{
			Config: config,
			Check: func(*terraform.State) error {
				categories, err := miniflux.NewClient(shared.endpoint, username, "password").Categories()
				if err != nil || len(categories) != 2 {
					return fmt.Errorf("the user has the categories %v, %v", categories, err)
				}
				return nil
			},
		}},
	})
}

func TestAccUser_refusals(t *testing.T) {
	a, username := newAdmin(t)
	existing := newAccount(t)
	config := func(username string) string {
		return a.provider + fmt.Sprintf(`resource "miniflux_user" "reader" {
  username    = %q
  password_wo = "password"
}`, username)
	}
	resource.ParallelTest(t, resource.TestCase{
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		TerraformVersionChecks:   writeOnly,
		Steps: []resource.TestStep{
			{Config: config("Reader"), ExpectError: regexp.MustCompile(`must be in lower case`)},
			{Config: config(existing.username), ExpectError: regexp.MustCompile(`already exists with ID`)},
			{
				Config: existing.provider + fmt.Sprintf(`resource "miniflux_user" "reader" {
  username    = %q
  password_wo = "password"
}`, username),
				ExpectError: regexp.MustCompile(`(?i)forbidden`),
			},
		},
	})
}

// IDs start over in an emptied database, so the ID in the state can belong to
// somebody else there.
func TestUserModel_isAnother(t *testing.T) {
	for name, tc := range map[string]struct {
		username, subject string
		want              bool
	}{
		"same user":                 {"reader", "s1", false},
		"same user, link removed":   {"reader", "", false},
		"renamed, recognised":       {"renamed", "s1", false},
		"other user with a link":    {"other", "s2", true},
		"other user without a link": {"other", "", true},
	} {
		t.Run(name, func(t *testing.T) {
			var state userModel
			state.apply(&miniflux.User{ID: 2, Username: "reader", OpenIDConnectID: "s1"})
			if got := state.isAnother(&miniflux.User{ID: 2, Username: tc.username, OpenIDConnectID: tc.subject}); got != tc.want {
				t.Errorf("got %t, want %t", got, tc.want)
			}
		})
	}
	if (&userModel{}).isAnother(&miniflux.User{ID: 2, Username: "reader"}) {
		t.Error("a freshly imported user must be accepted")
	}
}
