import { expect, it } from 'vitest'
import { strToU8, zipSync } from 'fflate'
import { validateNativeFileDelivery } from '../files'

function file(name: string, bytes: Uint8Array) {
  return Object.assign(new File([bytes], name), {
    arrayBuffer: async () => bytes.buffer,
    slice: (start: number, end: number) => ({ arrayBuffer: async () => bytes.slice(start, end).buffer }),
  })
}

it('matches the server text and JSON contract before handing files to cloud delivery', async () => {
  const encoder = new TextEncoder()
  await expect(validateNativeFileDelivery(file('report.json', encoder.encode('{"count": 2}')))).resolves.toBeUndefined()
  await expect(validateNativeFileDelivery(file('report.json', encoder.encode('{"count": 2,')))).rejects.toThrow('合法的 UTF-8 JSON')
  await expect(validateNativeFileDelivery(file('tiny.html', encoder.encode('Hello\0world')))).rejects.toThrow('有效的 UTF-8 文本')
  await expect(validateNativeFileDelivery(file('report.txt', Uint8Array.of(0xff)))).rejects.toThrow('有效的 UTF-8 文本')
  await expect(validateNativeFileDelivery(file('empty.txt', new Uint8Array()))).rejects.toThrow('空文件')
})

it('rejects inconsistent supported file extensions and binary signatures', async () => {
  const encoder = new TextEncoder()
  await expect(validateNativeFileDelivery(file('notes.pdf', encoder.encode('%PDF-1.4\n')))).resolves.toBeUndefined()
  await expect(validateNativeFileDelivery(file('notes.png', encoder.encode('%PDF-1.4\n')))).rejects.toThrow('格式不符')
  await expect(validateNativeFileDelivery(file('notes.exe', encoder.encode('%PDF-1.4\n')))).rejects.toThrow('格式不符')
})

it('checks office package structure before announcing an artifact', async () => {
  const parts = {
    '[Content_Types].xml': strToU8('<Types/>'),
    'xl/workbook.xml': strToU8('<workbook/>'),
  }
  const workbook = zipSync(parts, { level: 0 })
  await expect(validateNativeFileDelivery(file('report.xlsx', workbook))).resolves.toBeUndefined()
  await expect(validateNativeFileDelivery(file('report.docx', workbook))).rejects.toThrow('Office 文件结构')
  await expect(validateNativeFileDelivery(file('report.xlsx', zipSync({
    ...parts, '[Content_Types].xml': strToU8('<Type ContentType="macroEnabled"/>'),
  })))).rejects.toThrow('不受支持的宏')
  await expect(validateNativeFileDelivery(file('renamed.xlsx', zipSync({ 'notes.txt': strToU8('ordinary zip') })))).rejects.toThrow('Office 文件结构')
})
