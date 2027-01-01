import assert from 'node:assert/strict';
import test from 'node:test';
import { createRequire } from 'node:module';
import vm from 'node:vm';
import { readFile } from 'node:fs/promises';
import { CUSTOM_ID, guideKey, storageFixture } from './creation-guide.fixture.mjs';

const source = await readFile(new URL('./internal/portal/web/creation-guide.js', import.meta.url), 'utf8');

async function helpers(preferences = {}, surface = 'studio') {
  const storage = storageFixture(surface, preferences);
  const module = new vm.SourceTextModule(source, { context: vm.createContext({ localStorage: storage.localStorage }) });
  await module.link(() => assert.fail('The picker helpers have no dependencies'));
  await module.evaluate();
  return { ...storage, ...module.namespace };
}

function group(id, keys = [], overrides = {}) {
  return { id, name: `Group ${id}`, description: `Image workflow for ${id}`, keys, ...overrides };
}

test('the picker favors a reusable key and keeps the group order within each recommendation tier', async () => {
  const { choices } = await helpers();
  const data = { user_id: 9, groups: [
    group(1),
    group(2, [], { recommended: true }),
    group(3, [guideKey(32), guideKey(31)], { bound_key_id: 31 }),
    group(4, [], { recommended: true }),
    group(5, [{ ...guideKey(51), last_used_at: '2026-12-21T00:00:00Z' }, { ...guideKey(52), last_used_at: '2026-12-22T00:00:00Z' }]),
    group(6, [], { create_blocked: true, bound_key_id: 61, recommended: true }),
  ] };
  const result = choices(data, 'studio');
  assert.deepEqual(Array.from(result.groups, item => item.id), [3, 5, 2, 4, 1, 6]);
  assert.deepEqual(Array.from(result.groups.filter(item => item.recommended), item => item.id), [2, 4]);
  assert.deepEqual(Array.from(result.groups[0].keys, key => key.id), [31, 32]);
  assert.deepEqual(Array.from(result.groups[1].keys, key => key.id), [52, 51]);
  assert.deepEqual(data.groups[2].keys.map(key => key.id), [32, 31]);
  assert.equal(result.resume, null);
});

test('only this account and surface can reconnect automatically with a still-usable exact key', async () => {
  const { choices, rememberChoice, values } = await helpers({
    saved: { group: 2, key: 22 }, otherSaved: { group: 1, key: 11 },
  });
  const groups = [group(1, [guideKey(11)]), group(2, [guideKey(21), guideKey(22)], { bound_key_id: 21 })];
  const resumed = choices({ user_id: 9, groups }, 'studio');
  assert.deepEqual({ ...resumed.resume }, { group_id: 2, key_id: 22 });
  assert.deepEqual(Array.from(resumed.groups[0].keys, key => key.id), [22, 21]);

  const stale = choices({ user_id: 9, groups: [groups[0], group(2, [guideKey(21)])] }, 'studio');
  assert.equal(stale.resume, null);
  assert.equal(stale.stale, true);

  const otherUser = choices({ user_id: 10, groups }, 'studio');
  assert.equal(otherUser.resume, null);
  assert.equal(otherUser.stale, false);

  const anotherSurface = await helpers({ otherSaved: { group: 2, key: 22 } }, 'canvas');
  const preselected = anotherSurface.choices({ user_id: 9, groups }, 'canvas');
  assert.equal(preselected.groups[0].keys[0].id, 22);
  assert.equal(preselected.resume, null);

  rememberChoice(9, 'studio', { selectedConnectionId: 'group-2-key-21', authorizationKeyId: 21, connections: [{ credential: 'secret-fixture' }] });
  assert.deepEqual(JSON.parse(values.get('sources:creation:9:studio')), { group: 2, key: 21 });
});

test('legacy selections only preselect eligible connections and custom choices use their reserved ID', async () => {
  const { choices, boundConnection } = await helpers({ remembered: '2' });
  const groups = [group(1, [guideKey(11)]), group(2, [guideKey(21)])];
  const legacy = choices({ user_id: 9, groups }, 'studio');
  assert.equal(legacy.groups[0].id, 2);
  assert.equal(legacy.resume, null);
  assert.equal(boundConnection({ groups }, 2), null);
  const custom = { enabled: true, configured: true, usable: true, group_id: CUSTOM_ID, key: guideKey(99), models: ['custom-image'] };
  const fresh = await helpers({ saved: { group: CUSTOM_ID, key: 99 } });
  const current = fresh.choices({ user_id: 9, groups, custom }, 'studio');
  assert.deepEqual({ ...current.resume }, { group_id: CUSTOM_ID });
  assert.deepEqual(current.groups[0].models, ['custom-image']);
  const unusable = fresh.choices({ user_id: 9, groups, custom: { ...custom, usable: false } }, 'studio');
  assert.equal(unusable.resume, null);
  assert.equal(unusable.stale, true);
});

test('task restoration accepts old and key-specific IDs within the safe integer range', async () => {
  const { parseConnection } = await helpers();
  assert.deepEqual({ ...parseConnection(`group-${CUSTOM_ID}`) }, { group_id: CUSTOM_ID });
  assert.deepEqual({ ...parseConnection('group-26-key-2698') }, { group_id: 26, key_id: 2698 });
  assert.deepEqual({ ...parseConnection('video-group-26-key-2698') }, { group_id: 26, key_id: 2698, media_type: 'video' });
  assert.deepEqual({ ...parseConnection('text-group-26-key-2699') }, { group_id: 26, key_id: 2699, media_type: 'text' });
  for (const invalid of [null, 'text-group-26', 'text-group-26-key-0', 'video-text-group-26-key-2699',
    'group-0', 'group-26-key-0', 'group-26-key-06', 'group-26-key-9007199254740992', 'group-9007199254740992', 'group-1/restore',
    'video-group-26', 'video-group-26-key-0', 'video-group-1-key-9007199254740992', 'video-video-group-1-key-1']) {
    assert.equal(parseConnection(invalid), null, String(invalid));
  }
});

// The page uses a native modal. jsdom supplies the DOM and form controls, but
// not the browser's top layer and scroll behavior.
const { JSDOM } = createRequire(new URL('./webapp/package.json', import.meta.url))('jsdom');

