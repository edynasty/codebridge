// Evaluate only in the legitimately accessible actual Widget document.
// The operator/automation supplies authority objects privately in memory, never console/chat.
// This does not manufacture a host bridge or override Widget host metadata.
async function codebridgeCrossWidgetNegative(ownAuthority, otherAuthority) {
  if (typeof window.openai?.callTool !== 'function') {
    return { executed: false, reason: 'actual_widget_bridge_unavailable' };
  }
  const call = async (name, authority) => {
    try {
      const result = await window.openai.callTool(name, authority);
      if (!result || typeof result !== 'object') return 'unconfirmed';
      return result?.isError === true ? 'rejected' : 'accepted';
    } catch {
      // An exception/timeout is not demonstrated authorization rejection.
      return 'unconfirmed';
    }
  };
  const names = ['phase2_peer_status', 'phase2_peer_close'];
  const result = { executed: true, negatives: {}, legitimateSurvives: false };
  // Both instances must already be bound, unexpired and held open by the
  // controlled acceptance driver. Do not take authority from a completed/closed UI run.
  for (const name of names) {
    result.negatives[`${name}_cross_capability`] = await call(name, {
      ...ownAuthority, capability: otherAuthority.capability,
    });
    result.negatives[`${name}_cross_probe`] = await call(name, {
      ...ownAuthority, probe_id: otherAuthority.probe_id,
    });
    result.negatives[`${name}_other_instance_authority`] = await call(name, otherAuthority);
  }
  result.legitimateSurvives = await call('phase2_peer_status', ownAuthority) === 'accepted';
  return result;
}
