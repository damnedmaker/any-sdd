# Step 4: tasks, approval, retro

Builds on: [step 3](3-decision-tree.md)

New here: tasks, the approval gate and the retro.

Moving a spec to `review` publishes its cards as the plan document. For larger work, write the implementation plan (the `impl_plan` document) too. Cut the work into **tasks** first, so that one approval covers all of it: a build task added, or a plan changed, after approval sends the spec back to `review`. **Approval** is refused while a decision is open; after step 3 none is. End with a **retro**, a document about what was learned. Locally you hold every role, so you may approve:

```sh ci
export ANY_SDD_DATABASE__URL="file:$PWD/path.db"
any-sdd task create notes-page --title "Build the page"
any-sdd task create notes-page --title "Write the template" --part-of T-1
any-sdd task create notes-page --title "Legal sign-off" --kind blocker
any-sdd edge add T-1 depends_on T-3
any-sdd spec update notes-page --status review
any-sdd approve notes-page --verdict approve --note "scope is clear"
any-sdd task update T-2 --status in_progress
any-sdd graph notes-page
any-sdd task update T-2 --status review
any-sdd task update T-2 --status done
any-sdd task update T-3 --status in_progress
any-sdd task update T-3 --status review
any-sdd task update T-3 --status done
any-sdd task update T-1 --status in_progress
any-sdd task update T-1 --status review
any-sdd task update T-1 --status done
echo "The changelog was enough." | any-sdd doc put notes-page retro --file -
any-sdd spec update notes-page --status done
any-sdd history --spec notes-page --limit 5
```

Tasks are numbered `T-1`, `T-2`, `T-3`. `--part-of T-1` makes `T-2` part of the deliverable `T-1`, `--kind blocker` marks something outside the work that must resolve first, and `edge add T-1 depends_on T-3` makes `T-1` wait for it. No task starts before the spec is approved, except a blocker or a task created with `--label research`; the label cannot be added later. The first task to start moves the spec to `in_progress`. `graph` marks `T-1` as `(blocked)` while `T-3` is open. Statuses move one step at a time; the allowed moves are in [the way of working](../learn/way-of-working.md#tasks-and-the-graph). Add `-o json` for machine-readable output.

While `T-3` is still open, the graph reads:

![Terminal: the task graph with T-1 blocked](../images/graph.svg)

```text
$ any-sdd graph notes-page
S-1 [in_progress] 0/2 Release notes page
T-1 [todo] (blocked) 0/1 Build the page
T-2 [in_progress] 0/1 Write the template
T-3 [todo] 0/1 Legal sign-off
```

The [web UI](../running/web-ui.md) draws the same kind of graph. This picture is from another demo, a checkout flow:

![Graph page: the tasks of the checkout flow joined by part-of and dependency lines, one of them a blocker](../images/web-graph.png)

Also useful: `spec create --label docs` labels a spec, `card tree notes-page plan --file plan.json` adds nested cards in one call, `outline publish notes-page plan` publishes without a status change, `spec get notes-page` shows one spec, and `graph notes-page --mermaid` prints the graph as Mermaid. See the [CLI reference](../reference/cli/any-sdd.md).

Next: [step 5, an agent does it over MCP](mcp-stdio.md).
