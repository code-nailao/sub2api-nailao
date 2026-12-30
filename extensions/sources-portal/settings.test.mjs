import test from 'node:test';
import assert from 'node:assert/strict';
import { readFile } from 'node:fs/promises';
import vm from 'node:vm';
import { createRequire } from 'node:module';

// Portal rechecks all submitted values, independent of the browser rules.
const source = await readFile(new URL('./internal/portal/web/studio-settings.js', import.meta.url), 'utf8');
const guideSource = await readFile(new URL('./internal/portal/web/creation-guide.js', import.meta.url), 'utf8');
const context = vm.createContext({});
const session = new vm.SyntheticModule(['authorizedJSON'], function () { this.setExport('authorizedJSON', async () => { throw Error('not called'); }); }, { context });
const module = new vm.SourceTextModule(source, { context });
await module.link(path => path === './creation-guide.js' ? new vm.SourceTextModule(guideSource, { context }) : session);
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
async function displayEditor({ conflict = false, manual = false, mode = "display", extra = [], recommendations = {},
  mediaType, unavailable = false, surface = 'studio', visibility } = {}) {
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
        if (mode === 'image') return { ok: true, data: { revision: 4, writable: true, groups: extra } };
        return conflict ? { ok: false, data: { error: 'source_changed_refresh_page' } } : { ok: true };
      }
      assert.equal(path, ['image', 'video'].includes(mode) ? '/api/studio/admin/registry' : '/api/studio/admin/registry?display=1');
      if (mode === 'image') return { ok: true, data: { revision: 3, writable: true, groups: extra } };
      return { ok: true, data: { revision: 3, writable: true, recommendations, text_visibility: visibility, text_groups_unavailable: unavailable, display_order: manual ? [20, 10] : [],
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
  await settings.link(path => path === './creation-guide.js' ? new vm.SourceTextModule(guideSource, { context: ctx }) : api);
  await settings.evaluate();
  settings.namespace.openGroupSettings({ mode, mediaType, surface, isCurrent: () => true, onSaved: () => { saved = true; } });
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
  get('.display-tab:last-child').click();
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
  get('.display-tab:last-child').click();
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
  { group_id: 50, name: 'Video only', video_eligible: true, video_models: ['video-a'], enabled: false, blockers: [] },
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
  get('.display-tab:last-child').click();
  assert.equal(window.document.querySelectorAll('.display-row').length, 4);
  assert.match(get('.display-row-heading').textContent, /仅视频/);
  assert.equal(get('[aria-label="Unregistered的创作区描述"]'), null);
  get('[aria-label="下移 Video only"]').click();
  await editor.submit();
  assert.deepEqual(writes[0].body, { revision: 3, order: [60, 50, 10, 20] });
  window.close();
});

const shared = { name: 'All media', group_id: 60, enabled: true, blockers: [], video_models: ['v'], video_eligible: true, text_eligible: true };
const textGroup = { name: 'Writer', group_id: 80, enabled: false, text_eligible: true, blockers: ['image_generation_disabled'] };

test('admin can recommend a shared group for one use, clear another, and keep the third unchanged', async () => {
  const editor = await displayEditor({ mediaType: 'video', extra: [shared, textGroup],
    recommendations: { image: [20], video: [60], text: [80] } });
  const { window, get, writes } = editor;
  const toggle = () => get('[aria-label="推荐 All media"]');
  assert.equal(get('.rec-kind[aria-pressed=true]').dataset.kind, 'video');
  assert.equal(toggle().getAttribute('aria-pressed'), 'true');
  get('.rec-tools button').click();
  assert.equal(toggle().getAttribute('aria-pressed'), 'false');
  get('[data-kind=image]').click();
  toggle().click();
  assert.equal(get('.rec-kind[aria-pressed=true] span').textContent, '2');
  get('[data-kind=text]').click();
  assert.equal(toggle().getAttribute('aria-pressed'), 'false');
  assert.equal(get('[aria-label="推荐 Writer"]').getAttribute('aria-pressed'), 'true');
  get('.display-tab:last-child').click();
  assert.equal(get('[aria-label="Writer的创作区描述"]'), null);
  get('.display-tab:first-child').click();
  assert.equal(get('.rec-kind[aria-pressed=true]').dataset.kind, 'text');
  await editor.submit();
  assert.deepEqual(writes, [{ path: '/api/studio/admin/display',
    body: { revision: 3, recommendations: { image: [20, 60], video: [] } } }]);
  assert.equal(editor.saved, true);
  window.close();
});

