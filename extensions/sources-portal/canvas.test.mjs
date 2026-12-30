import test from 'node:test';
import assert from 'node:assert/strict';
import { readFile } from 'node:fs/promises';
import { createCanvasFixture as fixture, CUSTOM_ID } from './canvas.fixture.mjs';
import { boundKey, guideKey } from './creation-guide.fixture.mjs';
const flush = () => new Promise((resolve) => setImmediate(resolve));

test('Canvas keeps its own toolbar and hides the Portal connection row after ACK', async () => {
  const f = await fixture(); f.host();
  assert.equal(f.elements['#canvas-controls'].hidden, true);
  assert.equal(f.elements['#canvas-home'].hidden, true);
  assert.equal(f.parentMessages.some(m => m.integrated === true), false);
  f.loaded(); await f.ack();
  assert.equal(f.frame.hidden, false);
  assert.equal(f.elements['#canvas-controls'].hidden, true);
  assert.equal(f.elements['#canvas-status'].hidden, true);
  assert.equal(f.elements['#canvas-home'].hidden, true);
  assert.equal(f.parentMessages.at(-1).integrated, true);
  assert.equal(f.elements['#canvas-open'].href, 'https://main.example/custom/canvas?studio_view=standalone');
  assert.equal(f.elements['#keys'].href, 'https://main.example/keys');
  assert.equal(JSON.stringify(f.parentMessages).includes('fixture-key'), false);
});
test('Main standalone tells the Canvas child which layout to use without sending a Main credential', async () => {
  const f = await fixture(); f.host(1, 'standalone'); f.loaded(); await f.ack();
  assert.equal(f.document.body.dataset.shellMode, 'standalone');
  assert.equal(f.last('sub2api:media-studio-config').payload.shellMode, 'standalone');
  assert.equal(f.elements['#canvas-controls'].hidden, true);
  assert.equal(f.elements['#canvas-open'].hidden, true);
  assert.equal(new URL(f.frame.src).searchParams.get('ui_mode'), 'embedded');
  assert.equal(f.frame.src.includes('token'), false);
});
test('direct Canvas visits enter standalone mode without a Main parent', async () => {
  const f = await fixture({ standalone: true }); f.loaded(); await f.ack();
  assert.equal(f.document.body.dataset.shellMode, 'standalone');
  assert.equal(f.last('sub2api:media-studio-config').payload.shellMode, 'standalone');
  assert.equal(f.elements['#canvas-controls'].hidden, true);
  assert.equal(f.parentMessages.length, 0);
});
test('same-account group change keeps the actual iframe and already granted connections', async () => {
  const f = await fixture(); f.host(); f.loaded(); await f.ack();
  f.select.value = '27'; await f.select.onchange();
  assert.equal(f.frames.length, 1); assert.equal(f.frame.frameSets, 1);
  const sent = f.last('sub2api:media-studio-config');
  assert.equal(sent.payload.selectedConnectionId, 'group-27');
  assert.equal(sent.payload.connections.map(c => c.id).join(','), 'group-26,group-27');
  await f.ack(); assert.equal(f.frame.hidden, false);
  assert.equal(f.calls.filter(c => c.path.endsWith('/connection')).length, 2);
});
test('failed group selection returns to the acknowledged group without destroying the frame', async () => {
  let fail = false;
  const f = await fixture({ connection: (options, config) => fail ? { ok: false, status: 503 } : { ok: true, status: 200, data: config(options.body.group_id) } });
  f.loaded(); await f.ack(); fail = true;
  f.select.value = '27'; await f.select.onchange();
  assert.equal(f.select.value, '26'); assert.equal(f.frame.hidden, false); assert.equal(f.frame.frameSets, 1);
  assert.equal(f.document.body.dataset.state, 'recovery');
});
test('forged/stale host configs cannot alter the shell or the independent link', async () => {
  const f = await fixture(); f.host(2);
  f.host(1, 'standalone'); assert.equal(f.elements['#canvas-home'].hidden, true);
  f.host(3, 'standalone', { standaloneUrl: 'https://evil.example/custom/canvas?studio_view=standalone' });
  f.host(3, 'standalone', { standaloneUrl: 'https://main.example/custom/canvas?studio_view=standalone&token=private' });
  assert.equal(f.elements['#canvas-home'].hidden, true);
  f.send({ type: 'sources:studio-host-config', version: 1, requestId: 'forged-host-request', revision: 8, shellMode: 'standalone', theme: 'light', standaloneUrl: 'https://main.example/custom/canvas?studio_view=standalone' });
  assert.equal(f.elements['#canvas-home'].hidden, true);
});
test('connection ACK rejects foreign origin, foreign window and stale request IDs', async () => {
  const f = await fixture(); f.host(); f.loaded();
  await f.ack({}, { fromOrigin: 'https://evil.example' }); await f.ack({}, { from: f.parent }); await f.ack({ requestId: 'stale-request' });
  assert.equal(f.frame.hidden, true); assert.equal(f.parentMessages.some(m => m.integrated), false);
  await f.ack(); assert.equal(f.frame.hidden, false);
});
test('theme/locale changes use a trusted appearance message and never navigate or reauthorize', async () => {
  const f = await fixture(); f.host(); f.loaded(); await f.ack();
  const calls = f.calls.length; f.host(2, 'embedded', { theme: 'light', lang: 'en' });
  assert.equal(f.frame.frameSets, 1); assert.equal(f.calls.length, calls);
  assert.equal(f.last('sources:canvas-appearance').theme, 'light');
  assert.equal(f.last('sources:canvas-appearance').lang, 'en-US');
  assert.equal(f.document.documentElement.dataset.theme, 'light');
});
test('Canvas receives only approved opaque Main colors after ACK and on palette-only changes', async () => {
  const f = await fixture();
  const source = {
    '--console-page': 'rgb(9 11 14)', '--console-surface': '#fff', '--console-line': 'rgb(40, 45, 53)',
    '--console-strong': '#1c212b', '--console-muted': '#646d7b', '--console-active-icon': '#78aaff',
    '--other': 'private',
  };
  f.document.documentElement.style.getPropertyValue = name => source[name] || '';
  const sync = () => f.window.dispatchEvent(new Event('sources:studio-palette'));
  const sent = () => f.canvasMessages.filter(item => item.type === 'sources:canvas-palette');
  f.host();
  f.loaded();
  sync();
  assert.equal(sent().length, 0);
  await f.ack();
  const calls = f.calls.length;
  assert.deepEqual(JSON.parse(JSON.stringify(sent())), [{
    type: 'sources:canvas-palette', version: 1, colors: {
      page: '#090b0e', surface: '#ffffff', line: '#282d35', strong: '#1c212b', muted: '#646d7b', 'active-icon': '#78aaff',
    },
  }]);
  source['--console-active-icon'] = '#abc';
  sync();
  assert.equal(sent().at(-1).colors['active-icon'], '#aabbcc');
  for (const invalid of ['url(invalid)', 'var(--other)', 'rgb(0 0 256)', 'transparent', '']) {
    source['--console-active-icon'] = invalid;
    sync();
  }
  assert.equal(sent().length, 2);
  assert.equal(f.calls.length, calls);
  assert.equal(f.frame.frameSets, 1);
  f.elements['#lock'].onclick();
  source['--console-active-icon'] = '#112233';
  sync();
  assert.equal(sent().length, 2);
});

