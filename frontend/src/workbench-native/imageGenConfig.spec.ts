import { afterEach, beforeEach, describe, expect, it } from 'vitest'
import {
  imageGenSettingsStorageKey,
  readUserImageGenSettings,
  resolveEffectiveImageGenPolicy,
  writeUserImageGenSettings,
} from './imageGenConfig'
import type { ChatStatus, WorkbenchImageModel } from '@/types/workbenchChat'

function sampleModel(id: string): WorkbenchImageModel {
  return {
    id,
    display_name: id,
    protocol: 'openai_images',
    supports_edit: true,
    max_reference_images: 5,
    supports_transparent: true,
    supports_streaming_partial: true,
    max_partial_images: 3,
    supports_input_fidelity: true,
    supports_complexity: id.includes('2.6'),
    supports_gif: true,
    sizes: ['auto', '1024x1024', '1536x1024', '1024x1536'],
    qualities: ['auto', 'low', 'medium', 'high'],
    output_formats: ['png', 'webp', 'jpeg'],
    default_size: 'auto',
    default_quality: 'medium',
    default_output_format: 'png',
  }
}

describe('imageGenConfig', () => {
  beforeEach(() => {
    localStorage.clear()
  })

  afterEach(() => {
    localStorage.clear()
  })

  it('defaults to enabled for all users', () => {
    const prefs = readUserImageGenSettings(101)
    expect(prefs.enabled).toBe(true)
    expect(prefs.defaultModel).toBe('')
    expect(prefs.defaultQuality).toBe('medium')
    expect(prefs.defaultSize).toBe('auto')
  })

  it('resolves user preferred model within admin whitelist and falls back when removed', () => {
    const status: ChatStatus = {
      image_enabled: true,
      default_image_model: 'gpt-image-2',
      image_models: [sampleModel('gpt-image-2'), sampleModel('gpt-image-2.6-sunburst')],
    }

    writeUserImageGenSettings(101, {
      enabled: true,
      defaultModel: 'gpt-image-2.6-sunburst',
      defaultQuality: 'high',
      defaultSize: 'landscape',
    })

    const policy = resolveEffectiveImageGenPolicy(101, status)
    expect(policy).toBeDefined()
    expect(policy?.enabled).toBe(true)
    expect(policy?.defaultModel).toBe('gpt-image-2.6-sunburst')
    expect(policy?.defaultQuality).toBe('high')
    expect(policy?.defaultSize).toBe('landscape')

    // 若管理端下线了用户之前选择的模型，则自动回退到管理端默认
    const narrowedStatus: ChatStatus = {
      image_enabled: true,
      default_image_model: 'gpt-image-2',
      image_models: [sampleModel('gpt-image-2')],
    }
    const fallbackPolicy = resolveEffectiveImageGenPolicy(101, narrowedStatus)
    expect(fallbackPolicy?.defaultModel).toBe('gpt-image-2')

    // 其他账号互不串台
    expect(readUserImageGenSettings(202).defaultModel).toBe('')
    expect(localStorage.getItem(imageGenSettingsStorageKey(101))).toContain('gpt-image-2.6-sunburst')
  })

  it('returns undefined when admin disables image generation', () => {
    const policy = resolveEffectiveImageGenPolicy(101, { image_enabled: false, image_models: [] })
    expect(policy).toBeUndefined()
  })
})
