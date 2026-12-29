import test from 'node:test';
import assert from 'node:assert/strict';
import { readFile } from 'node:fs/promises';
import vm from 'node:vm';
import { createRequire } from 'node:module';

// Portal rechecks all submitted values, independent of the browser rules.
const source = await readFile(new URL('./internal/portal/web/studio-settings.js', import.meta.url), 'utf8');
const context = vm.createContext({});
const session = new vm.SyntheticModule(['authorizedJSON'], function () { this.setExport('authorizedJSON', async () => { throw Error('not called'); }); }, { context });
const module = new vm.SourceTextModule(source, { context });
await module.link(() => session);
await module.evaluate();
const { sortCandidates, managedGroups, customPathPrefix, customAddressChoice, customPreview, customAPILabelRequest, customRequest } = module.namespace;
const plain = (value) => JSON.parse(JSON.stringify(value));

test('model candidates list image models first and keep the given order otherwise', () => {
  assert.deepEqual(plain(sortCandidates(['gpt-5', 'gpt-image-2', 'o4', 'grok-imagine-image', 'gemini-3-pro-image-preview'])),
    ['gpt-image-2', 'grok-imagine-image', 'gemini-3-pro-image-preview', 'gpt-5', 'o4']);
});

test('only what the administrator changed becomes a managed group', () => {
  const group = (source, extra = {}) => ({ group_id: 1, name: 'G', source, locked: false, enabled: source !== 'none', models: source === 'none' ? [] : ['a'], blockers: [], ...extra });
  const entry = (group, changes = {}) => ({ group, enabled: group.enabled, models: group.models, dirty: false, reset: false, ...changes });
  const saved = (...entries) => plain(managedGroups(entries));
  // Untouched rows: file and unregistered groups are left to their source.
  assert.deepEqual(saved(entry(group('file')), entry(group('none')), entry(group('file', { locked: true }))), { groups: [] });
  // Managed and overridden rows are kept as they are even when untouched.
  assert.deepEqual(saved(entry(group('managed')), entry(group('override', { group_id: 2, file_models: ['f'] }))),
    { groups: [{ group_id: 1, models: ['a'], enabled: true }, { group_id: 2, models: ['a'], enabled: true }] });
  // Adding a group needs a model; unchecking an empty one saves nothing.
  assert.match(managedGroups([entry(group('none'), { enabled: true, dirty: true })]).error, /至少选择一个模型/);
  assert.deepEqual(saved(entry(group('none'), { enabled: false, dirty: true })), { groups: [] });
  assert.deepEqual(saved(entry(group('none'), { enabled: true, models: ['m'], dirty: true })), { groups: [{ group_id: 1, models: ['m'], enabled: true }] });
  // A file group can be hidden or given other models; put back unchanged, it stays a file group.
  assert.deepEqual(saved(entry(group('file'), { enabled: false, dirty: true })), { groups: [{ group_id: 1, models: ['a'], enabled: false }] });
  assert.deepEqual(saved(entry(group('file'), { models: ['a', 'b'], dirty: true })), { groups: [{ group_id: 1, models: ['a', 'b'], enabled: true }] });
  assert.deepEqual(saved(entry(group('file'), { dirty: true })), { groups: [] });
  // Undo drops the managed entry; a media engine row is never sent.
  assert.deepEqual(saved(entry(group('override', { file_models: ['f'] }), { reset: true }), entry(group('managed'), { reset: true }), entry(group('file', { locked: true }), { dirty: true, enabled: false })), { groups: [] });
});

test('custom requests select a label and derive paths from the platform and interface', () => {
  const base = { keyId: 11, protocol: 'openai_images', apiLabel: 'api', models: ['gpt-image-2'] };
  assert.deepEqual(plain(customRequest(base)), { body: { key_id: 11, protocol: 'openai_images', api_label: 'api', models: ['gpt-image-2'] } });
  assert.equal(customPathPrefix('gemini', 'openai_images'), '/v1');
  assert.equal(customPathPrefix('openai', 'gemini_native'), '/v1beta');
  assert.equal(customPathPrefix('antigravity', 'gemini_native'), '/antigravity/v1beta');
  assert.equal(customPathPrefix('antigravity', 'openai_images'), null);
  assert.equal(customRequest({ ...base, platform: 'antigravity', protocol: 'gemini_native' }).body.api_label, '');
  assert.ok(customRequest({ ...base, platform: 'antigravity' }).error);
  assert.ok(customRequest({ ...base, apiLabel: 'API' }).error);
  assert.ok(customRequest({ ...base, keyId: 0 }).error);
  assert.ok(customRequest({ ...base, protocol: 'unknown' }).error);
  assert.ok(customRequest({ ...base, models: [] }).error);
});