test('recommendation search and only recommended filter never drop hidden selections or trigger writes', async () => {
  const editor = await displayEditor({ extra: [shared, textGroup], recommendations: { image: [10, 20] } });
  const { window, get, writes } = editor;
  const search = get('.rec-tools input[type=search]');
  const only = get('.rec-tools input[type=checkbox]');
  const names = () => [...window.document.querySelectorAll('.rec-row:not([hidden]) strong')].map(item => item.textContent);
  only.click();
  assert.deepEqual(names(), ['Group A', 'Group B']);
  search.value = 'artists';
  search.dispatchEvent(new window.Event('input'));
  assert.deepEqual(names(), ['Group A']);
  assert.equal(get('.portal-primary').disabled, true);
  get('[aria-label="推荐 Group A"]').click();
  assert.equal(get('.rec-empty').hidden, false);
  assert.deepEqual(writes, []);
  await editor.submit();
  assert.deepEqual(writes[0].body, { revision: 3, recommendations: { image: [20] } });
  window.close();
});

test('one save preserves order and description edits across tabs and retains a recommendation draft on conflict', async () => {
  const editor = await displayEditor({ extra: [textGroup], conflict: true });
  const { window, get, writes } = editor;
  get('[data-kind=text]').click();
  get('[aria-label="推荐 Writer"]').click();
  get('.display-tab:last-child').click();
  get('[aria-label="上移 Group B"]').click();
  get('textarea').value = 'Writing guide';
  get('textarea').dispatchEvent(new window.Event('input'));
  await editor.submit();
  assert.deepEqual(writes[0].body, { revision: 3, order: [20, 10], descriptions: [{ group_id: 20, text: 'Writing guide' }],
    recommendations: { text: [80] } });
  assert.equal(editor.saved, false);
  assert.match(get('.portal-dialog-status').textContent, /重新加载/);
  get('.display-tab:first-child').click();
  assert.equal(get('[aria-label="推荐 Writer"]').getAttribute('aria-pressed'), 'true');
  assert.equal(get('textarea').value, 'Writing guide');
  window.close();
});

test('unavailable recommendations survive other edits and can be removed without a live catalog', async () => {
  const editor = await displayEditor({ mediaType: 'text', unavailable: true, recommendations: { text: [40] } });
  const { window, get, writes } = editor;
  const old = get('.rec-unavailable button');
  assert.match(get('.rec-copy p').textContent, /已保留/);
  old.click();
  assert.equal(get('.portal-primary').disabled, false);
  old.click();
  assert.equal(get('.portal-primary').disabled, true);
  old.click();
  await editor.submit();
  assert.deepEqual(writes[0].body, { revision: 3, recommendations: { text: [] } });
  window.close();
});

const textScope = { surface: 'canvas', mode: 'visibility', mediaType: 'text', extra: [shared, textGroup] };

test('Canvas visibility is separate from recommendations and only the Canvas editor can change it', async () => {
  const opts = { ...textScope, visibility: { mode: 'include', group_ids: [80] }, recommendations: { text: [60] } };
  const studio = await displayEditor({ ...opts, surface: 'studio', mode: 'display' });
  assert.equal(studio.get('.text-scope'), null);
  assert.equal(studio.get('[aria-label="推荐 All media"]'), null);
  assert.match(studio.get('.rec-unavailable p').textContent, /已在画布隐藏/);
  studio.get('[data-kind=image]').click();
  studio.get('[aria-label="推荐 All media"]').click();
  await studio.submit();
  assert.deepEqual(studio.writes[0].body, { revision: 3, recommendations: { image: [60] } });
  studio.window.close();

  const editor = await displayEditor(opts);
  const { window, get, writes } = editor;
  assert.equal(get('.text-scope').hidden, false);
  assert.equal(get('.scope-row input').getAttribute('aria-label'), 'Writer');
  assert.equal(get('.scope-row input').checked, true);
  assert.match(get('.scope-summary strong').textContent, /1 \/ 2/);
  get('.scope-row input[aria-label="All media"]').click();
  get('.display-tab:first-child').click();
  assert.equal(get('[aria-label="推荐 All media"]').getAttribute('aria-pressed'), 'true');
  assert.equal(get('.portal-primary').disabled, false);
  await editor.submit();
  assert.deepEqual(writes[0].body, { revision: 3, text_visibility: { mode: 'include', group_ids: [80, 60] } });
  window.close();
});

