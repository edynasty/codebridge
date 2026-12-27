/* global chrome, importScripts, CBGuardianConfig */
importScripts('../shared/config.js');

const { DEFAULT_SETTINGS, STORAGE_KEYS, MAX_LOG_ENTRIES, normalizeSettings } = CBGuardianConfig;
const WATCHDOG_ALARM = 'cb-guardian-watchdog';
const CONTENT_SCRIPT_FILES = ['shared/config.js', 'shared/matcher.js', 'content/guardian.js'];

function todayKey() {
  const now = new Date();
  const y = now.getFullYear();
  const m = String(now.getMonth() + 1).padStart(2, '0');
  const d = String(now.getDate()).padStart(2, '0');
  return `${y}-${m}-${d}`;
}

async function getSettings() {
  const data = await chrome.storage.local.get(STORAGE_KEYS.SETTINGS);
  return normalizeSettings(data[STORAGE_KEYS.SETTINGS]);
}

async function getStats() {
  const data = await chrome.storage.local.get(STORAGE_KEYS.STATS);
  const raw = data[STORAGE_KEYS.STATS] || {};
  const today = todayKey();
  return {
    totalApproved: Number(raw.totalApproved) || 0,
    todayDate: raw.todayDate === today ? today : today,
    todayApproved: raw.todayDate === today ? (Number(raw.todayApproved) || 0) : 0,
    todayBlocked: raw.todayDate === today ? (Number(raw.todayBlocked) || 0) : 0,
    lastApprovedAt: raw.lastApprovedAt || ''
  };
}

async function updateBadge(settingsOverride, statsOverride) {
  const settings = settingsOverride || (await getSettings());
  const stats = statsOverride || (await getStats());

  if (!settings.enabled) {
    await chrome.action.setBadgeText({ text: 'OFF' });
    await chrome.action.setBadgeBackgroundColor({ color: '#64748b' });
    return;
  }

  const label = stats.todayApproved > 0
    ? (stats.todayApproved > 99 ? '99+' : String(stats.todayApproved))
    : 'ON';
  await chrome.action.setBadgeText({ text: label });
  await chrome.action.setBadgeBackgroundColor({ color: '#0d9488' });
}

async function syncWatchdogAlarm(settingsOverride) {
  const settings = settingsOverride || (await getSettings());
  if (settings.enabled && settings.backgroundWatchdog) {
    await chrome.alarms.create(WATCHDOG_ALARM, { periodInMinutes: 0.5 });
  } else {
    await chrome.alarms.clear(WATCHDOG_ALARM);
  }
}

async function syncTabDiscardProtection(settingsOverride) {
  const settings = settingsOverride || (await getSettings());
  const shouldProtect = Boolean(settings.enabled && settings.backgroundWatchdog);
  try {
    const tabs = await chrome.tabs.query({ url: 'https://gemini.google.com/*' });
    for (const tab of tabs) {
      if (!tab.id || tab.discarded) continue;
      // Keep Chrome Memory Saver from discarding active Gemini tabs while Guardian watches them.
      if (tab.autoDiscardable === shouldProtect) {
        try {
          await chrome.tabs.update(tab.id, { autoDiscardable: !shouldProtect });
        } catch (_) {
          // Tab may have closed mid-iteration.
        }
      }
    }
  } catch (_) {
    // Ignore safely.
  }
}

async function scanTabWithAutoInject(tabId, source, immediate = true) {
  if (!tabId) return false;
  try {
    await chrome.tabs.sendMessage(tabId, {
      type: 'GUARDIAN_SCAN_NOW',
      source,
      immediate: Boolean(immediate)
    });
    return true;
  } catch (_) {
    // Tab may have been open before extension install/reload — inject content scripts automatically.
    if (!chrome.scripting || typeof chrome.scripting.executeScript !== 'function') {
      return false;
    }
    try {
      await chrome.scripting.executeScript({
        target: { tabId },
        files: CONTENT_SCRIPT_FILES
      });
      await chrome.tabs.sendMessage(tabId, {
        type: 'GUARDIAN_SCAN_NOW',
        source: `${source}_injected`,
        immediate: Boolean(immediate)
      });
      return true;
    } catch (_) {
      return false;
    }
  }
}

