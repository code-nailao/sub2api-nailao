import test from 'node:test';
import assert from 'node:assert/strict';
import { createStudioFixture as fixture, CUSTOM_ID, SETUP_ID, MANAGE_ID } from './studio.fixture.mjs';
import { boundKey, guideKey } from './creation-guide.fixture.mjs';

const flush = () => new Promise((resolve) => setImmediate(resolve));

test('new Studio stays behind one loading state until both connection and shell ACK', async () => {
  const f = await fixture();
  f.host();
  await f.ackConnection();
  assert.equal(f.frame.hidden, true);
  assert.equal(f.document.body.dataset.state, 'loading');
  assert.equal(f.connectionBar.hidden, true);
  assert.notEqual(f.document.body.dataset.integrated, 'true');
  f.send({ type: 'sub2api:image-studio-shell-ready', version: 1 });
  const shell = f.last('sub2api:image-studio-shell-config');
  assert.equal(shell.shellMode, 'standalone');
  assert.equal(shell.viewer.balance, 0);
  f.send({ type: 'sub2api:image-studio-shell-config-applied', version: 1, requestId: shell.requestId, revision: shell.revision }, { fromOrigin: 'https://evil.example' });
  await flush();
  assert.notEqual(f.document.body.dataset.integrated, 'true');
  await f.ackShell();
  assert.equal(f.document.body.dataset.integrated, 'true');
  assert.equal(f.parentMessages.at(-1).integrated, true);
  assert.equal(f.parentMessages.at(-1).shellMode, 'standalone');
  assert.equal(new URL(f.frame.src).searchParams.get('ui_mode'), 'embedded');
});

test('group changes keep one iframe, fence requests/ACKs, and preserve the selected group on failure', async () => {
  let fail = false;
  const f = await fixture({ connection: (options, config) => fail ? { ok: false, status: 503 } : { ok: true, status: 200, data: config(options.body.group_id) } });
  const shell = await f.integrate();
  const request = { type: 'sub2api:image-studio-select-group', version: 1, requestId: 'selection-request-0001', revision: shell.revision, groupId: 27 };
  f.send(request, { fromOrigin: 'https://evil.example' });
  await flush();
  assert.equal(f.calls.filter((call) => call.path.endsWith('/connection')).length, 1);
  f.send(request);
  f.send(request);
  await flush();
  const config = f.last('sub2api:image-studio-config');
  assert.equal(config.requestId, request.requestId);
  assert.equal(f.calls.filter((call) => call.path.endsWith('/connection')).length, 2);
  f.send({ type: 'sub2api:image-studio-config-applied', payload: { status: 'applied', profileId: 'sub2api-image-studio-group-27', requestId: request.requestId, revision: request.revision + 1 } });
  await flush();
  assert.equal(f.last('sub2api:image-studio-select-group-result'), undefined);
  await f.ackConnection();
  const next = await f.ackShell();
  assert.equal(next.selectedGroupId, 27);
  assert.equal(f.frameSets, 1);
  fail = true;
  f.send({ ...request, requestId: 'selection-request-0002', revision: next.revision, groupId: 26 });
  await flush();
  assert.equal(f.last('sub2api:image-studio-select-group-result').status, 'error');
  assert.equal(f.last('sub2api:image-studio-shell-config').selectedGroupId, 27);
  assert.equal(f.frameSets, 1);
});

test('revoked remembered group is never silently replaced and no group is auto-authorized', async () => {
  const f = await fixture({ saved: { group: 999, key: boundKey(999) } });
  assert.equal(f.guide.open, true);
  assert.equal(f.guide.options.stale, true);
  assert.equal(connections(f), 0);
  assert.equal(f.frame.hidden, true);
  assert.equal(f.frameSets, 0);
});

test('theme/viewer refresh do not navigate; lock clears the iframe and rejects late messages', async () => {
  const f = await fixture();
  await f.integrate();
  f.host(2, 'embedded');
  const shell = await f.ackShell();
  assert.equal(shell.shellMode, 'embedded');
  assert.equal(f.frameSets, 1);
  f.send({ type: 'sub2api:image-studio-lock', version: 1, revision: shell.revision });
  assert.equal(f.locked, true);
  assert.equal(f.frame.src, 'about:blank');
  assert.equal(f.frame.hidden, true);
  assert.equal(f.parentMessages.at(-1).integrated, false);
  f.send({ type: 'sub2api:image-studio-shell-config-applied', version: 1, requestId: shell.requestId, revision: shell.revision });
  await flush();
  assert.equal(f.frame.hidden, true);
});