test('Canvas visibility bulk actions only affect eligible search matches, keep other selections and retain a conflicting draft', async () => {
  const third = { ...textGroup, group_id: 90, name: 'More writing', platform: 'openai' };
  const editor = await displayEditor({ ...textScope, extra: [shared, textGroup, third], conflict: true });
  const { window, get, writes } = editor;
  const search = get('.text-scope input[type=search]');
  const check = name => get('.scope-row input[aria-label="' + name + '"]');
  const filter = value => {
    search.value = value;
    search.dispatchEvent(new window.Event('input'));
  };
  assert.equal(get('.scope-mode[aria-pressed=true]').dataset.mode, 'all');
  assert.equal(get('.portal-primary').disabled, true);
  get('[data-mode=include]').click();
  assert.match(get('.portal-primary').textContent, /隐藏全部/);
  check('Writer').click();
  filter('OpenAI');
  get('.text-scope .rec-tools button').click();
  assert.equal(check('More writing').checked, true);
  assert.equal(check('Writer').checked, true);
  assert.equal(check('All media').checked, false);
  get('.text-scope .rec-tools button:last-child').click();
  assert.equal(check('More writing').checked, false);
  assert.equal(check('Writer').checked, true);
  filter('');
  get('[data-mode=exclude]').click();
  assert.match(get('.scope-summary strong').textContent, /2 \/ 3/);
  get('.display-tab:first-child').click();
  assert.equal(get('[aria-label="推荐 Writer"]'), null);
  get('[aria-label="推荐 All media"]').click();
  assert.deepEqual(writes, []);
  await editor.submit();
  assert.deepEqual(writes[0].body, { revision: 3, text_visibility: { mode: 'exclude', group_ids: [80] }, recommendations: { text: [60] } });
  assert.match(get('.portal-dialog-status').textContent, /重新加载/);
  get('.display-tab:nth-child(2)').click();
  assert.equal(check('Writer').checked, true);
  assert.equal(get('[data-mode=exclude]').getAttribute('aria-pressed'), 'true');
  window.close();
});

test('all, empty inclusion and unavailable text catalogs have distinct outcomes', async () => {
  const opts = { ...textScope, visibility: { mode: 'include', group_ids: [80] } };
  const all = await displayEditor(opts);
  all.get('[data-mode=all]').click();
  await all.submit();
  assert.deepEqual(all.writes[0].body.text_visibility, { mode: 'all', group_ids: [] });
  all.window.close();

  const none = await displayEditor(opts);
  none.get('.scope-row input').click();
  assert.match(none.get('.portal-primary').textContent, /隐藏全部/);
  await none.submit();
  assert.deepEqual(none.writes[0].body.text_visibility, { mode: 'include', group_ids: [] });
  none.window.close();

  const offline = await displayEditor({ ...opts, unavailable: true, extra: [{ ...textGroup, text_eligible: false }] });
  assert.match(offline.get('.scope-summary').textContent, /暂时无法核对/);
  assert.equal(offline.get('[data-mode=all]').disabled, true);
  assert.equal(offline.get('.scope-row input').checked, true);
  assert.equal(offline.get('.portal-primary').disabled, true);
  offline.get('.display-tab:first-child').click();
  offline.get('[data-kind=image]').click();
  offline.get('[aria-label="推荐 Group A"]').click();
  await offline.submit();
  assert.deepEqual(offline.writes[0].body, { revision: 3, recommendations: { image: [10] } });
  offline.window.close();
});

test('Hub groups support audio recommendations and shared sorting without changing either legacy registry', async () => {
  const hub = { name: 'Hub', group_id: 90, model_hub: {}, source: 'model_hub', locked: true, enabled: true,
    blockers: [], video_eligible: true, video_models: ['clip'], audio_eligible: true, audio_models: ['voice'] };
  const audio = { ...hub, name: 'Speech', group_id: 91, enabled: false, video_eligible: false, video_models: [] };
  const editor = await displayEditor({ mediaType: 'audio', surface: 'canvas', extra: [hub, audio] });
  const { get, window } = editor;
  assert.equal(get('[data-kind=audio]').getAttribute('aria-pressed'), 'true');
  get('[aria-label="推荐 Hub"]').click();
  get('.display-tab:last-child').click();
  const captions = [...window.document.querySelectorAll('.display-row-heading')].map(row => row.textContent);
  assert.match(captions[0], /生图、视频、音频/);
  assert.match(captions[1], /仅音频/);
  await editor.submit();
  assert.deepEqual(editor.writes[0].body, { revision: 3, recommendations: { audio: [90] } });
  window.close();

  const image = await displayEditor({ mode: 'image', extra: [hub,
    { name: 'Ordinary', group_id: 92, source: 'managed', models: ['still'], enabled: true, blockers: [] }] });
  assert.equal(image.window.document.querySelectorAll('.portal-row').length, 1);
  assert.equal(image.get('.portal-row-name').textContent, 'Ordinary');
  await image.submit();
  assert.equal(image.saved, true);
  assert.deepEqual(image.writes[0].body.groups, [{ group_id: 92, enabled: true, models: ['still'] }]);
  image.window.close();

  const legacy = await displayEditor({ mode: 'video', extra: [hub, ...videoRows] });
  assert.equal(legacy.get('[aria-label="Hub"]'), null);
  legacy.get('[aria-label="Video only"] button').click();
  await legacy.submit();
  assert.deepEqual(legacy.writes[0].body.groups, [{ group_id: 60, models: ['video-b'] }]);
  legacy.window.close();
});
