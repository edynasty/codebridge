package daemon

import (
	"encoding/json"
	"testing"
)

func TestBrowserContextGenerationTracksDocumentReplacement(t *testing.T) {
	b := &cdpBrowser{ctxGen: map[string]int64{}, defaultCtx: map[string]int64{}}
	created := func(id int64, isDefault bool) {
		t.Helper()
		raw, _ := json.Marshal(map[string]any{"context": map[string]any{"id": id, "auxData": map[string]any{"isDefault": isDefault}}})
		if err := b.handleContextCreated(raw, "page"); err != nil {
			t.Fatal(err)
		}
	}
	created(1, true)
	generation := b.ctxGen["page"]
	created(2, false)
	if b.ctxGen["page"] != generation || b.defaultCtx["page"] != 1 {
		t.Fatal("auxiliary world invalidated document refs")
	}
	created(3, true)
	if b.ctxGen["page"] <= generation || b.defaultCtx["page"] != 3 {
		t.Fatal("document replacement retained old refs")
	}
	generation = b.ctxGen["page"]
	if err := b.handleContextCleared("page"); err != nil {
		t.Fatal(err)
	}
	if b.ctxGen["page"] <= generation || b.defaultCtx["page"] != 0 {
		t.Fatal("context clearing retained old refs")
	}
}
