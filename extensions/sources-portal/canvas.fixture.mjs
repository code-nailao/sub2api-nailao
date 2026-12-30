import assert from 'node:assert/strict';
import { readFile } from 'node:fs/promises';
import vm from 'node:vm';
import { webcrypto } from 'node:crypto';
import { boundKey, CUSTOM_ID, initialGroups, storageFixture, guideData, fixtureConnectionId, guideFixture } from './creation-guide.fixture.mjs';

const roundSource = await readFile(new URL("./internal/portal/web/frame-round.js", import.meta.url), "utf8");
const launchSource = await readFile(new URL("./internal/portal/web/canvas-launch.js", import.meta.url), "utf8");
const source = await readFile(new URL('./internal/portal/web/canvas.js', import.meta.url), 'utf8');
const flush = () => new Promise((resolve) => setImmediate(resolve));
export { CUSTOM_ID };

// custom: 'off' | 'available' | 'configured'; admin shows the group settings button.
export async function createCanvasFixture({
  groups = initialGroups, videoGroups = [], audioGroups = [], textGroups = [], hubVideoHistoryGroups = [],
  saved = { group: 26, key: boundKey(26) }, savedVideo, savedAudio, savedText, savedEnabled, otherSaved,
  connection, session, groupsResponse, standalone = false, custom = 'off', admin = false, browser,
} = {}) {
  const origin = 'https://main.example', canvasOrigin = 'https://canvas.example';
  const parentMessages = [], canvasMessages = [], calls = [], frames = [];
  const settings = [], state = { custom, admin, groups, videoGroups, audioGroups, textGroups, hubVideoHistoryGroups };
  const window = new EventTarget();
  const parent = standalone ? window : { postMessage: (data, target) => { assert.equal(target, origin); parentMessages.push(data); } };
  window.parent = parent;
  if (browser) {
    window.open = browser.open;
    parent.location = new URL(browser.url);
  }
  function makeFrame() {
    const target = { postMessage: (data, targetOrigin) => { assert.equal(targetOrigin, canvasOrigin); canvasMessages.push(data); } };
    const f = Object.assign(new EventTarget(), { contentWindow: target, hidden: true, frameSets: 0, source: '', title: '', referrerPolicy: '',
      getAttribute(name) { return name === 'src' ? this.source || null : null; },
      replaceWith(next) { elements['#studio'] = next; } });
    Object.defineProperty(f, 'src', { get() { return f.source; }, set(value) { f.source = value; f.frameSets++; } });
    frames.push(f); return f;
  }
  const frame = makeFrame();
  const select = { value: '', disabled: false, children: [], replaceChildren() { this.children = []; this.value = ''; }, append(option) { this.children.push(option); if (!this.value) this.value = String(option.value); } };
  const elements = { '#studio': frame, '#groups': select };
  for (const name of ['message','canvas-controls','canvas-status','canvas-status-title','canvas-recovery','canvas-retry','canvas-login','canvas-open','canvas-home','canvas-focus','canvas-launch-actions','canvas-reselect','keys','lock','canvas-custom','canvas-manage','canvas-own-key']) elements['#'+name] = { hidden: true, disabled: false, textContent: '' };
  const menu = Object.assign(new EventTarget(), { open: false, focused: false, querySelector() { return { focus: () => { menu.focused = true; } }; } });
  elements['#canvas-connection-menu'] = menu;
  const document = { body: { dataset: { surface: 'canvas', state: 'loading', shellMode: 'embedded' }, setAttribute(key, value) { this[key] = value; } }, documentElement: { dataset: {}, style: {} }, visibilityState: 'visible', querySelector: (selector) => elements[selector], createElement: (tag) => { if (tag === 'option') return {}; assert.equal(tag, 'iframe'); return makeFrame(); } };
  document.documentElement.style.getPropertyValue = () => '';
  const { localStorage, values } = storageFixture('canvas', { saved, otherSaved });
  for (const [kind, value] of Object.entries({ video: savedVideo, audio: savedAudio, text: savedText, enabled: savedEnabled })) {
    if (value !== undefined) values.set(`sources:creation:9:canvas-${kind}`, JSON.stringify(value));
  }
  const timers = new Map(); let timerID = 0, locked = false;
  const context = vm.createContext({ window, document, URL, URLSearchParams, crypto: webcrypto, location: new URL(origin + '/canvas?ui_mode=embedded'),
    localStorage, sessionStorage: browser?.sessionStorage, BroadcastChannel: browser?.BroadcastChannel,
    setInterval: (callback, delay) => { timers.set(++timerID, { callback, delay }); return timerID; }, clearInterval: (id) => timers.delete(id),
    setTimeout: (callback, delay) => { timers.set(++timerID, { callback, delay }); return timerID; }, clearTimeout: (id) => timers.delete(id),
  });
  const { guide, modules } = guideFixture(context);
  const config = (id, keyId, restore, mediaType = 'image') => {
    const groups = { image: state.groups, video: state.videoGroups, audio: state.audioGroups, text: state.textGroups }[mediaType];
    const group = groups.find(group => group.id === id);
    const key = keyId || boundKey(id);
    const connectionId = mediaType === 'image'
      ? group?.model_hub ? `group-${id}-key-${key}` : fixtureConnectionId(id, keyId, restore || id === CUSTOM_ID)
      : `${mediaType}-group-${id}-key-${key}`;
    const displayName = id === CUSTOM_ID ? 'Custom image group' : group?.name;
    const model = 'fixture-' + mediaType;
    if (restore && mediaType === 'video' && state.hubVideoHistoryGroups.includes(id)) {
      const protocol = 'hub_video';
      const models = group?.model_hub ? [{ id: model, label: model, isDefault: true, parameters: [] }] : [];
      return { version: 2, surface: 'media', user_id: 9, main_origin: origin,
        selectedConnectionId: connectionId, authorizationKeyId: key, selectActive: false, retainGrantedConnections: true,
        connections: [{ id: connectionId, protocol, transport: { baseUrl: origin, credentialRef: 'fixture-key' } }],
        defaults: models.length ? { video: connectionId + ':' + model } : {},
        capabilities: [{ id: connectionId, connectionId, protocol, mediaType, displayName: displayName || 'History',
          inputModes: ['text'], models, task: { engine: 'sub2api', modes: ['async'], createPath: '/v1/videos',
            statusPathTemplate: '/v1/videos/{id}', resultKind: 'video' } }],
      };
    }
    return { version: 2, surface: 'media', user_id: 9, main_origin: origin,
      selectedConnectionId: connectionId, authorizationKeyId: key, selectActive: !restore, retainGrantedConnections: true,
      connections: [{ id: connectionId, apiKey: 'fixture-key' }],
      defaults: { [mediaType]: connectionId + ':' + model },
      capabilities: [{ id: connectionId, connectionId, groupId: id, mediaType, displayName, models: [{ id: model }] }],
    };
  };
  const groupsData = () => ({ user_id: 9, canvas_url: canvasOrigin + '/infinite/canvas', main_origin: origin, groups: state.groups, video_groups: state.videoGroups, audio_groups: state.audioGroups, text_groups: state.textGroups,
    hub_video_history_groups: state.hubVideoHistoryGroups,
    custom: { group_id: CUSTOM_ID, enabled: state.custom !== 'off', configured: state.custom === 'configured' }, can_manage: state.admin });
  const auth = new vm.SyntheticModule(['authorizedJSON', 'clearSession', 'currentToken'], function () {
    this.setExport('authorizedJSON', async (path, options) => {
      calls.push({ path, options });
      if (path === '/api/canvas/groups?session_check=1' || path === '/api/canvas/guide') {
        const result = groupsResponse ? await groupsResponse(path) : { ok: true, status: 200, data: groupsData() };
        if (path === '/api/canvas/guide' && result.ok) return { ...result, data: guideData(result.data) };
        return result;
      }
      assert.equal(path, '/api/canvas/connection');
      assert.equal(options.method, 'POST');
      return connection ? connection(options, config) : { ok: true, status: 200, data: config(options.body.group_id, options.body.key_id, options.body.restore_only, options.body.media_type) };
    });
    this.setExport('clearSession', () => { locked = true; window.dispatchEvent(new Event('sources:locked')); });
    this.setExport('currentToken', async () => { if (locked) throw Error('locked'); await session?.(); return 'must-not-send-main-token'; });
  }, { context });
  // The dialogs need a real DOM; here they only record that they were opened.
  const dialogs = new vm.SyntheticModule(['openCustomSettings', 'openGroupSettings'], function () {
    this.setExport('openCustomSettings', (options) => settings.push({ kind: 'custom', ...options }));
    this.setExport('openGroupSettings', (options) => settings.push({ kind: 'manage', ...options }));
  }, { context });
  const rounds = new vm.SourceTextModule(roundSource, { context });
  const launch = new vm.SourceTextModule(launchSource, { context });
  const module = new vm.SourceTextModule(source, { context }); await module.link((specifier) => ({ './session.js': auth, './studio-settings.js': dialogs, './frame-round.js': rounds, './canvas-launch.js': launch, ...modules })[specifier]); await module.evaluate(); await flush();
  const send = (data, { from = elements['#studio'].contentWindow, fromOrigin = canvasOrigin } = {}) => window.dispatchEvent(Object.assign(new Event('message'), { data, source: from, origin: fromOrigin }));
  const host = (revision = 1, shellMode = 'embedded', changes = {}) => send({ type: 'sources:studio-host-config', version: 1, requestId: 'host-request-' + String(revision).padStart(8, '0'), revision, shellMode, standaloneUrl: origin + '/custom/canvas?studio_view=standalone', theme: 'dark', lang: 'zh-CN', ...changes }, { from: parent, fromOrigin: origin });
  const last = (type) => canvasMessages.filter((m) => m.type === type).at(-1);
  const loaded = () => elements['#studio'].dispatchEvent(new Event('load'));
  const ack = async (extra = {}, sender) => {
    const data = last('sub2api:media-studio-config'); assert.ok(data);
    send({ type: 'sub2api:media-studio-config-applied', payload: { status: 'applied', profileId: `sub2api-media-studio-${data.payload.selectedConnectionId}`, requestId: data.payload.requestId, ...extra } }, sender); await flush();
  };
  return { window, parent, document, elements, frame, select, frames, calls, timers, parentMessages, canvasMessages, host, last, loaded, ack, send, settings, state, values, guide,
    get locked() { return locked; } };
}
