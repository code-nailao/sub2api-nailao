import assert from 'node:assert/strict';
import { readFile } from 'node:fs/promises';
import test from 'node:test';
import vm from 'node:vm';

const read = name => readFile(new URL(`web/${name}`, import.meta.url), 'utf8');
const script = new vm.Script(await read('studio-appearance.js'));
const css = await read('studio.css');

for (const page of ['studio', 'canvas']) {
  test(`${page} resolves colors before the loading panel and connection module`, async () => {
    const html = await read(`${page}.html`);
    assert.match(html.split('</head>')[0], /<script src="\/ops-assets\/studio-appearance\.js"><\/script>/);
    assert.match(html, /data-state="loading"[^>]*aria-busy="true"/);
    assert.match(css, new RegExp(`body\\[data-surface="${page}"\\]\\s*\\{[^}]*background:\\s*var\\(--studio-bg\\)`));
    assert.match(css, /--studio-bg:\s*var\(--console-page,/);
  });
}

function boot({ frameElement = null, search = '', saved = {}, systemDark = false } = {}) {
  const window = new EventTarget();
  const props = new Map();
  const root = { dataset: {}, style: { setProperty: props.set.bind(props), removeProperty: props.delete.bind(props) } };
  window.frameElement = frameElement;
  window.parent = { getComputedStyle: host => host.style };
  window.matchMedia = () => ({ matches: systemDark });
  script.runInNewContext({ window, Event, document: { documentElement: root }, location: { origin: 'https://main.example', search },
    URLSearchParams, localStorage: { getItem: key => saved[key] }, CSS: { supports: (_, value) => value.startsWith('#') },
    MutationObserver: class {
      constructor(sync) { this.sync = sync; }
      observe(target, options) {
        this.target = target;
        target.addEventListener('change', this.sync);
        if (options.attributeFilter.includes('data-theme-neutral')) target.addEventListener('neutral', this.sync);
      }
      disconnect() { this.target.removeEventListener('change', this.sync); this.target.removeEventListener('neutral', this.sync); }
    },
  });
  return { window, props, dataset: root.dataset };
}

test('only resolved console colors follow the managed parent, including palette-only changes', () => {
  const host = Object.assign(new EventTarget(), { dataset: {}, classList: { contains: name => name === 'dark' } });
  const ownerDocument = { documentElement: host, location: { origin: 'https://main.example' } };
  const colors = { '--console-page': '#090b0e', '--console-active-icon': '#78aaff', '--console-line': 'invalid', '--unrelated': '#abc' };
  const shell = { ownerDocument, style: { getPropertyValue: key => colors[key] || '' } };
  const frameElement = { ownerDocument, closest: selector => selector === '.studio-embed-shell' && shell };
  const { window, dataset, props } = boot({ frameElement, search: '?theme=light' });
  assert.equal(dataset.theme, 'dark');
  assert.deepEqual(Object.fromEntries(props), { '--console-page': '#090b0e', '--console-active-icon': '#78aaff' });
  let syncedPage;
  window.addEventListener('sources:studio-palette', () => { syncedPage = props.get('--console-page'); });
  colors['--console-page'] = '#f7f5f1';
  host.dispatchEvent(new Event('neutral'));
  assert.equal(syncedPage, '#f7f5f1');
  assert.equal(props.get('--console-page'), '#f7f5f1');
  host.dataset.themeColor = 'ink';
  colors['--console-page'] = '#000';
  delete colors['--console-active-icon'];
  host.dispatchEvent(new Event('change'));
  assert.equal(dataset.themeColor, 'ink');
  assert.equal(props.get('--console-page'), '#000');
  assert.equal(props.has('--console-active-icon'), false);
  window.dispatchEvent(new Event('pagehide'));
  colors['--console-page'] = '#fafafa';
  host.dispatchEvent(new Event('change'));
  assert.equal(props.get('--console-page'), '#000');
});

test('direct visits respect explicit mode, saved ink and system fallback when storage is blocked', () => {
  const saved = { theme: 'dark', 'theme-color': 'ink' };
  assert.deepEqual(boot({ saved }).dataset, { theme: 'dark', themeColor: 'ink' });
  assert.equal(boot({ saved, search: '?theme=light' }).dataset.theme, 'light');
  assert.equal(boot({ saved: null, systemDark: true }).dataset.theme, 'dark');
  assert.equal(boot({ saved: { theme: 'invalid', 'theme-color': 'invalid' } }).dataset.theme, 'light');
});
