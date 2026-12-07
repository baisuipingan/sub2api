import { describe, expect, it } from 'vitest'
import { mount } from '@vue/test-utils'
import NativeImageGenCanvas from '../NativeImageGenCanvas.vue'

describe('NativeImageGenCanvas', () => {
  it('renders progressive reveal frame for partial images and hides completed items', () => {
    const now = Date.now()
    const wrapper = mount(NativeImageGenCanvas, {
      props: {
        generations: {
          c1: {
            callId: 'c1',
            turnId: 't1',
            phase: 'partial',
            mode: 'generate',
            model: 'gpt-image-2.6-sunburst',
            prompt: 'cyberpunk cat in neon alley',
            size: 'landscape',
            transparentBackground: true,
            partialDataUrl: 'data:image/png;base64,AA==',
            partialIndex: 0,
            startedAt: now - 3000,
            elapsedMs: 3000,
          },
          c2: {
            callId: 'c2',
            turnId: 't1',
            phase: 'done',
            mode: 'generate',
            model: 'gpt-image-2',
            prompt: 'completed item',
            startedAt: now - 10000,
            elapsedMs: 10000,
          },
        },
      },
    })

    const cards = wrapper.findAll('.wb-imagegen-canvas')
    expect(cards).toHaveLength(1)
    expect(wrapper.find('.wb-imagegen-checkerboard').exists()).toBe(true)
    expect(wrapper.get('img.wb-imagegen-partial').attributes('src')).toBe('data:image/png;base64,AA==')
    expect(wrapper.find('.wb-imagegen-footer').exists()).toBe(true)
    expect(wrapper.find('.wb-imagegen-prompt').exists()).toBe(false)
    expect(wrapper.text()).toContain('正在显影图像')
    expect(wrapper.text()).toContain('gpt-image-2.6-sunburst')
    expect(wrapper.text()).not.toContain('cyberpunk cat in neon alley')
  })
})