test('unconfirmed switch remains uncertain until another explicit successful selection', async () => {
  const f = await fixture();
  const shell = await f.integrate();
  f.send({ type: 'sub2api:image-studio-select-group', version: 1, requestId: 'selection-request-0003', revision: shell.revision, groupId: 27 });
  await flush();
  const timer = [...f.timers.values()].find((entry) => entry.delay === 500);
  assert.ok(timer);
  for (let i = 0; i < 31; i++) timer.callback();
  assert.equal(f.last('sub2api:image-studio-select-group-result').reconnectRequired, true);
  assert.equal(f.frameSets, 1);
});

test('shell timeout restores the native host, while successful theme updates never flash fallback chrome', async () => {
  const f = await fixture();
  await f.integrate();
  const count = f.parentMessages.length;
  f.host(2);
  assert.equal(f.document.body.dataset.integrated, 'true');
  assert.equal(f.parentMessages.length, count);
  await f.ackShell();
  assert.equal(f.document.body.dataset.integrated, 'true');
  assert.ok(f.parentMessages.slice(count).every((item) => item.integrated === true));
  f.host(3);
  const timer = [...f.timers.values()].find((entry) => entry.delay === 500);
  for (let i = 0; i < 31; i++) timer.callback();
  assert.equal(f.document.body.dataset.integrated, 'false');
  assert.equal(f.parentMessages.at(-1).integrated, false);
  assert.equal(f.frameSets, 1);
});

test('session failure while waiting for ACK never unlocks the workspace', async () => {
  let rejectSession = false;
  const f = await fixture({ session: async () => { if (rejectSession) throw Error('session unavailable'); } });
  await f.ackConnection();
  f.host();
  f.send({ type: 'sub2api:image-studio-shell-ready', version: 1 });
  rejectSession = true;
  await f.ackShell();
  assert.notEqual(f.document.body.dataset.integrated, 'true');
  assert.ok(f.parentMessages.every((item) => item.integrated !== true));
});

test('lost shell ACK recovers through a new handshake before another group switch', async () => {
  const f = await fixture();
  f.host();
  await f.ackConnection();
  f.send({ type: 'sub2api:image-studio-shell-ready', version: 1 });
  const firstShell = f.last('sub2api:image-studio-shell-config');
  // The new Studio has applied this shell, but its ACK did not arrive.
  const timer = [...f.timers.values()].find((entry) => entry.delay === 500);
  for (let i = 0; i < 31; i++) timer.callback();
  assert.equal(f.document.body.dataset.integrated, 'false');
  assert.equal(f.select.disabled, true);
  assert.equal(f.reconnect.hidden, false);
  assert.equal(f.reconnect.disabled, false);
  const connections = f.studioMessages.filter((item) => item.type === 'sub2api:image-studio-config').length;
  f.select.value = '27';
  f.select.onchange();
  await flush();
  assert.equal(f.studioMessages.filter((item) => item.type === 'sub2api:image-studio-config').length, connections);
  f.reconnect.onclick();
  const recovered = f.last('sub2api:image-studio-shell-config');
  assert.ok(recovered.revision > firstShell.revision);
  assert.equal(recovered.selectedGroupId, 26);
  await f.ackShell();
  assert.equal(f.reconnect.hidden, true);
  f.send({ type: 'sub2api:image-studio-select-group', version: 1, requestId: 'selection-after-recovery', revision: recovered.revision, groupId: 27 });
  await flush();
  await f.ackConnection();
  const switched = await f.ackShell();
  assert.equal(switched.selectedGroupId, 27);
  assert.equal(f.frameSets, 1);
});

test('initial connection timeout remains retryable before any new shell was published', async () => {
  const f = await fixture();
  f.send({ type: 'sub2api:image-studio-shell-ready', version: 1 });
  assert.equal(f.last('sub2api:image-studio-shell-config'), undefined);
  const timer = [...f.timers.values()].find((entry) => entry.delay === 500);
  for (let i = 0; i < 31; i++) timer.callback();
  assert.equal(f.select.disabled, false);
  assert.equal(f.reconnect.hidden, true);
  f.select.value = '26';
  f.select.onchange();
  await flush();
  await f.ackConnection();
  await f.ackShell();
  assert.equal(f.document.body.dataset.integrated, 'true');
  assert.equal(f.frameSets, 1);
});


test('older peers get recovery controls after the startup deadline without iframe navigation', async () => {
  const f = await fixture();
  await f.ackConnection();
  assert.equal(f.frame.hidden, true);
  const deadline = [...f.timers.values()].find((entry) => entry.delay === 20000);
  deadline.callback();
  assert.equal(f.document.body.dataset.state, 'recovery');
  assert.equal(f.document.body['aria-busy'], 'false');
  assert.equal(f.connectionBar.hidden, false);
  assert.equal(f.frame.hidden, false);
  assert.equal(f.frameSets, 1);
});

