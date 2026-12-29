import { authorizedJSON, clearSession, currentToken } from "./session.js";
import { openCustomSettings, openGroupSettings } from "./studio-settings.js";
import { creationGuide, choices, rememberChoice, boundConnection, guideError } from "./creation-guide.js";
import { frameRounds } from "./frame-round.js";

const frame = document.querySelector("#studio");
const select = document.querySelector("#groups");
const reconnect = document.querySelector("#reconnect");
const message = document.querySelector("#message");
const loadingPanel = document.querySelector("#loading-panel");
const statusTitle = document.querySelector("#status-title");
const connectionBar = document.querySelector("#connection-bar");
const recoveryActions = document.querySelector("#recovery-actions");
const retry = document.querySelector("#retry");
const login = document.querySelector("#login");
const customButton = document.querySelector("#custom-connection");
const manageButton = document.querySelector("#manage-groups");
const ownKeyButton = document.querySelector("#use-own-key");
const manageRecoveryButton = document.querySelector("#manage-groups-recovery");
const params = new URLSearchParams(location.search);
const initialTheme = document.documentElement.dataset.theme || (params.get("theme") === "dark" ? "dark" : "light");
const validRequestID = (value) => typeof value === "string" && /^[\w-]{16,80}$/.test(value);
const CUSTOM_CONNECTION_NEEDS_UPDATE = "custom_connection_needs_update";
let studioURL, mainOrigin, storageKey, hostConfig;
let groups = [], viewer = { displayName: "", balance: null };
// custom is the user's own-key connection, addressed like a group by a reserved
// ID. setupId and manageId are menu entries: choosing one opens a dialog.
let custom = { groupId: 0, setupId: 0, enabled: false, configured: false }, manageId = 0;
let selectedGroupId = null, authorizationName = "";
const rounds = frameRounds();
let shellRevision = 0, appliedShellRevision = 0, metadataRead;
let shellReady = false, integrated = false, locked = false, selectionUncertain = false;
let connectionPending, shellPending, connectionTimer, shellTimer, checkTimer;
let connectionApplied = false, confirmedConfig, bootstrapPending = false, initialGroupId = null;
let startupTimer, resaveHint = false, clearHintOnNextShellAck = false;
let recoveringPeer = false;
let catalog, requestedChoice, lastAttempt, guideRead;
const guide = creationGuide("studio", {
  choose: chooseConnection,
  cancel: () => { guideRead = null; },
  custom: () => openSettings("custom"),
  manage: mode => openSettings("manage", mode),
  lock: () => document.querySelector("#lock").onclick(),
  refresh: id => openPicker("", id),
});
function showPicker(data, options, reason, preferredId) {
  clearTimeout(startupTimer);
  const switching = integrated && !!confirmedConfig && !resaveHint;
  if (!switching) showState("guide");
  guide.show(data, options, { reason, preferredId, switching,
    standaloneUrl: hostConfig?.shellMode === "embedded" ? hostConfig.standaloneUrl : null });
  notifyHost(true);
}
async function openPicker(reason = "", preferredId) {
  if (locked || connectionPending) return;
  const read = guideRead = rounds.capture();
  const isCurrent = () => !locked && read === guideRead && read();
  try {
    const data = await api("/api/studio/guide", undefined, isCurrent);
    if (!isCurrent()) return;
    if (data.user_id !== catalog.user_id) {
      lock("主站账号已变更，请重新进入工作台。");
      return;
    }
    catalog = data;
    updateMetadata(data);
    showPicker(data, choices(data, "studio"), reason, preferredId);
  } catch (error) {
    if (!isCurrent()) return;
    if (guide.refreshFailed()) return;
    guide.close();
    recoverView(error.message);
  }
}
function requestSwitch() {
  if (!requestedChoice || shellPending || !appliedShellRevision) return;
  postStudio({ type: "sub2api:image-studio-request-group", version: 1,
    revision: appliedShellRevision, groupId: requestedChoice.group_id, keyId: requestedChoice.key_id });
}
function chooseConnection(body) {
  if (locked || connectionPending) return;
  guideRead = null;
  if (shellRevision && integrated) {
    if (selectionUncertain && appliedShellRevision) {
      // The client rejected/timed out a previous change and will not apply a
      // new shell until it receives an explicit selection at its old revision.
      requestedChoice = body;
      requestSwitch();
      return;
    }
    requestedChoice = body;
    // The child owns request IDs. Refresh the shell first so it also knows
    // about a group added while the picker was open.
    publishShell();
    return;
  }
  initialGroupId = body.group_id;
  showState("loading", "正在准备你的工作台…");
  startStartupTimer();
  if (!frame.src) frame.src = studioURL.href;
  void connect(body.group_id, undefined, body);
}
function showState(state, text) {
  document.body.dataset.state = state;
  document.body.setAttribute("aria-busy", String(state === "loading"));
  loadingPanel.hidden = state === "ready" || state === "guide";
  connectionBar.hidden = state !== "recovery" || locked;
  recoveryActions.hidden = state !== "recovery";
  statusTitle.textContent = state === "loading" ? "正在打开图片工作台" : locked ? "请重新进入工作台" : "工作台连接需要处理";
  retry.hidden = locked;
  retry.disabled = Boolean(connectionPending) || bootstrapPending;
  // The re-save entry stays until a new configuration is acknowledged or the
  // user handles the connection, even if the next attempt fails differently.
  retry.textContent = resaveHint ? "打开自定义连接" : "重试连接";
  login.hidden = !locked;
  if (text) message.textContent = text;
}
function recoverView(text) {
  clearTimeout(startupTimer);
  showState("recovery", text);
  // Only a connection that was actually acknowledged may use an older peer.
  // This is a compatibility recovery, never a shortcut around authentication.
  if (connectionApplied && !locked && !recoveringPeer && !resaveHint) frame.hidden = false;
}
function startStartupTimer() {
  clearTimeout(startupTimer);
  startupTimer = setTimeout(() => {
    if (!integrated && !locked) recoverView("连接用时较长。可以重试连接，或稍后从主站重新进入；已有作品与草稿不会被清空。");
  }, 20000);
}
const handledRequests = new Set();

