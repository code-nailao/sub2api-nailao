// The picker handles metadata only. An API key is delivered to a trusted
// client by the existing connection handshake, never to this view.
const validID = id => Number.isSafeInteger(id) && id > 0;
const storageKey = (user, surface) => `sources:creation:${user}:${surface}`;

export function parseConnection(id) {
  const parts = typeof id === "string" && /^(?:(video|audio|text)-)?group-([1-9]\d*)(?:-key-([1-9]\d*))?$/.exec(id);
  if (!parts || !validID(+parts[2]) || (parts[3] && !validID(+parts[3])) || (parts[1] && !parts[3])) return null;
  return { group_id: +parts[2], ...(parts[1] ? { media_type: parts[1] } : {}), ...(parts[3] ? { key_id: +parts[3] } : {}) };
}

export function rememberChoice(user, surface, config) {
  const id = parseConnection(config.selectedConnectionId);
  if (!validID(user) || !id || !validID(config.authorizationKeyId)) return;
  try {
    localStorage.setItem(storageKey(user, id.media_type ? "canvas-" + id.media_type : surface), JSON.stringify({ group: id.group_id, key: config.authorizationKeyId }));
  } catch { /* The picker is usable without persistent storage. */ }
}

function previous(user, surface) {
  try {
    const choice = JSON.parse(localStorage.getItem(storageKey(user, surface)));
    if (validID(choice?.group) && validID(choice?.key)) return choice;
  } catch { /* No usable preference. */ }
  return null;
}

// The guide has already scoped each flag to this account and media type.
// A recommendation describes the group, never which Key the user must use.
function isRecommended(group) {
  return group.recommended === true && !group.custom && !group.create_blocked;
}

// Each surface sees only the published models for its own media type.
function publishedGroups(data, surface, media) {
  const groups = media ? data[media + "_groups"] || [] : data.groups;
  const capability = { studio: "image", canvas: "image", "canvas-video": "video", "canvas-audio": "speech" }[surface];
  return groups.flatMap(group => {
    if (!group.model_hub) return media === "audio" ? [] : [group];
    if (!capability || !Array.isArray(group.model_hub.models) || !Array.isArray(group.models)) return [];
    const ids = new Set(group.models);
    const models = group.model_hub.models.filter(model => model?.id && ids.has(model.id) && model.capability === capability &&
      model.enabled === true && model.verified === true && model.available === true);
    return models.length ? [{ ...group, models: models.map(model => model.id), model_hub: { ...group.model_hub, models } }] : [];
  });
}

export function choices(data, surface) {
  const media = { "canvas-video": "video", "canvas-audio": "audio", "canvas-text": "text" }[surface];
  const saved = previous(data.user_id, surface);
  const recent = saved || (!media && previous(data.user_id, surface === "studio" ? "canvas" : "studio"));
  let legacyGroup;
  try { legacyGroup = Number(localStorage.getItem(`sources:studio:last-group:${data.user_id}`)); } catch { /* optional */ }
  const groups = publishedGroups(data, surface, media).map(group => ({
    ...group, recommended: isRecommended(group),
    keys: [...group.keys].sort((a, b) => Number(b.id === group.bound_key_id) - Number(a.id === group.bound_key_id)
      || (Date.parse(b.last_used_at) || 0) - (Date.parse(a.last_used_at) || 0)),
  }));
  const custom = !media && data.custom;
  if (custom?.enabled && custom.configured && custom.usable && custom.key) {
    groups.push({ id: custom.group_id, platform: custom.platform, custom: true, recommended: false, name: custom.group_name || "自定义连接",
      description: "使用你在自定义连接里保存的模型和接口。", models: custom.models, keys: [custom.key] });
  }
  const exact = groups.find(g => g.id === recent?.group && g.keys.some(key => key.id === recent.key));
  const preferred = exact || (!media && groups.find(g => g.id === legacyGroup && g.keys.length));
  // Sort a copy. Keep the operator's order within each priority tier.
  function rank(g) {
    if (g === preferred) return 0;
    if (g.keys.length) return g.keys.some(key => key.id === g.bound_key_id) ? 1 : 2;
    return g.create_blocked ? 4 : 3;
  }
  // Explicit order is shared between users. Personal history still chooses
  // the initial radio and key, without moving the administrator's rows.
  if (!data.display_ordered) groups.sort((a, b) => rank(a) - rank(b) || Number(b.recommended) - Number(a.recommended));
  const initial = preferred || groups.find(g => g.keys.length) || groups.find(g => g.recommended) || groups.find(g => !g.create_blocked);
  if (exact) exact.keys.sort((a, b) => Number(b.id === recent.key) - Number(a.id === recent.key));
  const stale = saved ? !exact : surface === "studio" && !!legacyGroup && !preferred;
  const resume = saved && exact ? connectionBody(exact, saved.key) : null;
  if (resume && media) resume.media_type = media;
  if (resume && surface === "canvas") resume.key_id = saved.key;
  return { groups, initialId: initial?.id, resume, stale };
}

