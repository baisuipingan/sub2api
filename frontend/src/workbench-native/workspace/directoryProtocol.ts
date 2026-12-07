export interface NativeDirectoryGrant {
  id: string
  name: string
  mode: 'read' | 'readwrite'
}

export type NativeDirectoryAction =
  | { kind: 'list'; path?: string }
  | { kind: 'read'; path: string; start_line?: number; end_line?: number }
  | { kind: 'search'; path?: string; query: string; max_matches?: number; case_sensitive?: boolean }
  | { kind: 'guidance'; path?: string }
  | { kind: 'patch'; path: string; base_sha256: string; patch: string }

export interface NativeDirectoryApproval {
  id: string
  directory: string
  path: string
  baseSha256: string
  patch: string
}

export const nativeDirectoryToolNames = [
  'list_local_files', 'search_local_text', 'read_local_text', 'read_local_guidance', 'apply_local_patch',
]
