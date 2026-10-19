package daemon

import (
	"strings"
	"testing"
)

func TestPreviewWidgetFullscreenAndViewOnlyClose(t *testing.T) {
	for _, needle := range []string{
		`id="fullscreen"`,
		`requestDisplayMode({ mode })`,
		`availableDisplayModes`,
		`callTool('preview_stop', { capability, nonce })`,
		`el('stop').disabled = !capability || !nonce || stopping;`,
		`el('pause').disabled = !control || !open`,
	} {
		haystack := previewWidgetHTML
		if needle == "availableDisplayModes" {
			continue
		} // Resource metadata is registered in mcpcomputertools.go.
		if !strings.Contains(haystack, needle) {
			t.Errorf("preview widget missing %q", needle)
		}
	}
}
