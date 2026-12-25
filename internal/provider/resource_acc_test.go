package provider

import (
	"context"
	"fmt"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/IUCLabs/ccproxy/adminapi"
	"github.com/IUCLabs/ccproxy/adminapi/adminapitest"
	"github.com/hashicorp/terraform-plugin-framework/providerserver"
	"github.com/hashicorp/terraform-plugin-go/tfprotov6"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
)

var accFactories = map[string]func() (tfprotov6.ProviderServer, error){
	"ccproxy": providerserver.NewProtocol6WithError(New("test")()),
}

func accServer(t *testing.T) (*adminapi.Client, string) {
	t.Helper()
	srv, c := adminapitest.NewServer(t)
	return c, fmt.Sprintf("provider \"ccproxy\" {\n  endpoint = %q\n  token    = %q\n}\n", srv.URL, adminapitest.Token)
}

func checkSubscription(c *adminapi.Client, alias string, want func(adminapi.Subscription) error) resource.TestCheckFunc {
	return func(*terraform.State) error {
		s, err := c.GetSubscription(context.Background(), alias)
		if err != nil {
			return err
		}
		return want(s)
	}
}

func checkGone(c *adminapi.Client) resource.TestCheckFunc {
	return func(*terraform.State) error {
		ctx := context.Background()
		subs, err := c.ListSubscriptions(ctx)
		if err != nil {
			return err
		}
		roles, err := c.ListRoles(ctx)
		if err != nil {
			return err
		}
		if len(subs)+len(roles) != 0 {
			return fmt.Errorf("left behind: %d subscriptions, %d roles", len(subs), len(roles))
		}
		return nil
	}
}

func TestAccSubscription(t *testing.T) {
	c, prov := accServer(t)
	cfg := func(alias, name, extra string) string {
		return prov + fmt.Sprintf(`
resource "ccproxy_subscription" "s" {
  alias = %q
  name  = %q
%s}
`, alias, name, extra)
	}
	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: accFactories,
		CheckDestroy:             checkGone(c),
		Steps: []resource.TestStep{
			{
				Config:      cfg("team-a", "a@example.com", "  token_expires_at = \"2027-01-31T00:00:00.1234567Z\"\n"),
				PlanOnly:    true,
				ExpectError: regexp.MustCompile(`at most microsecond precision`),
			},
			{
				Config: cfg("team-a", "a@example.com", ""),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("ccproxy_subscription.s", "enabled", "true"),
					resource.TestCheckNoResourceAttr("ccproxy_subscription.s", "token_expires_at"),
					resource.TestCheckResourceAttrSet("ccproxy_subscription.s", "created_at"),
					checkSubscription(c, "team-a", func(s adminapi.Subscription) error {
						if s.Name != "a@example.com" || !s.Enabled {
							return fmt.Errorf("server has %+v", s)
						}
						return nil
					}),
				),
			},
			{
				Config: cfg("team-a", "b@example.com", "  enabled          = false\n  token_expires_at = \"2027-01-31T10:00:00+10:00\"\n"),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{plancheck.ExpectResourceAction("ccproxy_subscription.s", plancheck.ResourceActionUpdate)},
				},
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("ccproxy_subscription.s", "token_expires_at", "2027-01-31T10:00:00+10:00"),
					checkSubscription(c, "team-a", func(s adminapi.Subscription) error {
						if s.Name != "b@example.com" || s.Enabled || s.TokenExpiresAt == nil || s.TokenExpiresAt.UTC().Format("2006-01-02T15") != "2027-01-31T00" {
							return fmt.Errorf("server has %+v", s)
						}
						return nil
					}),
				),
			},
			{
				ResourceName:                         "ccproxy_subscription.s",
				ImportState:                          true,
				ImportStateId:                        "team-a",
				ImportStateVerify:                    true,
				ImportStateVerifyIdentifierAttribute: "alias",
				ImportStateVerifyIgnore:              []string{"token_expires_at"},
				ImportStateCheck: func(states []*terraform.InstanceState) error {
					if len(states) != 1 || states[0].Attributes["token_expires_at"] != "2027-01-31T00:00:00Z" {
						return fmt.Errorf("imported %+v", states)
					}
					return nil
				},
			},
			{
				Config: cfg("team-b", "b@example.com", "  enabled = false\n"),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{plancheck.ExpectResourceAction("ccproxy_subscription.s", plancheck.ResourceActionDestroyBeforeCreate)},
				},
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("ccproxy_subscription.s", "alias", "team-b"),
					func(*terraform.State) error {
						if _, err := c.GetSubscription(context.Background(), "team-a"); !adminapi.IsNotFound(err) {
							return fmt.Errorf("old alias still present: %v", err)
						}
						return nil
					},
				),
			},
			{
				PreConfig: func() {
					if err := c.DeleteSubscription(context.Background(), "team-b"); err != nil {
						t.Fatal(err)
					}
				},
				Config: cfg("team-b", "b@example.com", "  enabled = false\n"),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{plancheck.ExpectResourceAction("ccproxy_subscription.s", plancheck.ResourceActionCreate)},
				},
				Check: checkSubscription(c, "team-b", func(s adminapi.Subscription) error {
					if s.Enabled {
						return fmt.Errorf("recreated subscription is enabled")
					}
					return nil
				}),
			},
		},
	})
}

