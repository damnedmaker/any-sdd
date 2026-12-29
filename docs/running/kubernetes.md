# Kubernetes via the chart

[`charts/any-sdd`](../../charts/any-sdd) deploys one `any-sdd serve`: Deployment, Service, ConfigMap with the YAML config, optional Ingress and SQLite volume. The chart never holds secret values: it references Secrets you create (`secretEnv` in its values).

The chart defaults to `insecure: false` and the server refuses a non-loopback listen without OIDC, so set `config.auth.oidc.issuer`, `config.auth.oidc.audience` (the audience your issuer puts in access tokens) and `config.server.public_url` (the URL clients reach the service at); with the bare defaults the chart renders but the pod exits at start. `insecure: true` is for a private trial only.

Create the database Secret, then install from the OCI registry (chart version and image tag both equal the release):

```sh
kubectl create secret generic any-sdd-db --from-literal=url='postgres://anysdd:CHANGE_ME@db.example.com:5432/anysdd?sslmode=require'
helm install any-sdd oci://ghcr.io/damnedmaker/charts/any-sdd --version 0.43.1 \
  --set database.driver=postgres --set secretEnv.databaseUrl.secretName=any-sdd-db \
  --set config.auth.oidc.issuer=https://id.example.com/realms/main \
  --set config.auth.oidc.audience=any-sdd \
  --set config.server.public_url=https://any-sdd.example.com
```

The chart leaves the [web UI](web-ui.md) off (`config.server.roles` is `[api, mcp]`). To turn it on, add the `ui` role, the id of a public client of your issuer (redirect URI `<public_url>/auth/callback`) and a session key of at least 32 characters, generated straight into a Secret:

```sh
openssl rand -hex 32 | tr -d '\n' | kubectl create secret generic any-sdd-ui --from-file=session-key=/dev/stdin
helm upgrade any-sdd oci://ghcr.io/damnedmaker/charts/any-sdd --version 0.43.1 --reuse-values \
  --set 'config.server.roles={api,mcp,ui}' \
  --set config.auth.oidc.client_id=any-sdd-ui \
  --set secretEnv.uiSessionKey.secretName=any-sdd-ui
```

For [labels on linked issues](../guides/operations.md#labels-on-linked-issues) add the `worker` role, set `config.issues.tenants` and `config.issues.repositories`, and name existing Secrets holding the tokens; the chart mounts them and sets `issues.*.token_file`:

```yaml
config:
  server:
    roles: [api, mcp, worker]
  issues:
    tenants: [default]
    repositories: [github.com/damnedmaker/any-sdd]
issues:
  github:
    token:
      secretName: any-sdd-github # key "token"; gitlab.token the same way
```

From a checkout use `charts/any-sdd` and `--set image.tag=0.32.0`. A quick look without an ingress: `kubectl port-forward svc/any-sdd 8080:8080`, then `curl -s http://127.0.0.1:8080/readyz`. `mise run check:chart` lints and renders the chart in CI. Every value is documented in [`values.yaml`](../../charts/any-sdd/values.yaml).
