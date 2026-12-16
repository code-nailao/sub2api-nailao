import { mountPortal } from './mount'
import Intelligence from './Intelligence.vue'
import '../../../sources-brand/console-surfaces.css'
import './style.css'
import './intelligence.css'
import '../../../sources-brand/foreground.css'
import { intelligenceAppearance } from './intelligence-appearance'

intelligenceAppearance()
mountPortal(Intelligence)
