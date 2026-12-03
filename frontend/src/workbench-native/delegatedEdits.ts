import type { AgentTool, AgentToolResult } from '@earendil-works/pi-agent-core'
import { obj, str } from '@earendil-works/pi-schema'
import { isWorkbenchProjectTextFile, isWorkbenchTextFile } from '@/utils/workbenchTextFiles'
import { applyTextPatch, parseTextPatch } from './textPatch'
import type { NativeSessionLease } from './workspace'
import type { NativeDelegationReceipt } from './readonlyDelegation'

const maxProposalLength = 12_000
const maxProposalSourceBytes = 512 * 1024
const identifier = str({ minLength: 1, maxLength: 256 })
const proposalParameters = obj({ version_id: identifier, patch: str({ minLength: 1, maxLength: maxProposalLength }) })
const mergeParameters = obj({ delegation_id: identifier, child_id: identifier, proposal_id: identifier })
export const mergeChildPatchToolName = 'merge_child_patch'

export interface DelegatedPatch {
  id: string
  file: string
  versionId: string
  patch: string
}

export interface DelegatedEditApproval {
  file: string
  versionId: string
  childLabel: string
  patch: string
}

export function checkDelegatedWorkspace(lease: NativeSessionLease) {
  return async (ids: readonly string[]) => {
    const [files, hidden, cloud, project] = await Promise.all([
      lease.listFiles(), lease.listHiddenFileIds(), lease.listConversationFiles(), lease.listProjectFiles?.(),
    ])
    const hiddenIds = new Set(hidden)
    const revokedIds = new Set(cloud.filter(file => file.state === 'revoked').flatMap(file => [file.version_id, file.cloud_version_id]))
    const visible = [...files, ...(project ?? [])].filter(file => !hiddenIds.has(file.id) && !revokedIds.has(file.id) &&
      !revokedIds.has(file.cloud?.versionId))
    const superseded = new Set(visible.map(file => file.parentVersionId))
    return ids.map(id => {
      const projectFile = project?.find(candidate => candidate.id === id)
      const file = visible.find(candidate => candidate.id === id)
      if (!file || superseded.has(id) || !(projectFile ? isWorkbenchProjectTextFile(file.name) : isWorkbenchTextFile(file.name)) ||
          file.bytes > maxProposalSourceBytes) {
        throw new Error('子任务编辑只能使用当前工作区中 512 KiB 以内的最新文本文件版本。')
      }
      return projectFile ? { ...projectFile, name: projectFile.path } : file
    })
  }
}

export function createProposePatchTool(
  approved: readonly string[], edits: Pick<NativeSessionLease, 'readFile'> & { checkFiles: ReturnType<typeof checkDelegatedWorkspace> },
  stage: (proposal: DelegatedPatch) => Promise<void>,
): AgentTool<typeof proposalParameters> {
  return {
    name: 'propose_patch', label: '暂存子任务补丁',
    description: 'Stage a Codex patch for exactly one assigned text file version. Only an Update File operation for the exact file name is allowed. This verifies the patch against that version without editing any workspace file. Submit a proposal as your last action.',
    parameters: proposalParameters, replay: 'safe', executionMode: 'sequential',
    async execute(_id, { version_id: versionId, patch }, signal) {
      signal?.throwIfAborted()
      if (!approved.includes(versionId) || new TextEncoder().encode(patch).length > maxProposalLength) throw new Error('补丁超出已分配子任务的文件或大小范围。')
      const [version] = await edits.checkFiles([versionId])
      const changes = parseTextPatch(patch)
      const change = changes[0]
      if (!version || changes.length !== 1 || change?.kind !== 'update' || change.path !== version.name || change.movePath) {
        throw new Error('提案必须修改一个已分配的文件，文件名必须完全一致。')
      }
      const file = await edits.readFile(versionId)
      if (file.size > maxProposalSourceBytes) throw new Error('子任务编辑文件超过大小限制。')
      const original = new TextDecoder('utf-8', { fatal: true, ignoreBOM: true }).decode(await file.arrayBuffer())
      const updated = applyTextPatch(original, change)
      if (updated === original) throw new Error('补丁没有改变文件内容。')
      signal?.throwIfAborted()
      const proposal = { id: crypto.randomUUID(), file: version.name, versionId, patch }
      await stage(proposal)
      const details = { proposal_id: proposal.id, file: version.name, version_id: versionId }
      return { content: [{ type: 'text', text: JSON.stringify(details) }], details, terminate: true }
    },
  }
}

interface MergeOptions {
  getReceipt(id: string): Promise<NativeDelegationReceipt | undefined>
  findMerge(id: string): Promise<AgentToolResult | undefined>
  rejected(id: string): Promise<boolean | undefined>
  reject(id: string): Promise<void>
  approve(id: string, proposal: DelegatedEditApproval, signal?: AbortSignal): Promise<boolean>
  applyPatch(id: string, patch: string, versionId: string, signal?: AbortSignal): Promise<AgentToolResult>
  verifyBase(versionIds: readonly string[]): Promise<unknown>
}

export function createMergeChildPatchTool(options: MergeOptions): AgentTool<typeof mergeParameters> {
  return {
    name: mergeChildPatchToolName, label: '合并子任务补丁',
    description: 'After reviewing a child edit proposal, ask the user to merge it. Use the exact delegation_id, child id and proposal id from delegate_readonly. The user sees the patch before it can be applied. The fixed original file version must still be current.',
    parameters: mergeParameters, replay: 'safe', executionMode: 'sequential',
    async execute(toolCallId, { delegation_id, child_id, proposal_id }, signal) {
      signal?.throwIfAborted()
      const receipt = await options.getReceipt(delegation_id)
      const child = receipt?.version === 1 && Array.isArray(receipt.runs)
        ? receipt.runs.find(run => run.id === child_id && run.status === 'completed') : undefined
      const proposal = child?.proposals?.find(item => item.id === proposal_id)
      if (!proposal || !child) throw new Error('此子任务提案不属于当前轮次或尚未完成。')
      const mergeId = `delegate-merge:${proposal.id}`
      const existing = await options.findMerge(mergeId)
      if (existing) return existing
      if (await options.rejected(mergeId)) throw new Error('用户未批准合并此子任务补丁。')
      await options.verifyBase([proposal.versionId])
      if (!await options.approve(toolCallId, { file: proposal.file, versionId: proposal.versionId, childLabel: child.label, patch: proposal.patch }, signal)) {
        signal?.throwIfAborted()
        await options.reject(mergeId)
        throw new Error('用户未批准合并此子任务补丁。')
      }
      signal?.throwIfAborted()
      return options.applyPatch(mergeId, proposal.patch, proposal.versionId, signal)
    },
  }
}