test('saved allowed labels stay selected; removed or old labels use the default', () => {
  assert.deepEqual(plain(customAddressChoice(['api', 'api2'], 'api', 'api2')), { label: 'api2', removed: false });
  assert.deepEqual(plain(customAddressChoice(['api'], 'api', 'api2')), { label: 'api', removed: true });
  assert.deepEqual(plain(customAddressChoice(['api'], 'api', undefined)), { label: 'api', removed: false });
  assert.deepEqual(plain(customAddressChoice([], '', 'api')), { label: '', removed: true });
});

test('previews show the full derived address and editing path', () => {
  assert.equal(customPreview('https://api.main.example', 'openai', 'openai_images'), '路径由系统自动拼接，不需要填写：https://api.main.example/v1/images/generations（编辑：https://api.main.example/v1/images/edits）');
  assert.match(customPreview('https://main.example', 'antigravity', 'gemini_native'), /https:\/\/main.example\/antigravity\/v1beta\/models\/<模型>:generateContent/);
  assert.match(customPreview('https://api.main.example', 'gemini', 'gemini_native'), /\/v1beta\/models\/<模型>:generateContent/);
});

test('admin address validation requires unique lowercase labels and a listed default', () => {
  assert.deepEqual(plain(customAPILabelRequest([], '')), { custom_api_labels: [], custom_api_default: '' });
  assert.equal(customAPILabelRequest(['api', 'api2'], 'api2').custom_api_default, 'api2');
  for (const [labels, chosen] of [[['api', 'api'], 'api'], [['API'], 'API'], [['api'], ''], [[], 'api'], [Array(17).fill('api'), 'api']]) {
    assert.ok(customAPILabelRequest(labels, chosen).error);
  }
});

const { JSDOM } = createRequire(new URL('./webapp/package.json', import.meta.url))('jsdom');
async function displayEditor({ conflict = false, manual = false, mode = "display", extra = [] } = {}) {
  const dom = new JSDOM('<!doctype html><body></body>', { runScripts: 'outside-only' });
  const { window } = dom;
  const ctx = dom.getInternalVMContext();
  window.HTMLDialogElement.prototype.showModal = function () { this.open = true; };
  window.HTMLDialogElement.prototype.close = function () { this.open = false; };
  window.HTMLElement.prototype.scrollIntoView = () => {};
  const get = selector => window.document.querySelector(selector);
  const writes = [];
  let saved = false;
  const api = new vm.SyntheticModule(['authorizedJSON'], function () {
    this.setExport('authorizedJSON', async (path, options) => {
      if (options.method === 'PUT') {
        writes.push({ path, body: plain(options.body) });
        return conflict ? { ok: false, data: { error: 'source_changed_refresh_page' } } : { ok: true };
      }
      assert.equal(path, '/api/studio/admin/registry');
      return { ok: true, data: { revision: 3, writable: true, display_order: manual ? [20, 10] : [],
        video_candidates: ['video-a', 'video-b'], groups: [
          ...extra,
          { name: 'Group A', group_id: 10, description: 'Original', display_description: 'For artists', enabled: true, blockers: [] },
          { name: 'Group B', group_id: 20, locked: true, enabled: true, blockers: [] },
          { name: 'Disabled', group_id: 30, enabled: false, blockers: [] },
          { name: 'Hidden', group_id: 40, enabled: true, blockers: ['group_missing'] },
        ] } };
    });
  }, { context: ctx });
  const settings = new vm.SourceTextModule(source, { context: ctx });
  await settings.link(() => api);
  await settings.evaluate();
  settings.namespace.openGroupSettings({ mode, isCurrent: () => true, onSaved: () => { saved = true; } });
  await new Promise(resolve => setImmediate(resolve));
  return { window, get, writes, get saved() { return saved; },
    async submit() {
      get('.portal-primary').click();
      await new Promise(resolve => setImmediate(resolve));
    } };
}

