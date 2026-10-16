package agentprovider

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/edynasty/codebridge/internal/agentport"
)

func snapshotJSONLFixture(t *testing.T, provider string) (*Provider, agentport.SessionRef, string) {
	t.Helper()
	home := t.TempDir()
	path := filepath.Join(home, "sessions", "fixture", "native.jsonl")
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		t.Fatal(err)
	}
	header := `{"type":"session","id":"native-history"}`
	message := `{"type":"message","message":{"role":"user","content":[{"type":"text","text":"before"}]}}`
	if provider == "codex" {
		header = `{"type":"session_meta","payload":{"id":"native-history"}}`
		message = `{"type":"response_item","payload":{"type":"message","role":"user","content":[{"type":"input_text","text":"before"}]}}`
	}
	body := header + "\n" + message + "\n" + `{"type":"future_unknown","private":"unknown-secret"}` + "\n"
	if err := os.WriteFile(path, []byte(body), 0600); err != nil {
		t.Fatal(err)
	}
	p := NewOMP(Config{StateDir: home})
	if provider == "codex" {
		p = NewCodex(Config{StateDir: home})
	}
	return p, agentport.SessionRef{NativeID: "native-history", Locator: path}, body
}

func TestSnapshotJSONLIdentityPaginationAndRewrite(t *testing.T) {
	for _, id := range []string{"omp", "codex"} {
		t.Run(id, func(t *testing.T) {
			p, ref, body := snapshotJSONLFixture(t, id)
			ctx := context.Background()
			// Populate the original adapter index before a same-size rewrite.
			original, err := p.ReadSession(ctx, ref, 0, 50)
			if err != nil {
				t.Fatal(err)
			}
			var revision string
			var entries []agentport.Event
			for cursor := int64(0); cursor < 3; cursor++ {
				snap, err := p.ReadSessionSnapshot(ctx, ref, cursor, 1, revision)
				if err != nil {
					t.Fatal(err)
				}
				if snap.Page.Session != ref || snap.Page.NextCursor != cursor+1 || snap.Page.EOF != (cursor == 2) || len(snap.Revision) != 64 {
					t.Fatalf("snapshot=%+v", snap)
				}
				if revision != "" && snap.Revision != revision {
					t.Fatal("unstable revision")
				}
				revision = snap.Revision
				entries = append(entries, snap.Page.Entries...)
				assertNativePresentationJSON(t, snap.Page, filepath.Dir(ref.Locator))
			}
			if !reflect.DeepEqual(original.Entries, entries) {
				t.Fatalf("projection changed: %+v", entries)
			}
			info, err := os.Stat(ref.Locator)
			if err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(ref.Locator, []byte(strings.Replace(body, "before", "after!", 1)), 0600); err != nil {
				t.Fatal(err)
			}
			// Restore mtime: ctime still fences the rewrite; a fresh snapshot never
			// uses the original adapter's append-only index.
			if err := os.Chtimes(ref.Locator, info.ModTime(), info.ModTime()); err != nil {
				t.Fatal(err)
			}
			if _, err := p.ReadSessionSnapshot(ctx, ref, 1, 20, revision); !errors.Is(err, agentport.ErrHistoryChanged) {
				t.Fatalf("rewrite err=%v", err)
			}
			fresh, err := p.ReadSessionSnapshot(ctx, ref, 0, 20, "")
			if err != nil || len(fresh.Page.Entries) != 1 || fresh.Page.Entries[0].Text != "after!" {
				t.Fatalf("fresh=%+v err=%v", fresh, err)
			}
		})
	}
}

