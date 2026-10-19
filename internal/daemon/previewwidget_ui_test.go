package daemon

import (
	"strings"
	"testing"
)

func TestPreviewWidgetFullscreenAndViewOnlyClose(t *testing.T) {
	for _, needle := range []string{
		`id="fullscreen"`,
		`requestDisplayMode({ mode })`,
		`id="handoff"`,
		`callTool('preview_handoff', { capability })`,
		`callTool('preview_stop', { capability, nonce })`,
		`el('stop').disabled = !capability || !nonce || stopping;`,
		`el('pause').disabled = !control || !open`,
	} {
		haystack := previewWidgetHTML
		if !strings.Contains(haystack, needle) {
			t.Errorf("preview widget missing %q", needle)
		}
	}
}
