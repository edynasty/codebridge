package agentprovider

import (
	"context"
	"database/sql"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/edynasty/codebridge/internal/agentops"
	"github.com/edynasty/codebridge/internal/agentport"
)

// These stores contain only deterministic native fixtures, never Runtime rows.
func TestNativeHistoryPresentationAcrossProviders(t *testing.T) {
	at := time.Date(2026, 10, 16, 1, 2, 3, 0, time.UTC)
	type wantEntry struct {
		seq                                  int64
		index                                int
		kind, role, text, tool, call, status string
	}
	cases := []struct {
		id      string
		records []string
		want    []wantEntry
	}{
		{
			id: "omp",
			records: []string{
				`{"type":"session","id":"native-history","cwd":"/fixture","private":"raw-secret"}`,
				`{"type":"message","timestamp":"2026-10-16T01:02:03Z","message":{"role":"user","content":[{"type":"text","text":"question"}]}}`,
				`{"type":"message","message":{"role":"assistant","content":[{"type":"thinking","text":"hidden-secret"}]}}`,
				`{"type":"message","timestamp":"2026-10-16T01:02:03Z","message":{"role":"assistant","content":[{"type":"thinking","text":"hidden-secret"},{"type":"text","text":"working"},{"type":"toolCall","id":"call-1","name":"shell","arguments":{"private":"raw-secret"}}]}}`,
				`{"type":"message","timestamp":"2026-10-16T01:02:03Z","message":{"role":"toolResult","toolCallId":"call-1","toolName":"shell","isError":true,"content":[{"type":"text","text":"failed"}]}}`,
				`{"type":"future_unknown","text":"unknown-secret"}`,
			},
			want: []wantEntry{
				{2, 0, "message", "user", "question", "", "", ""},
				{4, 0, "message", "assistant", "working", "", "", ""},
				{4, 1, "tool_call", "assistant", "", "shell", "call-1", "requested"},
				{5, 0, "tool_result", "tool", "failed", "shell", "call-1", "error"},
			},
		},
		{
			id: "codex",
			records: []string{
				`{"type":"session_meta","payload":{"id":"native-history","cwd":"/fixture","private":"raw-secret"}}`,
				`{"type":"response_item","timestamp":"2026-10-16T01:02:03Z","payload":{"type":"message","role":"user","content":[{"type":"input_text","text":"question"}]}}`,
				`{"type":"response_item","payload":{"type":"reasoning","summary":[{"type":"summary_text","text":"hidden-secret"}],"encrypted_content":"raw-secret"}}`,
				`{"type":"response_item","timestamp":"2026-10-16T01:02:03Z","payload":{"type":"custom_tool_call","name":"shell","call_id":"call-1","status":"in_progress","input":"raw-secret"}}`,
				`{"type":"response_item","timestamp":"2026-10-16T01:02:03Z","payload":{"type":"custom_tool_call_output","call_id":"call-1","status":"failed","output":"failed"}}`,
				`{"type":"response_item","timestamp":"2026-10-16T01:02:03Z","payload":{"type":"message","role":"assistant","content":[{"type":"output_text","text":"answer"}]}}`,
				`{"type":"future_unknown","payload":{"text":"unknown-secret"}}`,
			},
			want: []wantEntry{
				{2, 0, "message", "user", "question", "", "", ""},
				{4, 0, "tool_call", "assistant", "", "shell", "call-1", "in_progress"},
				{5, 0, "tool_result", "tool", "failed", "", "call-1", "failed"},
				{6, 0, "message", "assistant", "answer", "", "", ""},
			},
		},
		{
			id: "opencode",
			records: []string{
				`{"type":"text","synthetic":true,"text":"raw-secret"}`,
				`{"type":"text","text":"question"}`,
				`{"type":"reasoning","text":"hidden-secret"}`,
				`{"type":"tool","tool":"shell","callID":"call-1","state":{"status":"error","input":{"private":"raw-secret"},"error":"failed"}}`,
				`{"type":"text","text":"answer"}`,
				`{"type":"future_unknown","text":"unknown-secret"}`,
			},
			want: []wantEntry{
				{2, 0, "message", "user", "question", "", "", ""},
				{4, 0, "tool_call", "assistant", "", "shell", "call-1", "error"},
				{4, 1, "tool_result", "tool", "failed", "shell", "call-1", "error"},
				{5, 0, "message", "assistant", "answer", "", "", ""},
			},
		},
	}
	for _, tc := range cases {
		t.Run(tc.id, func(t *testing.T) {
			home := t.TempDir()
			var p *Provider
			switch tc.id {
			case "omp", "codex":
				path := filepath.Join(home, "sessions", "fixture", "native.jsonl")
				if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(path, []byte(strings.Join(tc.records, "\n")+"\n"), 0600); err != nil {
					t.Fatal(err)
				}
				if tc.id == "omp" {
					p = NewOMP(Config{StateDir: home})
				} else {
					p = NewCodex(Config{StateDir: home})
				}
			case "opencode":
				writeNativeOpenCodeFixture(t, home, tc.records, at)
				p = NewOpenCode(Config{StateDir: home})
			}
			refs, err := p.ListSessions(context.Background(), "", 10)
			if err != nil || len(refs) != 1 {
				t.Fatalf("sessions=%+v err=%v", refs, err)
			}
			ref := refs[0]
			if ref.NativeID != "native-history" || ref.Locator == "" {
				t.Fatalf("ref=%+v", ref)
			}
			var entries []agentport.Event
			var cursor int64
			for n := range len(tc.records) {
				page, err := p.ReadSession(context.Background(), ref, cursor, 1)
				if err != nil {
					t.Fatal(err)
				}
				if page.Provider != tc.id || page.Session.NativeID != ref.NativeID {
					t.Fatalf("scope=%+v", page)
				}
				if page.NextCursor != cursor+1 || page.EOF != (n == len(tc.records)-1) {
					t.Fatalf("cursor=%d page=%+v", cursor, page)
				}
				assertNativePresentationJSON(t, page, home)
				entries = append(entries, page.Entries...)
				cursor = page.NextCursor
			}
			if len(entries) != len(tc.want) {
				t.Fatalf("entries=%+v", entries)
			}
			for i, want := range tc.want {
				got := entries[i]
				if got.Source == nil || got.Source.Sequence != want.seq || got.Source.Index != want.index || got.Kind != want.kind || got.Role != want.role || got.Text != want.text || got.ToolName != want.tool || got.ToolCallID != want.call || got.TurnRef != want.call || got.Status != want.status || got.At == nil || !got.At.Equal(at) {
					t.Fatalf("entry %d=%+v source=%+v want=%+v", i, got, got.Source, want)
				}
			}
			full, err := p.ReadSession(context.Background(), ref, 0, 100)
			if err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(full.Entries, entries) || full.NextCursor != cursor || !full.EOF {
				t.Fatalf("page boundaries changed identity/order: %+v", full)
			}
			end, err := p.ReadSession(context.Background(), ref, cursor, 1)
			if err != nil || len(end.Entries) != 0 || end.NextCursor != cursor || !end.EOF {
				t.Fatalf("end=%+v err=%v", end, err)
			}
		})
	}
}

