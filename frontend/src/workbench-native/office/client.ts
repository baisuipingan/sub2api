import { BrowserOfficeError, validateOfficeRequest, type OfficeJob, type OfficeReply, type OfficeRequest, type OfficeResult } from './protocol'

export { BrowserOfficeError, OFFICE_FILE_BYTES, officeAttachmentIDs } from './protocol'
export type { OfficeActionName, OfficeFile, OfficeRequest, OfficeResult } from './protocol'

interface PendingJob extends OfficeJob {
  resolve: (value: OfficeResult) => void
  reject: (reason: unknown) => void
  unsubscribe: () => void
}

const OPERATION_TIMEOUT_MS = 60000
const WORKER_IDLE_MS = 60000

export class BrowserOfficeClient {
  private worker?: Worker
  private active?: PendingJob
  private queue: PendingJob[] = []
  private nextId = 0
  private operationTimer?: ReturnType<typeof setTimeout>
  private idleTimer?: ReturnType<typeof setTimeout>
  private disposed = false

  async run(input: OfficeRequest, signal?: AbortSignal): Promise<OfficeResult> {
    signal?.throwIfAborted()
    if (this.disposed) throw new DOMException('办公工作区已关闭。', 'AbortError')
    const { argumentsJSON, attachmentIDs } = validateOfficeRequest(input)
    const source = input.source && { name: input.source.name, bytes: input.source.bytes }
    const attachments = Object.fromEntries(attachmentIDs.map((id) => {
      const file = input.attachments![id]
      return [id, { name: file.name, bytes: file.bytes }]
    }))
    return new Promise((resolve, reject) => {
      const id = ++this.nextId
      const abort = () => this.cancel(id, signal?.reason)
      signal?.addEventListener('abort', abort, { once: true })
      this.queue.push({
        id,
        input: { action: input.action, args: JSON.parse(argumentsJSON), source, attachments },
        resolve,
        reject,
        unsubscribe: () => signal?.removeEventListener('abort', abort),
      })
      this.dispatch()
    })
  }

  dispose() {
    this.disposed = true
    const jobs = this.queue.splice(0)
    if (this.active) jobs.unshift(this.active)
    this.active = undefined
    this.terminateWorker()
    for (const job of jobs) {
      job.unsubscribe()
      job.reject(new DOMException('办公工作区已关闭。', 'AbortError'))
    }
  }

  private cancel(id: number, reason = new DOMException('办公操作已取消。', 'AbortError')) {
    if (this.active?.id === id) {
      this.failActive(reason, true)
      return
    }
    const index = this.queue.findIndex((job) => job.id === id)
    if (index < 0) return
    const [job] = this.queue.splice(index, 1)
    job.unsubscribe()
    job.reject(reason)
  }

  private dispatch() {
    if (this.active || this.disposed) return
    clearTimeout(this.idleTimer)
    const job = this.queue.shift()
    if (!job) {
      if (this.worker) this.idleTimer = setTimeout(() => this.terminateWorker(), WORKER_IDLE_MS)
      return
    }
    this.active = job
    try {
      const worker = this.worker ?? this.startWorker()
      const message: OfficeJob = { id: job.id, input: job.input }
      worker.postMessage(message)
      this.operationTimer = setTimeout(() => {
        this.failActive(new BrowserOfficeError('OFFICE_TIMEOUT', '浏览器处理超时，请缩小文件或操作范围后再试。'), true)
      }, OPERATION_TIMEOUT_MS)
    } catch {
      this.failActive(new BrowserOfficeError('OFFICE_UNAVAILABLE', '无法启动浏览器办公工具。'), true)
    }
  }

  private startWorker() {
    const worker = new Worker(new URL('./native-office.worker.ts', import.meta.url), { type: 'module' })
    this.worker = worker
    worker.addEventListener('message', (event: MessageEvent<OfficeReply>) => {
      const job = this.active
      const reply = event.data
      if (this.worker !== worker || !job || job.id !== reply.id) return
      if ('error' in reply) {
        this.failActive(new BrowserOfficeError(reply.error.code, reply.error.message), false)
        return
      }
      this.finish(job)
      job.resolve(reply.result)
    })
    const workerFailed = (event: Event) => {
      if (this.worker !== worker) return
      event.preventDefault()
      this.failActive(new BrowserOfficeError('OFFICE_UNAVAILABLE', '浏览器办公工具已停止，可重新操作。'), true)
    }
    worker.addEventListener('error', workerFailed)
    worker.addEventListener('messageerror', workerFailed)
    return worker
  }

  private finish(job: PendingJob) {
    clearTimeout(this.operationTimer)
    job.unsubscribe()
    this.active = undefined
    this.dispatch()
  }

  private failActive(error: unknown, terminate: boolean) {
    if (terminate) this.terminateWorker()
    const job = this.active
    if (!job) return
    this.finish(job)
    job.reject(error)
  }

  private terminateWorker() {
    clearTimeout(this.operationTimer)
    clearTimeout(this.idleTimer)
    this.worker?.terminate()
    this.worker = undefined
  }
}