async function pingGeminiTabs(source = 'watchdog') {
  const settings = await getSettings();
  await syncTabDiscardProtection(settings);
  if (!settings.enabled) return { pinged: 0 };

  const tabs = await chrome.tabs.query({ url: 'https://gemini.google.com/*' });
  let pinged = 0;
  for (const tab of tabs) {
    if (!tab.id || tab.discarded) continue;
    const ok = await scanTabWithAutoInject(tab.id, source, !tab.active);
    if (ok) pinged++;
  }
  return { pinged };
}

async function recordGuardianEvent(event, sender) {
  const stats = await getStats();
  const data = await chrome.storage.local.get(STORAGE_KEYS.LOG);
  const log = Array.isArray(data[STORAGE_KEYS.LOG]) ? data[STORAGE_KEYS.LOG] : [];

  const entry = {
    id: `${Date.now()}-${Math.random().toString(36).slice(2, 8)}`,
    at: new Date().toISOString(),
    kind: event.kind === 'blocked' ? 'blocked' : 'approved',
    appName: String(event.appName || 'CodeBridge'),
    toolName: String(event.toolName || 'unknown'),
    buttonLabel: String(event.buttonLabel || ''),
    buttonKind: String(event.buttonKind || ''),
    attempt: Number(event.attempt) || 1,
    tabTitle: sender?.tab?.title ? String(sender.tab.title).slice(0, 80) : '',
    tabId: sender?.tab?.id || null
  };

  if (entry.kind === 'approved') {
    stats.totalApproved += 1;
    stats.todayApproved += 1;
    stats.lastApprovedAt = entry.at;
  } else {
    stats.todayBlocked += 1;
  }

  const nextLog = [entry, ...log].slice(0, MAX_LOG_ENTRIES);
  await chrome.storage.local.set({
    [STORAGE_KEYS.LOG]: nextLog,
    [STORAGE_KEYS.STATS]: stats
  });
  await updateBadge(null, stats);
  return { entry, stats };
}

// Register ALL listeners synchronously at top level (MV3 requirement).
chrome.runtime.onInstalled.addListener(async (details) => {
  const existing = await chrome.storage.local.get(STORAGE_KEYS.SETTINGS);
  const settings = existing[STORAGE_KEYS.SETTINGS]
    ? normalizeSettings(existing[STORAGE_KEYS.SETTINGS])
    : { ...DEFAULT_SETTINGS };
  if (details.reason === 'install' || !existing[STORAGE_KEYS.SETTINGS]) {
    await chrome.storage.local.set({ [STORAGE_KEYS.SETTINGS]: settings });
  }
  await syncWatchdogAlarm(settings);
  await updateBadge(settings);
  await pingGeminiTabs('installed');
});

chrome.runtime.onStartup.addListener(async () => {
  const settings = await getSettings();
  await syncWatchdogAlarm(settings);
  await updateBadge(settings);
  await pingGeminiTabs('startup');
});

chrome.storage.onChanged.addListener(async (changes, areaName) => {
  if (areaName !== 'local') return;
  if (changes[STORAGE_KEYS.SETTINGS]) {
    const next = normalizeSettings(changes[STORAGE_KEYS.SETTINGS].newValue);
    await syncWatchdogAlarm(next);
    await syncTabDiscardProtection(next);
    await updateBadge(next);
  }
});

chrome.alarms.onAlarm.addListener(async (alarm) => {
  if (alarm.name !== WATCHDOG_ALARM) return;
  await updateBadge();
  await pingGeminiTabs('watchdog');
});

