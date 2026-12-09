---
name: codebridge-browser
description: Navigate, observe, and interact with websites through a managed CodeBridge browser session on the connected Mac. Use for an explicit browser workflow; UI-dependent steps may vary by ChatGPT surface.
---

# Browser automation through CodeBridge

- Bind work to a known owned `session_id`. Call `browser_start` with that ID and retain the returned `browser_session_id`, profile, and actual state. Do not invent IDs.
- Call `browser_navigate` with `browser_session_id`, `session_id`, and the user-intended `url`; retain the returned current `page_id`. Then call `browser_observe` with those session IDs and that page ID to obtain targets and `observation_id`.
- Call `browser_act` only with the current `browser_session_id`, `session_id`, `page_id`, `observation_id`, and an authorized `actions` batch. Navigation, document/frame changes, and admitted actions invalidate observations; observe again before another action.
- For login requiring user attention, call `browser_auth_required` with `reason: "caller_declared"`; do not bypass authentication. `browser_credentials` exposes metadata only and requires the owned `session_id`; never request or reveal raw secrets.
- For authorized cleanup call `browser_stop` with `browser_session_id` and `session_id`, then report the returned terminal state.
- Keep credentials, cross-site navigation, submissions, and irreversible external actions within approved scope. Distinguish observation from action and report any auth or permission refusal. Browser authority is independent of Shell, Files and Desktop grants: a Shell grant never authorizes navigation, and a browser approval never authorizes `bash`.
