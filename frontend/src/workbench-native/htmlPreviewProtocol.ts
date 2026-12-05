/**
 * 隔离 HTML 交互预览与验收协议（归属 workbench-native 内核层，供 Worker、Store 与 UI 预览组件共享）。
 */
export interface PreviewElement {
  id: string
  parent?: string
  children: string[]
  tag: string
  attributes: Record<string, string>
  text: string
  value?: string
  checked?: boolean
  disabled?: boolean
  rect: { x: number; y: number; width: number; height: number }
}

export interface PreviewInput {
  type: string
  target?: string
  key?: string
  code?: string
  keyCode?: number
  repeat?: boolean
  clientX?: number
  clientY?: number
  offsetX?: number
  offsetY?: number
  button?: number
  buttons?: number
  pointerType?: string
  value?: string
  checked?: boolean
}

export interface PreviewScript {
  code: string
  module?: boolean
  defer?: boolean
}

export interface PreviewDOMUpdate {
  id: string
  field: 'text' | 'class' | 'style' | 'value' | 'hidden' | 'checked' | 'disabled'
  name?: string
  value: string | boolean
}

export type PreviewLayouts = Record<string, PreviewElement['rect']>

export type PreviewCommand =
  | { type: 'start'; scripts: PreviewScript[]; wasm: ArrayBuffer; elements: PreviewElement[];
    canvases: Array<{ id: string; width: number; height: number }>; width: number; height: number }
  | { type: 'frame'; now: number; events: PreviewInput[]; width: number; height: number; layouts?: PreviewLayouts }

export type PreviewReply =
  | { type: 'ready' | 'frame'; active: boolean; updates: PreviewDOMUpdate[]; bitmaps: Array<{ id: string; image: ImageBitmap }> }
  | { type: 'error'; message: string }

export const previewNodeAttribute = 'data-hahacode-preview-node'
export const htmlInteractionToolName = 'test_html_interaction'
export const workbenchSandboxURL = '/workbench-sandbox.html'
export const maxPreviewCanvasDimension = 1280
export const previewStyleProperties = [
  'display', 'visibility', 'opacity', 'background', 'background-color', 'color', 'border-color', 'border-radius',
  'border-width', 'border-style', 'width', 'height', 'max-width', 'max-height', 'min-width', 'min-height',
  'position', 'left', 'right', 'top', 'bottom', 'transform', 'translate', 'rotate', 'scale', 'transition', 'aspect-ratio',
  'pointer-events', 'font-size', 'font-weight', 'text-align', 'margin', 'margin-left', 'margin-top',
  'padding', 'padding-left', 'padding-top', 'z-index', 'box-shadow', 'touch-action',
] as const

export function canRunIsolatedHTML(): boolean {
  return typeof window !== 'undefined' && typeof MessageChannel === 'function'
}

export type PreviewTarget = { id?: string; selector?: string; tag?: 'body' | 'canvas' }
export type HtmlInteractionStep =
  | { action: 'click'; target: PreviewTarget }
  | { action: 'fill'; target: PreviewTarget; value: string }
  | { action: 'press'; target?: PreviewTarget; key: string }
  | { action: 'wait'; milliseconds: number }
  | { action: 'expect-text'; target: PreviewTarget; expected?: string; contains?: string }
  | { action: 'expect-visible'; target: PreviewTarget; visible?: boolean }
  | { action: 'expect-pixel'; target?: PreviewTarget; x: number; y: number; expected: string }

export interface HtmlInteractionReport {
  status: 'passed' | 'failed'
  checks: Array<{ step: number; action: HtmlInteractionStep['action']; passed: boolean; actual?: string; reason?: string }>
}
