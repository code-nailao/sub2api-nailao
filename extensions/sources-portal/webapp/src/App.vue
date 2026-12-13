<script setup lang="ts">
import { onMounted, onBeforeUnmount, ref, toRaw, computed } from "vue";
import { authorizedJSON } from "../../internal/portal/web/session.js";
import { VueDraggable } from "vue-draggable-plus";
import Home from "./Home.vue";
import Toggle from "./Toggle.vue";
import type { HomeConfig } from "./types";

const admin = location.pathname === "/admin/home";
const config = ref<HomeConfig>();
const saved = ref("");
const dirty = computed(
  () => Boolean(config.value) && JSON.stringify(config.value) !== saved.value,
);
const origin = ref("");
const error = ref("");
const notice = ref("");
const uploadError = ref("");
const busy = ref(false);
const revision = ref(0);
const versions = ref<
  { id: number; published_at: string; published_by: number }[]
>([]);

type SectionId =
  | "basics"
  | "hero"
  | "features"
  | "contacts"
  | "pricing"
  | "footer"
  | "history";
const section = ref<SectionId>("basics");
const nav: { id: SectionId; label: string; hint: string }[] = [
  { id: "basics", label: "基础信息", hint: "站点名称、Logo、显示区域开关" },
  { id: "hero", label: "首屏", hint: "主副标题、按钮、滚动亮点" },
  { id: "features", label: "功能卡片", hint: "首页 4 张能力卡，可拖拽排序" },
  { id: "contacts", label: "联系方式", hint: "客服入口与二维码，可拖拽排序" },
  { id: "pricing", label: "价格区", hint: "模型广场价格与备用价格表" },
  { id: "footer", label: "页脚", hint: "页脚分组与链接，可拖拽排序" },
  { id: "history", label: "发布历史", hint: "历史版本恢复为草稿" },
];

const featureIcons = ["zap", "route", "pie-chart", "blocks"] as const;
const missing = computed(() => {
  const c = config.value;
  if (!c) return {} as Record<string, boolean>;
  return {
    site_name: !c.site_name.trim(),
    hero_title: !c.brand.hero_title.trim(),
    primary_cta_label: !c.brand.primary_cta_label.trim(),
    primary_cta_url: !c.brand.primary_cta_url.trim(),
  } as Record<string, boolean>;
});

const localPreviews = ref<Record<string, string>>({});
function previewSrc(path: string): string {
  return path && localPreviews.value[path] ? localPreviews.value[path] : "";
}
async function upload(event: Event, obj: Record<string, string>, key: string) {
  const input = event.target as HTMLInputElement;
  const file = input.files?.[0];
  if (!file) return;
  uploadError.value = "";
  try {
    if (
      file.size > 2 * 1024 * 1024 ||
      !["image/png", "image/jpeg"].includes(file.type)
    )
      throw Error("请选择 2MB 以内的 PNG / JPEG 图片");
    const result = await authorizedJSON("/api/home/assets", {
      method: "POST",
      rawBody: file,
      contentType: file.type,
    });
    if (!result.ok) throw Error("图片格式错误或超过 2048 像素");
    obj[key] = (result.data as { path: string }).path;
    localPreviews.value[obj[key]] = URL.createObjectURL(file);
  } catch (e) {
    uploadError.value = (e as Error).message;
  } finally {
    input.value = "";
  }
}