chrome.tabs.onUpdated.addListener(async (tabId, changeInfo, tab) => {
  if (changeInfo.status !== 'complete') return;
  if (!tab?.url || !tab.url.startsWith('https://gemini.google.com/')) return;
  const settings = await getSettings();
  if (!settings.enabled) return;
  if (settings.backgroundWatchdog && tab.autoDiscardable !== false) {
    try {
      await chrome.tabs.update(tabId, { autoDiscardable: false });
    } catch (_) {
      // ignore
    }
  }
  await scanTabWithAutoInject(tabId, 'tab_complete', !tab.active);
});

chrome.tabs.onActivated.addListener(async () => {
  const settings = await getSettings();
  if (!settings.enabled || !settings.backgroundWatchdog) return;
  // When the user switches tabs, protect and ping any background Gemini tabs.
  await pingGeminiTabs('tab_switched');
});

chrome.runtime.onMessage.addListener((message, sender, sendResponse) => {
  (async () => {
    if (!message || typeof message.type !== 'string') {
      sendResponse({ ok: false, error: 'invalid_message' });
      return;
    }

    switch (message.type) {
      case 'GUARDIAN_EVENT': {
        const res = await recordGuardianEvent(message.event || {}, sender);
        sendResponse({ ok: true, ...res });
        return;
      }
      case 'GUARDIAN_GET_STATE': {
        const [settings, stats, logWrap] = await Promise.all([
          getSettings(),
          getStats(),
          chrome.storage.local.get(STORAGE_KEYS.LOG)
        ]);
        const log = Array.isArray(logWrap[STORAGE_KEYS.LOG]) ? logWrap[STORAGE_KEYS.LOG] : [];
        sendResponse({ ok: true, settings, stats, log });
        return;
      }
      case 'GUARDIAN_SAVE_SETTINGS': {
        const next = normalizeSettings(message.settings);
        await chrome.storage.local.set({ [STORAGE_KEYS.SETTINGS]: next });
        await syncWatchdogAlarm(next);
        await updateBadge(next);
        sendResponse({ ok: true, settings: next });
        return;
      }
      case 'GUARDIAN_CLEAR_LOG': {
        await chrome.storage.local.set({ [STORAGE_KEYS.LOG]: [] });
        sendResponse({ ok: true });
        return;
      }
      case 'GUARDIAN_TAB_HIDDEN': {
        const tabId = sender?.tab?.id;
        const current = await getSettings();
        await syncTabDiscardProtection(current);
        if (tabId && current.enabled && current.backgroundWatchdog) {
          // Run a short unthrottled pulse right after the user leaves the tab so any
          // tool call arriving in the next ~22s is guaranteed to be caught promptly.
          for (const delay of [2000, 5000, 9000, 15000, 22000]) {
            setTimeout(async () => {
              const latest = await getSettings();
              if (!latest.enabled || !latest.backgroundWatchdog) return;
              try {
                const tab = await chrome.tabs.get(tabId);
                if (!tab || tab.discarded || tab.active) return;
                await scanTabWithAutoInject(tabId, 'sw_hidden_pulse', true);
              } catch (_) {
                // Tab closed; ignore.
              }
            }, delay);
          }
        }
        sendResponse({ ok: true });
        return;
      }
      case 'GUARDIAN_SCHEDULE_VERIFY': {
        const tabId = sender?.tab?.id;
        const delayMs = Math.min(10000, Math.max(250, Number(message.delayMs) || 1280));
        if (tabId) {
          // Run follow-up verification timer inside the Service Worker (unaffected by
          // Chrome's background-tab timer clamping) so hidden tabs retry/fallback promptly.
          setTimeout(async () => {
            const current = await getSettings();
            if (!current.enabled) return;
            await scanTabWithAutoInject(tabId, message.reason || 'sw_verify', true);
          }, delayMs);
        }
        sendResponse({ ok: true });
        return;
      }
      case 'GUARDIAN_SCAN_ALL': {
        const res = await pingGeminiTabs('manual');
        sendResponse({ ok: true, ...res });
        return;
      }
      default:
        sendResponse({ ok: false, error: 'unknown_type' });
    }
  })().catch((err) => {
    sendResponse({ ok: false, error: String(err?.message || err) });
  });
  return true;
});