function connectionBody(group, keyID) {
  if (group.custom) return { group_id: group.id };
  return { group_id: group.id, ...(keyID ? { key_id: keyID } : { create_key: true }) };
}

// Match Main's keyGroupProviders.ts. Hub groups belong to Other regardless
// of transport. Other groups follow the platform, never a name or alias.
const categories = [
  { id: "all", name: "全部" },
  { id: "anthropic", name: "Anthropic", marks: ["anthropic"] },
  { id: "openai", name: "OpenAI", marks: ["openai"] },
  { id: "domestic", name: "国产模型", marks: ["deepseek", "kimi"] },
  { id: "other", name: "其他", marks: ["gemini", "grok"] },
];
const platformLabels = new Map([
  ["anthropic", "Anthropic"], ["openai", "OpenAI"], ["deepseek", "DeepSeek"], ["kimi", "Kimi"],
  ["zhipu", "智谱 GLM"], ["minimax", "MiniMax"], ["gemini", "Gemini"], ["grok", "Grok"],
  ["antigravity", "Antigravity"], ["composite", "混合分组"], ["opencode_go", "OpenCode"],
  ["command_code", "Command Code"], ["cline", "Cline"], ["ollama_cloud", "Ollama Cloud"],
]);
function groupCategory(platform) {
  if (platform === "anthropic" || platform === "openai") return platform;
  return ["deepseek", "kimi", "zhipu", "minimax"].includes(platform) ? "domestic" : "other";
}

export function platformMark(platform) {
  const mark = document.createElement("span");
  mark.className = "guide-mark";
  mark.dataset.platform = platformLabels.has(platform) ? platform : "generic";
  mark.title = platformLabels.get(platform) || "其他平台";
  const ns = "http://www.w3.org/2000/svg";
  const svg = document.createElementNS(ns, "svg");
  svg.setAttribute("aria-hidden", "true");
  svg.setAttribute("focusable", "false");
  const use = document.createElementNS(ns, "use");
  use.setAttribute("href", "/ops-assets/creation-platforms.svg#" + mark.dataset.platform);
  svg.append(use);
  mark.append(svg);
  return mark;
}

// This shell is served without a build step. Match Main's safeHubIcon
// allowlist and keep the sprite fallback for missing or broken marks.
export function groupMark(group) {
  if (!group.model_hub) return platformMark(group.platform);
  const mark = platformMark("generic");
  mark.title = "聚合模型";
  const icon = group.model_hub.icon;
  if (typeof icon === "string" && /^\/ops-assets\/[A-Za-z0-9_-]+\.(?:svg|png)$/.test(icon)) {
    const image = document.createElement("img");
    image.alt = "";
    image.referrerPolicy = "no-referrer";
    const fallback = mark.firstChild;
    image.onerror = () => mark.replaceChildren(fallback);
    image.src = icon;
    mark.replaceChildren(image);
  }
  return mark;
}

function setGroupName(row, group, showKeyBadge = false) {
  const name = row.querySelector(".guide-name b");
  const mark = groupMark(group);
  if (group.custom && !group.platform) mark.title = "自定义连接";
  name.append(mark, group.name);
  function badge(text, className = "") {
    const item = document.createElement("small");
    item.textContent = text;
    item.className = className;
    name.parentElement.append(item);
  }
  if (group.custom) return badge("自定义");
  if (isRecommended(group)) badge("推荐", "guide-recommended");
  if (showKeyBadge) {
    if (group.keys.length) badge("已有密钥", "guide-has-key");
    else if (group.create_blocked) badge("需检查密钥");
  }
}