const preview = ref(false);
const previewConfig = ref<HomeConfig>();
let previewAssets: string[] = [];
function clearPreview() {
  for (const url of previewAssets) URL.revokeObjectURL(url);
  previewAssets = [];
  previewConfig.value = undefined;
  preview.value = false;
}
async function togglePreview() {
  if (preview.value) {
    clearPreview();
    return;
  }
  if (!config.value) return;
  try {
    const value = structuredClone(toRaw(config.value));
    const urls = new Map<string, string>();
    const slots = [
      { item: value, key: "logo_light" },
      { item: value, key: "logo_dark" },
      ...value.brand.contacts.flatMap((item) => [
        { item, key: "logo" },
        { item, key: "qr_image" },
      ]),
    ];
    for (const slot of slots) {
      const item = slot.item as unknown as Record<string, string>;
      const path = item[slot.key];
      if (path.startsWith("/content-assets/")) {
        if (!urls.has(path)) {
          const result = await authorizedJSON(
            "/api/home/assets/" + path.split("/").pop(),
            { responseType: "blob" },
          );
          if (!result.ok) throw Error("预览图片暂不可用");
          const url = URL.createObjectURL(result.data as Blob);
          urls.set(path, url);
          previewAssets.push(url);
        }
        item[slot.key] = urls.get(path)!;
      }
    }
    previewConfig.value = value;
    preview.value = true;
  } catch (e) {
    clearPreview();
    error.value = (e as Error).message;
  }
}

async function request(path: string, method = "GET", body?: unknown) {
  const result = admin
    ? await authorizedJSON(path, { method, body })
    : await fetch(path, {
        credentials: "omit",
        signal: AbortSignal.timeout?.(15000),
      }).then(async (response) => ({
        ok: response.ok,
        status: response.status,
        data: await response.json(),
      }));
  if (!result.ok) {
    if (result.status === 401) throw Error("登录已过期，请从主站重新打开。");
    if (result.status === 403) throw Error("此编辑器仅限管理员。");
    if (result.status === 409)
      throw Error("内容已被另一位管理员修改，请重新载入后再编辑。");
    throw Error("操作失败，请检查内容格式或稍后重试。");
  }
  return result.data;
}

async function load() {
  error.value = "";
  const skeleton = document.getElementById("home-skeleton");
  if (skeleton) skeleton.hidden = false;
  try {
    const data = await request(admin ? "/api/home" : "/public/home");
    if (!admin) {
      const brand = data?.config?.brand;
      if (
        typeof brand?.hero_title !== "string" ||
        !brand.sections || !brand.announcement || !brand.pricing_table ||
        !Array.isArray(brand.contacts) || !data.main_origin
      ) throw Error("首页配置不可用");
    }
    config.value = data.config;
    saved.value = JSON.stringify(data.config);
    origin.value = data.main_origin;
    revision.value = data.revision;
    versions.value = data.versions || [];
    skeleton?.remove();
  } catch (e) {
    if (skeleton) skeleton.hidden = true;
    error.value = admin ? (e as Error).message : "首页暂时无法加载，请稍后重试。";
  }
}
async function change(action: string, id?: number) {
  busy.value = true;
  notice.value = "";
  error.value = "";
  try {
    const data = await request(`/api/home/${action}`, "POST", {
      revision: revision.value,
      config: action === "draft" ? config.value : undefined,
      version: id,
    });
    config.value = data.config;
    saved.value = JSON.stringify(data.config);
    revision.value = data.revision;
    versions.value = data.versions;
    notice.value =
      action === "publish"
        ? "已发布，公开首页已更新。"
        : action === "restore"
          ? "历史版本已恢复为草稿；预览确认后发布。"
          : "草稿已保存，公开首页未改变。";
    if (action === "restore") section.value = "basics";
  } catch (e) {
    error.value = (e as Error).message;
  } finally {
    busy.value = false;
  }
}
function locked() {
  if (admin) {
    clearPreview();
    config.value = undefined;
    error.value = "主站已退出，请重新登录后打开。";
  }
}
function beforeUnload(e: BeforeUnloadEvent) {
  if (dirty.value) {
    e.preventDefault();
    e.returnValue = "";
  }
}
onMounted(() => {
  window.addEventListener("sources:locked", locked);
  window.addEventListener("beforeunload", beforeUnload);
  void load();
});
onBeforeUnmount(() => {
  clearPreview();
  window.removeEventListener("sources:locked", locked);
  window.removeEventListener("beforeunload", beforeUnload);
});