async function openGuide(groups, { admin = false, initialId, surface = 'studio', data = {}, launch, ...view } = {}) {
  const dom = new JSDOM('<!doctype html><body></body>', { url: 'https://main.example/' + surface, runScripts: 'outside-only' });
  const { window } = dom;
  window.HTMLDialogElement.prototype.showModal = function () { this.open = true; };
  window.HTMLDialogElement.prototype.close = function () { this.open = false; };
  window.HTMLElement.prototype.scrollIntoView = () => {};
  const entry = new vm.SourceTextModule(source, { context: dom.getInternalVMContext() });
  await entry.link(() => assert.fail('unexpected import'));
  await entry.evaluate();
  const selected = [], refreshed = [], managed = [];
  const picker = entry.namespace.creationGuide(surface, {
    launch,
    choose: body => selected.push(JSON.parse(JSON.stringify(body))),
    manage: (mode, type) => { selected.push(mode); managed.push([mode, type]); },
    refresh: (_, type) => refreshed.push(type),
  });
  picker.show({ custom: { enabled: true }, can_manage: admin, ...data }, { groups, initialId }, view);
  assert.equal(window.document.querySelector('.guide-billing'), null);
  assert.doesNotMatch(window.document.querySelector('dialog').textContent, /按所选分组计费/);
  const get = s => window.document.querySelector(s);
  const check = id => get('input[type=checkbox][value="' + id + '"]');
  const key = id => check(id).closest('.guide-option').querySelector('select');
  const tab = type => get('[data-media="' + type + '"]').click();
  return { window, picker, selected, refreshed, managed, get, check, key, tab };
}

test('the displayed personal key is selected by ID and untrusted labels are text', async () => {
  const { window, picker, selected, get } = await openGuide([group(27, [guideKey(23), guideKey(24)],
    { name: '<img src=x>', description: '<script>untrusted</script>', models: ['image-a'], recommended: true })]);
  assert.equal(get('img,script'), null);
  assert.equal(get('.guide-name b').textContent, '<img src=x>');
  assert.equal(get('.guide-description').textContent, '<script>untrusted</script>');
  assert.equal(get('.guide-name small.guide-recommended').textContent, '推荐');
  assert.equal(get('.guide-name small.guide-has-key').textContent, '已有密钥');
  assert.equal(get('.guide-go').textContent, '进入图片工作台');
  assert.equal(get('[data-action=admin]').hidden, true);
  const key = get('#guide-key');
  assert.ok(!key.hidden && key.value === '23');
  key.value = '24';
  assert.equal(selected.length, 0);
  get('.guide-go').click();
  assert.deepEqual(selected, [{ group_id: 27, key_id: 24 }]);
  assert.equal(picker.open, false);
  window.close();
});

test('Studio remembers draft keys per group through refresh, but never replaces a revoked key', async () => {
  const data = { user_id: 9 };
  const groups = [group(1, [guideKey(11), guideKey(12)]), group(2, [guideKey(21)])];
  const { window, get, picker, selected } = await openGuide(groups, { data });
  const choose = value => {
    get('#guide-key').value = value;
    get('#guide-key').dispatchEvent(new window.Event('change'));
  };
  choose('12');
  get('input[value="2"]').click();
  assert.equal(get('#guide-key').value, '21');
  get('input[value="1"]').click();
  assert.equal(get('#guide-key').value, '12');
  get('[data-action=refresh]').click();
  picker.show(data, { groups }, { preferredId: 1 });
  assert.equal(get('#guide-key').value, '12');
  get('[data-action=refresh]').click();
  picker.show(data, { groups: [group(1, [guideKey(11)])] }, { preferredId: 1 });
  get('.guide-go').click();
  assert.deepEqual(selected, []);
  choose('11');
  get('.guide-go').click();
  assert.deepEqual(selected, [{ group_id: 1, key_id: 11 }]);
  window.close();
});

test('Studio waits for a new choice if a refresh loses the current group or its last key', async () => {
  for (const remaining of [[group(2)], [group(1), group(2)]]) {
    const data = { user_id: 9 };
    const { window, get, picker, selected } = await openGuide([group(1, [guideKey(11)]), group(2)], { data });
    picker.show(data, { groups: remaining, initialId: 2 });
    assert.equal(get('input:checked'), null);
    assert.equal(get('.guide-note').hidden, false);
    get('.guide-go').click();
    assert.deepEqual(selected, []);
    get('input[value="2"]').click();
    assert.equal(get('.guide-go').disabled, false);
    get('.guide-go').click();
    assert.deepEqual(selected, [{ group_id: 2, create_key: true }]);
    window.close();
  }
});

test('Studio stays single-select and image-only even when passed all Canvas options', async () => {
  const { window, get, selected } = await openGuide([group(1, [guideKey(11)]), group(4, [guideKey(41)])], {
    admin: true, mediaType: 'text', videoOptions: { groups: [group(2)] }, textOptions: { groups: [group(3)] },
    selectedChoices: [{ group_id: 3, media_type: 'text', key_id: 31 }],
  });
  assert.equal(get('.guide-media:not([hidden])'), null);
  assert.equal(get('[data-action=video-admin]:not([hidden])'), null);
  assert.equal(get('input[value="2"],input[value="3"],input[type=checkbox]'), null);
  get('input[type=radio][value="4"]').click();
  assert.equal(get('input[value="1"]').checked, false);
  get('.guide-go').click();
  assert.deepEqual(selected, [{ group_id: 4, key_id: 41 }]);
  window.close();
});

test('each Canvas tab has its own exact key preference and never borrows a custom image connection', async () => {
  const { choices, rememberChoice, values } = await helpers({ saved: { group: 2, key: 21 } }, 'canvas');
  const shared = group(2, [guideKey(21), guideKey(22), guideKey(23)]);
  const data = { user_id: 9, groups: [shared], video_groups: [shared], text_groups: [shared],
    custom: { enabled: true, configured: true, usable: true, group_id: CUSTOM_ID, key: guideKey(99) } };
  for (const [type, key] of [['text', 23], ['video', 22]]) {
    rememberChoice(9, 'canvas', { selectedConnectionId: type + '-group-2-key-' + key, authorizationKeyId: key });
    const options = choices(data, 'canvas-' + type);
    assert.deepEqual(Array.from(options.groups, row => row.id), [2]);
    assert.equal(options.groups[0].keys[0].id, key);
    assert.deepEqual({ ...options.resume }, { group_id: 2, key_id: key, media_type: type });
    assert.deepEqual(JSON.parse(values.get('sources:creation:9:canvas-' + type)), { group: 2, key });
  }
  assert.deepEqual({ ...choices(data, 'canvas').resume }, { group_id: 2, key_id: 21 });
  assert.equal(choices({ ...data, text_groups: [] }, 'canvas-text').resume, null);
});

