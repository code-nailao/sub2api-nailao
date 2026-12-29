import { authorizedJSON, clearSession, currentToken } from "./session.js";
import { openCustomSettings, openGroupSettings } from "./studio-settings.js";
import { creationGuide, choices, recommendedGroups, rememberChoice, boundConnection, parseConnection, guideError } from "./creation-guide.js";
import { frameRounds } from "./frame-round.js";

const params = new URLSearchParams(location.search);
const initialTheme = document.documentElement.dataset.theme || (params.get("theme") === "dark" ? "dark" : "light");
const frame = document.querySelector("#studio");
const select = document.querySelector("#groups");
const message = document.querySelector("#message");
const controls = document.querySelector("#canvas-controls");
const statusPanel = document.querySelector("#canvas-status");
const statusTitle = document.querySelector("#canvas-status-title");
const recovery = document.querySelector("#canvas-recovery");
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

let catalog, pickerRead;
const guide = creationGuide("canvas", {
  choose: chooseConnection,
  custom: openCustomConnectionSettings,
  manage: openManagement,
  lock: () => document.querySelector("#lock").onclick(),
  refresh: (id, mediaType) => openPicker("", id, mediaType),
});
function showPicker(data, picks, reason, preferredId, mediaType) {
  const options = choices(data, "canvas", picks);
  const videoOptions = choices(data, "canvas-video", picks);
  mediaType ??= !options.groups.length && videoOptions.groups.length ? "video" : "image";
  clearTimeout(startupTimer);
  const switching = ack && !!confirmedConfiguration && !resaveHint;
  if (!switching) showState("guide");
  else showState("ready");
  guide.show(data, options, { reason, preferredId, switching, mediaType, videoOptions,
    standaloneUrl: hostConfig?.shellMode === "embedded" ? hostConfig.standaloneUrl : null });
  notifyHost(true);
}
async function openPicker(reason = "", preferredId, mediaType) {
  if (locked || connecting) return;
  const read = pickerRead = rounds.capture();
  const isCurrent = () => !locked && read === pickerRead && read();
  try {
    const [data, picks] = await Promise.all([api("/api/canvas/guide", undefined, isCurrent), recommendedGroups()]);
    if (!isCurrent() || data.user_id !== catalog.user_id) return;
    catalog = data;
    renderGroups(data, select.value);
    showPicker(data, picks, reason, preferredId, mediaType);
  } catch (error) {
    if (!isCurrent()) return;
    guide.close();
    recover(error.message);
  }
}
async function chooseConnection(body, other) {
  if (locked || connecting) return;
  if (body.media_type !== "video") select.value = String(body.group_id);
  if (await connect(body, other)) watchSession();
}
function showState(state, text) {
  document.body.dataset.state = state;
  document.body.setAttribute("aria-busy", String(state === "loading"));
  statusPanel.hidden = state === "ready" || state === "guide";
  controls.hidden = state !== "recovery" || locked;
  recovery.hidden = state !== "recovery";
  statusTitle.textContent = state === "loading" ? "正在打开无限画布" : locked ? "请重新进入画布" : "画布连接需要处理";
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
function applyAppearance() {
  const theme = hostConfig?.theme || initialTheme;
  document.documentElement.dataset.theme = theme;
  if (ack && !locked && studioURL && frame.contentWindow) {
    frame.contentWindow.postMessage({ type: "sources:canvas-appearance", version: 1,
      theme, shellMode: document.body.dataset.shellMode, lang: hostConfig?.lang?.startsWith("en") ? "en-US" : "zh-CN" }, studioURL.origin);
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
function composeConfiguration(active, previous = confirmedConfiguration?.activeConnections, grants = granted) {
  const activeConnections = { ...previous };
  const media = parseConnection(active.selectedConnectionId).media_type || "image";
  activeConnections[media] = active.selectedConnectionId;
  const defaults = {};
  for (const [kind, id] of Object.entries(activeConnections)) {
    const config = grants.get(id);
    if (!config) delete activeConnections[kind];
    else if (config.defaults?.[kind]) defaults[kind] = config.defaults[kind];
  }
  // This is the complete grant set. Do not retain credentials removed since
  // the previous delivery, e.g. a deleted custom image connection.
  return { ...active, activeConnections, defaults, retainGrantedConnections: false,
    selectedGroupName: active.capabilities.find(item => item.id === active.selectedConnectionId)?.displayName,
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
  configuration = composeConfiguration(active, pending.activeConnections, pendingGrants);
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
    hostConfig = { requestId: data.requestId, revision: data.revision, shellMode: data.shellMode,
      standaloneUrl: standalone.href, theme: data.theme, lang: typeof data.lang === "string" ? data.lang.slice(0, 20) : "zh" };
    setShell();
    if (!locked && (guide.open || (ack && !resaveHint))) notifyHost(true);
    return;
  }
  if (locked || event.source !== frame.contentWindow || event.origin !== studioURL?.origin || !configuration) return;
  if (data?.type === "sub2api:open-creation-guide" && data.version === 1 && ack && !connecting && !guide.open) {
    if (data.mediaType !== undefined && !["image", "video"].includes(data.mediaType)) return;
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
async function connect(choice, other) {
  if (locked || connecting || !studioURL) return false;
  const groupId = choice?.group_id ?? Number(select.value);
  if (!Number.isSafeInteger(groupId) || groupId < 1) return false;
  const video = choice?.media_type === "video";
  if (video && !catalog.video_groups?.some(group => group.id === groupId)) return false;
  const body = choice || boundConnection(catalog, groupId);
  if (!body) {
    void openPicker("", groupId);
    return false;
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
  try {
    const config = await api("/api/canvas/connection", body, isCurrent);
    if (!isCurrent()) return false;
    const selected = parseConnection(config.selectedConnectionId);
    if (selected?.group_id !== groupId || (selected.media_type === "video") !== video ||
        (video && selected.key_id !== config.authorizationKeyId)) throw Error("连接信息已变化，请重新选择分组。");
    const next = new Map(granted);
    let activeConnections = confirmedConfiguration?.activeConnections;
    // On a fresh page only restore a previously confirmed, still listed
    // credential. Never allocate an additional key or retry a failed write.
    if (!previous && other?.key_id && !other.create_key) {
      try {
        const secondary = await api("/api/canvas/connection", other, isCurrent);
        if (!isCurrent()) return false;
        const restored = parseConnection(secondary.selectedConnectionId);
        if (restored?.group_id === other.group_id && restored.media_type === other.media_type &&
            secondary.authorizationKeyId === other.key_id) {
          next.set(secondary.selectedConnectionId, secondary);
          activeConnections = { [other.media_type || "image"]: secondary.selectedConnectionId };
        }
      } catch {
        if (!isCurrent()) return false;
        // Leave the other picker disconnected. Its saved ID is untouched.
      }
    }
    next.set(config.selectedConnectionId, config);
    configuration = composeConfiguration(config, activeConnections, next);
    pendingGrants = next;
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
    recover(error.message);
    if (error.cause === "choose_key") {
      connecting = false;
      void openPicker(error.message, undefined, video ? "video" : "image");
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
    void api("/api/canvas/groups", undefined, isCurrent).catch((error) => {
      if (isCurrent() && !resaveHint) recover(error.message);
    });
  }, 30000);
}
const noGroups = () => custom.enabled
  ? "当前账号没有已登记的生图分组。可以点“使用我的密钥”，用自己的 API 密钥连接。"
  : "暂无可用的图片或视频分组。请联系管理员开通后重试。";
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
    if (!count && !data.video_groups?.length && !data.can_manage) {
      recover(noGroups());
      return;
    }
    select.onchange = () => connect();
    if (selectId && select.value === selectId) {
      if (await connect()) watchSession();
    } else if ((select.value !== previous && configuration?.activeConnections.image) || !configuration || guide.open) {
      const picks = await recommendedGroups();
      if (isCurrent()) showPicker(data, picks, "", undefined, guide.mediaType);
    }
  } catch (error) {
    if (isCurrent()) recover(error.message);
  }
}
const connectionMenu = document.querySelector("#canvas-connection-menu");
function dropCustomGrant(id) {
  granted.delete(id);
  pendingGrants.delete(id);
  if (confirmedConfiguration?.activeConnections.image !== id && configuration?.activeConnections.image !== id) return false;
  clearInterval(sendTimer);
  ack = false;
  const video = granted.get(confirmedConfiguration?.activeConnections.video);
  pendingGrants = granted;
  confirmedConfiguration = configuration = video ? composeConfiguration(video, {}) : null;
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
function openManagement(mode) {
  if (locked) return;
  connectionMenu.open = false;
  const isCurrent = rounds.capture();
  openGroupSettings({ isCurrent, mode, onSaved: () => { if (isCurrent()) void reloadGroups(""); } });
}
async function bootstrap() {
  if (locked || bootstrapping) return;
  bootstrapping = true;
  showState("loading", "正在连接画布，请稍候…");
  armStartupTimeout();
  try {
    const [data, picks] = await Promise.all([api("/api/canvas/guide"), recommendedGroups()]);
    if (locked) return;
    if (data.main_origin !== location.origin) throw Error("请从主站打开无限画布。");
    catalog = data;
    studioURL = new URL(data.canvas_url);
    studioURL.searchParams.set("sources_account", String(data.user_id));
    studioURL.searchParams.set("ui_mode", "embedded");
    studioURL.searchParams.set("src_host", location.origin);
    studioURL.searchParams.set("theme", hostConfig?.theme || initialTheme);
    document.querySelector("#keys").href = data.main_origin + "/keys";
    if (!renderGroups(data) && !data.video_groups?.length && !custom.enabled && !data.can_manage) {
      select.disabled = true;
      recover(noGroups());
      return;
    }
    select.onchange = () => connect();
    const options = choices(data, "canvas", picks);
    const video = choices(data, "canvas-video", picks);
    if (options.resume) await chooseConnection(options.resume, video.resume);
    else if (video.resume) await chooseConnection(video.resume);
    else showPicker(data, picks);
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
