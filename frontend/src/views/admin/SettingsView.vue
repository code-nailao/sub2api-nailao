<template>
  <AppLayout>
    <div class="mx-auto max-w-6xl space-y-6">
      <!-- Loading State -->
      <div v-if="loading" class="flex items-center justify-center py-12">
        <div
          class="h-8 w-8 animate-spin rounded-full border-b-2 border-primary-600"
        ></div>
      </div>
      <SettingsLoadError v-else-if="!snapshot" @retry="loadSettings" />
      <!-- Settings Form -->
      <form v-else @submit.self.prevent="saveSettings" class="space-y-6" novalidate>
        <!-- Tab Navigation -->
        <div class="settings-tabs-shell">
          <nav
            ref="tabScroll"
            class="settings-tabs-scroll"
            role="tablist"
            @scroll.passive="updateTabEdges"
            :aria-label="t('admin.settings.title')"
          >
            <div ref="tabList" class="settings-tabs">
              <button
                v-for="tab in settingsTabs"
                :key="tab.key"
                :id="`settings-tab-${tab.key}`"
                type="button"
                role="tab"
                :aria-controls="`settings-panel-${tab.key}`"
                :aria-selected="activeTab === tab.key"
                :tabindex="activeTab === tab.key ? 0 : -1"
                :class="[
                  'settings-tab',
                  activeTab === tab.key && 'settings-tab-active',
                ]"
                @click="selectSettingsTab(tab.key)"
                @keydown="handleSettingsTabKeydown($event, tab.key)"
              >
                <span class="settings-tab-icon">
                  <Icon :name="tab.icon" size="sm" />
                </span>
                <span class="settings-tab-label">{{
                  t(`admin.settings.tabs.${tab.key}`)
                }}</span>
              </button>
            </div>
          </nav>
          <button
            v-for="side in (['left', 'right'] as const)"
            v-show="tabEdges[side]"
            :key="side"
            type="button"
            tabindex="-1"
            :class="['settings-tab-scroll-button', `scroll-${side}`]"
            :aria-label="side === 'left' ? localText('向左滚动设置页签', 'Scroll settings tabs left') : localText('向右滚动设置页签', 'Scroll settings tabs right')"
            @click="scrollTabs(side)"
          >
            <Icon :name="side === 'left' ? 'chevronLeft' : 'chevronRight'" size="sm" />
          </button>
        </div>

        <div
          :id="`settings-panel-${activeTab}`"
          role="tabpanel"
          class="space-y-6"
          :aria-labelledby="`settings-tab-${activeTab}`"
          :inert="savingTab === activeTab"
        >
          <SettingsLoadError v-if="failedPanel === activeTab" @retry="loadPanel(activeTab)" />
          <p v-else-if="!panels[activeTab]" class="py-12 text-center text-sm text-muted" role="status">
            {{ t("common.loading") }}
          </p>
          <KeepAlive>
            <component v-if="panels[activeTab]" :is="panels[activeTab]" :key="activeTab" ref="panel" />
          </KeepAlive>
        </div>

        <div v-show="activeTab !== 'backup'" class="settings-save-dock">
          <UButton
            type="submit"
            class="px-4"
            :disabled="saving || !panel?.save"
          >
            <span v-if="saving" class="h-4 w-4 animate-spin rounded-full border-2 border-current border-t-transparent" />
            {{ saving ? t("admin.settings.saving") : t("admin.settings.saveSettings") }}
          </UButton>
        </div>
      </form>

      <!-- 关闭 step-up 开关等敏感保存操作触发的 TOTP 二次验证 -->
      <TotpStepUpDialog :controller="settingsStepUp" />
    </div>
  </AppLayout>
</template>

<script setup lang="ts">
import {
  computed, onMounted, reactive, ref, shallowReactive, shallowRef, watch, type Component,
} from "vue";
import { useResizeObserver } from "@vueuse/core";
import UButton from "@nuxt/ui/components/Button.vue";
import AppLayout from "@/components/layout/AppLayout.vue";
import Icon from "@/components/icons/Icon.vue";
import TotpStepUpDialog from "@/components/auth/TotpStepUpDialog.vue";
import GeneralTab from "./settings/GeneralTab.vue";
import SettingsLoadError from "./settings/SettingsLoadError.vue";
import { createSettingsPage, useSettingsText, type SettingsPanel } from "./settings/useSettingsPage";