function hubLimits(models) {
  const details = document.createElement("details");
  details.className = "guide-hub-limits";
  const summary = document.createElement("summary");
  summary.textContent = models.length + " 个模型 · 查看单次费用上限";
  details.append(summary);
  const decimal = value => typeof value === "string" && /^\d+(?:\.\d+)?$/.test(value);
  for (const model of models) {
    const line = document.createElement("div");
    const label = document.createElement("span");
    label.textContent = model.name && model.name !== model.id ? model.name + " · " + model.id : model.id;
    const amount = document.createElement("span");
    amount.textContent = decimal(model.max_credits) ? model.max_credits + " 余额单位" :
      decimal(model.max_cost) ? model.max_cost + " 美元（1×，结算时另计分组倍率）" : "上限暂不可用";
    line.append(label, amount);
    details.append(line);
  }
  return details;
}

// All lists share one draft, but a group has a separate Key per use.
// Only the confirm action sends the draft to the trusted host.
function mountCanvasChoices(dialog, actions, close, data, catalogs, { mediaType, selectedChoices, reason, preferredId, switching }, draft) {
  const find = selector => dialog.querySelector(selector);
  const action = name => find('[data-action="' + name + '"]');
  const labels = { image: "生图", video: "视频", audio: "音频", text: "文本" };
  let kind = draft.kind || mediaType;
  const tabs = [...dialog.querySelectorAll("[data-media]")];
  const list = find(".guide-options"), next = find(".guide-go"), note = find(".guide-note");
  const summary = find(".guide-credentials"), search = find(".guide-search");
  const slot = (type, id) => type + ":" + id;
  const selected = new Map(), keys = draft.keys;
  const providers = find(".guide-providers");
  let category = "all";
  const missing = [];
  const deferred = [];
  for (const body of draft.choices ?? selectedChoices) {
    const type = body.media_type || "image";
    if (type === "text" && data.text_groups_unavailable) {
      deferred.push(body);
      continue;
    }
    const group = catalogs[type].groups.find(row => row.id === body.group_id);
    // Only an explicit check in this dialog can carry a pending creation.
    // Never turn a missing key into another key or a creation request.
    const valid = group && (body.create_key
      ? draft.choices !== undefined && !group.keys.length && !group.create_blocked
      : group.keys.some(key => key.id === body.key_id));
    if (!valid) {
      missing.push(type);
      continue;
    }
    const id = slot(type, group.id);
    if (body.key_id) keys.set(id, body.key_id);
    selected.set(id, body);
  }
  // A first-visit suggestion follows the tab until the user starts editing.
  // Browsing another tab should never silently request an additional Key.
  let suggesting = !draft.choices && !switching && !selectedChoices.length && !reason;
  const request = (group, key) => ({
    group_id: group.id, ...(key ? { key_id: key } : { create_key: true }),
    ...(kind === "image" ? {} : { media_type: kind }),
  });
  function suggest() {
    if (!suggesting) return;
    selected.clear();
    const { groups, initialId, stale } = catalogs[kind];
    const group = groups.find(row => row.id === ((kind === mediaType && preferredId) || initialId));
    if (!stale && group && (group.keys.length || (groups.length === 1 && !group.create_blocked))) {
      const id = slot(kind, group.id);
      const key = group.keys.find(item => item.id === keys.get(id)) || group.keys[0];
      selected.set(id, request(group, key?.id));
    }
  }
  dialog.classList.add("guide-dual");
  dialog.style.setProperty("--guide-rows", String(Math.min(8, Math.max(3, ...Object.values(catalogs).map(item => item.groups.length)))));
  find(".guide-media").hidden = false;
  find('[data-media="audio"]').hidden = !catalogs.audio.groups.length && kind !== "audio" && !missing.includes("audio");
  action("admin").textContent = "生图分组设置";
  find("#guide-title").textContent = switching ? "管理画布分组" : "选择画布分组";
  find(".guide-intro").textContent = "可多选，每个节点单独选择模型和分组。";
  list.setAttribute("role", "group");
  summary.innerHTML = `<div class="guide-field"><strong></strong>
    <a class="guide-link" href="/keys" target="_blank" rel="noopener">管理密钥 ↗</a></div>
    <p class="guide-detail"></p>`;
  const status = summary.querySelector("strong"), detail = summary.querySelector("p");
  const resetFilter = document.createElement("button");
  resetFilter.type = "button";
  resetFilter.className = "guide-link guide-reset-filter";
  resetFilter.onclick = () => {
    search.value = "";
    applyCategory("all");
    search.focus();
  };
  status.after(resetFilter);
  function update() {
    const rows = [...selected.values()];
    if (!suggesting) draft.choices = [...rows, ...deferred];
    for (const tab of tabs) {
      const type = tab.dataset.media;
      tab.setAttribute("aria-pressed", String(type === kind));
      const count = rows.filter(body => (body.media_type || "image") === type).length;
      tab.querySelector("span").textContent = count || "";
    }
    showHiddenCount();
    const creates = new Set(rows.filter(body => body.create_key).map(body => body.group_id)).size;
    status.textContent = rows.length ? "已选 " + rows.length + " 项" : "请选择至少一个分组";
    detail.textContent = creates ? "将为 " + creates + " 个分组各创建一把密钥，可在「API 密钥」中撤销。"
      : switching ? "取消勾选后，使用该组的节点需重新选模型。" : "已有密钥可直接使用，之后也可以在画布中调整。";
    next.disabled = rows.length === 0;
    next.textContent = creates ? (switching ? "创建密钥并保存" : "创建密钥并进入") : (switching ? "保存选择" : "进入无限画布");
    if (!rows.length) detail.textContent = "勾选分组后，可以在各节点中选择对应的模型。";
    if (!catalogs[kind].groups.length && !rows.length) {
      next.disabled = false;
      next.textContent = kind === "video" && data.can_manage ? "设置视频分组" :
        kind === "text" && data.can_manage && !data.text_groups_unavailable ? "设置文本可见范围" :
        kind === "image" && data.custom?.enabled ? "使用我的密钥" : "刷新列表";
    }
  }
  function add(group) {
    const id = slot(kind, group.id);
    const row = document.createElement("div");
    row.className = "guide-option";
    row.innerHTML = `<label><input type="checkbox"><span class="guide-summary">
      <span class="guide-name"><b></b></span><span class="guide-description"></span>
      </span></label><div class="guide-row-key"></div>`;
    const check = row.querySelector("input"), field = row.querySelector(".guide-row-key");
    check.value = String(group.id);
    check.checked = selected.has(id);
    check.disabled = !group.keys.length && !!group.create_blocked;
    setGroupName(row, group);
    row.querySelector(".guide-description").textContent = group.description?.trim() || "";
    function change() {
      suggesting = false;
      if (check.checked) selected.set(id, request(group, keys.get(id)));
      else selected.delete(id);
      update();
    }
    check.onchange = change;
    if (group.keys.length) {
      const select = document.createElement("select");
      select.setAttribute("aria-label", group.name + "的 API 密钥");
      for (const key of group.keys) {
        const label = [key.hint && "•••• " + key.hint, key.name || "我的密钥"].filter(Boolean).join("  ");
        select.add(new Option(label, String(key.id)));
      }
      if (group.keys.some(key => key.id === keys.get(id))) select.value = String(keys.get(id));
      keys.set(id, Number(select.value));
      select.title = select.selectedOptions[0].textContent;
      select.onchange = () => {
        keys.set(id, Number(select.value));
        select.title = select.selectedOptions[0].textContent;
        check.checked = true;
        change();
      };
      field.append(select);
    } else if (check.disabled) {
      const link = document.createElement("a");
      link.textContent = "检查原密钥 ↗";
      link.className = "guide-link";
      link.href = "/keys";
      link.target = "_blank";
      link.rel = "noopener";
      field.append(link);
    } else {
      field.textContent = "需创建密钥";
    }
    if (group.model_hub) row.append(hubLimits(group.model_hub.models));
    list.append(row);
    return row;
  }
  let entries = [];
  const empty = document.createElement("p");
  empty.className = "guide-media-empty";
  function showHiddenCount() {
    const hidden = entries.filter(({ row, id }) => row.hidden && selected.has(id)).length;
    resetFilter.hidden = !hidden;
    resetFilter.textContent = hidden ? "含隐藏 " + hidden + " 项 · 显示全部" : "";
  }
  function applyCategory(id) {
    category = id;
    for (const button of providers.children) {
      button.setAttribute("aria-pressed", String(button.dataset.provider === id));
    }
    filter();
  }
  function buildCategories() {
    for (const { id, name, marks } of categories) {
      const button = document.createElement("button");
      button.type = "button";
      button.dataset.provider = id;
      button.setAttribute("aria-label", name);
      const icons = document.createElement("span");
      icons.className = "guide-provider-marks";
      icons.setAttribute("aria-hidden", "true");
      if (marks) icons.append(...marks.map(platformMark));
      else icons.innerHTML = `<svg viewBox="0 0 16 16" fill="currentColor"><rect width="6" height="6" x="1" y="1" rx="1.25"/><rect width="6" height="6" x="9" y="1" rx="1.25"/><rect width="6" height="6" x="1" y="9" rx="1.25"/><rect width="6" height="6" x="9" y="9" rx="1.25"/></svg>`;
      const count = document.createElement("span");
      count.className = "guide-provider-count";
      button.append(icons, name, count);
      button.onclick = () => applyCategory(id);
      providers.append(button);
    }
  }
  function renderCategories() {
    const counts = new Map();
    for (const entry of entries) counts.set(entry.category, (counts.get(entry.category) || 0) + 1);
    providers.hidden = counts.size < 2;
    for (const button of providers.children) {
      const id = button.dataset.provider;
      const count = id === "all" ? entries.length : counts.get(id);
      button.hidden = !count;
      button.querySelector(".guide-provider-count").textContent = String(count || 0);
    }
  }
  function filter() {
    draft.kind = kind;
    draft.query = search.value;
    draft.category = category;
    const query = search.value.trim().toLowerCase();
    let visible = 0;
    for (const entry of entries) {
      entry.row.hidden = (category !== "all" && entry.category !== category) || !entry.text.includes(query);
      if (!entry.row.hidden) visible++;
    }
    list.scrollTop = 0;
    showHiddenCount();
    empty.hidden = !!visible;
    if (!visible) empty.textContent = entries.length ? "没有匹配的分组，请换个关键词或类别。" :
      kind === "text" ? data.text_groups_unavailable ? "暂时读不到主站的文本模型，请刷新列表。" :
        data.can_manage ? "暂无可用的文本分组，请检查「文本可见范围」和主站分组权限。" : "暂无可用的文本分组，请联系管理员开通。" :
      kind === "audio" ? data.can_manage ? "暂无语音合成分组，请在主站上架语音合成模型。" : "暂无可用的语音合成分组，请联系管理员开通。" :
      kind === "video" ? data.can_manage ? "暂无视频分组。请在「视频分组设置」中选择分组和模型。" : "暂无可用的视频分组，请联系管理员开通。" :
      data.custom?.enabled ? "暂无生图分组，可以使用自定义连接。" : "暂无可用的生图分组，请联系管理员开通。";
  }
  function render(refresh = false) {
    const { groups, stale } = catalogs[kind];
    list.replaceChildren();
    list.setAttribute("aria-label", labels[kind] + "分组");
    action("custom").hidden = kind !== "image" || !data.custom?.enabled;
    action("admin").hidden = kind !== "image" || !data.can_manage;
    action("video-admin").hidden = kind !== "video" || !data.can_manage;
    action("text-admin").hidden = kind !== "text" || !data.can_manage;
    const warning = missing.includes(kind) || stale ? "上次的分组或密钥已不可用，请重新选择。" :
      kind === "image" && data.custom?.enabled && data.custom.configured && !data.custom.usable ? "自定义连接已不可用，请重新设置。" : "";
    const review = groups.some(group => group.model_hub) ? "提交内容未通过审核时，聚合模型会生成失败。若结果待核验，请勿重复提交。" : "";
    note.textContent = (kind === mediaType && reason) || warning || review;
    note.hidden = !note.textContent;
    suggest();
    entries = groups.map(group => ({
      row: add(group),
      category: group.model_hub ? "other" : groupCategory(group.platform), id: slot(kind, group.id),
      text: [group.name, group.description, group.model_hub ? "聚合模型" : platformLabels.get(group.platform),
        ...(group.models || []), ...(group.model_hub?.models.map(model => model.name) || [])].join(" ").toLowerCase(),
    }));
    list.append(empty);
    search.hidden = !Object.values(catalogs).some(item => item.groups.length >= 5 ||
      item.groups.some(group => group.model_hub?.models.length >= 5));
    search.value = refresh && !search.hidden ? draft.query || "" : "";
    renderCategories();
    applyCategory(refresh && !providers.hidden && entries.some(row => row.category === draft.category) ? draft.category : "all");
    update();
    list.querySelector("input:checked")?.closest(".guide-option").scrollIntoView({ block: "nearest" });
  }
  for (const tab of tabs) tab.onclick = () => {
    if (kind === tab.dataset.media) return;
    kind = tab.dataset.media;
    render();
  };
  buildCategories();
  search.oninput = filter;
  next.onclick = () => {
    if (!selected.size) {
      if (kind === "video" && data.can_manage) return actions.manage("video");
      if (kind === "text" && data.can_manage && !data.text_groups_unavailable) return actions.manage("visibility", "text");
      if (kind === "image" && data.custom?.enabled) return actions.custom();
      return actions.refresh(undefined, kind);
    }
    const newTab = find(".guide-new-tab input")?.checked;
    close();
    if (newTab) actions.launch([...selected.values()]);
    else actions.choose([...selected.values()]);
  };
  render(true);
}