test('display changes submit just order and edited descriptions, including file-managed groups', async () => {
  const editor = await displayEditor();
  const { window, get, writes } = editor;
  assert.equal(window.document.querySelectorAll('.display-row').length, 2);
  assert.equal(get('.portal-primary').disabled, true);
  assert.equal(get('.display-source p').textContent, 'Original');
  assert.equal(get('textarea').value, 'For artists');
  get('[aria-label="上移 Group B"]').click();
  assert.equal(get('.display-row strong').textContent, 'Group B');
  const description = get('textarea');
  description.value = '  For designers  ';
  description.dispatchEvent(new window.Event('input'));
  await editor.submit();
  assert.equal(editor.saved, true);
  assert.equal(get('dialog'), null);
  assert.deepEqual(writes, [{ path: '/api/studio/admin/display',
    body: { revision: 3, order: [20, 10], descriptions: [{ group_id: 20, text: 'For designers' }] } }]);
  window.close();
});

test('resetting description retains manual order, and a conflict keeps the draft', async () => {
  const editor = await displayEditor({ conflict: true, manual: true });
  const { window, get, writes } = editor;
  assert.equal(get('.display-row strong').textContent, 'Group B');
  get('[aria-label="Group A沿用主站描述"]').click();
  await editor.submit();
  assert.deepEqual(writes[0].body, { revision: 3, descriptions: [{ group_id: 10, text: '' }] });
  assert.equal(editor.saved, false);
  assert.match(get('.portal-dialog-status').textContent, /重新加载/);
  assert.equal(get('[aria-label="Group A的创作区描述"]').value, '');
  assert.equal(get('.display-source p').textContent, '未填写');
  get('.display-toolbar button').click();
  await editor.submit();
  assert.deepEqual(writes[1].body.order, []);
  window.close();
});


const videoRows = [
  { group_id: 50, name: 'Video only', video_eligible: true, video_models: ['video-a'], blockers: ['image_generation_disabled'] },
  { group_id: 60, name: 'Both', enabled: true, models: ['image'], video_eligible: true, video_models: ['video-b'], blockers: [] },
  { group_id: 70, name: 'Unregistered', video_eligible: true, video_models: [], blockers: [] },
];

test('video settings only submit explicitly selected video models and preserve the rest', async () => {
  const editor = await displayEditor({ mode: 'video', extra: videoRows });
  const { window, get, writes } = editor;
  assert.equal(window.document.querySelectorAll('.portal-row').length, 3);
  assert.equal(get('.portal-primary').disabled, true);
  assert.equal(get('[aria-label="Video only"] button').getAttribute('aria-pressed'), 'true');
  get('[aria-label="Unregistered"] button').click();
  get('[aria-label="Video only"] button').click();
  await editor.submit();
  assert.equal(editor.saved, true);
  assert.deepEqual(writes, [{ path: '/api/studio/admin/video-groups', body: { revision: 3,
    groups: [{ group_id: 60, models: ['video-b'] }, { group_id: 70, models: ['video-a'] }] } }]);
  assert.equal(get('dialog'), null);
  window.close();
});

test('unavailable video entries must be removed explicitly and conflicts leave changes visible', async () => {
  const missing = { group_id: 80, name: 'Missing', video_models: ['video-b'], video_eligible: false };
  const editor = await displayEditor({ mode: 'video', extra: [videoRows[0], missing], conflict: true });
  const { window, get, writes } = editor;
  get('[aria-label="Video only"] button').click();
  assert.equal(get('.portal-primary').disabled, true);
  get('[aria-label="Missing"] button').click();
  await editor.submit();
  assert.deepEqual(writes[0].body, { revision: 3, groups: [] });
  assert.equal(editor.saved, false);
  assert.match(get('.portal-dialog-status').textContent, /重新加载/);
  assert.equal(get('[aria-label="Video only"] button').getAttribute('aria-pressed'), 'false');
  window.close();
});

test('display ordering includes video-only groups, with a single row for shared groups', async () => {
  const editor = await displayEditor({ extra: videoRows });
  const { window, get, writes } = editor;
  assert.equal(window.document.querySelectorAll('.display-row').length, 4);
  assert.match(get('.display-row-heading').textContent, /仅视频/);
  assert.equal(get('[aria-label="Unregistered的创作区描述"]'), null);
  get('[aria-label="下移 Video only"]').click();
  await editor.submit();
  assert.deepEqual(writes[0].body, { revision: 3, order: [60, 50, 10, 20] });
  window.close();
});
