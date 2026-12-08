# ARTEX Codex ACP vertical slice

## Milestone ledger

| Milestone | Evidence | Status |
|---|---|---|
| Isolated implementation | Branch-local copy; live `/home/ryanc/research/artex` unchanged | complete |
| Established adapter reuse | Baldaworks `codex-acp` v1.9.3, launched as a subprocess; ARTEX uses `coder/acp-go-sdk` v0.20.0 for the client boundary | complete |
| Subscription-backed ACP turn | `ARTEX_RUN_CODEX_ACP=1 go test ./agent/codexacp -run TestSubscriptionBackedCodexACP -v`; Codex CLI 0.174.0, ChatGPT auth, read-only sandbox | complete |
| ARTEX result persistence path | `Engine.ExecuteCodexACP` calls the existing `emitActivity`/`ExplorationStore.AppendActivity` funnel; DB-backed integration test added | implementation complete; DB run pending deployment DSN |
| Session continuation | Fresh adapter process resumed the prior session via ACP `session/resume`; prior context was recalled | complete |
| Cancellation | Context cancellation terminated the adapter-backed execution within the bounded test timeout | complete |
| Stale-session recovery | Rejected persisted session falls back to a fresh ACP session before prompt dispatch | complete |
| Provenance metadata | Result activity records backend, ARTEX task ID, ACP session ID, and ACP stop reason | complete |
| ARTEX sequential dispatch | Two persisted task executions share one ACP session and the second recalls prior context | test added; deployment run pending |
| Controlled synthetic tools | Terminal capability is advertised only with an explicit command allowlist; `printf` execution passed and `sh` was rejected | complete |
| Evidence activity translation | ACP tool-call and tool-update notifications are persisted as ARTEX `tool_use`/`tool_result` activities with task/session provenance | complete |
| ARTEX evidence persistence | PostgreSQL-backed test verifies `tool_use`, `tool_result`, and terminal `result` rows for one synthetic task | test added; deployment run pending |
| Opt-in worker routing | `ARTEX_CODEX_ACP_WORKER=1` routes claimed worker intents through ACP; planner and Norma path remain default | implementation complete; end-to-end test added |
| Opt-in planner routing | `ARTEX_CODEX_ACP_PLANNER=1` runs the planner loop through ACP + task-scoped MCP; existing Norma planner remains default | implementation complete; loop gate passes |
| ARTEX restart reconciliation | Test closes/recreates the manager, reloads the task, resumes the persisted ACP session, and verifies context | test added; deployment run pending |
| Generic conversation tool bridge | `artex-chat-tools` reuses the existing Norma default/visible-skill/MCP/host-tool assembly; live ACP `Read` and `Skill` gates pass with conversation evidence | complete |
| Norma compatibility | Existing `agent` and `db` tests pass; the legacy provider path remains unchanged when ACP routing is disabled | complete |

## Operation

This slice is opt-in and does not replace the existing Norma path. A caller with an existing ARTEX `Task` invokes `Engine.ExecuteCodexACP`, supplying a local working directory and prompt. The default command is:

```text
codex-acp --sandbox=read-only
```

`ARTEX_CODEX_ACP_COMMAND` can override the command for a controlled local installation. Keep the read-only sandbox for synthetic verification.

Controlled terminal access is disabled by default. For a local synthetic probe only, set `ARTEX_CODEX_ACP_ALLOW_COMMANDS=printf` (comma-separated command names are supported). Commands run with a minimal `PATH`, the task working directory, no inherited environment, and a working-directory boundary. Shell interpreters and network tools must not be allowlisted.

Worker routing is also disabled by default. Set `ARTEX_CODEX_ACP_WORKER=1` only for a controlled local task. The planner continues to use its existing configured provider, and the Norma worker path is unchanged when the variable is absent.

Planner routing is disabled by default. Set both `ARTEX_CODEX_ACP_PLANNER=1` and
`ARTEX_CODEX_ACP_MCP=1` for a controlled local task. The ACP planner uses the
existing task-scoped `PlannerTools()` over MCP, persists intents and goal
decisions through the existing stores, and seeds the task goal node when the
providerless route has not run Norma goal decomposition. When MCP is enabled and
the default adapter command is used, ARTEX passes
`--mcp-approval-policy=allow` because a headless test cannot answer an interactive
approval prompt; ARTEX remains the authorization boundary for the exposed tools.
The existing Norma planner is unchanged when the variable is absent.

To route every task-runtime inference consumer through the ACP provider seam,
set `ARTEX_CODEX_ACP_ALL=1`. This covers goal decomposition, planner/worker
runtime providers, main-agent task chat, compaction calls, and the intercept
fallback judge. The ACP worker and planner loop switches are implied by this
mode; the normal provider path remains available by unsetting the variable.
Side-question exchanges and process-global conversations are also routed through
ACP in this mode; side-question sessions use a separate persisted ACP session per
parent context, and global conversations use one per conversation. Explicit LLM
configuration validation/test endpoints remain legacy diagnostics by design.

Generic process-global conversation chat now exposes the same ARTEX/Norma tool
assembly through a maintained ACP MCP session. The helper reuses the existing
default tools, per-agent tool visibility, visible skills, configured MCP servers,
host tools, and Guard/interceptor hooks; it does not create a second plugin or
skill implementation. The MCP child receives the conversation ID, agent key,
session ID, session working directory, skill directory, and existing PostgreSQL
DSN. Tool-call and tool-result updates are written to the conversation activity
stream with ACP session and backend provenance. Norma `Skill` results include
their instruction payload as well as the acknowledgement so the ACP model sees
the same follow-on instructions as the legacy path. Norma-deferred tools retain
their `SearchExtraTools`/`ExecuteExtraTool` discovery and unlock contract at the
MCP boundary instead of being exposed as an unrestricted second tool list.

