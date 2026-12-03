export const workspaceReadErrorLabels = {
  UNSUPPORTED_TEXT: '该格式不能作为文本读取',
  INVALID_UTF8: '文件不是有效的 UTF-8 文本',
  FILE_TOO_LARGE: '文本文件超过 8 MiB',
  VERSION_UNAVAILABLE: '文件版本不在当前工作区，请刷新文件列表',
  INVALID_TOOL_ARGUMENTS: '文件读取参数无效',
} as const

export type WorkspaceReadErrorCode = keyof typeof workspaceReadErrorLabels

export function workspaceReadErrorCode(value: unknown): WorkspaceReadErrorCode | undefined {
  return typeof value === 'string' && Object.prototype.hasOwnProperty.call(workspaceReadErrorLabels, value)
    ? value as WorkspaceReadErrorCode : undefined
}

export class WorkspaceReadError extends Error {
  constructor(readonly code: WorkspaceReadErrorCode, message: string = workspaceReadErrorLabels[code]) {
    super(message)
  }
}
