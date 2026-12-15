<script setup lang="ts">
import { ref } from "vue";
import UBadge from "@nuxt/ui/components/Badge.vue";
import UButton from "@nuxt/ui/components/Button.vue";
import UInput from "@nuxt/ui/components/Input.vue";
import type { HomeConfig } from "../types";
import Toggle from "../Toggle.vue";

const brand = defineModel<HomeConfig["brand"]>({ required: true });
const columns = [
  ["model", "模型"], ["spec", "规格"], ["group", "分组"], ["multiplier", "倍率"],
  ["input", "输入"], ["output", "输出"], ["official", "对比价"], ["discount", "折扣"],
] as const;

// Keep a trailing comma while typing. Only the normalized headings go into the draft.
const editingHeadings = ref<string>();
function updateHeadings(value: string) {
  editingHeadings.value = value;
  brand.value.pricing_table.headings = value.split(",").map(s => s.trim()).filter(Boolean);
}

function addRow() {
  brand.value.pricing_table.rows.push({
    model: "", spec: "", group: "", multiplier: "", input: "", output: "", official: "", discount: "",
  });
}
</script>

<template>
  <div class="editor-stack">
    <label class="editor-row">
      显示价格区
      <Toggle v-model="brand.sections.pricing" aria-label="显示价格区" />
    </label>
    <p>首页自动读取公开模型广场报价。广场未开启、请求失败或没有分组时，显示备用价格表。</p>
    <details class="editor-block">
      <summary>
        备用价格表
        <UBadge color="neutral" variant="soft">{{ brand.pricing_table.rows.length }}</UBadge>
      </summary>
      <label class="editor-field">
        表头（逗号分隔）
        <UInput
          :model-value="editingHeadings ?? brand.pricing_table.headings.join(', ')"
          aria-label="价格表头"
          @update:model-value="updateHeadings"
          @blur="editingHeadings = undefined"
        />
      </label>
      <div class="editor-row">
        <h3>价格行</h3>
        <UButton color="neutral" variant="outline" size="sm" @click="addRow">添加行</UButton>
      </div>
      <div class="editor-table">
        <table aria-label="备用价格表">
          <thead>
            <tr>
              <th v-for="[key, label] in columns" :key="key" scope="col">{{ label }}</th>
              <th scope="col">操作</th>
            </tr>
          </thead>
          <tbody>
            <tr v-for="(row, index) in brand.pricing_table.rows" :key="index">
              <td v-for="[key, label] in columns" :key="key">
                <UInput v-model="row[key]" size="sm" :aria-label="label" />
              </td>
              <td>
                <UButton color="error" variant="ghost" size="sm" @click="brand.pricing_table.rows.splice(index, 1)">
                  移除
                </UButton>
              </td>
            </tr>
          </tbody>
        </table>
      </div>
    </details>
  </div>
</template>