function addFeature() {
  config.value?.brand.features.push({
    icon: "zap",
    title: "",
    description: "",
  });
}
function addContact() {
  config.value?.brand.contacts.push({
    name: "",
    account: "",
    logo: "",
    qr_image: "",
    url: "",
  });
}
function addHighlight() {
  config.value?.brand.highlights.push({ label: "" });
}
function addFooterGroup() {
  config.value?.brand.footer_groups.push({ title: "", links: [] });
}
function addFooterLink(i: number) {
  config.value?.brand.footer_groups[i].links.push({ label: "", url: "" });
}
function addPricingRow() {
  config.value?.brand.pricing_table.rows.push({
    model: "",
    spec: "",
    group: "",
    multiplier: "",
    input: "",
    output: "",
    official: "",
    discount: "",
  });
}
</script>
<template>
  <div
    v-if="admin"
    class="min-h-screen bg-slate-50 text-slate-900 dark:bg-dark-900 dark:text-slate-100"
  >
    <header
      class="sticky top-0 z-[60] border-b border-slate-200 bg-white/90 backdrop-blur dark:border-dark-700 dark:bg-dark-800/90"
    >
      <div class="mx-auto flex max-w-6xl flex-wrap items-center gap-3 px-5 py-3">
        <div class="mr-auto flex items-center gap-2">
          <h1 class="text-lg font-bold">首页内容管理</h1>
          <span
            v-if="config"
            class="badge"
            :class="dirty ? 'badge-warning' : 'badge-success'"
            >{{ dirty ? "未保存" : "已保存" }}</span
          >
        </div>
        <button
          class="btn btn-secondary btn-sm"
          :disabled="!config"
          @click="togglePreview"
        >
          {{ preview ? "返回编辑" : "预览草稿" }}
        </button>
        <button
          class="btn btn-ghost btn-sm"
          :disabled="busy || !config || !dirty"
          @click="change('draft')"
        >
          保存草稿
        </button>
        <button
          class="btn btn-primary btn-sm"
          :disabled="busy || !config || dirty"
          @click="change('publish')"
        >
          发布已保存草稿
        </button>
      </div>
    </header>

    <div class="mx-auto max-w-6xl space-y-2 px-5 pt-4">
      <p
        v-if="error"
        role="alert"
        class="rounded-lg bg-red-50 px-4 py-2 text-sm text-red-700 dark:bg-red-950/40 dark:text-red-300"
      >
        {{ error }}
      </p>
      <p
        v-if="uploadError"
        role="alert"
        class="rounded-lg bg-red-50 px-4 py-2 text-sm text-red-700 dark:bg-red-950/40 dark:text-red-300"
      >
        {{ uploadError }}
      </p>
      <p
        v-if="notice"
        role="status"
        class="rounded-lg bg-green-50 px-4 py-2 text-sm text-green-700 dark:bg-green-950/40 dark:text-green-300"
      >
        {{ notice }}
      </p>
      <p
        v-if="dirty"
        role="status"
        class="rounded-lg bg-amber-50 px-4 py-2 text-sm text-amber-700 dark:bg-amber-950/40 dark:text-amber-300"
      >
        有未保存修改，请先“保存草稿”再“发布”。
      </p>
    </div>

    <div
      v-if="config && !preview"
      class="mx-auto grid max-w-6xl gap-6 px-5 py-6 md:grid-cols-[13rem_1fr]"
    >
      <nav class="md:sticky md:top-20 md:self-start">
        <ul class="space-y-1">
          <li v-for="n in nav" :key="n.id">
            <button
              type="button"
              class="w-full rounded-lg px-3 py-2 text-left text-sm transition-colors"
              :class="
                section === n.id
                  ? 'bg-primary-600 text-white shadow-sm'
                  : 'text-slate-600 hover:bg-slate-100 dark:text-slate-300 dark:hover:bg-dark-700'
              "
              @click="section = n.id"
            >
              <span class="font-medium">{{ n.label }}</span>
              <span
                class="mt-0.5 block text-xs"
                :class="
                  section === n.id ? 'text-white/80' : 'text-slate-400'
                "
                >{{ n.hint }}</span
              >
            </button>
          </li>
        </ul>
      </nav>

      <div class="min-w-0 space-y-6">
