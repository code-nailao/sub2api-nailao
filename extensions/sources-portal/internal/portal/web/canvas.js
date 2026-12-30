import { authorizedJSON, clearSession, currentToken } from "./session.js";
import { openCustomSettings, openGroupSettings } from "./studio-settings.js";
import { creationGuide, choices, rememberChoice, boundConnection, parseConnection, guideError } from "./creation-guide.js";
import { frameRounds } from "./frame-round.js";
import { launchCanvasTab, takeCanvasLaunch } from "./canvas-launch.js";

const params = new URLSearchParams(location.search);
const initialTheme = document.documentElement.dataset.theme || (params.get("theme") === "dark" ? "dark" : "light");
const frame = document.querySelector("#studio");
const select = document.querySelector("#groups");
const message = document.querySelector("#message");
const controls = document.querySelector("#canvas-controls");
const statusPanel = document.querySelector("#canvas-status");
const statusTitle = document.querySelector("#canvas-status-title");
const recovery = document.querySelector("#canvas-recovery");
const launchActions = document.querySelector("#canvas-launch-actions");
const retry = document.querySelector("#canvas-retry");
const login = document.querySelector("#canvas-login");
const open = document.querySelector("#canvas-open");
const home = document.querySelector("#canvas-home");
const customButton = document.querySelector("#canvas-custom");
const manageButton = document.querySelector("#canvas-manage");
const ownKeyButton = document.querySelector("#canvas-own-key");
const rounds = frameRounds();
let studioURL, configuration, confirmedConfiguration, hostConfig, groupsRead;
let ack = false, readySeen = false, locked = false, connecting = false, bootstrapping = false, resaveHint = false, resaveClearRequestId = null;
let sendTimer, checkTimer, startupTimer;
// A new child must never inherit an unacknowledged switch, even as a historical grant.
let granted = new Map(), pendingGrants = granted;
const restores = new Map();
// The user's own-key connection is addressed like a group, by a reserved ID.
let custom = { groupId: 0, enabled: false, configured: false };
const validRequestID = (value) => typeof value === "string" && /^[\w-]{16,80}$/.test(value);
const CUSTOM_CONNECTION_NEEDS_UPDATE = "custom_connection_needs_update";

