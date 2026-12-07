import { zipSync, unzipSync } from 'fflate'
import { BrowserOfficeClient, BrowserOfficeError, type OfficeResult } from '../../src/workbench-native/office/client'
import { validateNativeFileDelivery } from '../../src/workbench-native/workspace/files'

void (async () => {
  const display = document.querySelector('pre')!
  const started = performance.now()
  const office = new BrowserOfficeClient()
  const records: Record<string, unknown> = {}
  const assert = (test: boolean, detail: string) => { if (!test) throw Error(detail) }
  const blobBytes = async (url: URL) => (await fetch(url.href)).arrayBuffer()
  const xml = (bytes: ArrayBuffer, part: string) => new TextDecoder().decode(unzipSync(new Uint8Array(bytes))[part])
  const log = (name: string, earlier: number) => { records[name] = Math.round(performance.now() - earlier) }

  try {
    const nestedStarted = performance.now()
    const nested = new Worker(new URL('./nested.ts', import.meta.url), { type: 'module' })
    const word = await new Promise<OfficeResult>((resolve, reject) => {
      nested.onmessage = ({ data }) => data.error ? reject(Error(data.error)) : resolve(data)
      nested.onerror = reject
      nested.postMessage({ action: 'create_docx', args: { name: '中文.docx', title: '季度报告', paragraphs: ['第一季度全部完成。'] } })
    })
    nested.terminate()
    log('coldNestedWorkerWordMs', nestedStarted)
    assert(xml(word.file!.bytes, 'word/document.xml').includes('季度报告'), 'verified DOCX outside Pyodide')
    const editStarted = performance.now()
    const edit = await office.run({ action: 'edit_docx', source: word.file, args: { edits: [{ old_text: '全部完成', new_text: '带格式已完成', scope: 'body' }] } })
    const read = await office.run({ action: 'read_docx', source: edit.file, args: {} })
    log('cachedRuntimeWordEditAndReadMs', editStarted)
    assert(JSON.stringify(read.summary).includes('带格式已完成'), 'DOCX reread')
    assert(xml(edit.file!.bytes, 'word/document.xml').includes('w:val="Title"'), 'DOCX title style')
    assert(xml(word.file!.bytes, 'word/styles.xml') === xml(edit.file!.bytes, 'word/styles.xml'), 'DOCX unchanged style part')
    const mixed = zipSync({ 'folder/源文件.docx': new Uint8Array(word.file!.bytes), 'existing.txt': new TextEncoder().encode('preserve') })
    const batch = await office.run({ action: 'batch_edit_docx', source: { name: '输入.zip', bytes: mixed.buffer as ArrayBuffer }, args: { edits: [{ old_text: '全部完成', new_text: '批量修改' }] } })
    assert(batch.status === 'partial' && batch.summary.succeeded === 1, 'Batch statuses')
    assert(xml(batch.file!.bytes, 'existing.txt') === 'preserve' && xml(batch.file!.bytes, 'workbench-result.json').includes('folder/源文件.docx'), 'ZIP readback')

    const sheetStarted = performance.now()
    const chart = { type: 'bar', title: '月度收入', data_range: 'B1:B3', categories_range: 'A2:A3', anchor: 'D2' }
    const sheet = await office.run({ action: 'create_xlsx', args: { name: '工作簿.xlsx', sheets: [{ name: '收入', rows: [['月份', '金额'], ['十一月', 18], ['十二月', 15], ['合计', '=SUM(B2:B3)']], charts: [chart] }] } })
    const sheetEdit = await office.run({ action: 'edit_xlsx', source: sheet.file, args: { cells: [{ sheet: '收入', cell: 'B3', value: 21, format: '0.00', bold: true }],
      charts: [{ ...chart, sheet: '收入', type: 'line', title: '收入趋势', anchor: 'D20' }] } })
    const sheetRead = await office.run({ action: 'read_xlsx', source: sheetEdit.file, args: { sheet: '收入', range: 'A1:B4' } })
    const sheetCache = await office.run({ action: 'read_xlsx', source: sheetEdit.file, args: { sheet: '收入', range: 'A1:B4', data_only: true } })
    assert((sheetRead.summary.rows as unknown[][])[3][1] === '=SUM(B2:B3)', 'Formula preserved')
    assert((sheetCache.summary.rows as unknown[][])[3][1] === null, 'No falsely verified formula cache')
    assert(xml(sheetEdit.file!.bytes, 'xl/worksheets/sheet1.xml').includes('r="B3" s="1"'), 'Style assigned')
    assert(sheet.summary.charts_added === 1 && sheetEdit.summary.charts_added === 1 &&
      xml(sheetEdit.file!.bytes, 'xl/charts/chart1.xml').includes('月度收入') &&
      xml(sheetEdit.file!.bytes, 'xl/charts/chart2.xml').includes('收入趋势'), 'Native workbook charts retained and added')
    log('firstXlsxCreateEditReadMs', sheetStarted)

    const slidesStarted = performance.now()
    const slides = await office.run({ action: 'create_pptx', args: { name: '演示.pptx', slides: [{ title: '摘要', text: '对话工作台' }] } })
    const changed = await office.run({ action: 'edit_pptx', source: slides.file, args: { replacements: [{ old_text: '对话工作台', new_text: '本机完成' }], add_slides: [{ title: '第二页' }] } })
    const pptx = await office.run({ action: 'read_pptx', source: changed.file, args: {} })
    assert(pptx.summary.total === 2 && JSON.stringify(pptx.summary).includes('本机完成'), 'PPTX text and slide add')
    const template = await office.run({ action: 'template_pptx', source: changed.file, args: { name: '模板复制.pptx', slides: [{ title: '沿用版式', layout: 1 }] } })
    assert(template.summary.slides === 1 && template.summary.template_slides_kept === 0 && xml(template.file!.bytes, 'ppt/slideLayouts/slideLayout2.xml').length > 500, 'PPTX layouts retained')
    const photo = await blobBytes(new URL('./image.png', import.meta.url))
    const pictureSlide = await blobBytes(new URL('./template-with-image.pptx', import.meta.url))
    const pictureChange = await office.run({ action: 'edit_pptx', source: { name: '带图.pptx', bytes: pictureSlide }, attachments: { image: { name: '替换.png', bytes: photo } }, args: { replace_images: [{ slide: 1, shape: 3, image_version_id: 'image' }] } })
    const pictureXml = xml(pictureChange.file!.bytes, 'ppt/slides/slide1.xml')
    assert(pictureChange.summary.images_replaced === 1 && pictureXml.includes('rot="1020000"') && pictureXml.includes('l="15000"'), 'PPTX image crop and rotation retained')
    log('firstPowerPointCreateEditTemplateImageMs', slidesStarted)

    const largeStart = performance.now()
    const large = await office.run({ action: 'create_xlsx', args: { name: '数据.xlsx', sheets: [{ name: '数据', rows: Array.from({ length: 2000 }, (_, row) => Array.from({ length: 50 }, (_, col) => row * 50 + col)) }] } })
    assert(large.file!.bytes.byteLength > 280000, '100k cell file created')
    for (const { name, bytes } of [edit.file!, sheetEdit.file!, changed.file!, large.file!]) {
      await validateNativeFileDelivery(new File([bytes], name))
    }
    records.largeBytes = large.file!.bytes.byteLength
    log('100kCellsCreateAndVerifyMs', largeStart)
    const stop = new AbortController()
    const stopped = office.run({ action: 'read_docx', source: word.file, args: {} }, stop.signal)
    const queued = office.run({ action: 'read_docx', source: word.file, args: {} })
    stop.abort()
    await stopped.then(() => { throw Error('Cancellation failed') }, (error) => assert(error.name === 'AbortError', 'Expected polite cancellation'))
    assert((await queued).status === 'completed', 'Queue resumes after worker restart')
    await office.run({ action: 'read_xlsx', source: { name: '无效.xlsx', bytes: new Uint8Array([1,2,3]).buffer }, args: {} }).then(() => { throw Error('Invalid document passed') }, (error) => assert(error instanceof BrowserOfficeError && error.code === 'INVALID_DOCUMENT', 'Invalid document integrity'))

    records.officeFixtureBytes = { word: edit.file!.bytes.byteLength, sheet: sheetEdit.file!.bytes.byteLength, slides: changed.file!.bytes.byteLength }
    log('testMs', started)
    display.textContent = `PASS\n${JSON.stringify(records, null, 2)}`
  } catch (error) {
    display.textContent = `FAIL\n${String(error)}\n${JSON.stringify(records, null, 2)}`
  } finally {
    office.dispose()
  }

})()