<!-- 基础信息 -->
        <section v-show="section === 'basics'" class="card space-y-5 p-5">
          <header>
            <h2 class="text-base font-semibold">基础信息</h2>
            <p class="text-xs text-slate-500">
              站点名称、Logo、导航链接与首页各区域的显示开关。
            </p>
          </header>
          <div class="grid gap-4 sm:grid-cols-2">
            <label class="block">
              <span class="input-label"
                >站点名称
                <span v-if="missing.site_name" class="text-red-500"
                  >· 必填</span
                ></span
              >
              <input
                v-model="config!.site_name"
                class="input"
                :class="{ 'input-error': missing.site_name }"
                aria-label="站点名称"
              />
            </label>
            <label class="block">
              <span class="input-label">文档地址</span>
              <input
                v-model="config!.doc_url"
                class="input"
                aria-label="文档地址"
              />
            </label>
            <label class="block">
              <span class="input-label">服务状态地址</span>
              <input
                v-model="config!.status_url"
                class="input"
                placeholder="/monitor"
                aria-label="服务状态地址"
              />
              <span class="input-hint">支持站内路径、页内锚点或 HTTPS 地址；留空跳转首页服务区域。</span>
            </label>
            <label class="block">
              <span class="input-label">站内福利中心路径</span>
              <input
                v-model="config!.welfare_path"
                class="input"
                aria-label="站内福利中心路径"
              />
            </label>
          </div>
          <div class="grid gap-4 sm:grid-cols-2">
            <div
              v-for="slot in [
                { key: 'logo_light', label: '浅色 Logo' },
                { key: 'logo_dark', label: '深色 Logo' },
              ]"
              :key="slot.key"
              class="rounded-lg border border-slate-200 p-3 dark:border-dark-700"
            >
              <span class="input-label">{{ slot.label }}</span>
              <div class="mt-1 flex items-center gap-3">
                <img
                  v-if="previewSrc((config as any)[slot.key])"
                  :src="previewSrc((config as any)[slot.key])"
                  class="h-10 w-10 rounded bg-slate-100 object-contain dark:bg-dark-700"
                  alt=""
                />
                <code class="min-w-0 flex-1 truncate text-xs text-slate-500">{{
                  (config as any)[slot.key] || "未设置"
                }}</code>
                <input
                  type="file"
                  accept="image/png,image/jpeg"
                  class="text-xs"
                  :aria-label="`上传${slot.label}`"
                  @change="
                    upload($event, config as any, slot.key)
                  "
                />
              </div>
            </div>
          </div>
          <div
            class="rounded-lg border border-slate-200 p-4 dark:border-dark-700"
          >
            <h3 class="mb-3 text-sm font-semibold">显示区域</h3>
            <div class="space-y-3">
              <label
                v-for="s in [
                  { key: 'features', label: '功能卡片区' },
                  { key: 'pricing', label: '价格区' },
                  { key: 'contacts', label: '联系方式区' },
                ]"
                :key="s.key"
                class="flex items-center justify-between"
              >
                <span class="text-sm">{{ s.label }}</span>
                <Toggle v-model="(config!.brand.sections as any)[s.key]" />
              </label>
            </div>
          </div>
          <div
            class="rounded-lg border border-slate-200 p-4 dark:border-dark-700"
          >
            <div class="mb-3 flex items-center justify-between">
              <h3 class="text-sm font-semibold">顶部公告</h3>
              <Toggle v-model="config!.brand.announcement.enabled" />
            </div>
            <input
              v-model="config!.brand.announcement.text"
              class="input"
              aria-label="公告正文"
              placeholder="公告正文"
            />
          </div>
        </section>

        <!-- 首屏 -->
        <section v-show="section === 'hero'" class="card space-y-5 p-5">
          <header>
            <h2 class="text-base font-semibold">首屏</h2>
            <p class="text-xs text-slate-500">
              主副标题、行动按钮与滚动亮点（导航与背景本轮不改）。
            </p>
          </header>
          <label class="block">
            <span class="input-label">首屏提示徽标</span>
            <input
              v-model="config!.brand.hero_badge"
              class="input"
              aria-label="首屏提示徽标"
            />
          </label>
          <label class="block">
            <span class="input-label"
              >主标题
              <span v-if="missing.hero_title" class="text-red-500"
                >· 必填</span
              ></span
            >
            <input
              v-model="config!.brand.hero_title"
              class="input"
              :class="{ 'input-error': missing.hero_title }"
              aria-label="主标题"
            />
          </label>
          <label class="block">
            <span class="input-label">副标题</span>
            <textarea
              v-model="config!.brand.hero_subtitle"
              class="input"
              rows="2"
              aria-label="副标题"
            />
          </label>
          <div class="grid gap-4 sm:grid-cols-2">
            <label class="block">
              <span class="input-label"
                >主按钮文案
                <span v-if="missing.primary_cta_label" class="text-red-500"
                  >· 必填</span
                ></span
              >
              <input
                v-model="config!.brand.primary_cta_label"
                class="input"
                :class="{ 'input-error': missing.primary_cta_label }"
                aria-label="主按钮文案"
              />
            </label>
            <label class="block">
              <span class="input-label"
                >主按钮链接
                <span v-if="missing.primary_cta_url" class="text-red-500"
                  >· 必填</span
                ></span
              >
              <input
                v-model="config!.brand.primary_cta_url"
                class="input"
                :class="{ 'input-error': missing.primary_cta_url }"
                aria-label="主按钮链接"
              />
            </label>
            <label class="block">
              <span class="input-label">次按钮文案</span>
              <input
                v-model="config!.brand.secondary_cta_label"
                class="input"
                aria-label="次按钮文案"
              />
            </label>
            <label class="block">
              <span class="input-label">次按钮链接</span>
              <input
                v-model="config!.brand.secondary_cta_url"
                class="input"
                aria-label="次按钮链接"
              />
            </label>
          </div>
          <div
            class="rounded-lg border border-slate-200 p-4 dark:border-dark-700"
          >
            <div class="mb-3 flex items-center justify-between">
              <h3 class="text-sm font-semibold">
                滚动亮点
                <span class="badge badge-gray">{{
                  config!.brand.highlights.length
                }}</span>
              </h3>
              <button
                type="button"
                class="btn btn-ghost btn-sm"
                @click="addHighlight"
              >
                添加一项
              </button>
            </div>
            <div class="space-y-2">
              <div
                v-for="(h, i) in config!.brand.highlights"
                :key="i"
                class="flex items-center gap-2"
              >
                <input
                  v-model="h.label"
                  class="input"
                  :aria-label="`亮点${i + 1}`"
                />
                <button
                  type="button"
                  class="btn btn-ghost btn-sm text-red-600"
                  @click="config!.brand.highlights.splice(i, 1)"
                >
                  移除
                </button>
              </div>
            </div>
          </div>
        </section>
