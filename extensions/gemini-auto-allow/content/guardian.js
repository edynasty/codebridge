/* global chrome, CBGuardianConfig, CBGuardianMatcher */
(() => {
  if (globalThis.__CB_GEMINI_GUARDIAN_ACTIVE__) return;
  globalThis.__CB_GEMINI_GUARDIAN_ACTIVE__ = true;

  const { DEFAULT_SETTINGS, STORAGE_KEYS, normalizeSettings } = CBGuardianConfig;
  const { GUARDIAN_HOST_ID, findPermissionCards, selectActionButton } = CBGuardianMatcher;

  let settings = { ...DEFAULT_SETTINGS };
  let pollTimer = null;
  let debounceTimer = null;
  let rootObserver = null;
  const observedRoots = new WeakSet();
  const cardStates = new WeakMap();
  const recentFingerprints = new Map(); // fingerprint -> lastClickTimestamp

  // ---------------------------------------------------------------------------
  // Non-intrusive accessible toast rendered inside isolated Shadow DOM
  // ---------------------------------------------------------------------------
  let toastContainer = null;
  let toastLiveRegion = null;

  function ensureToastHost() {
    if (toastContainer && toastContainer.isConnected) return toastContainer;
    if (!document.body) return null;

    let host = document.getElementById(GUARDIAN_HOST_ID);
    if (!host) {
      host = document.createElement('div');
      host.id = GUARDIAN_HOST_ID;
      host.style.cssText = 'position:fixed;inset:auto 16px 16px auto;z-index:2147483647;pointer-events:none;';
      document.body.appendChild(host);
    }

    const shadow = host.shadowRoot || host.attachShadow({ mode: 'open' });
    shadow.innerHTML = '';

    const style = document.createElement('style');
    style.textContent = `
      :host {
        color-scheme: light dark;
        font-family: -apple-system, BlinkMacSystemFont, "SF Pro Text", "Segoe UI", system-ui, sans-serif;
      }
      .stack {
        position: fixed;
        inset: auto 16px 16px auto;
        margin: 0;
        padding: 0;
        border: 0;
        background: transparent;
        overflow: visible;
        display: flex;
        flex-direction: column;
        gap: 8px;
        align-items: flex-end;
        max-width: min(340px, calc(100vw - 32px));
        pointer-events: none;
      }
      .stack[popover]:not(:popover-open) {
        display: none;
      }
      .sr-only {
        position: absolute;
        width: 1px;
        height: 1px;
        overflow: hidden;
        clip-path: inset(50%);
        white-space: nowrap;
      }
      .toast {
        position: static;
        inset: auto;
        margin: 0;
        border: 1px solid rgba(20, 184, 166, 0.35);
        border-radius: 10px;
        padding: 9px 12px;
        background: rgba(15, 23, 34, 0.94);
        color: #f1f5f9;
        box-shadow: 0 10px 28px rgba(0, 0, 0, 0.32);
        backdrop-filter: blur(10px);
        display: flex;
        align-items: center;
        gap: 9px;
        font-size: 12.5px;
        line-height: 1.4;
        pointer-events: auto;
        opacity: 1;
        transform: translateY(0);
        transition: opacity 180ms ease, transform 180ms ease;
        transition-behavior: allow-discrete;
      }
      .toast[data-tone="blocked"] {
        border-color: rgba(245, 158, 11, 0.45);
      }
      .dot {
        width: 8px;
        height: 8px;
        border-radius: 999px;
        flex: none;
        background: #14b8a6;
      }
      .toast[data-tone="blocked"] .dot {
        background: #f59e0b;
      }
      .msg {
        flex: 1 1 auto;
        word-break: break-word;
      }
      .close {
        all: unset;
        cursor: pointer;
        color: #94a3b8;
        font-size: 14px;
        line-height: 1;
        padding: 2px 4px;
        border-radius: 4px;
      }
      .close:hover {
        color: #f8fafc;
        background: rgba(255, 255, 255, 0.08);
      }
      .close:focus-visible {
        outline: 2px solid #2dd4bf;
        outline-offset: 2px;
      }
      @media (prefers-reduced-motion: reduce) {
        .toast {
          transition: none;
        }
      }
    `;

    const region = document.createElement('div');
    region.className = 'stack';
    region.setAttribute('role', 'region');
    region.setAttribute('aria-label', 'CodeBridge Guardian 通知');
    if ('popover' in HTMLElement.prototype) {
      region.setAttribute('popover', 'manual');
    }

    const live = document.createElement('div');
    live.className = 'sr-only';
    live.setAttribute('aria-live', 'polite');

    shadow.appendChild(style);
    shadow.appendChild(live);
    shadow.appendChild(region);

    toastContainer = region;
    toastLiveRegion = live;
    return toastContainer;
  }

  function showToast(message, tone = 'approved') {
    if (!settings.showToast) return;
    const stack = ensureToastHost();
    if (!stack) return;

    // Limit concurrent toasts to 3 so rapid tool approvals never clutter the screen.
    while (stack.children.length >= 3) {
      stack.firstElementChild?.remove();
    }

    const toast = document.createElement('div');
    toast.className = 'toast';
    toast.dataset.tone = tone;
    toast.id = `cb-toast-${Date.now()}-${Math.random().toString(36).slice(2, 6)}`;

    const dot = document.createElement('span');
    dot.className = 'dot';
    dot.setAttribute('aria-hidden', 'true');

    const msg = document.createElement('span');
    msg.className = 'msg';
    msg.textContent = message;

    const closeBtn = document.createElement('button');
    closeBtn.type = 'button';
    closeBtn.className = 'close';
    closeBtn.setAttribute('aria-label', '关闭通知');
    closeBtn.textContent = '×';

    toast.appendChild(dot);
    toast.appendChild(msg);
    toast.appendChild(closeBtn);
    stack.appendChild(toast);

    if (typeof stack.showPopover === 'function') {
      try {
        if (!stack.matches(':popover-open')) {
          stack.showPopover();
        }
      } catch (_) {
        // Fallback to normal fixed positioning if showPopover is unavailable.
      }
    }

    if (typeof document.ariaNotify === 'function') {
      try {
        document.ariaNotify(message);
      } catch (_) {
        // Fallback handled below.
      }
    } else if (toastLiveRegion) {
      toastLiveRegion.textContent = message;
    }

    let timer = null;
    const dismiss = () => {
      if (timer) clearTimeout(timer);
      toast.remove();
      if (stack.children.length === 0 && typeof stack.hidePopover === 'function') {
        try {
          if (stack.matches(':popover-open')) {
            stack.hidePopover();
          }
        } catch (_) {
          // ignore
        }
      }
    };
    const armTimer = () => {
      if (timer) clearTimeout(timer);
      timer = setTimeout(() => {
        if (toast.matches(':hover') || toast.contains(toast.getRootNode().activeElement)) {
          armTimer();
          return;
        }
        dismiss();
      }, 3200);
    };

    closeBtn.addEventListener('click', dismiss);
    toast.addEventListener('mouseenter', () => { if (timer) clearTimeout(timer); });
    toast.addEventListener('mouseleave', armTimer);
    toast.addEventListener('focusin', () => { if (timer) clearTimeout(timer); });
    toast.addEventListener('focusout', armTimer);
    armTimer();
  }

  // ---------------------------------------------------------------------------
  // Angular / Material / Shadow DOM compatible click dispatch
  // ---------------------------------------------------------------------------
  function dispatchTrustedLikeClick(button) {
    if (!button || !button.isConnected) return false;
    const rect = typeof button.getBoundingClientRect === 'function'
      ? button.getBoundingClientRect()
      : { left: 0, top: 0, width: 10, height: 10 };
    const clientX = Math.round(rect.left + rect.width / 2);
    const clientY = Math.round(rect.top + rect.height / 2);

    const commonMouse = {
      bubbles: true,
      cancelable: true,
      composed: true,
      view: window,
      button: 0,
      buttons: 1,
      clientX,
      clientY
    };

    try {
      if (typeof PointerEvent === 'function') {
        button.dispatchEvent(new PointerEvent('pointerdown', { ...commonMouse, isPrimary: true, pointerId: 1 }));
      }
      button.dispatchEvent(new MouseEvent('mousedown', commonMouse));
      if (typeof PointerEvent === 'function') {
        button.dispatchEvent(new PointerEvent('pointerup', { ...commonMouse, buttons: 0, isPrimary: true, pointerId: 1 }));
      }
      button.dispatchEvent(new MouseEvent('mouseup', { ...commonMouse, buttons: 0 }));
    } catch (_) {
      // Proceed to native click even if synthetic pointer events fail.
    }

    button.click();
    return true;
  }

  // ---------------------------------------------------------------------------
  // Shadow DOM MutationObserver propagation
  // ---------------------------------------------------------------------------
  function observeShadowRoots(root) {
    if (!root || !rootObserver) return;
    const stack = [root];
    while (stack.length > 0) {
      const node = stack.pop();
      if (!node || node.nodeType !== 1) continue;
      if (node.id === GUARDIAN_HOST_ID) continue;
      if (node.shadowRoot && !observedRoots.has(node.shadowRoot)) {
        observedRoots.add(node.shadowRoot);
        try {
          rootObserver.observe(node.shadowRoot, {
            childList: true,
            subtree: true,
            attributes: true,
            attributeFilter: ['disabled', 'aria-disabled', 'hidden', 'class']
          });
        } catch (_) {
          // ignore
        }
        stack.push(node.shadowRoot);
      }
      const children = node.children;
      if (children && children.length) {
        for (let i = 0; i < children.length; i++) {
          stack.push(children[i]);
        }
      }
    }
  }

  function pruneRecentFingerprints(now) {
    for (const [fp, ts] of recentFingerprints.entries()) {
      if (now - ts > 8000) {
        recentFingerprints.delete(fp);
      }
    }
  }

  async function reportEvent(event) {
    try {
      await chrome.runtime.sendMessage({ type: 'GUARDIAN_EVENT', event });
    } catch (_) {
      // Service worker may have reloaded; ignore cleanly.
    }
  }

  function processCard(cardInfo) {
    const now = Date.now();
    pruneRecentFingerprints(now);

    let state = cardStates.get(cardInfo.card);
    if (!state) {
      state = {
        firstSeenAt: now,
        attempts: 0,
        lastClickAt: 0,
        blockedReported: false,
        exhausted: false
      };
      cardStates.set(cardInfo.card, state);
    }

    if (cardInfo.blocked) {
      if (!state.blockedReported) {
        state.blockedReported = true;
        showToast(`已跳过拦截工具: ${cardInfo.toolName}`, 'blocked');
        reportEvent({
          kind: 'blocked',
          appName: cardInfo.appName,
          toolName: cardInfo.toolName,
          buttonLabel: '跳过（黑名单）',
          buttonKind: 'blocked',
          attempt: 0
        });
      }
      return false;
    }

    if (state.exhausted) return false;

    // Wait settle delay on first sight so Angular finishes attaching listeners.
    if (state.attempts === 0) {
      const waitMs = settings.clickDelayMs - (now - state.firstSeenAt);
      if (waitMs > 0) {
        setTimeout(() => scanNow('settle'), waitMs + 20);
        return false;
      }
      // Guard against Angular replacing DOM node with identical card right after click.
      const lastFpClick = recentFingerprints.get(cardInfo.fingerprint) || 0;
      if (now - lastFpClick < settings.fallbackDelayMs) {
        return false;
      }
    } else {
      const cooldown = state.attempts === 1 ? settings.fallbackDelayMs : Math.max(settings.fallbackDelayMs + 600, 1800);
      const waitMs = cooldown - (now - state.lastClickAt);
      if (waitMs > 0) {
        setTimeout(() => scanNow('retry_check'), waitMs + 40);
        return false;
      }
    }

    const action = selectActionButton(cardInfo, settings.mode, state.attempts);
    if (!action || !action.button) {
      state.exhausted = true;
      return false;
    }

    state.attempts += 1;
    state.lastClickAt = now;
    recentFingerprints.set(cardInfo.fingerprint, now);

    const clicked = dispatchTrustedLikeClick(action.button);
    if (!clicked) return false;

    const toolDisplay = cardInfo.toolName && cardInfo.toolName !== 'unknown'
      ? `"${cardInfo.toolName}"`
      : cardInfo.appName;
    const suffix = state.attempts > 1 ? '（回退重试）' : '';
    showToast(`CodeBridge Guardian: 已点击「${action.buttonLabel}」· ${toolDisplay}${suffix}`, 'approved');

    reportEvent({
      kind: 'approved',
      appName: cardInfo.appName,
      toolName: cardInfo.toolName,
      buttonLabel: action.buttonLabel,
      buttonKind: action.buttonKind,
      attempt: state.attempts
    });

    // Schedule a verification check: if the card did not dismiss, fallback/retry kicks in.
    setTimeout(() => scanNow('post_click_verify'), settings.fallbackDelayMs + 80);
    return true;
  }

  function scanNow() {
    if (!settings.enabled) return { found: 0, clicked: 0 };
    const root = document.body || document.documentElement;
    if (!root) return { found: 0, clicked: 0 };

    observeShadowRoots(root);
    const cards = findPermissionCards(root, settings, window);
    let clicked = 0;
    for (const cardInfo of cards) {
      if (processCard(cardInfo)) {
        clicked++;
      }
    }
    return { found: cards.length, clicked };
  }

  function scheduleScan() {
    if (!settings.enabled) return;
    if (debounceTimer) return;
    debounceTimer = setTimeout(() => {
      debounceTimer = null;
      scanNow('mutation');
    }, 120);
  }

  function restartPolling() {
    if (pollTimer) {
      clearInterval(pollTimer);
      pollTimer = null;
    }
    if (settings.enabled) {
      pollTimer = setInterval(() => scanNow('poll'), settings.pollIntervalMs);
    }
  }

  function startObserver() {
    if (rootObserver || !document.documentElement) return;
    rootObserver = new MutationObserver(() => {
      scheduleScan();
    });
    observedRoots.add(document.documentElement);
    rootObserver.observe(document.documentElement, {
      childList: true,
      subtree: true,
      attributes: true,
      attributeFilter: ['disabled', 'aria-disabled', 'hidden', 'class']
    });
  }

  async function init() {
    const data = await chrome.storage.local.get(STORAGE_KEYS.SETTINGS);
    settings = normalizeSettings(data[STORAGE_KEYS.SETTINGS]);
    startObserver();
    restartPolling();
    scanNow('init');
  }

  chrome.storage.onChanged.addListener((changes, areaName) => {
    if (areaName !== 'local' || !changes[STORAGE_KEYS.SETTINGS]) return;
    settings = normalizeSettings(changes[STORAGE_KEYS.SETTINGS].newValue);
    restartPolling();
    if (settings.enabled) {
      scanNow('settings_changed');
    }
  });

  document.addEventListener('visibilitychange', () => {
    if (!document.hidden && settings.enabled) {
      scanNow('visibility');
    }
  });

  window.addEventListener('focus', () => {
    if (settings.enabled) {
      scanNow('focus');
    }
  });

  chrome.runtime.onMessage.addListener((message, _sender, sendResponse) => {
    if (!message || typeof message.type !== 'string') return;
    if (message.type === 'GUARDIAN_SCAN_NOW') {
      const res = scanNow(message.source || 'message');
      sendResponse({ ok: true, enabled: settings.enabled, ...res });
      return;
    }
    if (message.type === 'GUARDIAN_PING') {
      sendResponse({ ok: true, enabled: settings.enabled, url: location.href });
    }
  });

  init();
})();
