<template>
  <SiteAppearance
    v-model:color="form.console_theme_color"
    v-model:neutral="form.console_theme_neutral"
    v-model:mode="form.console_theme_mode"
    v-model:customizable="form.console_theme_customizable"
    v-model:radius="form.console_corner_radius"
  />
  <SidebarOrderEditor
    v-model:user-order="form.user_sidebar_order"
    v-model:admin-order="form.admin_sidebar_order"
    v-model:billing-order="form.billing_menu_order"
    :custom-menu-items="form.custom_menu_items"
  />

  <!-- Custom Menu Items -->
  <div class="card">
    <div
      class="border-b border-gray-100 px-6 py-4 dark:border-dark-700"
    >
      <h2 class="text-lg font-semibold text-gray-900 dark:text-white">
        {{ t("admin.settings.customMenu.title") }}
      </h2>
      <p class="mt-1 text-sm text-gray-500 dark:text-gray-400">
        {{ t("admin.settings.customMenu.description") }}
      </p>
    </div>
    <div class="space-y-4 p-6">
      <!-- Existing menu items -->
      <div
        v-for="(item, index) in form.custom_menu_items"
        :key="item.id || index"
        class="rounded-lg border border-gray-200 p-4 dark:border-dark-600"
      >
        <div class="mb-3 flex items-center justify-between">
          <span
            class="text-sm font-medium text-gray-700 dark:text-gray-300"
          >
            {{
              t("admin.settings.customMenu.itemLabel", { n: index + 1 })
            }}
          </span>
          <div class="flex items-center gap-2">
            <!-- Move up -->
            <button
              v-if="index > 0"
              type="button"
              class="rounded p-1 text-gray-400 hover:bg-gray-100 hover:text-gray-600 dark:hover:bg-dark-700"
              :title="t('admin.settings.customMenu.moveUp')"
              @click="moveMenuItem(index, -1)"
            >
              <svg
                class="h-4 w-4"
                fill="none"
                viewBox="0 0 24 24"
                stroke="currentColor"
                stroke-width="2"
              >
                <path
                  stroke-linecap="round"
                  stroke-linejoin="round"
                  d="M5 15l7-7 7 7"
                />
              </svg>
            </button>
            <!-- Move down -->
            <button
              v-if="index < form.custom_menu_items.length - 1"
              type="button"
              class="rounded p-1 text-gray-400 hover:bg-gray-100 hover:text-gray-600 dark:hover:bg-dark-700"
              :title="t('admin.settings.customMenu.moveDown')"
              @click="moveMenuItem(index, 1)"
            >
              <svg
                class="h-4 w-4"
                fill="none"
                viewBox="0 0 24 24"
                stroke="currentColor"
                stroke-width="2"
              >
                <path
                  stroke-linecap="round"
                  stroke-linejoin="round"
                  d="M19 9l-7 7-7-7"
                />
              </svg>
            </button>
            <!-- Delete -->
            <button
              type="button"
              class="rounded p-1 text-red-400 hover:bg-red-50 hover:text-red-600 dark:hover:bg-red-900/20"
              :title="t('admin.settings.customMenu.remove')"
              @click="removeMenuItem(index)"
            >
              <svg
                class="h-4 w-4"
                fill="none"
                viewBox="0 0 24 24"
                stroke="currentColor"
                stroke-width="2"
              >
                <path
                  stroke-linecap="round"
                  stroke-linejoin="round"
                  d="M19 7l-.867 12.142A2 2 0 0116.138 21H7.862a2 2 0 01-1.995-1.858L5 7m5 4v6m4-6v6m1-10V4a1 1 0 00-1-1h-4a1 1 0 00-1 1v3M4 7h16"
                />
              </svg>
            </button>
          </div>
        </div>

        <div class="grid grid-cols-1 gap-3 sm:grid-cols-2">
          <!-- Label -->
          <div>
            <label
              class="mb-1 block text-xs font-medium text-gray-600 dark:text-gray-400"
            >
              {{ t("admin.settings.customMenu.name") }}
            </label>
            <input
              v-model="item.label"
              type="text"
              class="input text-sm"
              :placeholder="
                t('admin.settings.customMenu.namePlaceholder')
              "
            />
          </div>

          <!-- Visibility -->
          <div>
            <label
              class="mb-1 block text-xs font-medium text-gray-600 dark:text-gray-400"
            >
              {{ t("admin.settings.customMenu.visibility") }}
            </label>
            <select v-model="item.visibility" class="input text-sm">
              <option value="user">
                {{ t("admin.settings.customMenu.visibilityUser") }}
              </option>
              <option value="admin">
                {{ t("admin.settings.customMenu.visibilityAdmin") }}
              </option>
            </select>
          </div>

          <!-- URL (full width) -->
          <div class="sm:col-span-2">
            <label
              class="mb-1 block text-xs font-medium text-gray-600 dark:text-gray-400"
            >
              {{ t("admin.settings.customMenu.url") }}
            </label>
            <input
              v-model="item.url"
              type="url"
              class="input font-mono text-sm"
              :placeholder="
                t('admin.settings.customMenu.urlPlaceholder')
              "
            />
          </div>

          <label class="flex items-center gap-2 sm:col-span-2">
            <input
              v-model="item.hide_open_button"
              type="checkbox"
              data-testid="custom-menu-hide-open-button"
            />
            <span class="text-sm text-gray-700 dark:text-gray-300">
              {{ t("admin.settings.customMenu.hideOpenButton") }}
            </span>
          </label>

          <!-- SVG Icon (full width) -->
          <div class="sm:col-span-2">
            <label
              class="mb-1 block text-xs font-medium text-gray-600 dark:text-gray-400"
            >
              {{ t("admin.settings.customMenu.iconSvg") }}
            </label>
            <ImageUpload
              class="settings-upload"
              :model-value="item.icon_svg"
              mode="svg"
              size="sm"
              :upload-label="t('admin.settings.customMenu.uploadSvg')"
              :remove-label="t('admin.settings.customMenu.removeSvg')"
              @update:model-value="(v: string) => (item.icon_svg = v)"
            />
          </div>
        </div>
      </div>

      <!-- Add button -->
      <button
        type="button"
        class="flex w-full items-center justify-center gap-2 rounded-lg border-2 border-dashed border-gray-300 py-3 text-sm text-gray-500 transition-colors hover:border-primary-400 hover:text-primary-600 dark:border-dark-600 dark:text-gray-400 dark:hover:border-primary-500 dark:hover:text-primary-400"
        @click="addMenuItem"
      >
        <svg
          class="h-4 w-4"
          fill="none"
          viewBox="0 0 24 24"
          stroke="currentColor"
          stroke-width="2"
        >
          <path
            stroke-linecap="round"
            stroke-linejoin="round"
            d="M12 4v16m8-8H4"
          />
        </svg>
        {{ t("admin.settings.customMenu.add") }}
      </button>
    </div>
  </div>
