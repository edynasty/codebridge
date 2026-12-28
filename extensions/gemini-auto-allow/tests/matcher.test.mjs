import test from 'node:test';
import assert from 'node:assert/strict';
import fs from 'node:fs';
import path from 'node:path';
import { fileURLToPath } from 'node:url';
import { createRequire } from 'node:module';

const require = createRequire(import.meta.url);
const __dirname = path.dirname(fileURLToPath(import.meta.url));
const EXT_ROOT = path.resolve(__dirname, '..');

const config = require(path.join(EXT_ROOT, 'shared/config.js'));
const matcher = require(path.join(EXT_ROOT, 'shared/matcher.js'));

// Lightweight DOM + ShadowRoot double for deterministic unit testing
class FakeNode {
  constructor(nodeType, tagName = '', attrs = {}) {
    this.nodeType = nodeType;
    this.tagName = tagName.toUpperCase();
    this.attrs = { ...attrs };
    this.id = attrs.id || '';
    this.disabled = Boolean(attrs.disabled);
    this.hidden = Boolean(attrs.hidden);
    this.parentNode = null;
    this.parentElement = null;
    this.childNodes = [];
    this.children = [];
    this.shadowRoot = null;
    this.host = null;
    this.isConnected = true;
    this.nodeValue = '';
  }

  append(...nodes) {
    for (const n of nodes) {
      const child = typeof n === 'string' ? FakeNode.text(n) : n;
      child.parentNode = this;
      child.parentElement = this.nodeType === 1 ? this : null;
      this.childNodes.push(child);
      if (child.nodeType === 1) this.children.push(child);
    }
    return this;
  }

  attachShadow() {
    const sr = new FakeNode(11, '');
    sr.host = this;
    this.shadowRoot = sr;
    return sr;
  }

  getAttribute(name) {
    return Object.prototype.hasOwnProperty.call(this.attrs, name) ? this.attrs[name] : null;
  }

  get textContent() {
    if (this.nodeType === 3) return this.nodeValue;
    return this.childNodes.map((c) => c.textContent).join('');
  }

  getBoundingClientRect() {
    return this.hidden ? { width: 0, height: 0, left: 0, top: 0 } : { width: 88, height: 34, left: 10, top: 10 };
  }

  closest(selector) {
    const idMatch = selector.match(/^\[id="([^"]+)"\]$/);
    if (!idMatch) return null;
    let cur = this;
    while (cur) {
      if (cur.id === idMatch[1]) return cur;
      cur = cur.parentElement;
    }
    return null;
  }

  querySelector(selector) {
    return this.querySelectorAll(selector)[0] || null;
  }

  querySelectorAll(selector) {
    const out = [];
    const walk = (n) => {
      for (const c of n.children) {
        if (selector.includes('user-query') && (c.tagName === 'USER-QUERY' || c.getAttribute('data-test-id') === 'user-query')) {
          out.push(c);
        }
        if (selector.includes('/customize/connectors') && c.tagName === 'A' && String(c.getAttribute('href') || '').includes('/customize/connectors')) {
          out.push(c);
        }
        walk(c);
      }
    };
    walk(this);
    return out;
  }

  static el(tag, attrs = {}, ...children) {
    return new FakeNode(1, tag, attrs).append(...children);
  }

  static text(value) {
    const t = new FakeNode(3);
    t.nodeValue = value;
    return t;
  }
}

const fakeWin = {
  getComputedStyle: (el) => ({
    display: el.hidden ? 'none' : 'block',
    visibility: 'visible',
    pointerEvents: 'auto',
    opacity: '1'
  })
};

