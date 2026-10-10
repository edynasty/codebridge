package daemon

// Phase 1.6 Slice 3 — fixed broker-owned guarded page functions.
//
// Every function here is a constant: no caller string is ever concatenated,
// interpolated or evaluated. Caller data (fill text, option labels, prompt
// text, query text) travels exclusively as a JSON data argument. The
// accessible-name computation exists ONLY here, so collection and per-action
// revalidation can never disagree (design §6: recalculate role/name/type and
// compare against the cited identity; value/checked/selected changes are
// effects, identity changes are stale).
//
// Runtime.callFunctionOn evaluates ONE function declaration per invocation,
// so every constant below is a single self-contained expression: the shared
// name helper is nested INSIDE each function that needs it. The functions
// never read or return input values, password values, cookies, storage or
// raw HTML.

// browserComputeNameSrc is the nested name helper source (indented one
// level; it is spliced inside each guard function body).
const browserComputeNameSrc = `  function browserComputeName(el, txt) {
    var al = el.getAttribute('aria-label');
    if (al && txt(al)) return txt(al);
    var lb = el.getAttribute('aria-labelledby');
    if (lb) {
      var parts = [];
      var ids = lb.split(/\s+/);
      for (var i = 0; i < ids.length; i++) {
        var t = null;
        try { t = el.ownerDocument.getElementById(ids[i]); } catch (e) { t = null; }
        if (t) parts.push(t.textContent || '');
      }
      var joined = txt(parts.join(' '));
      if (joined) return joined;
    }
    try { if (el.labels && el.labels.length) { var lt = txt(el.labels[0].textContent); if (lt) return lt; } } catch (e) {}
    try { var cl = el.closest('label'); if (cl) { var ct = txt(cl.textContent); if (ct) return ct; } } catch (e) {}
    var ph = el.getAttribute('placeholder');
    if (ph && txt(ph)) return txt(ph);
    var ti = el.getAttribute('title');
    if (ti && txt(ti)) return txt(ti);
    if (el.tagName === 'IMG') { var alt = el.getAttribute('alt'); if (alt && txt(alt)) return txt(alt); }
    return txt(el.textContent);
  }
`

// browserNodeProbeFn revalidates the exact node identity (tag/role/type and,
// when expected.name is nonempty, the recomputed accessible name) and
// recomputes actionable state, geometry and same-origin page coordinates.
// expected is a {tag, role, type, name} data argument. Result:
// engineNodeState JSON; found=false means stale (detached|identity|rename)
// and the engine never rematches by similarity.
const browserNodeProbeFn = `(function (expected) {
` + browserComputeNameSrc + `  var el = this;
  function txt(s) { return String(s == null ? '' : s).replace(/\s+/g, ' ').trim(); }
  if (!el || el.nodeType !== 1 || !el.isConnected) return {found: false, cause: 'detached'};
  var tag = el.tagName.toLowerCase();
  if (tag !== expected.tag) return {found: false, cause: 'identity'};
  var roleAttr = el.getAttribute('role') || '';
  if (roleAttr !== expected.role) return {found: false, cause: 'identity'};
  var type = '';
  if (tag === 'input') { type = (el.getAttribute('type') || 'text').toLowerCase(); }
  else if (tag === 'button') { type = (el.getAttribute('type') || '').toLowerCase(); }
  else { type = el.getAttribute('type') || ''; }
  if (type !== expected.type) return {found: false, cause: 'identity'};
  var name = browserComputeName(el, txt);
  if (expected.name && name !== expected.name) return {found: false, cause: 'rename'};
  var KNOWN = {button: 1, link: 1, textbox: 1, checkbox: 1, radio: 1, select: 1, option: 1, switch: 1, tab: 1, heading: 1, listbox: 1, combobox: 1, searchbox: 1};
  var role = KNOWN[roleAttr] ? roleAttr : '';
  if (!role) {
    if (tag === 'button' || (tag === 'input' && (type === 'button' || type === 'submit' || type === 'reset' || type === 'image'))) role = 'button';
    else if (tag === 'a' && el.hasAttribute('href')) role = 'link';
    else if (tag === 'input' && type === 'checkbox') role = 'checkbox';
    else if (tag === 'input' && type === 'radio') role = 'radio';
    else if (tag === 'select') role = 'select';
    else if (tag === 'option') role = 'option';
    else if (tag === 'textarea') role = 'textbox';
    else if (tag === 'input' && (type === 'text' || type === 'search' || type === 'url' || type === 'email' || type === 'tel' || type === 'number' || type === 'password')) role = 'textbox';
    else if (/^h[1-6]$/.test(tag)) role = 'heading';
  }
  var kind = tag === 'input' ? (type || 'text') : tag;
  var doc = el.ownerDocument, win = doc.defaultView;
  if (!win) return {found: false, cause: 'detached'};
  var style = win.getComputedStyle(el);
  var r = el.getBoundingClientRect();
  var visible = r.width > 0 && r.height > 0 && style.visibility !== 'hidden' && style.display !== 'none';
  var px = r.left + r.width / 2, py = r.top + r.height / 2, w = win, depth = 0, cross = false, ok = true;
  while (w.parent && w.parent !== w) {
    var fe = null;
    try { fe = w.frameElement; } catch (e) { fe = null; }
    if (!fe) { cross = true; ok = false; break; }
    var fr = fe.getBoundingClientRect();
    px += fr.left; py += fr.top;
    depth++; w = w.parent;
    if (depth > 16) { ok = false; break; }
  }
  var enabled = el.disabled !== true;
  var editable = (tag === 'textarea') || (tag === 'input' && ['text','search','url','email','tel','number'].indexOf(type) >= 0);
  editable = editable && el.readOnly !== true && enabled;
  var ctx = '';
  var p = el.parentElement;
  for (var i = 0; i < 4 && p; i++) { var t2 = txt(p.textContent); if (t2) { ctx = t2; break; } p = p.parentElement; }
  var hit = false;
  try { var h = doc.elementFromPoint(r.left + r.width / 2, r.top + r.height / 2); hit = !!h && (h === el || el.contains(h)); } catch (e) { hit = false; }
  return {found: true, role: role, kind: kind, name: name, context: ctx, visible: visible, enabled: enabled, editable: editable,
    checked: el.checked === true, selected: el.selected === true,
    rect_x: r.left, rect_y: r.top, rect_w: r.width, rect_h: r.height,
    page_x: ok ? px : -1, page_y: ok ? py : -1, cross_origin_frame: cross, hit_ok: hit};
})`

