# terraform-provider-latchkey

Manage a [Latchkey](https://latchkey.id) organization's configuration as
code: OIDC clients, membership grants, custom auth domains, hosted-page
branding, mail templates, tenants, role definitions, teams, tenant
grants, API keys, browser (CORS) origins and self-serve tenants — everything the org API exposes.

The provider authenticates as the org's **own confidential service
client** (OAuth2 `client_credentials`), so Terraform can do exactly what
the org could do itself and nothing more. No platform credentials, no
staff tokens.

## Usage

```hcl
terraform {
  required_providers {
    latchkey = {
      source = "latchkeyid/latchkey"
    }
  }
}

provider "latchkey" {
  issuer = "https://auth.anythink.io" # or your custom auth domain
  org    = "acme"
  # client_id / client_secret via LATCHKEY_CLIENT_ID / LATCHKEY_CLIENT_SECRET
}

resource "latchkey_client" "web" {
  name          = "acme-web"
  redirect_uris = ["https://app.acme.com/callback"]
}

resource "latchkey_client" "app" {
  name          = "acme-app"
  redirect_uris = ["acme://auth/callback"]

  # Who signs in with a fixed code and gets no email/SMS: the app-store
  # reviewer's address, and every address under a test-identity domain
  # (owner-1@review.acme.com, admin-2@…) for an acceptance suite. Use a
  # domain you control. Omit the block to turn it off.
  review_login = {
    email  = "applereview@acme.com"
    domain = "review.acme.com"
    code   = var.review_code # 6–12 digits; write-only, kept in state
  }
}

resource "latchkey_client" "backend" {
  name   = "acme-backend"
  public = false
  secret = var.backend_client_secret # hashed client-side before it leaves Terraform

  # Per-client TTLs, seconds; 0 (the default) is the platform default —
  # access_token_ttl 1h, session_ttl 30d (ADR 001).
  access_token_ttl = 3600    # 60–86400
  session_ttl      = 2592000 # 300–7776000; rescheduled on every refresh

  # RFC 8693 token exchange, this client as the actor: turn a live Latchkey
  # token into one an external system trusts (a cloud's OIDC federation,
  # your own API). Omit the block to keep the grant off.
  exchange = {
    audiences = ["acme-cloud-federation"]
    claims    = ["https://aws.amazon.com/tags"]
    subject   = true # may replace `sub` — the shape the trust policy matches
    ttl       = 3600 # ceiling; expires_in may shorten per token
  }

  # The product this backend is (Latchkey ADR 016): its client_credentials
  # tokens carry `product` and `client_id` and no org-level `ns` key, so
  # another product never reads it as staff. Only the org's owner or staff
  # may change it — apply as the owner (`terraform login`). "" clears it;
  # omit it to leave the client's product unmanaged.
  product = "acme-api"
}

resource "latchkey_branding" "this" {
  accent   = "#1a73e8"
  tagline  = "Your neighbourhood, connected."
  bg_fit   = "tile"
  bg_scrim = "soft"
}

resource "latchkey_mail_template" "login" {
  kind    = "login"
  subject = "Sign in to Acme"
  body    = "Click to sign in:\n{{.Link}}\n\nThe link works once and expires in 15 minutes."
}

resource "latchkey_auth_domain" "main" {
  domain = "auth.acme.com" # pair with your DNS record + domain mapping
}

resource "latchkey_grant" "ops" {
  email = "ops@acme.com"
  role  = "member"
}

# Tenants are the units SSO, teams, keys and grants attach to; an
# enterprise is a tenant other tenants point at (one level deep).
resource "latchkey_tenant" "hq" {
  slug         = "mcdonalds"
  display_name = "McDonald's"
  sso_required = true
}

resource "latchkey_tenant" "store" {
  slug         = "store-451"
  display_name = "Store 451"
  parent       = latchkey_tenant.hq.slug
}

# The org's role vocabulary — granting a role confers its base_level at
# token mint.
resource "latchkey_role" "manager" {
  slug         = "manager"
  display_name = "Store manager"
  base_level   = "admin"
}

# One owner seat per tenant: a sole_holder role is held by at most one
# live grant per tenant and moves by tenant transfer.
resource "latchkey_role" "owner" {
  slug         = "owner"
  display_name = "Owner"
  base_level   = "admin"
  sole_holder  = true
}

# Any signed-in person may claim a tenant; its founder is granted admin
# and the owner seat. max_per_identity_per_day defaults to 10.
resource "latchkey_self_serve_tenants" "this" {
  enabled       = true
  founder_level = "admin"
  founder_roles = [latchkey_role.owner.slug]
}

# The exact https origins a product's own UI calls the org API from.
resource "latchkey_cors_origins" "this" {
  origins = ["https://team.acme.com"]
}

resource "latchkey_team" "franchisees" {
  slug         = "franchisees"
  tenant       = latchkey_tenant.hq.slug
  display_name = "Franchisee group"
  bindings = [{
    ns    = "acme/store-451"
    level = "member"
    roles = [latchkey_role.manager.slug]
  }]
}

resource "latchkey_team_member" "pat" {
  team  = latchkey_team.franchisees.slug
  email = "pat@acme.com"
}

resource "latchkey_tenant_grant" "lee" {
  tenant = latchkey_tenant.store.slug
  email  = "lee@acme.com"
  level  = "member"
  roles  = [latchkey_role.manager.slug]
}

resource "latchkey_mail_template" "tenant_invite" {
  kind    = "tenant_invite"
  subject = "You're invited to {{.TenantName}} on {{.OrgName}}"
  body    = "Accept your place: {{.Link}}"
}

resource "latchkey_webhook" "product" {
  url    = "https://api.example.com/latchkey/webhooks"
  secret = var.latchkey_webhook_secret # sensitive — never in plan output
  events = ["invitation.*", "membership.set"]
}
```

Every provider attribute falls back to the environment: `LATCHKEY_ISSUER`,
`LATCHKEY_ORG`, `LATCHKEY_CLIENT_ID`, `LATCHKEY_CLIENT_SECRET`.

`issuer` is the platform issuer `https://auth.anythink.io` or the org's
custom auth domain. `https://auth.latchkey.id` was the platform issuer
until 2026-12-30 (Latchkey ADR 057); a configuration that still names it
keeps working while it is retired, with the same service client, so move
it to `https://auth.anythink.io` at your convenience. No resource stores
the issuer, so the change plans no update.

## Resources

| Resource | Manages | On destroy |
| --- | --- | --- |
| `latchkey_org` | **Estate-level:** a product organization created through the estate (the account above orgs) — `slug`, `display_name`, `owner_email`, all fixed at creation, and its anythink tenant: `tenant` (an existing house tenant the owner administers — key, ref or slug) or `new_tenant` (create one), read back into `tenant_key` / `tenant_ref` / `tenant_slug`. Born claimed, owned, and holding a confidential `terraform` client whose `terraform_client_id` + sensitive `terraform_client_secret` (returned once) configure a provider on the new org. Needs estate-owner credentials (the house's client under the `latchkey` org), not a product's | Forgets it from state, with a warning — Terraform never deletes an org (a platform staff act) |
| `latchkey_client` | An OIDC client and its flags (redirect URIs, phone, captcha, attestation, OTP ceiling), its `access_token_ttl` and `session_ttl` (seconds; 0 = the platform default — ADR 001), its `review_login` (the reviewer email/phone and test-identity domain that sign in with a fixed code) and, for a confidential client, its RFC 8693 `exchange` allow-list (audiences, claim names, subject override, TTL ceiling) and its `product` (the product the client is — its client_credentials tokens then carry `product` and `client_id` and no org-level `ns` key; owner or staff only, so apply it as the owner) | Disables — client ids are never reused |
| `latchkey_branding` | Hosted-page dress: logo URL, colours, tagline, backdrop style | Restores the plain default card |
| `latchkey_mail_template` | Per-org email copy (plaintext + optional HTML part) for one kind: `login`, `login_code`, `invite`, `link_email` or `tenant_invite` (the tenant invitation email) | Restores the default copy |
| `latchkey_auth_domain` | A product-branded issuer host | Releases the claim |
| `latchkey_org_sandbox` | One of the org's named environment sandboxes (`{org}-{name}`; `name` defaults to `sandbox`, the one sandbox an org had before names); manage its contents with a provider alias on `slug` | **Deletes** the sandbox org and everything in it (a sandbox is disposable) |
| `latchkey_grant` | One identity's membership in the org | Revokes the membership |
| `latchkey_api_key` | A tenant API key — secret (`lk_live_`) or publishable (`lk_pk_live_`, `browser = true`; add `allowed_origins` for a web bundle, omit it for an unrestricted key a native app or server SDK embeds). Immutable: any change replaces the key, which is rotation; the plaintext lands in the sensitive `key` attribute | Revokes the key |
| `latchkey_tenant` | A tenant — display name, enterprise `parent` pointer, `sso_required`. Creation is claim-style and convergent | **Archives — one-way, and the slug is never claimable again** |
| `latchkey_role` | A role definition in the org registry: display name, `base_level` (admin/member/viewer conferred at mint), `capabilities`, `sole_holder` (at most one live grant per tenant holds it; it moves by tenant transfer — default false) | Retires — confers nothing, refuses new grants; redefining un-retires |
| `latchkey_self_serve_tenants` | Org singleton (ADR 045): whether any signed-in person may claim a tenant (`enabled`), the founder's grant on it (`founder_level` admin/member/viewer — required while enabled — and registry `founder_roles`), and `max_per_identity_per_day` (1–1000, default 10) | Switches self-serve tenants off (`enabled = false`) |
| `latchkey_cors_origins` | Org singleton (ADR 044): `origins`, the exact lower-case `https://` origins (max 20) a product's own UI calls the org API from with a bearer | Clears the list |
| `latchkey_team` | A team under a tenant and its bindings (what membership confers). Hand-managed only — SCIM-synced teams belong to the IdP | Soft-deletes — the slug stays retired forever |
| `latchkey_team_member` | One identity's place on a hand-managed team (by email; the identity is ensured) | Removes the member |
| `latchkey_tenant_grant` | One identity's grant on a `{org}/{tenant}` namespace: level + registry roles. Org-level roles deliberately stay behind the owner-gated invite flow | Revokes the grant |
| `latchkey_webhook` | Signed webhook endpoint: `url` (keyed — a change replaces), sensitive `secret`, optional `events` filter (`invitation.*`, `membership.set`, …). Runtime deliveries stay in the console | Disables the endpoint |

Data source: `latchkey_org` — the org's identity and configured-ness
(secrets never appear in any API response).

## The estate: creating orgs as code

A second provider, configured with the **estate's** own credentials — a
confidential client under the `latchkey` org that an estate owner has
added over `POST /platform/estate/owners` — creates product orgs. Each
arrives with its default `terraform` client, so the org's own provider
can be configured from the same apply and nothing is ever clicked in
the console:

```hcl
provider "latchkey" {
  alias  = "estate"
  issuer = "https://auth.anythink.io"
  org    = "latchkey"
  # LATCHKEY_CLIENT_ID / LATCHKEY_CLIENT_SECRET: the estate's client
}

resource "latchkey_org" "wardroom" {
  provider     = latchkey.estate
  slug         = "wardroom"
  display_name = "Wardroom"
  owner_email  = "captain@wardroom.example"
}

provider "latchkey" {
  alias         = "wardroom"
  issuer        = "https://auth.anythink.io"
  org           = latchkey_org.wardroom.slug
  client_id     = latchkey_org.wardroom.terraform_client_id
  client_secret = latchkey_org.wardroom.terraform_client_secret
}
```

`slug`, `display_name` and `owner_email` cannot change once created:
Latchkey has no org rename or delete, and a plan that changes them is
refused rather than pretending to replace an org that cannot be
destroyed. Import an existing org by slug; the secret is shown once at
creation and stays null after import.

### Orgs follow anythink tenants (ADR 012)

Every production org is **bound** to one tenant of the house
(anythink) org — the customer it serves; the tenant's admins are the
org's owners. Name the tenant at creation:

```hcl
resource "latchkey_org" "wardroom" {
  provider     = latchkey.estate
  slug         = "wardroom"
  display_name = "Wardroom"
  owner_email  = "captain@wardroom.example"
  tenant       = "plygmjohrbtnkxnlsehy" # key, ref or slug; the owner administers it
  # or: new_tenant = { display_name = "Wardroom" } — created first, the owner its admin
}
```

`tenant` and `new_tenant` are exclusive. Once Latchkey enforces bound
orgs, a create naming neither is refused with a diagnostic saying so.
`tenant` keeps the spelling you wrote: a ref or slug that resolves to
the bound tenant plans nothing (`tenant_key` holds the key). Setting
`tenant` on an org created unbound binds it in place (the provider's
credentials must be the owner's or platform staff's — the estate's
`*`-tagged client is staff); changing it on a bound org is refused at
plan time, because a rebind is a platform staff act, never a
replacement. `new_tenant` is read only at creation. Import reads the
binding into `tenant_key`.

## What stays in the console

Hosted image uploads (logo/background files), provider credentials
(SendGrid, Twilio, Turnstile — write-only secrets), and everything
operational (sessions, logins, the fraud dashboards, webhook deliveries
and redelivery). Tenant invitations are runtime data too — they are
created by products or the console, expire, and grant nothing until the
invitee accepts — so there is deliberately no `latchkey_invitation`
resource; manage the endpoint that hears about them (`latchkey_webhook`)
and the email they send (`latchkey_mail_template` kind `tenant_invite`).

## Development

```sh
go test ./...          # acceptance tests run against a faithful in-memory
                       # stub of the org API, driving the real terraform CLI
LATCHKEY_ISSUER=...    # point the same tests at a live issuer instead
```

## License

[MPL-2.0](LICENSE)