function postStudio(data) {
  if (!locked && studioURL && frame.contentWindow) frame.contentWindow.postMessage(data, studioURL.origin);
}
function notifyHost(ready) {
  if (!hostConfig || window.parent === window) return;
  window.parent.postMessage({ type: "sources:studio-host-config-applied", version: 1,
    requestId: hostConfig.requestId, revision: hostConfig.revision,
    shellMode: hostConfig.shellMode, integrated: ready }, location.origin);
}
function setIntegrated(ready) {
  integrated = ready;
  // A shell acknowledgement does not fix a stale custom connection.
  if (ready && !resaveHint) { clearTimeout(startupTimer); showState("ready"); }
  document.body.dataset.integrated = String(ready);
  renderLegacyGroups();
  notifyHost(ready);
}
function lock(text) {
  if (locked) return;
  locked = true;
  guide.close();
  rounds.restart();
  connectionPending = shellPending = confirmedConfig = null;
  viewer = { displayName: "", balance: null };
  authorizationName = "";
  clearInterval(connectionTimer);
  clearInterval(shellTimer);
  clearInterval(checkTimer);
  clearTimeout(startupTimer);
  setIntegrated(false);
  frame.src = "about:blank";
  frame.hidden = true;
  select.disabled = true;
  recoverView(text);
}
document.querySelector("#lock").onclick = () => {
  clearSession();
  lock("工作台已锁定，请从主站重新打开。");
};
window.addEventListener("sources:locked", () => lock("主站已退出或切换账号，请重新进入。"));