// browserScrollIntoViewFn revalidates identity then scrolls the node into
// view (§6: scroll, then revalidate again). Returns {ok} only.
const browserScrollIntoViewFn = `(function (expected) {
  var el = this;
  if (!el || el.nodeType !== 1 || !el.isConnected) return {ok: false};
  if (el.tagName.toLowerCase() !== expected.tag) return {ok: false};
  if ((el.getAttribute('role') || '') !== expected.role) return {ok: false};
  var type = el.tagName.toLowerCase() === 'input' ? (el.getAttribute('type') || 'text').toLowerCase() : (el.getAttribute('type') || '');
  if (type !== expected.type) return {ok: false};
  try { el.scrollIntoView({block: 'center', inline: 'center'}); } catch (e) { return {ok: false}; }
  return {ok: true};
})`

// browserFillGuardFn performs an ordinary non-secret fill in ONE invocation:
// identity recheck, password refusal BEFORE any write, editability check,
// focus, clear, native value setter, then input+change events (§5/§7).
// expected is the identity data argument; text is the fill data argument.
// Result: {stale, password, ineligible, wrote, changed}.
const browserFillGuardFn = `(function (expected, text) {
` + browserComputeNameSrc + `  var el = this;
  if (!el || el.nodeType !== 1 || !el.isConnected) return {stale: true};
  var tag = el.tagName.toLowerCase();
  if (tag !== expected.tag) return {stale: true};
  if ((el.getAttribute('role') || '') !== expected.role) return {stale: true};
  var type = tag === 'input' ? (el.getAttribute('type') || 'text').toLowerCase() : (el.getAttribute('type') || '');
  if (type !== expected.type) return {stale: true};
  function txt(s) { return String(s == null ? '' : s).replace(/\s+/g, ' ').trim(); }
  // Password refusal precedes every write (design §7/A06).
  if (type === 'password') return {password: true};
  if (el.disabled === true) return {ineligible: true};
  if (el.readOnly === true) return {ineligible: true};
  var editable = tag === 'textarea' || (tag === 'input' && ['text','search','url','email','tel','number'].indexOf(type) >= 0);
  if (!editable) return {ineligible: true};
  var name = browserComputeName(el, txt);
  if (expected.name && name !== expected.name) return {stale: true};
  var proto = tag === 'textarea' ? window.HTMLTextAreaElement.prototype : window.HTMLInputElement.prototype;
  var setter = Object.getOwnPropertyDescriptor(proto, 'value');
  if (!setter || !setter.set) return {ineligible: true};
  var before = el.value;
  el.focus();
  setter.set.call(el, String(text));
  el.dispatchEvent(new Event('input', {bubbles: true}));
  el.dispatchEvent(new Event('change', {bubbles: true}));
  return {wrote: true, changed: el.value !== before};
})`

