# OIDC and tenants

Set `auth.oidc.issuer` and the server verifies bearer tokens. Without it every caller is the local principal and `serve` binds loopback only unless `--insecure`. A complete file is [`examples/oidc`](../../examples/oidc/config.yaml); keys are in the [configuration reference](../reference/config.md).

## Token checks

- `auth.oidc.issuer`: https, or http on a loopback host. `audience` is required to serve, and so is `server.public_url`, which names the protected resource (RFC 9728 metadata at `/.well-known/oauth-protected-resource`). With the `ui` role (a default role) `auth.oidc.client_id` and `ui.session_key` (at least 32 characters) are required too. How long a web login lasts is decided by the identity provider (its SSO session and idle times): any-sdd has no session lifetime setting, keeps the refresh token in its database and renews on use; see [the web UI](../running/web-ui.md).
- A bearer token must be signed by the issuer, name `audience`, be within its `exp` and `nbf`, and carry the claim `typ` with the value `Bearer`, as a Keycloak access token does. A provider whose access tokens carry no such claim, such as Dex, needs `auth.oidc.token_type_check: none`: a token without `typ` is then accepted, any other value than `Bearer` is still refused. The other checks stay, but any-sdd then cannot tell an ID token without `typ` from an access token: such an ID token issued for `audience` is accepted too. Keep the default with a provider that sends the claim.
- With `none`, use a separate audience for API tokens where the provider allows it (otherwise the web UI's ID token is an API credential).
- Agents are recognised by the `azp` claim (`auth.agent_clients`). Dex sends none on a token with one audience, so such a caller counts as a person and the agent approval, decision and session rules do not apply to it: do not give an agent a login that is in an approvers group. Listing a tenant in `auth.web_only_approval` also keeps every bearer token from approving or rejecting its specs.
- Dex puts groups in a token only when the `groups` scope is requested, and without them a login gets no role from `access` or `tenancy.tenants`: set `auth.oidc.extra_scopes: [groups]`, on the server for the web UI and in the CLI's configuration for `any-sdd login`. With Dex add `offline_access` too (`[groups, offline_access]`), otherwise Dex issues no refresh token and people must sign in again when the token expires. Other clients, such as MCP clients, are told to request `openid profile` and must add `groups` themselves.
- Groups come from `auth.claims.groups` (a top-level claim, else a dotted path such as `realm_access.roles`). `groups_prefix` is stripped first, then `groups_map` renames (`eng-leads: sdd-approvers`).

## Tenants

Every row belongs to a tenant, the isolation boundary. Locally, without an issuer, the tenant is `default` (`--tenant` or `ANY_SDD_TENANT` selects another) and the local principal holds every role by default. Tenants come only from groups, never from a token claim. Each `tenancy.tenants[]` entry has a `name` (lowercase letters, digits, `-`, `_`) and the `groups` it admits. A caller in groups of several tenants must pick one with the `X-Any-Sdd-Tenant` header (the UI shows a choose-a-tenant page on the first page load and a picker in the sidebar afterwards); a name the groups do not grant, or no grant at all, is refused. Without a `tenants` list every caller is in `tenancy.default_tenant`.

## Roles

Per tenant, `access` lists groups:

| Role | Allows |
|---|---|
| `readers` | read specs, documents and tasks |
| `writers` | create and change specs, documents, tasks and edges |
| `approvers` | approve or reject a spec in review; an [agent](agents.md#which-agents-may-approve) also needs the group in `auth.agent_approval_group` |
| `admins` | every role |

A tenant without an `access` block uses the top-level `access`. `local.principal.groups: ["*"]` is for local mode only.

## Login

`any-sdd login` signs a CLI in against `remote.url` with `auth.oidc.issuer` and `client_id`: browser with PKCE by default, `--device` for SSH. The token is cached per `remote.url` (mode 0600) and refreshed on use, before each request, under a lock file; `logout` revokes it at the issuer and removes it. In CI set `ANY_SDD_REMOTE__TOKEN`, which wins over the cache.

```sh ci
mkdir -p .any-sdd
cat >.any-sdd/config.yaml <<'YAML'
auth:
  oidc:
    issuer: https://id.example.com/realms/main
    audience: any-sdd
tenancy:
  tenants:
    - name: platform
      groups: [platform-team]
      access:
        readers: [platform-team]
        writers: [platform-team]
        approvers: [platform-team]
YAML
any-sdd config validate
```