test('lost connection ACK retries the same configuration without a second authorization POST', async () => {
  const f = await fixture(); f.host(); f.loaded();
  const pending = f.last('sub2api:media-studio-config'); const calls = f.calls.length;
  const timer = [...f.timers.values()].find(t => t.delay === 500);
  for (let i = 0; i < 31; i++) timer.callback();
  assert.equal(f.document.body.dataset.state, 'recovery');
  f.elements['#canvas-retry'].onclick();
  assert.equal(f.last('sub2api:media-studio-config').payload.requestId, pending.payload.requestId);
  assert.equal(f.calls.length, calls); assert.equal(f.frame.frameSets, 1);
  await f.ack(); assert.equal(f.document.body.dataset.state, 'ready');
});
test('never-loaded Canvas exposes recovery rather than leaving a permanent empty frame', async () => {
  const f = await fixture();
  [...f.timers.values()].find(t => t.delay === 20000).callback();
  assert.equal(f.document.body.dataset.state, 'recovery');
  assert.equal(f.elements['#canvas-recovery'].hidden, false);
  assert.equal(f.frame.hidden, true);
});
test('lock clears credentials/frame and cannot be reversed by late ACK or a host request', async () => {
  const f = await fixture(); f.host(); f.loaded(); await f.ack();
  f.elements['#lock'].onclick();
  assert.equal(f.frame.src, 'about:blank'); assert.equal(f.frame.hidden, true);
  assert.equal(f.parentMessages.at(-1).integrated, false);
  await f.ack(); f.host(3); assert.equal(f.frame.hidden, true);
  assert.equal(f.elements['#canvas-login'].hidden, false);
  assert.equal(f.elements['#canvas-retry'].hidden, true);
});
test('session failure at ACK does not reveal Canvas', async () => {
  const f = await fixture({ session: async () => { throw Error('expired'); } }); f.host(); f.loaded(); await f.ack();
  assert.equal(f.frame.hidden, true); assert.equal(f.parentMessages.some(m => m.integrated), false);
});
test('no groups and failed bootstrap make no authorization POST and remain recoverable', async () => {
  for (const settings of [{ groups: [] }, { groupsResponse: () => ({ ok: false, status: 503 }) }]) {
    const f = await fixture(settings);
    assert.equal(f.document.body.dataset.state, 'recovery'); assert.equal(f.frame.hidden, true);
    assert.equal(f.calls.filter(c => c.path.endsWith('/connection')).length, 0);
  }
});
test('authorization details retain keyboard Escape and restore focus to the summary', async () => {
  const f = await fixture(); const menu = f.elements['#canvas-connection-menu']; menu.open = true;
  menu.dispatchEvent(Object.assign(new Event('keydown'), { key: 'Escape' }));
  assert.equal(menu.open, false); assert.equal(menu.focused, true);
});
test('Canvas layout is isolated, responsive and keeps native controls instead of a permanent helper banner', async () => {
  const html = await readFile(new URL('./internal/portal/web/canvas.html', import.meta.url), 'utf8');
  const css = await readFile(new URL('./internal/portal/web/studio.css', import.meta.url), 'utf8');
  assert.match(html, /data-surface="canvas" data-state="loading"/);
  assert.doesNotMatch(html, /id="canvas-title"/); assert.match(html, /<details id="canvas-connection-menu">/);
  assert.match(html, /id="canvas-open"[^>]+hidden/); assert.match(css, /body\[data-surface="canvas"\]>iframe\{flex:1/);
  assert.match(css, /@media\(max-width:560px\)/); assert.match(css, /prefers-reduced-motion:reduce/);
  assert.equal(html.includes('普通、可见、可撤销'), false);
});

const connections = (f) => f.calls.filter((call) => call.path.endsWith('/connection'));
const customId = `group-${CUSTOM_ID}-key-${boundKey(CUSTOM_ID)}`;

test('a saved own-key connection is one more entry of the group menu', async () => {
  const f = await fixture({ custom: 'configured' }); f.host(); f.loaded(); await f.ack();
  assert.deepEqual(f.select.children.map((option) => option.value), [26, 27, CUSTOM_ID]);
  assert.equal(f.elements['#canvas-custom'].hidden, false);
  assert.equal(f.elements['#canvas-manage'].hidden, true);
  f.select.value = String(CUSTOM_ID); await f.select.onchange();
  assert.deepEqual({ ...connections(f).at(-1).options.body }, { group_id: CUSTOM_ID, key_id: boundKey(CUSTOM_ID) });
  assert.equal(f.last('sub2api:media-studio-config').payload.selectedConnectionId, customId);
  await f.ack();
  assert.equal(f.frame.hidden, false);
  assert.equal(f.document.body.dataset.state, 'ready');
});

test('saving an own-key connection from the empty state connects to it', async () => {
  const f = await fixture({ groups: [], custom: 'available' });
  assert.equal(f.document.body.dataset.state, 'guide');
  assert.equal(f.guide.options.groups.length, 0);
  assert.equal(f.guide.data.custom.enabled, true);
  assert.equal(connections(f).length, 0);
  f.guide.custom();
  assert.equal(f.settings.at(-1).kind, 'custom');
  f.state.custom = 'configured';
  f.settings.at(-1).onSaved(true);
  await flush(); await flush();
  assert.equal(connections(f).length, 1);
  assert.deepEqual({ ...connections(f)[0].options.body }, { group_id: CUSTOM_ID, key_id: boundKey(CUSTOM_ID) });
  f.loaded(); await f.ack();
  assert.equal(f.frame.hidden, false);
  // A new dialog removes the connection; the previous save callback retired.
  f.elements['#canvas-own-key'].onclick();
  f.state.custom = 'available';
  f.settings.at(-1).onSaved(false);
  await flush(); await flush();
  assert.equal(f.select.children.length, 0);
  assert.equal(f.document.body.dataset.state, 'recovery');
  assert.equal(connections(f).length, 1);
});

test('group settings refresh the menu without reconnecting the selected group', async () => {
  const f = await fixture({ admin: true }); f.host(); f.loaded(); await f.ack();
  assert.equal(f.elements['#canvas-manage'].hidden, false);
  f.elements['#canvas-connection-menu'].open = true;
  f.elements['#canvas-manage'].onclick();
  assert.equal(f.settings.at(-1).kind, 'manage');
  assert.equal(f.elements['#canvas-connection-menu'].open, false);
  const before = connections(f).length;
  f.state.groups = [...f.state.groups, { id: 28, name: 'Added' }];
  f.settings.at(-1).onSaved();
  await flush(); await flush();
  assert.deepEqual(f.select.children.map((option) => option.value), [26, 27, 28]);
  assert.equal(f.select.value, '26');
  assert.equal(connections(f).length, before);
  assert.equal(f.frame.hidden, false);
  // A replacement group must be confirmed before it is connected.
  f.state.groups = [{ id: 27, name: 'Grok' }];
  f.settings.at(-1).onSaved();
  await flush();
  assert.equal(f.guide.open, true);
  assert.deepEqual(Array.from(f.guide.options.groups, group => group.id), [27]);
  assert.equal(connections(f).length, before);
  await f.guide.choose({ group_id: 27, key_id: boundKey(27) });
  assert.equal(connections(f).at(-1).options.body.group_id, 27);

  const user = await fixture();
  assert.equal(user.elements['#canvas-manage'].hidden, true);
  assert.equal(user.elements['#canvas-custom'].hidden, true);
  user.window.dispatchEvent(new Event('sources:locked'));
  user.elements['#canvas-custom'].onclick();
  user.elements['#canvas-manage'].onclick();
  assert.equal(user.settings.length, 0);
});

const staleConnection = { ok: false, status: 409,
  data: { error: 'custom_connection_needs_update', message: '这把密钥所在的分组已经变化，请重新打开“自定义连接”保存一次。' } };
const staleOnly = (options, config) => options.body.group_id === CUSTOM_ID
  ? staleConnection
  : { ok: true, status: 200, data: config(options.body.group_id) };

test('a stale own-key connection asks to resave and opens its dialog', async () => {
  const f = await fixture({ custom: 'configured', connection: staleOnly });
  f.select.value = String(CUSTOM_ID);
  await f.select.onchange();
  assert.equal(f.document.body.dataset.state, 'recovery');
  assert.equal(f.elements['#message'].textContent, staleConnection.data.message);
  assert.equal(f.elements['#canvas-retry'].textContent, '打开自定义连接');
  f.elements['#canvas-retry'].onclick();
  assert.equal(f.settings.at(-1).kind, 'custom');
});

test('a stale connection hint stays after the page acknowledgement', async () => {
  const f = await fixture({ custom: 'configured', connection: staleOnly });
  f.host(); f.loaded(); await f.ack();
  f.select.value = String(CUSTOM_ID);
  await f.select.onchange();
  assert.equal(f.document.body.dataset.state, 'recovery');
  await f.ack();
  assert.equal(f.document.body.dataset.state, 'recovery');
  assert.equal(f.elements['#canvas-retry'].textContent, '打开自定义连接');
});

test('a stale restore request asks to resave instead of only failing', async () => {
  const f = await fixture({ custom: 'configured', connection: (options, config) => options.body.restore_only === true
    ? staleConnection
    : { ok: true, status: 200, data: config(options.body.group_id) } });
  f.host(); f.loaded(); await f.ack();
  f.send({ type: 'sub2api:canvas-restore-connection', connectionId: `group-${CUSTOM_ID}`, requestId: crypto.randomUUID() });
  await flush(); await flush();
  assert.equal(f.last('sub2api:canvas-restore-error')?.connectionId, `group-${CUSTOM_ID}`);
  assert.equal(f.document.body.dataset.state, 'recovery');
  assert.equal(f.elements['#canvas-retry'].textContent, '打开自定义连接');
});

test('an unrelated 409 keeps the released wording', async () => {
  const f = await fixture({ connection: () => ({ ok: false, status: 409, data: { error: 'settings_changed' } }) });
  assert.equal(f.elements['#message'].textContent, '授权暂不可用，请稍后重试；不会自动换组或创建新任务。');
  assert.equal(f.elements['#canvas-retry'].textContent, '重试连接');
  assert.equal(f.settings.length, 0);
});

test('a normal failure after a stale connection keeps the resave entry', async () => {
  let failNormal = false;
  const f = await fixture({ custom: 'configured', connection: (options, config) => options.body.group_id === CUSTOM_ID
    ? staleConnection
    : failNormal ? { ok: false, status: 503 } : { ok: true, status: 200, data: config(options.body.group_id) } });
  f.select.value = String(CUSTOM_ID);
  await f.select.onchange();
  assert.equal(f.elements['#canvas-retry'].textContent, '打开自定义连接');
  failNormal = true;
  f.select.value = '26';
  await f.select.onchange();
  assert.equal(f.elements['#message'].textContent, '授权暂不可用，请稍后重试；不会自动换组或创建新任务。');
  assert.equal(f.elements['#canvas-retry'].textContent, '打开自定义连接');
  f.elements['#canvas-retry'].onclick();
  assert.equal(f.settings.at(-1).kind, 'custom');
});

test('a new acknowledged configuration clears the resave entry', async () => {
  const f = await fixture({ custom: 'configured', connection: staleOnly });
  f.select.value = String(CUSTOM_ID);
  await f.select.onchange();
  assert.equal(f.elements['#canvas-retry'].textContent, '打开自定义连接');
  f.select.value = '26';
  await f.select.onchange();
  await f.ack();
  assert.equal(f.document.body.dataset.state, 'ready');
  assert.equal(f.elements['#canvas-retry'].textContent, '重试连接');
});

test('removing a stale custom connection clears the resave entry at once', async () => {
  const f = await fixture({ custom: 'configured', connection: staleOnly });
  f.host(); f.loaded(); await f.ack();
  f.select.value = String(CUSTOM_ID);
  await f.select.onchange();
  assert.equal(f.elements['#canvas-retry'].textContent, '打开自定义连接');
  f.elements['#canvas-retry'].onclick();
  const dialog = f.settings.at(-1);
  assert.equal(dialog.kind, 'custom');
  f.state.custom = 'available';
  dialog.onSaved(false);
  await flush(); await flush();
  assert.equal(f.document.body.dataset.state, 'ready');
  assert.equal(f.elements['#canvas-retry'].textContent, '重试连接');
  assert.equal(f.elements['#canvas-recovery'].hidden, true);
  assert.equal(f.frame.hidden, false);
});

test('non-stale connection failures keep the released wording', async () => {
  const f = await fixture({ connection: () => ({ ok: false, status: 503 }) });
  assert.equal(f.document.body.dataset.state, 'recovery');
  assert.equal(f.elements['#message'].textContent, '授权暂不可用，请稍后重试；不会自动换组或创建新任务。');
  assert.equal(f.elements['#canvas-retry'].textContent, '重试连接');
  f.elements['#canvas-retry'].onclick();
  await flush();
  assert.equal(f.settings.length, 0);
  assert.equal(f.guide.open, true);
  assert.equal(connections(f).length, 1);
});

test('a Canvas restart cancels an old task restore and starts a new configuration delivery', async () => {
  let finish;
  const pending = new Promise((resolve) => { finish = resolve; });
  const f = await fixture({ custom: 'configured', connection: (options, config) => options.body.restore_only
    ? pending : { ok: true, status: 200, data: config(options.body.group_id) } });
  f.host(); f.send({ type: 'sub2api:canvas-ready' }); await f.ack();
  const earlier = f.last('sub2api:media-studio-config').payload.requestId;
  const restore = { type: 'sub2api:canvas-restore-connection', connectionId: `group-${CUSTOM_ID}`, requestId: '01234567-1234-1234-1234-000000000066' };
  f.send(restore);
  await flush();
  f.send({ type: 'sub2api:canvas-ready' });
  finish({ ok: false, status: 409, data: { error: 'custom_connection_needs_update', message: '重新保存' } });
  await flush();
  assert.equal(f.last('sub2api:canvas-restore-error'), undefined);
  assert.notEqual(f.last('sub2api:media-studio-config').payload.requestId, earlier);
  await f.ack();
  assert.equal(f.document.body.dataset.state, 'ready');
});

test('Canvas restart preserves its last confirmed group while a new selection is pending', async () => {
  let finish;
  const response = new Promise((resolve) => { finish = resolve; });
  const f = await fixture({ connection: (options, config) => options.body.group_id === 26 ? { ok: true, data: config(26) } : response });
  f.send({ type: 'sub2api:canvas-ready' });
  await f.ack();
  const old = f.last('sub2api:media-studio-config').payload.requestId;
  // The first load can arrive after the client confirmed its configuration.
  f.loaded();
  assert.equal(f.last('sub2api:media-studio-config').payload.requestId, old);
  f.select.value = '27';
  const selecting = f.select.onchange();
  f.send({ type: 'sub2api:canvas-ready' });
  finish({ ok: false, status: 503 });
  await selecting;
  assert.equal(f.select.value, '26');
  assert.notEqual(f.last('sub2api:media-studio-config').payload.requestId, old);
  await f.ack({ requestId: old });
  assert.equal(f.frame.hidden, true);
  await f.ack();
  f.loaded();
  assert.equal(f.frame.hidden, false);
  assert.equal(f.document.body.dataset.state, 'ready');
  assert.equal(connections(f).length, 2);
});

test('Canvas ignores metadata and settings completions from before the latest ready', async () => {
  let finish, reads = 0;
  const response = new Promise((resolve) => { finish = resolve; });
  const f = await fixture({ groupsResponse: () => ++reads === 1 ? { ok: true, data: {
    user_id: 9, canvas_url: 'https://canvas.example/infinite/canvas', main_origin: 'https://main.example',
    custom: { group_id: CUSTOM_ID, enabled: true, configured: true }, groups: [{ id: 26, name: 'Images' }],
  } } : response });
  f.send({ type: 'sub2api:canvas-ready' }); await f.ack();
  f.elements['#canvas-custom'].onclick();
  [...f.timers.values()].find((entry) => entry.delay === 30000).callback();
  f.send({ type: 'sub2api:canvas-ready' }); await f.ack();
  f.settings.at(-1).onSaved(true);
  finish({ ok: false, status: 503 });
  await flush();
  assert.equal(reads, 2);
  assert.equal(f.calls.at(-1).path, '/api/canvas/groups?session_check=1');
  assert.equal(f.document.body.dataset.state, 'ready');
  assert.equal(f.frame.hidden, false);
});

test('a new Canvas confirms its recommended group before requesting a new key', async () => {
  const f = await fixture({ saved: null, groups: [
    { id: 26, name: 'Images', keys: [], bound_key_id: 0 },
    { id: 27, name: 'Grok', keys: [], bound_key_id: 0, recommended: true },
  ] });
  assert.equal(f.guide.open, true);
  assert.equal(connections(f).length, 0);
  assert.equal(f.frame.frameSets, 0);
  assert.deepEqual(Array.from(f.guide.options.groups, group => group.id), [27, 26]);

  await f.guide.choose({ group_id: 27, create_key: true });
  assert.deepEqual({ ...connections(f)[0].options.body }, { group_id: 27, create_key: true });
  f.loaded();
  await f.ack();
  assert.deepEqual(JSON.parse(f.values.get('sources:creation:9:canvas')), { group: 27, key: boundKey(27) });
});

test('Canvas keeps prior grants and uses their exact key IDs to restore accepted tasks', async () => {
  const firstKey = 2698, newKey = 2699;
  const f = await fixture({ saved: { group: 26, key: firstKey }, groups: [
    { id: 26, name: 'Images', keys: [guideKey(firstKey), guideKey(newKey)], bound_key_id: 0 },
  ] });
  f.host(); f.loaded(); await f.ack();
  assert.equal(f.guide.open, false);
  assert.deepEqual({ ...connections(f)[0].options.body }, { group_id: 26, key_id: firstKey });

  const openGuide = { type: 'sub2api:open-creation-guide', version: 1 };
  f.send(openGuide, { fromOrigin: 'https://outside.example' });
  f.send(openGuide, { from: f.parent });
  await flush();
  assert.equal(f.guide.open, false);
  f.send(openGuide);
  await flush();
  assert.equal(f.guide.open, true);

  await f.guide.choose({ group_id: 26, key_id: newKey });
  const config = f.last('sub2api:media-studio-config').payload;
  assert.equal(config.selectedConnectionId, 'group-26-key-2699');
  assert.equal(config.selectedGroupName, 'Images');
  assert.deepEqual(Array.from(config.connections, item => item.id), ['group-26-key-2698', 'group-26-key-2699']);
  const saved = () => JSON.parse(f.values.get('sources:creation:9:canvas'));
  await f.ack({ profileId: 'sub2api-media-studio-group-26-key-2698' });
  assert.deepEqual(saved(), { group: 26, key: firstKey });
  await f.ack();
  assert.deepEqual(saved(), { group: 26, key: newKey });
  assert.equal(f.frame.frameSets, 1);

  const requestId = '01234567-1234-1234-1234-000000000067';
  const restore = { type: 'sub2api:canvas-restore-connection', requestId, connectionId: 'group-26-key-2698' };
  f.send(restore, { fromOrigin: 'https://outside.example' });
  f.send({ ...restore, connectionId: 'group-26-key-9007199254740992' });
  await flush();
  assert.equal(connections(f).length, 2);
  f.send(restore);
  await flush();
  assert.deepEqual({ ...connections(f).at(-1).options.body }, { group_id: 26, key_id: firstKey, restore_only: true });
  const restored = f.last('sub2api:media-studio-config').payload;
  assert.equal(restored.requestId, requestId);
  assert.equal(restored.selectedConnectionId, 'group-26-key-2698');
  assert.equal(restored.selectActive, false);
  assert.deepEqual(saved(), { group: 26, key: newKey });
});

test('Canvas can recover after an unknown key-create result without repeating the write', async () => {
  const f = await fixture({ saved: null, groups: [
    { id: 26, name: 'Images', keys: [], bound_key_id: 0 },
  ], connection: () => ({ ok: false, status: 503 }) });
  await f.guide.choose({ group_id: 26, create_key: true });
  assert.equal(connections(f).length, 1);
  f.elements['#canvas-retry'].onclick();
  await flush();
  assert.equal(f.guide.open, true);
  assert.equal(connections(f).length, 1);
});

const videoGroups = [{ id: 26, name: 'Videos', keys: [guideKey(2698), guideKey(2699)] }];
const selectedVideo = { group: 26, key: 2698 };
const openVideo = { type: 'sub2api:open-creation-guide', version: 1, mediaType: 'video' };
const payload = f => f.last('sub2api:media-studio-config').payload;
const savedImage = f => JSON.parse(f.values.get('sources:creation:9:canvas') ?? 'null');
const savedVideo = f => JSON.parse(f.values.get('sources:creation:9:canvas-video') ?? 'null');
const requests = f => connections(f).map(call => ({ ...call.options.body }));

function assertActive(f, ids) {
  const config = payload(f);
  assert.deepEqual({ ...config.activeConnections }, ids);
  assert.deepEqual({ ...config.defaults }, Object.fromEntries(
    Object.entries(ids).map(([kind, id]) => [kind, id + ':fixture-' + kind])));
  for (const [kind, id] of Object.entries(ids)) {
    assert.equal(config.capabilities.find(item => item.id === id)?.mediaType, kind);
    assert.equal(config.connections.filter(item => item.id === id).length, 1);
  }
}

test('a video-only account opens the video tab and enters Canvas without an image grant', async () => {
  const f = await fixture({ groups: [], saved: null, videoGroups: [{ id: 28, name: 'Videos', keys: [] }] });
  assert.equal(f.calls[0].path, '/api/canvas/guide');
  assert.equal(f.guide.view.mediaType, 'video');
  assert.equal(f.guide.view.videoOptions.initialId, 28);
  assert.equal(f.guide.options.groups.length, 0);
  assert.deepEqual(requests(f), []);
  const choice = { group_id: 28, media_type: 'video', create_key: true };
  await f.guide.choose(choice);
  f.loaded();
  assertActive(f, { video: 'video-group-28-key-2801' });
  await f.ack({ profileId: 'sub2api-media-studio-group-28-key-2801' });
  assert.equal(f.frame.hidden, true);
  assert.equal(savedVideo(f), null);
  await f.ack();
  assert.equal(f.frame.hidden, false);
  assert.equal(savedImage(f), null);
  assert.deepEqual(savedVideo(f), { group: 28, key: boundKey(28) });
  assert.deepEqual(requests(f), [choice]);

  const next = await fixture({ saved: null, savedVideo: savedVideo(f), videoGroups: [
    { id: 28, name: 'Videos', keys: [guideKey(boundKey(28))] },
  ] });
  assert.equal(next.guide.open, false);
  next.loaded();
  assertActive(next, { video: 'video-group-28-key-2801' });
  assert.deepEqual(requests(next), [{ group_id: 28, media_type: 'video', key_id: boundKey(28) }]);
});

test('an image and a video in the same group retain their own confirmed key on every switch and reload', async () => {
  const f = await fixture({ saved: null, videoGroups });
  assert.equal(f.guide.view.mediaType, 'image');
  assert.deepEqual(requests(f), []);
  const image = { group_id: 26, key_id: boundKey(26) };
  const video = { group_id: 26, key_id: 2698, media_type: 'video' };
  await f.guide.choose(image);
  f.loaded();
  await f.ack();
  assertActive(f, { image: 'group-26' });
  assert.equal(savedVideo(f), null);
  f.send(openVideo);
  await flush();
  assert.equal(f.guide.view.mediaType, 'video');
  assert.equal(f.guide.view.switching, true);
  assert.equal(f.guide.view.videoOptions.groups[0].name, 'Videos');
  assert.deepEqual(requests(f), [image]);
  await f.guide.choose(video);
  assert.equal(payload(f).selectedConnectionId, 'video-group-26-key-2698');
  assert.equal(payload(f).selectedGroupName, 'Videos');
  assertActive(f, { image: 'group-26', video: 'video-group-26-key-2698' });
  await f.ack({ profileId: 'sub2api-media-studio-group-26' });
  assert.equal(savedVideo(f), null);
  await f.ack();
  assert.deepEqual(savedVideo(f), selectedVideo);
  assert.deepEqual(savedImage(f), { group: 26, key: boundKey(26) });

  const otherImage = { group_id: 27, key_id: boundKey(27) };
  f.send({ ...openVideo, mediaType: 'image' });
  await flush();
  assert.equal(f.guide.view.mediaType, 'image');
  await f.guide.choose(otherImage);
  assertActive(f, { image: 'group-27', video: 'video-group-26-key-2698' });
  await f.ack();
  assert.equal(f.frame.frameSets, 1);
  assert.deepEqual(requests(f), [image, video, otherImage]);
  assert.deepEqual(savedImage(f), { group: 27, key: boundKey(27) });
  assert.deepEqual(savedVideo(f), selectedVideo);
  assert.doesNotMatch(JSON.stringify([...f.values]), /fixture-key/);

  const next = await fixture({ saved: savedImage(f), savedVideo: savedVideo(f), videoGroups });
  assert.equal(next.guide.open, false);
  next.loaded();
  assert.deepEqual(requests(next), [otherImage, video]);
  assertActive(next, { image: 'group-27', video: 'video-group-26-key-2698' });
  await next.ack();
  assert.equal(next.frame.hidden, false);
});

test('an unavailable saved video key cannot trigger a replacement or block a confirmed image', async () => {
  for (const key of [2697, 2698]) {
    const f = await fixture({ videoGroups, savedVideo: { group: 26, key }, connection: ({ body }, config) =>
      body.media_type === 'video' ? { ok: false, status: 403, data: { error: 'studio_key_unavailable' } }
        : { ok: true, data: config(body.group_id, body.key_id) } });
    f.loaded();
    await f.ack();
    assert.equal(f.frame.hidden, false);
    assertActive(f, { image: 'group-26' });
    const expected = [{ group_id: 26, key_id: boundKey(26) }];
    if (key === 2698) expected.push({ group_id: 26, key_id: key, media_type: 'video' });
    assert.deepEqual(requests(f), expected);
    assert.deepEqual(savedVideo(f), { group: 26, key });
  }
});

test('untrusted or malformed Canvas messages cannot create, authorize or restore a video', async () => {
  const f = await fixture({ videoGroups });
  f.loaded();
  await f.ack();
  const initialCalls = f.calls.length;
  const restore = { type: 'sub2api:canvas-restore-connection', connectionId: 'video-group-26-key-2698', requestId: crypto.randomUUID() };
  for (const message of [openVideo, restore]) {
    f.send(message, { from: f.parent });
    f.send(message, { fromOrigin: 'https://outside.example' });
  }
  f.send({ ...openVideo, version: 2 });
  f.send({ ...openVideo, mediaType: 'audio' });
  f.send({ ...restore, connectionId: 'video-group-26' });
  f.send({ ...restore, requestId: 'invalid' });
  await flush();
  assert.equal(f.guide.open, false);
  assert.equal(f.calls.length, initialCalls);
  f.send({ ...openVideo, group_id: 26, create_key: true });
  await flush();
  assert.equal(f.guide.open, true);
  assert.equal(f.calls.length, initialCalls + 1);
  assert.equal(f.calls.at(-1).path, '/api/canvas/guide');
  assert.equal(savedVideo(f), null);
});

test('restoring a prior video task rechecks its original key without changing either active selection', async () => {
  const f = await fixture({ videoGroups, savedVideo: selectedVideo });
  f.send({ type: 'sub2api:canvas-ready' });
  await f.ack();
  const requestId = crypto.randomUUID();
  const connectionId = 'video-group-26-key-2699';
  f.send({ type: 'sub2api:canvas-restore-connection', connectionId, requestId });
  await flush();
  assert.deepEqual(requests(f).at(-1), { group_id: 26, media_type: 'video', key_id: 2699, restore_only: true });
  assert.equal(payload(f).requestId, requestId);
  assert.equal(payload(f).selectedConnectionId, connectionId);
  assert.equal(payload(f).selectActive, false);
  f.send({ type: 'sub2api:canvas-ready' });
  assertActive(f, { image: 'group-26', video: 'video-group-26-key-2698' });
  await f.ack();
  assert.deepEqual(savedVideo(f), selectedVideo);
  assert.deepEqual(savedImage(f), { group: 26, key: boundKey(26) });
  assert.equal(connections(f).length, 3);
});

test('Canvas restart drops a video switch that the previous child never acknowledged', async () => {
  const f = await fixture({ videoGroups, savedVideo: selectedVideo });
  f.send({ type: 'sub2api:canvas-ready' });
  await f.ack();
  f.send(openVideo);
  await flush();
  await f.guide.choose({ group_id: 26, media_type: 'video', key_id: 2699 });
  const switching = payload(f);
  assertActive(f, { image: 'group-26', video: 'video-group-26-key-2699' });
  f.send({ type: 'sub2api:canvas-ready' });
  assertActive(f, { image: 'group-26', video: 'video-group-26-key-2698' });
  assert.equal(payload(f).connections.some(c => c.id === switching.selectedConnectionId), false);
  await f.ack({ requestId: switching.requestId });
  assert.equal(f.frame.hidden, true);
  await f.ack();
  assert.deepEqual(savedVideo(f), selectedVideo);
  assert.equal(connections(f).length, 3);
});

test('removing a custom image connection preserves the acknowledged video without reauthorizing it', async () => {
  const f = await fixture({ custom: 'configured', saved: { group: CUSTOM_ID, key: boundKey(CUSTOM_ID) },
    videoGroups, savedVideo: selectedVideo });
  f.send({ type: 'sub2api:canvas-ready' });
  await f.ack();
  assertActive(f, { image: customId, video: 'video-group-26-key-2698' });
  f.elements['#canvas-own-key'].onclick();
  f.state.custom = 'available';
  f.settings.at(-1).onSaved(false);
  await flush();
  f.send({ type: 'sub2api:canvas-ready' });
  assertActive(f, { video: 'video-group-26-key-2698' });
  assert.equal(payload(f).connections.some(c => c.id.startsWith('group-' + CUSTOM_ID)), false);
  await f.ack();
  assert.equal(f.frame.hidden, false);
  assert.deepEqual(savedVideo(f), selectedVideo);
  assert.equal(connections(f).length, 2);
});

const textGroups = [
  { id: 31, name: 'Writing', keys: [guideKey(3107), guideKey(3108)] },
  { id: 32, name: 'Editing', keys: [guideKey(3207)] },
];
const imageA = { group_id: 26, key_id: boundKey(26) };
const imageB = { group_id: 27, key_id: boundKey(27) };
const videoA = { media_type: 'video', group_id: 26, key_id: 2698 };
const textA = { media_type: 'text', group_id: 31, key_id: 3107 };
const textB = { media_type: 'text', group_id: 32, key_id: 3207 };
const savedEnabled = f => JSON.parse(f.values.get('sources:creation:9:canvas-enabled') ?? 'null');
const savedText = f => JSON.parse(f.values.get('sources:creation:9:canvas-text') ?? 'null');
const ready = { type: 'sub2api:canvas-ready' };
const openText = { type: 'sub2api:open-creation-guide', version: 1, mediaType: 'text' };

function assertEnabled(f, expected) {
  const config = payload(f);
  assert.equal(config.selectActive, true);
  assert.deepEqual(Object.fromEntries(Object.entries(config.enabledConnections).map(([kind, ids]) => [kind, [...ids]])), expected);
  assertActive(f, Object.fromEntries(Object.entries(expected).map(([kind, ids]) => [kind, ids[0]])));
  for (const [kind, ids] of Object.entries(expected)) {
    for (const id of ids) {
      assert.equal(config.connections.filter(item => item.id === id).length, 1);
      const matches = config.capabilities.filter(cap => cap.connectionId === id);
      assert.equal(matches.length, 1);
      assert.equal(matches[0].mediaType, kind);
      // Identically named models in distinct groups must keep both connection IDs.
      assert.equal(matches[0].models[0].id, 'fixture-' + kind);
    }
  }
}

test('Canvas retains multiple same-model groups per type and remembers the pool only after acknowledgement', async () => {
  const f = await fixture({ saved: null, textGroups, videoGroups });
  const choices = [imageB, imageA, videoA, textB, textA];
  const enabled = {
    image: ['group-27', 'group-26'], video: ['video-group-26-key-2698'],
    text: ['text-group-32-key-3207', 'text-group-31-key-3107'],
  };
  await f.guide.choose(choices);
  f.send(ready);
  assertEnabled(f, enabled);
  assert.deepEqual(requests(f), choices);
  assert.equal(savedEnabled(f), null);
  await f.ack({ requestId: 'stale' });
  assert.equal(savedEnabled(f), null);
  assert.equal(savedText(f), null);
  await f.ack();
  assert.deepEqual(savedEnabled(f), choices);
  assert.deepEqual(savedImage(f), { group: 27, key: boundKey(27) });
  assert.deepEqual(savedVideo(f), selectedVideo);
  assert.deepEqual(savedText(f), { group: 32, key: 3207 });
  assert.doesNotMatch(JSON.stringify([...f.values]), /fixture-key/);

  const reopened = await fixture({ savedEnabled: savedEnabled(f), textGroups, videoGroups });
  assert.equal(reopened.guide.open, false);
  reopened.send(ready);
  assertEnabled(reopened, enabled);
  assert.deepEqual(requests(reopened), choices);
  await reopened.ack();
  assert.equal(reopened.frame.hidden, false);
});

test('a text-only account confirms its selection and restores the exact original text key', async () => {
  const f = await fixture({ saved: null, groups: [], textGroups });
  assert.equal(f.guide.view.mediaType, 'text');
  assert.equal(requests(f).length, 0);
  await f.guide.choose([textA]);
  f.send(ready);
  assertEnabled(f, { text: ['text-group-31-key-3107'] });
  await f.ack();
  assert.equal(savedImage(f), null);
  assert.equal(savedVideo(f), null);
  assert.deepEqual(savedText(f), { group: 31, key: 3107 });
  const restore = { type: 'sub2api:canvas-restore-connection', requestId: crypto.randomUUID(), connectionId: 'text-group-31-key-3108' };
  f.send({ ...restore, connectionId: 'text-group-31' });
  f.send(restore, { fromOrigin: 'https://outside.example' });
  f.send(openText, { from: f.parent });
  await flush();
  assert.deepEqual(requests(f), [textA]);
  assert.equal(f.guide.open, false);
  f.send(restore);
  await flush();
  assert.deepEqual(requests(f).at(-1), { ...textA, key_id: 3108, restore_only: true });
  assert.equal(payload(f).requestId, restore.requestId);
  assert.equal(payload(f).selectActive, false);
  f.send(ready);
  assertEnabled(f, { text: ['text-group-31-key-3107'] });
  await f.ack();
  assert.deepEqual(savedEnabled(f), [textA]);
});

test('each purpose can share a group but a new group key is created just once', async () => {
  const shared = [{ id: 28, name: 'Shared', keys: [], bound_key_id: 0 }];
  const f = await fixture({ saved: null, groups: shared, videoGroups: shared, textGroups: shared });
  const create = { group_id: 28, create_key: true };
  await f.guide.choose([create, { ...create, media_type: 'video' }, { ...create, media_type: 'text' }]);
  f.send(ready);
  const key = { group_id: 28, key_id: boundKey(28) };
  const video = { ...key, media_type: 'video' }, text = { ...key, media_type: 'text' };
  assert.deepEqual(requests(f), [create, video, text]);
  assertEnabled(f, { image: ['group-28'], video: ['video-group-28-key-2801'], text: ['text-group-28-key-2801'] });
  const previous = payload(f).requestId;
  f.send(ready);
  assert.notEqual(payload(f).requestId, previous);
  await f.ack({ requestId: previous });
  assert.equal(savedEnabled(f), null);
  await f.ack();
  assert.deepEqual(savedEnabled(f), [key, video, text]);
  assert.equal(connections(f).length, 3);
});

test('an empty selection cannot replace a confirmed group or send a new request', async () => {
  const f = await fixture({ textGroups });
  f.send(ready);
  await f.ack();
  f.send(openText);
  await flush();
  assert.equal(f.guide.view.mediaType, 'text');
  const previous = payload(f);
  await f.guide.choose([]);
  assert.equal(payload(f), previous);
  assert.deepEqual(savedEnabled(f), [imageA]);
  assert.deepEqual(requests(f), [imageA]);
  assert.equal(f.frame.hidden, false);
});

test('refresh filters unavailable choices without creating keys or choosing substitutes from the same group', async () => {
  const expired = { ...textA, key_id: 3106 };
  const f = await fixture({
    textGroups, savedEnabled: [imageA, expired, textB, { group_id: 99, key_id: 991 }, { group_id: 27, create_key: true }],
  });
  f.send(ready);
  await f.ack();
  assertEnabled(f, { image: ['group-26'], text: ['text-group-32-key-3207'] });
  assert.deepEqual(requests(f), [imageA, textB]);
  assert.deepEqual(savedEnabled(f), [imageA, textB]);
});

test('a new Canvas document drops an unacknowledged multi-group update and keeps the confirmed pool', async () => {
  const f = await fixture({ textGroups, savedEnabled: [imageA, imageB, textA] });
  f.send(ready);
  await f.ack();
  f.send(openText);
  await flush();
  await f.guide.choose([imageA, textB, textA]);
  const update = payload(f);
  assertEnabled(f, { image: ['group-26'], text: ['text-group-32-key-3207', 'text-group-31-key-3107'] });
  assert.deepEqual(savedEnabled(f), [imageA, imageB, textA]);
  f.send(ready);
  assertEnabled(f, { image: ['group-26', 'group-27'], text: ['text-group-31-key-3107'] });
  assert.equal(payload(f).connections.some(c => c.id === 'text-group-32-key-3207'), false);
  await f.ack({ requestId: update.requestId });
  assert.equal(f.frame.hidden, true);
  await f.ack();
  assert.deepEqual(savedEnabled(f), [imageA, imageB, textA]);
});

test('removing a secondary custom image key leaves the other image and text groups intact', async () => {
  const custom = { group_id: CUSTOM_ID, key_id: boundKey(CUSTOM_ID) };
  const f = await fixture({ custom: 'configured', textGroups, savedEnabled: [imageA, custom, textA, textB] });
  f.send(ready);
  await f.ack();
  assertEnabled(f, { image: ['group-26', customId], text: ['text-group-31-key-3107', 'text-group-32-key-3207'] });
  f.elements['#canvas-own-key'].onclick();
  f.state.custom = 'available';
  f.settings.at(-1).onSaved(false);
  await flush();
  f.send(ready);
  assertEnabled(f, { image: ['group-26'], text: ['text-group-31-key-3107', 'text-group-32-key-3207'] });
  assert.equal(payload(f).connections.some(c => c.id.startsWith('group-' + CUSTOM_ID)), false);
  await f.ack();
  assert.deepEqual(savedEnabled(f), [imageA, textA, textB]);
  assert.equal(connections(f).length, 4);
});

test('a lost create response is never replayed for another purpose or by recovery', async () => {
  const shared = [{ id: 28, name: 'Shared', keys: [], bound_key_id: 0 }];
  const f = await fixture({ saved: null, groups: shared, textGroups: shared,
    connection: () => ({ ok: false, status: 503 }) });
  const create = { group_id: 28, create_key: true };
  await f.guide.choose([create, { ...create, media_type: 'text' }]);
  assert.deepEqual(requests(f), [create]);
  assert.equal(savedEnabled(f), null);
  assert.equal(f.frame.frameSets, 0);
  f.elements['#canvas-retry'].onclick();
  await flush();
  assert.deepEqual(requests(f), [create]);
  assert.equal(f.guide.open, true);
});

test('a late text grant after child restart cannot overwrite previously confirmed images', async () => {
  let finish;
  const response = new Promise(resolve => { finish = resolve; });
  const f = await fixture({ textGroups, savedEnabled: [imageA, imageB], connection: ({ body }, config) =>
    body.media_type === 'text' ? response.then(() => ({ ok: true, data: config(body.group_id, body.key_id, false, 'text') }))
      : { ok: true, data: config(body.group_id, body.key_id) } });
  f.send(ready);
  await f.ack();
  f.send(openText);
  await flush();
  const selecting = f.guide.choose([imageB, textA]);
  await flush();
  assert.deepEqual(requests(f).at(-1), textA);
  f.send(ready);
  finish();
  await selecting;
  await f.ack();
  assertEnabled(f, { image: ['group-26', 'group-27'] });
  assert.equal(payload(f).connections.some(c => c.id.startsWith('text-')), false);
  assert.deepEqual(savedEnabled(f), [imageA, imageB]);
  assert.equal(f.frame.hidden, false);
});

test('unchecking one group removes its models from the enabled list even when a previous task restores it', async () => {
  const f = await fixture({ textGroups, savedEnabled: [imageA, imageB, textA] });
  f.send(ready);
  await f.ack();
  f.send({ ...openText, mediaType: 'image' });
  await flush();
  await f.guide.choose([imageB, textA]);
  assertEnabled(f, { image: ['group-27'], text: ['text-group-31-key-3107'] });
  await f.ack();
  assert.deepEqual(savedEnabled(f), [imageB, textA]);
  assert.deepEqual(savedImage(f), { group: 27, key: boundKey(27) });
  f.send({ type: 'sub2api:canvas-restore-connection', connectionId: 'group-26', requestId: crypto.randomUUID() });
  await flush();
  assert.deepEqual(requests(f).at(-1), { group_id: 26, restore_only: true });
  assert.equal(payload(f).selectActive, false);
  f.send(ready);
  assertEnabled(f, { image: ['group-27'], text: ['text-group-31-key-3107'] });
  await f.ack();
  assert.deepEqual(savedEnabled(f), [imageB, textA]);
});

test('a temporary text catalog outage cannot replace or forget a previously acknowledged text key', async () => {
  const previous = [imageA, textA];
  const f = await fixture({ savedEnabled: previous, groupsResponse: () => ({ ok: true, data: {
    user_id: 9, canvas_url: 'https://canvas.example/infinite/canvas', main_origin: 'https://main.example',
    groups: [{ id: 26, name: 'Images' }], text_groups: [], text_groups_unavailable: true,
  } }) });
  f.send(ready);
  assertEnabled(f, { image: ['group-26'] });
  await f.ack();
  assert.deepEqual(requests(f), [imageA]);
  assert.deepEqual(savedEnabled(f), previous);
  const recovered = await fixture({ savedEnabled: savedEnabled(f), textGroups });
  recovered.send(ready);
  assertEnabled(recovered, { image: ['group-26'], text: ['text-group-31-key-3107'] });
  assert.deepEqual(requests(recovered), previous);
});

test('one purpose cannot enable conflicting keys or smuggle a key creation alongside an existing key', async () => {
  for (const invalid of [
    [textA, { ...textA, key_id: 3108 }],
    [textA, { ...textB, create_key: true }],
    [textA, { ...textB, restore_only: true }],
    [textA, { ...textB, media_type: 'audio' }],
  ]) {
    const f = await fixture({ saved: null, textGroups });
    await f.guide.choose(invalid);
    assert.deepEqual(requests(f), []);
    assert.equal(f.frame.frameSets, 0);
    assert.equal(savedEnabled(f), null);
  }
});

test('a response for another key cannot partially publish a changed pool', async () => {
  const f = await fixture({ textGroups, connection: ({ body }, config) =>
    ({ ok: true, data: config(body.group_id, body.media_type === 'text' ? 3108 : body.key_id, false, body.media_type) }) });
  f.send(ready);
  await f.ack();
  const original = payload(f);
  f.send(openText);
  await flush();
  await f.guide.choose([imageB, textA]);
  assert.deepEqual(requests(f).at(-1), textA);
  assert.equal(payload(f), original);
  assert.deepEqual(savedEnabled(f), [imageA]);
  f.send(ready);
  assertEnabled(f, { image: ['group-26'] });
  assert.equal(payload(f).connections.length, 1);
  await f.ack();
  assert.equal(f.frame.hidden, false);
});

test('catalog failure during text authorization preserves the saved choice and connected image', async () => {
  const f = await fixture({ savedEnabled: [imageA, textA], textGroups, connection: ({ body }, config) =>
    body.media_type === 'text' ? { ok: false, status: 503, data: { error: 'canvas_text_catalog_unavailable' } }
      : { ok: true, data: config(body.group_id, body.key_id) } });
  f.send(ready);
  await f.ack();
  assertEnabled(f, { image: ['group-26'] });
  assert.deepEqual(savedEnabled(f), [imageA, textA]);
  assert.deepEqual(requests(f), [imageA, textA]);
});

test('a partial multi-group create reopens the guide without replaying a write', async () => {
  const empty = [26, 27].map(id => ({ id, name: 'Group ' + id, keys: [], bound_key_id: 0 }));
  const f = await fixture({ saved: null, groups: empty, connection: ({ body }, config) =>
    body.group_id === 27 ? { ok: false, status: 503 } : { ok: true, data: config(body.group_id) } });
  const choices = empty.map(group => ({ group_id: group.id, create_key: true }));
  await f.guide.choose(choices);
  await flush();
  assert.deepEqual(requests(f), choices);
  assert.equal(f.guide.open, true);
  assert.match(f.guide.view.reason, /已创建 1 把密钥/);
  assert.equal(f.frame.frameSets, 0);
  assert.equal(savedEnabled(f), null);
});

test('an immediate group dialog can be dismissed before the live catalog arrives', async () => {
  const f = await fixture();
  f.send(ready);
  await f.ack();
  const initial = requests(f);
  const message = { type: 'sub2api:open-creation-guide', version: 1, mediaType: 'image' };
  f.send(message);
  assert.equal(f.guide.pending, true);
  const reads = f.calls.length;
  f.send(message);
  assert.equal(f.calls.length, reads);
  f.guide.cancel();
  await flush();
  assert.equal(f.guide.open, false);
  assert.equal(f.frame.hidden, false);
  assert.equal(f.document.body.dataset.state, 'ready');
  f.send(message);
  await flush();
  assert.equal(f.guide.pending, false);
  assert.equal(f.guide.open, true);
  assert.equal(f.guide.view.mediaType, 'image');
  assert.deepEqual(requests(f), initial);
});

test('a child restart dismisses a pending dialog and ignores its late metadata', async () => {
  const f = await fixture();
  f.send(ready);
  await f.ack();
  f.send(openText);
  assert.equal(f.guide.pending, true);
  f.send(ready);
  await f.ack();
  assert.equal(f.guide.open, false);
  assert.equal(f.frame.hidden, false);
  assert.equal(requests(f).length, 1);
});

test('a hidden text group cannot be resumed or replaced, even when its image key is still available', async () => {
  const hidden = { ...imageA, media_type: 'text' };
  const f = await fixture({ textGroups, savedEnabled: [hidden, imageA, textB] });
  f.send(ready);
  await f.ack();
  assert.deepEqual(requests(f), [imageA, textB]);
  assert.deepEqual(savedEnabled(f), [imageA, textB]);
  const noFallback = await fixture({ saved: null, textGroups, savedEnabled: [hidden] });
  assert.equal(noFallback.guide.open, true);
  assert.deepEqual(requests(noFallback), []);
});

test('refreshing admin recommendations keeps the current Canvas tab and acknowledged grants without reconnecting', async () => {
  const saved = [imageA, videoA, textA];
  const f = await fixture({ admin: true, videoGroups, textGroups, savedEnabled: saved });
  f.send(ready);
  await f.ack();
  const initial = payload(f);
  f.send(openText);
  await flush();
  f.guide.manage('display');
  const edit = f.settings.at(-1);
  assert.equal(edit.mode, 'display');
  assert.equal(edit.surface, 'canvas');
  assert.equal(edit.mediaType, 'text');
  f.state.textGroups = textGroups.map(row => ({ ...row, recommended: row.id === textB.group_id }));
  f.state.groups = f.state.groups.map(row => ({ ...row, recommended: row.id === imageB.group_id }));
  edit.onSaved();
  await flush();
  assert.equal(f.guide.view.mediaType, 'text');
  assert.equal(f.guide.view.textOptions.groups.find(row => row.id === textB.group_id).recommended, true);
  assert.equal(f.guide.options.groups.find(row => row.id === imageB.group_id).recommended, true);
  assert.equal(f.guide.view.videoOptions.groups[0].recommended, false);
  assert.equal(f.guide.view.textOptions.initialId, textA.group_id);
  assert.deepEqual(JSON.parse(JSON.stringify(f.guide.view.selectedChoices)), saved);
  assert.deepEqual(savedEnabled(f), saved);
  assert.equal(payload(f), initial);
  assert.deepEqual(requests(f), saved);
});

// Simulate two same-origin Main pages, each containing its own Portal frame.
// A new tab gets a separate session store and cannot read its opener.
function tabPair(blocked = false) {
  const url = 'https://main.example/custom/canvas';
  const storage = new Map();
  const channels = new Set();
  class BroadcastChannel {
    constructor(name) { this.name = name; channels.add(this); }
    postMessage(data) {
      for (const peer of channels) {
        if (peer !== this && peer.name === this.name) queueMicrotask(() => peer.onmessage?.({
          origin: 'https://main.example', data: structuredClone(data),
        }));
      }
    }
    close() { channels.delete(this); }
  }
  const sessionStorage = {
    getItem: key => storage.get(key), setItem: (key, value) => storage.set(key, value), removeItem: key => storage.delete(key),
  };
  const tab = { location: { replace(value) { this.href = value; } }, sessionStorage, opener: {}, closed: false,
    focused: false, focus() { this.focused = true; } };
  const browser = { BroadcastChannel, url, open: () => blocked ? null : tab };
  return { browser, storage, channels, tab, receiver: { url: url + '?studio_view=standalone', sessionStorage, BroadcastChannel } };
}

test('only the new tab authorizes the explicit selection and remembers it after ACK', async () => {
  const { browser, storage, tab, receiver, channels } = tabPair();
  const source = await fixture({ saved: null, textGroups, browser });
  source.host();
  const batch = [imageB, textA];
  source.guide.launch(batch);
  assert.equal(source.document.body.dataset.state, 'launched');
  assert.equal(source.frame.frameSets, 0);
  assert.deepEqual(requests(source), []);
  assert.equal(tab.opener, null);
  assert.equal(tab.location.href, receiver.url);
  assert.equal(storage.size, 1);
  assert.match([...storage.values()][0], /^[a-f0-9-]{36}$/);
  source.elements['#canvas-focus'].onclick();
  assert.equal(tab.focused, true);
  const target = await fixture({ browser: receiver, savedEnabled: [imageA], textGroups });
  assert.equal(storage.size, 0);
  assert.equal(channels.size, 0);
  assert.deepEqual(requests(target), batch);
  assert.deepEqual(savedEnabled(target), [imageA]);
  target.host(1, 'standalone');
  target.send(ready);
  await target.ack();
  assert.deepEqual(savedEnabled(target), batch);
  assert.deepEqual(requests(source), []);
  assert.equal(JSON.stringify([...source.values]).includes('fixture-key'), false);
});

test('a blocked popup falls back inline and a stale multi-selection cannot start a partial creation', async () => {
  const groups = [{ id: 26, name: 'New', keys: [] }, { id: 27, name: 'Other' }];
  const create = { group_id: 26, create_key: true };
  const blocked = tabPair(true);
  const inline = await fixture({ browser: blocked.browser, saved: null, groups });
  inline.host();
  inline.guide.launch([create]);
  await flush();
  assert.deepEqual(requests(inline), [create]);
  assert.equal(blocked.channels.size, 0);
  const { browser, receiver, storage } = tabPair();
  const source = await fixture({ browser, groups, saved: null });
  source.host();
  source.guide.launch([create, imageB]);
  const target = await fixture({ browser: receiver, groups: [groups[0]], saved: null });
  assert.equal(storage.size, 0);
  assert.equal(target.guide.open, true);
  assert.match(target.guide.view.reason, /重新确认/);
  assert.deepEqual(requests(source), []);
  assert.deepEqual(requests(target), []);
});

test('creation intent is consumed once and a reload never replays it', async () => {
  const { browser, receiver } = tabPair();
  const groups = [{ id: 26, name: 'New', keys: [] }];
  const source = await fixture({ browser, groups, saved: null });
  source.host();
  const batch = [{ group_id: 26, create_key: true }];
  source.guide.launch(batch);
  const first = await fixture({ browser: receiver, groups, saved: null });
  assert.deepEqual(requests(first), batch);
  const again = await fixture({ browser: receiver, groups, saved: null });
  assert.equal(again.guide.open, true);
  assert.deepEqual(requests(again), []);
});

function hubGroup(capability, keys = []) {
  const id = 'fixture-' + capability;
  return { id: 28, name: 'Shared', keys, models: [id], model_hub: { models: [
    { id, capability, enabled: true, verified: true, available: true },
  ] } };
}

test('Canvas shares one newly created Hub key across authorized media and restores exact grants after ACK', async () => {
  const f = await fixture({ saved: null, groups: [hubGroup('image')], videoGroups: [hubGroup('video')],
    audioGroups: [hubGroup('speech')], textGroups: [hubGroup('text')] });
  assert.equal(f.guide.view.textOptions.groups.length, 0);
  const create = { group_id: 28, create_key: true };
  await f.guide.choose([create, { ...create, media_type: 'video' }, { ...create, media_type: 'audio' }]);
  f.send(ready);
  const key = { group_id: 28, key_id: boundKey(28) };
  const video = { ...key, media_type: 'video' }, audio = { ...key, media_type: 'audio' };
  const expected = { image: ['group-28-key-2801'], video: ['video-group-28-key-2801'], audio: ['audio-group-28-key-2801'] };
  assert.deepEqual(requests(f), [create, video, audio]);
  assertEnabled(f, expected);
  assert.equal(savedEnabled(f), null);
  await f.ack();
  assert.deepEqual(savedEnabled(f), [key, video, audio]);

  const keys = [guideKey(boundKey(28))];
  const next = await fixture({ savedEnabled: savedEnabled(f), groups: [hubGroup('image', keys)],
    videoGroups: [hubGroup('video', keys)], audioGroups: [hubGroup('speech', keys)] });
  next.send(ready);
  assertEnabled(next, expected);
  assert.deepEqual(requests(next), [key, video, audio]);
  await next.ack();
  next.send({ type: 'sub2api:canvas-restore-connection', requestId: crypto.randomUUID(), connectionId: 'video-group-28-key-2809' });
  await flush();
  assert.deepEqual(requests(next).at(-1), { ...video, key_id: 2809, restore_only: true });
  assert.equal(payload(next).selectActive, false);
  next.send(ready);
  assertEnabled(next, expected);
});

test('audio-only access opens the right tab, never switches a revoked Key and offers no implicit text grant', async () => {
  const opts = { groups: [], saved: null, audioGroups: [hubGroup('speech', [guideKey(2801)])] };
  const audio = { media_type: 'audio', group_id: 28, key_id: 2801 };
  const f = await fixture({ ...opts, savedEnabled: [{ ...audio, key_id: 2899 }] });
  assert.equal(f.guide.view.mediaType, 'audio');
  assert.equal(f.guide.view.audioOptions.initialId, 28);
  assert.deepEqual(requests(f), []);
  await f.guide.choose([audio]);
  f.send(ready);
  assertEnabled(f, { audio: ['audio-group-28-key-2801'] });
  await f.ack();
  assert.deepEqual(savedEnabled(f), [audio]);
  assert.deepEqual(JSON.parse(f.values.get('sources:creation:9:canvas-audio')), { group: 28, key: 2801 });
  assert.equal(savedImage(f), null);
  assert.equal(savedText(f), null);
  const next = await fixture({ ...opts, savedAudio: { group: 28, key: 2801 } });
  assert.deepEqual(requests(next), [audio]);
});

test('an empty audio list advertises an authorized picker only, without an active speech connection', async () => {
  const f = await fixture({ audioGroups: [hubGroup('speech', [guideKey(2801)])] });
  f.send(ready);
  assertActive(f, { image: 'group-26' });
  assert.deepEqual([...payload(f).enabledConnections.audio], []);
  await f.ack();
  f.send({ ...openVideo, mediaType: 'audio' });
  await flush();
  assert.equal(f.guide.view.mediaType, 'audio');
  assert.deepEqual(requests(f), [imageA]);
  assert.deepEqual(savedEnabled(f), [imageA]);
  assert.equal(f.guide.view.audioOptions.groups.length, 1);
});

test('first speech-only visit waits for explicit creation before granting a new key', async () => {
  const f = await fixture({ groups: [], saved: null, audioGroups: [hubGroup('speech')] });
  assert.equal(f.guide.view.mediaType, 'audio');
  assert.deepEqual(requests(f), []);
  const choice = { media_type: 'audio', group_id: 28, create_key: true };
  await f.guide.choose([choice]);
  f.send(ready);
  assertEnabled(f, { audio: ['audio-group-28-key-2801'] });
  assert.deepEqual(requests(f), [choice]);
  await f.ack();
  assert.deepEqual(savedEnabled(f), [{ media_type: 'audio', group_id: 28, key_id: boundKey(28) }]);
});

const historyVideo = { group_id: 28, key_id: 2809, media_type: 'video' };
const historyRequest = { ...historyVideo, restore_only: true };
const historyOnly = { groups: [], saved: null, savedEnabled: [historyVideo], hubVideoHistoryGroups: [28] };

function assertVideoHistory(f) {
  const config = payload(f);
  assert.equal(config.historyOnly, true);
  assert.equal(config.selectActive, false);
  assert.equal(config.retainGrantedConnections, false);
  assert.deepEqual({ ...config.enabledConnections }, {});
  assertActive(f, {});
  assert.equal(config.user_id, 9);
  assert.equal(config.main_origin, new URL(f.frame.src).searchParams.get('src_host'));
  assert.equal(config.selectedConnectionId, 'video-group-28-key-2809');
  assert.equal(config.authorizationKeyId, historyVideo.key_id);
  assert.equal(config.connections.length, 1);
  assert.equal(config.capabilities.length, 1);
  const [connection] = config.connections, [cap] = config.capabilities;
  assert.equal(connection.id, config.selectedConnectionId);
  assert.equal(connection.protocol, 'hub_video');
  assert.equal(connection.transport.baseUrl, config.main_origin);
  assert.equal(cap.id, connection.id);
  assert.equal(cap.connectionId, connection.id);
  assert.equal(cap.mediaType, 'video');
  assert.equal(cap.protocol, 'hub_video');
  assert.deepEqual([...cap.models], []);
  assert.equal(cap.task.statusPathTemplate, '/v1/videos/{id}');
}

test('a delisted Hub video can bootstrap queries alone, preserving the exact saved selection through ACK and reload', async () => {
  const previous = [imageA, videoA, historyVideo];
  const f = await fixture({ ...historyOnly, savedEnabled: previous, savedVideo: selectedVideo });
  assert.deepEqual(requests(f), [historyRequest]);
  assert.equal(f.guide.open, false);
  f.send(ready);
  assertVideoHistory(f);
  const first = payload(f).requestId;
  await f.ack();
  assert.equal(f.frame.hidden, false);
  assert.deepEqual(savedEnabled(f), previous);
  assert.deepEqual(savedVideo(f), selectedVideo);
  f.send(ready);
  assertVideoHistory(f);
  assert.notEqual(payload(f).requestId, first);
  await f.ack({ requestId: first });
  assert.equal(f.frame.hidden, true);
  await f.ack();
  assert.deepEqual(requests(f), [historyRequest]);
  assert.deepEqual(savedEnabled(f), previous);
  assert.deepEqual(savedVideo(f), selectedVideo);
  assert.doesNotMatch(JSON.stringify([...f.values]), /fixture-key/);
  const next = await fixture({ ...historyOnly, savedEnabled: savedEnabled(f), savedVideo: savedVideo(f) });
  assert.deepEqual(requests(next), [historyRequest]);
  next.send(ready);
  assertVideoHistory(next);
});

test('a legacy video selection can read history but never enables another key or a model still on sale', async () => {
  const legacy = { group: historyVideo.group_id, key: historyVideo.key_id };
  const f = await fixture({ ...historyOnly, savedEnabled: undefined, savedVideo: legacy,
    videoGroups: [hubGroup('video', [guideKey(boundKey(28))])] });
  assert.deepEqual(requests(f), [historyRequest]);
  f.send(ready);
  assertVideoHistory(f);
  await f.ack();
  assert.deepEqual(savedVideo(f), legacy);
  assert.equal(savedEnabled(f), null);
  f.send(openVideo);
  await flush();
  assert.equal(f.guide.open, true);
  assert.equal(f.guide.view.selectedChoices.length, 0);
  assert.deepEqual(requests(f), [historyRequest]);
  const current = { ...historyVideo, key_id: boundKey(28) };
  await f.guide.choose([current]);
  assertEnabled(f, { video: ['video-group-28-key-2801'] });
  assert.notEqual(payload(f).historyOnly, true);
  assert.deepEqual(requests(f), [historyRequest, current]);
  assert.equal(savedEnabled(f), null);
  await f.ack();
  assert.deepEqual(savedEnabled(f), [current]);
  assert.deepEqual(savedVideo(f), { group: 28, key: current.key_id });
});

test('an available confirmed purpose takes precedence over a Hub history fallback', async () => {
  const f = await fixture({ savedEnabled: [historyVideo, imageA], hubVideoHistoryGroups: [28] });
  assert.deepEqual(requests(f), [imageA]);
  f.send(ready);
  assertEnabled(f, { image: ['group-26'] });
  assert.notEqual(payload(f).historyOnly, true);
});

test('an unlisted, malformed or non-video preference never authorizes a history connection', async () => {
  for (const override of [
    { hubVideoHistoryGroups: [] },
    { hubVideoHistoryGroups: [29] },
    { savedEnabled: [videoA] },
    { savedEnabled: [{ ...historyVideo, media_type: 'audio' }] },
    { savedEnabled: [{ ...historyVideo, media_type: 'text' }] },
    { savedEnabled: [{ group_id: 28, key_id: historyVideo.key_id }] },
    { savedEnabled: [{ ...historyVideo, create_key: true }] },
    { savedEnabled: [{ ...historyVideo, key_id: 0 }] },
    { savedEnabled: [{ ...historyVideo, key_id: '2809' }] },
    { savedEnabled: [{ ...historyVideo, key_id: Number.MAX_SAFE_INTEGER + 1 }] },
    { savedEnabled: [], savedVideo: { group: 28, key: 0 } },
  ]) {
    const f = await fixture({ ...historyOnly, ...override });
    assert.deepEqual(requests(f), []);
    assert.equal(f.frame.frameSets, 0);
    assert.equal(f.document.body.dataset.state, 'recovery');
  }
});

test('a rejected history restore falls back to normal entry without a replacement key or an extra request', async () => {
  for (const groups of [[], [{ id: 27, name: 'Other' }]]) {
    const f = await fixture({ ...historyOnly, groups, connection: () =>
      ({ ok: false, status: 403, data: { error: 'studio_key_unavailable' } }) });
    assert.deepEqual(requests(f), [historyRequest]);
    assert.equal(f.frame.frameSets, 0);
    assert.equal(f.document.body.dataset.state, groups.length ? 'guide' : 'recovery');
    assert.deepEqual(savedEnabled(f), [historyVideo]);
  }
});

test('an unexpected principal, protocol, origin or returned connection cannot become a history grant', async () => {
  for (const change of [
    data => data.user_id++,
    data => data.authorizationKeyId++,
    data => { data.main_origin = 'other'; },
    data => { data.connections[0].transport.baseUrl = 'other'; },
    data => { data.connections[0].protocol = data.capabilities[0].protocol = 'legacy_video'; },
    data => { data.capabilities[0].connectionId = 'video-group-28-key-2801'; },
    data => { data.connections.push({ ...data.connections[0] }); },
  ]) {
    const f = await fixture({ ...historyOnly, connection: ({ body }, config) => {
      const data = config(body.group_id, body.key_id, body.restore_only, body.media_type);
      change(data);
      return { ok: true, data };
    } });
    assert.deepEqual(requests(f), [historyRequest]);
    assert.equal(f.frame.frameSets, 0);
    assert.equal(f.last('sub2api:media-studio-config'), undefined);
    assert.deepEqual(savedEnabled(f), [historyVideo]);
  }
});

test('a later task query cannot become an enabled connection on a history-only reload', async () => {
  const f = await fixture({ ...historyOnly, hubVideoHistoryGroups: [28, 26] });
  f.send(ready);
  await f.ack();
  const requestId = crypto.randomUUID();
  f.send({ type: 'sub2api:canvas-restore-connection', connectionId: 'video-group-26-key-2698', requestId });
  await flush();
  assert.equal(payload(f).requestId, requestId);
  assert.equal(payload(f).selectActive, false);
  f.send(ready);
  assertVideoHistory(f);
  await f.ack();
  assert.deepEqual(savedEnabled(f), [historyVideo]);
  assert.deepEqual(requests(f), [historyRequest, { ...videoA, restore_only: true }]);
});

test('a fresh tab uses its explicit choice before consulting an old Hub video preference', async () => {
  const { browser, receiver } = tabPair();
  const source = await fixture({ browser, saved: null });
  source.host();
  source.guide.launch([imageB]);
  const target = await fixture({ browser: receiver, savedEnabled: [historyVideo], hubVideoHistoryGroups: [28] });
  assert.deepEqual(requests(target), [imageB]);
  target.send(ready);
  assertEnabled(target, { image: ['group-27'] });
  assert.deepEqual(savedEnabled(target), [historyVideo]);
  await target.ack();
  assert.deepEqual(savedEnabled(target), [imageB]);
});
