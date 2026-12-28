(() => {
  const SKIP_TAGS = new Set([
    'SCRIPT', 'STYLE', 'NOSCRIPT', 'TEMPLATE', 'SVG', 'PATH', 'META', 'LINK', 'HEAD'
  ]);

  const GUARDIAN_HOST_ID = 'cb-gemini-guardian-toast-host';

  const ALWAYS_ALLOW_RE = /^(始终允许|始終允許|always\s+allow|always\s+permit)$/i;
  const ALLOW_ONCE_RE = /^(允许一次|允許一次|仅允许一次|僅允許一次|allow\s+once|just\s+once|allow|允许|允許)$/i;
  const DENY_RE = /^(不允许|不允許|don['’]t\s+allow|do\s+not\s+allow|deny|拒绝|拒絕|cancel|取消)$/i;

  const PROMPT_CUE_RE = /(要允许\s*gemini|要允許\s*gemini|要让\s*gemini|要讓\s*gemini|是否允许\s*gemini|是否允許\s*gemini|允许\s*gemini\s*(?:使用|运行|访问|调用|执行)|允許\s*gemini\s*(?:使用|運行|訪問|調用|執行)|让\s*gemini\s*(?:使用|运行|访问|调用|执行)|讓\s*gemini\s*(?:使用|運行|訪問|調用|執行)|allow\s+gemini\s+to|let\s+gemini\s+(?:use|run|access|call|execute)|查看权限|查看權限|view\s+permissions|无需再询问|無需再詢問|without\s+asking|(?:\btool|工具)\s*[:：]|使用来自|使用來自)/i;

  const TOOL_TOKEN_SRC = '(?!from\\b|allow\\b|deny\\b|cancel\\b|don[\'’]t\\b)[a-zA-Z0-9_.-]+(?:[:/][a-zA-Z0-9_.-]+)*(?=(?:\\s|$|[•·,，。?？!！)）\\]】]))(?!\\s*[:：])';
  const TOOL_PATTERNS = [
    /(?:使用|运行|運行|调用|調用|执行|執行)\s*(?:(?:来自|來自)\s*[^“"'`「『\n]{1,40}?\s*的\s*)?[“"'`「『]([^”"'`」』\n]{1,80})[”"'`」』]/i,
    /\b(?:use|run|call|execute)\s+[“"'`]([^”"'`\n]{1,80})[”"'`]/i,
    /\b(?:use|run|call|execute)\s+([a-zA-Z0-9_.:/-]+(?:\s+[a-zA-Z0-9_.:/-]+){0,4})\s+(?:from|in|on)\b/i,
    new RegExp(`(?:\\btool|工具)\\s*[:：]\\s*(${TOOL_TOKEN_SRC}(?:\\s+${TOOL_TOKEN_SRC}){0,3})`, 'i'),
    new RegExp(`(?:使用|运行|運行|调用|調用|执行|執行)\\s*(${TOOL_TOKEN_SRC}(?:\\s+${TOOL_TOKEN_SRC}){0,3})(?=\\s*(?:吗|嗎|\\?|来自|來自|from\\b|$))`, 'i'),
    /\b(?:use|run|call|execute)\s+([a-zA-Z0-9_.:/-]{1,80})\s*(?:\?|$)/i
  ];

  const MAX_CARD_TEXT_LENGTH = 150000;
  const MAX_ANCESTOR_DEPTH = 24;

  function normalizeSpace(text) {
    return String(text || '').replace(/\s+/g, ' ').trim();
  }

  function getVisibleButtonText(el) {
    if (!el) return '';
    const parts = [];
    const stack = [el];
    while (stack.length > 0) {
      const node = stack.pop();
      if (!node) continue;
      if (node.nodeType === 3) {
        const val = node.nodeValue;
        if (val && val.trim()) parts.push(val);
        continue;
      }
      if (node.nodeType === 1 && node !== el) {
        const tag = String(node.tagName || '').toUpperCase();
        if (SKIP_TAGS.has(tag) || tag === 'MAT-ICON' || tag === 'GOOGLE-SYMBOLS') continue;
        if (node.hidden === true) continue;
        if (typeof node.getAttribute === 'function' && node.getAttribute('aria-hidden') === 'true') {
          continue;
        }
      }
      const children = node.childNodes;
      if (children && children.length) {
        for (let i = children.length - 1; i >= 0; i--) {
          stack.push(children[i]);
        }
      }
    }
    return normalizeSpace(parts.join(' '));
  }

  function getButtonLabel(el) {
    if (!el) return '';
    const visibleText = getVisibleButtonText(el);
    if (visibleText) return visibleText;
    const text = normalizeSpace(el.textContent || '');
    if (text) return text;
    if (typeof el.getAttribute === 'function') {
      return normalizeSpace(el.getAttribute('aria-label') || '');
    }
    return '';
  }

  function classifyButton(el) {
    const label = getButtonLabel(el);
    const matchLabel = (candidate) => {
      if (!candidate || candidate.length > 40) return null;
      if (ALWAYS_ALLOW_RE.test(candidate)) return { kind: 'always', label: candidate };
      if (DENY_RE.test(candidate)) return { kind: 'deny', label: candidate };
      if (ALLOW_ONCE_RE.test(candidate)) return { kind: 'once', label: candidate };
      return null;
    };
    const fromText = matchLabel(label);
    if (fromText) return fromText;
    if (el && typeof el.getAttribute === 'function') {
      const ariaLabel = normalizeSpace(el.getAttribute('aria-label') || '');
      if (ariaLabel && ariaLabel !== label) {
        return matchLabel(ariaLabel);
      }
    }
    return null;
  }

  function isInteractiveButton(el) {
    if (!el || el.nodeType !== 1) return false;
    const tag = String(el.tagName || '').toUpperCase();
    const role = typeof el.getAttribute === 'function' ? String(el.getAttribute('role') || '').toLowerCase() : '';
    if (tag !== 'BUTTON' && role !== 'button') return false;
    if (el.disabled === true) return false;
    if (typeof el.getAttribute === 'function') {
      if (el.getAttribute('aria-disabled') === 'true') return false;
      if (el.getAttribute('aria-hidden') === 'true') return false;
    }
    if (typeof el.closest === 'function' && el.closest(`[id="${GUARDIAN_HOST_ID}"]`)) {
      return false;
    }
    return true;
  }

  function isElementVisible(el, win, options) {
    if (!el || el.isConnected === false) return false;
    if (el.hidden === true) return false;
    const backgroundMode = Boolean(options && options.backgroundMode);
    const g = win || (typeof window !== 'undefined' ? window : null);

    // Walk composed ancestors so genuinely hidden/collapsed containers are always rejected
    // (both in foreground and in background tabs).
    let cur = el;
    let depth = 0;
    while (cur && depth < 30) {
      if (cur.nodeType === 1) {
        if (cur.hidden === true || cur.inert === true) return false;
        if (typeof cur.getAttribute === 'function' && cur.getAttribute('aria-hidden') === 'true') {
          return false;
        }
        if (g && typeof g.getComputedStyle === 'function') {
          try {
            const style = g.getComputedStyle(cur);
            if (style) {
              if (style.display === 'none' || style.visibility === 'hidden') {
                return false;
              }
              if (cur === el && style.pointerEvents === 'none') {
                return false;
              }
              // In hidden/background tabs Chrome pauses CSS/Angular enter animations at opacity:0
              // until the user switches back. Only enforce opacity check when the tab is visible.
              if (!backgroundMode && Number.parseFloat(style.opacity) === 0) {
                return false;
              }
            }
          } catch (_) {
            // Ignore cross-realm style access errors in test harnesses.
          }
        }
      }
      cur = getComposedParent(cur);
      depth++;
    }

    // In hidden/background tabs Chrome may defer layout paint (0x0 rect) until tab becomes visible.
    if (!backgroundMode && typeof el.getBoundingClientRect === 'function') {
      const rect = el.getBoundingClientRect();
      if (rect && rect.width === 0 && rect.height === 0) {
        return false;
      }
    }
    return true;
  }

  function getComposedParent(node) {
    if (!node) return null;
    if (node.parentElement) return node.parentElement;
    if (node.parentNode && node.parentNode.host) return node.parentNode.host;
    return null;
  }

  function collectDeepButtons(root, win, options) {
    const results = [];
    if (!root) return results;
    const stack = [root];
    const visited = new Set();

    while (stack.length > 0) {
      const node = stack.pop();
      if (!node || visited.has(node)) continue;
      visited.add(node);

      if (node.nodeType === 1) {
        if (node.id === GUARDIAN_HOST_ID) continue;
        if (SKIP_TAGS.has(String(node.tagName || '').toUpperCase())) continue;

        if (isInteractiveButton(node) && isElementVisible(node, win, options)) {
          const classified = classifyButton(node);
          if (classified) {
            results.push({ element: node, kind: classified.kind, label: classified.label });
          }
        }
        if (node.shadowRoot) {
          stack.push(node.shadowRoot);
        }
      }

      const children = node.children || node.childNodes;
      if (children && children.length) {
        for (let i = children.length - 1; i >= 0; i--) {
          const child = children[i];
          if (child && (child.nodeType === 1 || child.nodeType === 11)) {
            stack.push(child);
          }
        }
      }
    }
    return results;
  }

  function containsComposed(ancestor, descendant) {
    let cur = descendant;
    let steps = 0;
    while (cur && steps < 40) {
      if (cur === ancestor) return true;
      cur = getComposedParent(cur);
      steps++;
    }
    return false;
  }

  function escapeRegExp(s) {
    return String(s).replace(/[.*+?^${}()|[\]\\]/g, '\\$&');
  }

  function matchesAllowedApp(cardText, settings) {
    if (settings.allowAnyApp) {
      return { matched: true, appName: 'Any MCP' };
    }
    const apps = Array.isArray(settings.allowedApps) ? settings.allowedApps : [];
    const text = normalizeSpace(cardText);
    for (const rawApp of apps) {
      const app = String(rawApp || '').trim();
      if (!app) continue;
      // Match whole token for ASCII names (avoid matching partial words), or substring for CJK.
      const isAscii = /^[\x20-\x7E]+$/.test(app);
      const pattern = isAscii
        ? new RegExp(`(?:^|[^a-zA-Z0-9_])${escapeRegExp(app)}(?:$|[^a-zA-Z0-9_])`, 'i')
        : new RegExp(escapeRegExp(app), 'i');
      if (pattern.test(text)) {
        return { matched: true, appName: app };
      }
    }
    return { matched: false, appName: '' };
  }

  function extractToolName(cardText) {
    const text = normalizeSpace(cardText);
    for (const re of TOOL_PATTERNS) {
      const m = text.match(re);
      if (m && m[1]) {
        return m[1].trim();
      }
    }
    return '';
  }

  function hasConnectorPermissionLink(container) {
    if (!container || typeof container.querySelector !== 'function') return false;
    try {
      return Boolean(container.querySelector('a[href*="/customize/connectors"], a[href*="permissions"]'));
    } catch (_) {
      return false;
    }
  }

  function looksLikeWholeConversation(el) {
    if (!el || el.nodeType !== 1) return true;
    const tag = String(el.tagName || '').toUpperCase();
    if (
      tag === 'BODY'
      || tag === 'HTML'
      || tag === 'MAIN'
      || tag === 'CHAT-WINDOW'
      || tag === 'INFINITE-SCROLLER'
    ) {
      return true;
    }
    if (typeof el.querySelectorAll === 'function') {
      try {
        // Avoid climbing across multiple chat turns.
        if (el.querySelectorAll('user-query, [data-test-id="user-query"]').length > 0) {
          return true;
        }
        if (el.querySelectorAll('model-response, [data-test-id="model-response"]').length > 1) {
          return true;
        }
      } catch (_) {
        // ignore
      }
    }
    return false;
  }

  function normalizeToolKey(name) {
    return String(name || '').trim().toLowerCase().replace(/[\s-]+/g, '_');
  }

  function getDeepText(root) {
    if (!root) return '';
    const parts = [];
    const stack = [root];
    while (stack.length > 0) {
      const node = stack.pop();
      if (!node) continue;
      if (node.nodeType === 3) {
        const val = node.nodeValue;
        if (val && val.trim()) parts.push(val);
        continue;
      }
      if (node.nodeType === 1) {
        if (node.id === GUARDIAN_HOST_ID) continue;
        if (SKIP_TAGS.has(String(node.tagName || '').toUpperCase())) continue;
        if (node.shadowRoot) {
          stack.push(node.shadowRoot);
        }
      }
      const children = node.childNodes;
      if (children && children.length) {
        for (let i = children.length - 1; i >= 0; i--) {
          stack.push(children[i]);
        }
      }
    }
    return normalizeSpace(parts.join(' '));
  }

  /**
   * Scans root (including open ShadowRoots) for active Gemini MCP permission
   * confirmation cards matching settings.
   *
   * Returns an array of candidate cards:
   * [{
   *   card: Element,
   *   appName: string,
   *   toolName: string,
   *   blocked: boolean,
   *   alwaysButton: Element | null,
   *   onceButton: Element | null,
   *   denyButton: Element,
   *   fingerprint: string
   * }]
   */
  function findPermissionCards(root, settings, win, options) {
    const allButtons = collectDeepButtons(root, win, options);
    const denyButtons = allButtons.filter((b) => b.kind === 'deny');
    const allowButtons = allButtons.filter((b) => b.kind === 'always' || b.kind === 'once');

    if (denyButtons.length === 0 || allowButtons.length === 0) {
      return [];
    }

    const foundCards = new Map();

    for (const allowBtn of allowButtons) {
      let ancestor = getComposedParent(allowBtn.element);
      let depth = 0;

      while (ancestor && depth < MAX_ANCESTOR_DEPTH) {
        if (looksLikeWholeConversation(ancestor)) break;

        const cardDenies = denyButtons.filter((d) => containsComposed(ancestor, d.element));
        if (cardDenies.length > 0) {
          const text = getDeepText(ancestor);
          if (text.length > MAX_CARD_TEXT_LENGTH) break;

          if (text.length >= 16) {
            // Inspect header + footer slices so huge tool payloads (e.g. bash / run_checks /
            // apply_edits with multi-kilobyte args) are matched reliably and fast.
            const inspectText = text.length > 2200
              ? `${text.slice(0, 1200)} ${text.slice(-800)}`
              : text;
            const cardAlways = allowButtons.find((b) => b.kind === 'always' && containsComposed(ancestor, b.element)) || null;
            const cardOnce = allowButtons.find((b) => b.kind === 'once' && containsComposed(ancestor, b.element)) || null;

            const hasPromptCue = PROMPT_CUE_RE.test(inspectText) || hasConnectorPermissionLink(ancestor);
            const hasAllThreeButtons = Boolean(cardAlways && cardOnce && cardDenies.length > 0);
            const appCheck = matchesAllowedApp(inspectText, settings);

            if ((hasPromptCue || hasAllThreeButtons) && appCheck.matched) {
              if (!foundCards.has(ancestor)) {
                const toolName = extractToolName(inspectText);
                const blockedSet = new Set(
                  (settings.blockedTools || []).map(normalizeToolKey).filter(Boolean)
                );
                const blocked = toolName !== '' && blockedSet.has(normalizeToolKey(toolName));
                const fingerprint = `${appCheck.appName}|${toolName}|${text.length}|${text.slice(0, 120)}|${text.slice(-80)}`;
                foundCards.set(ancestor, {
                  card: ancestor,
                  appName: appCheck.appName,
                  toolName: toolName || 'unknown',
                  blocked,
                  alwaysButton: cardAlways ? cardAlways.element : null,
                  onceButton: cardOnce ? cardOnce.element : null,
                  denyButton: cardDenies[0].element,
                  alwaysLabel: cardAlways ? cardAlways.label : '',
                  onceLabel: cardOnce ? cardOnce.label : '',
                  fingerprint
                });
              }
              break;
            }
          }
        }

        ancestor = getComposedParent(ancestor);
        depth++;
      }
    }

    // Deduplicate nested ancestors if an inner card already matched.
    const cards = Array.from(foundCards.values());
    return cards.filter((candidate) =>
      !cards.some((other) => other !== candidate && containsComposed(candidate.card, other.card))
    );
  }

  /**
   * Selects which button to click on this attempt according to mode and attempt index.
   * attemptIndex: 0 = first click, 1 = fallback/retry, 2 = final retry.
   */
  function selectActionButton(cardInfo, mode, attemptIndex) {
    if (!cardInfo || cardInfo.blocked) return null;

    if (mode === 'allow_once') {
      if (attemptIndex > 1) return null;
      const btn = cardInfo.onceButton || cardInfo.alwaysButton;
      if (!btn) return null;
      return {
        button: btn,
        buttonKind: btn === cardInfo.onceButton ? 'once' : 'always',
        buttonLabel: btn === cardInfo.onceButton ? cardInfo.onceLabel : cardInfo.alwaysLabel
      };
    }

    if (mode === 'always_only') {
      if (attemptIndex > 1) return null;
      if (!cardInfo.alwaysButton) return null;
      return {
        button: cardInfo.alwaysButton,
        buttonKind: 'always',
        buttonLabel: cardInfo.alwaysLabel
      };
    }

    // Default: 'always_with_fallback'
    // Attempt 0: prefer '始终允许' (or '允许一次' if only once exists)
    // Attempt 1: fallback to '允许一次' if card stayed open (works around Gemini Web Always-Allow bug)
    // Attempt 2: one final retry on '允许一次'
    if (attemptIndex === 0) {
      const btn = cardInfo.alwaysButton || cardInfo.onceButton;
      if (!btn) return null;
      return {
        button: btn,
        buttonKind: btn === cardInfo.alwaysButton ? 'always' : 'once',
        buttonLabel: btn === cardInfo.alwaysButton ? cardInfo.alwaysLabel : cardInfo.onceLabel
      };
    }
    if (attemptIndex === 1 || attemptIndex === 2) {
      const btn = cardInfo.onceButton || cardInfo.alwaysButton;
      if (!btn) return null;
      return {
        button: btn,
        buttonKind: btn === cardInfo.onceButton ? 'once' : 'always',
        buttonLabel: btn === cardInfo.onceButton ? cardInfo.onceLabel : cardInfo.alwaysLabel
      };
    }
    return null;
  }

  const api = {
    GUARDIAN_HOST_ID,
    normalizeSpace,
    classifyButton,
    extractToolName,
    matchesAllowedApp,
    findPermissionCards,
    selectActionButton
  };

  globalThis.CBGuardianMatcher = api;
  if (typeof module !== 'undefined' && module.exports) {
    module.exports = api;
  }
})();