func TestAccRole(t *testing.T) {
	c, prov := accServer(t)
	subs := `
resource "ccproxy_subscription" "a" {
  alias = "a"
  name  = "a@example.com"
}

resource "ccproxy_subscription" "b" {
  alias = "b"
  name  = "b@example.com"
}
`
	cfg := func(name, body string) string {
		return prov + subs + fmt.Sprintf(`
resource "ccproxy_role" "r" {
  name = %q
%s}
`, name, body)
	}
	full := `  subscriptions          = [ccproxy_subscription.b.alias, ccproxy_subscription.a.alias]
  ttl_seconds            = 3600
  max_ttl_seconds        = 86400
  max_keys_per_client    = 5
  bound_service_accounts = ["ci/runner", "ci/builder"]
  bound_groups           = ["admins"]
  bound_entities         = ["00000000-0000-0000-0000-000000000001"]
`
	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: accFactories,
		CheckDestroy:             checkGone(c),
		Steps: []resource.TestStep{
			{
				Config:      cfg("ci", "  ttl_seconds     = 120\n  max_ttl_seconds = 60\n"),
				PlanOnly:    true,
				ExpectError: regexp.MustCompile(`max_ttl_seconds must be at least ttl_seconds`),
			},
			{
				Config:      cfg("ci", "  ttl_seconds     = 60\n  max_ttl_seconds = 9223372037\n"),
				PlanOnly:    true,
				ExpectError: regexp.MustCompile(`(?s)max_ttl_seconds.*between 1 and 9223372036`),
			},
			{
				Config: cfg("ci", full),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("ccproxy_role.r", "subscriptions.#", "2"),
					resource.TestCheckResourceAttr("ccproxy_role.r", "subscriptions.0", "b"),
					resource.TestCheckResourceAttr("ccproxy_role.r", "subscriptions.1", "a"),
					resource.TestCheckTypeSetElemAttr("ccproxy_role.r", "bound_service_accounts.*", "ci/builder"),
					func(*terraform.State) error {
						r, err := c.GetRole(context.Background(), "ci")
						if err != nil {
							return err
						}
						if r.TTLSeconds != 3600 || r.MaxTTLSeconds != 86400 || r.MaxKeysPerClient != 5 || len(r.BoundServiceAccounts) != 2 {
							return fmt.Errorf("server has %+v", r)
						}
						return nil
					},
				),
			},
			{
				PreConfig: func() {
					ctx := context.Background()
					r, err := c.GetRole(ctx, "ci")
					if err != nil {
						t.Fatal(err)
					}
					if _, err := c.PutRole(ctx, "ci", adminapi.PutRoleRequest{
						Subscriptions: r.Subscriptions, TTLSeconds: &r.TTLSeconds, MaxTTLSeconds: &r.MaxTTLSeconds,
						MaxKeysPerClient:     r.MaxKeysPerClient,
						BoundServiceAccounts: append(r.BoundServiceAccounts, r.BoundServiceAccounts...),
						BoundGroups:          append(r.BoundGroups, r.BoundGroups...),
						BoundEntities:        append(r.BoundEntities, r.BoundEntities...),
					}); err != nil {
						t.Fatal(err)
					}
				},
				Config: cfg("ci", full),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{plancheck.ExpectEmptyPlan()},
				},
			},
			{
				ResourceName:                         "ccproxy_role.r",
				ImportState:                          true,
				ImportStateId:                        "ci",
				ImportStateVerify:                    true,
				ImportStateVerifyIdentifierAttribute: "name",
			},
			{
				Config: cfg("ci", "  subscriptions   = [ccproxy_subscription.a.alias]\n  ttl_seconds     = 60\n  max_ttl_seconds = 60\n"),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{plancheck.ExpectResourceAction("ccproxy_role.r", plancheck.ResourceActionUpdate)},
				},
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("ccproxy_role.r", "max_keys_per_client", "0"),
					resource.TestCheckResourceAttr("ccproxy_role.r", "bound_groups.#", "0"),
					func(*terraform.State) error {
						r, err := c.GetRole(context.Background(), "ci")
						if err != nil {
							return err
						}
						if len(r.Subscriptions) != 1 || len(r.BoundGroups) != 0 || r.MaxKeysPerClient != 0 {
							return fmt.Errorf("PUT must fully replace, server has %+v", r)
						}
						return nil
					},
				),
			},
			{
				Config: cfg("ci2", "  ttl_seconds     = 60\n  max_ttl_seconds = 60\n"),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{plancheck.ExpectResourceAction("ccproxy_role.r", plancheck.ResourceActionDestroyBeforeCreate)},
				},
			},
			{
				PreConfig: func() {
					if err := c.DeleteRole(context.Background(), "ci2"); err != nil {
						t.Fatal(err)
					}
				},
				Config: cfg("ci2", "  ttl_seconds     = 60\n  max_ttl_seconds = 60\n"),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{plancheck.ExpectResourceAction("ccproxy_role.r", plancheck.ResourceActionCreate)},
				},
			},
		},
	})
}