test('only the initial embedded Canvas confirmation offers a new tab, and opting out survives a refresh', async () => {
  const data = { user_id: 9 };
  const groups = [group(1, [guideKey(11)])];
  const options = { groups, initialId: 1 };
  const standaloneUrl = 'https://main.example/custom/canvas?studio_view=standalone';
  const launches = [];
  const launch = body => launches.push(JSON.parse(JSON.stringify(body)));
  const { get, window, picker, selected } = await openGuide(groups, { surface: 'canvas', initialId: 1, data, launch, standaloneUrl });
  const toggle = () => get('.guide-new-tab input');
  assert.equal(toggle().checked, true);
  assert.equal(get('[data-action=standalone]'), null);
  assert.deepEqual(launches, []);
  get('.guide-go').click();
  assert.deepEqual(launches, [[{ group_id: 1, key_id: 11 }]]);
  assert.deepEqual(selected, []);
  picker.show(data, options, { standaloneUrl });
  toggle().click();
  picker.show(data, options, { standaloneUrl });
  assert.equal(toggle().checked, false);
  get('.guide-go').click();
  assert.deepEqual(selected, launches);
  picker.show(data, options, { standaloneUrl, switching: true });
  assert.equal(toggle(), null);
  picker.close();
  picker.show(data, options);
  assert.equal(toggle(), null);
  window.close();
});

test('a first-visit suggestion follows the current Canvas tab without creating keys or including other tabs', async () => {
  const { window, get, picker, selected, tab, check } = await openGuide([group(1)], {
    surface: 'canvas', initialId: 1,
    videoOptions: { groups: [group(2)], initialId: 2 },
    textOptions: { groups: [group(3, [guideKey(31)], { models: ['fixture-text-model'] })], initialId: 3 },
  });
  assert.equal(check(1).checked, true);
  tab('video');
  assert.equal(check(2).checked, true);
  assert.match(get('.guide-go').textContent, /创建密钥/);
  tab('text');
  assert.equal(picker.mediaType, 'text');
  assert.equal(check(3).checked, true);
  assert.equal(get('[data-media][aria-pressed=true]').dataset.media, 'text');
  assert.doesNotMatch(get('.guide-options').textContent, /fixture-text-model/);
  assert.doesNotMatch(get('.guide-go').textContent, /创建密钥/);
  assert.deepEqual(selected, []);
  get('.guide-go').click();
  assert.deepEqual(selected, [[{ group_id: 3, key_id: 31, media_type: 'text' }]]);
  assert.equal(picker.open, false);
  window.close();
});

test('Canvas confirms multiple groups and distinct keys for each use of the same group together', async () => {
  const shared = group(2, [guideKey(21), guideKey(22), guideKey(23)]);
  const { window, get, key, check, tab, selected } = await openGuide([group(1, [guideKey(11)]), shared], {
    surface: 'canvas', switching: true, selectedChoices: [{ group_id: 1, key_id: 11 }],
    videoOptions: { groups: [shared] }, textOptions: { groups: [shared, group(3, [guideKey(31)])] },
  });
  assert.equal(check(1).checked, true);
  assert.equal(check(2).checked, false);
  check(2).click();
  for (const [kind, choice] of [['video', '22'], ['text', '23']]) {
    tab(kind);
    assert.equal(check(2).checked, false);
    key(2).value = choice;
    key(2).dispatchEvent(new window.Event('change'));
    assert.equal(check(2).checked, true);
  }
  check(3).click();
  for (const [kind, selection, count] of [['image', '21', '2'], ['text', '23', '2'], ['video', '22', '1']]) {
    tab(kind);
    assert.equal(get('[data-media=' + kind + '] span').textContent, count);
    assert.equal(check(2).checked, true);
    assert.equal(key(2).value, selection);
  }
  assert.deepEqual(selected, []);
  get('.guide-go').click();
  assert.deepEqual(selected, [[
    { group_id: 1, key_id: 11 }, { group_id: 2, key_id: 21 },
    { group_id: 2, key_id: 22, media_type: 'video' }, { group_id: 2, key_id: 23, media_type: 'text' },
    { group_id: 3, key_id: 31, media_type: 'text' },
  ]]);
  window.close();
});

test('Canvas refresh keeps the draft across media, including an explicit key creation and text filters', async () => {
  const data = { user_id: 9 };
  const groups = [group(1, [guideKey(11), guideKey(12)]), group(2)];
  const view = {
    videoOptions: { groups: [group(3, [guideKey(31)])] },
    textOptions: { groups: [group(4, [guideKey(41)], { platform: 'openai' }), group(5), group(6), group(7), group(8)] },
  };
  const { window, get, picker, selected, check, key, tab } = await openGuide(groups, { surface: 'canvas', data, ...view });
  key(1).value = '12';
  key(1).dispatchEvent(new window.Event('change'));
  check(2).click();
  tab('video');
  check(3).click();
  tab('text');
  check(4).click();
  get('[data-provider=openai]').click();
  get('.guide-search').value = 'Group 4';
  get('.guide-search').dispatchEvent(new window.Event('input'));
  get('[data-action=refresh]').click();
  picker.show(data, { groups }, { ...view, mediaType: picker.mediaType });
  assert.equal(picker.mediaType, 'text');
  assert.equal(get('.guide-search').value, 'Group 4');
  assert.equal(get('[data-provider=openai]').getAttribute('aria-pressed'), 'true');
  assert.equal(check(4).checked, true);
  tab('image');
  assert.equal(key(1).value, '12');
  assert.deepEqual(selected, []);
  get('.guide-go').click();
  assert.deepEqual(selected, [[{ group_id: 1, key_id: 12 }, { group_id: 2, create_key: true },
    { group_id: 3, key_id: 31, media_type: 'video' }, { group_id: 4, key_id: 41, media_type: 'text' }]]);
  window.close();
});

test('Canvas refresh honors deselection and never substitutes a missing key or turns it into a creation', async () => {
  const data = { user_id: 9 };
  const options = { groups: [group(1, [guideKey(11)]), group(2, [guideKey(21)])], initialId: 1 };
  const { window, picker, get, check, selected } = await openGuide(options.groups, { surface: 'canvas', data, initialId: 1 });
  check(1).click();
  get('[data-action=refresh]').click();
  picker.show(data, options);
  assert.equal(get('.guide-go').disabled, true);
  check(1).click();
  check(2).click();
  get('[data-action=refresh]').click();
  picker.show(data, { groups: [group(1, [guideKey(12)]), group(2)], initialId: 1 });
  assert.equal(check(1).checked, false);
  assert.equal(check(2).checked, false);
  get('.guide-go').click();
  assert.deepEqual(selected, []);
  window.close();
});

