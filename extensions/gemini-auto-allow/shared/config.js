(() => {
  const DEFAULT_SETTINGS = Object.freeze({
    enabled: true,
    mode: 'always_with_fallback', // 'always_with_fallback' | 'allow_once' | 'always_only'
    allowAnyApp: false,
    allowedApps: ['CodeBridge'],
    blockedTools: [],
    clickDelayMs: 250,
    fallbackDelayMs: 1200,
    pollIntervalMs: 1500,
    backgroundWatchdog: true,
    showToast: true
  });

  const STORAGE_KEYS = Object.freeze({
    SETTINGS: 'cb_guardian_settings',
    LOG: 'cb_guardian_log',
    STATS: 'cb_guardian_stats'
  });

  const MAX_LOG_ENTRIES = 50;

  function parseListInput(raw) {
    if (Array.isArray(raw)) {
      return raw
        .map((s) => String(s || '').trim())
        .filter(Boolean);
    }
    return String(raw || '')
      .split(/[\n,;，；]+/)
      .map((s) => s.trim())
      .filter(Boolean);
  }

  function normalizeSettings(raw) {
    const src = raw && typeof raw === 'object' ? raw : {};
    const validModes = new Set(['always_with_fallback', 'allow_once', 'always_only']);
    const mode = validModes.has(src.mode) ? src.mode : DEFAULT_SETTINGS.mode;
    const allowedApps = parseListInput(src.allowedApps);
    const blockedTools = parseListInput(src.blockedTools);

    const clampInt = (v, min, max, fallback) => {
      const n = Number.parseInt(v, 10);
      if (!Number.isFinite(n)) return fallback;
      return Math.min(max, Math.max(min, n));
    };

    return {
      enabled: typeof src.enabled === 'boolean' ? src.enabled : DEFAULT_SETTINGS.enabled,
      mode,
      allowAnyApp: typeof src.allowAnyApp === 'boolean' ? src.allowAnyApp : DEFAULT_SETTINGS.allowAnyApp,
      allowedApps: allowedApps.length > 0 ? allowedApps : [...DEFAULT_SETTINGS.allowedApps],
      blockedTools,
      clickDelayMs: clampInt(src.clickDelayMs, 0, 5000, DEFAULT_SETTINGS.clickDelayMs),
      fallbackDelayMs: clampInt(src.fallbackDelayMs, 400, 10000, DEFAULT_SETTINGS.fallbackDelayMs),
      pollIntervalMs: clampInt(src.pollIntervalMs, 500, 15000, DEFAULT_SETTINGS.pollIntervalMs),
      backgroundWatchdog: typeof src.backgroundWatchdog === 'boolean'
        ? src.backgroundWatchdog
        : DEFAULT_SETTINGS.backgroundWatchdog,
      showToast: typeof src.showToast === 'boolean' ? src.showToast : DEFAULT_SETTINGS.showToast
    };
  }

  const api = {
    DEFAULT_SETTINGS,
    STORAGE_KEYS,
    MAX_LOG_ENTRIES,
    parseListInput,
    normalizeSettings
  };

  globalThis.CBGuardianConfig = api;
  if (typeof module !== 'undefined' && module.exports) {
    module.exports = api;
  }
})();