<!-- 功能卡片 -->
        <section v-show="section === 'features'" class="card space-y-4 p-5">
          <header class="flex items-start justify-between">
            <div>
              <h2 class="text-base font-semibold">
                功能卡片
                <span class="badge badge-primary">{{
                  config!.brand.features.length
                }}</span>
              </h2>
              <p class="text-xs text-slate-500">
                首页 4 张能力卡；拖动左侧手柄排序。
              </p>
            </div>
            <button
              type="button"
              class="btn btn-secondary btn-sm"
              @click="addFeature"
            >
              添加卡片
            </button>
          </header>
          <VueDraggable
            v-model="config!.brand.features"
            :animation="150"
            handle=".drag-handle"
            class="space-y-3"
          >
            <div
              v-for="(f, i) in config!.brand.features"
              :key="i"
              class="flex gap-3 rounded-lg border border-slate-200 p-3 dark:border-dark-700"
            >
              <button
                type="button"
                class="drag-handle mt-1 cursor-grab text-slate-400 hover:text-slate-600 active:cursor-grabbing"
                aria-label="拖动排序"
              >
                ⠿
              </button>
              <div class="min-w-0 flex-1 space-y-2">
                <div class="grid gap-2 sm:grid-cols-[8rem_1fr]">
                  <label class="block">
                    <span class="input-label">图标</span>
                    <select
                      v-model="f.icon"
                      class="input"
                      :aria-label="`卡片${i + 1}图标`"
                    >
                      <option v-for="ic in featureIcons" :key="ic" :value="ic">
                        {{ ic }}
                      </option>
                    </select>
                  </label>
                  <label class="block">
                    <span class="input-label">标题</span>
                    <input
                      v-model="f.title"
                      class="input"
                      :aria-label="`卡片${i + 1}标题`"
                    />
                  </label>
                </div>
                <label class="block">
                  <span class="input-label">说明</span>
                  <textarea
                    v-model="f.description"
                    class="input"
                    rows="2"
                    :aria-label="`卡片${i + 1}说明`"
                  />
                </label>
              </div>
              <button
                type="button"
                class="btn btn-ghost btn-sm self-start text-red-600"
                @click="config!.brand.features.splice(i, 1)"
              >
                移除
              </button>
            </div>
          </VueDraggable>
        </section>

        <!-- 联系方式 -->
        <section v-show="section === 'contacts'" class="card space-y-4 p-5">
          <header class="flex items-start justify-between">
            <div>
              <h2 class="text-base font-semibold">
                联系方式
                <span class="badge badge-primary">{{
                  config!.brand.contacts.length
                }}</span>
              </h2>
              <p class="text-xs text-slate-500">
                客服入口与二维码；拖动手柄排序，图片支持 2MB 内 PNG/JPEG。
              </p>
            </div>
            <button
              type="button"
              class="btn btn-secondary btn-sm"
              @click="addContact"
            >
              添加联系方式
            </button>
          </header>
          <VueDraggable
            v-model="config!.brand.contacts"
            :animation="150"
            handle=".drag-handle"
            class="space-y-3"
          >
            <div
              v-for="(c, i) in config!.brand.contacts"
              :key="i"
              class="flex gap-3 rounded-lg border border-slate-200 p-3 dark:border-dark-700"
            >
              <button
                type="button"
                class="drag-handle mt-1 cursor-grab text-slate-400 hover:text-slate-600 active:cursor-grabbing"
                aria-label="拖动排序"
              >
                ⠿
              </button>
              <div class="min-w-0 flex-1 space-y-2">
                <div class="grid gap-2 sm:grid-cols-3">
                  <input
                    v-model="c.name"
                    class="input"
                    placeholder="名称"
                    :aria-label="`联系方式${i + 1}名称`"
                  />
                  <input
                    v-model="c.account"
                    class="input"
                    placeholder="联系账号"
                    :aria-label="`联系方式${i + 1}账号`"
                  />
                  <input
                    v-model="c.url"
                    class="input"
                    placeholder="链接"
                    :aria-label="`联系方式${i + 1}链接`"
                  />
                </div>
                <div class="grid gap-2 sm:grid-cols-2">
                  <div
                    v-for="slot in [
                      { key: 'logo', label: '图标' },
                      { key: 'qr_image', label: '二维码图片' },
                    ]"
                    :key="slot.key"
                    class="flex items-center gap-2 rounded border border-slate-200 p-2 dark:border-dark-700"
                  >
                    <img
                      v-if="previewSrc((c as any)[slot.key])"
                      :src="previewSrc((c as any)[slot.key])"
                      class="h-9 w-9 rounded bg-slate-100 object-contain dark:bg-dark-700"
                      alt=""
                    />
                    <div class="min-w-0 flex-1">
                      <span class="input-label">{{ slot.label }}</span>
                      <code class="block truncate text-xs text-slate-500">{{
                        (c as any)[slot.key] || "未设置"
                      }}</code>
                    </div>
                    <input
                      type="file"
                      accept="image/png,image/jpeg"
                      class="w-24 text-xs"
                      :aria-label="`联系方式${i + 1}上传${slot.label}`"
                      @change="upload($event, c as any, slot.key)"
                    />
                  </div>
                </div>
              </div>
              <button
                type="button"
                class="btn btn-ghost btn-sm self-start text-red-600"
                @click="config!.brand.contacts.splice(i, 1)"
              >
                移除
              </button>
            </div>
          </VueDraggable>
        </section>