The PostgreSQL-backed worker-routing test creates one synthetic intent, claims it through the normal frontier, and verifies `done` plus a persisted ACP result:

```bash
ARTEX_RUN_CODEX_ACP=1 go test ./server -run TestCodexACPOptInWorkerIntentEndToEnd -v
```

Manager restart reconciliation:

```bash
ARTEX_RUN_CODEX_ACP=1 go test ./server -run TestCodexACPRestartReconcilesPersistedSession -v
```

Planner loop, restart, and cancellation gates:

```bash
ARTEX_RUN_CODEX_ACP=1 ARTEX_CODEX_ACP_PLANNER=1 ARTEX_CODEX_ACP_WORKER=1 \
  go test ./server -run 'TestCodexACPPlanner(LoopDispatchesACPWorker|RestartResumesPersistedSession|CancellationPreservesTask)$' -v
```

All-consumer goal-decomposition gate:

```bash
ARTEX_RUN_CODEX_ACP=1 ARTEX_CODEX_ACP_ALL=1 \
  go test ./server -run TestCodexACPAllRoutesGoalDecompositionThroughSubscription -v
```

All-consumer global conversation gate:

```bash
ARTEX_RUN_CODEX_ACP=1 ARTEX_CODEX_ACP_ALL=1 \
  go test ./server -run TestCodexACPAllRoutesGlobalConversationThroughSubscription -v
```

Generic conversation tool and skill parity gates:

```bash
ARTEX_RUN_CODEX_ACP=1 ARTEX_CODEX_ACP_ALL=1 \
  go test ./server -run 'TestCodexACPAllRoutesGlobalConversation(Tools|Skill)ThroughSubscription$' -v
```

The adapter owns ACP framing, Codex App Server translation, authentication, and session lifecycle. ARTEX records the returned session ID in the result activity metadata and uses ACP `session/resume` on the next dispatch. ARTEX receives the structured ACP response and persists one terminal `worker=codex-acp`, `kind=result` activity through the existing activity funnel. No API key or separately billed provider is used by this path.

## Verification

The adapter-only test is intentionally safe and requires no database. The ARTEX persistence test is gated by both `ARTEX_RUN_CODEX_ACP=1` and `ARTEX_PG_DSN`; it creates and deletes a synthetic local task and never targets an external security asset:

```bash
ARTEX_RUN_CODEX_ACP=1 go test ./agent/codexacp -run TestSubscriptionBackedCodexACP -v
ARTEX_RUN_CODEX_ACP=1 ARTEX_PG_DSN='postgres://...' go test ./server -run TestCodexACPSyntheticTaskPersistsResult -v
```

The first command includes a fresh-process session-resume test.

The ARTEX-level sequential/session test is:

```bash
ARTEX_RUN_CODEX_ACP=1 go test ./server -run TestCodexACPSequentialDispatchResumesPersistedSession -v
```

The current deployment keeps its database DSN inside the service/container environment, so the second command must be run from that deployment context or with its existing DSN supplied by the operator. The test skips rather than guessing credentials.

## Rollback

Because the change is isolated and opt-in, operational rollback is to unset
`ARTEX_CODEX_ACP_ALL` (and the narrower ACP routing flags). The existing Norma
execution path then resumes without a configuration migration. Code rollback is
the isolated branch commit revert; the live `/home/ryanc/research/artex`
deployment is not modified by this work.

## ACP MCP bridges and remaining gaps

The maintained ACP adapter can launch stdio MCP servers. ARTEX now supplies the
narrow `cmd/artex-acp-mcp` executable, which exposes the existing
`agent.ToolSet.PlannerTools()` handlers for one task-scoped exploration. It does
not introduce a plugin registry or duplicate ARTEX tool behavior: schemas and
calls are delegated directly to the existing ToolSet, and writes continue through
the existing database stores.

Enable it for an ACP execution with `ARTEX_CODEX_ACP_MCP=1` and point
`ARTEX_CODEX_ACP_MCP_COMMAND` at the built executable (or leave it unset when
`artex-acp-mcp` is on `PATH`). The MCP child receives only the task/exploration
identity, working directory, and configured `ARTEX_PG_DSN`.

The planner route is now available behind the explicit opt-in flag, but it is not
the deployment default. Norma v0.4.3's `agentcore` planner loop remains the
default and preserves its existing lifecycle and provider contracts. With
`ARTEX_CODEX_ACP_ALL=1`, goal decomposition, planner/worker task runtimes,
main-agent task chat, compaction calls, side questions, and process-global
conversation chat all resolve through the subscription-backed ACP provider.
Global conversations use one persisted ACP session per conversation, retain the
existing conversation transcript/activity persistence path, and now bridge the
generic Norma tool/skill surface through `artex-chat-tools`. The bridge has live
coverage for a default `Read` tool and a visible `Skill`; configured visible MCP
servers, host tools, and custom tools use the same assembly path but should be
validated in deployment-specific regression runs before enabling destructive
operations. Unset the flag to restore every existing Norma provider route.

Session IDs now persist in activity metadata, cancellation/restart behavior is covered at the adapter boundary, and the DB-backed ARTEX manager-restart test has passed.
