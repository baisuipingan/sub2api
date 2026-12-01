import { afterEach, describe, expect, it, vi } from 'vitest'
import { chooseNativeDirectory, disconnectNativeDirectory, runNativeDirectoryAction } from '../directory'

const userId = 41
const sessionId = 'directory-test'
const path = 'notes.txt'
const patch = '*** Begin Patch\n*** Update File: notes.txt\n-old\n+new\n*** End Patch'

function fixture(mode: 'read' | 'readwrite' = 'readwrite') {
  let content = 'old\n'
  let draft = ''
  let permitted = true
  const writer = {
    write: vi.fn(async bytes => { draft = new TextDecoder().decode(bytes) }),
    close: vi.fn(async () => { content = draft }),
    abort: vi.fn(async () => { draft = '' }),
  }
  const file = { kind: 'file', name: path,
    getFile: vi.fn(async () => {
      const encoded = new TextEncoder().encode(content)
      return { size: encoded.length, arrayBuffer: async () => encoded.buffer }
    }),
    createWritable: vi.fn(async () => writer), isSameEntry: vi.fn(async () => true) }
  const root = { name: 'chosen-folder', queryPermission: vi.fn(async () => permitted ? 'granted' : 'denied'),
    getDirectoryHandle: vi.fn(), getFileHandle: vi.fn(async () => file),
    async *values() { yield file; yield { kind: 'file', name: '.env' } } }
  const picker = vi.fn(async () => root)
  vi.stubGlobal('showDirectoryPicker', picker)
  const deps = { signal: new AbortController().signal, assertAccount: vi.fn(), approve: vi.fn(async () => true) }
  const select = () => chooseNativeDirectory(userId, sessionId, mode, deps.assertAccount, deps.signal)
  return { deps, select, root, picker, file, writer, read: () => content,
    change: (text: string) => { content = text }, revoke: () => { permitted = false } }
}

afterEach(() => { disconnectNativeDirectory(userId); vi.unstubAllGlobals() })

describe('authorized local directory', () => {
  it('uses the browser picker and rejects unsafe paths, foreign sessions, and withdrawn permission', async () => {
    const f = fixture('read')
    const grant = await f.select()
    expect(f.picker).toHaveBeenCalledWith({ mode: 'read' })
    const run = (action: Parameters<typeof runNativeDirectoryAction>[4]) =>
      runNativeDirectoryAction(userId, sessionId, grant.id, 'operation', action, f.deps)
    await expect(run({ kind: 'list' })).resolves.toMatchObject({ entries: [{ path, kind: 'file' }] })
    await expect(run({ kind: 'read', path: '../notes.txt' })).rejects.toThrow()
    await expect(run({ kind: 'read', path: '.env' })).rejects.toThrow()
    await expect(runNativeDirectoryAction(userId, 'another-session', grant.id, 'op', { kind: 'list' }, f.deps)).rejects.toThrow('已失效')
    expect(f.root.getFileHandle).not.toHaveBeenCalled()
    f.revoke()
    await expect(run({ kind: 'read', path })).rejects.toThrow('缺少')
  })

  it('binds the approval to the exact base and patch, and does not repeat a committed write', async () => {
    const f = fixture()
    const grant = await f.select()
    const run = (action: Parameters<typeof runNativeDirectoryAction>[4]) =>
      runNativeDirectoryAction(userId, sessionId, grant.id, 'operation', action, f.deps)
    const result = await run({ kind: 'read', path })
    if (!('sha256' in result)) throw new Error('missing file digest')
    const action = { kind: 'patch' as const, path, base_sha256: result.sha256, patch }
    await expect(run(action)).resolves.toMatchObject({ path })
    await expect(run(action)).resolves.toMatchObject({ path })
    expect(f.deps.approve).toHaveBeenCalledTimes(1)
    expect(f.deps.approve).toHaveBeenCalledWith(expect.objectContaining({ directory: 'chosen-folder', path, baseSha256: result.sha256, patch }), expect.any(AbortSignal))
    expect(f.file.createWritable).toHaveBeenCalledWith({ mode: 'exclusive' })
    expect(f.writer.close).toHaveBeenCalledTimes(1)
    expect(f.read()).toBe('new\n')
  })

  it('aborts its staged writer when another application changes the file before commit', async () => {
    const f = fixture()
    const grant = await f.select()
    const run = (action: Parameters<typeof runNativeDirectoryAction>[4]) =>
      runNativeDirectoryAction(userId, sessionId, grant.id, 'operation', action, f.deps)
    const result = await run({ kind: 'read', path })
    if (!('sha256' in result)) throw new Error('missing file digest')
    f.writer.write.mockImplementationOnce(async () => { f.change('external change\n') })
    await expect(run({ kind: 'patch', path, base_sha256: result.sha256, patch })).rejects.toThrow('保存前文件已发生变化')
    expect(f.writer.abort).toHaveBeenCalledTimes(1)
    expect(f.writer.close).not.toHaveBeenCalled()
    expect(f.read()).toBe('external change\n')
  })

  it('never writes after removing a grant during approval', async () => {
    const f = fixture()
    const grant = await f.select()
    const run = (action: Parameters<typeof runNativeDirectoryAction>[4]) =>
      runNativeDirectoryAction(userId, sessionId, grant.id, 'operation', action, f.deps)
    const result = await run({ kind: 'read', path })
    if (!('sha256' in result)) throw new Error('missing file digest')
    f.deps.approve.mockImplementationOnce(async () => { disconnectNativeDirectory(userId, sessionId); return true })
    await expect(run({ kind: 'patch', path, base_sha256: result.sha256, patch })).rejects.toHaveProperty('name', 'AbortError')
    expect(f.file.createWritable).not.toHaveBeenCalled()
  })
})
