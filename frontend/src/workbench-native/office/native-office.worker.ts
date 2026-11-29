import entryModule from '../../../../services/workbench-office-tools/workbench_office_tools/__init__.py?raw'
import browserModule from '../../../../services/workbench-office-tools/workbench_office_tools/browser.py?raw'
import filesModule from '../../../../services/workbench-office-tools/workbench_office_tools/files.py?raw'
import operationsModule from '../../../../services/workbench-office-tools/workbench_office_tools/operations.py?raw'
import wordModule from '../../../../services/workbench-office-tools/workbench_office_tools/word.py?raw'
import xlsxModule from '../../../../services/workbench-office-tools/workbench_office_tools/xlsx.py?raw'
import pptxModule from '../../../../services/workbench-office-tools/workbench_office_tools/pptx.py?raw'
import { path, packages } from './runtime-manifest.json'
import { BrowserOfficeError, describeOfficeAction, imageExtension, validateOfficeRequest, type OfficeJob, type OfficeReply, type OfficeResult } from './protocol'

interface Pyodide {
  FS: {
    mkdirTree(path: string): void
    writeFile(path: string, data: string | Uint8Array): void
    readFile(path: string): Uint8Array
  }
  loadPackage(files: string[]): Promise<void>
  runPython(code: string): unknown
}

type PyodideModule = { loadPyodide(options: { indexURL: string }): Promise<Pyodide> }
type PythonResult = { status: OfficeResult['status']; summary: OfficeResult['summary']; filename?: string }

const worker = globalThis as unknown as {
  location: Location
  onmessage: (event: MessageEvent<OfficeJob>) => void
  postMessage(message: OfficeReply, transfer?: Transferable[]): void
}
const assetBase = new URL(`${import.meta.env.BASE_URL}${path}`, worker.location.origin)
const sources: Record<string, string> = {
  '__init__.py': entryModule,
  'browser.py': browserModule,
  'files.py': filesModule,
  'operations.py': operationsModule,
  'word.py': wordModule,
  'xlsx.py': xlsxModule,
  'pptx.py': pptxModule,
}
let runtime: Promise<Pyodide> | undefined
const loadedFormats = new Set<keyof typeof packages>()

async function initialize() {
  const loader = new URL('pyodide.mjs', assetBase).href
  const { loadPyodide } = await import(/* @vite-ignore */ loader) as PyodideModule
  const python = await loadPyodide({ indexURL: assetBase.href })
  const sourceDirectory = '/home/pyodide/workbench_office_tools'
  python.FS.mkdirTree(sourceDirectory)
  for (const [name, code] of Object.entries(sources)) python.FS.writeFile(`${sourceDirectory}/${name}`, code)
  python.runPython('from shutil import rmtree as _office_remove\nfrom workbench_office_tools.browser import process as _office_process')
  return python
}

async function ready(format: keyof typeof packages) {
  runtime ??= initialize().catch((error) => {
    runtime = undefined
    throw error
  })
  try {
    const python = await runtime
    if (!loadedFormats.has(format)) {
      await python.loadPackage(packages[format].map((name) => new URL(name, assetBase).href))
      loadedFormats.add(format)
    }
    return python
  } catch {
    throw new BrowserOfficeError('OFFICE_UNAVAILABLE', '浏览器无法加载办公组件，请重试。')
  }
}

async function execute(job: OfficeJob) {
  const request = job.input
  if (!Number.isSafeInteger(job.id)) throw new BrowserOfficeError('INVALID_ARGUMENT', '办公操作编号无效。')
  const action = describeOfficeAction(request.action)
  const { argumentsJSON, attachmentIDs } = validateOfficeRequest(request)
  const python = await ready(action.format)
  const directory = `/tmp/hahacode-office-${job.id}`
  python.FS.mkdirTree(directory)
  try {
    if (request.source) {
      python.FS.writeFile(`${directory}/source${action.source}`, new Uint8Array(request.source.bytes))
    }
    const attachments = Object.fromEntries(attachmentIDs.map((id, index) => {
      const file = request.attachments![id]
      const filename = `attachment-${index}${imageExtension(file.name)}`
      python.FS.writeFile(`${directory}/${filename}`, new Uint8Array(file.bytes))
      return [id, filename]
    }))
    python.FS.writeFile(`${directory}/request.json`, JSON.stringify({
      action: request.action,
      args: JSON.parse(argumentsJSON),
      name: request.source?.name || '',
      attachments,
    }))
    const metadata = JSON.parse(python.runPython(`_office_process(${JSON.stringify(directory)})`) as string) as
      PythonResult | { error: { code: string; message: string } }
    if ('error' in metadata) throw new BrowserOfficeError(metadata.error.code, metadata.error.message)
    const result: OfficeResult = { status: metadata.status, summary: metadata.summary }
    if (metadata.filename) {
      const bytes = python.FS.readFile(`${directory}/output${action.output}`)
      result.file = { name: metadata.filename, bytes: bytes.buffer.slice(bytes.byteOffset, bytes.byteOffset + bytes.byteLength) as ArrayBuffer }
    }
    return result
  } finally {
    python.runPython(`_office_remove(${JSON.stringify(directory)}, ignore_errors=True)`)
  }
}

worker.onmessage = async ({ data }) => {
  try {
    const result = await execute(data)
    worker.postMessage({ id: data.id, result }, result.file ? [result.file.bytes] : [])
  } catch (error) {
    const detail = error instanceof BrowserOfficeError
      ? { code: error.code, message: error.message }
      : { code: 'OFFICE_FAILED', message: '无法处理此文件或操作。请检查格式或缩小操作范围。' }
    worker.postMessage({ id: data.id, error: detail })
  }
}
