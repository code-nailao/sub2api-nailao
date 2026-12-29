// The picker handles metadata only. An API key is delivered to a trusted
// client by the existing connection handshake, never to this view.
const validID = id => Number.isSafeInteger(id) && id > 0;
const storageKey = (user, surface) => `sources:creation:${user}:${surface}`;

export function parseConnection(id) {
  const video = typeof id === "string" && id.startsWith("video-");
  const parts = typeof id === "string" && /^group-([1-9]\d*)(?:-key-([1-9]\d*))?$/.exec(video ? id.slice(6) : id);
  if (!parts || !validID(+parts[1]) || (parts[2] && !validID(+parts[2]))) return null;
  if (video && !parts[2]) return null;
  return { group_id: +parts[1], ...(video ? { media_type: "video" } : {}), ...(parts[2] ? { key_id: +parts[2] } : {}) };
}

export function rememberChoice(user, surface, config) {
  const id = parseConnection(config.selectedConnectionId);
  if (!validID(user) || !id || !validID(config.authorizationKeyId)) return;
  try {
    localStorage.setItem(storageKey(user, id.media_type === "video" ? "canvas-video" : surface), JSON.stringify({ group: id.group_id, key: config.authorizationKeyId }));
  } catch { /* The picker is usable without persistent storage. */ }
}

function previous(user, surface) {
  try {
    const choice = JSON.parse(localStorage.getItem(storageKey(user, surface)));
    if (validID(choice?.group) && validID(choice?.key)) return choice;
  } catch { /* No usable preference. */ }
  return null;
}

export function recommendedGroups() {
  // Recommendations are a display preference, never a prerequisite for access.
  // The embedded Main shell usually has this public data already.
  if (window.parent !== window && window.frameElement) {
    const picks = window.parent.__APP_CONFIG__?.key_recommended_group_ids;
    if (Array.isArray(picks)) return picks;
  }
  return fetch("/api/v1/settings/public", { credentials: "omit", redirect: "error",
    signal: typeof AbortSignal !== "undefined" && AbortSignal.timeout?.(3000) || undefined })
    .then(response => response.ok ? response.json() : null)
    .then(result => result?.data?.key_recommended_group_ids)
    .catch(() => []);
}

export function choices(data, surface, recommended = []) {
  const video = surface === "canvas-video";
  const saved = previous(data.user_id, surface);
  const recent = saved || previous(data.user_id, surface === "studio" ? "canvas" : "studio");
  const picks = new Set(Array.isArray(recommended) ? recommended : []);
  let legacyGroup;
  try { legacyGroup = Number(localStorage.getItem(`sources:studio:last-group:${data.user_id}`)); } catch { /* optional */ }
  const groups = (video ? data.video_groups || [] : data.groups).map(group => ({
    ...group, recommended: picks.has(group.id),
    keys: [...group.keys].sort((a, b) => Number(b.id === group.bound_key_id) - Number(a.id === group.bound_key_id)
      || (Date.parse(b.last_used_at) || 0) - (Date.parse(a.last_used_at) || 0)),
  }));
  const custom = !video && data.custom;
  if (custom?.enabled && custom.configured && custom.usable && custom.key) {
    groups.push({ id: custom.group_id, custom: true, name: custom.group_name || "自定义连接",
      description: "使用你在自定义连接里保存的模型和接口。", models: custom.models, keys: [custom.key] });
  }
  const exact = groups.find(g => g.id === recent?.group && g.keys.some(key => key.id === recent.key));
  const preferred = exact || (!video && groups.find(g => g.id === legacyGroup && g.keys.length));
  // Sort a copy. Keep the operator's order within each priority tier.
  function rank(g) {
    if (g === preferred) return 0;
    if (g.keys.length) return g.keys.some(key => key.id === g.bound_key_id) ? 1 : g.recommended ? 2 : 3;
    if (g.create_blocked) return 6;
    return g.recommended ? 4 : 5;
  }
  // Explicit order is shared between users. Personal history still chooses
  // the initial radio and key, without moving the administrator's rows.
  if (!data.display_ordered) groups.sort((a, b) => rank(a) - rank(b));
  const initial = preferred || groups.find(g => g.keys.length) || groups.find(g => !g.create_blocked);
  if (exact) exact.keys.sort((a, b) => Number(b.id === recent.key) - Number(a.id === recent.key));
  const stale = saved ? !exact : surface === "studio" && !!legacyGroup && !preferred;
  const resume = saved && exact ? connectionBody(exact, saved.key) : null;
  if (resume && video) resume.media_type = "video";
  return { groups, initialId: initial?.id, resume, stale };
}

