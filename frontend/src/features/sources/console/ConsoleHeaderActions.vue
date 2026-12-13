<script setup lang="ts">
import { computed } from 'vue'
import { useI18n } from 'vue-i18n'
import AnnouncementBell from '@/components/common/AnnouncementBell.vue'
import Icon from '@/components/icons/Icon.vue'
import { useAppearance } from '../useAppearance'
import { formatHeaderMoney } from './navigation'

const props = defineProps<{ balance: number; frozen: number; recharge: boolean }>()
const { t } = useI18n()
const { isDark, toggleTheme } = useAppearance()
const switchLabel = computed(() => t(isDark.value ? 'home.switchToLight' : 'home.switchToDark'))
const amount = computed(() => formatHeaderMoney(props.balance))
const walletLabel = computed(() => [
  `${t('common.availableBalance')} ${amount.value}`,
  props.frozen > 0 && `${t('common.frozenBalance')} ${formatHeaderMoney(props.frozen)}`,
  props.frozen > 0 && `${t('common.totalBalance')} ${formatHeaderMoney(props.balance + props.frozen)}`,
  props.recharge && t('nav.recharge'),
].filter(Boolean).join(' · '))
// Keep the smaller highlight out of phase with the sidebar across page changes.
const orbitDelay = `${-performance.now() - 1500}ms`
</script>

<template>
  <div class="console-header-actions flex min-w-0 items-center gap-1">
    <AnnouncementBell class="console-bell" />
    <button type="button" class="console-mode flex h-9 w-9 shrink-0 items-center justify-center rounded-lg"
      :aria-label="switchLabel" :title="switchLabel" @click="toggleTheme">
      <Icon :name="isDark ? 'moon' : 'sun'" size="md" aria-hidden="true" />
    </button>
    <component
      :is="recharge ? 'router-link' : 'span'"
      v-bind="recharge ? { to: '/purchase' } : { role: 'group', tabindex: frozen > 0 ? 0 : undefined }"
      class="console-wallet"
      :title="frozen > 0 ? undefined : walletLabel"
      :aria-label="walletLabel"
    >
      <span v-if="recharge" class="balance-trail" aria-hidden="true" :style="{ '--orbit-delay': orbitDelay }" />
      <svg aria-hidden="true" class="wallet-icon h-4 w-4 shrink-0" viewBox="0 0 24 24" fill="none" stroke="currentColor"
        stroke-width="1.5" stroke-linecap="round" stroke-linejoin="round">
        <path d="M2.25 18.75a60.07 60.07 0 0115.797 2.101c.727.198 1.453-.342 1.453-1.096V18.75M3.75 4.5v.75A.75.75 0 013 6h-.75m0 0v-.375c0-.621.504-1.125 1.125-1.125H20.25M2.25 6v9m18-10.5v.75c0 .414.336.75.75.75h.75m-1.5-1.5h.375c.621 0 1.125.504 1.125 1.125v9.75c0 .621-.504 1.125-1.125 1.125h-.375m1.5-1.5H21a.75.75 0 00-.75.75v.75m0 0H3.75m0 0h-.375a1.125 1.125 0 01-1.125-1.125V15m1.5 1.5v-.75A.75.75 0 003 15h-.75M15 10.5a3 3 0 11-6 0 3 3 0 016 0zm3 0h.008v.008H18V10.5zm-12 0h.008v.008H6V10.5z" />
      </svg>
      <span class="wallet-amount truncate">{{ amount }}</span>
      <template v-if="frozen > 0">
        <Icon name="lock" size="xs" class="shrink-0 text-amber-600 dark:text-amber-300" aria-hidden="true" />
        <span class="wallet-breakdown" aria-hidden="true">
          <span>{{ t('common.availableBalance') }}</span><span>{{ amount }}</span>
          <span>{{ t('common.frozenBalance') }}</span><span>{{ formatHeaderMoney(frozen) }}</span>
          <span>{{ t('common.totalBalance') }}</span><span>{{ formatHeaderMoney(balance + frozen) }}</span>
        </span>
      </template>
    </component>
  </div>
</template>

<style scoped>
.console-mode, .console-bell :deep(button:not(.text-blue-600)) { color: var(--console-muted); }
.console-mode:hover, .console-bell :deep(button:hover) { background: var(--console-hover); }
.console-wallet {
  --trail-radius: var(--console-radius-control, 6px);
  --trail-width: 72px;
  --trail-height: 30px;
  position: relative;
  display: inline-flex;
  align-items: center;
  min-width: 0;
  height: 32px;
  padding: 0 10px;
  gap: 6px;
  margin-left: 2px;
  border: 1px solid var(--console-line);
  border-radius: var(--trail-radius);
  color: var(--console-strong);
  background: var(--console-page);
  font-size: 14px;
  font-weight: 600;
  font-variant-numeric: tabular-nums;
}
.wallet-icon { color: var(--console-muted); }
a.console-wallet {
  border-color: color-mix(in srgb, var(--shine) 32%, var(--console-line));
  box-shadow: 0 2px 8px color-mix(in srgb, var(--shine) 9%, transparent);
}
a.console-wallet:is(:hover, :focus-visible) {
  background-color: color-mix(in srgb, var(--shine) 9%, var(--console-summary));
  border-color: color-mix(in srgb, var(--shine) 68%, var(--console-line));
  color: var(--ink);
}
a.console-wallet:is(:hover, :focus-visible) .wallet-icon { color: inherit; }
.wallet-breakdown {
  display: none;
  position: absolute;
  right: 0;
  top: calc(100% + 8px);
  grid-template-columns: auto auto;
  gap: 8px 24px;
  min-width: 208px;
  padding: 12px;
  white-space: nowrap;
  background: var(--console-surface);
  color: var(--console-text);
  border: 1px solid var(--console-line);
  border-radius: var(--console-radius-card, 8px);
  box-shadow: 0 6px 18px rgb(0 0 0 / .1);
  font-size: 13px;
  font-weight: 400;
  pointer-events: none;
}
.wallet-breakdown :nth-child(even) { text-align: right; font-weight: 500; }
.console-wallet:is(:hover, :focus-visible) .wallet-breakdown { display: grid; }
@media (prefers-reduced-motion: no-preference) {
  .console-mode, a.console-wallet { transition: background-color .18s, color .18s, transform .15s; }
  .console-mode:active, a.console-wallet:active { transform: scale(.96); }
}
@media (max-width: 374px) {
  .console-header-actions { gap: 0; }
  .console-wallet { padding-inline: 6px; gap: 4px; margin: 0; }
  .console-wallet:has(.wallet-breakdown) .wallet-icon { display: none; }
}
@media (max-width: 339px) {
  .console-wallet { padding-inline: 4px; font-size: 13px; letter-spacing: -.01em; }
}
</style>
