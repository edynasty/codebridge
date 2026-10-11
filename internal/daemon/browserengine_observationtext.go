package daemon

import (
	"context"
	"encoding/json"
	"strconv"
)

// Read-only, source-bound text capture shared by excerpts, accessible names and
// context. It never enters frame documents or reads form values. Bounds apply
// to both work and output; unknown/deep ancestry is treated as input content.
const browserObservationTextSrc = `  function browserTextParent(el) {
    if (el.assignedSlot) return el.assignedSlot;
    if (el.parentElement) return el.parentElement;
    var root = el.getRootNode();
    return root && root.host ? root.host : null;
  }
  function browserInputContent(el) {
    var depth = 0;
    for (var p = el; p; p = browserTextParent(p)) {
      if (++depth > 256) return true;
      var tag = p.localName, ce = p.getAttribute('contenteditable');
      if (tag === 'input' || tag === 'textarea' || p.isContentEditable ||
          ce !== null && (ce === '' || /^(true|plaintext-only)$/i.test(ce)) ||
          (p.getAttribute('role') || '').toLowerCase() === 'textbox') return true;
    }
    return false;
  }
  function browserReadableText(root, limit) {
    var stack = [root], parts = [], length = 0, visited = 0;
    while (stack.length && length < limit && ++visited <= 10000) {
      var node = stack.pop();
      if (!node) continue;
      if (node.nodeType === 3) {
        var parent = node.parentElement || (node.parentNode && node.parentNode.host);
        if (!parent || browserInputContent(parent)) continue;
        var text = (node.nodeValue || '').slice(0, limit - length).replace(/\s+/g, ' ').trim();
        if (text) { text = text.slice(0, limit - length); parts.push(text); length += text.length + 1; }
        continue;
      }
      if (node.nodeType !== 1 || browserInputContent(node)) continue;
      var tag = node.localName;
      if (/^(script|style|template|noscript|iframe|object|embed)$/.test(tag) || node.hidden || node.getAttribute('aria-hidden') === 'true') continue;
      var style = node.ownerDocument.defaultView.getComputedStyle(node);
      if (style.display === 'none' || style.visibility === 'hidden' || style.visibility === 'collapse' || style.contentVisibility === 'hidden' || Number(style.opacity) === 0) continue;
      var children;
      if (tag === 'slot') {
        children = node.assignedNodes({flatten:true});
        if (!children.length) children = node.childNodes;
      } else children = node.shadowRoot ? node.shadowRoot.childNodes : node.childNodes;
      var count = Math.min(children.length, 10000 - visited - stack.length);
      for (var i = count - 1; i >= 0; --i) stack.push(children[i]);
    }
    return parts.join(' ').slice(0, limit);
  }
`

const browserObservationTextFn = `(function(limit) {
` + browserObservationTextSrc + `  return browserReadableText(document.body, limit);
})`

func (b *cdpBrowser) ObservationText(ctx context.Context, sessionID string, limit int) (string, error) {
	if !b.frameAttached(sessionID) {
		return "", errEngineNotAttached
	}
	frames, err := b.FrameTree(ctx, sessionID)
	if err != nil {
		return "", err
	}
	if len(frames) == 0 || frames[0].ParentID != "" {
		return "", errEngineUnsupportedSurface
	}
	world, err := b.secureFillWorld(ctx, sessionID, frames[0].FrameID)
	if err != nil {
		return "", err
	}
	raw, err := b.sendSession(ctx, sessionID, "Runtime.evaluate", map[string]any{
		"expression": browserObservationTextFn + "(" + strconv.Itoa(limit) + ")",
		"contextId":  world, "returnByValue": true,
	})
	if err != nil {
		return "", err
	}
	var result struct {
		Result struct {
			Value *string `json:"value"`
		} `json:"result"`
		ExceptionDetails json.RawMessage `json:"exceptionDetails"`
	}
	if json.Unmarshal(raw, &result) != nil || len(result.ExceptionDetails) != 0 || result.Result.Value == nil {
		return "", errEngineUnsupportedSurface
	}
	return *result.Result.Value, nil
}