test('matches Chinese Gemini CodeBridge confirmation card and extracts tool name', () => {
  const denyBtn = FakeNode.el('button', {}, '不允许');
  const onceBtn = FakeNode.el('button', {}, '允许一次');
  const alwaysBtn = FakeNode.el('button', {}, '始终允许');

  const card = FakeNode.el('div', { class: 'tool-confirmation-card' },
    FakeNode.el('div', { class: 'header' }, 'CodeBridge'),
    FakeNode.el('div', { class: 'prompt' }, '要允许 Gemini 使用 "bash" 吗？'),
    FakeNode.el('div', { class: 'desc' },
      '选择允许 Gemini 在此应用上执行操作，无需再询问。',
      FakeNode.el('a', { href: '/u/2/customize/connectors/123' }, '查看权限')
    ),
    FakeNode.el('div', { class: 'actions' }, denyBtn, onceBtn, alwaysBtn)
  );
  const root = FakeNode.el('div', {}, card);

  const cards = matcher.findPermissionCards(root, config.DEFAULT_SETTINGS, fakeWin);
  assert.equal(cards.length, 1);
  assert.equal(cards[0].appName, 'CodeBridge');
  assert.equal(cards[0].toolName, 'bash');
  assert.equal(cards[0].blocked, false);
  assert.equal(cards[0].alwaysButton, alwaysBtn);
  assert.equal(cards[0].onceButton, onceBtn);
  assert.equal(cards[0].denyButton, denyBtn);
});

test('matches English confirmation card inside Shadow DOM', () => {
  const host = FakeNode.el('gemini-tool-approval');
  const sr = host.attachShadow();
  const denyBtn = FakeNode.el('button', {}, "Don't allow");
  const onceBtn = FakeNode.el('button', {}, 'Allow once');
  const alwaysBtn = FakeNode.el('button', {}, 'Always allow');

  sr.append(
    FakeNode.el('section', {},
      FakeNode.el('h3', {}, 'CodeBridge'),
      FakeNode.el('p', {}, 'Allow Gemini to use "apply_edits"?'),
      FakeNode.el('div', {}, denyBtn, onceBtn, alwaysBtn)
    )
  );
  const root = FakeNode.el('div', {}, host);

  const cards = matcher.findPermissionCards(root, config.DEFAULT_SETTINGS, fakeWin);
  assert.equal(cards.length, 1);
  assert.equal(cards[0].toolName, 'apply_edits');
  assert.equal(cards[0].alwaysButton, alwaysBtn);
});

test('ignores user chat bubble containing "始终允许" and unrelated app confirmation cards', () => {
  // User chat turn mentioning CodeBridge and typing "始终允许"
  const userTurn = FakeNode.el('user-query', {},
    FakeNode.el('p', {}, 'CodeBridge 始终允许')
  );
  // Unrelated Google Drive permission card in the same thread
  const driveCard = FakeNode.el('div', { class: 'confirmation' },
    FakeNode.el('div', {}, 'Google Drive'),
    FakeNode.el('div', {}, '要允许 Gemini 使用 "delete_file" 吗？'),
    FakeNode.el('div', {},
      FakeNode.el('button', {}, '不允许'),
      FakeNode.el('button', {}, '允许一次'),
      FakeNode.el('button', {}, '始终允许')
    )
  );
  const root = FakeNode.el('div', {}, userTurn, driveCard);

  const cards = matcher.findPermissionCards(root, config.DEFAULT_SETTINGS, fakeWin);
  assert.equal(cards.length, 0, 'must NOT match Google Drive card even when CodeBridge appeared in an earlier user-query');

  // With allowAnyApp=true it should match Google Drive
  const anySettings = config.normalizeSettings({ allowAnyApp: true });
  const anyCards = matcher.findPermissionCards(root, anySettings, fakeWin);
  assert.equal(anyCards.length, 1);
  assert.equal(anyCards[0].toolName, 'delete_file');
});

