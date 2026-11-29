import { afterEach, describe, expect, it, vi } from 'vitest'
import { BrowserOfficeClient, OFFICE_FILE_BYTES, type OfficeRequest } from './client'
import type { OfficeJob, OfficeReply } from './protocol'

class TestWorker extends EventTarget {
  static instances: TestWorker[] = []
  send = vi.fn<(job: OfficeJob) => void>()
  terminate = vi.fn()

  constructor() {
    super()
    TestWorker.instances.push(this)
  }

  postMessage(job: OfficeJob) {
    this.send(job)
  }

  reply(jobIndex: number, fields: Omit<Extract<OfficeReply, { result: unknown }>, 'id'>) {
    const id = this.send.mock.calls[jobIndex][0].id
    this.dispatchEvent(new MessageEvent('message', { data: { id, ...fields } }))
  }
}

const request: OfficeRequest = { action: 'create_docx', args: { name: '本机.docx', title: '中文', paragraphs: ['测试'] } }
const result = { result: { status: 'completed' as const, summary: { verified: true } } }

afterEach(() => {
  vi.unstubAllGlobals()
  vi.useRealTimers()
  TestWorker.instances = []
})

describe('browser Office Worker client', () => {
  it('serializes jobs, discards aborted work and replaces its worker', async () => {
    vi.stubGlobal('Worker', TestWorker)
    const office = new BrowserOfficeClient()
    try {
      const cancel = new AbortController()
      const aborted = office.run(request, cancel.signal)
      const pending = office.run(request)
      const [original] = TestWorker.instances
      expect(original.send).toHaveBeenCalledTimes(1)
      cancel.abort()
      await expect(aborted).rejects.toMatchObject({ name: 'AbortError' })
      expect(original.terminate).toHaveBeenCalledOnce()
      original.reply(0, result)
      const [, replacement] = TestWorker.instances
      replacement.reply(0, result)
      await expect(pending).resolves.toEqual(result.result)
    } finally {
      office.dispose()
    }
  })

  it('passes exactly the referenced attachments and retains the source buffer', async () => {
    vi.stubGlobal('Worker', TestWorker)
    const office = new BrowserOfficeClient()
    try {
      const bytes = new Uint8Array([1, 2, 3]).buffer
      const pending = office.run({
        action: 'edit_pptx', args: { replace_images: [{ image_version_id: 'image' }] },
        source: { name: '原件.pptx', bytes },
        attachments: { image: { name: '替换.png', bytes }, unrelated: { name: '其他.png', bytes } },
      })
      const [worker] = TestWorker.instances
      expect(Object.keys(worker.send.mock.calls[0][0].input.attachments ?? {})).toEqual(['image'])
      expect(bytes.byteLength).toBe(3)
      worker.reply(0, result)
      await pending
    } finally {
      office.dispose()
    }
  })

  it('rejects out-of-range bytes before starting a Worker', async () => {
    vi.stubGlobal('Worker', TestWorker)
    const office = new BrowserOfficeClient()
    await expect(office.run({
      action: 'read_xlsx', args: {}, source: { name: '超限.xlsx', bytes: new ArrayBuffer(OFFICE_FILE_BYTES + 1) },
    })).rejects.toMatchObject({ code: 'FILE_TOO_LARGE' })
    expect(TestWorker.instances).toHaveLength(0)
    office.dispose()
  })
})