export function creationGuide(surface, actions) {
  const canvas = surface === "canvas";
  const title = canvas ? "无限画布" : "图片工作台";
  let dialog, waitTimer, draft;
  function close() {
    clearTimeout(waitTimer);
    draft = null;
    if (!dialog) return;
    dialog.close();
    dialog.remove();
    dialog = null;
  }
  // Keep the native modal in the top layer until the exit finishes. Account
  // changes, replacement and errors still tear down the old view immediately.
  function dismiss() {
    const current = dialog;
    if (!current || current.hasAttribute("data-closing")) return;
    clearTimeout(waitTimer);
    actions.cancel?.();
    current.setAttribute("data-closing", "");
    current.inert = true;
    const exit = current.getAnimations?.().find(animation => animation.transitionProperty === "opacity");
    if (!exit) return close();
    const finish = () => { if (dialog === current) close(); };
    exit.finished.then(finish, finish);
  }
  // Show the backdrop as soon as a trusted menu opens. The small loading
  // indicator only becomes visible if fetching the catalog takes a while.
  function prepare() {
    if (dialog) return;
    dialog = document.createElement("dialog");
    dialog.className = "creation-guide";
    dialog.dataset.mode = "switch";
    dialog.setAttribute("data-pending", "");
    dialog.setAttribute("aria-label", "正在读取画布分组");
    dialog.innerHTML = `<div class="guide-wait" hidden><span role="status">正在读取分组…</span><button type="button" class="guide-link">取消</button></div>`;
    const wait = dialog.querySelector(".guide-wait");
    waitTimer = setTimeout(() => { wait.hidden = false; }, 240);
    dialog.querySelector("button").onclick = dismiss;
    dialog.oncancel = event => { event.preventDefault(); dismiss(); };
    document.body.append(dialog);
    dialog.showModal();
  }
  window.addEventListener("sources:locked", close);
  function show(data, options, { reason = "", switching = false, preferredId, standaloneUrl, mediaType = "image", videoOptions, audioOptions, textOptions, selectedChoices = [] } = {}) {
    clearTimeout(waitTimer);
    const reuse = dialog?.open && !dialog.hasAttribute("data-closing");
    if (!reuse) {
      close();
      dialog = document.createElement("dialog");
    }
    // Retain IDs only for the lifetime of this account's open picker.
    // A refresh reads the latest edits even if they happened during the GET.
    if (!draft || draft.userId !== data.user_id || !validID(data.user_id) || reason) {
      draft = { userId: data.user_id, keys: new Map() };
    }
    dialog.className = "creation-guide";
    dialog.removeAttribute("data-pending");
    dialog.removeAttribute("aria-label");
    dialog.setAttribute("aria-labelledby", "guide-title");
    dialog.dataset.mode = switching ? "switch" : "start";
    const compact = canvas || options.groups.length >= 4;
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
          <button type="button" class="guide-link guide-display" data-action="display" hidden>推荐与排序</button>
          <button type="button" class="guide-link guide-close" aria-label="取消切换" hidden>×</button>
        </div>
        <p class="guide-intro">选择适合你的分组，进入后可以随时切换。</p>
        <p class="guide-note" role="status" hidden></p>
        <div class="guide-media" hidden>
          <div class="guide-tabs" role="group" aria-label="创作类型">
            <button type="button" data-media="image">生图<span></span></button>
            <button type="button" data-media="video">视频<span></span></button>
            <button type="button" data-media="audio" hidden>音频<span></span></button>
            <button type="button" data-media="text">文本<span></span></button>
          </div>
          <input type="search" class="guide-search" aria-label="搜索分组或模型" placeholder="搜索分组或模型" hidden>
          <div class="guide-providers" role="group" aria-label="模型类别" hidden></div>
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
          <button type="button" class="guide-link" data-action="text-admin" hidden>文本可见范围</button>
          <button type="button" class="guide-link" data-action="refresh">刷新列表</button>
          <a class="guide-link" data-action="standalone" target="_blank" rel="noopener noreferrer" hidden>独立打开 ↗</a>
          <button type="button" class="guide-link" data-action="lock" hidden>锁定</button>
        </div>
      </div>`;
    const find = selector => dialog.querySelector(selector);
    find(".guide-caption strong").textContent = title;
    find(".guide-caption p").textContent = "写下画面描述，或上传一张参考图，开始你的第一次创作。";
    if (switching) find(".guide-intro").textContent = "切换分组或密钥不会影响已经提交的任务。";
    if (compact && !switching) find(".guide-intro").textContent = `进入${title}后选模型，分组可随时切换。`;
    const note = find(".guide-note");
    const cancel = find(".guide-close");
    cancel.hidden = !switching;
    cancel.onclick = dismiss;
    dialog.oncancel = event => {
      event.preventDefault();
      if (switching) cancel.onclick();
    };
    const list = find(".guide-options"), select = find("#guide-key"), next = find(".guide-go");
    const count = document.createElement("span");
    count.className = "guide-count";
    const action = name => find(`[data-action="${name}"]`);
    action("custom").onclick = actions.custom;
    action("admin").onclick = () => actions.manage();
    action("video-admin").onclick = () => actions.manage("video");
    action("text-admin").onclick = () => actions.manage("visibility", "text");
    action("display").hidden = !data.can_manage;
    const currentType = () => find('[data-media][aria-pressed="true"]')?.dataset.media || "image";
    action("display").onclick = () => actions.manage("display", currentType());
    action("lock").hidden = !switching;
    action("lock").onclick = actions.lock;
    if (canvas && standaloneUrl && !switching && actions.launch) {
      const label = document.createElement("label");
      label.className = "guide-new-tab";
      const check = document.createElement("input");
      check.type = "checkbox";
      check.checked = draft.newTab ?? true;
      check.onchange = () => { draft.newTab = check.checked; };
      label.append(check, "新标签页打开");
      action("standalone").replaceWith(label);
    } else if (standaloneUrl) {
      action("standalone").hidden = false;
      action("standalone").href = standaloneUrl;
    }
    let selected;
    action("refresh").onclick = async event => {
      const button = event.currentTarget;
      button.disabled = true;
      try { await actions.refresh(selected?.id, currentType()); }
      finally { button.disabled = false; }
    };
    if (canvas) {
      mountCanvasChoices(dialog, actions, close, data,
        { image: options, video: videoOptions || { groups: [] }, audio: audioOptions || { groups: [] }, text: textOptions || { groups: [] } },
        { mediaType, selectedChoices, reason, preferredId, switching }, draft);
    } else {
      const groups = options.groups;
      find("#guide-title").textContent = switching ? "切换生图分组" : "选择生图分组";
      count.hidden = groups.length < 3;
      count.textContent = `共 ${groups.length} 个分组`;
      find("#guide-title").append(count);
      selected = groups.find(group => group.id === (draft.groupId ?? preferredId));
      if (!draft.groupId) selected ||= groups.find(group => group.id === options.initialId) || groups[0];
      // A vanished group or its last Key needs another explicit group choice.
      if (selected && draft.keys.has(selected.id) && !selected.keys.length) selected = undefined;
      note.textContent = reason || (options.stale || (draft.groupId && !selected)
        ? "上次的密钥或分组已不可用。请重新选择，或到「管理密钥」检查原密钥。"
        : data.custom?.enabled && data.custom.configured && !data.custom.usable
          ? "之前的自定义连接已不可用。请重新设置或选择其他分组。" : "");
      note.hidden = !note.textContent;
      action("custom").hidden = !data.custom?.enabled || !groups.length;
      action("refresh").hidden = !groups.length && !data.custom?.enabled;
      action("admin").hidden = !data.can_manage;
      for (const group of groups) addGroup(group);
      select.onchange = () => {
        if (!selected || !select.value) return;
        draft.keys.set(selected.id, Number(select.value));
        select.querySelector("option:disabled")?.remove();
        next.disabled = false;
      };
      update();
      next.onclick = () => {
        if (!selected) return data.custom?.enabled ? actions.custom() : actions.refresh();
        if (selected.create_blocked && !selected.keys.length) return find(".guide-field a").click();
        const body = connectionBody(selected, Number(select.value));
        close();
        actions.choose(body);
      };
    }
    function update() {
      const group = selected;
      next.disabled = false;
      select.replaceChildren();
      select.hidden = !group?.keys.length;
      find(".guide-credentials").hidden = !group;
      if (!group) {
        if (options.groups.length) {
          next.textContent = "请选择生图分组";
          next.disabled = true;
          return;
        }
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
      draft.groupId = group.id;
      for (const key of group.keys) {
        select.add(new Option([key.name || "我的密钥", key.hint && "•••• " + key.hint].filter(Boolean).join("  "), String(key.id)));
      }
      const prior = draft.keys.get(group.id);
      if (prior && group.keys.length) {
        select.value = String(prior);
        if (!select.value) {
          const placeholder = new Option("原密钥已不可用，请重新选择", "", true, true);
          placeholder.disabled = true;
          select.add(placeholder, 0);
          next.disabled = true;
        }
      } else if (select.value) draft.keys.set(group.id, Number(select.value));
      const state = group.keys.length ? "existing" : group.create_blocked ? "blocked" : "create";
      for (const hint of dialog.querySelectorAll("[data-key-state]")) {
        hint.setAttribute("aria-hidden", String(hint.dataset.keyState !== state));
      }
      if (state === "existing") next.textContent = switching ? "确认切换" : "进入" + title;
      else if (state === "blocked") next.textContent = "前往管理密钥 ↗";
      else next.textContent = switching ? "创建密钥并切换" : "创建密钥并进入";
    }
    function addGroup(group) {
      const label = document.createElement("label");
      label.className = "guide-option";
      label.innerHTML = `<input type="radio" name="creation-group"><span class="guide-summary">
        <span class="guide-name"><b></b></span>
        <span class="guide-description"></span></span>`;
      const radio = label.querySelector("input");
      radio.checked = selected === group;
      radio.value = String(group.id);
      radio.onchange = () => { selected = group; update(); };
      setGroupName(label, group, true);
      label.querySelector(".guide-description").textContent = group.description?.trim() || "";
      list.append(label);
      if (group.model_hub) list.append(hubLimits(group.model_hub.models));
    }
    if (reuse) find("#guide-title").focus({ preventScroll: true });
    else {
      document.body.append(dialog);
      dialog.showModal();
    }
    list.querySelector("input:checked")?.closest("label").scrollIntoView({ block: "nearest" });
  }
  function refreshFailed() {
    const note = dialog?.querySelector(".guide-note");
    if (!note) return false;
    note.textContent = "列表刷新失败，已保留你的选择。请稍后再试。";
    note.hidden = false;
    return true;
  }
  return { show, prepare, close, refreshFailed, get open() { return !!dialog; },
    get mediaType() { return dialog?.querySelector('[data-media][aria-pressed="true"]')?.dataset.media || "image"; } };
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