test('Canvas keeps a draft during an interrupted refresh and revalidates text when the catalog returns', async () => {
  const data = { user_id: 9 };
  const textOptions = { groups: [group(3, [guideKey(31)])] };
  const options = { groups: [group(1, [guideKey(11)])] };
  const { window, get, picker, selected, check, tab } = await openGuide(options.groups, { surface: 'canvas', data, textOptions });
  check(1).click();
  tab('text');
  check(3).click();
  assert.equal(picker.refreshFailed(), true);
  assert.match(get('.guide-note').textContent, /已保留/);
  assert.equal(check(3).checked, true);
  picker.show({ ...data, text_groups_unavailable: true }, options);
  assert.equal(check(3), null);
  assert.match(get('.guide-media-empty').textContent, /刷新/);
  picker.show(data, options, { textOptions });
  assert.equal(check(3).checked, true);
  get('.guide-go').click();
  assert.deepEqual(selected, [[{ group_id: 1, key_id: 11 }, { group_id: 3, key_id: 31, media_type: 'text' }]]);
  window.close();
});

test('Canvas draft stays inside one open dialog and one account', async () => {
  const data = { user_id: 9 };
  const options = { groups: [group(1), group(2)] };
  const { window, get, check, picker } = await openGuide(options.groups, { surface: 'canvas', data, switching: true });
  check(1).click();
  get('.guide-close').click();
  picker.show(data, options, { switching: true });
  assert.equal(check(1).checked, false);
  check(2).click();
  get('[data-action=refresh]').click();
  picker.show({ user_id: 10 }, options, { switching: true });
  assert.equal(check(2).checked, false);
  window.close();
});

test('unchecking an existing connection only removes that entry and an empty selection cannot be saved', async () => {
  const { window, get, key, check, tab, selected } = await openGuide([group(1, [guideKey(11), guideKey(12)])], {
    surface: 'canvas', switching: true,
    selectedChoices: [{ group_id: 1, key_id: 12 }, { group_id: 2, key_id: 22, media_type: 'text' }],
    textOptions: { groups: [group(2, [guideKey(22)])] },
  });
  assert.equal(key(1).value, '12');
  check(1).click();
  assert.equal(get('.guide-go').disabled, false);
  tab('text');
  assert.equal(check(2).checked, true);
  check(2).click();
  assert.equal(get('.guide-go').disabled, true);
  get('.guide-go').click();
  assert.deepEqual(selected, []);
  tab('image');
  assert.equal(check(1).checked, false);
  check(1).click();
  get('.guide-go').click();
  assert.deepEqual(selected, [[{ group_id: 1, key_id: 12 }]]);
  window.close();
});

test('a stale Canvas key is not silently replaced, and groups with blocked creation are disabled', async () => {
  const { window, get, check, selected } = await openGuide([
    group(1, [guideKey(12)]), group(2, [], { create_blocked: true }), group(3, [guideKey(31)]),
  ], { surface: 'canvas', switching: true, selectedChoices: [{ group_id: 1, key_id: 11 }, { group_id: 3, key_id: 31 }] });
  assert.equal(get('.guide-note').hidden, false);
  assert.equal(check(1).checked, false);
  assert.equal(check(2).disabled, true);
  assert.equal(get('.guide-row-key a').getAttribute('href'), '/keys');
  check(2).click();
  get('.guide-go').click();
  assert.deepEqual(selected, [[{ group_id: 3, key_id: 31 }]]);
  window.close();
});

test('Canvas search matches names and descriptions while preserving hidden selections', async () => {
  const groups = Array.from({ length: 8 }, (_, i) => group(i + 1, [guideKey(i + 11)]));
  groups[5].description = 'Landscape';
  const { window, get, check, tab, selected } = await openGuide(groups, { surface: 'canvas', initialId: 1 });
  const search = get('.guide-search');
  assert.equal(search.hidden, false);
  const filter = query => {
    search.value = query;
    search.dispatchEvent(new window.Event('input'));
    return [...window.document.querySelectorAll('.guide-option:not([hidden]) input')].map(item => item.value);
  };
  assert.deepEqual(filter('  landscape  '), ['6']);
  check(6).click();
  assert.deepEqual(filter('group 1'), ['1']);
  assert.deepEqual(filter('absent'), []);
  assert.equal(get('.guide-media-empty').hidden, false);
  tab('text');
  tab('image');
  assert.equal(search.value, '');
  assert.equal(check(1).checked, true);
  assert.equal(check(6).checked, true);
  get('.guide-go').click();
  assert.deepEqual(selected, [[{ group_id: 1, key_id: 11 }, { group_id: 6, key_id: 16 }]]);
  window.close();
});

test('only administrators can configure video and text groups and empty tabs do not reuse image keys', async () => {
  for (const admin of [false, true]) {
    const { window, get, key, selected, tab, refreshed, managed } = await openGuide([group(1, [guideKey(11)])], {
      surface: 'canvas', admin, initialId: 1, videoOptions: { groups: [] }, textOptions: { groups: [] },
    });
    assert.equal(get('[data-action=admin]').hidden, !admin);
    assert.equal(get('[data-action=display]').hidden, !admin);
    assert.equal(get('[data-action=video-admin]').hidden, true);
    tab('text');
    assert.match(get('.guide-media-empty').textContent, admin ? /文本可见范围/ : /联系管理员/);
    assert.equal(get('[data-action=text-admin]').hidden, !admin);
    assert.equal(get('[data-action=custom]').hidden, true);
    assert.equal(get('[data-action=admin]').hidden, true);
    assert.equal(get('[data-action=video-admin]').hidden, true);
    get('.guide-go').click();
    assert.deepEqual(refreshed, admin ? [] : ['text']);
    if (admin) assert.deepEqual(managed, [['visibility', 'text']]);
    tab('video');
    assert.equal(get('[data-action=text-admin]').hidden, true);
    assert.equal(get('.guide-options select'), null);
    assert.equal(get('[data-action=video-admin]').hidden, !admin);
    assert.match(get('.guide-media-empty').textContent, /视频分组/);
    get('.guide-go').click();
    if (admin) {
      assert.deepEqual(selected, ['visibility', 'video']);
    } else {
      assert.deepEqual(refreshed, ['text', 'video']);
      assert.deepEqual(selected, []);
    }
    tab('image');
    assert.equal(key(1).value, '11');
    window.close();
  }
});

test('Canvas distinguishes unavailable text metadata from a user with no eligible text groups', async () => {
  const { window, get, selected, refreshed } = await openGuide([], {
    surface: 'canvas', admin: true, mediaType: 'text', textOptions: { groups: [] }, data: { text_groups_unavailable: true },
  });
  assert.match(get('.guide-media-empty').textContent, /刷新/);
  get('.guide-go').click();
  assert.deepEqual(refreshed, ['text']);
  assert.deepEqual(selected, []);
  window.close();
});

