# A20-discovered MCP action-union correction

Starting source: `ec266f8`. A20's real MCP ingress rejected the documented secure-fill union before broker admission:

```text
validating /properties/actions/items: required: missing properties: ["ref"]
```

The submitted action had `kind:secure_fill`, `credential_id`, `username_ref` and `password_ref`; the contract does not require a generic single-target `ref` for this variant. The Go schema generator made `browserAction.Ref` globally required because its JSON tag lacked `omitempty`.

Correction: only that JSON tag becomes optional. Existing whole-batch preflight still requires `ref` for click/fill/select/press/dialog and still validates both secure-fill refs, authorization and exact-origin guards. No dispatch, secret, Policy or identity check changes.

Consumer regression `TestSecureFillMCPActionRefUnion` calls the real MCP registration over HTTP: a secure-fill action without generic `ref` writes the authorized credential pair and closes its journal; a click without `ref` refuses with no field writes or action journal.

Real qualified Chromium smoke through shipped MCP: navigate to disposable HTTPS fixture; secure fill without generic `ref` completes with `value_changed`; independent test-only DOM oracle reports username/password match and `submitted:false`. Reflected values in the caller observation are `[redacted]`. Existing self-signed TLS / in-memory-secret fixture seams apply; this is not production Keychain proof.

Validation: focused consumer regression, `go test ./...`, daemon/runtime race, `go vet ./...`, `go build ./...`, `git diff --check`; real smoke above. The fix is committed separately from A20 accounting/results. Both benchmark modes restart against the corrected HEAD; pre-fix smoke attempts are excluded from performance results and retained as defect evidence.
