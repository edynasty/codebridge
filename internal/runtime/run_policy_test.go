package runtime

import "testing"

func TestRunBoundGrantCannotAuthorizeNewRunAdmission(t *testing.T) {
	s := openTemp(t)
	seedGraph(t, s)
	mustWrite(t, s, func(tx *Tx) error {
		if err := tx.PutRun(Run{ID: "run_bound", SessionID: "ses_t", ProjectID: "prj_t", Kind: RunAgent, Provider: "omp", Status: RunRunning, CreatedAt: testNow}); err != nil {
			return err
		}
		return tx.PutGrant(Grant{ID: "grant_bound", Verb: VerbAgentStart, Selector: "exact", Scope: ScopeOnce, SessionID: "ses_t", ProjectID: "prj_t", RunID: "run_bound", Channel: ApprovalLocalUI, CreatedAt: testNow})
	})
	grant, err := s.ConsumeExactGrant(VerbAgentStart, "exact", "ses_t", "prj_t", "", testNow)
	if err != nil {
		t.Fatal(err)
	}
	if grant != nil {
		t.Fatal("Run-bound authority widened to a new Run in the same Session")
	}
	for _, target := range []string{"run_other", ""} {
		grant, err := s.ConsumeExactGrant(VerbAgentStart, "exact", "ses_t", "prj_t", target, testNow)
		if err != nil || grant != nil {
			t.Fatalf("foreign Run grant matched: %s %v", target, err)
		}
	}
	grant, err = s.ConsumeExactGrant(VerbAgentStart, "exact", "ses_t", "prj_t", "run_bound", testNow)
	if err != nil || grant == nil || grant.RevokedAt.IsZero() {
		t.Fatal("matching Run authority was consumed by a different target or refused")
	}
}
