package provider

import (
	"context"
	"fmt"
	"regexp"
	"slices"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
	"github.com/hashicorp/terraform-plugin-testing/terraform"

	"github.com/latchkeyid/terraform-provider-latchkey/internal/latchkey"
)

// TestAccCorsOrigins: the org's browser origins (ADR 044) are one whole
// list — set, replaced in place, imported, and cleared on destroy.
func TestAccCorsOrigins(t *testing.T) {
	testIssuer(t)
	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: factories,
		CheckDestroy:             checkCorsOrigins(),
		Steps: []resource.TestStep{
			{
				// the stored form only: a path or trailing slash is refused
				// at plan time rather than diffing after the API normalizes it
				Config: `
resource "latchkey_cors_origins" "this" {
  origins = ["https://team.acme.test/"]
}`,
				ExpectError: regexp.MustCompile(`exact lower-case https origin`),
			},
			{
				Config: `
resource "latchkey_cors_origins" "this" {
  origins = ["https://team.acme.test", "https://admin.acme.test:8443"]
}`,
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrSet("latchkey_cors_origins.this", "id"),
					resource.TestCheckResourceAttr("latchkey_cors_origins.this", "origins.#", "2"),
					checkCorsOrigins("https://team.acme.test", "https://admin.acme.test:8443"),
				),
			},
			{
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{
						plancheck.ExpectResourceAction("latchkey_cors_origins.this", plancheck.ResourceActionUpdate),
					},
				},
				Config: `
resource "latchkey_cors_origins" "this" {
  origins = ["https://team.acme.test"]
}`,
				Check: checkCorsOrigins("https://team.acme.test"),
			},
			{
				ResourceName:      "latchkey_cors_origins.this",
				ImportState:       true,
				ImportStateId:     "acme",
				ImportStateVerify: true,
			},
		},
	})
}

func checkCorsOrigins(want ...string) resource.TestCheckFunc {
	return func(*terraform.State) error {
		got, err := testAPI().CorsOrigins(context.Background())
		if err != nil {
			return err
		}
		if len(got) == 0 && len(want) == 0 {
			return nil
		}
		if !slices.Equal(got, want) {
			return fmt.Errorf("cors origins = %v, want %v", got, want)
		}
		return nil
	}
}

// TestAccSelfServeTenants: the setting (ADR 045) is replaced whole; the
// cap reads back as 10 when unset without a diff; founder roles must be
// live registry roles; destroy switches it off.
func TestAccSelfServeTenants(t *testing.T) {
	testIssuer(t)
	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: factories,
		CheckDestroy:             checkSelfServe(false, "", 10),
		Steps: []resource.TestStep{
			{
				Config: `
resource "latchkey_role" "owner" {
  slug         = "founder"
  display_name = "Founder"
  base_level   = "admin"
  sole_holder  = true
}

resource "latchkey_self_serve_tenants" "this" {
  enabled       = true
  founder_level = "admin"
  founder_roles = [latchkey_role.owner.slug]
}`,
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr("latchkey_self_serve_tenants.this", "enabled", "true"),
					resource.TestCheckResourceAttr("latchkey_self_serve_tenants.this", "founder_roles.0", "founder"),
					resource.TestCheckResourceAttr("latchkey_self_serve_tenants.this", "max_per_identity_per_day", "10"),
					checkSelfServe(true, "admin", 10),
				),
			},
			{
				// a setting stored without a cap (0) reads back as 10: no diff
				PreConfig: func() {
					if err := testAPI().SetSelfServeTenants(context.Background(), latchkey.SelfServeTenants{
						Enabled: true, FounderLevel: "admin", FounderRoles: []string{"founder"},
					}); err != nil {
						t.Fatal(err)
					}
				},
				PlanOnly: true,
				Config: `
resource "latchkey_role" "owner" {
  slug         = "founder"
  display_name = "Founder"
  base_level   = "admin"
  sole_holder  = true
}

resource "latchkey_self_serve_tenants" "this" {
  enabled       = true
  founder_level = "admin"
  founder_roles = [latchkey_role.owner.slug]
}`,
			},
			{
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{
						plancheck.ExpectResourceAction("latchkey_self_serve_tenants.this", plancheck.ResourceActionUpdate),
					},
				},
				Config: `
resource "latchkey_self_serve_tenants" "this" {
  enabled                  = true
  founder_level            = "member"
  max_per_identity_per_day = 3
}`,
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckNoResourceAttr("latchkey_self_serve_tenants.this", "founder_roles"),
					resource.TestCheckResourceAttr("latchkey_self_serve_tenants.this", "max_per_identity_per_day", "3"),
					checkSelfServe(true, "member", 3),
				),
			},
			{
				ResourceName:      "latchkey_self_serve_tenants.this",
				ImportState:       true,
				ImportStateId:     "acme",
				ImportStateVerify: true,
			},
			{
				// disabled keeps the rest of the setting as written
				Config: `
resource "latchkey_self_serve_tenants" "this" {
  enabled       = false
  founder_level = "member"
}`,
				Check: checkSelfServe(false, "member", 10),
			},
			{
				Config: `
resource "latchkey_self_serve_tenants" "this" {
  enabled = true
}`,
				ExpectError: regexp.MustCompile(`founder_level is required`),
			},
			{
				Config: `
resource "latchkey_self_serve_tenants" "this" {
  enabled       = true
  founder_level = "admin"
  founder_roles = ["never-defined"]
}`,
				ExpectError: regexp.MustCompile(`not defined for this organization`),
			},
		},
	})
}

func checkSelfServe(enabled bool, level string, perDay int64) resource.TestCheckFunc {
	return func(*terraform.State) error {
		s, err := testAPI().GetSelfServeTenants(context.Background())
		if err != nil {
			return err
		}
		if s.Enabled != enabled || (enabled && s.FounderLevel != level) || s.MaxPerIdentityPerDay != perDay {
			return fmt.Errorf("self-serve tenants = %+v, want enabled=%v level=%q cap=%d", *s, enabled, level, perDay)
		}
		return nil
	}
}