func TestSnapshotJSONLRefusals(t *testing.T) {
	for _, id := range []string{"omp", "codex"} {
		t.Run(id, func(t *testing.T) {
			p, ref, _ := snapshotJSONLFixture(t, id)
			ctx := context.Background()
			for _, bad := range []agentport.SessionRef{{NativeID: "foreign", Locator: ref.Locator}, {NativeID: ref.NativeID}, {NativeID: ref.NativeID, Locator: filepath.Join(t.TempDir(), "outside.jsonl")}} {
				if _, err := p.ReadSessionSnapshot(ctx, bad, 0, 20, ""); err == nil {
					t.Fatalf("accepted %+v", bad)
				}
			}
			outside := filepath.Join(t.TempDir(), "outside.jsonl")
			if err := os.WriteFile(outside, []byte(`{"type":"session","id":"native-history"}`+"\n"), 0600); err != nil {
				t.Fatal(err)
			}
			link := filepath.Join(filepath.Dir(ref.Locator), "link.jsonl")
			if err := os.Symlink(outside, link); err != nil {
				t.Fatal(err)
			}
			bad := ref
			bad.Locator = link
			if _, err := p.ReadSessionSnapshot(ctx, bad, 0, 20, ""); !errors.Is(err, agentport.ErrHistoryUnsafe) {
				t.Fatalf("symlink err=%v", err)
			}
			for _, bounds := range [][2]int64{{-1, 20}, {100001, 20}, {0, 51}, {0, -1}} {
				if _, err := p.ReadSessionSnapshot(ctx, ref, bounds[0], int(bounds[1]), ""); err == nil {
					t.Fatalf("accepted bounds=%v", bounds)
				}
			}
			if err := os.WriteFile(ref.Locator, nil, 0600); err != nil {
				t.Fatal(err)
			}
			if _, err := p.ReadSessionSnapshot(ctx, ref, 0, 20, ""); err == nil {
				t.Fatal("accepted missing header")
			}
			f, err := os.OpenFile(ref.Locator, os.O_WRONLY, 0600)
			if err != nil {
				t.Fatal(err)
			}
			err = f.Truncate((64 << 20) + 1)
			f.Close()
			if err != nil {
				t.Fatal(err)
			}
			if _, err := p.ReadSessionSnapshot(ctx, ref, 0, 20, ""); err == nil {
				t.Fatal("accepted oversized source")
			}
		})
	}
}

type mutatingHistoryContext struct {
	context.Context
	mutate func()
	done   bool
}

func (c *mutatingHistoryContext) Err() error {
	if !c.done {
		c.done = true
		c.mutate()
	}
	return nil
}

func TestSnapshotJSONLRejectsChangeDuringRead(t *testing.T) {
	p, ref, body := snapshotJSONLFixture(t, "omp")
	ctx := &mutatingHistoryContext{Context: context.Background(), mutate: func() {
		if err := os.WriteFile(ref.Locator, []byte(body+`{"type":"future_unknown"}`+"\n"), 0600); err != nil {
			t.Fatal(err)
		}
	}}
	if _, err := p.ReadSessionSnapshot(ctx, ref, 0, 20, ""); !errors.Is(err, agentport.ErrHistoryChanged) {
		t.Fatalf("err=%v", err)
	}
}

func TestSnapshotOpenCodeWALIdentityAndNoWrites(t *testing.T) {
	home := t.TempDir()
	writeNativeOpenCodeFixture(t, home, []string{`{"type":"text","text":"before"}`, `{"type":"reasoning","text":"hidden-secret"}`, `{"type":"future_unknown","text":"unknown-secret"}`}, time.Unix(0, 0))
	path := filepath.Join(home, "opencode", "opencode.db")
	writer, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	defer writer.Close()
	for _, stmt := range []string{`PRAGMA journal_mode=WAL`, `PRAGMA wal_autocheckpoint=0`, `UPDATE session SET title='wal fixture' WHERE id='native-history'`} {
		if _, err := writer.Exec(stmt); err != nil {
			t.Fatal(err)
		}
	}
	readBytes := func(name string) []byte {
		b, err := os.ReadFile(name)
		if err != nil {
			t.Fatal(err)
		}
		return b
	}
	beforeDB, beforeWAL := readBytes(path), readBytes(path+"-wal")
	p := NewOpenCode(Config{StateDir: home})
	ref := agentport.SessionRef{NativeID: "native-history", Locator: path}
	snap, err := p.ReadSessionSnapshot(context.Background(), ref, 0, 20, "")
	if err != nil || snap.Page.Session != ref || !snap.Page.EOF || snap.Page.NextCursor != 3 || len(snap.Page.Entries) != 1 {
		t.Fatalf("snap=%+v err=%v", snap, err)
	}
	assertNativePresentationJSON(t, snap.Page, home)
	again, err := p.ReadSessionSnapshot(context.Background(), ref, 0, 20, snap.Revision)
	if err != nil || !reflect.DeepEqual(snap, again) {
		t.Fatalf("repeat=%+v err=%v", again, err)
	}
	if !bytes.Equal(beforeDB, readBytes(path)) || !bytes.Equal(beforeWAL, readBytes(path+"-wal")) {
		t.Fatal("history modified native content")
	}
	foreign := ref
	foreign.NativeID = "foreign"
	if _, err := p.ReadSessionSnapshot(context.Background(), foreign, 0, 20, ""); !errors.Is(err, agentport.ErrHistoryUnavailable) {
		t.Fatalf("foreign=%v", err)
	}
	foreign = ref
	foreign.Locator = filepath.Join(t.TempDir(), "other.db")
	if _, err := p.ReadSessionSnapshot(context.Background(), foreign, 0, 20, ""); !errors.Is(err, agentport.ErrHistoryUnsafe) {
		t.Fatalf("locator=%v", err)
	}
	if _, err := writer.Exec(`UPDATE part SET data='{"type":"text","text":"after!"}' WHERE id='a'`); err != nil {
		t.Fatal(err)
	}
	if _, err := p.ReadSessionSnapshot(context.Background(), ref, 0, 20, snap.Revision); !errors.Is(err, agentport.ErrHistoryChanged) {
		t.Fatalf("wal change=%v", err)
	}
}

