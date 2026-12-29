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
    group(2),
    group(3, [guideKey(32), guideKey(31)], { bound_key_id: 31 }),
    group(4),
    group(5, [{ ...guideKey(51), last_used_at: '2026-12-21T00:00:00Z' }, { ...guideKey(52), last_used_at: '2026-12-22T00:00:00Z' }]),
    group(6, [], { create_blocked: true, bound_key_id: 61 }),
  ] };
  const result = choices(data, 'studio', [4, 99, 2, 6]);
  assert.deepEqual(Array.from(result.groups, item => item.id), [3, 5, 2, 4, 1, 6]);
  assert.deepEqual(Array.from(result.groups.filter(item => item.recommended), item => item.id), [2, 4, 6]);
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
  const resumed = choices({ user_id: 9, groups }, 'studio', []);
  assert.deepEqual({ ...resumed.resume }, { group_id: 2, key_id: 22 });
  assert.deepEqual(Array.from(resumed.groups[0].keys, key => key.id), [22, 21]);

  const stale = choices({ user_id: 9, groups: [groups[0], group(2, [guideKey(21)])] }, 'studio', []);
  assert.equal(stale.resume, null);
  assert.equal(stale.stale, true);

  const otherUser = choices({ user_id: 10, groups }, 'studio', []);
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
  const legacy = choices({ user_id: 9, groups }, 'studio', []);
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
  for (const invalid of [null, 'group-0', 'group-26-key-0', 'group-26-key-06', 'group-26-key-9007199254740992', 'group-9007199254740992', 'group-1/restore',
    'video-group-26', 'video-group-26-key-0', 'video-group-1-key-9007199254740992', 'video-video-group-1-key-1']) {
    assert.equal(parseConnection(invalid), null, String(invalid));
  }
});

// The page uses a native modal. jsdom supplies the DOM and form controls, but
// not the browser's top layer and scroll behavior.
const { JSDOM } = createRequire(new URL('./webapp/package.json', import.meta.url))('jsdom');

async function openGuide(groups, { admin = false, initialId, surface = 'studio', ...view } = {}) {
  const dom = new JSDOM('<!doctype html><body></body>', { url: 'https://main.example/' + surface, runScripts: 'outside-only' });
  const { window } = dom;
  window.HTMLDialogElement.prototype.showModal = function () { this.open = true; };
  window.HTMLDialogElement.prototype.close = function () { this.open = false; };
  window.HTMLElement.prototype.scrollIntoView = () => {};
  const entry = new vm.SourceTextModule(source, { context: dom.getInternalVMContext() });
  await entry.link(() => assert.fail('unexpected import'));
  await entry.evaluate();
  const selected = [];
  const picker = entry.namespace.creationGuide(surface, {
    choose: body => selected.push({ ...body }), manage: mode => selected.push(mode),
  });
  picker.show({ custom: { enabled: true }, can_manage: admin }, { groups, initialId }, view);
  assert.equal(window.document.querySelector('.guide-billing'), null);
  assert.doesNotMatch(window.document.querySelector('dialog').textContent, /按所选分组计费/);
  return { window, picker, selected, get: s => window.document.querySelector(s) };
}

