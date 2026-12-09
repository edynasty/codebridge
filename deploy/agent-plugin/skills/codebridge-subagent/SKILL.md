---
name: codebridge-subagent
description: Use CodeBridge V2 discovered agent_start/status/result/cancel and runs_list for durable Project-bound work with explicit provider/autonomy Policy. Never treat Native Files authority as an agent grant or assume browser_executor readiness.
---

# Durable local agent Runs

Use only discovered V2 schemas. A Files Only daemon has no agent tools. There
are no V1 `agents_list`, synchronous `agent`, `agent_runs` or `permission_grant`
tools. Tool availability does not prove a provider executable or model is ready.

## Admission

- `agent_start` needs an existing locally registered `project_id`, an open
  `session_id` owned by this caller and bound to that Project, explicit provider,
  supported autonomy, task, timeout_seconds and idempotency_key per its schema.
- Project/Session setup belongs to the signed local App's `runtime.command`,
  not a remote model tool. Do not synthesize IDs or create a Project by writing
  the daemon database/configuration.
- Select the provider/model only from verified local configuration and the
  user's intent; there is no profile-list discovery tool. Report missing setup
  instead of inventing a provider binding.
- Exact provider/autonomy Policy approval is separate from Native Files, Browser
  and Desktop Access. Models cannot invoke UI-only approval decisions. For this
  Agent capability, on `approval_required`, let the local/host UI resolve it,
  then retry the same request only after actual approval. This rule does not
  apply to `computer_*`: Computer uses persistent Desktop Access and never a
  temporary approval.
- An active Trusted Unattended policy admits an Agent request without a new local
  click only when its Project, provider, model, autonomy, timeout and concurrency
  ceilings all match. Anything outside that ceiling still needs a human decision;
  never widen autonomy, timeout or model to fit the policy.
- An existing idempotency key identifies the same request. Do not launch a
  duplicate because MCP disconnected or the first result was delayed.

## Lifetime and continuation

Keep the returned `run_id`. A Run survives request disconnection; use
`agent_status` for an explicit status question or recovery, not repeated polling.
`runs_list {session_id, project_id, limit?}` recovers owned Run metadata.

Use `agent_result {run_id}` after terminal state; it returns bounded final output,
not raw provider records or hidden reasoning. `agent_cancel` is separately
policy-gated and acknowledges durable terminal cleanup, not merely a queued stop.
A continuation supplies `continues_run_id` on a NEW `agent_start`; it creates a
new Run on the existing native ProviderSession, not a resurrected old Run.

Omitted/zero timeout_seconds means no wall-clock deadline. Choose a positive
value only for a requested execution budget; do not guess task duration.
UI-only `events_wait` uses a Session-scoped token from hidden `_meta`; a model
must neither extract that token nor call the UI wait tool.

## Task and result boundaries

Pass a self-contained goal, permitted edits, exact Project context, constraints,
verification and expected output. Runs do not inherit this ChatGPT conversation.
Distinguish native autonomy from an OS sandbox; full-host provider operation can
access the user's files according to its own OS authority.

P20 `browser_executor` remains independently release-blocked. Do not enable it,
substitute a model, repair Keychain/JIT/TCC or widen a browser lease to make an
ordinary task succeed. Only invoke a role when its actual configured readiness
and bounded authority have separately been accepted.

A successful Run is evidence to inspect, not automatic truth. Verify significant
results using appropriate discovered primitives and respect each capability's
separate grant. Native files do not provide automatic checkpoints/rollback.