async function api(path, body, isCurrent) {
  const result = await authorizedJSON(path, { method: body ? "POST" : "GET", body, isCurrent });
  if (path === "/api/studio/connection" && result.status === 409 && result.data?.error === CUSTOM_CONNECTION_NEEDS_UPDATE) {
    throw Error(typeof result.data.message === "string" && result.data.message
      ? result.data.message : "密钥所在的分组已经变化，请重新保存自定义连接。", { cause: CUSTOM_CONNECTION_NEEDS_UPDATE });
  }
  if (!result.ok) {
    const error = guideError(result);
    if (error) throw error;
  }
  if (!result.ok) throw Error(result.status === 401
    ? "登录已失效，请重新登录主站后打开。"
    : result.status === 403 ? "此分组的授权已撤销或过期，请在主站 API 密钥页面核对。"
    : "暂时无法连接此分组，请重试。已有作品和输入内容已保留。");
  return result.data;
}
function normalizeGroups(value) {
  if (!Array.isArray(value)) return [];
  return value.filter((group) => group && Number.isSafeInteger(group.id) && group.id > 0 && typeof group.name === "string")
    .map(({ id, name }) => ({ id, name }));
}
function renderLegacyGroups() {
  select.replaceChildren();
  if (selectedGroupId === null) {
    const placeholder = document.createElement("option");
    placeholder.value = "";
    placeholder.textContent = groups.length ? "请选择生图分组" : "暂无可用分组";
    select.append(placeholder);
  }
  for (const group of groups) {
    const option = document.createElement("option");
    option.value = String(group.id);
    option.textContent = group.name;
    select.append(option);
  }
  select.value = selectedGroupId === null ? "" : String(selectedGroupId);
  // A peer that may already have applied the new shell must never receive a
  // metadata-less legacy switch: its strict receiver correctly rejects it.
  select.disabled = Boolean(connectionPending) || !groups.length || locked || shellRevision > 0;
  reconnect.hidden = locked || integrated || shellRevision === 0;
  reconnect.disabled = Boolean(connectionPending) || selectionUncertain || locked;
  retry.disabled = Boolean(connectionPending) || bootstrapPending;
  customButton.hidden = ownKeyButton.hidden = locked || !custom.enabled;
  manageButton.hidden = manageRecoveryButton.hidden = locked || !manageId;
}
function normalizeCustom(value) {
  const id = (candidate) => Number.isSafeInteger(candidate) && candidate > 0 ? candidate : 0;
  const groupId = id(value?.group_id), setupId = id(value?.setup_id);
  const enabled = value?.enabled === true && groupId > 0 && setupId > 0;
  return { groupId, setupId, enabled, configured: enabled && value?.configured === true };
}
// What the client's group menu lists: the groups, then the entries that open settings.
function shellGroups() {
  const entries = [...groups];
  if (custom.enabled) entries.push({ id: custom.setupId, name: custom.configured ? "修改自定义连接…" : "＋ 自定义连接（用我的密钥）…" });
  if (manageId) entries.push({ id: manageId, name: "⚙ 管理工作台分组…" });
  return entries;
}
function openSettings(kind, mode) {
  if (locked) return;
  document.querySelector("#connection-menu").open = false;
  const isCurrent = rounds.capture();
  if (kind === "manage") {
    openGroupSettings({ isCurrent, mode, mediaType: "image", onSaved: () => { if (isCurrent()) void (guide.open ? openPicker() : refreshMetadata()); } });
    return;
  }
  openCustomSettings({ isCurrent, onSaved: (configured, keyId) => {
    if (!isCurrent()) return;
    // Saving is an explicit choice. The old client grant is dropped on
    // reload. A one-use flag refers only to this account and key ID.
    try {
      localStorage.removeItem(`sources:creation:${catalog.user_id}:studio`);
      if (configured) {
        localStorage.setItem(storageKey, String(custom.groupId));
        if (Number.isSafeInteger(keyId)) sessionStorage.setItem(storageKey, String(keyId));
      }
      else if (localStorage.getItem(storageKey) === String(custom.groupId)) localStorage.removeItem(storageKey);
    } catch { /* Storage is optional. */ }
    location.reload();
  } });
}
customButton.onclick = ownKeyButton.onclick = () => openSettings("custom");
manageButton.onclick = manageRecoveryButton.onclick = () => openSettings("manage");

