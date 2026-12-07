// @vitest-environment node
import { beforeEach, describe, expect, it, vi } from 'vitest'
import { checkDelegatedWorkspace, createMergeChildPatchTool, createProposePatchTool, type DelegatedPatch } from './delegatedEdits'
import type { NativeDelegationReceipt } from './readonlyDelegation'
import type { NativeSessionLease } from './workspace'

const version = {
  id: 'base-version', resourceId: 'file-resource', name: 'notes.md', mime: 'text/plain', bytes: 8,
  sha256: '0'.repeat(64), source: 'upload' as const, createdAt: '2026-12-02T00:00:00.000Z', inLibrary: false,
}
const patch = '*** Begin Patch\n*** Update File: notes.md\n@@\n-state A\n+state B\n*** End Patch'
const nativeFile = new File(['state A\n'], version.name)

describe('delegated workspace edits', () => {
  const lease = {
    listFiles: vi.fn(async () => [version]),
    listHiddenFileIds: vi.fn(async () => [] as string[]),
    listConversationFiles: vi.fn(async () => [] as Awaited<ReturnType<NativeSessionLease['listConversationFiles']>>),
    readFile: vi.fn(async () => nativeFile),
  }
  beforeEach(() => {
    vi.clearAllMocks()
    lease.listFiles.mockResolvedValue([version])
    lease.listHiddenFileIds.mockResolvedValue([])
    lease.listConversationFiles.mockResolvedValue([])
  })

  it('stages only an exact assigned current file and verifies the compared text without changing it', async () => {
    const stage = vi.fn(async (_value: DelegatedPatch) => {})
    const checkFiles = checkDelegatedWorkspace(lease as unknown as NativeSessionLease)
    const tool = createProposePatchTool([version.id], { checkFiles, readFile: lease.readFile }, stage)
    await expect(tool.execute('unknown', { version_id: 'another-version', patch })).rejects.toThrow('超出')
    await expect(tool.execute('other-file', { version_id: version.id, patch: patch.replace('notes.md', 'other.md') })).rejects.toThrow('文件名')
    await expect(tool.execute('stale', { version_id: version.id, patch: patch.replace('state A', 'wrong line') })).rejects.toThrow()
    expect(stage).not.toHaveBeenCalled()
    const result = await tool.execute('valid', { version_id: version.id, patch })
    expect(result).toMatchObject({ terminate: true, details: { file: 'notes.md', version_id: version.id } })
    expect(stage).toHaveBeenCalledWith({ id: expect.any(String), file: 'notes.md', versionId: version.id, patch })
    expect(await nativeFile.text()).toBe('state A\n')
    lease.listFiles.mockResolvedValueOnce([version, { ...version, id: 'new-version', parentVersionId: version.id } as typeof version])
    await expect(tool.execute('superseded', { version_id: version.id, patch })).rejects.toThrow('最新')
  })

  it('requires user approval, remembers refusal, and reuses the same commit receipt for a repeated merge', async () => {
    const receipt: NativeDelegationReceipt = { version: 1, runs: [{
      id: 'child', label: 'Child proposal', status: 'completed', model_calls: 1, tool_calls: 1,
      proposals: [{ id: 'proposal', file: 'notes.md', versionId: version.id, patch }],
    }] }
    let refused = false
    const output = { content: [{ type: 'text' as const, text: 'committed' }], details: undefined }
    const getReceipt = vi.fn(async (id: string) => id === 'delegation' ? receipt : undefined)
    const approve = vi.fn(async (_id, _proposal) => false)
    const applyPatch = vi.fn(async (_id, _patch, _version, _signal) => output)
    const verifyBase = vi.fn(async (_ids: readonly string[]) => [version])
    const findMerge = vi.fn(async (_id: string) => undefined as typeof output | undefined)
    const tool = createMergeChildPatchTool({
      getReceipt, approve, applyPatch, verifyBase, findMerge,
      rejected: async () => refused, reject: async () => { refused = true },
    })
    const args = { delegation_id: 'delegation', child_id: 'child', proposal_id: 'proposal' }
    await expect(tool.execute('unrelated', { ...args, delegation_id: 'other-turn' })).rejects.toThrow('当前轮次')
    await expect(tool.execute('denied', args)).rejects.toThrow('未批准')
    expect(approve).toHaveBeenCalledWith('denied', { file: 'notes.md', versionId: version.id, childLabel: 'Child proposal', patch }, undefined)
    await expect(tool.execute('replayed-denial', args)).rejects.toThrow('未批准')
    expect(approve).toHaveBeenCalledOnce()
    expect(applyPatch).not.toHaveBeenCalled()
    refused = false
    approve.mockResolvedValueOnce(true)
    expect(await tool.execute('allowed', args)).toEqual(output)
    expect(applyPatch).toHaveBeenCalledWith('delegate-merge:proposal', patch, version.id, undefined)
    findMerge.mockResolvedValueOnce(output)
    expect(await tool.execute('replayed-success', args)).toEqual(output)
    expect(applyPatch).toHaveBeenCalledOnce()
  })
})