test('initial connection failure offers retry without discarding the iframe', async () => {
  let failed = true;
  const f = await fixture({ connection: (options, config) => failed
    ? { ok: false, status: 503 }
    : { ok: true, status: 200, data: config(options.body.group_id) } });
  assert.equal(f.document.body.dataset.state, 'recovery');
  assert.equal(f.retry.disabled, false);
  f.send({ type: 'sub2api:image-studio-shell-ready', version: 1 });
  assert.equal(f.last('sub2api:image-studio-shell-config'), undefined);
  assert.equal(f.document.body.dataset.state, 'recovery');
  failed = false;
  f.retry.onclick();
  await flush();
  await f.ackConnection();
  f.send({ type: 'sub2api:image-studio-shell-ready', version: 1 });
  await f.ackShell();
  assert.equal(f.document.body.dataset.state, 'ready');
  assert.equal(f.loadingPanel.hidden, true);
  assert.equal(f.connectionBar.hidden, true);
  assert.equal(f.frameSets, 1);
});

test('no groups exposes a helpful recovery instead of a never-ending spinner', async () => {
  const f = await fixture({ groupList: [] });
  assert.equal(f.document.body.dataset.state, 'recovery');
  assert.match(f.message.textContent, /没有可用/);
  assert.equal(f.select.disabled, true);
  assert.equal(f.calls.filter((item) => item.path.endsWith('/connection')).length, 0);
});

test('locked sessions expose login and never retry or reveal an old frame', async () => {
  const f = await fixture();
  await f.integrate();
  f.window.dispatchEvent(new Event('sources:locked'));
  assert.equal(f.document.body.dataset.state, 'recovery');
  assert.equal(f.retry.hidden, true);
  assert.equal(f.login.hidden, false);
  assert.equal(f.frame.hidden, true);
  assert.equal(f.frame.src, 'about:blank');
  const calls = f.calls.length;
  f.retry.onclick();
  await flush();
  assert.equal(f.calls.length, calls);
});


test('transient metadata failure retries the same bootstrap without a page reload', async () => {
  let failed = true;
  const f = await fixture({ groupsResponse: () => failed
    ? { ok: false, status: 503 }
    : { ok: true, status: 200, data: { user_id: 9, groups: [{ id: 26, name: 'Images' }], studio_url: 'https://studio.example', main_origin: 'https://main.example' } } });
  assert.equal(f.document.body.dataset.state, 'recovery');
  assert.equal(f.frameSets, 0);
  failed = false;
  f.retry.onclick();
  await flush();
  await f.integrate();
  assert.equal(f.document.body.dataset.state, 'ready');
  assert.equal(f.frameSets, 1);
});

test('theme changes preserve the integrated view and update recovery colors', async () => {
  const f = await fixture();
  await f.integrate();
  f.host(2);
  assert.equal(f.document.documentElement.dataset.theme, 'dark');
  assert.equal(f.loadingPanel.hidden, true);
  assert.equal(f.connectionBar.hidden, true);
  assert.equal(f.frameSets, 1);
});

const select = (groupId, revision, requestId) => ({ type: 'sub2api:image-studio-select-group', version: 1, requestId, revision, groupId });
const connections = (f) => f.calls.filter((call) => call.path.endsWith('/connection')).length;
// Messages are built in the page's realm; copy the IDs before comparing them.
const ids = (groups) => Array.from(groups, (group) => group.id);

test('settings entries follow the groups and open a dialog instead of connecting', async () => {
  const f = await fixture({ custom: 'available', admin: true });
  const shell = await f.integrate();
  assert.deepEqual(ids(shell.groups), [26, 27, SETUP_ID, MANAGE_ID]);
  assert.equal(shell.groups.at(-2).name, '＋ 自定义连接（用我的密钥）…');
  const before = connections(f);
  f.send(select(SETUP_ID, shell.revision, 'settings-request-0001'));
  await flush();
  const result = f.last('sub2api:image-studio-select-group-result');
  assert.equal(result.requestId, 'settings-request-0001');
  assert.equal(result.status, 'error');
  assert.equal(result.message, '');
  assert.equal(result.reconnectRequired, false);
  assert.equal(f.settings.length, 1);
  assert.equal(f.settings[0].kind, 'custom');
  assert.equal(connections(f), before);
  assert.equal(f.last('sub2api:image-studio-config-applied'), undefined);
  // A repeated message is one request, not a second dialog.
  f.send(select(SETUP_ID, shell.revision, 'settings-request-0001'));
  await flush();
  assert.equal(f.settings.length, 1);
  // Saving starts the page again on the saved connection; removing forgets it.
  f.settings[0].onSaved(true);
  assert.equal(f.values.get('sources:studio:last-group:9'), String(CUSTOM_ID));
  assert.equal(f.state.reloads, 1);
  f.settings[0].onSaved(false);
  assert.equal(f.values.has('sources:studio:last-group:9'), false);
  assert.equal(f.state.reloads, 2);
});

