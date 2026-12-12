import { mount } from '@vue/test-utils'
import { markRaw, nextTick } from 'vue'
import { afterEach, expect, it } from 'vitest'
import ModeMenu from '../../../../../extensions/sources-brand/ModeMenu.vue'
import { appearance, disposeAppearance } from '../../../../../extensions/sources-brand/appearance'
import Icon from '@/components/icons/Icon.vue'

afterEach(() => { disposeAppearance(); localStorage.clear() })
it('picks explicit modes, restores system preference and returns keyboard focus', async () => {
  localStorage.setItem('theme', 'light')
  const wrapper = mount(ModeMenu, { props: {icon: markRaw(Icon), sidebar: true}, attachTo: document.body })
  const trigger = wrapper.get('button')
  expect(trigger.text()).toBe('')
  expect(trigger.attributes('aria-label')).toBe('外观: 浅色模式')
  await trigger.trigger('click')
  await nextTick()
  const choices = wrapper.findAll('[role=menuitemradio]')
  expect(choices.map(c => c.text())).toEqual(['浅色模式','深色模式','跟随系统'])
  expect(choices[1].get('svg').classes()).not.toContain('dark')
  await choices[0].trigger('keydown', {key:'ArrowDown'})
  expect(document.activeElement).toBe(choices[1].element)
  await choices[1].trigger('click')
  expect(appearance().state.mode).toBe('dark')
  expect(trigger.get('svg').classes()).not.toContain('dark')
  expect(trigger.attributes('title')).toBe('深色模式')
  expect(trigger.text()).toBe('')
  expect(document.activeElement).toBe(trigger.element)
  await trigger.trigger('click')
  await wrapper.findAll('[role=menuitemradio]')[2].trigger('click')
  expect(appearance().state.mode).toBe('system')
  expect(localStorage.getItem('theme')).toBeNull()
  wrapper.unmount()
})