func TestSnapshotOpenCodeMissingDoesNotCreate(t *testing.T) {
	home := t.TempDir()
	p := NewOpenCode(Config{StateDir: home})
	if _, err := p.ReadSessionSnapshot(context.Background(), agentport.SessionRef{NativeID: "native-history"}, 0, 20, ""); err == nil {
		t.Fatal("accepted absent database")
	}
	if _, err := os.Stat(filepath.Join(home, "opencode")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("created database directory: %v", err)
	}
}

func TestSnapshotOpenCodeRejectsSourceSymlinks(t *testing.T) {
	for _, target := range []string{"database", "ancestor", "wal"} {
		t.Run(target, func(t *testing.T) {
			home, outside := t.TempDir(), t.TempDir()
			writeNativeOpenCodeFixture(t, outside, []string{`{"type":"text","text":"outside-secret"}`}, time.Unix(0, 0))
			path := filepath.Join(home, "opencode", "opencode.db")
			if target == "ancestor" {
				if err := os.Symlink(filepath.Join(outside, "opencode"), filepath.Join(home, "opencode")); err != nil {
					t.Fatal(err)
				}
			} else {
				if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
					t.Fatal(err)
				}
				if target == "database" {
					if err := os.Symlink(filepath.Join(outside, "opencode", "opencode.db"), path); err != nil {
						t.Fatal(err)
					}
				} else {
					writeNativeOpenCodeFixture(t, home, []string{`{"type":"text","text":"inside"}`}, time.Unix(0, 0))
					if err := os.Symlink(filepath.Join(outside, "opencode", "opencode.db"), path+"-wal"); err != nil {
						t.Fatal(err)
					}
				}
			}
			p := NewOpenCode(Config{StateDir: home})
			if _, err := p.ReadSessionSnapshot(context.Background(), agentport.SessionRef{NativeID: "native-history", Locator: path}, 0, 20, ""); !errors.Is(err, agentport.ErrHistoryUnsafe) {
				t.Fatalf("symlink err=%v", err)
			}
		})
	}
}

func TestSnapshotCodexExcludesNonpresentationAssistantChannels(t *testing.T) {
	p, ref, _ := snapshotJSONLFixture(t, "codex")
	records := []string{
		`{"type":"session_meta","payload":{"id":"native-history"}}`,
		`{"type":"response_item","payload":{"type":"message","role":"assistant","channel":"analysis","content":[{"type":"output_text","text":"hidden-analysis-secret"}]}}`,
		`{"type":"response_item","payload":{"type":"message","role":"assistant","channel":"future_private","content":[{"type":"output_text","text":"hidden-unknown-secret"}]}}`,
		`{"type":"response_item","payload":{"type":"message","role":"assistant","channel":"final","content":[{"type":"output_text","text":"final answer"}]}}`,
		`{"type":"response_item","payload":{"type":"message","role":"assistant","channel":"commentary","content":[{"type":"output_text","text":"visible progress"}]}}`,
		`{"type":"response_item","payload":{"type":"message","role":"assistant","content":[{"type":"output_text","text":"legacy answer"}]}}`,
	}
	if err := os.WriteFile(ref.Locator, []byte(strings.Join(records, "\n")+"\n"), 0600); err != nil {
		t.Fatal(err)
	}
	snap, err := p.ReadSessionSnapshot(context.Background(), ref, 0, 20, "")
	if err != nil {
		t.Fatal(err)
	}
	if snap.Page.NextCursor != int64(len(records)) || !snap.Page.EOF || len(snap.Page.Entries) != 3 {
		t.Fatalf("page=%+v", snap.Page)
	}
	for i, want := range []string{"final answer", "visible progress", "legacy answer"} {
		entry := snap.Page.Entries[i]
		if entry.Text != want || entry.Role != "assistant" || entry.Source == nil || entry.Source.Sequence != int64(i+4) {
			t.Fatalf("entry=%+v", entry)
		}
	}
	assertNativePresentationJSON(t, snap.Page, filepath.Dir(ref.Locator))
	encoded, err := json.Marshal(snap.Page)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(encoded), "hidden-analysis-secret") || strings.Contains(string(encoded), "hidden-unknown-secret") {
		t.Fatalf("private channel surfaced: %s", encoded)
	}
}
