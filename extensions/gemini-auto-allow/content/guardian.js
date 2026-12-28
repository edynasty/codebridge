/* global chrome, CBGuardianConfig, CBGuardianMatcher */
(() => {
  if (globalThis.__CB_GEMINI_GUARDIAN_ACTIVE__) return;
  globalThis.__CB_GEMINI_GUARDIAN_ACTIVE__ = true;

  const { DEFAULT_SETTINGS, STORAGE_KEYS, normalizeSettings } = CBGuardianConfig;
  const { GUARDIAN_HOST_ID, findPermissionCards, selectActionButton } = CBGuardianMatcher;

  let settings = { ...DEFAULT_SETTINGS };
  let pollTimer = null;
  let debounceTimer = null;
  let fgSettleTimer = null;
  let rootObserver = null;
  let bgScanQueued = false;
  let bgChannel = null;
  let unfreezeLockRelease = null;
  let tornDown = false;
  let pendingSwVerifyUntil = 0;
  const observedRoots = new WeakSet();
  const cardStates = new WeakMap();
  const recentFingerprints = new Map(); // fingerprint -> lastClickTimestamp

  const OBSERVER_CONFIG = Object.freeze({
    childList: true,
    subtree: true,
    characterData: true,
    attributes: true,
    attributeFilter: ['disabled', 'aria-disabled', 'hidden', 'inert', 'aria-hidden', 'class', 'style']
  });

  function isContextValid() {
    try {
      return !tornDown && Boolean(chrome && chrome.runtime && chrome.runtime.id);
    } catch (_) {
      return false;
    }
  }

  function isTabHidden() {
    return Boolean(document.hidden || (typeof document.visibilityState === 'string' && document.visibilityState !== 'visible'));
  }

  function syncUnfreezeLock() {
    const shouldHold = Boolean(isContextValid() && settings.enabled && settings.backgroundWatchdog);
    if (!shouldHold) {
      if (unfreezeLockRelease) {
        const rel = unfreezeLockRelease;
        unfreezeLockRelease = null;
        try { rel(); } catch (_) { /* ignore */ }
      }
      return;
    }
    if (unfreezeLockRelease) return;
    if (!navigator.locks || typeof navigator.locks.request !== 'function') return;
    try {
      // Holding a zero-CPU Web Lock keeps Chromium Energy Saver from freezing
      // an open Gemini tab's event loop while MCP tool calls are running in background.
      navigator.locks.request('cb-gemini-guardian-unfreeze', { ifAvailable: true }, (lock) => {
        if (!lock) return;
        return new Promise((resolve) => {
          unfreezeLockRelease = resolve;
          if (!isContextValid() || !settings.enabled || !settings.backgroundWatchdog) {
            unfreezeLockRelease = null;
            resolve();
          }
        });
      }).catch(() => {
        // Ignore if lock API is unavailable in this frame.
      });
    } catch (_) {
      // Ignore safely.
    }
  }

  function teardown() {
    if (tornDown) return;
    tornDown = true;
    if (pollTimer) {
      clearInterval(pollTimer);
      pollTimer = null;
    }
    if (debounceTimer) {
      clearTimeout(debounceTimer);
      debounceTimer = null;
    }
    if (fgSettleTimer) {
      clearTimeout(fgSettleTimer);
      fgSettleTimer = null;
    }
    if (rootObserver) {
      try { rootObserver.disconnect(); } catch (_) { /* ignore */ }
      rootObserver = null;
    }
    if (bgChannel) {
      try {
        bgChannel.port1.onmessage = null;
        bgChannel.port1.close();
        bgChannel.port2.close();
      } catch (_) { /* ignore */ }
      bgChannel = null;
    }
    syncUnfreezeLock();
    globalThis.__CB_GEMINI_GUARDIAN_ACTIVE__ = false;
  }

  function scheduleVerifyCheck(delayMs, reason) {
    if (!isContextValid()) {
      teardown();
      return;
    }
    const clampedDelay = Math.max(250, Math.round(delayMs));
    const now = Date.now();
    const targetAt = now + clampedDelay;
    if (isTabHidden()) {
      // Deduplicate SW verify timers during rapid mutations so we never spam messages.
      // Low-priority mutation settle checks fire at most once per window; post-click /
      // retry checks may extend the window when needed.
      const shouldSendSwVerify = reason === 'bg_mutation_settle'
        ? now >= pendingSwVerifyUntil
        : (targetAt > pendingSwVerifyUntil + 120 || now >= pendingSwVerifyUntil);
      if (shouldSendSwVerify) {
        pendingSwVerifyUntil = targetAt;
        // Delegate follow-up verification to the MV3 Service Worker so Chrome's
        // background-tab timer clamping (up to 60s) never delays retries or fallbacks.
        try {
          chrome.runtime.sendMessage({
            type: 'GUARDIAN_SCHEDULE_VERIFY',
            delayMs: clampedDelay,
            reason
          }).catch(() => {});
        } catch (_) {
          // Fallback below if messaging fails.
        }
      }
    }
    setTimeout(() => scanNow(reason, { immediate: isTabHidden() }), clampedDelay);
  }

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
      if (typeof button.focus === 'function') {
        button.focus({ preventScroll: true });
      }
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
          rootObserver.observe(node.shadowRoot, OBSERVER_CONFIG);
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

  function processCard(cardInfo, opts = {}) {
    const now = Date.now();
    const hidden = isTabHidden();
    const immediate = Boolean(opts.immediate || hidden);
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

    // On foreground tabs, wait settle delay on first sight so Angular finishes attaching
    // listeners and the card is briefly visible. On hidden/background tabs, MessageChannel
    // already yielded a macrotask after Angular's render tick, so skip throttled setTimeout
    // gating and click right away.
    if (state.attempts === 0) {
      if (!immediate) {
        const waitMs = settings.clickDelayMs - (now - state.firstSeenAt);
        if (waitMs > 0) {
          scheduleVerifyCheck(waitMs + 20, 'settle');
          return false;
        }
      }
      // Guard against Angular replacing DOM node with identical card right after click.
      const lastFpClick = recentFingerprints.get(cardInfo.fingerprint) || 0;
      const fpWaitMs = settings.fallbackDelayMs - (now - lastFpClick);
      if (fpWaitMs > 0) {
        scheduleVerifyCheck(fpWaitMs + 40, 'fp_cooldown');
        return false;
      }
    } else {
      const cooldown = state.attempts === 1 ? settings.fallbackDelayMs : Math.max(settings.fallbackDelayMs + 600, 1800);
      const waitMs = cooldown - (now - state.lastClickAt);
      if (waitMs > 0) {
        scheduleVerifyCheck(waitMs + 40, 'retry_check');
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

    // Schedule an unthrottled verification check: if the card stayed open, fallback/retry kicks in.
    scheduleVerifyCheck(settings.fallbackDelayMs + 80, 'post_click_verify');
    return true;
  }

  function scanNow(_source = 'scan', opts = {}) {
    if (!isContextValid()) {
      teardown();
      return { found: 0, clicked: 0 };
    }
    if (!settings.enabled) return { found: 0, clicked: 0 };
    const root = document.body || document.documentElement;
    if (!root) return { found: 0, clicked: 0 };

    const hidden = isTabHidden();
    observeShadowRoots(root);
    const cards = findPermissionCards(root, settings, window, { backgroundMode: hidden });
    let clicked = 0;
    for (const cardInfo of cards) {
      if (processCard(cardInfo, opts)) {
        clicked++;
      }
    }
    return { found: cards.length, clicked };
  }

  function ensureBgChannel() {
    if (bgChannel) return bgChannel;
    if (typeof MessageChannel !== 'function') return null;
    bgChannel = new MessageChannel();
    bgChannel.port1.onmessage = () => {
      bgScanQueued = false;
      if (!isContextValid()) {
        teardown();
        return;
      }
      if (settings.enabled) {
        const res = scanNow('mutation_bg', { immediate: true });
        // Angular Ivy hydrates text nodes / button bindings across ticks; if a
        // hidden-tab mutation yielded no card yet, schedule one unthrottled SW
        // follow-up so we never stall until Chrome's 30-60s background wake-up.
        if (res.found === 0 && isTabHidden()) {
          scheduleVerifyCheck(450, 'bg_mutation_settle');
        }
      }
    };
    return bgChannel;
  }

  function scheduleScan() {
    if (!isContextValid()) {
      teardown();
      return;
    }
    if (!settings.enabled) return;
    if (isTabHidden()) {
      // Avoid setTimeout in background tabs (Chrome clamps timers to 1s–60s).
      // MessageChannel yields one macrotask without timer clamping so Angular
      // finishes attaching click listeners and we click immediately.
      const ch = ensureBgChannel();
      if (ch) {
        if (!bgScanQueued) {
          bgScanQueued = true;
          ch.port2.postMessage(null);
        }
        return;
      }
      Promise.resolve().then(() => {
        if (settings.enabled && isContextValid()) {
          const res = scanNow('mutation_bg', { immediate: true });
          if (res.found === 0 && isTabHidden()) {
            scheduleVerifyCheck(450, 'bg_mutation_settle');
          }
        }
      });
      return;
    }
    if (debounceTimer) return;
    debounceTimer = setTimeout(() => {
      debounceTimer = null;
      const res = scanNow('mutation');
      // Catch cards whose CSS enter animation was briefly at opacity:0 during the
      // initial mutation scan instead of waiting for the next pollIntervalMs tick.
      if (res.found === 0 && !fgSettleTimer && settings.enabled && isContextValid() && !isTabHidden()) {
        fgSettleTimer = setTimeout(() => {
          fgSettleTimer = null;
          scanNow('fg_mutation_settle');
        }, 380);
      }
    }, 120);
  }

  function restartPolling() {
    if (pollTimer) {
      clearInterval(pollTimer);
      pollTimer = null;
    }
    if (settings.enabled && isContextValid()) {
      pollTimer = setInterval(() => scanNow('poll'), settings.pollIntervalMs);
    }
  }

  function startObserver() {
    if (rootObserver || !document.documentElement) return;
    rootObserver = new MutationObserver(() => {
      scheduleScan();
    });
    observedRoots.add(document.documentElement);
    rootObserver.observe(document.documentElement, OBSERVER_CONFIG);
  }

  async function init() {
    if (!isContextValid()) return;
    const data = await chrome.storage.local.get(STORAGE_KEYS.SETTINGS);
    settings = normalizeSettings(data[STORAGE_KEYS.SETTINGS]);
    startObserver();
    restartPolling();
    syncUnfreezeLock();
    scanNow('init', { immediate: isTabHidden() });
  }

  chrome.storage.onChanged.addListener((changes, areaName) => {
    if (!isContextValid()) {
      teardown();
      return;
    }
    if (areaName !== 'local' || !changes[STORAGE_KEYS.SETTINGS]) return;
    settings = normalizeSettings(changes[STORAGE_KEYS.SETTINGS].newValue);
    restartPolling();
    syncUnfreezeLock();
    if (settings.enabled) {
      scanNow('settings_changed', { immediate: isTabHidden() });
    }
  });

  document.addEventListener('visibilitychange', () => {
    if (!isContextValid()) {
      teardown();
      return;
    }
    if (!settings.enabled) return;
    if (isTabHidden()) {
      // Catch any card rendered right as the user switched away, and notify the SW
      // to protect this tab & run a short unthrottled background pulse.
      scanNow('visibility_hidden', { immediate: true });
      try {
        chrome.runtime.sendMessage({ type: 'GUARDIAN_TAB_HIDDEN' }).catch(() => {});
      } catch (_) {
        // ignore
      }
    } else {
      scanNow('visibility_visible');
    }
  });

  window.addEventListener('focus', () => {
    if (settings.enabled && isContextValid()) {
      scanNow('focus');
    }
  });

  chrome.runtime.onMessage.addListener((message, _sender, sendResponse) => {
    if (!isContextValid()) {
      teardown();
      return;
    }
    if (!message || typeof message.type !== 'string') return;
    if (message.type === 'GUARDIAN_SCAN_NOW') {
      const res = scanNow(message.source || 'message', { immediate: Boolean(message.immediate) });
      sendResponse({ ok: true, enabled: settings.enabled, ...res });
      return;
    }
    if (message.type === 'GUARDIAN_PING') {
      sendResponse({ ok: true, enabled: settings.enabled, url: location.href, hidden: isTabHidden() });
    }
  });

  init();
})();
