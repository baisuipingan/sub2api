// @vitest-environment node
import { build, stop } from 'esbuild-wasm'
import { afterAll, expect, it } from 'vitest'
import { parse, type DefaultTreeAdapterTypes } from 'parse5'
import { bundleWebProject, inspectWebProject } from './webProjectCompiler'

function files(input: Record<string, string>) {
  return Object.entries(input).map(([path, content]) => ({ path, bytes: new TextEncoder().encode(content).buffer }))
}

afterAll(() => stop())

it('checks references and compiles an HTML entry with TypeScript, CSS, and local assets', async () => {
  const report = await inspectWebProject('index.html', files({
    'index.html': '<!doctype html><link rel="stylesheet" href="./style.css"><img src="./img/logo.svg"><script type="module" src="./src/main.ts"></script>',
    'src/main.ts': 'import { double } from "./util"; document.body.textContent = String(double(4));',
    'src/util.ts': 'export function double(n: number): number { return n * 2; }',
    'style.css': '.logo{ background-image: url("./img/logo.svg"); }',
    'img/logo.svg': '<svg xmlns="http://www.w3.org/2000/svg" />',
  }), build)

  expect(report).toMatchObject({ structure: 'passed', build: 'passed', runtime: 'not_run',
    files_checked: 5, errors: 0, warnings: 0, diagnostics: [] })
})

it('reports HTML and compiler failures while never loading third-party dependencies', async () => {
  const report = await inspectWebProject('index.html', files({
    'index.html': '<!doctype html><img src="./missing.png" src="duplicate.png"><script type="module" src="./src/main.ts"></script>',
    'src/main.ts': 'import "https://example.invalid/network.js"; import "./missing.ts";',
  }), build)

  expect(report).toMatchObject({ structure: 'failed', build: 'failed', runtime: 'not_run' })
  expect(report.diagnostics).toEqual(expect.arrayContaining([
    expect.objectContaining({ path: 'index.html', check: 'structure', message: 'duplicate-attribute' }),
    expect.objectContaining({ path: 'index.html', message: 'Missing local file: missing.png' }),
    expect.objectContaining({ path: 'src/main.ts', message: 'Missing local dependency: src/missing.ts' }),
    expect.objectContaining({ path: 'src/main.ts', message: 'Unsupported project dependency: https://example.invalid/network.js' }),
  ]))
})

it('maps inline syntax problems to the HTML source and leaves static-only documents as structure checks', async () => {
  const invalid = await inspectWebProject('index.html', files({
    'index.html': '<!doctype html>\n<script>\nconst x = ;\n</script>',
  }), build)
  expect(invalid).toMatchObject({ structure: 'passed', build: 'failed', runtime: 'not_run' })
  expect(invalid.diagnostics[0]).toMatchObject({ path: 'index.html', line: 3, check: 'build', level: 'error' })
  const staticOnly = await inspectWebProject('article.html', files({
    'article.html': '<!doctype html><h1>Title</h1>',
  }), build)
  expect(staticOnly).toMatchObject({ structure: 'passed', build: 'not_applicable', runtime: 'not_run', errors: 0 })
})

it('requires a matching source format for script and stylesheet files', async () => {
  const report = await inspectWebProject('index.html', files({
    'index.html': '<!doctype html><script src="./style.css"></script><link rel="stylesheet" href="./script.js"><script src=""></script>',
    'style.css': 'main { color: red; }',
    'script.js': 'export const x = 1;',
  }), build)
  expect(report).toMatchObject({ structure: 'passed', build: 'failed', runtime: 'not_run', errors: 3 })
})

function htmlElements(output: string) {
  const result: DefaultTreeAdapterTypes.Element[] = []
  function scan(node: DefaultTreeAdapterTypes.Node) {
    if ('tagName' in node) result.push(node)
    if ('childNodes' in node) for (const child of node.childNodes) scan(child)
  }
  scan(parse(output))
  return result
}

it('bundles one HTML deliverable with compiled TypeScript imports, styles, and embedded media', async () => {
  const result = await bundleWebProject('src/index.html', files({
    'src/index.html': '<!doctype html><link rel="stylesheet" href="../theme.css"><img src="../logo.svg"><p id="result">Ready</p><script type="module" src="main.ts"></script>',
    'src/main.ts': 'import { double } from "./util"; document.querySelector("#result")!.textContent = String(double(21));',
    'src/util.ts': 'export function double(input: number) { return input * 2; }',
    'theme.css': '#result{color: red; background-image:url("./logo.svg");}',
    'logo.svg': '<svg xmlns="http://www.w3.org/2000/svg" width="2" height="2"/>',
  }), build)
  expect(result.report).toMatchObject({ structure: 'passed', build: 'passed', errors: 0, runtime: 'not_run', files_checked: 5 })
  const elements = htmlElements(result.output!)
  const script = elements.find(node => node.tagName === 'script')!
  const style = elements.find(node => node.tagName === 'style')!
  expect(script.attrs).toEqual([{ name: 'type', value: 'module' }])
  expect(script.childNodes[0]).toMatchObject({ value: expect.stringContaining('function double(input)') })
  expect(style.childNodes[0]).toMatchObject({ value: expect.stringContaining('data:image/svg+xml') })
  expect(elements.find(node => node.tagName === 'img')?.attrs).toEqual([
    { name: 'src', value: expect.stringMatching(/^data:image\/svg\+xml;base64,/) },
  ])
})

it('preserves classic script scope and loading attributes when embedding external source', async () => {
  const result = await bundleWebProject('index.html', files({
    'index.html': '<!doctype html><script src="./game.js" defer></script><button onclick="start()">Start</button>',
    'game.js': 'let calls = 0; function start() { calls++; }',
  }), build)
  expect(result.report.errors).toBe(0)
  const script = htmlElements(result.output!).find(node => node.tagName === 'script')!
  const src = script.attrs.find(attr => attr.name === 'src')?.value
  expect(script.attrs.some(attr => attr.name === 'defer')).toBe(true)
  expect(src).toMatch(/^data:text\/javascript;charset=utf-8;base64,/)
  const code = Buffer.from(src!.split(',')[1]!, 'base64').toString()
  expect(code).toContain('function start()')
  expect(code).not.toContain('(() =>')
})

it('rejects unresolved and multi-page output and leaves the workspace without a new file', async () => {
  const result = await bundleWebProject('index.html', files({
    'index.html': '<!doctype html><script type="module" src="entry.js"></script><img srcset="missing.png 2x"><a href="other.html">Next page</a>',
    'entry.js': 'import "https://example.invalid/dep.js";',
  }), build)
  expect(result.output).toBeUndefined()
  expect(result.report.build).toBe('failed')
  expect(result.report.diagnostics).toEqual(expect.arrayContaining([
    expect.objectContaining({ message: expect.stringContaining('Unsupported project dependency: https://') }),
    expect.objectContaining({ message: expect.stringContaining('single webpage') }),
    expect.objectContaining({ message: expect.stringContaining('Use one src per image') }),
  ]))
})

it('rejects compiled scripts whose raw text cannot survive HTML serialization', async () => {
  const output = await bundleWebProject('index.html', files({
    'index.html': '<!doctype html><script type="module" src="main.js"></script><p>Tail</p>',
    'main.js': 'console.log("<!-- <script>");',
  }), build)
  expect(output.output).toBeUndefined()
  expect(output.report.diagnostics).toEqual(expect.arrayContaining([
    expect.objectContaining({ message: expect.stringContaining('inline HTML') }),
  ]))
})