test('group settings are an administrator entry and saving republishes the groups', async () => {
  const f = await fixture({ admin: true });
  const shell = await f.integrate();
  assert.deepEqual(ids(shell.groups), [26, 27, MANAGE_ID]);
  f.send(select(MANAGE_ID, shell.revision, 'manage-request-00001'));
  await flush();
  assert.equal(f.settings.at(-1).kind, 'manage');
  f.state.groupList = [...f.state.groupList, { id: 28, name: 'Added' }];
  f.settings.at(-1).onSaved();
  await flush();
  assert.deepEqual(ids(f.last('sub2api:image-studio-shell-config').groups), [26, 27, 28, MANAGE_ID]);
  assert.equal(f.state.reloads, 0);

  const user = await fixture();
  const plain = await user.integrate();
  assert.deepEqual(ids(plain.groups), [26, 27]);
  for (const id of [MANAGE_ID, SETUP_ID, CUSTOM_ID]) {
    user.send(select(id, plain.revision, `forged-request-${id}`));
    await flush();
    assert.equal(user.last('sub2api:image-studio-select-group-result').message, '分组信息已更新，请重新选择。');
  }
  assert.equal(user.settings.length, 0);
  assert.equal(connections(user), 1);
});

test('a saved own-key connection is offered and connected like a group', async () => {
  const f = await fixture({ custom: 'configured', saved: { group: CUSTOM_ID, key: boundKey(CUSTOM_ID) } });
  assert.equal(f.calls.find((call) => call.path.endsWith('/connection')).options.body.group_id, CUSTOM_ID);
  const shell = await f.integrate();
  assert.deepEqual(ids(shell.groups), [26, 27, CUSTOM_ID, SETUP_ID]);
  assert.equal(shell.groups.at(-1).name, '修改自定义连接…');
  assert.equal(shell.selectedGroupId, CUSTOM_ID);
  assert.equal(f.document.body.dataset.integrated, 'true');
  f.send(select(26, shell.revision, 'switch-back-request-01'));
  await flush();
  assert.equal(f.calls.at(-1).options.body.group_id, 26);
});

test('an account without registered groups is offered its own key, and a lock withdraws the offer', async () => {
  const f = await fixture({ groupList: [], custom: 'available' });
  assert.equal(f.document.body.dataset.state, 'guide');
  assert.equal(f.guide.open, true);
  assert.equal(f.guide.options.groups.length, 0);
  assert.equal(f.guide.data.custom.enabled, true);
  assert.equal(f.customButton.hidden, false);
  assert.equal(f.manageButton.hidden, true);
  assert.equal(f.manageRecoveryButton.hidden, true);
  f.connectionMenu.open = true;
  f.guide.custom();
  assert.equal(f.settings.at(-1).kind, 'custom');
  assert.equal(f.connectionMenu.open, false);
  f.window.dispatchEvent(new Event('sources:locked'));
  assert.equal(f.guide.open, false);
  assert.equal(f.ownKeyButton.hidden, true);
  f.ownKeyButton.onclick();
  assert.equal(f.settings.length, 1);

  const off = await fixture({ groupList: [] });
  assert.match(off.message.textContent, /请联系管理员/);
  assert.equal(off.ownKeyButton.hidden, true);
});

const staleConnection = { ok: false, status: 409,
  data: { error: 'custom_connection_needs_update', message: '这把密钥所在的分组已经变化，请重新打开“自定义连接”保存一次。' } };

test('a stale own-key connection asks to resave and opens its dialog', async () => {
  const f = await fixture({ custom: 'configured', saved: { group: CUSTOM_ID, key: boundKey(CUSTOM_ID) }, connection: () => staleConnection });
  assert.equal(f.document.body.dataset.state, 'recovery');
  assert.equal(f.message.textContent, staleConnection.data.message);
  assert.equal(f.retry.textContent, '打开自定义连接');
  f.retry.onclick();
  assert.equal(f.settings.at(-1).kind, 'custom');
  assert.equal(f.calls.filter((call) => call.path.endsWith('/connection')).length, 1);
});

