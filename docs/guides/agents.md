# Agents

An agent reaches any-sdd as an MCP server, either as a child process (stdio) or over HTTP, and can sit next to any-rag in the same client config. The 36 tools and the any-sdd skill are described in the [MCP quickstart](../quickstart/mcp-stdio.md).

## stdio

The client starts `any-sdd mcp`; `--config` points at the config file (see [`examples/mcp-stdio`](../../examples/mcp-stdio)). With `remote.url` set the process proxies to that server.

```json
{"mcpServers": {
  "any-sdd": {"command": "any-sdd", "args": ["mcp", "--config", "/abs/path/.any-sdd/config.yaml"]},
  "any-rag": {"command": "any-rag", "args": ["mcp", "--config", "/abs/path/.any-rag/config.yaml"]}
}}
```

## HTTP

`any-sdd serve` mounts `/mcp` (role `mcp`); any-rag does the same. Behind OIDC send a bearer token, and `X-Any-Sdd-Tenant` when the token grants several tenants. The JSON shape of an HTTP server entry differs per client; the endpoints are:

| Server | Endpoint |
|---|---|
| any-sdd | `https://sdd.example.com/mcp` |
| any-rag | `https://rag.example.com/mcp` |

A client that cannot send `X-Any-Sdd-Tenant` (a claude.ai connector) uses `https://sdd.example.com/t/<tenant>/mcp`: it works as `/mcp` with that header (same grant check, 403 when the tenant is not granted or a header names another one), with its own metadata at `/.well-known/oauth-protected-resource/t/<tenant>/mcp`.

## Agents with an identity

`auth.agent_clients` lists the token clients (the `azp` claim) that act for an agent. Their requests carry two headers:

| Header | Value |
|---|---|
| `X-Any-Sdd-Agent` | the agent, as `<namespace>/<name>`; required |
| `X-Any-Sdd-Session` (another name: `auth.agent_session_header`) | the calling session; optional |