function recoverShell() {
  if (locked || connectionPending || selectionUncertain || shellRevision === 0) return;
  message.textContent = "正在恢复连接，草稿和已提交任务会保留…";
  publishShell();
}
reconnect.onclick = recoverShell;
retry.onclick = () => {
  if (locked || connectionPending || bootstrapPending) return;
  if (resaveHint) { openSettings("custom"); return; }
  if (!studioURL) { void bootstrap(); return; }
  if (!confirmedConfig && (!lastAttempt || lastAttempt.create_key)) { void openPicker(); return; }
  if (selectionUncertain || !connectionApplied) {
    const groupId = selectedGroupId ?? initialGroupId;
    if (groups.some((group) => group.id === groupId)) { void connect(groupId); return; }
  }
  if (shellReady && !selectionUncertain) { recoverShell(); return; }
  recoverView("工作台仍在加载。请稍候，或从主站重新进入；已有作品与草稿会保留。");
};
document.querySelector("#connection-menu").addEventListener("keydown", (event) => {
  if (event.key !== "Escape") return;
  event.currentTarget.open = false;
  event.currentTarget.querySelector("summary")?.focus();
});
function updateMetadata(data) {
  groups = normalizeGroups(data.groups);
  custom = normalizeCustom(data.custom);
  manageId = data.can_manage === true && Number.isSafeInteger(data.manage_id) && data.manage_id > 0 ? data.manage_id : 0;
  if (custom.configured) groups.push({ id: custom.groupId, name: "自定义连接（我的密钥）" });
  viewer = {
    displayName: typeof data.viewer?.displayName === "string" ? data.viewer.displayName.slice(0, 200) : "",
    balance: typeof data.viewer?.balance === "number" && Number.isFinite(data.viewer.balance) ? data.viewer.balance : null,
  };
  if (selectedGroupId !== null && !groups.some((group) => group.id === selectedGroupId)) {
    selectedGroupId = null;
    authorizationName = "";
    confirmedConfig = null;
    connectionApplied = false;
    rounds.connectionChanged();
  }
  renderLegacyGroups();
}
function publishShell() {
  if (!shellReady || !studioURL || !mainOrigin || locked || connectionPending || selectionUncertain) return;
  // A late ready from the client must not turn a failed first connection
  // into an apparently healthy workspace with no model or usable key.
  if (!connectionApplied && !confirmedConfig) return;
  clearInterval(shellTimer);
  shellPending = {
    type: "sub2api:image-studio-shell-config", version: 1,
    requestId: crypto.randomUUID(), revision: ++shellRevision,
    shellMode: hostConfig?.shellMode || (window.parent === window ? "standalone" : "embedded"),
    groups: shellGroups(), selectedGroupId, viewer, mainOrigin, authorizationName,
    creationGuide: true, selectedConnectionId: confirmedConfig?.selectedConnectionId,
    ...(hostConfig?.standaloneUrl ? { standaloneUrl: hostConfig.standaloneUrl } : {}),
    theme: hostConfig?.theme || initialTheme,
    lang: hostConfig?.lang || params.get("lang") || "zh",
  };
  const pending = shellPending;
  renderLegacyGroups();
  postStudio(pending);
  let attempts = 0;
  shellTimer = setInterval(() => {
    if (shellPending !== pending) return;
    if (++attempts > 30) {
      clearInterval(shellTimer);
      shellPending = null;
      if (!resaveHint) {
        message.textContent = "连接暂未确认，请点击“恢复连接”重试。";
        setIntegrated(false);
        recoverView(message.textContent);
      }
      return;
    }
    postStudio(pending);
  }, 500);
}
// text null sends an empty message: the client then shows no notice at all,
// instead of its default "not confirmed" one.
function selectionResult(pending, status, text = "", reconnectRequired = false) {
  if (!pending?.requestId) return;
  postStudio({ type: "sub2api:image-studio-select-group-result", version: 1,
    requestId: pending.requestId, revision: pending.revision, status,
    ...(text === null ? { message: "" } : text ? { message: text } : {}), reconnectRequired });
}
function sendConnection() {
  const pending = connectionPending;
  if (!pending?.config) return;
  postStudio({ type: "sub2api:image-studio-config", payload: pending.config,
    ...(pending.requestId ? { requestId: pending.requestId, revision: pending.revision } : {}) });
}
async function connect(groupId, request, choice) {
  if (locked || connectionPending || !groups.some((group) => group.id === groupId)) return;
  const body = request?.restoreOnly === true
    ? { group_id: groupId, restore_only: true, ...(request.keyId ? { key_id: request.keyId } : {}) }
    : choice || (lastAttempt?.group_id === groupId && !lastAttempt.create_key ? lastAttempt : boundConnection(catalog, groupId));
  if (!body) {
    selectionResult(request, "error", null);
    void openPicker("", groupId);
    return;
  }
  if (!body.restore_only) lastAttempt = body;
  rounds.connectionChanged();
  const pending = connectionPending = { groupId,
    requestId: request?.requestId, revision: request?.revision,
    bootstrap: shellRevision === 0 && !shellReady,
    restoreOnly: request?.restoreOnly === true, config: null };
  const isCurrent = () => !locked && connectionPending === pending;
  select.disabled = true;
  message.textContent = "正在连接所选分组…";
  try {
    const config = await api("/api/studio/connection", body, isCurrent);
    if (!isCurrent()) return;
    pending.config = config;
    sendConnection();
    clearInterval(connectionTimer);
    let attempts = 0;
    connectionTimer = setInterval(() => {
      if (connectionPending !== pending) return;
      if (++attempts > 30) {
        clearInterval(connectionTimer);
        connectionPending = null;
        selectionUncertain = true;
        rounds.connectionChanged();
        selectionResult(pending, "error", "连接尚未确认，请重新选择分组后再生成。", true);
        if (!integrated) frame.hidden = true;
        message.textContent = "连接尚未确认，请重新选择分组。";
        renderLegacyGroups();
        if (!integrated) recoverView(message.textContent);
        return;
      }
      sendConnection();
    }, 500);
  } catch (error) {
    if (!isCurrent()) return;
    connectionPending = null;
    const resave = error.cause === CUSTOM_CONNECTION_NEEDS_UPDATE;
    selectionResult(pending, "error", !pending.restoreOnly && (resave || error.cause === "choose_key") ? null : error.message);
    if (!pending.restoreOnly && error.cause === "choose_key") {
      lastAttempt = null;
      void openPicker(error.message);
      return;
    }
    message.textContent = error.message;
    if (resave) {
      resaveHint = true;
      clearHintOnNextShellAck = false;
      if (pending.groupId === selectedGroupId) confirmedConfig = null;
    }
    // A stale custom connection needs its own dialog, not a plain retry.
    if (!integrated || resave) recoverView(error.message);
    if (resave) frame.hidden = true;
    renderLegacyGroups();
    publishShell();
  }
}

