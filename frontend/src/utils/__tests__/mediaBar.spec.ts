import { describe, expect, it } from 'vitest'
import { isMediaBarURL, visibleMediaBarItems } from '../mediaBar'

const items = [
  { id: 'a', icon: 'telegram', label: ' TG ', url: ' https://t.me/haha ', sort_order: 2 },
  { id: 'b', icon: 'qq', label: 'QQ', url: '', sort_order: 0 },
  { id: 'c', icon: 'made-up', label: 'X', url: 'https://x.com/haha', sort_order: 1 },
  { id: 'd', icon: 'wechat', label: '微信', url: 'https://weixin.qq.com', sort_order: 0 },
]

describe('isMediaBarURL', () => {
  it('keeps ordinary external links including fragment-based contact links', () => {
    expect(isMediaBarURL(' https://web.telegram.org/a/#group ')).toBe(true)
    expect(isMediaBarURL('https://member@example.com')).toBe(false)
    expect(isMediaBarURL('https:example.com')).toBe(false)
  })
})

describe('visibleMediaBarItems', () => {
  it('hides the rail when the switch is off or nothing is configured', () => {
    expect(visibleMediaBarItems(null)).toEqual([])
    expect(visibleMediaBarItems({ media_bar_enabled: false, media_bar_items: items })).toEqual([])
    expect(visibleMediaBarItems({ media_bar_enabled: true, media_bar_items: [] })).toEqual([])
    expect(visibleMediaBarItems({
      media_bar_enabled: true,
      media_bar_items: [{ id: 'b', icon: 'qq', label: 'QQ', url: '', sort_order: 0 }],
    })).toEqual([])
  })

  it('keeps only rows that have a built-in icon and an http(s) link', () => {
    expect(visibleMediaBarItems({ media_bar_enabled: true, media_bar_items: items })).toEqual([
      { id: 'd', icon: 'wechat', label: '微信', url: 'https://weixin.qq.com', sort_order: 0 },
      { id: 'a', icon: 'telegram', label: 'TG', url: 'https://t.me/haha', sort_order: 2 },
    ])
  })
})
