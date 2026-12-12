<template>
  <div ref="root" class="mode-picker" :class="{ sidebarMode: sidebar, compactMode: collapsed }" @keydown.esc.stop="close(true)" @focusout="onBlur">
    <button ref="trigger" type="button" :class="sidebar ? 'sidebar-link mode-trigger' : 'mode-trigger mode-button'"
      :aria-label="`${label}: ${labels[mode]}`" :title="labels[mode]" aria-haspopup="menu" :aria-expanded="open"
      @click="toggle" @keydown.up.prevent="show" @keydown.down.prevent="show">
      <component :is="icon" :name="icons[mode]" :class="mode" aria-hidden="true" />
      <template v-if="sidebar && !collapsed"><span>{{labels[mode]}}</span><component :is="icon" name="chevronUp" class="chevron" aria-hidden="true" /></template>
    </button>
    <div v-if="open" ref="menu" role="menu" :aria-label="label" class="mode-list" @keydown="move">
      <button v-for="(key,idx) in modes" :key="key" type="button" role="menuitemradio" :aria-checked="key===mode" :tabindex="idx===active?0:-1"
        @click="choose(key)" @focus="active=idx">
        <component :is="icon" :name="icons[key]" :class="key" aria-hidden="true" />{{labels[key]}}
        <component v-if="key===mode" :is="icon" name="check" class="selected" aria-hidden="true" />
      </button>
    </div>
  </div>
</template>
<script setup lang="ts">
import { computed, nextTick, onBeforeUnmount, onMounted, ref, watch, type Component } from 'vue'
import { appearance, type ColorMode } from './appearance'

const props = defineProps<{ icon: Component; sidebar?: boolean; collapsed?: boolean; locale?: string }>()
const controller = appearance()
const modes: ColorMode[] = ['light','dark','system']
const icons = { light:'sun', dark:'moon', system:'monitor' }
const mode = ref(controller.state.mode)
const off = controller.subscribe(value => { mode.value = value.mode })
const english = computed(() => props.locale?.startsWith('en'))
const label = computed(() => english.value ? 'Appearance' : '外观')
const labels = computed(() => english.value
  ? {light:'Light Mode',dark:'Dark Mode',system:'Use system'}
  : {light:'浅色模式',dark:'深色模式',system:'跟随系统'})
const root = ref<HTMLElement>(), trigger = ref<HTMLButtonElement>(), menu = ref<HTMLElement>()
const open = ref(false), active = ref(0)
function close(focus=false) {
  open.value=false
  if(focus) trigger.value?.focus()
}
function focusOption() {menu.value?.querySelectorAll('button')[active.value]?.focus()}
async function show() {
  active.value=modes.indexOf(mode.value)
  open.value=true
  await nextTick()
  focusOption()
}
function toggle(){if(open.value) close();else void show()}
function choose(key:ColorMode){controller.setMode(key);close(true)}
function move(event:KeyboardEvent){
  const i=active.value,n=modes.length
  const next=({ArrowDown:(i+1)%n,ArrowUp:(i+n-1)%n,Home:0,End:n-1} as Record<string,number>)[event.key]
  if(next===undefined)return
  event.preventDefault();active.value=next;focusOption()
}
function outside(event:PointerEvent){if(!root.value?.contains(event.target as Node))close()}
function onBlur(event:FocusEvent){if(!root.value?.contains(event.relatedTarget as Node|null))close()}
watch(()=>props.collapsed,()=>close())
onMounted(()=>document.addEventListener('pointerdown',outside))
onBeforeUnmount(()=>{off(); document.removeEventListener('pointerdown',outside)})
</script>
<style scoped>
.mode-picker{position:relative;flex:none;color:#64748b}
.sidebarMode{margin-bottom:.5rem}
.mode-trigger,.mode-list button{display:flex;align-items:center;gap:10px;width:100%;cursor:pointer}
.mode-button,.compactMode .mode-trigger{justify-content:center;padding:0}
.mode-button{height:40px;width:40px;border-radius:8px}
.mode-trigger svg,.mode-list svg{width:19px;height:19px;flex:none}
.mode-trigger .chevron,.mode-list .selected{width:15px;height:15px;margin-left:auto}
.mode-trigger .light{color:#d48b06}
.mode-list{position:absolute;top:calc(100% + 7px);right:0;min-width:164px;padding:5px;z-index:80;max-height:calc(100dvh - 84px);overflow:auto;background:white;color:#334155;border:1px solid #e2e8f0;border-radius:10px;box-shadow:0 8px 28px #1018281c;transform-origin:top right}
.sidebarMode .mode-list{top:auto;left:0;bottom:calc(100% + 7px);transform-origin:bottom left;max-height:calc(100dvh - 112px)}
.compactMode .mode-list{left:calc(100% + 14px);right:auto;bottom:0;width:178px}
.mode-list button{min-height:42px;border-radius:6px;padding:6px 10px;font-size:14px;white-space:nowrap}
.mode-button:hover,.mode-list button:hover,.mode-list button:focus-visible{background:#94a3b825}
.mode-list [aria-checked=true]{background:rgb(var(--color-primary-500-rgb) / .17);font-weight:600}
:global(.dark .mode-picker){color:#cbd5e1}
:global(.dark .mode-picker .mode-list){color:#e2e8f0;background:#111827;border-color:#334155}
@media(prefers-reduced-motion:no-preference){.mode-list{animation:mode-in .14s ease-out}.mode-trigger svg{transition:transform .18s ease-out}.mode-trigger[aria-expanded=true] .chevron{transform:rotate(180deg)}}
@keyframes mode-in{from{opacity:.4;transform:scale(.97)}to{opacity:1;transform:none}}
</style>