// Studio sends ready on listener install and again after its store starts.
// Neither the notice nor the iframe's load identifies a Document. After a
// shell has been sent, use ready as a fresh delivery boundary. A receiver
// already running the shell ignores the unnumbered bootstrap message; a fresh
// receiver can install it before the following shell message. The published
// client sends both startup notices before it can select a group.
function studioReady() {
  shellReady = true;
  if (!shellRevision && (!connectionPending || connectionPending.bootstrap)) {
    sendConnection();
    publishShell();
    return;
  }
  // Once a child has issued a switch, an unnumbered ready cannot be a
  // remaining startup notice. Do not keep showing a fresh child while the
  // prior switch was pending. Duplicate startup ready needs no visual reset.
  // Only the first, pre-shell bootstrap belongs to the Portal rather than a
  // delivery round. A later retry has no client request ID either, but its
  // result must not reach a new receiver or renew/clear that receiver's session.
  const abandonedConnection = connectionPending && !connectionPending.bootstrap;
  const abandonedSelection = Boolean(abandonedConnection || selectionUncertain);
  requestedChoice = null;
  rounds.restart();
  if (abandonedConnection) {
    connectionPending = null;
    clearInterval(connectionTimer);
  }
  clearInterval(shellTimer);
  shellPending = null;
  appliedShellRevision = 0;
  selectionUncertain = false;
  handledRequests.clear();
  if (abandonedSelection && !confirmedConfig) {
    selectionUncertain = true;
    recoveringPeer = true;
    frame.hidden = true;
    setIntegrated(false);
    recoverView("工作台已重新加载，请重试连接。已有作品与草稿会保留。");
    return;
  }
  if (abandonedSelection && !resaveHint) {
    recoveringPeer = true;
    frame.hidden = true;
    setIntegrated(false);
    showState("loading", "正在恢复工作台连接，已有作品和草稿会保留…");
    startStartupTimer();
  }
  if (confirmedConfig) postStudio({ type: "sub2api:image-studio-config", payload: confirmedConfig });
  sendConnection();
  publishShell();
}