test('respects blockedTools and smart fallback state machine', () => {
  const denyBtn = FakeNode.el('button', {}, '不允许');
  const onceBtn = FakeNode.el('button', {}, '允许一次');
  const alwaysBtn = FakeNode.el('button', {}, '始终允许');
  const card = FakeNode.el('div', {},
    FakeNode.el('div', {}, 'CodeBridge'),
    FakeNode.el('div', {}, '要允许 Gemini 使用 "bash" 吗？'),
    FakeNode.el('div', {}, denyBtn, onceBtn, alwaysBtn)
  );
  const root = FakeNode.el('div', {}, card);

  // Blocked tool is detected as blocked and never selected
  const blockedSettings = config.normalizeSettings({ blockedTools: ['bash'] });
  const blockedCards = matcher.findPermissionCards(root, blockedSettings, fakeWin);
  assert.equal(blockedCards.length, 1);
  assert.equal(blockedCards[0].blocked, true);
  assert.equal(matcher.selectActionButton(blockedCards[0], 'always_with_fallback', 0), null);

  // Default mode: attempt 0 -> always, attempt 1 -> once (fallback), attempt 2 -> once, attempt 3 -> null
  const okCards = matcher.findPermissionCards(root, config.DEFAULT_SETTINGS, fakeWin);
  assert.equal(matcher.selectActionButton(okCards[0], 'always_with_fallback', 0).button, alwaysBtn);
  assert.equal(matcher.selectActionButton(okCards[0], 'always_with_fallback', 1).button, onceBtn);
  assert.equal(matcher.selectActionButton(okCards[0], 'always_with_fallback', 2).button, onceBtn);
  assert.equal(matcher.selectActionButton(okCards[0], 'always_with_fallback', 3), null);

  // allow_once mode never clicks alwaysBtn
  assert.equal(matcher.selectActionButton(okCards[0], 'allow_once', 0).button, onceBtn);
  assert.equal(matcher.selectActionButton(okCards[0], 'allow_once', 1).button, onceBtn);
  assert.equal(matcher.selectActionButton(okCards[0], 'allow_once', 2), null);
});

test('backgroundMode matches paused enter-animation cards (opacity:0 / 0x0 rect) while rejecting truly hidden ancestors', () => {
  const denyBtn = FakeNode.el('button', {}, '不允许');
  const onceBtn = FakeNode.el('button', {}, '允许一次');
  const alwaysBtn = FakeNode.el('button', {}, '始终允许');
  for (const b of [denyBtn, onceBtn, alwaysBtn]) {
    b.getBoundingClientRect = () => ({ width: 0, height: 0, left: 0, top: 0 });
  }
  const card = FakeNode.el('div', {},
    FakeNode.el('div', {}, 'CodeBridge'),
    FakeNode.el('div', {}, '要允许 Gemini 使用 "read" 吗？'),
    FakeNode.el('div', {}, denyBtn, onceBtn, alwaysBtn)
  );
  const root = FakeNode.el('div', {}, card);

  const pausedAnimWin = {
    getComputedStyle: () => ({
      display: 'block',
      visibility: 'visible',
      pointerEvents: 'auto',
      opacity: '0'
    })
  };

  // Foreground rejects opacity:0 / 0x0 rect to avoid premature clicks during active animation.
  assert.equal(matcher.findPermissionCards(root, config.DEFAULT_SETTINGS, pausedAnimWin, { backgroundMode: false }).length, 0);
  // Background tab matches paused enter-animation cards immediately.
  const bgCards = matcher.findPermissionCards(root, config.DEFAULT_SETTINGS, pausedAnimWin, { backgroundMode: true });
  assert.equal(bgCards.length, 1);
  assert.equal(bgCards[0].toolName, 'read');

  // Truly hidden ancestor (display:none or aria-hidden="true" or inert) must STILL be rejected in backgroundMode.
  const hiddenWrap = FakeNode.el('div', { 'aria-hidden': 'true' }, card);
  const hiddenRoot = FakeNode.el('div', {}, hiddenWrap);
  assert.equal(matcher.findPermissionCards(hiddenRoot, config.DEFAULT_SETTINGS, pausedAnimWin, { backgroundMode: true }).length, 0);

  const inertWrap = FakeNode.el('div', {}, card);
  inertWrap.inert = true;
  const inertRoot = FakeNode.el('div', {}, inertWrap);
  assert.equal(matcher.findPermissionCards(inertRoot, config.DEFAULT_SETTINGS, pausedAnimWin, { backgroundMode: true }).length, 0);
});