test('a missing text selection never changes a checked image on the same group or preselects a replacement', async () => {
  const kept = { group_id: 1, key_id: 11 };
  const { window, get, selected, check, tab, managed } = await openGuide([group(1, [guideKey(11)])], {
    surface: 'canvas', switching: true, admin: true, initialId: 1,
    textOptions: { groups: [group(2, [guideKey(22)])], initialId: 2 },
    selectedChoices: [kept, { ...kept, media_type: 'text' }],
  });
  assert.equal(get('.guide-note').hidden, true);
  assert.equal(check(1).checked, true);
  tab('text');
  assert.match(get('.guide-note').textContent, /不可用/);
  assert.equal(check(1), null);
  assert.equal(check(2).checked, false);
  get('[data-action=text-admin]').click();
  assert.deepEqual(managed, [['visibility', 'text']]);
  get('.guide-go').click();
  assert.deepEqual(selected, ['visibility', [kept]]);
  window.close();
});

test('the Canvas summary counts new keys once per group and confirmation names each selected use', async () => {
  const shared = group(3, [], { models: ['fixture-video-model'] });
  const { window, get, selected, tab, check } = await openGuide([shared], {
    surface: 'canvas', admin: true, switching: true, mediaType: 'video', videoOptions: { groups: [shared], initialId: 3 },
    textOptions: { groups: [shared, group(4)], initialId: 3 },
  });
  assert.equal(get('[data-action=video-admin]').hidden, false);
  assert.equal(get('.guide-options select'), null);
  assert.doesNotMatch(get('.guide-options').textContent, /fixture-video-model/);
  check(3).click();
  assert.match(get('.guide-go').textContent, /创建密钥/);
  tab('image');
  check(3).click();
  tab('text');
  check(3).click();
  assert.match(get('.guide-detail').textContent, /1 个分组/);
  check(4).click();
  assert.match(get('.guide-detail').textContent, /2 个分组/);
  assert.doesNotMatch(get('.guide-detail').textContent, /有效期|到期|过期|\d+\s*天/);
  assert.deepEqual(selected, []);
  get('.guide-go').click();
  assert.deepEqual(selected, [[
    { group_id: 3, media_type: 'video', create_key: true }, { group_id: 3, create_key: true },
    { group_id: 3, media_type: 'text', create_key: true }, { group_id: 4, media_type: 'text', create_key: true },
  ]]);
  window.close();
});

test('closing a multi-select draft discards new key requests without mutating existing preferences', async () => {
  const existing = [{ group_id: 1, key_id: 11 }];
  const { window, get, check, key, tab, selected } = await openGuide([group(1, [guideKey(11), guideKey(12)])], {
    surface: 'canvas', switching: true, selectedChoices: existing,
    textOptions: { groups: [group(2)], initialId: 2 },
  });
  key(1).value = '12';
  key(1).dispatchEvent(new window.Event('change'));
  tab('text');
  check(2).click();
  get('.guide-close').click();
  assert.equal(get('dialog'), null);
  assert.deepEqual(existing, [{ group_id: 1, key_id: 11 }]);
  assert.deepEqual(selected, []);
  window.close();
});

test('the creation action appears only for an eligible group without a key', async () => {
  const { window, selected, get } = await openGuide([group(1, [guideKey(12)]), group(2, [], { create_blocked: true }), group(3)]);
  get('input[value="2"]').click();
  assert.match(get('.guide-go').textContent, /管理密钥/);
  get('input[value="3"]').click();
  assert.equal(get('#guide-key').hidden, true);
  assert.equal(get('#guide-key').options.length, 0);
  const hint = get('.guide-detail[aria-hidden="false"]').textContent;
  assert.match(hint, /创建.*密钥.*撤销/);
  assert.doesNotMatch(hint, /有效期|到期|过期|\d+\s*天/);
  assert.equal(selected.length, 0);
  get('.guide-go').click();
  assert.deepEqual(selected, [{ group_id: 3, create_key: true }]);
  window.close();
});

test('a picker can be dismissed while switching and is removed on session lock', async () => {
  for (const switching of [true, false]) {
    const { window, picker, selected, get } = await openGuide([group(1, [guideKey(12)])], { switching });
    get('dialog').dispatchEvent(new window.Event('cancel', { cancelable: true }));
    assert.equal(picker.open, !switching);
    window.dispatchEvent(new window.Event('sources:locked'));
    assert.equal(get('dialog'), null);
    assert.deepEqual(selected, []);
    window.close();
  }
});

test('the list shows only group descriptions and does not move or add a model list on selection', async () => {
  for (const switching of [false, true]) {
    const { window, get, selected } = await openGuide([
      group(1, [guideKey(11)], { models: ['image-a', 'image-b', 'image-c'] }),
      group(2, [], { description: '', models: ['image-d', 'image-e', 'image-f', 'image-g'] }),
      group(3, [], { description: 'First line\nSecond line\nThird line', models: ['image-h'], create_blocked: true }),
    ], { switching });
    const cards = [...window.document.querySelectorAll('.guide-option')];
    const original = cards.map(card => card.innerHTML);
    for (const [id, hint] of [[1, undefined], [3, 'blocked'], [2, 'create'], [1, undefined]]) {
      get('input[value="' + id + '"]').click();
      assert.deepEqual(cards.map(card => card.innerHTML), original);
      assert.equal(get('.guide-models'), null);
      assert.deepEqual(cards.map(card => card.querySelector('.guide-description').textContent),
        ['Image workflow for 1', '', 'First line\nSecond line\nThird line']);
      assert.doesNotMatch(get('.guide-options').textContent, /image-[a-h]/);
      assert.equal(get('.guide-detail[aria-hidden="false"]')?.dataset.keyState, hint);
      assert.equal(get('#guide-key').hidden, id !== 1);
    }
    assert.deepEqual(selected, []);
    window.close();
  }
});

