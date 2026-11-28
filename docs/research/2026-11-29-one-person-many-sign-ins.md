# One person, many ways to sign in

Date: 29 November 2026. The question, from the owner: a person may sign in with a password, Google or a passkey, and
must still be one person to NicheGraph. How does MemoryOS, kl3inIT's project that also uses Keycloak, keep that, and
what does Keycloak do when the same email arrives through Google?

Clone in `.tmp/`: MemoryOS `db889a1` (2026-11-28).

## MemoryOS

From `docs/specs/identity.md`, ADR 0004 (`docs/decisions/0004-memoryos-owned-shared-identity-runtime.md`) and ADR 0005
(`docs/decisions/0005-keycloak-invited-user-provisioning.md`):

- Keycloak is "the browser credential store and enterprise identity broker" (`ARCHITECTURE.md`). Upstream providers
  are configured inside the Keycloak realm, so the application trusts one issuer only.
- "An `ExternalIdentity` is the exact, case-sensitive pair `(issuer, subject)`." It maps to an internal `ActorId`, a
  UUID: "One actor may own multiple external identities. One exact external identity may reference only one actor."
  PostgreSQL enforces this with the `(issuer, subject)` primary key and a foreign key to `actors.id`.
- Every other capability owns data "by `ActorId`, not provider, email, username or token".
- Email is a profile observation: it "never binds, admits or provisions an identity".
- Local-password accounts created by MemoryOS get the Keycloak required actions `VERIFY_EMAIL` and `UPDATE_PASSWORD`
  (ADR 0005).
- Sign-out ends the Keycloak session through the admin API (`DELETE /sessions/{sid}`); for a brokered session
  Keycloak also ends the upstream session when the provider supports back-channel logout.

## Keycloak: the same email through another provider

From the Keycloak [Server Administration Guide](https://www.keycloak.org/docs/latest/server_admin/index.html), the
first broker login flow:

- Linking a local account to an external provider automatically is called "a potential security hole", because the
  provider's data cannot always be trusted.
- "Create User If Unique" creates and links a new account when no account has the same email or username; otherwise
  it goes to "Handle Existing Account".
- "Confirm Link Existing Account" shows the matching account and asks the person to confirm the link or review the
  profile.
- "Verify Existing Account By Email" sends an email to confirm the link when SMTP is configured; "Verify Existing
  Account By Re-authentication" asks for the existing account's credentials otherwise.