test('matches long-payload 2-button confirmation card ("Let Gemini use ... from CodeBridge" with 拒绝/允许)', () => {
  const denyBtn = FakeNode.el('button', {}, '拒绝');
  const allowBtn = FakeNode.el('button', {}, '允许');
  const hugePayload = `commands: [{"name":"read_stats","command":"python3 -c '${'x'.repeat(5000)}'"}]`;

  // Simulate deeply nested Angular wrapper around the footer buttons + 5KB+ tool args body
  const card = FakeNode.el('div', { class: 'tool-confirmation-card' },
    FakeNode.el('div', { class: 'header' }, 'Let Gemini use "run checks" from CodeBridge'),
    FakeNode.el('div', { class: 'body' },
      FakeNode.el('div', {}, 'Tool: run checks'),
      FakeNode.el('ul', {},
        FakeNode.el('li', {}, 'output_mode: full'),
        FakeNode.el('li', {}, 'host: macbook-pro'),
        FakeNode.el('li', {}, hugePayload),
        FakeNode.el('li', {}, 'cwd: /Users/example/project')
      )
    ),
    FakeNode.el('div', {}, FakeNode.el('div', {}, FakeNode.el('div', {}, denyBtn, allowBtn)))
  );
  const root = FakeNode.el('div', {}, card);

  const cards = matcher.findPermissionCards(root, config.DEFAULT_SETTINGS, fakeWin);
  assert.equal(cards.length, 1);
  assert.equal(cards[0].appName, 'CodeBridge');
  assert.equal(cards[0].toolName, 'run checks');
  assert.equal(cards[0].alwaysButton, null);
  assert.equal(cards[0].onceButton, allowBtn);
  assert.equal(cards[0].denyButton, denyBtn);
  assert.equal(matcher.selectActionButton(cards[0], 'always_with_fallback', 0).button, allowBtn);

  // Blocking "run_checks" (with underscore) must also block "run checks" (with space).
  const blocked = matcher.findPermissionCards(root, config.normalizeSettings({ blockedTools: ['run_checks'] }), fakeWin);
  assert.equal(blocked.length, 1);
  assert.equal(blocked[0].blocked, true);
});

test('extracts unquoted multi-word tool names accurately without swallowing argument keys', () => {
  const denyBtn = FakeNode.el('button', {}, '拒绝');
  const allowBtn = FakeNode.el('button', {}, '允许');

  // Unquoted multi-word header + Tool: line followed by key:value params
  const card = FakeNode.el('div', { class: 'tool-confirmation-card' },
    FakeNode.el('div', { class: 'header' }, 'Let Gemini use Batch search from CodeBridge'),
    FakeNode.el('div', { class: 'body' },
      FakeNode.el('div', {}, 'Tool: batch search'),
      FakeNode.el('div', {}, 'cwd: /Users/example/project'),
      FakeNode.el('div', {}, 'queries: [{"type":"git_status"}]')
    ),
    FakeNode.el('div', {}, denyBtn, allowBtn)
  );
  const root = FakeNode.el('div', {}, card);

  const cards = matcher.findPermissionCards(root, config.DEFAULT_SETTINGS, fakeWin);
  assert.equal(cards.length, 1);
  assert.equal(cards[0].toolName, 'Batch search');

  // Tool: fallback (when header doesn't repeat tool name) must stop before argument keys and buttons.
  const toolOnlyCard = FakeNode.el('div', { class: 'tool-confirmation-card' },
    FakeNode.el('div', { class: 'header' }, 'CodeBridge'),
    FakeNode.el('div', { class: 'body' }, '工具：read_batch cwd: /Users/example/repo items: []'),
    FakeNode.el('div', {}, FakeNode.el('button', {}, '拒绝'), FakeNode.el('button', {}, '允许'))
  );
  const toolOnlyCards = matcher.findPermissionCards(FakeNode.el('div', {}, toolOnlyCard), config.DEFAULT_SETTINGS, fakeWin);
  assert.equal(toolOnlyCards.length, 1);
  assert.equal(toolOnlyCards[0].toolName, 'read_batch');

  // Blocking read_batch must match the extracted tool name cleanly.
  const blocked = matcher.findPermissionCards(
    FakeNode.el('div', {}, toolOnlyCard),
    config.normalizeSettings({ blockedTools: ['read_batch'] }),
    fakeWin
  );
  assert.equal(blocked.length, 1);
  assert.equal(blocked[0].blocked, true);
});