let catalog, pickerRead, launch;
const kinds = ["image", "video", "audio", "text"];
const preferenceKey = user => "sources:creation:" + user + ":canvas-enabled";
const kindOf = body => body.media_type || "image";
function optionsByType(data) {
  return Object.fromEntries(kinds.map(kind => [kind, choices(data, kind === "image" ? "canvas" : "canvas-" + kind)]));
}
// Recheck all purposes before the first authorization, including when a
// selection was transferred to a new tab with a more recent catalog.
function choicesAvailable(items, catalogs, restoring = false) {
  const slots = new Set();
  return items.length > 0 && items.every(item => {
    const kind = item?.media_type ?? "image";
    if (!item || !kinds.includes(kind) || item.restore_only || !Number.isSafeInteger(item.group_id) || item.group_id < 1) return false;
    const slot = kind + ":" + item.group_id;
    if (slots.has(slot)) return false;
    slots.add(slot);
    const group = catalogs[kind].groups.find(g => g.id === item.group_id);
    return group && (item.create_key === true
      ? !restoring && item.key_id === undefined && !group.keys.length && !group.create_blocked && !group.custom
      : Number.isSafeInteger(item.key_id) && item.key_id > 0 && group.keys.some(key => key.id === item.key_id));
  });
}
// A stored preference is never a creation request. Reconstruct each body
// from the live user's visible groups and exact, usable Key IDs.
function savedChoices(data, catalogByType) {
  let saved;
  try { saved = JSON.parse(localStorage.getItem(preferenceKey(data.user_id))); } catch { /* legacy or no storage */ }
  if (!Array.isArray(saved)) return Object.values(catalogByType).map(options => options.resume).filter(Boolean);
  const seen = new Set(), result = [];
  for (const item of saved) {
    const kind = item?.media_type ?? "image";
    if (!kinds.includes(kind) || !item?.key_id || item.create_key) continue;
    const group = catalogByType[kind].groups.find(group => group.id === item.group_id);
    const slot = kind + ":" + item.group_id;
    if (!group?.keys.some(key => key.id === item.key_id) || seen.has(slot)) continue;
    seen.add(slot);
    result.push({ group_id: item.group_id, key_id: item.key_id, ...(kind === "image" ? {} : { media_type: kind }) });
  }
  return result;
}
// If every confirmed generation option has gone away, the original key can
// still query a paid video. Recheck Main's group access and the exact key.
// A prior selection is never a request to create a key or start generation.
async function openVideoHistory(data) {
  if (!Array.isArray(data.hub_video_history_groups) || !data.hub_video_history_groups.length) return false;
  const groups = new Set(data.hub_video_history_groups);
  let previous = [];
  try {
    const saved = JSON.parse(localStorage.getItem(preferenceKey(data.user_id)));
    if (Array.isArray(saved)) previous = saved.filter(row => row?.media_type === "video");
    if (!previous.length) {
      const last = JSON.parse(localStorage.getItem(`sources:creation:${data.user_id}:canvas-video`));
      if (last) previous.push({ group_id: last.group, key_id: last.key });
    }
  } catch { return false; }
  const current = rounds.capture();
  const isCurrent = () => !locked && !configuration && current();
  for (const row of previous) {
    const { group_id, key_id } = row;
    if (row.create_key || !Number.isSafeInteger(group_id) || group_id < 1 ||
        !Number.isSafeInteger(key_id) || key_id < 1 || !groups.delete(group_id)) continue;
    const id = `video-group-${group_id}-key-${key_id}`;
    let grant;
    try {
      grant = await api("/api/canvas/connection", { group_id, key_id, media_type: "video", restore_only: true }, isCurrent);
    } catch {
      if (!isCurrent()) return false;
      continue;
    }
    if (!isCurrent()) return false;
    const connection = grant?.connections?.[0], capability = grant?.capabilities?.[0];
    if (grant?.user_id !== data.user_id || grant.main_origin !== location.origin ||
        grant.authorizationKeyId !== key_id || grant.selectedConnectionId !== id || grant.selectActive !== false ||
        grant.connections?.length !== 1 || connection?.id !== id || connection.protocol !== "hub_video" ||
        connection.transport?.baseUrl !== location.origin || grant.capabilities?.length !== 1 ||
        capability?.id !== id || capability.connectionId !== id || capability.mediaType !== "video" ||
        capability.protocol !== "hub_video") continue;
    const history = { ...grant, historyOnly: true, selectActive: false, defaults: {},
      capabilities: [{ ...capability, models: [] }] };
    pendingGrants = new Map([[id, history]]);
    configuration = composeConfiguration({}, id, pendingGrants);
    armStartupTimeout();
    frame.src = studioURL.href;
    watchSession();
    return true;
  }
  return false;
}
function currentChoices(config = confirmedConfiguration) {
  return Object.values(config?.enabledConnections || {}).flat().map(id => ({
    ...parseConnection(id), key_id: granted.get(id)?.authorizationKeyId,
  })).filter(body => body.key_id);
}
function rememberEnabled(config) {
  const entries = currentChoices(config);
  // An optional catalog outage does not revoke a confirmed preference.
  if (catalog.text_groups_unavailable && !config.enabledConnections.text) {
    try {
      const old = JSON.parse(localStorage.getItem(preferenceKey(catalog.user_id)));
      if (Array.isArray(old)) for (const item of old) {
        if (item?.media_type === "text" && Number.isSafeInteger(item.group_id) && Number.isSafeInteger(item.key_id)) {
          entries.push({ media_type: "text", group_id: item.group_id, key_id: item.key_id });
        }
      }
    } catch { /* non-persistent session */ }
  }
  try { localStorage.setItem(preferenceKey(catalog.user_id), JSON.stringify(entries)); } catch { /* preferences are optional */ }
}

