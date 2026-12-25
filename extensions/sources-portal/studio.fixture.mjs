import assert from 'node:assert/strict';
import { readFile } from 'node:fs/promises';
import vm from 'node:vm';
import { webcrypto } from 'node:crypto';
import { boundKey, CUSTOM_ID, SETUP_ID, MANAGE_ID, initialGroups, storageFixture, guideData, fixtureConnectionId, settingsFetch, guideFixture } from './creation-guide.fixture.mjs';

const roundSource = await readFile(new URL("./internal/portal/web/frame-round.js", import.meta.url), "utf8");
const source = await readFile(new URL('./internal/portal/web/studio.js', import.meta.url), 'utf8');
const flush = () => new Promise((resolve) => setImmediate(resolve));
export { CUSTOM_ID, SETUP_ID, MANAGE_ID };

// custom: 'off' | 'available' | 'configured'; admin adds the group settings entry.
export async function createStudioFixture({ remembered, saved = remembered ? null : { group: 26, key: boundKey(26) }, otherSaved, recommended, groupList = initialGroups, connection, session, groupsResponse, custom = 'off', admin = false,
  origin = 'https://main.example', studioOrigin = 'https://studio.example' } = {}) {
  const window = new EventTarget();
  const parentMessages = [], studioMessages = [], calls = [];
  const parent = { postMessage: (data, target) => { assert.equal(target, origin); parentMessages.push(data); } };
  window.parent = parent;
  const studioWindow = { postMessage: (data, target) => { assert.equal(target, studioOrigin); studioMessages.push(data); } };
  const frame = Object.assign(new EventTarget(), { contentWindow: studioWindow, hidden: true, src: '' });
  let frameSets = 0, frameSource = '';
  Object.defineProperty(frame, 'src', { get: () => frameSource, set: (value) => { frameSource = value; frameSets++; } });
  const select = { value: '', disabled: false, children: [], replaceChildren() { this.children = []; }, append(option) { this.children.push(option); } };
  const message = { textContent: '' }, keys = {}, lock = {}, reconnect = { hidden: true, disabled: false };
  const loadingPanel = {}, statusTitle = {}, connectionBar = {}, recoveryActions = {}, retry = {}, login = {};
  const customButton = { hidden: true }, manageButton = { hidden: true }, ownKeyButton = { hidden: true }, manageRecoveryButton = { hidden: true };
  const settings = [], state = { custom, admin, groupList, reloads: 0 };
  const connectionMenu = Object.assign(new EventTarget(), { open: false, querySelector: () => ({ focus() {} }) });
  const elements = { '#studio': frame, '#groups': select, '#message': message, '#keys': keys, '#lock': lock, '#reconnect': reconnect, '#loading-panel': loadingPanel, '#status-title': statusTitle, '#connection-bar': connectionBar, '#recovery-actions': recoveryActions, '#retry': retry, '#login': login, '#connection-menu': connectionMenu,
    '#custom-connection': customButton, '#manage-groups': manageButton, '#use-own-key': ownKeyButton, '#manage-groups-recovery': manageRecoveryButton };
  const document = { body: { dataset: { state: 'loading' }, setAttribute(name, value) { this[name] = value; } }, documentElement: { style: {}, dataset: {} }, visibilityState: 'visible', querySelector: (selector) => elements[selector], createElement: (tag) => { assert.equal(tag, 'option'); return {}; } };
  const { localStorage, values } = storageFixture('studio', { saved, remembered, otherSaved });
  const timers = new Map();
  let timerID = 0, locked = false;
  const context = vm.createContext({ window, document, URL, URLSearchParams, crypto: webcrypto,
    location: Object.assign(new URL(origin + '/studio?ui_mode=embedded'), { reload: () => { state.reloads++; } }),
    localStorage, fetch: settingsFetch(recommended),
    setInterval: (callback, delay) => { timers.set(++timerID, { callback, delay }); return timerID; },
    clearInterval: (id) => timers.delete(id),
    setTimeout: (callback, delay) => { timers.set(++timerID, { callback, delay }); return timerID; },
    clearTimeout: (id) => timers.delete(id),
  });
  const { guide, modules } = guideFixture(context);
  const config = (id, keyId, restore) => ({ version: 2, surface: 'image_studio',
    selectedConnectionId: fixtureConnectionId(id, keyId, restore), authorizationKeyId: keyId || boundKey(id), authorizationName: `生图 · ${id}` });
  const groupsData = () => ({ user_id: 9, groups: state.groupList, studio_url: studioOrigin, main_origin: origin, viewer: { displayName: 'Alice', balance: 0 },
    custom: { group_id: CUSTOM_ID, setup_id: SETUP_ID, enabled: state.custom !== 'off', configured: state.custom === 'configured' },
    can_manage: state.admin, manage_id: MANAGE_ID });
  const auth = new vm.SyntheticModule(['authorizedJSON', 'clearSession', 'currentToken'], function () {
    this.setExport('authorizedJSON', async (path, options) => {
      calls.push({ path, options });
      if (path === '/api/studio/groups' || path === '/api/studio/guide') {
        const result = groupsResponse ? await groupsResponse(path) : { ok: true, status: 200, data: groupsData() };
        if (path === '/api/studio/guide' && result.ok) return { ...result, data: guideData(result.data) };
        return result;
      }
      if (connection) return connection(options, config);
      return { ok: true, status: 200, data: config(options.body.group_id, options.body.key_id, options.body.restore_only) };
    });
    this.setExport('clearSession', () => { locked = true; window.dispatchEvent(new Event('sources:locked')); });
    this.setExport('currentToken', async () => { if (locked) throw Error('locked'); await session?.(); return 'never-sent'; });
  }, { context });
  // The dialogs need a real DOM; here they only record that they were opened.
  const dialogs = new vm.SyntheticModule(['openCustomSettings', 'openGroupSettings'], function () {
    this.setExport('openCustomSettings', (options) => settings.push({ kind: 'custom', ...options }));
    this.setExport('openGroupSettings', (options) => settings.push({ kind: 'manage', ...options }));
  }, { context });
  const rounds = new vm.SourceTextModule(roundSource, { context });
  const module = new vm.SourceTextModule(source, { context });
  await module.link((specifier) => ({ './session.js': auth, './studio-settings.js': dialogs, './frame-round.js': rounds, ...modules })[specifier]);
  await module.evaluate();
  await flush();
  const send = (data, { from = studioWindow, fromOrigin = studioOrigin } = {}) => window.dispatchEvent(Object.assign(new Event('message'), { data, source: from, origin: fromOrigin }));
  const host = (revision = 1, shellMode = 'standalone') => send({ type: 'sources:studio-host-config', version: 1, requestId: 'host-request-' + String(revision).padStart(8, '0'), revision, shellMode, standaloneUrl: origin + '/custom/images?studio_view=standalone', theme: 'dark', lang: 'zh' }, { from: parent, fromOrigin: origin });
  const last = (type) => studioMessages.filter((item) => item.type === type).at(-1);
  const ackConnection = async () => {
    const data = last('sub2api:image-studio-config');
    assert.ok(data);
    send({ type: 'sub2api:image-studio-config-applied', payload: { status: 'applied', profileId: `sub2api-image-studio-${data.payload.selectedConnectionId}`, ...(data.requestId ? { requestId: data.requestId, revision: data.revision } : {}) } });
    await flush();
  };
  const ackShell = async () => {
    const data = last('sub2api:image-studio-shell-config');
    assert.ok(data);
    send({ type: 'sub2api:image-studio-shell-config-applied', version: 1, requestId: data.requestId, revision: data.revision });
    await flush();
    return data;
  };
  const integrate = async () => {
    host();
    if (last('sub2api:image-studio-config')) await ackConnection();
    send({ type: 'sub2api:image-studio-shell-ready', version: 1 });
    return ackShell();
  };
  return { window, parent, frame, select, reconnect, message, document, calls, loadingPanel, statusTitle, connectionBar, recoveryActions, retry, login, connectionMenu, studioMessages, parentMessages, send, host, last, ackConnection, ackShell, integrate, timers,
    customButton, manageButton, ownKeyButton, manageRecoveryButton, settings, state, values, guide,
    get frameSets() { return frameSets; }, get locked() { return locked; } };
}