test('a stale connection keeps its action and never publishes an empty shell when the child is ready', async () => {
  const f = await fixture({ custom: 'configured', saved: { group: CUSTOM_ID, key: boundKey(CUSTOM_ID) }, connection: () => staleConnection });
  f.send({ type: 'sub2api:image-studio-shell-ready', version: 1 });
  assert.equal(f.last('sub2api:image-studio-shell-config'), undefined);
  assert.equal(f.document.body.dataset.state, 'recovery');
  assert.equal(f.message.textContent, staleConnection.data.message);
  assert.equal(f.retry.textContent, '打开自定义连接');
  assert.equal(f.frame.hidden, true);
});

test('an unrelated 409 keeps the released wording', async () => {
  const f = await fixture({ connection: () => ({ ok: false, status: 409, data: { error: 'settings_changed' } }) });
  assert.equal(f.message.textContent, '暂时无法连接此分组，请重试。已有作品和输入内容已保留。');
  assert.equal(f.retry.textContent, '重试连接');
  assert.equal(f.settings.length, 0);
});

test('a normal failure after a stale connection keeps the resave entry', async () => {
  let stale = true;
  const f = await fixture({ custom: 'configured', saved: { group: CUSTOM_ID, key: boundKey(CUSTOM_ID) },
    connection: () => stale ? staleConnection : { ok: false, status: 503 } });
  assert.equal(f.retry.textContent, '打开自定义连接');
  stale = false;
  f.select.value = '26';
  f.select.onchange();
  await flush();
  assert.equal(f.message.textContent, '暂时无法连接此分组，请重试。已有作品和输入内容已保留。');
  assert.equal(f.retry.textContent, '打开自定义连接');
  f.retry.onclick();
  assert.equal(f.settings.at(-1).kind, 'custom');
});

test('a new acknowledged configuration clears the resave entry', async () => {
  let stale = true;
  const f = await fixture({ custom: 'configured', saved: { group: CUSTOM_ID, key: boundKey(CUSTOM_ID) },
    connection: (options, config) => stale ? staleConnection : { ok: true, status: 200, data: config(options.body.group_id) } });
  assert.equal(f.retry.textContent, '打开自定义连接');
  stale = false;
  f.select.value = '26';
  f.select.onchange();
  await flush();
  await f.ackConnection();
  f.send({ type: 'sub2api:image-studio-shell-ready', version: 1 });
  await f.ackShell();
  assert.equal(f.document.body.dataset.state, 'ready');
  assert.equal(f.retry.textContent, '重试连接');
});

test('non-stale connection failures keep the released wording', async () => {
  const f = await fixture({ connection: () => ({ ok: false, status: 503 }) });
  assert.equal(f.document.body.dataset.state, 'recovery');
  assert.equal(f.message.textContent, '暂时无法连接此分组，请重试。已有作品和输入内容已保留。');
  assert.equal(f.retry.textContent, '重试连接');
  f.retry.onclick();
  await flush();
  assert.equal(f.settings.length, 0);
  assert.equal(f.calls.filter((call) => call.path.endsWith('/connection')).length, 2);
});

for (const status of [409, 401, 200]) {
  test(`Studio restart retires an unnumbered recovery response (${status}) without replay`, async () => {
    let finish, requests = 0;
    const deferred = new Promise((resolve) => { finish = resolve; });
    const f = await fixture({ connection: (options, config) => {
      requests++;
      if (requests === 1) return { ok: false, status: 503 };
      if (requests === 2) return deferred;
      return { ok: true, status: 200, data: config(options.body.group_id) };
    } });
    f.send({ type: 'sub2api:image-studio-shell-ready', version: 1 });
    f.retry.onclick();
    await flush();
    const request = f.calls.filter((call) => call.path.endsWith('/connection')).at(-1);
    assert.equal(request.options.isCurrent(), true);

    f.send({ type: 'sub2api:image-studio-shell-ready', version: 1 });
    assert.equal(request.options.isCurrent(), false);
    // The released client sends another ready after its store initializes.
    // It must not replace explicit recovery with an empty integrated shell.
    f.send({ type: 'sub2api:image-studio-shell-ready', version: 1 });
    assert.equal(f.document.body.dataset.state, 'recovery');
    assert.equal(f.retry.disabled, false);
    const before = f.message.textContent;
    finish(status === 409 ? staleConnection : status === 401
      ? { ok: false, status, data: { error: 'admin_login_required' } }
      : { ok: true, status, data: { selectedConnectionId: 'group-26' } });
    await flush();
    assert.equal(f.message.textContent, before);
    assert.equal(f.retry.textContent, '重试连接');
    assert.equal(f.locked, false);
    assert.equal(requests, 2);
    assert.equal(f.last('sub2api:image-studio-config'), undefined);

    f.retry.onclick();
    await flush();
    await f.ackConnection();
    await f.ackShell();
    assert.equal(requests, 3);
    assert.equal(f.document.body.dataset.state, 'ready');
    assert.equal(f.values.get('sources:studio:last-group:9'), '26');
  });
}

