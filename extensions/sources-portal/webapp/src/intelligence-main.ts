import { createApp } from 'vue'
import Intelligence from './Intelligence.vue'
import '../../../sources-brand/console-surfaces.css'
import './intelligence.css'
import '../../../sources-brand/foreground.css'
import { intelligenceAppearance } from './intelligence-appearance'

intelligenceAppearance()
createApp(Intelligence).mount('#app')