Both are ignored on any other token. Starting a task or calling `subscribe` binds the session to the spec, so that a wake receiver (`notify.url`) can reach it. Such an agent decides only on a spec it started a task of, unless it is [allowed to approve](#which-agents-may-approve); it never changes an answer already given. It replaces, withdraws or asks about (`ask`) only a decision it may answer, except that any agent may replace a question more information was asked about ([decisions](../learn/decision-trees.md)).

### Which agents may approve

By default no agent may approve or reject a spec; the refusal says so. To let some do it, put their logins in a group at your identity provider and name it, as it reads after `groups_prefix` and `groups_map` ([groups](oidc-and-tenants.md)):

```yaml
auth:
  agent_clients:
    agent-login: Agents
  agent_approval_group: autonomous-agents
```

To approve or reject a spec, the login still needs the approvers (or admins) role; to answer a decision the writers role is enough. Such an agent approves, rejects and answers decisions without having started a task of the spec; an answer already given still stands. The approval is recorded as `agent:<name>`. The group belongs to the login, so agents that share one login share the right. An agent whose token client is not in `auth.agent_clients` counts as a person and is not stopped: list every client agents use. The setting without that list is refused at start.

### Starting before approval

No task of a spec in draft or review starts, except `research` tasks. `auth.autonomous_agents` lists token clients whose agents may start any task there; it is empty by default, and each entry must be a key of `auth.agent_clients`, else the server does not start.

```yaml
auth:
  agent_clients:
    worker-login: Workers
  autonomous_agents: [worker-login]
```

It gives no right to approve and changes no other rule: an open decision on a task still blocks its start, and title and body still lock once work has started. As after any start, the agent has then started a task of the spec, so it may answer the spec's decisions.

### Approving only in the web page

`auth.web_only_approval` lists the tenants (projects) whose specs are approved or rejected only in the web page; it is off by default.

```yaml
auth:
  web_only_approval: [example-project]
```

Over the API, MCP and the CLI, approving or rejecting is then refused with a link to the approvals page, for people and agents, also for agents in `auth.agent_approval_group`. It needs the `ui` role and `server.public_url` for a full link. In local CLI mode the caller's own config decides. `serve` refuses a listed name that is neither declared nor the default tenant; with `tenancy.feed.url` it only logs a warning.

This does not prove that a person approved: an agent that holds a person's web login or drives their browser still can, and without `auth.oidc` the page needs no login at all. `any-sdd admin import-origin` and `admin import`, which need the database itself, are not affected.

## Waking the implementor

With `notify.wake_agents` naming an agent (`<namespace>/<name>`) for the spec's tenant, any-sdd subscribes that agent to a spec at level 2 when it moves to review (and again when it is approved, if the subscription is missing); a level 2 subscription wakes on an approval verdict (approve or reject; one made this way only on approve), and its `/wake` call, or its start path (below), spawns the run. A spec label `wake:<agent>` names another agent instead (the first such label wins) and `wake:none` means nobody; any other `wake:` label is refused as invalid; for a tenant without an entry nothing is subscribed. If the label changes during review, the old agent's review subscription is ended when the spec moves to review or is approved, so exactly the resolved agent is woken. A subscription made this way has origin `review`: until the spec is approved it wakes only on the approve verdict (not on answers, comments, questions or a reject); a real `subscribe` by the agent or an approver replaces it. While the spec is `approved` or `in_progress`, a level 2 subscription is woken by status changes of the spec and its tasks, comments, information requests and the `ready` event (the last open decision answered, or a waiting spec freed); a plain answer is listed in the next wake but does not wake. In the other statuses only the owner's input wakes it: an approval verdict, an information request, or a changed answer the agent already acted on (it was woken after the earlier answer, or it gave an answer itself before the change; otherwise the change is only listed). A person can change an answer also after the approval, which sends the spec [back to review](../learn/way-of-working.md); the approve verdict of the new approval wakes. The agent's own writes and links never wake it. The message names the spec with its link, the reason (`approved`, `follow-ups answered`, `unblocked`, `waiting date`, `answer changed`, `information requested`, `updates`), the decisions answered since the last wake that was delivered (the first wake lists every answer), oldest answer first, with their answers and the open tasks.

### Answers of the wake receiver

What any-sdd does with the answer to `POST <notify.url>/wake`:

| Answer | any-sdd does |
|---|---|
| 2xx with a JSON body | the batch is done; the session is kept, replaced by `session_id` when the body names one, and cleared on `disposition` `spawned` without a `session_id` |
| 410 | the session has ended: a new one is started when the agent has a start path, else the subscription ends; a session that subscribed meanwhile gets the batch instead |
| 400, 422 | the subscription is `failed` and shows the error; `subscribe` restarts it |
| anything else (401, 404, 429, 503, no answer) | the same batch is sent again, after `Retry-After` or a growing wait of at most 15 minutes |

### Starting a new session

`notify.start` maps an agent to a path under `notify.url`; an agent not listed is never started, and it needs `auth.agent_clients`. When a subscription of a listed agent has no session (it is then not sent to `/wake`), or `/wake` answers 410, the same body with the same `idempotency_key` is posted to that path. A 2xx answer names the new session in `session`, which the subscription takes; any other 2xx answer (no name, empty, not JSON) makes the subscription `failed`, so that no further sessions are started. A start that got no answer is retried, so the receiver must deduplicate on `idempotency_key`. 400 and 422 also fail it, 410 ends the subscription, anything else is retried as in the table above. An archived spec starts nothing. Approving a spec also restarts a subscription of a listed wake agent that had ended, unsubscribed ones included, and raises an active one at level 1 or 3 to level 2. On a `wake:none` spec a message holding the approval starts nothing. Subscribing without a session keeps the session of an active subscription.

A level 2 subscription gets a session only when there is something to work on. While the spec has open tasks and none is workable (each waits for a `depends_on` target, an open decision or an open to-do that names it, or has unfinished subtasks; or the spec itself depends on a spec that is not done or archived), nothing is started and nothing is written: the events wait, and once a task is free one start holds them (200 at most; the rest follow as the next wake). A question asked about a decision, a problem reported on a to-do or a reject verdict lifts the hold until a later approval, and a done, archived or `wake:none` spec is never held. They start a session only for a subscription not made at review time (origin `review`): while the spec is draft or in review that one wakes on the approve verdict alone. While the spec is draft or in review, events that do not wake are also kept for a subscription without a session, and the start on approval holds them; a full batch of 200 such events is passed over. When a spec it depends on becomes done or archived, a task its tasks depend on in another spec becomes done or dropped, or a dependency of it is removed, and that leaves a task of a waiting `approved` or `in_progress` spec workable, a `ready` event naming it (`unblocked_by`) is recorded on the waiting spec: it wakes the subscription even when the same agent made the change, and starts a session if none runs. Ticking or withdrawing a to-do records a `ready` event (`unblocked_by` `to-do <id>`) when the `approved` or `in_progress` spec is left with no open to-do and no open question, also without open tasks; answering the last question records none while a to-do is open. A problem reported on a to-do wakes with its text. On the [date of a waiting note](../reference/api.md#waiting-note) (from 00:00 UTC) the `worker` role, when `notify.url` is set, records a `ready` event (`waiting_date`) on the `approved` or `in_progress` spec, once for each date; a spec in another status gets it when it is approved. A running session gets messages as before; if `/wake` answers 410 while the spec is held, the session is cleared and the events wait in the same way.

Only a level 2 subscription on an approved or in_progress spec is told to work it; every other message asks to read and judge.

### Delivery metric

`GET /metrics` on the views listener (`views.listen`, no token, role `api`) serves `any_sdd_deliveries_total{tenant,spec,agent,kind}` in the Prometheus text format, the deliveries this process made since it started; `kind` is `ping` or `start`. The same answer holds the [push metrics](rag.md#watching-the-push) when `rag.url` is set.

## Skill

`any-sdd skills install` writes `.claude/skills/any-sdd/SKILL.md` (`--dir` picks another skills directory, `skills show` prints it). It always overwrites that one file. Over MCP the same text is the resource `any-sdd://skill`; the server instructions are only a short version of it.

```sh ci
any-sdd skills install --dir skills
test -s skills/any-sdd/SKILL.md
```
