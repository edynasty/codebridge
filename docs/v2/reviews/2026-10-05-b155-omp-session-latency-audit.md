# B15.5 — Real OMP session performance audit (2026-10-05)

## A20 forensic correction (2026-10-11)

The original analysis below is retained as historical evidence, **not a valid browser-call baseline**. Its duration classifier counted all `tool_execution_start` records, not just browser-driving `eval` calls; batched starts also overwrote pending timing state. Consequently 653 short calls and 29 long cells were incorrectly labelled browser/eval work. The 653 × 15 s cost and projected 2.4 h saving are withdrawn; 50–80 remains an unvalidated design target.

The complete source contains 700 model turns and 723 tool executions: bash 329, eval 219, read 68, todo 36, edit 21, grep 18, wait 13, write 12, task 6, web_search 1. The 219 browser-driving eval calls contain 3,057 internal status events, including 1,607 presses, 1,051 URL polls, 196 evaluations, 44 screenshots, 31 clicks, 30 text calls, 29 navigations and 22 observations. Internal events are not caller turns. Browser cell latency: count 219, p50 1.991 s, p90 15.256 s, max 1,201.655 s. Of those, 199 cells below 20 s total 552 s (mean 2.78 s), and nine at least 60 s total about 83 min. The 29 long all-tool records include bash/eval/wait, not solely human login.

The full session lasts about 913 min and includes substantial engineering, polling and unassigned gaps. Residual wall time cannot be attributed entirely to human absence. Wrong-target dispatches, stale stops, compact observation bytes and repeated-sign-in counts were not instrumented. See [A20 evidence](../evidence/phase1.6-a20-benchmark.md) for the bounded reconstruction and comparability limits.

## Original analysis (superseded counts)

## Source

`~/.omp/agent/sessions/-IdeaProjects-me-codebridge/2026-10-04T10-13-52-525Z_*.jsonl`
("Close CodeBridge V2 Phase 1 remote E2E") — the real, browser-heavy session:
692 model turns, 694 tool executions, wall 15.18 h, thinking level **max**,
model `glm-5.3` (this project's default), every number below measured from the
session record itself.

## Headline numbers

| Metric | Value |
|---|---|
| Model turns | 692 |
| Model time total | 172.8 min (19% of wall) |
| Mean / median / p90 / max model duration | 15.0 s / 11.8 s / 28.9 s / 73.0 s |
| **Mean TTFT** | **14.9 s** |
| Mean generation time (duration − TTFT) | **≈0.1 s (1%)** |
| Median context (input+cacheRead) | 257 K, growing 152 K → 352 K across the session |
| Median output | 139 tokens |
| Real browser/UI actions (<20 s eval cells) | 653 calls, **1002 s total, mean 1.53 s** |
| Poll/login-wait eval cells (≥60 s) | 29 cells, **219 min** (human absence) |
| `wait` tool (deliberate) | 13 calls, 128 min |
| Model turns between consecutive browser actions | median **1.0** |
| Assistant turns carrying a screenshot | 51 |
| Consecutive same-intent eval repeats | 206/219 |

## Latency classification (of 15.18 h wall)

| Class | Time | Share |
|---|---|---|
| HUMAN_WAIT (user absent: login sits, approval wait) | ≈495 min | ≈54% |
| MODEL_REASONING_WAIT | 173 min | 19% |
| BROWSER/UI mechanics (actual actions) | **17 min** | **1.9%** |
| bash (builds/tests were seconds; the minutes were 60 s polling cells) | ≤17 min (mostly poll) | ≤3% |
| TEST_BUILD | negligible — `go build`/`go test` calls ran 3–15 s | <1% |

## Dominant cause

**Model round-trip latency, and it is almost entirely TTFT (prompt
prefill over a 250–350 K context), not generation.** Mean turn = 15 s of which
~14.9 s is TTFT and ~0.1 s is actual token generation. Each of the ~650
browser micro-steps was bracketed by one model turn (median model turns
between consecutive browser actions: 1.0), so the loop cost is:

> 653 actions × ~15 s TTFT ≈ **2.7 h of pure prefill wait** for operations
> that themselves took **1.5 s each**.

The browser mechanics are ~2% of the wall clock. The platform-level per-model
aggregate (`~/.omp/agent/agent.db model_perf`) corroborates: `local/glm-5.3`
median TTFT ≈ 19.6 s across 231 samples.

Second effect: **context growth** — first-quarter median 152 K → last-quarter
352 K, so TTFT worsens as the session progresses; compaction happened only
once ("Rewrote trailing tool outputs before [OI] V2 remote compaction").

Third effect: **microstep fan-out** — 206 of 219 consecutive eval calls had
the *same intent* ("running javascript"), i.e. the model re-issuing
near-identical DOM poking (fill → press → screenshot → re-observe) because
each step needed one round trip to decide the next.

## Semantic vs deterministic split

- Semantic (needs the model): which element to click, interpreting a
  screenshot/DOM, deciding the flow, reacting to dialogs. ~1 per logical task
  step.
- Deterministic mechanics (no LLM needed): fill + press Enter, select option
  + verify text, click + wait-for-selector, scroll-until-visible, retries of
  the same selector, type-string-per-char loops. In this session these were
  **hundreds of round trips that a local script could have executed in one
  tool call**.

## Conclusions for CodeBridge browser execution design

1. **Do not optimize browser mechanics** — they are already fast (mean 1.5 s,
   includes screenshots).
2. **Do not lower reasoning globally** — the model needed max reasoning for
   the engineering decisions; the waste is the *number of round trips*, not
   the depth.
3. **Batch deterministic sequences into local compound primitives** executed
   inside one tool call (one model turn): e.g.
   `ui_fill_and_submit(selector, text)`, `ui_select_option_wait(select, value,
   expect_text)`, `ui_click_until_text(selector, text, timeout)`,
   `ui_scroll_to(selector)`, `type_string` (not per-char presses). Each
   primitive does its own wait/retry/verification locally and returns only the
   final observed state.
4. **Return compact state, not raw DOM**: aria-snapshot + the few fields the
   model asked for, so context grows per logical task, not per micro-step —
   TTFT scales with context.
5. **Prefer observation-light verification**: re-query only the selector in
   question rather than full-page screenshots after every action (51
   screenshot-carrying turns each paid full prefill again).
6. Micro-benchmark against this session: the ~650 micro-step round trips
   would collapse to roughly the number of semantic decisions (~50–80 turns),
   saving ≈2.4 h of TTFT in a session of this shape.
