import type { AgentTool } from '@earendil-works/pi-agent-core'
import { bool, int, obj, opt, str } from '@earendil-works/pi-schema'
import type { NativeDirectoryAction, NativeDirectoryGrant } from './directoryProtocol'

export function nativeDirectoryTools(grant: NativeDirectoryGrant,
  request: (id: string, action: NativeDirectoryAction, signal?: AbortSignal) => Promise<object>): AgentTool[] {
  const path = str({ minLength: 1, maxLength: 240 })
  const position = int({ minimum: 1 })
  const listSchema = obj({ path: opt(path) })
  const readSchema = obj({ path, start_line: opt(position), end_line: opt(position) })
  const searchSchema = obj({ path: opt(path), query: str({ minLength: 1, maxLength: 200 }),
    max_matches: opt(int({ minimum: 1, maximum: 20 })), case_sensitive: opt(bool()) })
  const patchSchema = obj({ path, base_sha256: str({ minLength: 64, maxLength: 64 }), patch: str({ minLength: 1, maxLength: 200_000 }) })
  const execute = async (id: string, action: NativeDirectoryAction, signal?: AbortSignal) => {
    const value = await request(id, action, signal)
    return { content: [{ type: 'text' as const, text: JSON.stringify(value) }], details: undefined }
  }
  const list: AgentTool<typeof listSchema> = {
    name: 'list_local_files', label: '列出本机目录', replay: 'safe', parameters: listSchema,
    description: 'List entries directly inside a folder in the user-selected local directory. Omit path for its root. Paths are directory-relative.',
    execute: (id, args, signal) => execute(id, { kind: 'list', ...args }, signal),
  }
  const read: AgentTool<typeof readSchema> = {
    name: 'read_local_text', label: '读取本机文本', replay: 'safe', parameters: readSchema,
    description: 'Read a line range from a UTF-8 text file in the user-selected local folder. Returns the exact file SHA-256 for edits.',
    execute: (id, args, signal) => execute(id, { kind: 'read', ...args }, signal),
  }
  const search: AgentTool<typeof searchSchema> = {
    name: 'search_local_text', label: '搜索本机文本', replay: 'safe', parameters: searchSchema,
    description: 'Search the chosen local folder for a fixed text string. Use path to start in a specific subfolder. Results include file paths and line ranges.',
    execute: (id, args, signal) => execute(id, { kind: 'search', ...args }, signal),
  }
  const guidance: AgentTool<typeof listSchema> = {
    name: 'read_local_guidance', label: '读取本机项目约定', replay: 'safe', parameters: listSchema,
    description: 'Read root and ancestor AGENTS.md guidance for an existing path inside the authorized local directory. Omit path for root guidance.',
    execute: (id, args, signal) => execute(id, { kind: 'guidance', ...args }, signal),
  }
  const tools: AgentTool[] = [list, read, search, guidance]
  if (grant.mode === 'readwrite') {
    const patch: AgentTool<typeof patchSchema> = {
      name: 'apply_local_patch', label: '保存到本机文件', parameters: patchSchema, executionMode: 'sequential', replay: 'safe',
      description: 'Ask the user to approve an exact Codex-format update for one existing local text file. Pass the SHA-256 from read_local_text and a patch with exactly one Update File matching path. Read the applicable local AGENTS.md first. Verify the new SHA-256 with read_local_text after writing.',
      execute: (id, args, signal) => execute(id, { kind: 'patch', ...args }, signal),
    }
    tools.push(patch)
  }
  return tools
}
