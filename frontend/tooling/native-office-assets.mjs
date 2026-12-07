import { createHash } from 'node:crypto'
import { mkdir, mkdtemp, readFile, rename, rm, writeFile } from 'node:fs/promises'
import { resolve } from 'node:path'
import { gzip } from 'node:zlib'
import { promisify } from 'node:util'
import runtime from '../src/workbench-native/office/runtime-manifest.json'

const workerPolicy = "default-src 'none'; script-src 'self' 'wasm-unsafe-eval'; connect-src 'self'; base-uri 'none'; object-src 'none'; frame-ancestors 'none'"
const devWorkerPath = '/src/workbench-native/office/native-office.worker.ts'
const builtWorkerPath = /^\/assets\/native-office\.worker-[A-Za-z0-9_-]{8}\.js$/
const localNotices = ['SOURCES.txt', 'LICENSE-openpyxl.txt', 'LICENSE-et-xmlfile.txt', 'LICENSE-et-xmlfile-CPython.txt']
const compressAsset = promisify(gzip)

function officeAssetType(filename) {
  if (filename.endsWith('.mjs')) return 'text/javascript; charset=utf-8'
  if (filename.endsWith('.wasm')) return 'application/wasm'
  if (filename.endsWith('.json')) return 'application/json; charset=utf-8'
  if (filename.endsWith('.txt')) return 'text/plain; charset=utf-8'
  if (filename.endsWith('.zip')) return 'application/zip'
  return 'application/octet-stream'
}

function verified(bytes, asset) {
  return bytes.length === asset.bytes && createHash('sha256').update(bytes).digest('hex') === asset.sha256
}

async function loadAsset(cache, filename, asset) {
  const path = resolve(cache, filename)
  let bytes = await readFile(path).catch((error) => {
    if (error.code !== 'ENOENT') throw error
  })
  if (bytes && verified(bytes, asset)) return bytes

  const response = await fetch(asset.url, { signal: AbortSignal.timeout(45000) })
  if (!response.ok) throw new Error(`Cannot fetch Office asset ${filename} (${response.status})`)
  bytes = Buffer.from(await response.arrayBuffer())
  if (!verified(bytes, asset)) throw new Error(`Office asset integrity mismatch for ${filename}`)

  const temporary = await mkdtemp(resolve(cache, '.download-'))
  try {
    const pending = resolve(temporary, filename)
    await writeFile(pending, bytes)
    await rename(pending, path)
  } finally {
    await rm(temporary, { recursive: true, force: true })
  }
  return bytes
}

export function nativeOfficeAssets() {
  let cache
  let licensesPath
  let base
  const assets = new Map()

  function load(filename) {
    if (assets.has(filename)) return assets.get(filename)
    return loadAsset(cache, filename, runtime.files[filename])
  }

  function assetNames() {
    return [...Object.keys(runtime.files), ...localNotices].sort()
  }

  return {
    name: 'native-office-assets',
    async configResolved(config) {
      cache = resolve(config.root, 'node_modules/.cache', runtime.path)
      licensesPath = resolve(config.root, 'tooling/native-office-licenses')
      base = config.base
      await Promise.all(localNotices.map(async (filename) => assets.set(filename, await readFile(resolve(licensesPath, filename)))))
      const hashes = assetNames().map((filename) => runtime.files[filename]?.sha256 || createHash('sha256').update(assets.get(filename)).digest('hex'))
      const version = createHash('sha256').update(hashes.join('')).digest('hex').slice(0, 16)
      if (runtime.path !== `assets/native-office-${version}/`) {
        throw new Error(`Update the Office asset path to assets/native-office-${version}/ to match its content hashes.`)
      }
    },
    configureServer(server) {
      server.middlewares.use(async (req, res, next) => {
        const path = new URL(req.url, 'http://localhost').pathname
        if (path === `${base.slice(0, -1)}${devWorkerPath}`) {
          res.setHeader('Content-Security-Policy', workerPolicy)
        }

        const prefix = `${base}${runtime.path}`
        if (!path.startsWith(prefix)) return next()
        const filename = path.slice(prefix.length)
        if (!Object.hasOwn(runtime.files, filename) && !localNotices.includes(filename)) {
          res.statusCode = 404
          return res.end()
        }
        if (req.method !== 'GET' && req.method !== 'HEAD') {
          res.statusCode = 405
          res.setHeader('Allow', 'GET, HEAD')
          return res.end()
        }
        try {
          await mkdir(cache, { recursive: true })
          const bytes = await load(filename)
          res.setHeader('Content-Type', officeAssetType(filename))
          res.setHeader('Content-Length', bytes.length)
          res.setHeader('Cache-Control', 'public, max-age=31536000, immutable')
          res.setHeader('X-Content-Type-Options', 'nosniff')
          res.end(req.method === 'HEAD' ? undefined : bytes)
        } catch (error) {
          server.config.logger.error(`Browser Office assets: ${error.message}`)
          res.statusCode = 502
          res.end('Office runtime asset unavailable')
        }
      })
    },
    configurePreviewServer(server) {
      server.middlewares.use((req, res, next) => {
        const path = new URL(req.url, 'http://localhost').pathname
        if (builtWorkerPath.test(path.slice(base.length - 1))) {
          res.setHeader('Content-Security-Policy', workerPolicy)
        }
        next()
      })
    },
    async generateBundle() {
      await mkdir(cache, { recursive: true })
      await Promise.all(assetNames().map(async (filename) => {
        const fileName = `${runtime.path}${filename}`
        const source = await load(filename)
        this.emitFile({ type: 'asset', fileName, source })
        if (/\.(wasm|mjs|json)$/.test(filename)) {
          this.emitFile({ type: 'asset', fileName: `${fileName}.gz`, source: await compressAsset(source, { level: 9 }) })
        }
      }))
    },
  }
}
