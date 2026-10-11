# A20 matched pass — prior worker invalid-JSON investigation

The final earlier bounded worker failed at decision 15 (create_tunnel). Its response usage records 103 completion tokens against max_tokens 1200, zero reasoning tokens and 16,582 prompt tokens. Max-token truncation is **not evidenced**. The adapter calls json.loads(message.content); its ValueError/TypeError handler retained only invalid_json, discarded raw content and parse-error details, and did not retain finish_reason. The original OMP record does not restore the provider payload.

Consequently the precise failure cannot be classified as markdown wrapping, malformed JSON, null content, truncation, or schema ambiguity. It is a provider-output/adapter parsing boundary failure; the evidence is insufficient to choose a narrower cause. The JSON instruction was prompt-only, not an enforced provider response format. No unsupported JSON-mode configuration, parser repair, production model role or retry policy is introduced.

The 188491e secure-fill correction is independent and legitimate: generic ref became optional in the flat generated input schema because secure_fill cites username_ref/password_ref instead. Broker whole-batch preflight still requires generic refs for click/fill/select/press/dialog; secure-fill shape, exact-origin, target identity and secret.read checks are unchanged. TestSecureFillMCPActionRefUnion verifies both wire cases, including missing-ref click refusal with no writes/dispatch journal. It remains in the final regression selection.

The primary matched Main-Agent workload is not blocked by the external worker. A new worker run, if performed, must retain finish_reason and sanitized parser metadata before attributing a new failure. Earlier incomplete worker evidence is preserved.