window.addEventListener("message", async (event) => {
  if (locked) return;
  const data = event.data;
  if (event.source === window.parent && window.parent !== window && event.origin === location.origin) {
    if (data?.type !== "sources:studio-host-config" || data.version !== 1 || !validRequestID(data.requestId) || !Number.isSafeInteger(data.revision) || data.revision < 1 || (hostConfig && data.revision < hostConfig.revision)) return;
    if (!["embedded", "standalone"].includes(data.shellMode) || !["light", "dark"].includes(data.theme)) return;
    let standalone;
    try { standalone = new URL(data.standaloneUrl); } catch { return; }
    if (standalone.origin !== location.origin || standalone.username || standalone.password || !/^\/custom\/[^/?#]+$/.test(standalone.pathname) || standalone.search !== "?studio_view=standalone" || standalone.hash) return;
    hostConfig = { requestId: data.requestId, revision: data.revision, shellMode: data.shellMode,
      standaloneUrl: standalone.href, theme: data.theme, lang: typeof data.lang === "string" ? data.lang.slice(0, 20) : "zh" };
    document.documentElement.dataset.theme = data.theme;
    if (guide.open) notifyHost(true);
    publishShell();
    return;
  }
  if (!studioURL || event.source !== frame.contentWindow || event.origin !== studioURL.origin || !data) return;
  if (data.type === "sub2api:open-creation-guide" && data.version === 1 && integrated &&
      data.revision === appliedShellRevision && !guide.open && !connectionPending) {
    requestedChoice = null;
    void openPicker(data.reason === "reconnect" ? "请确认当前分组和密钥，再次连接。已有作品会保留。" : "");
    return;
  }
  if (data.type === "sub2api:image-studio-lock" && data.version === 1 && appliedShellRevision > 0 && data.revision === appliedShellRevision) {
    clearSession();
    lock("工作台已锁定，请从主站重新打开。");
    return;
  }
  if (data.type === "sub2api:image-studio-shell-ready" && data.version === 1) {
    studioReady();
    return;
  }
  if (data.type === "sub2api:image-studio-shell-config-applied" && data.version === 1) {
    const pending = shellPending;
    if (!pending || data.requestId !== pending.requestId || data.revision !== pending.revision) return;
    try { await currentToken(); } catch { return; }
    if (locked || shellPending !== pending) return;
    shellPending = null;
    clearInterval(shellTimer);
    appliedShellRevision = pending.revision;
    recoveringPeer = false;
    // The current document applied a configuration authorized after the 409.
    if (clearHintOnNextShellAck) { resaveHint = false; clearHintOnNextShellAck = false; }
    // A stale custom connection keeps its hint instead of revealing the page.
    if (!resaveHint) { frame.hidden = false; message.textContent = ""; }
    setIntegrated(!resaveHint);
    requestSwitch();
    return;
  }
  if (data.type === "sub2api:image-studio-select-group" && data.version === 1) {
    if (!validRequestID(data.requestId) || !Number.isSafeInteger(data.revision) || !Number.isSafeInteger(data.groupId) ||
        appliedShellRevision === 0 || data.revision !== appliedShellRevision) return;
    if (handledRequests.has(data.requestId)) return;
    handledRequests.add(data.requestId);
    if (handledRequests.size > 100) handledRequests.delete(handledRequests.values().next().value);
    const settings = custom.enabled && data.groupId === custom.setupId ? "custom" : manageId && data.groupId === manageId ? "manage" : "";
    if (!integrated || shellPending || connectionPending || (!settings && !groups.some((group) => group.id === data.groupId))) {
      selectionResult(data, "error", "分组信息已更新，请重新选择。", selectionUncertain);
      return;
    }
    if (settings) {
      // A menu entry, not a group: nothing is authorized and the group stays.
      // The dialog is the feedback, so the client is told to show no notice.
      selectionResult(data, "error", null, selectionUncertain);
      openSettings(settings);
      return;
    }
    const choice = requestedChoice;
    requestedChoice = null;
    if (choice && (choice.group_id !== data.groupId || choice.key_id !== data.keyId || data.restoreOnly)) {
      selectionResult(data, "error", "选择已变化，请重新选择密钥。");
      return;
    }
    if (data.keyId !== undefined && (!Number.isSafeInteger(data.keyId) || data.keyId < 1 || !choice && !data.restoreOnly)) {
      selectionResult(data, "error", "请在分组列表中选择密钥。");
      return;
    }
    void connect(data.groupId, data, choice);
    return;
  }
  if (data.type !== "sub2api:image-studio-config-applied" || data.payload?.status !== "applied") return;
  const pending = connectionPending;
  if (!pending?.config) return;
  if (data.payload.profileId !== `sub2api-image-studio-${pending.config.selectedConnectionId}`) return;
  if (data.payload.requestId !== pending.requestId || data.payload.revision !== pending.revision) return;
  const isCurrent = rounds.capture();
  try { await currentToken(); } catch { return; }
  if (locked || connectionPending !== pending || !isCurrent()) return;
  clearInterval(connectionTimer);
  connectionPending = null;
  selectionUncertain = false;
  if (!pending.restoreOnly) {
    selectedGroupId = pending.groupId;
    authorizationName = typeof pending.config.authorizationName === "string" ? pending.config.authorizationName : "";
    confirmedConfig = pending.config;
    rememberChoice(catalog.user_id, "studio", pending.config);
    try { localStorage.setItem(storageKey, String(selectedGroupId)); } catch { /* Storage is optional. */ }
  }
  connectionApplied = true;
  rounds.connectionChanged();
  // Only the acknowledgement of this new configuration clears the re-save hint.
  clearHintOnNextShellAck = true;
  // Do not reveal the old intermediate surface between connection and shell ACK.
  if (integrated || document.body.dataset.state === "recovery") frame.hidden = false;
  message.textContent = integrated ? "" : "连接已建立，正在准备工作台…";
  renderLegacyGroups();
  selectionResult(pending, "applied");
  publishShell();
});

frame.addEventListener("load", () => {
  if (locked) return;
  sendConnection();
  if (shellPending) postStudio(shellPending);
});
if (window.parent !== window) window.parent.postMessage({ type: "sources:studio-host-ready", version: 1 }, location.origin);

async function refreshMetadata() {
  if (locked || connectionPending || guide.open || requestedChoice) return;
  const read = metadataRead = rounds.capture();
  const isCurrent = () => !locked && metadataRead === read && read();
  try {
    const fresh = await api("/api/studio/groups", undefined, isCurrent);
    if (!isCurrent()) return;
    updateMetadata(fresh);
    publishShell();
  } catch (error) {
    if (!isCurrent()) return;
    viewer = { displayName: viewer.displayName, balance: null };
    if (!resaveHint) message.textContent = error.message;
    publishShell();
  }
}
async function bootstrap() {
  if (bootstrapPending || locked) return;
  bootstrapPending = true;
  showState("loading", "正在连接工作台，请稍候…");
  startStartupTimer();
  try {
    const data = await api("/api/studio/guide");
    if (!locked) {
      const candidate = new URL(data.studio_url);
      if (data.main_origin !== location.origin || !["https:", "http:"].includes(candidate.protocol) || candidate.username || candidate.password) throw Error("工作台配置暂不可用。");
      studioURL = candidate;
      mainOrigin = data.main_origin;
      storageKey = `sources:studio:last-group:${data.user_id}`;
      studioURL.searchParams.set("sources_account", String(data.user_id));
      studioURL.searchParams.set("ui_mode", "embedded");
      studioURL.searchParams.set("src_host", location.origin);
      studioURL.searchParams.set("theme", hostConfig?.theme || initialTheme);
      document.querySelector("#keys").href = mainOrigin + "/keys";
      catalog = data;
      updateMetadata(data);
      const options = choices(data, "studio");
      select.onchange = () => {
        if (shellRevision > 0) { recoverShell(); return; }
        const id = Number(select.value);
        if (id > 0) void connect(id);
      };
      let justSavedKey;
      try {
        justSavedKey = Number(sessionStorage.getItem(storageKey));
        sessionStorage.removeItem(storageKey);
      } catch { /* Fallback to explicit selection. */ }
      if (data.custom?.usable && data.custom.key?.id === justSavedKey && justSavedKey) chooseConnection({ group_id: custom.groupId });
      else if (options.resume) chooseConnection(options.resume);
      else if (options.groups.length || custom.enabled || manageId) showPicker(data, options);
      else recoverView("当前账号没有可用的生图分组，请联系管理员开通，或刷新列表。");
      clearInterval(checkTimer);
      checkTimer = setInterval(async () => {
        if (document.visibilityState === "visible" && !guide.open && integrated) await refreshMetadata();
      }, 30000);
    }
  } catch (error) {
    if (!locked) recoverView(error.message);
  } finally {
    bootstrapPending = false;
    renderLegacyGroups();
  }
}
await bootstrap();