function connectionBody(group, keyID) {
  if (group.custom) return { group_id: group.id };
  return { group_id: group.id, ...(keyID ? { key_id: keyID } : { create_key: true }) };
}

export function creationGuide(surface, actions) {
  const canvas = surface === "canvas";
  const title = canvas ? "无限画布" : "图片工作台";
  let dialog;
  function close() {
    if (!dialog) return;
    dialog.close();
    dialog.remove();
    dialog = null;
  }
  window.addEventListener("sources:locked", close);
  function show(data, options, { reason = "", switching = false, preferredId, standaloneUrl, mediaType = "image", videoOptions } = {}) {
    close();
    dialog = document.createElement("dialog");
    dialog.className = "creation-guide";
    dialog.setAttribute("aria-labelledby", "guide-title");
    dialog.dataset.mode = switching ? "switch" : "start";
    const dual = canvas && !!videoOptions;
    let video = dual && mediaType === "video";
    const compact = dual || options.groups.length >= 4;
    dialog.classList.toggle("guide-many", compact);
    // Only static markup here. Group descriptions, names and key hints go
    // through textContent, even if Main stores rich text in the description.
    dialog.innerHTML = `
      <div class="guide-art">
        <div class="guide-caption"><strong></strong><p></p></div>
      </div>
      <div class="guide-content">
        <div class="guide-heading">
          <h2 id="guide-title" tabindex="-1" autofocus></h2>
          <button type="button" class="guide-link guide-display" data-action="display" hidden>排序与描述</button>
          <button type="button" class="guide-link guide-close" aria-label="取消切换" hidden>×</button>
        </div>
        <p class="guide-intro">选择适合你的分组，进入后可以随时切换。</p>
        <p class="guide-note" role="status" hidden></p>
        <div class="guide-media" role="group" aria-label="创作类型" hidden>
          <button type="button" data-media="image">生图分组</button>
          <button type="button" data-media="video">视频分组</button>
        </div>
        <div class="guide-options" role="radiogroup" aria-label="生图分组"></div>
        <div class="guide-credentials" aria-live="polite">
          <div class="guide-field"><label for="guide-key">API 密钥</label>
            <span class="guide-selection" hidden></span>
            <a class="guide-link" href="/keys" target="_blank" rel="noopener">管理密钥 ↗</a>
          </div>
          <div class="guide-key-slot">
            <select id="guide-key" hidden></select>
            <p class="guide-detail" data-key-state="create">确认后将为这个分组创建一把密钥，可随时在「API 密钥」中撤销。</p>
            <p class="guide-detail" data-key-state="blocked">原密钥不可用。请检查有效期或创建同组密钥，再回来刷新列表。</p>
          </div>
        </div>
        <button type="button" class="guide-go portal-primary"></button>
        <div class="guide-footer">
          <button type="button" class="guide-link" data-action="custom">自定义连接</button>
          <button type="button" class="guide-link" data-action="admin">分组设置</button>
          <button type="button" class="guide-link" data-action="video-admin" hidden>视频分组设置</button>
          <button type="button" class="guide-link" data-action="refresh">刷新列表</button>
          <a class="guide-link" data-action="standalone" target="_blank" rel="noopener noreferrer" hidden>独立打开 ↗</a>
          <button type="button" class="guide-link" data-action="lock" hidden>锁定</button>
        </div>
      </div>`;
    const find = selector => dialog.querySelector(selector);
    find(".guide-caption strong").textContent = title;
    find(".guide-caption p").textContent = canvas
      ? "把参考图放到画布上，试试连线、生成和对比不同版本。"
      : "写下画面描述，或上传一张参考图，开始你的第一次创作。";
    if (switching) find(".guide-intro").textContent = "切换分组或密钥不会影响已经提交的任务。";
    if (compact && !switching) find(".guide-intro").textContent = `进入${title}后选模型，分组可随时切换。`;
    const note = find(".guide-note");
    const dismiss = find(".guide-close");
    dismiss.hidden = !switching;
    dismiss.onclick = close;
    dialog.oncancel = event => {
      event.preventDefault();
      if (switching) close();
    };
    const list = find(".guide-options"), select = find("#guide-key"), next = find(".guide-go");
    const count = document.createElement("span");
    count.className = "guide-count";
    const action = name => find(`[data-action="${name}"]`);
    const drafts = new Map();
    const media = find(".guide-media");
    media.hidden = !dual;
    dialog.classList.toggle("guide-dual", dual);
    if (dual) dialog.style.setProperty("--guide-rows", String(Math.min(8, Math.max(2, options.groups.length, videoOptions.groups.length))));
    let groups, selected;
    function renderGroups() {
      const kind = video ? "video" : "image";
      const active = video ? videoOptions : options;
      const draft = drafts.get(kind);
      groups = active.groups;
      list.replaceChildren();
      const label = video ? "视频分组" : "生图分组";
      list.setAttribute("aria-label", label);
      find("#guide-title").textContent = dual ? (switching ? "切换画布分组" : "选择画布分组") : (switching ? "切换生图分组" : "选择生图分组");
      count.hidden = dual || groups.length < 3;
      count.textContent = `共 ${groups.length} 个分组`;
      find("#guide-title").append(count);
      if (dual) {
        find(".guide-intro").textContent = switching ? "图片和视频可以使用不同的分组与密钥。" : "先选一种进入画布，另一种可以稍后连接。";
        for (const tab of media.querySelectorAll("button")) {
          tab.setAttribute("aria-pressed", String(tab.dataset.media === kind));
        }
      }
      const choiceId = draft?.groupId ?? (mediaType === kind ? preferredId : undefined);
      selected = groups.find(group => group.id === choiceId)
        || groups.find(group => group.id === active.initialId) || groups[0];
      note.textContent = (mediaType === kind && reason) || (active.stale
        ? "上次的密钥或分组已不可用。请重新选择，或到「管理密钥」检查原密钥。"
        : !video && data.custom?.enabled && data.custom.configured && !data.custom.usable
          ? "之前的自定义连接已不可用。请重新设置或选择其他分组。" : "");
      note.hidden = !note.textContent;
      action("custom").hidden = video || !data.custom?.enabled || !groups.length;
      action("refresh").hidden = !groups.length && (video || !data.custom?.enabled);
      action("admin").hidden = video || !data.can_manage;
      action("video-admin").hidden = !video || !data.can_manage || !groups.length;
      const suggestion = groups.find(item => item.recommended && !item.create_blocked && !item.keys.length);
      for (const group of groups) addGroup(group, suggestion);
      update();
      if (draft?.key && selected?.keys.some(key => String(key.id) === draft.key)) select.value = draft.key;
    }
    for (const tab of media.querySelectorAll("button")) {
      tab.onclick = () => {
        if (video === (tab.dataset.media === "video")) return;
        drafts.set(video ? "video" : "image", { groupId: selected?.id, key: select.value });
        video = !video;
        renderGroups();
        list.scrollTop = 0;
        list.querySelector("input:checked")?.closest("label").scrollIntoView({ block: "nearest" });
      };
    }
    function update() {
      const group = selected;
      select.replaceChildren();
      select.hidden = !group?.keys.length;
      find(".guide-credentials").hidden = !group;
      if (!group && dual) {
        const empty = document.createElement("p");
        empty.className = "guide-media-empty";
        empty.textContent = video
          ? data.can_manage ? "暂无视频分组。打开「视频分组设置」选择分组和模型。" : "暂无可用的视频分组。请联系管理员开通，或切换到生图分组。"
          : data.custom?.enabled ? "暂无生图分组。可以使用自己的生图密钥，或切换到视频分组。" : "暂无生图分组，请切换到视频分组。";
        list.append(empty);
        next.textContent = video && data.can_manage ? "设置视频分组" : !video && data.custom?.enabled ? "使用我的密钥" : "刷新列表";
        return;
      }
      if (!group) {
        dialog.classList.add("guide-empty");
        find("#guide-title").textContent = "暂时没有可用的生图分组";
        find(".guide-intro").textContent = data.custom?.enabled
          ? "已有支持生图的 API 密钥？用它配置自定义连接。还没有密钥，可以联系管理员开通生图分组后再刷新。"
          : "请联系管理员开通生图分组，再回来刷新列表。";
        next.textContent = data.custom?.enabled ? "使用我的密钥" : "刷新列表";
        return;
      }
      if (compact) {
        const selection = find(".guide-selection");
        selection.hidden = false;
        selection.textContent = selection.title = group.name;
      }
      for (const key of group.keys) {
        select.add(new Option([key.name || "我的密钥", key.hint && "•••• " + key.hint].filter(Boolean).join("  "), String(key.id)));
      }
      const state = group.keys.length ? "existing" : group.create_blocked ? "blocked" : "create";
      for (const hint of dialog.querySelectorAll("[data-key-state]")) {
        hint.setAttribute("aria-hidden", String(hint.dataset.keyState !== state));
      }
      if (state === "existing") next.textContent = switching ? "确认切换" : "进入" + title;
      else if (state === "blocked") next.textContent = "前往管理密钥 ↗";
      else next.textContent = switching ? "创建密钥并切换" : "创建密钥并进入";
    }
    function addGroup(group, suggestion) {
      const label = document.createElement("label");
      label.className = "guide-option";
      label.innerHTML = `<input type="radio" name="creation-group"><span class="guide-summary">
        <span class="guide-name"><b></b><small></small></span>
        <span class="guide-description"></span></span>`;
      const radio = label.querySelector("input");
      radio.checked = selected === group;
      radio.value = String(group.id);
      radio.onchange = () => { selected = group; update(); };
      label.querySelector("b").textContent = group.name;
      const badge = label.querySelector("small");
      if (group.custom) badge.textContent = "自定义";
      else if (!group.keys.length && group.create_blocked) badge.textContent = "需检查密钥";
      else if (group.recommended && (!compact || group === suggestion)) badge.textContent = "推荐";
      else if (group.keys.length) badge.textContent = "已有密钥";
      label.querySelector(".guide-description").textContent = group.description?.trim() || "";
      list.append(label);
    }
    renderGroups();
    action("custom").onclick = actions.custom;
    if (dual) action("admin").textContent = "生图分组设置";
    action("admin").onclick = () => actions.manage();
    action("video-admin").onclick = () => actions.manage("video");
    action("display").hidden = !data.can_manage;
    action("display").onclick = () => actions.manage("display");
    action("lock").hidden = !switching;
    action("lock").onclick = actions.lock;
    if (standaloneUrl) {
      action("standalone").hidden = false;
      action("standalone").href = standaloneUrl;
    }
    action("refresh").onclick = async event => {
      const button = event.currentTarget;
      button.disabled = true;
      button.textContent = "正在刷新…";
      try { await actions.refresh(selected?.id, video ? "video" : "image"); }
      finally { button.disabled = false; button.textContent = "刷新列表"; }
    };
    next.onclick = () => {
      if (!selected) {
        if (video && data.can_manage) return actions.manage("video");
        if (!video && data.custom?.enabled) return actions.custom();
        return actions.refresh(undefined, video ? "video" : "image");
      }
      if (selected.create_blocked && !selected.keys.length) return find(".guide-field a").click();
      const body = connectionBody(selected, Number(select.value));
      if (video) body.media_type = "video";
      close();
      actions.choose(body);
    };
    document.body.append(dialog);
    dialog.showModal();
    list.querySelector("input:checked")?.closest("label").scrollIntoView({ block: "nearest" });
  }
  return { show, close, get open() { return !!dialog; },
    get mediaType() { return dialog?.querySelector('[data-media="video"][aria-pressed="true"]') ? "video" : "image"; } };
}

// A click in the guide is the only way to request a new key. A client that
// still uses its old menu may resume an existing *bound* key, never create.
export function boundConnection(data, groupId) {
  if (data.custom?.enabled && data.custom.configured && data.custom.group_id === groupId)
    return { group_id: groupId };
  const group = data.groups.find(item => item.id === groupId);
  if (group?.keys.some(key => key.id === group.bound_key_id)) return { group_id: groupId, key_id: group.bound_key_id };
  return null;
}

export function guideError(result) {
  if (result.data?.error === "studio_key_list_unavailable") return Error("暂时读不到你的密钥。请刷新列表，已有密钥不会改变。");
  if (![403, 409].includes(result.status) || !["studio_key_unavailable", "studio_key_creation_blocked",
    "studio_existing_key_available", "existing_authorization_required", "studio_authorization_unavailable"].includes(result.data?.error)) return null;
  return Error(result.data?.message || "这把密钥已不可用。请重新选择，或到「管理密钥」检查有效期。", { cause: "choose_key" });
}