func TestAccSubscriptionDeleteInUse(t *testing.T) {
	c, prov := accServer(t)
	sub := prov + `
resource "ccproxy_subscription" "s" {
  alias = "team-a"
  name  = "a@example.com"
}
`
	ttl := int64(60)
	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: accFactories,
		CheckDestroy:             checkGone(c),
		Steps: []resource.TestStep{
			{Config: sub},
			{
				PreConfig: func() {
					if _, err := c.PutRole(context.Background(), "out-of-band", adminapi.PutRoleRequest{
						Subscriptions: []string{"team-a"}, TTLSeconds: &ttl, MaxTTLSeconds: &ttl,
					}); err != nil {
						t.Fatal(err)
					}
				},
				Config:      prov,
				ExpectError: regexp.MustCompile(`(?s)Subscription still in use.*team-a is listed by at least one role`),
			},
			{
				PreConfig: func() {
					if err := c.DeleteRole(context.Background(), "out-of-band"); err != nil {
						t.Fatal(err)
					}
				},
				Config: prov,
			},
		},
	})
}

func TestAccSubscriptionImportOffset(t *testing.T) {
	c, prov := accServer(t)
	exp := time.Date(2027, 1, 31, 0, 0, 0, 0, time.UTC)
	if _, err := c.PutSubscription(context.Background(), "team-a", adminapi.PutSubscriptionRequest{Name: "a@example.com", TokenExpiresAt: &exp}); err != nil {
		t.Fatal(err)
	}
	cfg := prov + `
resource "ccproxy_subscription" "s" {
  alias            = "team-a"
  name             = "a@example.com"
  token_expires_at = "2027-01-31T10:00:00+10:00"
}
`
	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: accFactories,
		CheckDestroy:             checkGone(c),
		Steps: []resource.TestStep{
			{
				Config: cfg + `
import {
  to = ccproxy_subscription.s
  id = "team-a"
}
`,
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{plancheck.ExpectResourceAction("ccproxy_subscription.s", plancheck.ResourceActionNoop)},
				},
				Check: resource.TestCheckResourceAttr("ccproxy_subscription.s", "token_expires_at", "2027-01-31T00:00:00Z"),
			},
			{
				Config: cfg,
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{plancheck.ExpectEmptyPlan()},
				},
			},
			{
				Config: strings.Replace(cfg, "10:00:00+10:00", "10:00:00.5+10:00", 1),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{plancheck.ExpectResourceAction("ccproxy_subscription.s", plancheck.ResourceActionUpdate)},
				},
				Check: resource.TestCheckResourceAttr("ccproxy_subscription.s", "token_expires_at", "2027-01-31T10:00:00.5+10:00"),
			},
		},
	})
}