test('a new Studio ready before iframe load abandons the old custom selection and restores the acknowledged group', async () => {
  let finish;
  const deferred = new Promise((resolve) => { finish = resolve; });
  const f = await fixture({ custom: 'configured', connection: (options, config) => options.body.group_id === CUSTOM_ID
    ? deferred : { ok: true, status: 200, data: config(options.body.group_id) } });
  const oldShell = await f.integrate();
  const old = { type: 'sub2api:image-studio-select-group', version: 1, requestId: 'old-studio-selection', revision: oldShell.revision, groupId: CUSTOM_ID };
  f.send(old);
  await flush();
  const before = f.studioMessages.length;
  f.send({ type: 'sub2api:image-studio-shell-ready', version: 1 });
  finish(staleConnection);
  await flush();
  assert.equal(f.studioMessages.slice(before).some((m) => m.requestId === old.requestId), false);
  const bootstrap = f.last('sub2api:image-studio-config');
  assert.equal(bootstrap.payload.selectedConnectionId, 'group-26');
  assert.equal(bootstrap.requestId, undefined);
  await f.ackConnection();
  const recovered = await f.ackShell();
  assert.equal(recovered.selectedGroupId, 26);
  assert.equal(f.retry.textContent, '重试连接');
  assert.equal(f.document.body.dataset.state, 'ready');
});

test('Studio repeated startup ready and a late iframe load do not replay an acknowledged connection', async () => {
  const f = await fixture();
  const ready = { type: 'sub2api:image-studio-shell-ready', version: 1 };
  f.send(ready);
  await f.ackConnection();
  const old = await f.ackShell();
  // The published client's initialized effect queues the second ready after
  // the queued shell's ACK, even if a resource is still delaying iframe load.
  f.send(ready);
  const current = await f.ackShell();
  assert.ok(current.revision > old.revision);
  const count = f.studioMessages.length;
  f.frame.dispatchEvent(new Event('load'));
  assert.equal(f.studioMessages.length, count);
  assert.equal(f.frameSets, 1);
  assert.equal(connections(f), 1);
  assert.equal(f.frame.hidden, false);
  assert.equal(f.document.body.dataset.state, 'ready');
});

test('Studio restart retires an ACK waiting for session validation', async () => {
  let release, hold = false;
  const gate = new Promise((resolve) => { release = resolve; });
  const f = await fixture({ session: async () => { if (hold) await gate; } });
  const oldShell = await f.integrate();
  f.send(select(27, oldShell.revision, 'old-session-ack-0001'));
  await flush();
  hold = true;
  const oldAck = f.ackConnection();
  f.send({ type: 'sub2api:image-studio-shell-ready', version: 1 });
  release();
  await oldAck;
  assert.equal(f.values.get('sources:studio:last-group:9'), '26');
  assert.equal(f.last('sub2api:image-studio-shell-config').selectedGroupId, 26);
  assert.equal(f.last('sub2api:image-studio-select-group-result'), undefined);
});

test('Studio restart retires a pending metadata poll and an old settings callback', async () => {
  let finish, reads = 0;
  const gate = new Promise((resolve) => { finish = resolve; });
  const groups = { user_id: 9, groups: [{ id: 26, name: 'Images' }], studio_url: 'https://studio.example', main_origin: 'https://main.example',
    custom: { group_id: CUSTOM_ID, setup_id: SETUP_ID, enabled: true }, viewer: { balance: 1 } };
  const f = await fixture({ groupsResponse: () => ++reads === 1 ? { ok: true, data: groups } : gate });
  const shell = await f.integrate();
  f.send(select(SETUP_ID, shell.revision, 'old-custom-save-0001'));
  const poll = [...f.timers.values()].find((entry) => entry.delay === 30000).callback();
  f.send({ type: 'sub2api:image-studio-shell-ready', version: 1 });
  f.settings.at(-1).onSaved(true);
  finish({ ok: true, data: { ...groups, groups: [], viewer: { balance: 999 } } });
  await poll;
  assert.equal(f.state.reloads, 0);
  assert.equal(f.values.get('sources:studio:last-group:9'), '26');
  const fresh = await f.ackShell();
  assert.equal(fresh.selectedGroupId, 26);
  assert.equal(fresh.viewer.balance, 1);
});