test('the displayed personal key is selected by ID and untrusted labels are text', async () => {
  const { window, picker, selected, get } = await openGuide([group(27, [guideKey(23), guideKey(24)],
    { name: '<img src=x>', description: '<script>untrusted</script>', models: ['image-a'], recommended: true })]);
  assert.equal(get('img,script'), null);
  assert.equal(get('.guide-name b').textContent, '<img src=x>');
  assert.equal(get('.guide-description').textContent, '<script>untrusted</script>');
  assert.equal(get('.guide-name small').textContent, '推荐');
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

test('Studio only offers images, even when the caller supplies video options', async () => {
  const { window, get, selected } = await openGuide([group(1, [guideKey(11)])], {
    admin: true, mediaType: 'video', videoOptions: { groups: [group(2)] },
  });
  assert.equal(get('.guide-media:not([hidden])'), null);
  assert.equal(get('[data-action=video-admin]:not([hidden])'), null);
  assert.equal(get('input[value="2"]'), null);
  get('.guide-go').click();
  assert.deepEqual(selected, [{ group_id: 1, key_id: 11 }]);
  window.close();
});

test('Canvas keeps independent drafts for each tab and only confirms the visible one', async () => {
  const shared = group(2, [guideKey(21), guideKey(22), guideKey(23)]);
  for (const mediaType of ['image', 'video']) {
    const { window, get, selected, picker } = await openGuide([group(1), shared], {
      surface: 'canvas', videoOptions: { groups: [group(3), shared] }, switching: true, mediaType,
    });
    assert.equal(picker.mediaType, mediaType);
    for (const [kind, key] of [['image', '22'], ['video', '23']]) {
      get('[data-media=' + kind + ']').click();
      assert.equal(get('[data-media][aria-pressed=true]').dataset.media, kind);
      assert.equal(get('[data-action=custom]').hidden, kind === 'video');
      assert.equal(get('[data-action=video-admin]').hidden, true);
      assert.equal(get('input:checked').value, kind === 'image' ? '1' : '3');
      get('input[value="2"]').click();
      get('#guide-key').value = key;
    }
    for (const kind of ['image', 'video', mediaType]) {
      get('[data-media=' + kind + ']').click();
      assert.equal(get('input:checked').value, '2');
      assert.equal(get('#guide-key').value, kind === 'image' ? '22' : '23');
    }
    assert.deepEqual(selected, []);
    get('.guide-go').click();
    assert.deepEqual(selected, [mediaType === 'video'
      ? { group_id: 2, key_id: 23, media_type: 'video' } : { group_id: 2, key_id: 22 }]);
    window.close();
  }
});

test('an empty video tab hides the image key and only administrators can open video settings', async () => {
  for (const admin of [false, true]) {
    const { window, get, selected } = await openGuide([group(1, [guideKey(11)])], {
      surface: 'canvas', admin, videoOptions: { groups: [] },
    });
    get('[data-media=video]').click();
    assert.equal(get('.guide-credentials').hidden, true);
    assert.equal(get('#guide-key').options.length, 0);
    assert.equal(get('[data-action=video-admin]').hidden, true);
    assert.match(get('.guide-media-empty').textContent, /视频分组/);
    if (admin) {
      assert.match(get('.guide-go').textContent, /视频分组/);
      get('.guide-go').click();
      assert.deepEqual(selected, ['video']);
    } else {
      assert.match(get('.guide-go').textContent, /刷新/);
      get('[data-media=image]').click();
      assert.equal(get('#guide-key').value, '11');
      assert.deepEqual(selected, []);
    }
    window.close();
  }
});

test('opening the video tab never creates a key until the user confirms it', async () => {
  const { window, get, selected } = await openGuide([], {
    surface: 'canvas', admin: true, mediaType: 'video',
    videoOptions: { groups: [group(3, [], { models: ['fixture-video-model'] })] },
  });
  assert.equal(get('[data-action=video-admin]').hidden, false);
  assert.equal(get('.guide-credentials').hidden, false);
  assert.equal(get('#guide-key').hidden, true);
  assert.doesNotMatch(get('.guide-options').textContent, /fixture-video-model/);
  assert.match(get('.guide-go').textContent, /创建密钥/);
  assert.deepEqual(selected, []);
  get('.guide-go').click();
  assert.deepEqual(selected, [{ group_id: 3, media_type: 'video', create_key: true }]);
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
    assert.equal(options.filter(option => option.querySelector('small').textContent === '推荐').length, 1);
    assert.equal(get('.guide-name small').textContent, '已有密钥');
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
  const groups = [group(4), group(3, [guideKey(31)]), group(2, [guideKey(21), guideKey(22)]), group(1)];
  const data = { user_id: 9, display_ordered: true, groups };
  const { choices } = await helpers({ saved: { group: 2, key: 22 } });
  const options = choices(data, 'studio', [1, 3]);
  assert.deepEqual(Array.from(options.groups, g => g.id), [4, 3, 2, 1]);
  assert.equal(options.initialId, 2);
  assert.deepEqual({ ...options.resume }, { group_id: 2, key_id: 22 });
  const other = await helpers();
  assert.equal(other.choices(data, 'canvas', [3]).initialId, 3);
  assert.equal(other.choices({ ...data, groups: [group(4), group(1)] }, 'canvas', [1]).initialId, 4);
  assert.equal(other.choices({ ...data, display_ordered: false }, 'canvas', [1, 3]).groups[0].id, 3);
});


test('only admins see the display editor and ordering does not change the key being confirmed', async () => {
  for (const admin of [true, false]) {
    const { window, get, selected } = await openGuide([group(4), group(3, [guideKey(31)])], { admin, initialId: 3 });
    const edit = get('[data-action=display]');
    assert.equal(edit.hidden, !admin);
    assert.equal(get('input:checked').value, '3');
    assert.equal(get('#guide-key').value, '31');
    if (admin) {
      edit.click();
      assert.deepEqual(selected, ['display']);
    }
    window.close();
  }
});
