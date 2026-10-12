// Read-only expression for the actual selected document's DevTools context.
// Response headers, Report-Only and creator/ancestor inheritance must be inspected
// separately in DevTools; this expression cannot establish their absence.
(() => {
  const policy = document.permissionsPolicy || document.featurePolicy;
  const recognized = policy?.features ? policy.features() : [];
  const features = {};
  for (const name of ['camera', 'microphone', 'display-capture', 'fullscreen', 'encrypted-media']) {
    features[name] = recognized.includes(name) && policy?.allowsFeature
      ? policy.allowsFeature(name) : 'unknown';
  }
  const selected = typeof $0 !== 'undefined' && $0?.tagName === 'IFRAME' ? $0 : null;
  // Emit feature names, not possibly private/session-derived origins in `allow`.
  const iframe = selected ? {
    sandboxPresent: selected.hasAttribute('sandbox'),
    sandboxTokens: [...selected.sandbox],
    allowPresent: selected.hasAttribute('allow'),
    allowFeatures: (selected.getAttribute('allow') || '').split(';')
      .map(value => value.trim().split(/\s+/)[0]).filter(Boolean),
  } : null;
  return {
    observedAt: new Date().toISOString(),
    secureContext: window.isSecureContext,
    rtcAvailable: typeof window.RTCPeerConnection === 'function',
    bridgePresent: !!window.openai,
    callToolAvailable: typeof window.openai?.callTool === 'function',
    permissionsPolicyAPI: !!policy,
    features,
    selectedIframe: iframe,
    responsePolicies: 'require_separate_document_header_inspection',
    ancestorAndCreatorPolicies: 'require_separate_inspection',
    violations: 'require_existing_console_issues_inspection',
  };
})()
