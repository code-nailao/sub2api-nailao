import { createApp } from 'vue'
import App from './App.vue'
import './style.css'
import '../../../sources-brand/console-surfaces.css'
import '../../../sources-brand/foreground.css'

// The published home reads the shared design tokens, but has no dialogs,
// draggable inputs or Nuxt UI widgets. Only the content editor needs a provider.
async function mount() {
  if (location.pathname === '/admin/home') {
    const { mountPortal } = await import('./mount')
    mountPortal(App)
  } else {
    createApp(App).mount('#app')
  }
}

export const mounted = mount()
