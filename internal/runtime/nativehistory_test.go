package runtime

import (
	"context"
	"errors"
	"testing"
	"time"
)

func TestNativeHistoryBindingFailsClosedOnDurableCorruption(t *testing.T) {
	for _, test := range []struct{ name, sql string }{
		{"provider mismatch", `UPDATE provider_sessions SET provider='codex' WHERE id='psn_history'`},
		{"native missing", `UPDATE provider_sessions SET native_id='' WHERE id='psn_history'`},
		{"foreign linked project", `UPDATE runs SET project_id='prj_other_history' WHERE id='run_linked_history'`},
		{"foreign linked session", `UPDATE runs SET session_id='ses_other_history' WHERE id='run_linked_history'`},
		{"foreign linked provider", `UPDATE runs SET provider='codex' WHERE id='run_linked_history'`},
		{"parent session project", `UPDATE sessions SET project_id='prj_other_history' WHERE id='ses_history'`},
		{"store identity", `UPDATE store_meta SET value='xxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxx' WHERE key='install_id'`},
	} {
		t.Run(test.name, func(t *testing.T) {
			s := openTemp(t)
			mustWrite(t, s, func(tx *Tx) error {
				for _, id := range []string{"prj_history", "prj_other_history"} {
					if err := tx.PutProject(Project{ID: id, Name: "fixture"}); err != nil {
						return err
					}
				}
				for _, id := range []string{"ses_history", "ses_other_history"} {
					if err := tx.PutSession(Session{ID: id, ProjectID: "prj_history", CallerClass: CallerRemoteAI, Status: SessionArchived}); err != nil {
						return err
					}
				}
				if err := tx.PutProviderSession(ProviderSession{ID: "psn_history", Provider: "omp", ProjectID: "prj_history", NativeID: "native-local-only", Locator: "/fixture/local-only", CanHistory: true, CreatedAt: time.Now()}); err != nil {
					return err
				}
				for _, id := range []string{"run_history", "run_linked_history"} {
					if err := tx.PutRun(Run{ID: id, SessionID: "ses_history", ProjectID: "prj_history", Provider: "omp", ProviderSessionID: "psn_history", Kind: RunAgent, Status: RunCompleted, CreatedAt: time.Now()}); err != nil {
						return err
					}
				}
				return nil
			})
			before, err := s.ResolveNativeHistoryBinding(context.Background(), "run_history")
			if err != nil || before.NativeID != "native-local-only" || before.SessionID != "ses_history" {
				t.Fatalf("valid archived binding failed: %+v %v", before, err)
			}
			if _, err := s.db.Exec(test.sql); err != nil {
				t.Fatal(err)
			}
			if _, err := s.ResolveNativeHistoryBinding(context.Background(), "run_history"); !errors.Is(err, ErrNativeHistoryBinding) {
				t.Fatalf("corruption accepted: %v", err)
			}
		})
	}
}