func TestAccRoleRemoveSubscription(t *testing.T) {
	c, prov := accServer(t)
	sub := func(alias string) string {
		return fmt.Sprintf(`
resource "ccproxy_subscription" %[1]q {
  alias = %[1]q
  name  = "%[1]s@example.com"

  lifecycle {
    create_before_destroy = true
  }
}
`, alias)
	}
	role := func(subs string) string {
		return fmt.Sprintf(`
resource "ccproxy_role" "r" {
  name            = "ci"
  subscriptions   = [%s]
  ttl_seconds     = 60
  max_ttl_seconds = 60
}
`, subs)
	}
	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: accFactories,
		CheckDestroy:             checkGone(c),
		Steps: []resource.TestStep{
			{Config: prov + sub("a") + sub("b") + role("ccproxy_subscription.a.alias, ccproxy_subscription.b.alias")},
			{
				Config: prov + sub("a") + role("ccproxy_subscription.a.alias"),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{
						plancheck.ExpectResourceAction("ccproxy_subscription.b", plancheck.ResourceActionDestroy),
						plancheck.ExpectResourceAction("ccproxy_role.r", plancheck.ResourceActionUpdate),
					},
				},
				Check: func(*terraform.State) error {
					if _, err := c.GetSubscription(context.Background(), "b"); !adminapi.IsNotFound(err) {
						return fmt.Errorf("subscription b still present: %v", err)
					}
					r, err := c.GetRole(context.Background(), "ci")
					if err != nil || strings.Join(r.Subscriptions, ",") != "a" {
						return fmt.Errorf("role = %+v, %v", r, err)
					}
					return nil
				},
			},
		},
	})
}

func TestAccSubscriptionReplaceInRole(t *testing.T) {
	c, prov := accServer(t)
	cfg := func(alias, name string) string {
		return prov + fmt.Sprintf(`
resource "ccproxy_subscription" "s" {
  alias = %q
  name  = %q

  lifecycle {
    create_before_destroy = true
  }
}

resource "ccproxy_role" "r" {
  name            = "ci"
  subscriptions   = [ccproxy_subscription.s.alias]
  ttl_seconds     = 60
  max_ttl_seconds = 60
}
`, alias, name)
	}
	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: accFactories,
		CheckDestroy:             checkGone(c),
		Steps: []resource.TestStep{
			{Config: cfg("team-a", "a@example.com")},
			{
				Config: cfg("team-b", "b@example.com"),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{
						plancheck.ExpectResourceAction("ccproxy_subscription.s", plancheck.ResourceActionCreateBeforeDestroy),
						plancheck.ExpectResourceAction("ccproxy_role.r", plancheck.ResourceActionUpdate),
					},
				},
				Check: func(*terraform.State) error {
					if _, err := c.GetSubscription(context.Background(), "team-a"); !adminapi.IsNotFound(err) {
						return fmt.Errorf("old alias still present: %v", err)
					}
					r, err := c.GetRole(context.Background(), "ci")
					if err != nil || strings.Join(r.Subscriptions, ",") != "team-b" {
						return fmt.Errorf("role = %+v, %v", r, err)
					}
					return nil
				},
			},
			{
				Config:      cfg("team-c", "b@example.com"),
				ExpectError: regexp.MustCompile(`Subscription name already in use`),
			},
		},
	})
}