test('a long list keeps all group names and descriptions visible, with the selection next to the key', async () => {
  for (const switching of [true, false]) {
    const groups = Array.from({ length: 8 }, (_, i) => group(i + 1,
      i === 0 ? [guideKey(12)] : [], {
        recommended: i < 5,
        description: i === 6 ? '' : `Description ${i + 1}`,
        models: ['private-model-a', 'private-model-b'],
        custom: i === 7,
      }));
    const { window, get, selected } = await openGuide(groups, { switching });
    assert.ok(get('.creation-guide.guide-many'));
    const list = get('.guide-options');
    const options = [...list.querySelectorAll('.guide-option')];
    assert.equal(options.length, 8);
    assert.deepEqual(options.map(option => option.querySelector('b').textContent), groups.map(group => group.name));
    assert.deepEqual(options.map(option => option.querySelector('.guide-description').textContent),
      groups.map(group => group.description));
    assert.doesNotMatch(list.textContent, /private-model/);
    assert.deepEqual(options.filter(row => row.querySelector('.guide-recommended')).map(row => row.querySelector('input').value),
      ['1', '2', '3', '4', '5']);
    assert.equal(options[0].querySelector('small.guide-has-key').textContent, '已有密钥');
    assert.equal(get('.guide-selection').textContent, groups[0].name);
    const initial = list.innerHTML;
    options[5].click();
    assert.equal(get('.guide-selection').textContent, groups[5].name);
    assert.equal(list.innerHTML, initial);
    assert.equal(get('#guide-key').hidden, true);
    options[0].click();
    assert.equal(get('#guide-key').value, '12');
    assert.deepEqual(selected, []);
    get('.guide-go').click();
    assert.deepEqual(selected, [{ group_id: 1, key_id: 12 }]);
    window.close();
  }
});

test('manual display order is independent of the preselected and restored personal key', async () => {
  const groups = [group(4), group(3, [guideKey(31)], { recommended: true }), group(2, [guideKey(21), guideKey(22)]), group(1, [], { recommended: true })];
  const data = { user_id: 9, display_ordered: true, groups };
  const { choices } = await helpers({ saved: { group: 2, key: 22 } });
  const options = choices(data, 'studio');
  assert.deepEqual(Array.from(options.groups, g => g.id), [4, 3, 2, 1]);
  assert.equal(options.initialId, 2);
  assert.deepEqual({ ...options.resume }, { group_id: 2, key_id: 22 });
  const other = await helpers();
  assert.equal(other.choices(data, 'canvas').initialId, 3);
  const noKeys = other.choices({ ...data, groups: [groups[0], groups[3]] }, 'studio');
  assert.equal(noKeys.initialId, 1);
  assert.deepEqual(Array.from(noKeys.groups, g => g.id), [4, 1]);
  assert.equal(noKeys.resume, null);
  assert.equal(other.choices({ ...data, display_ordered: false }, 'canvas').groups[0].id, 3);
});


test('only admins see the display editor and ordering does not change the key being confirmed', async () => {
  for (const admin of [true, false]) {
    const { window, get, selected } = await openGuide([group(4), group(3, [guideKey(31)])], { admin, initialId: 3 });
    const edit = get('[data-action=display]');
    assert.equal(edit.hidden, !admin);
    assert.equal(edit.textContent, '推荐与排序');
    assert.equal(get('input:checked').value, '3');
    assert.equal(get('#guide-key').value, '31');
    if (admin) {
      edit.click();
      assert.deepEqual(selected, ['display']);
    }
    window.close();
  }
});


test('Canvas does not add a second creation request for an untouched recommendation', async () => {
  const { window, check, selected, get } = await openGuide([group(1, [], { recommended: true }), group(2)], {
    surface: 'canvas', initialId: 1,
  });
  assert.equal(check(1).checked, false);
  assert.equal(get('.guide-name small').textContent, '推荐');
  assert.equal(get('.guide-go').disabled, true);
  check(2).click();
  get('.guide-go').click();
  assert.deepEqual(selected, [[{ group_id: 2, create_key: true }]]);
  window.close();
});

test('Canvas categories match the Main key picker and use platform metadata instead of group names', async () => {
  const main = await readFile(new URL('../../frontend/src/utils/keyGroupProviders.ts', import.meta.url), 'utf8');
  const rules = [...main.matchAll(/^  (\w+): '(anthropic|openai|domestic|other)'/gm)];
  assert.ok(rules.length >= 14);
  const groups = rules.map(([, platform], i) => group(i + 1, [guideKey(i + 1)], {
    platform, name: 'Same name OpenAI', models: ['model-' + i],
  }));
  const { window, get, selected } = await openGuide(groups, { surface: 'canvas' });
  const buttons = [...window.document.querySelectorAll('.guide-providers button')];
  assert.deepEqual(buttons.map(button => button.dataset.provider), ['all', 'anthropic', 'openai', 'domestic', 'other']);
  const rows = [...window.document.querySelectorAll('.guide-option')];
  for (const button of buttons) {
    button.click();
    assert.equal(button.getAttribute('aria-pressed'), 'true');
    const visible = rules.filter(([, , category]) => button.dataset.provider === 'all' || category === button.dataset.provider);
    assert.deepEqual(rows.filter(row => !row.hidden).map(row => row.querySelector('input').value),
      visible.map(rule => String(rules.indexOf(rule) + 1)));
    assert.equal(button.querySelector('.guide-provider-count').textContent, String(visible.length));
  }
  for (const [i, row] of rows.entries()) {
    const key = groups[i].platform;
    const icon = row.querySelector('.guide-name use');
    assert.equal(icon.getAttribute('href'), '/ops-assets/creation-platforms.svg#' + (key === 'typesafe' ? 'generic' : key));
  }
  assert.equal(get('.guide-go').disabled, true);
  assert.deepEqual(selected, []);
  window.close();
});

test('category and model search keep checked rows, the chosen Key and other media intact', async () => {
  const { window, tab, get, selected, key, check } = await openGuide(
    [group(1, [guideKey(10)], { platform: 'gemini' })], {
      surface: 'canvas', switching: true, selectedChoices: [{ group_id: 1, key_id: 10 }],
      textOptions: { groups: [
        group(2, [guideKey(20), guideKey(21)], { platform: 'openai', models: ['Alpha-1'] }),
        group(3, [guideKey(30)], { platform: 'deepseek', models: ['Alpha-1'] }),
        group(4, [guideKey(40)], { platform: 'kimi' }),
        group(5, [guideKey(50)], { platform: 'grok' }),
        group(6, [guideKey(60)], { platform: 'anthropic' }),
      ] },
    });
  const provider = name => get('[data-provider="' + name + '"]').click();
  const visible = () => [...window.document.querySelectorAll('.guide-option:not([hidden]) input')].map(input => input.value);
  assert.equal(get('.guide-providers').hidden, true);
  tab('text');
  provider('openai');
  key(2).value = '21';
  key(2).dispatchEvent(new window.Event('change'));
  provider('domestic');
  assert.deepEqual(visible(), ['3', '4']);
  assert.equal(get('.guide-reset-filter').hidden, false);
  const search = get('.guide-search');
  search.value = '  alpha-1  ';
  search.dispatchEvent(new window.Event('input'));
  assert.deepEqual(visible(), ['3']);
  check(3).click();
  assert.equal(get('[data-media=text] span').textContent, '2');
  assert.doesNotMatch(get('.guide-options').textContent, /Alpha-1/);
  get('.guide-reset-filter').click();
  assert.equal(search.value, '');
  assert.equal(visible().length, 5);
  assert.equal(key(2).value, '21');
  tab('image');
  assert.ok(check(1).checked);
  tab('text');
  assert.equal(get('[data-provider=all]').getAttribute('aria-pressed'), 'true');
  assert.equal(key(2).value, '21');
  assert.equal(get('.guide-reset-filter').hidden, true);
  assert.deepEqual(selected, []);
  get('.guide-go').click();
  assert.deepEqual(selected, [[{ group_id: 1, key_id: 10 }, { group_id: 2, key_id: 21, media_type: 'text' },
    { group_id: 3, key_id: 30, media_type: 'text' }]]);
  window.close();
});