const guide = creationGuide("canvas", {
  choose: chooseConnection,
  launch: openStandalone,
  cancel: () => { pickerRead = null; },
  custom: openCustomConnectionSettings,
  manage: openManagement,
  lock: () => document.querySelector("#lock").onclick(),
  refresh: (id, mediaType) => openPicker("", id, mediaType),
});
function openStandalone(choices) {
  if (locked || connecting) return;
  pickerRead = null;
  if (hostConfig?.shellMode === "embedded" && !configuration && !frame.getAttribute("src")) {
    launch = launchCanvasTab(hostConfig.standaloneUrl, catalog.user_id, choices);
    if (launch) {
      clearTimeout(startupTimer);
      showState("launched", "你可以留在主站，随时切回画布继续创作。");
      notifyHost(true);
      return;
    }
  }
  // A blocked popup must not cost a second confirmation or a second POST.
  void chooseConnection(choices);
}
document.querySelector("#canvas-focus").onclick = () => {
  if (locked || !launch) return;
  if (!launch.tab.closed) { launch.tab.focus(); return; }
  launch.cancel();
  launch = null;
  void bootstrap();
};
document.querySelector("#canvas-reselect").onclick = () => {
  if (locked || !launch) return;
  launch.cancel();
  launch = null;
  void openPicker();
};
function showPicker(data, reason, preferredId, mediaType) {
  const catalogs = optionsByType(data);
  const { image: options, video: videoOptions, audio: audioOptions, text: textOptions } = catalogs;
  mediaType ??= kinds.find(kind => catalogs[kind].groups.length) ?? (data.text_groups_unavailable ? "text" : "image");
  clearTimeout(startupTimer);
  const switching = ack && !!confirmedConfiguration && !resaveHint;
  if (!switching) showState("guide");
  else showState("ready");
  guide.show(data, options, { reason, preferredId, switching, mediaType, videoOptions, audioOptions, textOptions, selectedChoices: currentChoices(),
    standaloneUrl: hostConfig?.shellMode === "embedded" ? hostConfig.standaloneUrl : null });
  notifyHost(true);
}
async function openPicker(reason = "", preferredId, mediaType) {
  if (locked || connecting) return;
  const read = pickerRead = rounds.capture();
  const isCurrent = () => !locked && read === pickerRead && read();
  try {
    const data = await api("/api/canvas/guide", undefined, isCurrent);
    if (!isCurrent()) return;
    if (data.user_id !== catalog.user_id) {
      lock("主站账号已变更，请重新进入画布。");
      return;
    }
    catalog = data;
    renderGroups(data, select.value);
    showPicker(data, reason, preferredId, mediaType);
  } catch (error) {
    if (!isCurrent()) return;
    if (guide.refreshFailed()) return;
    guide.close();
    recover(error.message);
  } finally {
    if (read === pickerRead) pickerRead = null;
  }
}
async function chooseConnection(body, restoring = false) {
  if (locked || connecting) return;
  if (await connect(body, restoring)) watchSession();
}
function showState(state, text) {
  document.body.dataset.state = state;
  document.body.setAttribute("aria-busy", String(state === "loading"));
  statusPanel.hidden = state === "ready" || state === "guide";
  controls.hidden = state !== "recovery" || locked;
  recovery.hidden = state !== "recovery";
  statusTitle.textContent = state === "loading" ? "正在打开无限画布" : locked ? "请重新进入画布" : "画布连接需要处理";
  if (state === "launched") statusTitle.textContent = "无限画布已在新标签页打开";
  launchActions.hidden = state !== "launched";
  retry.hidden = locked;
  retry.disabled = connecting || bootstrapping;
  // The re-save entry stays until a new configuration is acknowledged or the
  // user handles the connection, even if the next attempt fails differently.
  retry.textContent = resaveHint ? "打开自定义连接" : "重试连接";
  login.hidden = !locked;
  if (text) message.textContent = text;
}
function notifyHost(ready) {
  if (!hostConfig || window.parent === window) return;
  window.parent.postMessage({ type: "sources:studio-host-config-applied", version: 1,
    requestId: hostConfig.requestId, revision: hostConfig.revision,
    shellMode: hostConfig.shellMode, integrated: ready }, location.origin);
}
function recover(text) {
  clearTimeout(startupTimer);
  showState("recovery", text);
}
function armStartupTimeout() {
  clearTimeout(startupTimer);
  startupTimer = setTimeout(() => {
    if (!ack && !locked) recover("连接用时较长。可重试连接；已有画布和任务会保留。");
  }, 20000);
}
// Main's neutral tokens resolve to hex in light mode and rgb(R G B) in
// dark mode. Never forward CSS expressions, arbitrary properties or URLs.
function consoleHex(value) {
  if (/^#[\da-f]{6}$/i.test(value)) return value;
  if (/^#[\da-f]{3}$/i.test(value)) return value.replace(/[\da-f]/gi, digit => digit + digit);
  const rgb = /^rgb\(\s*(\d{1,3})(?:\s*,\s*|\s+)(\d{1,3})(?:\s*,\s*|\s+)(\d{1,3})\s*\)$/i.exec(value);
  if (!rgb || rgb.slice(1).some(channel => Number(channel) > 255)) return null;
  return "#" + rgb.slice(1).map(channel => Number(channel).toString(16).padStart(2, "0")).join("");
}
function sendPalette() {
  if (!ack || locked || !studioURL || !frame.contentWindow) return;
  const colors = {};
  for (const name of ["page", "surface", "line", "strong", "muted", "active-icon"]) {
    const hex = consoleHex(document.documentElement.style.getPropertyValue("--console-" + name).trim());
    if (!hex) return;
    colors[name] = hex;
  }
  frame.contentWindow.postMessage({ type: "sources:canvas-palette", version: 1, colors }, studioURL.origin);
}
window.addEventListener("sources:studio-palette", sendPalette);
function applyAppearance() {
  const theme = hostConfig?.theme || initialTheme;
  document.documentElement.dataset.theme = theme;
  if (ack && !locked && studioURL && frame.contentWindow) {
    frame.contentWindow.postMessage({ type: "sources:canvas-appearance", version: 1,
      theme, shellMode: document.body.dataset.shellMode, lang: hostConfig?.lang?.startsWith("en") ? "en-US" : "zh-CN" }, studioURL.origin);
    sendPalette();
  }
}
function setShell() {
  const standalone = hostConfig ? hostConfig.shellMode === "standalone" : window.parent === window;
  document.body.dataset.shellMode = standalone ? "standalone" : "embedded";
  home.hidden = !standalone;
  open.hidden = standalone || !hostConfig;
  if (hostConfig) open.href = hostConfig.standaloneUrl;
  applyAppearance();
}
function lock(text) {
  if (locked) return;
  locked = true;
  launch?.cancel();
  launch = null;
  guide.close();
  rounds.restart();
  configuration = confirmedConfiguration = null;
  granted.clear();
  pendingGrants.clear();
  restores.clear();
  ack = false;
  clearInterval(sendTimer);
  clearInterval(checkTimer);
  clearTimeout(startupTimer);
  frame.src = "about:blank";
  frame.hidden = true;
  select.disabled = true;
  customButton.hidden = manageButton.hidden = ownKeyButton.hidden = true;
  recover(text);
  notifyHost(false);
}
document.querySelector("#lock").onclick = () => {
  clearSession();
  lock("画布已锁定。请从主站重新打开；你可在 API 密钥页面撤销专用授权。");
};
window.addEventListener("sources:locked", () => lock("主站已退出或切换账号，请重新登录后打开画布。"));
document.querySelector("#canvas-connection-menu").addEventListener("keydown", (event) => {
  if (event.key !== "Escape") return;
  event.currentTarget.open = false;
  event.currentTarget.querySelector("summary")?.focus();
});
async function api(path, body, isCurrent) {
  const result = await authorizedJSON(path, { method: body ? "POST" : "GET", body, isCurrent });
  if (path === "/api/canvas/connection" && result.status === 409 && result.data?.error === CUSTOM_CONNECTION_NEEDS_UPDATE) {
    throw Error(typeof result.data.message === "string" && result.data.message
      ? result.data.message : "密钥所在的分组已经变化，请重新保存自定义连接。", { cause: CUSTOM_CONNECTION_NEEDS_UPDATE });
  }
  if (result.status === 503 && result.data?.error === "canvas_text_catalog_unavailable") {
    throw Error("暂时读不到主站的文本模型，请刷新列表后再试。", { cause: "text_catalog" });
  }
  if (!result.ok) {
    const error = guideError(result);
    if (error) throw error;
  }
  if (!result.ok) throw Error(result.status === 401
    ? "登录已失效，请重新登录主站后打开画布。"
    : result.status === 403 ? "画布授权已撤销或过期，请在主站 API 密钥页面核对。"
    : "授权暂不可用，请稍后重试；不会自动换组或创建新任务。");
  return result.data;
}
function composeConfiguration(enabled, selectedId, grants) {
  const active = grants.get(selectedId);
  // Reloading this mode must not turn later restore grants into enabled
  // connections, or populate an empty picker as an implicit default.
  if (active.historyOnly) return { ...active, activeConnections: {}, enabledConnections: {}, defaults: {},
    retainGrantedConnections: false, shellMode: document.body.dataset.shellMode, requestId: crypto.randomUUID() };
  const activeConnections = {}, defaults = {}, enabledConnections = { ...enabled };
  // An empty audio list lets Canvas offer the picker before the first speech
  // grant. Omit the field for accounts with no published speech models.
  if (!enabled.audio?.length) {
    if (choices(catalog, "canvas-audio").groups.length) enabledConnections.audio = [];
    else delete enabledConnections.audio;
  }
  for (const [kind, ids] of Object.entries(enabledConnections)) {
    if (!ids.length) continue;
    activeConnections[kind] = ids[0];
    defaults[kind] = grants.get(ids[0]).defaults[kind];
  }
  // The selected ID identifies this delivery. Only enabled IDs can be used
  // for new work. Other grants are for queries on already accepted tasks.
  return { ...active, activeConnections, enabledConnections, defaults, retainGrantedConnections: false,
    selectedGroupName: active.capabilities.find(item => item.id === selectedId)?.displayName,
    shellMode: document.body.dataset.shellMode,
    connections: [...grants.values()].flatMap(item => item.connections),
    capabilities: [...grants.values()].flatMap(item => item.capabilities), requestId: crypto.randomUUID() };
}
function setImageSelection(config) {
  const id = config.activeConnections?.image;
  if (id) select.value = String(parseConnection(id).group_id);
}
function send() {
  if (!locked && configuration && frame.contentWindow && !ack) {
    frame.contentWindow.postMessage({ type: "sub2api:media-studio-config", payload: { ...configuration, shellMode: document.body.dataset.shellMode } }, studioURL.origin);
  }
}
function startSending() {
  if (locked || ack || !configuration) return;
  const pending = configuration;
  send();
  clearInterval(sendTimer);
  let attempts = 0;
  const timer = sendTimer = setInterval(() => {
    if (sendTimer !== timer || pending !== configuration || ack || locked) return;
    if (++attempts > 30) {
      clearInterval(timer);
      sendTimer = undefined;
      recover("画布尚未确认连接。可重试确认；不会重新生成或重复提交任务。");
      return;
    }
    send();
  }, 500);
}
// The published client sends one ready per managed boot. Its first ready can
// precede load; either event may ask us to send the current configuration.
// Only a later ready starts a fresh delivery (and requires a fresh ACK).
function canvasReady() {
  if (!readySeen) {
    readySeen = true;
    if (!ack) startSending();
    return;
  }
  rounds.restart();
  if (pickerRead) guide.close();
  clearInterval(sendTimer);
  restores.clear();
  const pending = confirmedConfiguration ?? (ack ? null : configuration);
  // A switch not yet acknowledged by the old child must not become active in
  // its replacement. An authorization already in flight is not replayed.
  connecting = ack = false;
  select.disabled = false;
  if (!pending) {
    configuration = null;
    frame.hidden = true;
    notifyHost(false);
    return;
  }
  if (configuration?.requestId === resaveClearRequestId && pending !== configuration) resaveClearRequestId = null;
  if (confirmedConfiguration) pendingGrants = granted;
  const active = pendingGrants.get(pending.selectedConnectionId);
  if (!active) {
    configuration = null;
    frame.hidden = true;
    notifyHost(false);
    return;
  }
  configuration = composeConfiguration(pending.enabledConnections, pending.selectedConnectionId, pendingGrants);
  if (pending.requestId === resaveClearRequestId) resaveClearRequestId = configuration.requestId;
  setImageSelection(pending);
  frame.hidden = true;
  if (!resaveHint) showState("loading", "正在恢复画布连接，已有任务会保留…");
  notifyHost(false);
  armStartupTimeout();
  startSending();
}
frame.addEventListener("load", () => {
  if (locked || ack || !configuration) return;
  if (!readySeen && !sendTimer) startSending();
  else send();
});

window.addEventListener("message", async (event) => {
  const data = event.data;
  if (event.source === window.parent && window.parent !== window && event.origin === location.origin && data?.type === "sources:studio-host-config") {
    if (data.version !== 1 || !validRequestID(data.requestId) || !Number.isSafeInteger(data.revision) || data.revision < 1 || data.revision < (hostConfig?.revision || 0)) return;
    if (!["embedded", "standalone"].includes(data.shellMode) || !["light", "dark"].includes(data.theme)) return;
    let standalone;
    try { standalone = new URL(data.standaloneUrl); } catch { return; }
    if (standalone.origin !== location.origin || standalone.username || standalone.password || !/^\/custom\/[^/?#]+$/.test(standalone.pathname) || standalone.search !== "?studio_view=standalone" || standalone.hash) return;
    const firstHost = !hostConfig;
    hostConfig = { requestId: data.requestId, revision: data.revision, shellMode: data.shellMode,
      standaloneUrl: standalone.href, theme: data.theme, lang: typeof data.lang === "string" ? data.lang.slice(0, 20) : "zh" };
    setShell();
    if (!locked && firstHost && guide.open && !configuration && catalog) showPicker(catalog, "", undefined, guide.mediaType);
    else if (!locked && (guide.open || launch || (ack && !resaveHint))) notifyHost(true);
    return;
  }
  if (locked || event.source !== frame.contentWindow || event.origin !== studioURL?.origin || !configuration) return;
  if (data?.type === "sub2api:open-creation-guide" && data.version === 1 && ack && !connecting && !guide.open) {
    if (data.mediaType !== undefined && !kinds.includes(data.mediaType)) return;
    if (data.mediaType === "audio" && !choices(catalog, "canvas-audio").groups.length) return;
    guide.prepare();
    void openPicker("", undefined, data.mediaType || "image");
    return;
  }
  if (data?.type === "sub2api:canvas-ready") { canvasReady(); return; }
  if (data?.type === "sub2api:canvas-restore-connection") {
    if (!ack || connecting) return;
    const connectionId = data.connectionId, requestId = data.requestId;
    const parsed = parseConnection(connectionId);
    if (!parsed || typeof requestId !== "string" || !/^[a-f0-9-]{36}$/.test(requestId)) return;
    if (restores.get(connectionId) === requestId) return;
    restores.set(connectionId, requestId);
    const stillInRound = rounds.capture(), target = event.source;
    const isCurrent = () => !locked && stillInRound() && restores.get(connectionId) === requestId;
    try {
      const config = await api("/api/canvas/connection", { ...parsed, restore_only: true }, isCurrent);
      if (!isCurrent()) return;
      if (config.selectedConnectionId !== connectionId) throw Error("原任务密钥已变化。");
      if (!granted.has(connectionId)) granted.set(connectionId, config);
      target.postMessage({ type: "sub2api:media-studio-config", payload: { ...config, requestId, selectActive: false } }, studioURL.origin);
    } catch (error) {
      if (!isCurrent()) return;
      target.postMessage({ type: "sub2api:canvas-restore-error", connectionId, requestId }, studioURL.origin);
      if (error.cause === CUSTOM_CONNECTION_NEEDS_UPDATE) {
        resaveHint = true;
        resaveClearRequestId = null;
        dropCustomGrant(connectionId);
        recover(error.message);
      }
    } finally {
      if (isCurrent()) restores.delete(connectionId);
    }
    return;
  }
  const pending = configuration;
  if (connecting || ack || data?.type !== "sub2api:media-studio-config-applied" || data.payload?.status !== "applied" ||
      data.payload.requestId !== pending.requestId || data.payload.profileId !== `sub2api-media-studio-${pending.selectedConnectionId}`) return;
  const isCurrent = rounds.capture();
  try { await currentToken(); } catch { return; }
  if (locked || !isCurrent() || ack || pending !== configuration) return;
  ack = true;
  confirmedConfiguration = pending;
  granted = pendingGrants;
  if (!pending.historyOnly) rememberEnabled(pending);
  setImageSelection(pending);
  for (const id of Object.values(pending.activeConnections)) {
    const active = granted.get(id);
    if (active) rememberChoice(catalog.user_id, "canvas", active);
  }
  rounds.connectionChanged();
  clearInterval(sendTimer);
  sendTimer = undefined;
  clearTimeout(startupTimer);
  if (pending.requestId === resaveClearRequestId) { resaveHint = false; resaveClearRequestId = null; }
  // A stale custom connection keeps its hint instead of revealing the page.
  if (!resaveHint) { frame.hidden = false; showState("ready"); }
  applyAppearance();
  notifyHost(!resaveHint);
});
async function connect(choice, restoring = false) {
  if (locked || connecting || !studioURL) return false;
  const multi = Array.isArray(choice);
  const groupId = Number(select.value);
  if (!choice) {
    choice = boundConnection(catalog, groupId);
    if (!choice) {
      void openPicker("", groupId);
      return false;
    }
  }
  const requested = multi ? choice : [choice];
  if (multi) {
    if (!choicesAvailable(requested, optionsByType(catalog), restoring)) return false;
  } else {
    if (!kinds.includes(kindOf(choice)) || !Number.isSafeInteger(choice.group_id) || choice.group_id < 1) return false;
    if (choice.group_id === custom.groupId && !choice.key_id && catalog.custom?.key) {
      choice.key_id = catalog.custom.key.id;
    }
  }
  rounds.connectionChanged();
  restores.clear();
  const stillInRound = rounds.capture();
  const isCurrent = () => !locked && stillInRound();
  const previous = configuration;
  const previousAck = ack;
  connecting = true;
  select.disabled = true;
  showState("loading", "正在连接所选分组…");
  frame.hidden = true;
  clearInterval(sendTimer);
  armStartupTimeout();
  let kind = "image";
  const created = new Map();
  try {
    const next = new Map(granted);
    const enabled = multi ? {} : { ...confirmedConfiguration?.enabledConnections };
    let firstId, firstError;
    for (const item of requested) {
      kind = kindOf(item);
      const keyId = item.key_id || created.get(item.group_id);
      const body = { group_id: item.group_id, ...(kind === "image" ? {} : { media_type: kind }),
        ...(keyId ? { key_id: keyId } : item.create_key ? { create_key: true } : {}) };
      // A group can be enabled for several purposes. A newly created Key
      // is explicitly reused for its other checked types in this submission.
      let config;
      try {
        config = await api("/api/canvas/connection", body, isCurrent);
        if (!isCurrent()) return false;
        const parsed = parseConnection(config.selectedConnectionId);
        if (parsed?.group_id !== body.group_id || kindOf(parsed) !== kind ||
            (keyId && keyId !== config.authorizationKeyId) ||
            (parsed.key_id && parsed.key_id !== config.authorizationKeyId) ||
            !Number.isSafeInteger(config.authorizationKeyId) || config.authorizationKeyId < 1) {
          throw Error("连接信息已变化，请重新选择分组。");
        }
      } catch (error) {
        if (!isCurrent()) return false;
        if (error.cause === "text_catalog") catalog.text_groups_unavailable = true;
        if (!restoring || requested.length === 1) throw error;
        firstError ??= error;
        continue;
      }
      if (body.create_key) created.set(body.group_id, config.authorizationKeyId);
      const id = config.selectedConnectionId;
      next.set(id, config);
      if (multi) (enabled[kind] ??= []).push(id);
      else enabled[kind] = [id, ...(enabled[kind] || []).filter(old => parseConnection(old).group_id !== item.group_id)];
      firstId ??= id;
    }
    if (!firstId) throw firstError;
    configuration = composeConfiguration(enabled, firstId, next);
    pendingGrants = next;
    setImageSelection(configuration);
    // Only this new configuration's acknowledgement clears a re-save hint.
    resaveClearRequestId = configuration.requestId;
    ack = false;
    if (!frame.getAttribute("src")) frame.src = studioURL.href;
    else startSending();
    return true;
  } catch (error) {
    if (!isCurrent()) return false;
    configuration = previous;
    ack = previousAck;
    if (previous) setImageSelection(previous);
    frame.hidden = !previousAck;
    if (error.cause === CUSTOM_CONNECTION_NEEDS_UPDATE) { resaveHint = true; resaveClearRequestId = null; }
    const message = created.size ? "已创建 " + created.size + " 把密钥，部分分组未连接。请检查密钥后重新选择。" : error.message;
    recover(message);
    if (created.size || error.cause === "choose_key" || error.cause === "text_catalog") {
      connecting = false;
      void openPicker(message, undefined, kind);
    }
    return false;
  } finally {
    if (isCurrent()) {
      connecting = false;
      select.disabled = false;
      retry.disabled = bootstrapping;
    }
  }
}
retry.onclick = () => {
  if (locked || connecting || bootstrapping) return;
  if (resaveHint) { openCustomConnectionSettings(); return; }
  if (!studioURL) { void bootstrap(); return; }
  if (configuration && !ack) {
    // Resend the existing configuration, not a second authorization request.
    showState("loading", "正在确认画布连接…");
    armStartupTimeout();
    startSending();
    return;
  }
  if (configuration && ack && !frame.hidden) { showState("ready"); notifyHost(true); return; }
  void openPicker();
};
function watchSession() {
  clearInterval(checkTimer);
  checkTimer = setInterval(() => {
    if (locked || connecting || guide.open || document.visibilityState !== "visible") return;
    const read = groupsRead = rounds.capture();
    const isCurrent = () => !locked && groupsRead === read && read();
    void api("/api/canvas/groups?session_check=1", undefined, isCurrent).catch((error) => {
      if (isCurrent() && !resaveHint) recover(error.message);
    });
  }, 30000);
}
const noGroups = () => custom.enabled
  ? "当前账号没有已登记的生图分组。可以点“使用我的密钥”，用自己的 API 密钥连接。"
  : "暂无可用的创作分组。请联系管理员开通后重试。";
// Fills the group menu and returns how many entries it has. keep is the value
// to stay on when it is still offered.
function renderGroups(data, keep) {
  const groupId = Number.isSafeInteger(data.custom?.group_id) && data.custom.group_id > 0 ? data.custom.group_id : 0;
  const enabled = data.custom?.enabled === true && groupId > 0;
  custom = { groupId, enabled, configured: enabled && data.custom?.configured === true };
  const entries = data.groups.map(({ id, name }) => ({ id, name }));
  if (custom.configured) entries.push({ id: custom.groupId, name: "自定义连接（我的密钥）" });
  select.replaceChildren();
  for (const group of entries) {
    const option = document.createElement("option");
    option.value = group.id;
    option.textContent = group.name;
    select.append(option);
  }
  if (keep && entries.some((group) => String(group.id) === keep)) select.value = keep;
  customButton.hidden = ownKeyButton.hidden = !custom.enabled;
  manageButton.hidden = data.can_manage !== true;
  return entries.length;
}
// After a settings change: read the groups again and reconnect only when the
// selected entry changed (or selectId asks for one).
async function reloadGroups(selectId) {
  if (locked || connecting || bootstrapping || !studioURL) return;
  const read = groupsRead = rounds.capture();
  const isCurrent = () => !locked && groupsRead === read && read();
  try {
    const data = await api("/api/canvas/guide", undefined, isCurrent);
    if (!isCurrent()) return;
    catalog = data;
    const previous = select.value;
    const count = renderGroups(data, selectId || previous);
    select.disabled = !count;
    if (!count && !data.video_groups?.length && !data.audio_groups?.length && !data.text_groups?.length && !data.can_manage) {
      recover(noGroups());
      return;
    }
    select.onchange = () => connect();
    if (selectId && select.value === selectId) {
      if (await connect()) watchSession();
    } else if ((select.value !== previous && configuration?.activeConnections.image) || !configuration || guide.open) {
      showPicker(data, "", undefined, guide.mediaType);
    }
  } catch (error) {
    if (isCurrent()) recover(error.message);
  }
}
const connectionMenu = document.querySelector("#canvas-connection-menu");
function dropCustomGrant(id) {
  const groupId = parseConnection(id)?.group_id;
  const matches = value => parseConnection(value)?.group_id === groupId;
  for (const map of [granted, pendingGrants]) {
    for (const value of map.keys()) if (matches(value)) map.delete(value);
  }
  const enabled = { ...confirmedConfiguration?.enabledConnections };
  if (!enabled.image?.some(matches) && !configuration?.enabledConnections.image?.some(matches)) return false;
  enabled.image = (enabled.image || []).filter(value => !matches(value));
  if (!enabled.image.length) delete enabled.image;
  clearInterval(sendTimer);
  ack = false;
  const remaining = Object.values(enabled).find(ids => ids.length)?.[0];
  pendingGrants = granted;
  confirmedConfiguration = configuration = remaining ? composeConfiguration(enabled, remaining, granted) : null;
  return true;
}
function openCustomConnectionSettings() {
  if (locked) return;
  connectionMenu.open = false;
  const isCurrent = rounds.capture();
  openCustomSettings({ isCurrent, onSaved: (configured) => {
    if (!isCurrent()) return;
    guide.close();
    rounds.connectionChanged();
    // Saving or removing is the explicit handling that clears the hint.
    resaveHint = false;
    resaveClearRequestId = null;
    const removedId = `group-${custom.groupId}`;
    const dropped = dropCustomGrant(removedId);
    if (dropped && configuration && !configured) {
      frame.hidden = true;
      showState("loading", "正在更新画布连接…");
      armStartupTimeout();
      startSending();
    } else if (configured) {
      // The refresh below connects to the newly saved connection.
      showState("loading", "正在连接所选分组…");
    } else if (configuration && ack && configuration.selectedConnectionId !== removedId) {
      // The acknowledged page still uses another connection; render it now
      // instead of leaving the re-save button until the list refresh.
      frame.hidden = false;
      showState("ready");
      notifyHost(true);
    } else {
      // The page was using the removed connection: drop it and reconnect.
      frame.hidden = true;
      recover("自定义连接已移除，正在刷新分组…");
    }
    void reloadGroups(configured ? String(custom.groupId) : "");
  } });
}
customButton.onclick = ownKeyButton.onclick = openCustomConnectionSettings;
manageButton.onclick = () => openManagement();
function openManagement(mode, mediaType = "image") {
  if (locked) return;
  connectionMenu.open = false;
  const isCurrent = rounds.capture();
  openGroupSettings({ isCurrent, mode, mediaType, surface: "canvas", onSaved: () => { if (isCurrent()) void reloadGroups(""); } });
}
async function bootstrap() {
  if (locked || bootstrapping) return;
  bootstrapping = true;
  showState("loading", "正在连接画布，请稍候…");
  armStartupTimeout();
  try {
    const data = await api("/api/canvas/guide");
    if (locked) return;
    if (data.main_origin !== location.origin) throw Error("请从主站打开无限画布。");
    catalog = data;
    studioURL = new URL(data.canvas_url);
    studioURL.searchParams.set("sources_account", String(data.user_id));
    studioURL.searchParams.set("ui_mode", "embedded");
    studioURL.searchParams.set("src_host", location.origin);
    studioURL.searchParams.set("theme", hostConfig?.theme || initialTheme);
    document.querySelector("#keys").href = data.main_origin + "/keys";
    const imageCount = renderGroups(data);
    select.onchange = () => connect();
    const catalogByType = optionsByType(data);
    const incoming = await takeCanvasLaunch(data.user_id);
    if (locked) return;
    if (incoming !== null) {
      if (choicesAvailable(incoming, catalogByType)) await chooseConnection(incoming);
      else showPicker(data, "未能沿用刚才的选择，请重新确认分组和密钥。");
      return;
    }
    const saved = savedChoices(data, catalogByType);
    if (saved.length) {
      await chooseConnection(saved, true);
      return;
    }
    if (await openVideoHistory(data) || locked) return;
    if (!imageCount && !data.video_groups?.length && !data.audio_groups?.length && !data.text_groups?.length &&
        !data.text_groups_unavailable && !custom.enabled && !data.can_manage) {
      select.disabled = true;
      recover(noGroups());
      return;
    }
    showPicker(data);
  } catch (error) {
    if (!locked) recover(error.message);
  } finally {
    bootstrapping = false;
    retry.disabled = connecting;
  }
}
setShell();
if (window.parent !== window) window.parent.postMessage({ type: "sources:studio-host-ready", version: 1 }, location.origin);
await bootstrap();
