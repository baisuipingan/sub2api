/** Workbench public contract. All identifiers are opaque; never infer tenant ownership in the client. */
export interface ChatStatus {
  browser_native_enabled?: boolean
  agent_group_id?: number
  office_file_extensions?: string[]
  files_enabled?: boolean
  office_enabled?: boolean
  search_allowed?: boolean
  search_enabled?: boolean
  web_read_enabled?: boolean
  search_price_per_1000_usd?: number
  browser_run_limit_mode?: 'unlimited' | 'capped'
  browser_max_model_calls?: number
  browser_max_tool_calls?: number
  uploads_enabled?: boolean
  max_file_bytes?: number
  max_files?: number
}
export interface ChatModel {
  id: string
  protocol?: string
  display_name?: string
  supports_tools?: boolean
  supports_vision?: boolean
  reasoning_efforts?: string[]
  default_reasoning_effort?: string
  context_window?: number
  max_input_tokens?: number
  max_output_tokens?: number
  default_max_output_tokens?: number
}
export interface ChatModels { models: ChatModel[]; default_model?: string }
export interface ChatResource {
  id: string
  version_id: string
  name: string
  mime: string
  bytes: number
  created_at?: string
}
export interface ChatArtifact extends ChatResource { source?: 'upload' | 'generated'; preview_kind?: 'pdf' | 'image' | 'text' | 'markdown' | 'unsupported'; role?: 'input' | 'output'; revoked?: boolean }
export interface ChatCitation { id: string; title: string; url?: string; excerpt?: string }
export interface ChatMessageContent { text: string; reasoning_summary?: string; artifacts?: ChatArtifact[]; citations?: ChatCitation[] }
export interface ChatMessage {
  id: string
  conversation_id: string
  run_id: string
  sequence: number
  role: 'user' | 'assistant' | 'system'
  content: string | ChatMessageContent
  created_at: string
}
export interface ChatResourceAccess { url: string; preview_url?: string; expires_at?: string; preview_kind?: string }
export function chatText(content: ChatMessage['content']): string { return typeof content === 'string' ? content : content?.text || '' }
export function chatArtifacts(content: ChatMessage['content']): ChatArtifact[] { return typeof content === 'string' ? [] : content?.artifacts || [] }
export function isChatDocx(file: { name: string }): boolean { return /\.docx$/i.test(file.name) }
export const CHAT_IMAGE_EXTENSIONS = ['.png', '.jpg', '.jpeg', '.webp']
export function acceptsChatAttachment(file: { name: string }, extensions?: string[]): boolean {
  const name = file.name.toLowerCase()
  return !extensions || extensions.some(extension => name.endsWith(extension))
}
