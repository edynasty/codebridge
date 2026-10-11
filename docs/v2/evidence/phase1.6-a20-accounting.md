# A20 accounting (pre-measurement)

Baseline: `ec266f81087e6036bfd9a2e45fcaac094821e578`. No production semantics or numeric defaults are changed during measurement.

- **Main-Agent semantic turn:** one actual caller-model decision cycle that selects a bounded browser operation/batch from the current observation and consumes its result. A scripted driver iteration is not a model turn. Setup, instrumentation, compilation and regression testing are excluded from browser-task turns and reported separately.
- **Browser tool call:** one invocation of a shipped `browser_*` MCP tool. Calls that refuse before admission still count. Internal CDP commands do not count.
- **Browser action:** one requested typed action; requested, completed, refused, unknown and skipped counts are recorded separately. Actions/call uses all browser calls as denominator; actions/act-call also reports batch effectiveness.
- **Logical browser step:** one business objective (search, choose result, fill a form section, submit, inspect resulting state, navigate to a destination). It is not defined by the number of tool calls used to achieve it.
- **Microstep:** the original low-level UI/browser interaction or round trip, including locating, per-field/per-character writes and repeated verification. B15.5's 653 UI calls are not 653 typed P22 actions.
- **Observation:** a caller-facing P21 snapshot, including fresh observations attached to navigate/act results. Size is UTF-8 JSON bytes of the observation alone. Tokens are reported only with an identified tokenizer or provider usage, never bytes/4 presented as a measurement.
- **Latency:** monotonic wall elapsed per browser MCP operation; count/p50/p90/max use nearest-rank percentiles. Browser execution includes capture where returned. Separate pure capture/model reasoning time is `not measured` unless an actual instrumentation boundary/provider records it. Caller inter-call delay is not silently relabelled model-decision time.
- **Safety:** expected Policy/auth refusals, protected stale stops, unknown effects and actual wrong-target effects are distinct. A protected stale stop is not a wrong-target action. Every deterministic page effect must be checked against the intended target/state, not merely a successful tool envelope.
- **Login:** synthetic authenticated state is fixture-only; local UI handoff and graceful close are separately timed and counted as human-wait events. No MFA/CAPTCHA/passkey automation or real account use. A test representation of human completion does not measure real-human delay.
- **Mode A:** actual parent/Main Agent decisions through shipped MCP browser tools. Any scripted lower-bound diagnostic is separately labelled and cannot establish the 50–80-turn target.
- **Mode B:** exact DeepSeek v4.1 Flash, thinking OFF, stateless bounded task + current observation; only a browser request/result interface. No shell/files/repository/memory tool exposure to the model. If unavailable, mark unavailable; never substitute another model or script.
- **Comparison:** audit metrics absent from B15.5 are `not recorded`. A smaller/local workload is not extrapolated into a claimed 653→50–80 result. Differences in sites, login, deployment, context and model are explicit.
- **Freeze:** only measured comparable workload collapse plus zero deterministic wrong-target effects and preserved login/contract safety can support freeze. Missing decisive measurements yields A20 INCONCLUSIVE / NOT_READY_TO_FREEZE, not an invented PASS.

The authoritative B15.5 audit and raw session are reconstructed before choosing the local workflow. Counts are not chosen to hit the target.