test('unknown platforms use a safe local fallback and cannot add markup or control the icon path', async () => {
  for (const surface of ['canvas', 'studio']) {
    const { window, get } = await openGuide([group(1, [guideKey(10)], { platform: 'https://external.example/x#injected' }),
      group(2, [], { platform: '__proto__' }), group(3, [], { platform: 'openai' })], { surface });
    const icons = [...window.document.querySelectorAll('.guide-option use')];
    assert.deepEqual(icons.map(icon => icon.getAttribute('href').split('#').at(-1)), ['generic', 'generic', 'openai']);
    assert.equal(get('use[href^="https"]'), null);
    if (surface === 'canvas') {
      get('[data-provider=other]').click();
      assert.equal(window.document.querySelectorAll('.guide-option:not([hidden])').length, 2);
    } else {
      assert.equal(get('.guide-providers').hidden, true);
    }
    window.close();
  }
});

test('one Canvas modal hosts the pending and ready states, while a stale exit cannot close its replacement', async () => {
  const { window, picker, get, selected } = await openGuide([group(1)], { surface: 'canvas' });
  picker.close();
  picker.prepare();
  const first = get('dialog');
  assert.equal(first.querySelector('.guide-wait').hidden, true);
  assert.equal(first.hasAttribute('data-pending'), true);
  const show = () => picker.show({}, { groups: [group(2)] }, { switching: true });
  show();
  assert.equal(get('dialog'), first);
  assert.equal(first.hasAttribute('data-pending'), false);
  assert.equal(get('.guide-wait'), null);
  let finish;
  const finished = new Promise(resolve => { finish = resolve; });
  first.getAnimations = () => [{ transitionProperty: 'opacity', finished }];
  get('.guide-close').click();
  assert.equal(first.inert, true);
  assert.equal(first.hasAttribute('data-closing'), true);
  show();
  const second = get('dialog');
  assert.notEqual(second, first);
  finish();
  await finished;
  assert.equal(get('dialog'), second);
  window.dispatchEvent(new window.Event('sources:locked'));
  assert.equal(get('dialog'), null);
  assert.deepEqual(selected, []);
  window.close();
});

test('global picks, obsolete flags, blocked creation and custom rows never manufacture a recommendation', async () => {
  const { choices } = await helpers();
  const data = {
    user_id: 9, key_recommended_group_ids: [1, 2, 3, 4],
    groups: [
      group(1, [guideKey(11)]),
      group(2, [], { recommended: 'true' }),
      group(3, [], { recommended: true, create_blocked: true }),
      group(4, [], { recommended: false }),
    ],
    custom: { enabled: true, configured: true, usable: true, recommended: true,
      group_id: CUSTOM_ID, key: guideKey(99) },
  };
  for (const surface of ['studio', 'canvas']) {
    const options = choices(data, surface);
    assert.equal(options.groups.some(row => row.recommended), false);
    assert.equal(options.initialId, 1);
    assert.equal(options.resume, null);
    const { window, get, selected } = await openGuide(options.groups, { surface, initialId: options.initialId });
    assert.equal(get('.guide-recommended'), null);
    assert.doesNotMatch(get('.guide-options').textContent, /推荐/);
    assert.equal(get('input:checked').value, '1');
    assert.deepEqual(selected, []);
    window.close();
  }
});

test('an exact saved key wins over other recommendations, even when another key is bound', async () => {
  const groups = [
    group(1, [], { recommended: true }),
    group(2, [guideKey(21), guideKey(22)], { bound_key_id: 21 }),
    group(3, [guideKey(31)], { recommended: true }),
  ];
  const { choices } = await helpers({ saved: { group: 2, key: 22 } });
  for (const display_ordered of [true, false]) {
    const options = choices({ user_id: 9, groups, display_ordered }, 'studio');
    assert.equal(options.initialId, 2);
    assert.deepEqual({ ...options.resume }, { group_id: 2, key_id: 22 });
    const { window, get, selected } = await openGuide(options.groups, { initialId: options.initialId });
    assert.equal(get('input:checked').value, '2');
    assert.equal(get('#guide-key').value, '22');
    assert.equal(window.document.querySelectorAll('.guide-recommended').length, 2);
    assert.equal(get('input[value="3"]').closest('label').querySelector('.guide-has-key').textContent, '已有密钥');
    assert.deepEqual(selected, []);
    window.close();
  }
});

test('bound, unbound and new-key groups keep distinct priority tiers with a recommendation in each', async () => {
  const { choices } = await helpers();
  const data = { user_id: 9, groups: [
    group(1),
    group(2, [guideKey(21)]),
    group(3, [guideKey(31)], { bound_key_id: 31 }),
    group(4, [], { recommended: true }),
    group(5, [guideKey(51)], { recommended: true }),
    group(6, [guideKey(61)], { bound_key_id: 61, recommended: true }),
  ] };
  const options = choices(data, 'studio');
  assert.deepEqual(Array.from(options.groups, g => g.id), [6, 3, 5, 2, 4, 1]);
  assert.equal(options.initialId, 6);
  assert.equal(options.resume, null);
  const manual = choices({ ...data, display_ordered: true }, 'studio');
  assert.deepEqual(Array.from(manual.groups, g => g.id), [1, 2, 3, 4, 5, 6]);
  assert.equal(manual.initialId, 2);
});

