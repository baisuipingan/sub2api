import type { BuildResult, Message, OnResolveArgs, Plugin } from 'esbuild-wasm'
import type { DefaultTreeAdapterTypes } from 'parse5'
import type { WebProjectBundle, WebProjectDiagnostic, WebProjectReport, WebProjectSource } from './webProjectValidation'
import { maxWorkbenchHTMLPreviewBytes } from '@/utils/workbenchHTML'

type Build = typeof import('esbuild-wasm').build
type Element = DefaultTreeAdapterTypes.Element
type Root = { path: string; resolveFrom: string; contents?: string; line?: number; module?: boolean; element?: Element; external?: boolean }
const htmlExtension = /\.html?$/i
const scriptExtension = /\.(?:[cm]?[jt]s|[jt]sx)$/i
const maxDiagnostics = 24
const maxUnits = 20
const scriptTypes = new Set(['', 'module', 'text/javascript', 'application/javascript', 'text/ecmascript', 'application/ecmascript'])
const mediaTypes = new Map(Object.entries({
  png: 'image/png', jpg: 'image/jpeg', jpeg: 'image/jpeg', gif: 'image/gif', svg: 'image/svg+xml', webp: 'image/webp',
  avif: 'image/avif', ico: 'image/x-icon', wav: 'audio/wav', mp3: 'audio/mpeg', ogg: 'audio/ogg', mp4: 'video/mp4',
  webm: 'video/webm', vtt: 'text/vtt',
}))