test('matches Chinese execute wording, icon-decorated Material buttons, and deeply nested cards', () => {
  const denyIcon = FakeNode.el('mat-icon', { 'aria-hidden': 'true' }, 'close');
  const allowIcon = FakeNode.el('mat-icon', { 'aria-hidden': 'true' }, 'check');
  const denyBtn = FakeNode.el('button', {}, denyIcon, FakeNode.el('span', {}, '拒绝'));
  const allowBtn = FakeNode.el('button', {}, allowIcon, FakeNode.el('span', {}, '允许'));

  // Wrap buttons 18 levels deep inside Angular containers (> previous MAX_ANCESTOR_DEPTH of 16)
  let actionWrap = FakeNode.el('div', {}, denyBtn, allowBtn);
  for (let i = 0; i < 18; i++) {
    actionWrap = FakeNode.el('div', { class: `lvl-${i}` }, actionWrap);
  }
  const card = FakeNode.el('div', { class: 'tool-confirmation-card' },
    FakeNode.el('div', {}, '是否允许 Gemini 执行来自 CodeBridge 的 "batch_search"？'),
    actionWrap
  );
  const root = FakeNode.el('div', {}, card);

  const cards = matcher.findPermissionCards(root, config.DEFAULT_SETTINGS, fakeWin);
  assert.equal(cards.length, 1);
  assert.equal(cards[0].appName, 'CodeBridge');
  assert.equal(cards[0].toolName, 'batch_search');
  assert.equal(cards[0].onceButton, allowBtn);
  assert.equal(cards[0].denyButton, denyBtn);
  assert.equal(cards[0].onceLabel, '允许');
});

test('MV3 manifest references existing files and exact PNG icon dimensions', () => {
  const manifest = JSON.parse(fs.readFileSync(path.join(EXT_ROOT, 'manifest.json'), 'utf8'));
  assert.equal(manifest.manifest_version, 3);
  assert.ok(manifest.action, 'manifest must define action');
  assert.ok(manifest.background?.service_worker, 'manifest must define service_worker');

  const checkFile = (rel) => {
    const abs = path.join(EXT_ROOT, rel);
    assert.ok(fs.existsSync(abs), `missing file referenced in manifest: ${rel}`);
    return abs;
  };

  checkFile(manifest.background.service_worker);
  checkFile(manifest.action.default_popup);
  for (const cs of manifest.content_scripts) {
    for (const js of cs.js) checkFile(js);
  }

  for (const [sizeKey, rel] of Object.entries(manifest.icons)) {
    const buf = fs.readFileSync(checkFile(rel));
    // Verify PNG header + IHDR width/height match declared size exactly
    assert.deepEqual(buf.subarray(0, 8), Buffer.from([0x89, 0x50, 0x4e, 0x47, 0x0d, 0x0a, 0x1a, 0x0a]));
    const width = buf.readUInt32BE(16);
    const height = buf.readUInt32BE(20);
    assert.equal(width, Number(sizeKey), `${rel} width must be ${sizeKey}`);
    assert.equal(height, Number(sizeKey), `${rel} height must be ${sizeKey}`);
  }
});