test('a new Studio enters the guide and asks for a key only after confirmation', async () => {
  const f = await fixture({ saved: null, groupList: [
    { id: 26, name: 'Images', keys: [], bound_key_id: 0 },
    { id: 27, name: 'Grok', description: 'For reference images', keys: [], bound_key_id: 0, recommended: true },
  ] });
  assert.equal(f.guide.open, true);
  assert.equal(f.frameSets, 0);
  assert.equal(connections(f), 0);
  assert.deepEqual(ids(f.guide.options.groups), [27, 26]);
  assert.equal(f.guide.options.groups[0].description, 'For reference images');

  // An unconfirmed or reloaded picker can read metadata any number of times.
  await f.guide.refresh(27);
  assert.equal(connections(f), 0);
  f.guide.choose({ group_id: 27, create_key: true });
  await flush();
  assert.deepEqual({ ...f.calls.find(call => call.path.endsWith('/connection')).options.body }, { group_id: 27, create_key: true });
  await f.integrate();
  assert.deepEqual(JSON.parse(f.values.get('sources:creation:9:studio')), { group: 27, key: boundKey(27) });
});

test('Studio reopens the guide when a saved key was revoked after loading the list', async () => {
  let revoked = false;
  const f = await fixture({ connection: () => ({
    ok: false, status: 403, data: { error: 'studio_key_unavailable', message: '请选择另一把密钥。' },
  }), groupsResponse: () => {
    const keys = revoked ? [guideKey(2699)] : [guideKey(boundKey(26)), guideKey(2699)];
    revoked = true;
    return { ok: true, status: 200, data: { user_id: 9, studio_url: 'https://studio.example', main_origin: 'https://main.example',
      groups: [{ id: 26, name: 'Images', keys, create_blocked: true }] } };
  } });
  assert.equal(f.guide.open, true);
  assert.equal(f.guide.view.reason, '请选择另一把密钥。');
  assert.deepEqual(Array.from(f.guide.options.groups[0].keys, key => key.id), [2699]);
  assert.equal(connections(f), 1);
  assert.equal(f.frame.hidden, true);
});

test('Studio uses the chosen new key for the same group after a trusted guide request and saves only the acknowledged choice', async () => {
  const f = await fixture({ groupList: [
    { id: 26, name: 'Images', keys: [guideKey(boundKey(26)), guideKey(2699)] },
  ] });
  const firstShell = await f.integrate();
  const type = 'sub2api:open-creation-guide';
  f.send({ type, version: 1, revision: firstShell.revision }, { fromOrigin: 'https://outside.example' });
  f.send({ type, version: 1, revision: firstShell.revision }, { from: f.parent });
  f.send({ type, version: 1, revision: firstShell.revision - 1 });
  await flush();
  assert.equal(f.guide.open, false);

  f.send({ type, version: 1, revision: firstShell.revision, reason: 'reconnect' });
  await flush();
  assert.equal(f.guide.open, true);
  assert.equal(f.guide.view.switching, true);
  assert.match(f.guide.view.reason, /分组和密钥/);

  f.guide.choose({ group_id: 26, key_id: 2699 });
  const switchingShell = await f.ackShell();
  assert.equal(connections(f), 1);
  const request = f.last('sub2api:image-studio-request-group');
  assert.equal(request.revision, switchingShell.revision);
  assert.equal(request.groupId, 26);
  assert.equal(request.keyId, 2699);
  const reply = { ...select(26, request.revision, 'guide-selection-00001'), keyId: request.keyId };
  f.send(reply);
  await flush();
  assert.equal(connections(f), 2);
  assert.deepEqual({ ...f.calls.at(-1).options.body }, { group_id: 26, key_id: 2699 });
  const config = f.last('sub2api:image-studio-config');
  assert.equal(config.payload.selectedConnectionId, 'group-26-key-2699');
  const saved = () => JSON.parse(f.values.get('sources:creation:9:studio'));
  assert.deepEqual(saved(), { group: 26, key: boundKey(26) });

  f.send({ type: 'sub2api:image-studio-config-applied', payload: {
    status: 'applied', profileId: 'sub2api-image-studio-group-26', requestId: reply.requestId, revision: reply.revision,
  } });
  await flush();
  assert.deepEqual(saved(), { group: 26, key: boundKey(26) });

  await f.ackConnection();
  const switched = await f.ackShell();
  assert.equal(switched.selectedGroupId, 26);
  assert.equal(switched.selectedConnectionId, 'group-26-key-2699');
  assert.deepEqual(saved(), { group: 26, key: 2699 });
  assert.equal(f.frameSets, 1);
});