const { t, localText } = useSettingsText();
const { snapshot, loading, savingTab, loadSettings, savePanel, settingsStepUp } = createSettingsPage();
const panel = shallowRef<SettingsPanel>();
const saving = computed(() => !!savingTab.value);
const loaders = {
  appearance: () => import("./settings/AppearanceTab.vue"),
  agreement: () => import("./settings/AgreementTab.vue"),
  features: () => import("./settings/FeaturesTab.vue"),
  security: () => import("./settings/SecurityTab.vue"),
  users: () => import("./settings/UsersTab.vue"),
  gateway: () => import("./settings/GatewayTab.vue"),
  payment: () => import("./settings/PaymentTab.vue"),
  email: () => import("./settings/EmailTab.vue"),
  backup: () => import("./BackupView.vue"),
};
type SettingsTab = "general" | keyof typeof loaders;
const panels = shallowReactive<Partial<Record<SettingsTab, Component>>>({ general: GeneralTab });
const failedPanel = ref<SettingsTab>();
const pending = new Set<SettingsTab>();

const activeTab = ref<SettingsTab>(
  new URLSearchParams(window.location.search).get("tab") === "appearance" ? "appearance" : "general",
);

// Resolve the module first. A cached async wrapper can still mount its child
// after deactivation and start requests for a tab the user already left.
async function loadPanel(tab: SettingsTab) {
  if (tab === "general" || panels[tab] || pending.has(tab)) return;
  pending.add(tab);
  failedPanel.value = undefined;
  try {
    panels[tab] = (await loaders[tab]()).default;
  } catch {
    if (activeTab.value === tab) failedPanel.value = tab;
  } finally {
    pending.delete(tab);
  }
}
watch(activeTab, loadPanel, { immediate: true });

const settingsTabs = [
  { key: "general", icon: "home" },
  { key: "appearance", icon: "monitor" },
  { key: "agreement", icon: "document" },
  { key: "features", icon: "bolt" },
  { key: "security", icon: "shield" },
  { key: "users", icon: "user" },
  { key: "gateway", icon: "server" },
  { key: "payment", icon: "creditCard" },
  { key: "email", icon: "mail" },
  { key: "backup", icon: "database" },
] as const;

const settingsTabKeyboardActions = {
  ArrowLeft: -1,
  ArrowUp: -1,
  ArrowRight: 1,
  ArrowDown: 1,
  Home: "first",
  End: "last",
} as const;

const tabScroll = ref<HTMLElement | null>(null);
const tabList = ref<HTMLElement | null>(null);
const tabEdges = reactive({ left: false, right: false });

function updateTabEdges(): void {
  const nav = tabScroll.value;
  if (!nav) return;
  tabEdges.left = nav.scrollLeft > 1;
  tabEdges.right = nav.scrollWidth - nav.clientWidth - nav.scrollLeft > 1;
}

function scrollTabs(side: "left" | "right"): void {
  const nav = tabScroll.value;
  if (!nav) return;
  nav.scrollLeft += (side === "left" ? -1 : 1) * nav.clientWidth * 0.6;
}

function revealSettingsTab(focus = false): void {
  const nav = tabScroll.value;
  const tab = nav?.querySelector<HTMLElement>(`#settings-tab-${activeTab.value}`);
  if (!nav || !tab) return;
  // Move only the horizontal strip, leaving the sticky header and page in place.
  if (focus) tab.focus({ preventScroll: true });
  const inset = parseFloat(getComputedStyle(nav).scrollPaddingLeft) || 0;
  const left = tab.offsetLeft - inset;
  const right = tab.offsetLeft + tab.offsetWidth + inset - nav.clientWidth;
  if (left < nav.scrollLeft) nav.scrollLeft = Math.max(0, left);
  else if (right > nav.scrollLeft) nav.scrollLeft = Math.min(nav.scrollWidth - nav.clientWidth, right);
  updateTabEdges();
}

useResizeObserver([tabScroll, tabList], () => revealSettingsTab());

function selectSettingsTab(tab: SettingsTab, focus = false): void {
  activeTab.value = tab;
  revealSettingsTab(focus);
}

