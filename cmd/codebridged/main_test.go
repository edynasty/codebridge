package main

import (
	"strings"
	"testing"
)

// TestParseProbeArgs pins the -args plumbing: an empty flag means no arguments,
// a JSON object passes through verbatim, and anything that is not a single JSON
// object is refused before any connection is attempted.
func TestParseProbeArgs(t *testing.T) {
	cases := []struct {
		name    string
		raw     string
		wantNil bool
		wantErr bool
		check   func(t *testing.T, args map[string]any)
	}{
		{name: "empty means no arguments", raw: "", wantNil: true},
		{name: "whitespace means no arguments", raw: "  \n ", wantNil: true},
		{
			name: "object passes through",
			raw:  `{"session_id":"ses_x","read_text":true,"limit":5}`,
			check: func(t *testing.T, args map[string]any) {
				if args["session_id"] != "ses_x" {
					t.Fatalf("session_id = %v, want ses_x", args["session_id"])
				}
				if args["read_text"] != true {
					t.Fatalf("read_text = %v, want true", args["read_text"])
				}
				if args["limit"] != float64(5) {
					t.Fatalf("limit = %#v, want 5", args["limit"])
				}
			},
		},
		{name: "nested object", raw: `{"actions":[{"kind":"move","x":1}]}`, check: func(t *testing.T, args map[string]any) {
			if _, ok := args["actions"].([]any); !ok {
				t.Fatalf("actions = %#v, want an array", args["actions"])
			}
		}},
		{name: "empty object is allowed", raw: "{}", check: func(t *testing.T, args map[string]any) {
			if len(args) != 0 {
				t.Fatalf("args = %#v, want empty", args)
			}
		}},
		{name: "invalid json", raw: "{not json", wantErr: true},
		{name: "array is not an object", raw: `["ses_x"]`, wantErr: true},
		{name: "string is not an object", raw: `"ses_x"`, wantErr: true},
		{name: "null is not an object", raw: "null", wantErr: true},
		{name: "trailing content", raw: `{"a":1} {"b":2}`, wantErr: true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			args, err := parseProbeArgs(tc.raw)
			if tc.wantErr {
				if err == nil {
					t.Fatalf("parseProbeArgs(%q) = %#v, want an error", tc.raw, args)
				}
				if !strings.Contains(err.Error(), "-args") {
					t.Fatalf("error = %v, want it to name -args", err)
				}
				return
			}
			if err != nil {
				t.Fatalf("parseProbeArgs(%q): %v", tc.raw, err)
			}
			if tc.wantNil {
				if args != nil {
					t.Fatalf("args = %#v, want nil", args)
				}
				return
			}
			if args == nil {
				t.Fatal("args = nil, want an object")
			}
			if tc.check != nil {
				tc.check(t, args)
			}
		})
	}
}

// TestRunProbeRejectsBadArgs verifies the CLI refuses a malformed -args before
// it tries to reach the daemon, so a typo cannot look like an auth failure.
func TestRunProbeRejectsBadArgs(t *testing.T) {
	if code := runProbe([]string{"ingress", "-no-token", "-args", "{not json"}); code != 2 {
		t.Fatalf("exit code = %d, want 2", code)
	}
}