// browserOptionIdentityFn revalidates an option node by exact identity: tag
// and normalized rendered label. expected is {label}.
const browserOptionIdentityFn = `(function (expected) {
  var el = this;
  if (!el || el.nodeType !== 1 || !el.isConnected) return {ok: false};
  if (el.tagName.toLowerCase() !== 'option') return {ok: false};
  var label = String(el.text || el.textContent || '').replace(/\s+/g, ' ').trim();
  if (label !== expected.label) return {ok: false};
  return {ok: true, label: label};
})`

// browserSelectGuardFn applies a native-select selection to exactly the
// given labels (data array). Identity is rechecked first; every label must
// resolve to a live option, else missing=true (stale). Result:
// {stale, ineligible, missing, changed}.
const browserSelectGuardFn = `(function (expected, labels) {
` + browserComputeNameSrc + `  var el = this;
  if (!el || el.nodeType !== 1 || !el.isConnected) return {stale: true};
  if (el.tagName.toLowerCase() !== 'select') return {stale: true};
  if ((el.getAttribute('role') || '') !== expected.role) return {stale: true};
  if (el.disabled === true) return {ineligible: true};
  function txt(s) { return String(s == null ? '' : s).replace(/\s+/g, ' ').trim(); }
  var name = browserComputeName(el, txt);
  if (expected.name && name !== expected.name) return {stale: true};
  var want = {};
  for (var i = 0; i < labels.length; i++) want[String(labels[i])] = false;
  var before = el.value;
  for (var j = 0; j < el.options.length; j++) {
    var opt = el.options[j];
    var label = String(opt.text || opt.textContent || '').replace(/\s+/g, ' ').trim();
    if (Object.prototype.hasOwnProperty.call(want, label)) { want[label] = true; opt.selected = true; }
    else if (!el.multiple) { opt.selected = false; }
  }
  for (var k in want) { if (!want[k]) return {missing: true}; }
  el.dispatchEvent(new Event('input', {bubbles: true}));
  el.dispatchEvent(new Event('change', {bubbles: true}));
  return {changed: el.value !== before};
})`

// browserFocusNodeFn revalidates identity and focuses the node (press).
const browserFocusNodeFn = `(function (expected) {
  var el = this;
  if (!el || el.nodeType !== 1 || !el.isConnected) return {ok: false};
  if (el.tagName.toLowerCase() !== expected.tag) return {ok: false};
  if ((el.getAttribute('role') || '') !== expected.role) return {ok: false};
  try { el.focus(); } catch (e) { return {ok: false}; }
  return {ok: true};
})`

// browserTextPresentFn reports whether the literal text occurs in the frame's
// visible text. The text is a data argument, never code.
const browserTextPresentFn = `(function (text) {
  var body = document.body;
  if (!body) return false;
  return String(body.innerText || '').indexOf(String(text)) >= 0;
})`

