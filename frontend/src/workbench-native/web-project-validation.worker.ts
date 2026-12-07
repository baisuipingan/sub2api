import { build, initialize, stop } from 'esbuild-wasm'
import { bundleWebProject, inspectWebProject } from './webProjectCompiler'
import type { WebProjectSource } from './webProjectValidation'

self.onmessageerror = () => self.postMessage({ failed: true })

self.addEventListener('message', function start({ data }: MessageEvent<{ entry: string; sources: WebProjectSource[]; bundle?: boolean }>) {
  self.removeEventListener('message', start)
  void compile(data.entry, data.sources, data.bundle === true)
})

async function loadCompiler() {
  const bytes = await new Promise<ArrayBuffer>(resolve => {
    self.addEventListener('message', ({ data }: MessageEvent<{ bytes: ArrayBuffer }>) => resolve(data.bytes), { once: true })
    self.postMessage({ load: true })
  })
  await initialize({ wasmModule: await WebAssembly.compile(bytes), worker: false })
}

async function compile(entry: string, sources: WebProjectSource[], bundle: boolean) {
  let started: Promise<void> | undefined
  try {
    const runBuild: typeof build = async options => {
      started ??= loadCompiler()
      await started
      return build(options)
    }
    self.postMessage(bundle ? await bundleWebProject(entry, sources, runBuild) :
      { report: await inspectWebProject(entry, sources, runBuild) })
  } catch {
    self.postMessage({ failed: true })
  } finally {
    if (started) await stop()
  }
}