func writeNativeOpenCodeFixture(t *testing.T, home string, parts []string, at time.Time) {
	t.Helper()
	path := filepath.Join(home, "opencode", "opencode.db")
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		t.Fatal(err)
	}
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	for _, stmt := range []string{
		`CREATE TABLE session (id TEXT PRIMARY KEY,directory TEXT,title TEXT,model TEXT,agent TEXT,time_created INTEGER,time_updated INTEGER)`,
		`CREATE TABLE message (id TEXT PRIMARY KEY,session_id TEXT,time_created INTEGER,data TEXT)`,
		`CREATE TABLE part (id TEXT PRIMARY KEY,message_id TEXT,session_id TEXT,time_created INTEGER,data TEXT)`,
		`INSERT INTO session VALUES ('native-history','/fixture','fixture','','',0,0)`,
		`INSERT INTO message VALUES ('user','native-history',0,'{"role":"user"}')`,
		`INSERT INTO message VALUES ('assistant','native-history',0,'{"role":"assistant"}')`,
	} {
		if _, err := db.Exec(stmt); err != nil {
			t.Fatal(err)
		}
	}
	// Equal timestamps deliberately exercise the adapter's p.id tie-breaker.
	for i, part := range parts {
		role := "assistant"
		if i == 1 {
			role = "user"
		}
		id := string(rune('a' + i))
		if _, err := db.Exec(`INSERT INTO part VALUES (?,?,?,?,?)`, id, role, "native-history", at.UnixMilli(), part); err != nil {
			t.Fatal(err)
		}
	}
}

func assertNativePresentationJSON(t *testing.T, value any, home string) {
	t.Helper()
	b, err := json.Marshal(value)
	if err != nil {
		t.Fatal(err)
	}
	for _, forbidden := range []string{home, "Locator", "locator", "Raw", "raw-secret", "hidden-secret", "unknown-secret", "arguments", "RawRecords"} {
		if strings.Contains(string(b), forbidden) {
			t.Fatalf("private field %q escaped: %s", forbidden, b)
		}
	}
}

func TestNativeProjectionOmitsUnavailableMetadataAndUnknownKinds(t *testing.T) {
	for _, entry := range []agentops.SessionEntry{
		{Kind: "thinking", Text: "hidden-secret"},
		{Kind: "future_unknown", Text: "unknown-secret"},
	} {
		if _, ok := projection(entry); ok {
			t.Fatalf("projected hidden/unknown kind: %+v", entry)
		}
	}
	for _, entry := range []agentops.SessionEntry{
		{Kind: "message", Text: "unattributed"},
		{Kind: "activity", Status: "started"},
	} {
		got, ok := projection(entry)
		if !ok || got.Role != "" || got.At != nil || got.Source != nil || got.ToolCallID != "" {
			t.Fatalf("invented metadata: %+v", got)
		}
		b, err := json.Marshal(got)
		if err != nil {
			t.Fatal(err)
		}
		for _, absent := range []string{`"at"`, `"role"`, `"source"`, `"tool_call_id"`} {
			if strings.Contains(string(b), absent) {
				t.Fatalf("unknown metadata serialized: %s", b)
			}
		}
	}
	value := agentport.Event{Kind: "message", Session: &agentport.SessionRef{NativeID: "opaque", Locator: "/private/native.jsonl"}, Raw: json.RawMessage(`{"private":"raw-secret"}`)}
	assertNativePresentationJSON(t, value, "/private")
}