function localReference(value: string, importer: string): { type: 'local'; path: string } |
  { type: 'embedded' | 'external' | 'bad_path' } {
  if (!value.trim() || value.startsWith('#') || /^data:/i.test(value)) return { type: 'embedded' }
  if (/^(?:[a-z][a-z\d+.-]*:|\/\/)/i.test(value)) return { type: 'external' }
  const direct = value.startsWith('/')
  let path: string
  try { path = decodeURIComponent(value.split(/[?#]/, 1)[0]!) }
  catch { return { type: 'bad_path' } }
  if (!path || /[%?:#\\]/.test(path) || [...path].some(character => character.charCodeAt(0) < 32)) return { type: 'bad_path' }
  const base = direct ? [] : importer.split('/').slice(0, -1)
  for (const segment of path.split('/')) {
    if (!segment || segment === '.') continue
    if (segment === '..') {
      if (!base.length) return { type: 'bad_path' }
      base.pop()
    } else base.push(segment)
  }
  return base.length ? { type: 'local', path: base.join('/') } : { type: 'bad_path' }
}

function loader(path: string) {
  const extension = path.slice(path.lastIndexOf('.') + 1).toLowerCase()
  if (extension === 'css' || extension === 'json' || extension === 'jsx' || extension === 'tsx') return extension
  if (extension === 'cts' || extension === 'mts' || extension === 'ts') return 'ts'
  return scriptExtension.test(path) ? 'js' : 'dataurl'
}

function projectPlugin(root: Root, files: ReadonlyMap<string, ArrayBuffer>): Plugin {
  const virtual = 'workbench-project'
  return {
    name: virtual,
    setup(build) {
      build.onResolve({ filter: /.*/ }, args => {
        if (args.kind === 'entry-point') return { path: root.path, namespace: virtual }
        const from = args.importer === root.path ? root.resolveFrom : args.importer
        if (args.kind === 'url-token' && (/^data:/i.test(args.path) || args.path.startsWith('#'))) {
          return { path: args.path, external: true }
        }
        const reference = localReference(args.path, from)
        const relativeImport = /^(?:\.{1,2}\/|\/)/.test(args.path)
        if (reference.type !== 'local' || (!relativeImport && !isCssReference(args.kind))) {
          return { errors: [{ text: `Unsupported project dependency: ${args.path.slice(0, 180)}` }] }
        }
        const candidates = [reference.path]
        if (!/\.[^/]+$/.test(reference.path)) {
          for (const extension of ['.ts', '.tsx', '.js', '.mjs', '.jsx', '.json']) candidates.push(reference.path + extension)
          for (const extension of ['.ts', '.tsx', '.js']) candidates.push(`${reference.path}/index${extension}`)
        }
        const path = candidates.find(candidate => files.has(candidate))
        return path ? { path, namespace: virtual } : { errors: [{ text: `Missing local dependency: ${reference.path}` }] }
      })
      build.onLoad({ filter: /.*/, namespace: virtual }, args => {
        if (args.path === root.path && root.contents !== undefined) return { contents: root.contents, loader: loader(root.path) }
        const bytes = files.get(args.path)
        const kind = loader(args.path)
        if (!bytes) return { errors: [{ text: 'Missing source file.' }] }
        if (kind === 'dataurl') return { contents: new Uint8Array(bytes), loader: kind }
        try { return { contents: decodeSource(bytes), loader: kind } }
        catch { return { errors: [{ text: 'Source is not valid UTF-8 text.' }] } }
      })
    },
  }
}

function isCssReference(kind: OnResolveArgs['kind']) {
  return kind === 'import-rule' || kind === 'composes-from' || kind === 'url-token'
}

function decodeSource(bytes: ArrayBuffer) {
  const text = new TextDecoder('utf-8', { fatal: true }).decode(bytes)
  if (text.includes('\0')) throw new Error('Invalid UTF-8 source')
  return text
}

function dataUrl(type: string, bytes: Uint8Array) {
  let binary = ''
  for (let offset = 0; offset < bytes.length; offset += 8_192) {
    binary += String.fromCharCode(...bytes.subarray(offset, offset + 8_192))
  }
  return `data:${type};base64,${btoa(binary)}`
}

function* elements(parent: DefaultTreeAdapterTypes.ParentNode): Generator<Element> {
  const children = [...parent.childNodes].reverse()
  for (let child = children.pop(); child; child = children.pop()) {
    if (!('tagName' in child)) continue
    yield child
    for (let index = child.childNodes.length - 1; index >= 0; index--) children.push(child.childNodes[index]!)
  }
}

export async function inspectWebProject(entry: string, sources: WebProjectSource[], build: Build): Promise<WebProjectReport> {
  return (await compileProject(entry, sources, build, false)).report
}

export async function bundleWebProject(entry: string, sources: WebProjectSource[], build: Build): Promise<WebProjectBundle> {
  return compileProject(entry, sources, build, true)
}

async function compileProject(entry: string, sources: WebProjectSource[], build: Build, bundle: boolean): Promise<WebProjectBundle> {
  const files = new Map(sources.map(source => [source.path, source.bytes]))
  const checked = new Set<string>([entry])
  const html = htmlExtension.test(entry)
  const roots = new Map<string, Root>()
  const report: WebProjectReport = { entry, structure: html ? 'passed' : 'not_applicable', build: 'not_applicable',
    runtime: 'not_run', files_checked: 0, diagnostics: [], errors: 0, warnings: 0 }
  const parse5 = html ? await import('parse5') : undefined
  let document: DefaultTreeAdapterTypes.Document | undefined
  let moduleCount = 0
  const encoder = new TextEncoder()
  let remainingOutput = maxWorkbenchHTMLPreviewBytes
  function reserveOutput(bytes: number) {
    if (bytes > remainingOutput) return false
    remainingOutput -= bytes
    return true
  }
  function diagnostic(problem: WebProjectDiagnostic) {
    if (problem.level === 'error') {
      report.errors++
      if (problem.check === 'structure') report.structure = 'failed'
      else report.build = 'failed'
    } else report.warnings++
    if (report.diagnostics.length < maxDiagnostics) report.diagnostics.push({
      ...problem, path: problem.path.slice(0, 240), message: problem.message.slice(0, 240),
    })
  }
  function addRoot(root: Root) {
    const key = bundle ? String(roots.size) : JSON.stringify([root.path, Boolean(root.module)])
    if (roots.has(key)) return
    if (roots.size >= maxUnits) {
      diagnostic({ check: 'build', level: 'error', path: entry, message: 'Too many script and style entries. Split validation into smaller projects.' })
      return
    }
    roots.set(key, root)
  }
  if (bundle && !html) {
    diagnostic({ path: entry, check: 'build', level: 'error', message: 'An HTML entry is required to bundle a webpage.' })
    return { report }
  }
  if (parse5) {
    let source: string
    try { source = decodeSource(files.get(entry)!) }
    catch {
      diagnostic({ check: 'structure', level: 'error', path: entry, message: 'HTML is not valid UTF-8 text.' })
      return { report: { ...report, files_checked: checked.size } }
    }
    if (!source.trim()) {
      diagnostic({ check: 'structure', level: 'error', path: entry, message: 'HTML is empty.' })
      return { report: { ...report, files_checked: checked.size } }
    }
    if (bundle) reserveOutput(encoder.encode(source).length)
    document = parse5.parse(source, { sourceCodeLocationInfo: true, onParseError(error) {
      diagnostic({ check: 'structure', level: error.code === 'missing-doctype' ? 'warning' : 'error', path: entry,
        line: error.startLine, column: error.startCol, message: error.code })
    } })
    const IDs = new Set<string>()
    for (const node of elements(document)) {
      const attributes = new Map(node.attrs.map(attr => [attr.name, attr.value]))
      const line = node.sourceCodeLocation?.startLine
      const id = attributes.get('id')
      if (id) {
        if (IDs.has(id)) diagnostic({ check: 'structure', level: 'warning', path: entry, line, message: `Duplicate element ID: ${id}` })
        IDs.add(id)
      }
      const tag = node.tagName.toLowerCase()
      const rel = attributes.get('rel')?.toLowerCase().split(/\s+/) ?? []
      const inline = node.childNodes.filter((child): child is DefaultTreeAdapterTypes.TextNode => 'value' in child)
      const type = attributes.get('type')?.toLowerCase().split(';', 1)[0]?.trim() ?? ''
      const script = tag === 'script' && scriptTypes.has(type)
      const stylesheet = tag === 'link' && rel.includes('stylesheet')
      const incompatible = bundle && incompatibleElement(node, attributes, rel)
      if (incompatible) diagnostic({ check: 'build', level: 'error', path: entry, line, message: incompatible })
      if (bundle && script && type === 'module' && ++moduleCount > 1) {
        diagnostic({ check: 'build', level: 'error', path: entry, line,
          message: 'Use one module entry for the bundle so modules imported by several features only run once.' })
      }
      if (tag === 'base' && attributes.has('href')) diagnostic({ check: 'structure', level: 'error', path: entry, line,
        message: 'A base URL changes project reference resolution. Remove it before validating local dependencies.' })
      if (tag === 'script' && type === 'importmap') diagnostic({ check: 'build', level: 'error', path: entry, line,
        message: 'Import maps are outside the local build check. Use relative module imports.' })
      if (tag === 'script' && type === 'application/json' && inline.length) {
        try { JSON.parse(inline.map(child => child.value).join('')) }
        catch { diagnostic({ check: 'structure', level: 'error', path: entry, line, message: 'Invalid embedded JSON.' }) }
      }
      const references = ['script', 'img', 'source', 'video', 'audio', 'track', 'iframe', 'input', 'embed'].includes(tag)
        ? node.attrs.filter(attr => attr.name === 'src' || tag === 'video' && attr.name === 'poster')
        : tag === 'object' ? node.attrs.filter(attr => attr.name === 'data') : tag === 'link' && ['stylesheet', 'icon', 'preload', 'modulepreload']
          .some(kind => rel.includes(kind)) ? node.attrs.filter(attr => attr.name === 'href') : []
      if (attributes.has('srcset')) diagnostic({ check: 'structure', level: 'warning', path: entry, line, message: 'Responsive srcset sources require a visual check.' })
      for (const attribute of references) {
        const reference = localReference(attribute.value.trim(), entry)
        if (reference.type === 'embedded') {
          if (script || stylesheet) diagnostic({ check: 'build', level: 'error', path: entry, line,
            message: 'Embedded script and stylesheet URLs cannot be compiled. Use inline code or a local file.' })
          continue
        }
        if (reference.type !== 'local' || !files.has(reference.path)) {
          diagnostic({ check: script || stylesheet ? 'build' : 'structure', level: 'error', path: entry, line,
            message: reference.type === 'external' ? 'External dependency is unavailable in an offline project check.'
              : reference.type === 'local' ? `Missing local file: ${reference.path}` : 'Invalid project reference.' })
          continue
        }
        checked.add(reference.path)
        if (script && !scriptExtension.test(reference.path) || stylesheet && !/\.css$/i.test(reference.path)) {
          diagnostic({ check: 'build', level: 'error', path: entry, line, message: 'Script and stylesheet files require matching source extensions.' })
        } else if (script || stylesheet) addRoot({ path: reference.path, resolveFrom: reference.path, module: type === 'module', line,
          element: node, external: true })
        else if (bundle && !rel.includes('preload') && !rel.includes('modulepreload')) {
          const mime = mediaTypes.get(reference.path.split('.').pop()!.toLowerCase())
          const bytes = new Uint8Array(files.get(reference.path)!)
          if (mime && reserveOutput(mime.length + 14 + Math.ceil(bytes.length / 3) * 4)) attribute.value = dataUrl(mime, bytes)
          else diagnostic({ check: 'build', level: 'error', path: entry, line, message: mime
            ? 'Standalone HTML exceeds 2 MiB. Use smaller embedded assets.' : `Unsupported offline media: ${reference.path}` })
        }
      }
      if ((script && !attributes.has('src') || tag === 'style') && inline.length) {
        const suffix = tag === 'style' ? 'css' : 'js'
        addRoot({ path: `${entry}?inline-${line ?? 0}-${node.sourceCodeLocation?.startCol ?? 0}.${suffix}`, resolveFrom: entry,
          contents: inline.map(child => child.value).join(''), line: inline[0]?.sourceCodeLocation?.startLine ?? line,
          module: type === 'module', element: node })
      }
    }
  } else addRoot({ path: entry, resolveFrom: entry, module: true })

  for (const root of roots.values()) {
    if (report.build === 'not_applicable') report.build = 'passed'
    if (loader(root.path) === 'dataurl') {
      diagnostic({ path: root.resolveFrom, line: root.line, check: 'build', level: 'error', message: 'Unsupported script or stylesheet file extension.' })
      continue
    }
    const compilerMessage = (message: Message, level: WebProjectDiagnostic['level']) => {
      const location = message.location
      const path = location?.file.replace(/^workbench-project:/, '')
      const isInline = root.contents !== undefined && (!path || path === root.path)
      diagnostic({ path: isInline ? entry : path || root.resolveFrom, level, check: 'build',
        line: isInline ? (root.line ?? 1) + (location?.line ?? 1) - 1 : location?.line ?? root.line,
        column: location ? location.column + 1 : undefined, message: message.text })
    }
    try {
      const classicScript = bundle && root.element?.tagName === 'script' && !root.module
      const result: BuildResult = await build({ entryPoints: [root.path], bundle: !classicScript, write: false, outdir: '/out',
        platform: 'browser', format: classicScript ? undefined : root.module ? 'esm' : 'iife', target: 'es2022', logLevel: 'silent',
        metafile: true, treeShaking: false, plugins: [projectPlugin(root, files)] })
      for (const key of Object.keys(result.metafile?.inputs ?? {})) {
        const path = key.replace(/^workbench-project:/, '')
        if (files.has(path)) checked.add(path)
      }
      for (const message of result.warnings) compilerMessage(message, 'warning')
      if (bundle && root.element && parse5) {
        inlineCompiledRoot(root, result, parse5, reserveOutput, message => diagnostic({
          path: root.resolveFrom, line: root.line, check: 'build', level: 'error', message,
        }))
      }
    } catch (error) {
      const diagnostics = (error as { errors?: Message[] })?.errors
      if (diagnostics?.length) for (const message of diagnostics) compilerMessage(message, 'error')
      else diagnostic({ path: root.resolveFrom, line: root.line, check: 'build', level: 'error', message: 'Browser compiler did not complete the build.' })
    }
  }
  report.files_checked = checked.size
  if (!bundle || !parse5 || !document || report.errors) return { report }
  const { defaultTreeAdapter: adapter } = parse5
  for (const node of elements(document)) {
    if (node.tagName === 'link' && node.attrs.some(attr => attr.name === 'rel' &&
        /(?:^|\s)(?:preload|modulepreload)(?:\s|$)/i.test(attr.value))) adapter.detachNode(node)
  }
  const head = [...elements(document)].find(node => node.tagName === 'head')!
  const utf8 = adapter.createElement('meta', parse5.html.NS.HTML, [{ name: 'charset', value: 'utf-8' }])
  if (head.childNodes[0]) adapter.insertBefore(head, utf8, head.childNodes[0])
  else adapter.appendChild(head, utf8)
  const output = parse5.serialize(document)
  // HTML tokenizer state can depend on raw script text. Reject a transformation
  // that changes the ending of a compiled script or stylesheet when parsed again.
  const after = [...elements(parse5.parse(output))].filter(node => compiledTextKind(node)).map(readTextNode)
  const expected = [...elements(document)].filter(node => compiledTextKind(node)).map(readTextNode)
  if (JSON.stringify(expected) !== JSON.stringify(after)) {
    diagnostic({ path: entry, check: 'build', level: 'error', message: 'Compiled script or stylesheet cannot be represented safely as inline HTML.' })
    return { report }
  }
  if (encoder.encode(output).length > maxWorkbenchHTMLPreviewBytes) {
    diagnostic({ path: entry, check: 'build', level: 'error', message: 'Standalone HTML exceeds 2 MiB.' })
    return { report }
  }
  return { report, output }
}

function incompatibleElement(node: Element, attrs: ReadonlyMap<string, string>, rel: readonly string[]) {
  const tag = node.tagName.toLowerCase()
  const directive = attrs.get('http-equiv')?.toLowerCase().trim()
  if (tag === 'meta' && (directive === 'refresh' || directive === 'content-security-policy')) {
    return 'Meta redirects and existing Content Security Policy require a hosted project.'
  }
  if (tag === 'iframe' || tag === 'object' || tag === 'embed') return 'Nested documents are outside the standalone HTML bundle.'
  if (attrs.has('srcset')) return 'Use one src per image for the standalone bundle.'
  if (attrs.has('integrity')) return 'Integrity attributes require the original unbundled resource.'
  if (tag === 'link' && attrs.has('href') && !rel.some(value => ['stylesheet', 'icon', 'preload', 'modulepreload'].includes(value))) {
    return 'Only stylesheets, icons, and preload links can be bundled.'
  }
  if (tag === 'script' && attrs.has('src') && !scriptTypes.has(attrs.get('type')?.toLowerCase().split(';', 1)[0]?.trim() ?? '')) {
    return 'Unsupported external script type for offline HTML.'
  }
  if (tag === 'a' && attrs.has('href') && localReference(attrs.get('href')!.trim(), '').type === 'local') {
    return 'Use fragment links or external links. The bundle contains a single webpage.'
  }
  // esbuild processes url() inside style elements; the CSS of individual
  // attributes is left intact. Fail closed for attributes that refer to files.
  if (attrs.has('style') && /url\s*\(|\\/i.test(attrs.get('style')!)) {
    return 'Move style attributes with asset references into a stylesheet before building.'
  }
}

function readTextNode(node: Element) {
  return node.childNodes.map(child => 'value' in child ? child.value : '').join('')
}

function compiledTextKind(node: Element) {
  return node.tagName === 'style' || node.tagName === 'script' && !node.attrs.some(attr => attr.name === 'src')
}

function inlineCompiledRoot(root: Root, result: BuildResult, parse5: typeof import('parse5'), reserveOutput: (bytes: number) => boolean,
  invalid: (message: string) => void) {
  const { defaultTreeAdapter: adapter } = parse5
  const node = root.element!
  const stylesheet = node.tagName !== 'script'
  const outputs = result.outputFiles ?? []
  const js = outputs.find(output => output.path.endsWith('.js'))?.text
  const css = outputs.find(output => output.path.endsWith('.css'))?.text
  const builds = Object.values(result.metafile?.outputs ?? {})
  if (outputs.length !== (stylesheet || css === undefined ? 1 : 2) ||
      (stylesheet ? css === undefined : js === undefined) ||
      builds.some(output => output.imports.some(item => !item.path.startsWith('data:') && !item.path.startsWith('#')) ||
        node.tagName === 'script' && !root.module && output.exports.length) ||
      node.tagName === 'script' && !root.module && Object.values(result.metafile?.inputs ?? {}).some(input => input.format)) {
    invalid('Compiled output depends on an external file or requires a module script.')
    return
  }
  function insertStyle(text: string, attrs: Element['attrs'] = []) {
    const style = adapter.createElement('style', parse5.html.NS.HTML, attrs)
    adapter.insertText(style, text)
    adapter.insertBefore(node.parentNode!, style, node)
  }
  const bytes = outputs.reduce((size, output) => size + output.contents.byteLength, 0)
  if (!reserveOutput(root.external && !root.module && !stylesheet ? 42 + Math.ceil(bytes / 3) * 4 : bytes)) {
    invalid('Standalone HTML exceeds 2 MiB. Use smaller source files or embedded assets.')
    return
  }
  if (stylesheet && node.tagName === 'link') {
    insertStyle(css!, node.attrs.filter(attr => ['id', 'media', 'nonce', 'title'].includes(attr.name)))
    adapter.detachNode(node)
    return
  }
  if (!stylesheet && css !== undefined) insertStyle(css)
  if (!stylesheet && root.external && !root.module) {
    // Preserve the timing and shared global scope of external classic scripts.
    const src = node.attrs.find(attr => attr.name === 'src')!
    src.value = dataUrl('text/javascript;charset=utf-8', new TextEncoder().encode(js!))
    return
  }
  node.attrs = node.attrs.filter(attr => attr.name !== 'src')
  const text = stylesheet ? css! : js!
  node.childNodes = []
  adapter.insertText(node, text)
}