// browserSecureFillPreludeSrc is the shared identity/origin/form prelude
// spliced inside both secure-fill guard functions. It is a constant: no caller
// string is ever concatenated. It provides:
//   - txt/browserComputeName (the SAME accessible-name helper as collection,
//     so identity can never disagree between observe and fill);
//   - canonLoc/canonOrigin: canonical exact origin (scheme + full host +
//     effective port, ALWAYS with the port) so the in-page comparison matches
//     the daemon's canonical credential origin regardless of the browser's
//     default-port omission in location.origin/ancestorOrigins;
//   - identOK: exact tag/role/type/name identity revalidation;
//   - secureFillCheck: the full pre-write guard — both nodes connected and
//     identity-matched, real native username (non-password input) + password
//     fields, one shared form owner, both editable/enabled, and the target
//     frame + top document + EVERY ancestor frame equal to the credential
//     origin (location.origin and location.ancestorOrigins). It returns a
//     structured refusal ({stale_user|stale_pass|form_mismatch|
//     ineligible_user|ineligible_pass|origin_mismatch}) or {ok:true}; it
//     NEVER reads or returns any field value.
const browserSecureFillPreludeSrc = `  function txt(s) { return String(s == null ? '' : s).replace(/\s+/g, ' ').trim(); }
` + browserComputeNameSrc + `  function canonOrigin(scheme, host, port) {
    scheme = String(scheme || '').toLowerCase();
    host = String(host || '').toLowerCase();
    var p = String(port || '');
    if (p === '') { p = (scheme === 'https') ? '443' : (scheme === 'http') ? '80' : ''; }
    if (p === '') return null;
    return scheme + '://' + host + ':' + p;
  }
  function canonLoc(loc) {
    try { return canonOrigin(String(loc.protocol).replace(':', ''), loc.hostname, loc.port); } catch (e) { return null; }
  }
  function canonStr(s) {
    try { var u = new URL(String(s)); return canonOrigin(u.protocol.replace(':', ''), u.hostname, u.port); } catch (e) { return null; }
  }
  function identOK(el, exp) {
    if (!el || el.nodeType !== 1 || !el.isConnected) return false;
    var tag = el.tagName.toLowerCase();
    if (tag !== exp.tag) return false;
    if ((el.getAttribute('role') || '') !== exp.role) return false;
    var type = (tag === 'input') ? (el.getAttribute('type') || 'text').toLowerCase() : (el.getAttribute('type') || '');
    if (type !== exp.type) return false;
    var name = browserComputeName(el, txt);
    if (exp.name && name !== exp.name) return false;
    return true;
  }
  function secureFillCheck(u, passEl, userExpected, passExpected, origin) {
    if (!identOK(u, userExpected)) return {stale_user: true};
    if (!identOK(passEl, passExpected)) return {stale_pass: true};
    if (u.tagName.toLowerCase() !== 'input') return {form_mismatch: true};
    var ut = (u.getAttribute('type') || 'text').toLowerCase();
    if (ut === 'password') return {form_mismatch: true};
    if (passEl.tagName.toLowerCase() !== 'input' || (passEl.getAttribute('type') || '').toLowerCase() !== 'password') return {form_mismatch: true};
    if (u.form !== passEl.form) return {form_mismatch: true};
    if (u.disabled === true || u.readOnly === true) return {ineligible_user: true};
    if (passEl.disabled === true || passEl.readOnly === true) return {ineligible_pass: true};
    var w = u.ownerDocument && u.ownerDocument.defaultView;
    if (!w) return {origin_mismatch: true};
    if (canonLoc(w.location) !== origin) return {origin_mismatch: true};
    var ao = w.location.ancestorOrigins;
    if (ao) { for (var i = 0; i < ao.length; i++) { if (canonStr(ao[i]) !== origin) return {origin_mismatch: true}; } }
    return {ok: true};
  }
`

// browserSecureFillProbeFn is the READ-ONLY pre-effect authorization probe
// (design §7: "check credential revision and targets without reading
// values"). this = username node; args = [userExpected, passEl (by objectId),
// passExpected, origin]. It runs the full guard and returns its structured
// result WITHOUT writing anything, so a refusal is a confirmed pre-effect
// dispatch-none outcome. It never reads or returns a field value.
const browserSecureFillProbeFn = `(function (userExpected, passEl, passExpected, origin) {
` + browserSecureFillPreludeSrc + `  return secureFillCheck(this, passEl, userExpected, passExpected, origin);
})`

// browserSecureFillWriteFn re-checks the full guard (race backstop) then
// writes username and password as DATA arguments using native value setters,
// writing BOTH fields before dispatching any input/change event (design §7:
// "Write both fields before delivering events"). It NEVER submits the form and
// NEVER reads a value back. this = username node; args = [userExpected,
// passEl (objectId), passExpected, origin, username, password]. Result:
// {ok} | a refusal struct | {wrote_user, wrote_pass, changed_user,
// changed_pass} | {partial:true} when a write failed after the first field.
const browserSecureFillWriteFn = `(function (userExpected, passEl, passExpected, origin, username, password) {
` + browserSecureFillPreludeSrc + `  var u = this;
  var chk = secureFillCheck(u, passEl, userExpected, passExpected, origin);
  if (!chk.ok) return chk;
  var setter = Object.getOwnPropertyDescriptor(window.HTMLInputElement.prototype, 'value');
  if (!setter || !setter.set) return {ineligible_user: true};
  var beforeU = u.value, beforeP = passEl.value;
  try { setter.set.call(u, String(username)); } catch (e) { return {write_error: true}; }
  try { setter.set.call(passEl, String(password)); } catch (e) { return {partial: true}; }
  try {
    u.dispatchEvent(new Event('input', {bubbles: true}));
    u.dispatchEvent(new Event('change', {bubbles: true}));
    passEl.dispatchEvent(new Event('input', {bubbles: true}));
    passEl.dispatchEvent(new Event('change', {bubbles: true}));
  } catch (e) { return {partial: true}; }
  return {wrote_user: true, wrote_pass: true, changed_user: u.value !== beforeU, changed_pass: passEl.value !== beforeP};
})`