</template>

<script setup lang="ts">
import { reactive } from "vue";
import { useSettingsTab } from "./useSettingsTab";
import type { SidebarOrder, CustomMenuItem } from "@/types";
import ImageUpload from "@/components/common/ImageUpload.vue";
import SidebarOrderEditor from "@/features/sources/console/SidebarOrderEditor.vue";
import SiteAppearance from "@/features/sources/console/SiteAppearance.vue";
import { normalizeNeutral, type ThemeNeutral } from "../../../../../extensions/sources-brand/neutrals";
import {
  DEFAULT_THEME_COLOR,
  resolvePalette,
  type ThemeColor,
} from "../../../../../extensions/sources-brand/tokens.mjs";
import { isColorMode } from "../../../../../extensions/sources-brand/appearance";
import {
  DEFAULT_CONSOLE_CORNER_RADIUS,
  normalizeConsoleCornerRadius,
} from "@/features/sources/console/cornerRadius";
import { useSettingsText } from "./useSettingsPage";

const { t } = useSettingsText();

const form = reactive({
  console_theme_color: DEFAULT_THEME_COLOR as ThemeColor,
  console_theme_neutral: "auto" as ThemeNeutral,
  console_theme_mode: "system" as "light" | "dark" | "system",
  console_theme_customizable: true,
  user_sidebar_order: {} as SidebarOrder,
  admin_sidebar_order: {} as SidebarOrder,
  console_corner_radius: DEFAULT_CONSOLE_CORNER_RADIUS,
  billing_menu_order: [] as string[],
  custom_menu_items: [] as CustomMenuItem[],
});

// Custom menu item management
function addMenuItem() {
  form.custom_menu_items.push({
    id: "",
    label: "",
    icon_svg: "",
    url: "",
    visibility: "user",
    sort_order: form.custom_menu_items.length,
  });
}

function removeMenuItem(index: number) {
  form.custom_menu_items.splice(index, 1);
  // Re-index sort_order
  form.custom_menu_items.forEach((item, i) => {
    item.sort_order = i;
  });
}

function moveMenuItem(index: number, direction: -1 | 1) {
  const targetIndex = index + direction;
  if (targetIndex < 0 || targetIndex >= form.custom_menu_items.length) return;
  const items = form.custom_menu_items;
  const temp = items[index];
  items[index] = items[targetIndex];
  items[targetIndex] = temp;
  // Re-index sort_order
  items.forEach((item, i) => {
    item.sort_order = i;
  });
}

const tab = useSettingsTab({
  form,
  load(settings, accept) {
    if (accept("console_theme_color")) form.console_theme_color = resolvePalette(settings.console_theme_color).key;
    if (accept("console_theme_neutral")) form.console_theme_neutral = normalizeNeutral(settings.console_theme_neutral);
    if (accept("console_theme_mode")) form.console_theme_mode = isColorMode(settings.console_theme_mode) ? settings.console_theme_mode : "system";
    if (accept("console_theme_customizable")) form.console_theme_customizable = settings.console_theme_customizable !== false;
    if (accept("console_corner_radius")) form.console_corner_radius = normalizeConsoleCornerRadius(settings.console_corner_radius);
  },
  payload: () => ({
    ...form,
    console_corner_radius: normalizeConsoleCornerRadius(form.console_corner_radius),
  }),
});

defineExpose(tab);
</script>
