# terraform-provider-latchkey

Manage a [Latchkey](https://latchkey.id) organization's configuration as
code: OIDC clients, membership grants, custom auth domains, hosted-page
branding and mail templates — everything the org API exposes.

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

resource "latchkey_client" "backend" {
  name   = "acme-backend"
  public = false
  secret = var.backend_client_secret # hashed client-side before it leaves Terraform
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
  rp_id  = "acme.com"      # optional: passkey scope — the apex, so passkeys
                           # enrolled on your own apps keep working here
}

resource "latchkey_grant" "ops" {
  email = "ops@acme.com"
  role  = "member"
}

# Continue with GitHub, as the org's own GitHub App (so sign-ins yield
# GitHub App user tokens), and the App itself for the GitHub proxy.
resource "latchkey_github_signin" "this" {
  mode          = "custom"
  client_id     = "Iv1.abc123"
  client_secret = var.github_client_secret # write-only
}

resource "latchkey_github_app" "this" {
  app_id      = "1901048"
  private_key = file("github-app.pem") # write-only; parsed when set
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

# The org's environment sandboxes — acme-sandbox (the default name) and
# acme-staging — and their contents through a second provider alias:
# production's service client is authorized there. Destroy deletes one.
resource "latchkey_org_sandbox" "env" {}

resource "latchkey_org_sandbox" "staging" {
  name = "staging"
}

provider "latchkey" {
  alias  = "sandbox"
  issuer = "https://auth.anythink.io"
  org    = latchkey_org_sandbox.env.slug
}

resource "latchkey_client" "app_sandbox" {
  provider      = latchkey.sandbox
  name          = "Acme (sandbox)"
  public        = true
  redirect_uris = ["acme://auth/callback"]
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
| `latchkey_client` | An OIDC client and its flags (redirect URIs, phone, captcha, attestation, OTP ceiling) | Disables — client ids are never reused |
| `latchkey_branding` | Hosted-page dress: logo URL, colours, tagline, backdrop style | Restores the plain default card |
| `latchkey_mail_template` | Per-org email copy (plaintext + optional HTML part) for one kind: `login`, `login_code`, `invite`, `link_email` or `tenant_invite` (the tenant invitation email) | Restores the default copy |
| `latchkey_auth_domain` | A product-branded issuer host | Releases the claim |
| `latchkey_org_sandbox` | One of the org's named environment sandboxes (`{org}-{name}`; `name` defaults to `sandbox`, the one sandbox an org had before names); manage its contents with a provider alias on `slug` | **Deletes** the sandbox org and everything in it (a sandbox is disposable) |
| `latchkey_grant` | One identity's membership in the org | Revokes the membership |
| `latchkey_role` | A role definition in the org registry: display name, `base_level` (admin/member/viewer conferred at mint), `capabilities`, `sole_holder` (at most one live grant per tenant holds it; it moves by tenant transfer — default false) | Retires — confers nothing, refuses new grants; redefining un-retires |
| `latchkey_self_serve_tenants` | Org singleton: whether any signed-in person may claim a tenant (`enabled`), the founder's grant (`founder_level` — required while enabled — and registry `founder_roles`), and `max_per_identity_per_day` (1–1000, default 10) | Switches self-serve tenants off |
| `latchkey_cors_origins` | Org singleton: `origins`, the exact lower-case `https://` origins (max 20) a product's own UI calls the org API from | Clears the list |
| `latchkey_webhook` | Signed webhook endpoint: `url` (keyed — a change replaces), sensitive `secret`, optional `events` filter (`invitation.*`, `membership.set`, …). Runtime deliveries stay in the console | Disables the endpoint |
| `latchkey_github_signin` | Continue with GitHub on the hosted sign-in pages: `mode` `platform` (borrow Latchkey's OAuth app) or `custom` (`client_id` + sensitive `client_secret`, write-only) | Removes the button |
| `latchkey_github_app` | The org's GitHub App for the GitHub proxy: `app_id` + sensitive `private_key` (write-only; parsed when set). Products then call GitHub through `/org/{slug}/github/as-app` and `as-installation` without holding the key | Proxy calls as the App refuse |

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

Hosted image uploads (logo/background files), the mail/SMS/captcha
provider credentials (SendGrid, Twilio, Turnstile), and everything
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
