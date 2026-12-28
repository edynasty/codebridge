/* global chrome, CBGuardianConfig */
(() => {
  const { parseListInput } = CBGuardianConfig;

  const els = {
    enabledToggle: document.getElementById('enabled-toggle'),
    statusPill: document.getElementById('status-pill'),
    statToday: document.getElementById('stat-today'),
    statTotal: document.getElementById('stat-total'),
    tabHint: document.getElementById('tab-hint'),
    scanBtn: document.getElementById('scan-btn'),
    modeSelect: document.getElementById('mode-select'),
    allowedApps: document.getElementById('allowed-apps'),
    allowAnyApp: document.getElementById('allow-any-app'),
    blockedTools: document.getElementById('blocked-tools'),
    clickDelay: document.getElementById('click-delay'),
    fallbackDelay: document.getElementById('fallback-delay'),
    watchdogToggle: document.getElementById('watchdog-toggle'),
    toastToggle: document.getElementById('toast-toggle'),
    saveBtn: document.getElementById('save-btn'),
    saveFeedback: document.getElementById('save-feedback'),
    clearLogBtn: document.getElementById('clear-log-btn'),
    logList: document.getElementById('log-list')
  };

  let feedbackTimer = null;

  function showFeedback(text) {
    els.saveFeedback.textContent = text;
    if (feedbackTimer) clearTimeout(feedbackTimer);
    feedbackTimer = setTimeout(() => {
      els.saveFeedback.textContent = '';
    }, 2400);
  }

  function formatTime(iso) {
    if (!iso) return '';
    const d = new Date(iso);
    if (Number.isNaN(d.getTime())) return '';
    return d.toLocaleTimeString('zh-CN', { hour12: false, hour: '2-digit', minute: '2-digit', second: '2-digit' });
  }

  function renderStatus(enabled) {
    els.enabledToggle.checked = Boolean(enabled);
    els.statusPill.textContent = enabled ? '守护中' : '已暂停';
    els.statusPill.dataset.off = enabled ? 'false' : 'true';
  }

  function renderSettings(settings) {
    renderStatus(settings.enabled);
    els.modeSelect.value = settings.mode;
    els.allowedApps.value = (settings.allowedApps || []).join(', ');
    els.allowAnyApp.checked = Boolean(settings.allowAnyApp);
    els.allowedApps.disabled = Boolean(settings.allowAnyApp);
    els.blockedTools.value = (settings.blockedTools || []).join(', ');
    els.clickDelay.value = String(settings.clickDelayMs);
    els.fallbackDelay.value = String(settings.fallbackDelayMs);
    els.watchdogToggle.checked = Boolean(settings.backgroundWatchdog);
    els.toastToggle.checked = Boolean(settings.showToast);
  }

  function renderStats(stats) {
    els.statToday.textContent = String(stats?.todayApproved ?? 0);
    els.statTotal.textContent = String(stats?.totalApproved ?? 0);
  }

  function renderLog(entries) {
    els.logList.textContent = '';
    if (!Array.isArray(entries) || entries.length === 0) {
      const empty = document.createElement('li');
      empty.className = 'log-empty';
      empty.textContent = '暂无自动放行记录';
      els.logList.appendChild(empty);
      return;
    }

    for (const item of entries.slice(0, 30)) {
      const li = document.createElement('li');
      li.className = 'log-item';

      const main = document.createElement('div');
      main.className = 'log-main';

      const tool = document.createElement('span');
      tool.className = 'log-tool';
      tool.textContent = item.toolName || item.appName || 'CodeBridge';
      tool.title = `${item.appName || ''} · ${item.toolName || ''}`;

      const tag = document.createElement('span');
      tag.className = 'log-tag';
      tag.dataset.kind = item.kind || 'approved';
      tag.textContent = item.buttonLabel || (item.kind === 'blocked' ? '已跳过' : '已允许');

      main.appendChild(tool);
      main.appendChild(tag);

      const time = document.createElement('span');
      time.className = 'log-time';
      time.textContent = formatTime(item.at);

      li.appendChild(main);
      li.appendChild(time);
      els.logList.appendChild(li);
    }
  }

  function readFormSettings() {
    return {
      enabled: els.enabledToggle.checked,
      mode: els.modeSelect.value,
      allowAnyApp: els.allowAnyApp.checked,
      allowedApps: parseListInput(els.allowedApps.value),
      blockedTools: parseListInput(els.blockedTools.value),
      clickDelayMs: Number.parseInt(els.clickDelay.value, 10),
      fallbackDelayMs: Number.parseInt(els.fallbackDelay.value, 10),
      backgroundWatchdog: els.watchdogToggle.checked,
      showToast: els.toastToggle.checked
    };
  }

  async function saveCurrentSettings(feedbackText = '设置已保存') {
    const next = readFormSettings();
    const res = await chrome.runtime.sendMessage({
      type: 'GUARDIAN_SAVE_SETTINGS',
      settings: next
    });
    if (res?.ok && res.settings) {
      renderSettings(res.settings);
      showFeedback(feedbackText);
    }
  }

  async function inspectActiveTab() {
    try {
      const [tab] = await chrome.tabs.query({ active: true, currentWindow: true });
      if (!tab?.url || !tab.url.startsWith('https://gemini.google.com/')) {
        els.tabHint.textContent = '非 Gemini 页面';
        return null;
      }
      els.tabHint.textContent = '已接入 Gemini';
      return tab;
    } catch (_) {
      els.tabHint.textContent = '等待页面';
      return null;
    }
  }

  async function refreshState() {
    const [stateRes] = await Promise.all([
      chrome.runtime.sendMessage({ type: 'GUARDIAN_GET_STATE' }),
      inspectActiveTab()
    ]);
    if (stateRes?.ok) {
      renderSettings(stateRes.settings);
      renderStats(stateRes.stats);
      renderLog(stateRes.log);
    }
  }

  els.enabledToggle.addEventListener('change', async () => {
    renderStatus(els.enabledToggle.checked);
    await saveCurrentSettings(els.enabledToggle.checked ? '已开启守护' : '已暂停守护');
  });

  els.allowAnyApp.addEventListener('change', () => {
    els.allowedApps.disabled = els.allowAnyApp.checked;
  });

  els.saveBtn.addEventListener('click', async () => {
    await saveCurrentSettings('已保存并立即生效');
  });

  els.scanBtn.addEventListener('click', async () => {
    const tab = await inspectActiveTab();
    if (tab?.id) {
      try {
        const res = await chrome.tabs.sendMessage(tab.id, { type: 'GUARDIAN_SCAN_NOW', source: 'popup', immediate: true });
        if (res?.ok) {
          showFeedback(res.found > 0 ? `检测到 ${res.found} 个弹窗，已处理 ${res.clicked} 个` : '当前页暂无待确认弹窗');
          await refreshState();
          return;
        }
      } catch (_) {
        // Fall through to broadcasting across Gemini tabs.
      }
    }
    const allRes = await chrome.runtime.sendMessage({ type: 'GUARDIAN_SCAN_ALL' });
    showFeedback(allRes?.pinged > 0 ? `已唤醒 ${allRes.pinged} 个 Gemini 标签页巡检` : '未找到已打开的 Gemini 标签页');
  });

  els.clearLogBtn.addEventListener('click', async () => {
    await chrome.runtime.sendMessage({ type: 'GUARDIAN_CLEAR_LOG' });
    renderLog([]);
    showFeedback('记录已清空');
  });

  refreshState();
})();
