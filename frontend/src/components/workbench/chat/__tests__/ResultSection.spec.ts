import { describe, expect, it } from 'vitest'
import { mount } from '@vue/test-utils'
import ResultSection from '../ResultSection.vue'
import type { ChatArtifact } from '@/types/workbenchChat'

function file(overrides: Partial<ChatArtifact>): ChatArtifact {
  return {
    id: 'res-1',
    version_id: 'v-1',
    name: 'doc.docx',
    mime: 'application/vnd.openxmlformats-officedocument.wordprocessingml.document',
    bytes: 2048,
    ...overrides,
  }
}

describe('ResultSection', () => {
  it('renders inline gallery for image deliverables when imageUrls prop is provided and keeps other files as buttons', async () => {
    const imgFile = file({
      id: 'img-1',
      version_id: 'v-img-1',
      name: 'pelican.png',
      mime: 'image/png',
      bytes: 120_000,
    })
    const docFile = file({ version_id: 'v-doc-1', name: 'report.docx' })

    const wrapper = mount(ResultSection, {
      props: {
        text: '画好啦',
        files: [imgFile, docFile],
        imageUrls: { 'v-img-1': 'blob:https://hahacode.test/pelican' },
        canRefineImage: true,
      },
      global: {
        stubs: { ChatMarkdown: true, WorkspaceFileIcon: true, Icon: true },
      },
    })

    const img = wrapper.get('img.wb-gallery-img')
    expect(img.attributes('src')).toBe('blob:https://hahacode.test/pelican')
    expect(wrapper.get('.bs-chat-deliverables').text()).toContain('report.docx')
    expect(wrapper.get('.bs-chat-deliverables').text()).not.toContain('pelican.png')

    await wrapper.get('[aria-label="放大查看 pelican.png"]').trigger('click')
    expect(wrapper.emitted('preview-image')?.[0]?.[0]).toMatchObject({ version_id: 'v-img-1' })

    await wrapper.get('[aria-label="微调 pelican.png"]').trigger('click')
    expect(wrapper.emitted('refine-image')?.[0]?.[0]).toMatchObject({ version_id: 'v-img-1' })
  })

  it('hides overlay actions and shows clear sync state when image is pending or unavailable', async () => {
    const pendingImg = file({ version_id: 'v-pending', name: 'cat.png', mime: 'image/png' })
    const loadingImg = file({ version_id: 'v-loading', name: 'dog.png', mime: 'image/png' })

    const wrapper = mount(ResultSection, {
      props: {
        text: '',
        files: [pendingImg, loadingImg],
        imageUrls: {},
        imageStates: { 'v-pending': 'pending', 'v-loading': 'loading' },
      },
      global: {
        stubs: { ChatMarkdown: true, WorkspaceFileIcon: true, Icon: true },
      },
    })

    const frames = wrapper.findAll('.wb-gallery-frame')
    expect(frames[0].classes()).toContain('is-unavailable')
    expect(frames[0].text()).toContain('等待原浏览器同步至云端')
    expect(frames[0].find('.wb-gallery-overlay').exists()).toBe(false)
    await frames[0].trigger('click')
    expect(wrapper.emitted('preview')).toBeUndefined()
    expect(wrapper.emitted('preview-image')).toBeUndefined()

    expect(frames[1].classes()).not.toContain('is-unavailable')
    expect(frames[1].text()).toContain('正在同步图像…')
    expect(frames[1].find('.wb-gallery-overlay').exists()).toBe(true)
  })

  it('keeps legacy button list when imageUrls prop is omitted', () => {
    const imgFile = file({ version_id: 'v-img-1', name: 'pelican.png', mime: 'image/png' })
    const wrapper = mount(ResultSection, {
      props: { text: '', files: [imgFile] },
      global: {
        stubs: { ChatMarkdown: true, WorkspaceFileIcon: true, Icon: true },
      },
    })
    expect(wrapper.find('.wb-result-gallery').exists()).toBe(false)
    expect(wrapper.get('.bs-chat-deliverables').text()).toContain('pelican.png')
  })
})