test('Canvas shows every recommendation for the current use and keeps unrelated selected keys untouched', async () => {
  const { choices } = await helpers();
  const same = group(1, [guideKey(11), guideKey(12)]);
  const data = {
    user_id: 9,
    groups: [{ ...same, recommended: true }, group(2, [], { recommended: true })],
    video_groups: [same, group(3, [guideKey(31)], { recommended: true })],
    text_groups: [same],
  };
  const image = choices(data, 'canvas');
  const selectedChoices = [{ group_id: 1, key_id: 12 }, { group_id: 1, key_id: 11, media_type: 'video' }];
  const { window, get, tab, selected, key, managed } = await openGuide(image.groups, {
    surface: 'canvas', switching: true, admin: true, initialId: image.initialId, selectedChoices,
    videoOptions: choices(data, 'canvas-video'), textOptions: choices(data, 'canvas-text'),
  });
  const marked = () => [...window.document.querySelectorAll('.guide-recommended')].map(
    badge => badge.closest('.guide-option').querySelector('input').value);
  for (const [type, ids] of [['image', ['1', '2']], ['video', ['3']], ['text', []]]) {
    tab(type);
    assert.deepEqual(marked(), ids);
    assert.equal(get('.guide-has-key'), null);
    assert.equal(get('[data-action=display]').textContent, '推荐与排序');
    get('[data-action=display]').click();
    assert.deepEqual(managed.at(-1), ['display', type]);
  }
  tab('video');
  assert.equal(key(1).value, '11');
  tab('image');
  assert.equal(key(1).value, '12');
  assert.deepEqual(selected, ['display', 'display', 'display']);
  get('.guide-go').click();
  assert.deepEqual(selected.at(-1), selectedChoices);
  window.close();
});

test('Studio and Canvas use published images only, separate from text, speech and video', async () => {
  const { choices, parseConnection } = await helpers();
  const active = { id: 'voice', capability: 'speech', enabled: true, available: true, verified: true };
  const models = [active, { ...active, id: 'inactive', enabled: false }, { ...active, id: 'draft', verified: false },
    { ...active, id: 'missing', available: false }, { ...active, id: 'hidden' },
    { ...active, id: 'still', capability: 'image' }, { ...active, id: 'clip', capability: 'video' },
    { ...active, id: 'words', capability: 'text' }, { ...active, id: 'dictation', capability: 'transcription' }];
  const shared = [group(1, [guideKey(11)], {
    models: models.map(m => m.id).filter(id => id !== 'hidden'), model_hub: { models },
  })];
  const data = { groups: shared, video_groups: shared, audio_groups: [...shared, group(2)], text_groups: shared };
  for (const [surface, id] of [['studio', 'still'], ['canvas', 'still'], ['canvas-video', 'clip'], ['canvas-audio', 'voice']]) {
    const result = choices(data, surface);
    assert.equal(result.groups.length, 1);
    assert.deepEqual([...result.groups[0].models], [id]);
    assert.deepEqual(result.groups[0].model_hub.models.map(model => model.id), [id]);
  }
  assert.equal(choices(data, 'canvas-text').groups.length, 0);
  assert.equal(parseConnection('audio-group-1'), null);
  assert.equal(parseConnection('audio-group-1-key-0'), null);
  assert.deepEqual({ ...parseConnection('audio-group-1-key-11') }, { group_id: 1, key_id: 11, media_type: 'audio' });
});

test('Canvas places Hub groups under Other, renders safe marks and offers exact per-model ceilings', async () => {
  const cost = String(1 / 8), credits = String(Number(cost) * 2);
  const hub = group(1, [guideKey(11)], { platform: 'openai', model_hub: { icon: '/ops-assets/neutral.svg',
    models: [{ id: 'still', name: '<b>Example</b>', max_credits: credits, max_cost: cost },
      { id: 'sketch', max_cost: cost }] } });
  const { get, window, check, tab, selected } = await openGuide([hub, group(2, [], { platform: 'openai' })], {
    surface: 'canvas', switching: true,
    audioOptions: { groups: [group(1, [guideKey(11)], { model_hub: { icon: '/ops-assets/../outside.svg', models: [
      { id: 'voice', max_cost: cost },
    ] } })] },
  });
  get('[data-provider=other]').click();
  assert.equal(check(1).closest('.guide-option').hidden, false);
  assert.equal(check(2).closest('.guide-option').hidden, true);
  assert.match(get('.guide-note').textContent, /审核.*待核验/);
  assert.equal(get('.guide-mark img').getAttribute('src'), '/ops-assets/neutral.svg');
  get('.guide-mark img').dispatchEvent(new window.Event('error'));
  assert.equal(get('.guide-option use').getAttribute('href'), '/ops-assets/creation-platforms.svg#generic');
  assert.equal(get('.guide-hub-limits b'), null);
  const limits = [...window.document.querySelectorAll('.guide-hub-limits div')].map(row => row.textContent);
  assert.ok(limits[0].includes(credits) && !limits[0].includes(cost));
  assert.ok(limits[1].includes(cost) && limits[1].includes('分组倍率'));
  get('.guide-hub-limits summary').click();
  assert.equal(check(1).checked, false);
  check(1).click();
  tab('audio');
  assert.equal(get('[data-media=audio]').hidden, false);
  assert.equal(get('.guide-mark img'), null);
  assert.match(get('.guide-hub-limits').textContent, /voice/);
  assert.doesNotMatch(get('.guide-hub-limits').textContent, /still/);
  check(1).click();
  get('.guide-go').click();
  assert.deepEqual(selected, [[{ group_id: 1, key_id: 11 }, { group_id: 1, key_id: 11, media_type: 'audio' }]]);
  window.close();
});

test('first speech-only confirmation cannot create a key before the user chooses to enter', async () => {
  const { window, selected, get, check } = await openGuide([], {
    surface: 'canvas', mediaType: 'audio', audioOptions: { groups: [group(1)], initialId: 1 },
  });
  assert.equal(get('[data-media=audio]').getAttribute('aria-pressed'), 'true');
  assert.equal(check(1).checked, true);
  assert.match(get('.guide-go').textContent, /创建密钥/);
  assert.deepEqual(selected, []);
  get('.guide-go').click();
  assert.deepEqual(selected, [[{ group_id: 1, media_type: 'audio', create_key: true }]]);
  window.close();
});

test('Studio shows model ceilings without changing the selected group and uses the chosen key', async () => {
  const hub = group(8, [guideKey(80)], { model_hub: { icon: '/ops-assets/media.png',
    models: [{ id: 'image/model', name: 'Illustration', max_credits: '1' }] } });
  const { get, window, selected } = await openGuide([group(1, [guideKey(11)]), hub], { initialId: 1 });
  assert.equal(get('.guide-mark img').getAttribute('src'), '/ops-assets/media.png');
  get('.guide-hub-limits summary').click();
  assert.match(get('.guide-hub-limits').textContent, /Illustration.*余额单位/);
  assert.equal(get('input:checked').value, '1');
  get('input[value="8"]').click();
  get('.guide-go').click();
  assert.deepEqual(selected, [{ group_id: 8, key_id: 80 }]);
  window.close();
});