test('an older Studio group selector cannot create a key for an unbound group', async () => {
  const f = await fixture({ groupList: [
    { id: 26, name: 'Images' },
    { id: 27, name: 'Grok', keys: [], bound_key_id: 0 },
  ] });
  const shell = await f.integrate();
  f.send(select(27, shell.revision, 'legacy-child-select-001'));
  await flush();
  assert.equal(connections(f), 1);
  assert.equal(f.guide.open, true);
  assert.equal(f.guide.view.preferredId, 27);
});

test('Studio recovers a task credential without changing the selected group or reopening generation', async () => {
  const f = await fixture();
  const shell = await f.integrate();
  const request = { ...select(27, shell.revision, 'studio-task-restore-01'), keyId: 2799 };

  f.send(request);
  await flush();
  assert.equal(connections(f), 1);
  assert.equal(f.last('sub2api:image-studio-select-group-result').status, 'error');

  f.send({ ...request, requestId: 'studio-task-restore-02', restoreOnly: true });
  await flush();
  assert.equal(connections(f), 2);
  assert.deepEqual({ ...f.calls.at(-1).options.body }, { group_id: 27, key_id: 2799, restore_only: true });
  assert.equal(f.last('sub2api:image-studio-config').payload.selectedConnectionId, 'group-27-key-2799');
  await f.ackConnection();
  const next = await f.ackShell();
  assert.equal(next.selectedGroupId, 26);
  assert.equal(next.selectedConnectionId, 'group-26');
  assert.deepEqual(JSON.parse(f.values.get('sources:creation:9:studio')), { group: 26, key: boundKey(26) });
});

test('Studio reopens the picker after an unknown key-create result without repeating the write', async () => {
  const f = await fixture({ saved: null, groupList: [
    { id: 26, name: 'Images', keys: [], bound_key_id: 0 },
  ], connection: () => ({ ok: false, status: 503 }) });
  f.guide.choose({ group_id: 26, create_key: true });
  await flush();
  assert.equal(connections(f), 1);
  assert.equal(f.document.body.dataset.state, 'recovery');
  f.retry.onclick();
  await flush();
  assert.equal(f.guide.open, true);
  assert.equal(connections(f), 1);
});

test('a late Studio list refresh cannot reopen a cancelled switch', async () => {
  const data = { user_id: 9, studio_url: 'https://studio.example', main_origin: 'https://main.example',
    groups: [{ id: 26, name: 'Images' }] };
  let release, delay = false;
  const gate = new Promise(resolve => { release = resolve; });
  const f = await fixture({ groupsResponse: () => delay ? gate : { ok: true, data } });
  const shell = await f.integrate();
  f.send({ type: 'sub2api:open-creation-guide', version: 1, revision: shell.revision });
  await flush();
  assert.equal(f.guide.open, true);
  delay = true;
  const pending = f.guide.refresh(26);
  f.guide.cancel();
  release({ ok: true, data });
  await pending;
  assert.equal(f.guide.open, false);
  assert.equal(connections(f), 1);
  assert.equal(f.frame.hidden, false);
});

test('Studio admin recommendation edits refresh badges without replacing the selected key or publishing a switch', async () => {
  const saved = { group: 26, key: 2699 };
  const f = await fixture({ admin: true, saved, groupList: [
    { id: 26, name: 'Images', keys: [guideKey(boundKey(26)), guideKey(2699)] },
    { id: 27, name: 'Other' },
  ] });
  const shell = await f.integrate();
  f.send({ type: 'sub2api:open-creation-guide', version: 1, revision: shell.revision });
  await flush();
  f.guide.manage('display');
  const edit = f.settings.at(-1);
  assert.equal(edit.mode, 'display');
  assert.equal(edit.mediaType, 'image');
  f.state.groupList = f.state.groupList.map(group => ({ ...group, recommended: group.id === 27 }));
  edit.onSaved();
  await flush();
  assert.equal(f.guide.options.groups.find(group => group.id === 27).recommended, true);
  assert.equal(f.guide.options.initialId, 26);
  assert.equal(f.guide.options.groups[0].keys[0].id, saved.key);
  assert.deepEqual(JSON.parse(f.values.get('sources:creation:9:studio')), saved);
  assert.equal(f.last('sub2api:image-studio-request-group'), undefined);
  assert.equal(connections(f), 1);
});