function handleSettingsTabKeydown(event: KeyboardEvent, tab: SettingsTab): void {
  const action =
    settingsTabKeyboardActions[
      event.key as keyof typeof settingsTabKeyboardActions
    ];
  if (action === undefined) {
    return;
  }

  event.preventDefault();
  const currentIndex = settingsTabs.findIndex((item) => item.key === tab);
  let nextIndex = currentIndex < 0 ? 0 : currentIndex;

  if (action === "first") {
    nextIndex = 0;
  } else if (action === "last") {
    nextIndex = settingsTabs.length - 1;
  } else {
    nextIndex =
      (nextIndex + action + settingsTabs.length) % settingsTabs.length;
  }

  const nextTab = settingsTabs[nextIndex]?.key;
  if (!nextTab) {
    return;
  }

  selectSettingsTab(nextTab, true);
}

async function saveSettings() {
  if (activeTab.value === "backup" || !panels[activeTab.value] || !panel.value) return;
  await savePanel(activeTab.value, panel.value);
}

// Keep programmatic edits and form submission on the same active draft.
defineExpose({ activeTab, form: computed(() => panel.value?.form), saveSettings });
onMounted(loadSettings);
</script>

<style scoped>
/* Allow upload and remove actions to wrap beside the preview. */
:deep(.settings-upload .flex-1 > .flex) {
  flex-wrap: wrap;
}

/* ============ 系统设置 Tab 导航 ============ */
.settings-tabs-shell,
.settings-save-dock {
  @apply sticky z-20 border p-1.5 shadow-glass-sm;
  border-color: var(--console-line);
  background: var(--console-surface);
}

.settings-tabs-shell {
  @apply -mx-1 rounded-2xl;
  --tab-edge: 3rem;
  top: 4.75rem;
}

.settings-tabs-scroll {
  @apply relative overflow-x-auto;
  scroll-padding-inline: var(--tab-edge);
  scrollbar-width: none;
}

.settings-tabs-scroll::-webkit-scrollbar {
  display: none;
}

.settings-tabs {
  @apply flex w-max min-w-full items-center gap-1;
}

.settings-tab {
  @apply relative flex h-10 grow shrink-0 items-center justify-center gap-1.5 whitespace-nowrap rounded-xl border border-transparent px-3 text-sm font-medium transition-colors md:px-2 md:text-[13px];
  color: var(--console-text);
}

.settings-tab:not(.settings-tab-active):is(:hover, :focus-visible) {
  background: var(--console-hover);
  color: var(--console-strong);
}

.settings-tabs .settings-tab:focus-visible {
  outline: 2px solid var(--console-active-icon);
  outline-offset: -2px;
}

.settings-tab-active {
  background: var(--console-selected);
  color: var(--console-strong);
}

.settings-tab-active::after {
  @apply absolute inset-x-3 bottom-1 h-0.5 rounded-full;
  content: "";
  background: var(--console-active-icon);
}

.settings-tab-icon {
  @apply flex h-7 w-7 shrink-0 items-center justify-center md:h-6 md:w-6;
  color: var(--console-muted);
}

.settings-tab-active .settings-tab-icon {
  color: var(--console-active-icon);
}

.settings-tab-label {
  @apply leading-none;
}

.settings-tab-scroll-button {
  @apply absolute top-1.5 flex h-10 items-center;
  width: var(--tab-edge);
  color: var(--console-text);
  background: linear-gradient(var(--fade-direction), var(--console-surface) 65%, transparent);
}

.scroll-left {
  @apply left-1.5;
  --fade-direction: to right;
}

.scroll-right {
  @apply right-1.5 justify-end;
  --fade-direction: to left;
}

.settings-tab-scroll-button svg {
  @apply h-8 w-8 rounded-lg border p-1.5;
  border-color: var(--console-line);
  background: var(--console-soft);
}

.settings-tab-scroll-button:hover svg {
  color: var(--console-strong);
  background: var(--console-hover);
}

.settings-save-dock {
  @apply bottom-3 ml-auto flex w-fit items-center;
  border-radius: min(calc(2 * var(--console-radius-card)), calc(var(--console-radius-action) + .375rem));
}
</style>
