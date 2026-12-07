type OfficeFormat = 'word' | 'sheet' | 'slides'

interface OfficeAction {
  format: OfficeFormat
  source?: string
  output?: string
}

export const officeActions = {
  create_docx: { format: 'word', output: '.docx' },
  read_docx: { format: 'word', source: '.docx' },
  edit_docx: { format: 'word', source: '.docx', output: '.docx' },
  batch_edit_docx: { format: 'word', source: '.zip', output: '.zip' },
  create_xlsx: { format: 'sheet', output: '.xlsx' },
  read_xlsx: { format: 'sheet', source: '.xlsx' },
  edit_xlsx: { format: 'sheet', source: '.xlsx', output: '.xlsx' },
  create_pptx: { format: 'slides', output: '.pptx' },
  template_pptx: { format: 'slides', source: '.pptx', output: '.pptx' },
  read_pptx: { format: 'slides', source: '.pptx' },
  edit_pptx: { format: 'slides', source: '.pptx', output: '.pptx' },
} as const satisfies Record<string, OfficeAction>

export type OfficeActionName = keyof typeof officeActions

export interface OfficeFile {
  name: string
  bytes: ArrayBuffer
}

export interface OfficeRequest {
  action: OfficeActionName
  args: Record<string, unknown>
  source?: OfficeFile
  attachments?: Record<string, OfficeFile>
}

export interface OfficeResult {
  status: 'completed' | 'partial' | 'failed'
  summary: Record<string, unknown>
  file?: OfficeFile
}

export class BrowserOfficeError extends Error {
  constructor(readonly code: string, message: string) {
    super(message)
    this.name = 'BrowserOfficeError'
  }
}

export const OFFICE_FILE_BYTES = 24 * 1024 * 1024
const MAX_ARGUMENT_BYTES = 2 * 1024 * 1024

export type OfficeJob = { id: number; input: OfficeRequest }
export type OfficeReply =
  | { id: number; result: OfficeResult }
  | { id: number; error: { code: string; message: string } }

export function describeOfficeAction(action: OfficeActionName): OfficeAction {
  if (!Object.prototype.hasOwnProperty.call(officeActions, action)) {
    throw new BrowserOfficeError('INVALID_ARGUMENT', '未知办公操作。')
  }
  return officeActions[action]
}

export function officeAttachmentIDs(request: Pick<OfficeRequest, 'action' | 'args'>): string[] {
  const edits = request.args.replace_images
  if (request.action !== 'edit_pptx' || !Array.isArray(edits)) return []
  if (edits.length > 32) {
    throw new BrowserOfficeError('INVALID_ARGUMENT', '一次最多可以替换 32 张图片。')
  }
  const ids = new Set<string>()
  for (const edit of edits) {
    if (typeof edit?.image_version_id !== 'string' || !edit.image_version_id.trim() || edit.image_version_id.length > 256) {
      throw new BrowserOfficeError('INVALID_ARGUMENT', '请选择要替换的图片版本。')
    }
    ids.add(edit.image_version_id)
  }
  return [...ids]
}

export function imageExtension(name: string): '.png' | '.jpg' {
  if (/\.png$/i.test(name)) return '.png'
  if (/\.jpe?g$/i.test(name)) return '.jpg'
  throw new BrowserOfficeError('INVALID_ARGUMENT', '请使用 PNG 或 JPEG 图片。')
}

function officeFilename(name: string) {
  return name && !/[\\/]/.test(name) && new TextEncoder().encode(name).length <= 240
}

export function validateOfficeRequest(request: OfficeRequest): { argumentsJSON: string; attachmentIDs: string[] } {
  const action = describeOfficeAction(request.action)
  if (!request.args || typeof request.args !== 'object' || Array.isArray(request.args)) {
    throw new BrowserOfficeError('INVALID_ARGUMENT', '办公操作参数无效。')
  }
  let argumentsJSON: string
  try {
    argumentsJSON = JSON.stringify(request.args)
  } catch {
    throw new BrowserOfficeError('INVALID_ARGUMENT', '办公操作参数无法读取。')
  }
  if (new TextEncoder().encode(argumentsJSON).length > MAX_ARGUMENT_BYTES) {
    throw new BrowserOfficeError('FILE_TOO_LARGE', '参数超过 2 MiB，请拆分办公操作。')
  }
  const source = request.source
  if (action.source) {
    if (!source || !officeFilename(source.name) || !source.name.toLowerCase().endsWith(action.source)) {
      throw new BrowserOfficeError('INVALID_ARGUMENT', `请选择 ${action.source} 文件。`)
    }
    if (!(source.bytes instanceof ArrayBuffer) || source.bytes.byteLength === 0) {
      throw new BrowserOfficeError('INVALID_DOCUMENT', '源文件为空或无法读取。')
    }
  } else if (source) {
    throw new BrowserOfficeError('INVALID_ARGUMENT', '当前操作不需要源文件。')
  }

  const attachmentIDs = officeAttachmentIDs(request)
  let totalBytes = source?.bytes.byteLength ?? 0
  for (const id of attachmentIDs) {
    const attachment = request.attachments?.[id]
    if (!attachment || !officeFilename(attachment.name) || !(attachment.bytes instanceof ArrayBuffer) || !attachment.bytes.byteLength) {
      throw new BrowserOfficeError('INVALID_ARGUMENT', '用于替换的图片为空或无法读取。')
    }
    imageExtension(attachment.name)
    totalBytes += attachment.bytes.byteLength
  }
  if (totalBytes > OFFICE_FILE_BYTES) {
    throw new BrowserOfficeError('FILE_TOO_LARGE', '单次办公操作最多处理 24 MiB 文件，请拆分后重试。')
  }
  return { argumentsJSON, attachmentIDs }
}