<!-- 价格区 -->
        <section v-show="section === 'pricing'" class="card space-y-4 p-5">
          <header class="flex items-start justify-between">
            <div>
              <h2 class="text-base font-semibold">价格区</h2>
              <p class="text-xs text-slate-500">
                首页载入时从公开模型广场获取价格，广场报价无需在此维护。
              </p>
            </div>
            <label class="flex items-center gap-2 text-sm">
              显示价格区<Toggle v-model="config!.brand.sections.pricing" />
            </label>
          </header>
          <p
            class="rounded-lg bg-slate-50 px-4 py-3 text-sm text-slate-600 dark:bg-dark-700/50 dark:text-slate-300"
          >
            首页按模型展示报价，访客可按分组筛选。
            广场接口不可用或未返回分组时，首页会显示下方的「备用价格表」。
          </p>
          <details
            class="rounded-lg border border-slate-200 dark:border-dark-700"
          >
            <summary
              class="cursor-pointer select-none px-4 py-3 text-sm font-semibold"
            >
              备用价格表
              <span class="badge badge-gray">{{
                config!.brand.pricing_table.rows.length
              }}</span>
              <span class="ml-1 font-normal text-slate-400"
                >仅在广场数据不可用时展示</span
              >
            </summary>
            <div class="space-y-3 border-t border-slate-200 p-4 dark:border-dark-700">
              <label class="block">
                <span class="input-label">表头（逗号分隔）</span>
                <input
                  :value="config!.brand.pricing_table.headings.join(', ')"
                  class="input"
                  aria-label="价格表头"
                  @input="
                    config!.brand.pricing_table.headings = (
                      $event.target as HTMLInputElement
                    ).value
                      .split(',')
                      .map((s) => s.trim())
                      .filter(Boolean)
                  "
                />
              </label>
              <div class="flex items-center justify-between">
                <span class="input-label">价格行</span>
                <button
                  type="button"
                  class="btn btn-ghost btn-sm"
                  @click="addPricingRow"
                >
                  添加行
                </button>
              </div>
              <div class="table-container">
                <table class="table">
                  <thead>
                    <tr>
                      <th>模型</th>
                      <th>规格</th>
                      <th>分组</th>
                      <th>倍率</th>
                      <th>输入</th>
                      <th>输出</th>
                      <th>对比价</th>
                      <th>折扣</th>
                      <th></th>
                    </tr>
                  </thead>
                  <tbody>
                    <tr
                      v-for="(r, i) in config!.brand.pricing_table.rows"
                      :key="i"
                    >
                      <td><input v-model="r.model" class="input" aria-label="模型" /></td>
                      <td><input v-model="r.spec" class="input" aria-label="规格" /></td>
                      <td><input v-model="r.group" class="input" aria-label="分组" /></td>
                      <td><input v-model="r.multiplier" class="input" aria-label="倍率" /></td>
                      <td><input v-model="r.input" class="input" aria-label="输入" /></td>
                      <td><input v-model="r.output" class="input" aria-label="输出" /></td>
                      <td><input v-model="r.official" class="input" aria-label="对比价" /></td>
                      <td><input v-model="r.discount" class="input" aria-label="折扣" /></td>
                      <td>
                        <button
                          type="button"
                          class="btn btn-ghost btn-sm text-red-600"
                          @click="config!.brand.pricing_table.rows.splice(i, 1)"
                        >
                          移除
                        </button>
                      </td>
                    </tr>
                  </tbody>
                </table>
              </div>
            </div>
          </details>
        </section>

        <!-- 页脚 -->
        <section v-show="section === 'footer'" class="card space-y-4 p-5">
          <header class="flex items-start justify-between">
            <div>
              <h2 class="text-base font-semibold">
                页脚
                <span class="badge badge-primary">{{
                  config!.brand.footer_groups.length
                }}</span>
              </h2>
              <p class="text-xs text-slate-500">
                页脚分组；每个分组内的链接可拖动排序。
              </p>
            </div>
            <button
              type="button"
              class="btn btn-secondary btn-sm"
              @click="addFooterGroup"
            >
              添加分组
            </button>
          </header>
          <div
            v-for="(g, gi) in config!.brand.footer_groups"
            :key="gi"
            class="space-y-3 rounded-lg border border-slate-200 p-3 dark:border-dark-700"
          >
            <div class="flex items-center gap-2">
              <input
                v-model="g.title"
                class="input flex-1"
                placeholder="分组标题"
                :aria-label="`页脚分组${gi + 1}标题`"
              />
              <button
                type="button"
                class="btn btn-ghost btn-sm"
                @click="addFooterLink(gi)"
              >
                添加链接
              </button>
              <button
                type="button"
                class="btn btn-ghost btn-sm text-red-600"
                @click="config!.brand.footer_groups.splice(gi, 1)"
              >
                移除分组
              </button>
            </div>
            <VueDraggable
              v-model="g.links"
              :animation="150"
              handle=".drag-handle"
              class="space-y-2"
            >
              <div
                v-for="(l, li) in g.links"
                :key="li"
                class="flex items-center gap-2"
              >
                <button
                  type="button"
                  class="drag-handle cursor-grab text-slate-400 hover:text-slate-600 active:cursor-grabbing"
                  aria-label="拖动排序"
                >
                  ⠿
                </button>
                <input
                  v-model="l.label"
                  class="input"
                  placeholder="文案"
                  :aria-label="`分组${gi + 1}链接${li + 1}文案`"
                />
                <input
                  v-model="l.url"
                  class="input"
                  placeholder="链接"
                  :aria-label="`分组${gi + 1}链接${li + 1}地址`"
                />
                <button
                  type="button"
                  class="btn btn-ghost btn-sm text-red-600"
                  @click="g.links.splice(li, 1)"
                >
                  移除
                </button>
              </div>
            </VueDraggable>
          </div>
        </section>

        <!-- 发布历史 -->
        <section v-show="section === 'history'" class="card space-y-3 p-5">
          <header>
            <h2 class="text-base font-semibold">
              发布历史
              <span class="badge badge-gray">{{ versions.length }}</span>
            </h2>
            <p class="text-xs text-slate-500">
              恢复会先生成草稿，预览确认后再发布，不直接改公开首页。
            </p>
          </header>
          <div class="table-container">
            <table class="table">
              <thead>
                <tr>
                  <th>版本</th>
                  <th>发布时间</th>
                  <th></th>
                </tr>
              </thead>
              <tbody>
                <tr v-for="v in versions" :key="v.id">
                  <td>#{{ v.id }}</td>
                  <td>
                    {{
                      v.published_by
                        ? v.published_at + " · 管理员 " + v.published_by
                        : "初始导入内容"
                    }}
                  </td>
                  <td>
                    <button
                      type="button"
                      class="btn btn-ghost btn-sm"
                      :disabled="busy"
                      @click="change('restore', v.id)"
                    >
                      恢复为草稿
                    </button>
                  </td>
                </tr>
              </tbody>
            </table>
          </div>
        </section>
      </div>
    </div>

    <div v-if="preview && previewConfig" class="relative mt-16">
      <Home :key="revision" :config="previewConfig" :main-origin="origin" />
    </div>
  </div>
  <Home v-else-if="config" class="home-ready" :config="config" :main-origin="origin" />
  <div v-else-if="error" role="alert" class="home-surface home-failure">
    {{ error }}
    <button type="button" class="home-retry" @click="load">重试</button>
  </div>
  <!-- 等待公开配置期间保留 index.html 的首屏，避免挂载时重绘。 -->
</template>
