import type { OfficeActionName } from './protocol'

type Schema = Record<string, unknown>
const string = { type: 'string' }
const integer = { type: 'integer' }
const boolean = { type: 'boolean' }

function object(properties: Record<string, Schema>, ...required: string[]): Schema {
  return { type: 'object', properties, required, additionalProperties: false }
}

function array(items: Schema): Schema {
  return { type: 'array', items }
}

function tool(name: OfficeActionName, description: string, parameters: Schema) {
  return { name, description, parameters }
}

const scope = { type: 'string', enum: ['all', 'body', 'title', 'header', 'footer'] }
const edits = array(object({ old_text: string, new_text: string, scope }, 'old_text', 'new_text'))
const version_id = { type: 'string', description: 'A file version ID from the current workbench conversation.' }
const cell = { anyOf: [string, { type: 'number' }, boolean, { type: 'null' }] }
const rows = array(array(cell))
const cellStyle = { format: string, bold: boolean }
const slides = array(object({ title: string, text: string, layout: integer }, 'title'))
const chartFields = {
  type: { type: 'string', enum: ['bar', 'line'] }, title: string,
  data_range: { type: 'string', description: 'In-sheet value series range such as B1:C12, including series headers when headers is true.' },
  categories_range: { type: 'string', description: 'Optional one-column range such as A2:A12 with one category per data row.' },
  anchor: { type: 'string', description: 'The top-left sheet cell for the chart, such as E2.' }, headers: boolean,
}

export const browserOfficeTools = [
  tool('create_docx', 'Create a Word document from a title and paragraphs and deliver a verified file.',
    object({ name: string, title: string, paragraphs: array(string) }, 'name', 'title', 'paragraphs')),
  tool('read_docx', 'Read Word text from the current workspace. Follow next_offset with the same scope when present.',
    object({ version_id, scope, offset: integer }, 'version_id')),
  tool('edit_docx', 'Replace exact text in Word while retaining unrelated parts and run formatting. Use read_docx to verify the new version.',
    object({ version_id, name: string, edits }, 'version_id', 'edits')),
  tool('batch_edit_docx', 'Replace exact text in the Word documents inside a ZIP, retain other files, and return per-file results.',
    object({ version_id, name: string, edits }, 'version_id', 'edits')),
  tool('create_xlsx', 'Create an Excel workbook from structured rows, optional cell styles and up to eight native bar or line charts. Use source columns on the same sheet and an available anchor. Check the chart receipt and read back important cells before delivering the exact final version. Formulas start with = and are written for the spreadsheet app to calculate.',
    object({ name: string, sheets: array(object({ name: string, rows, styles: array(object({ cell: string, ...cellStyle }, 'cell')),
      charts: array(object(chartFields, 'type', 'title', 'data_range', 'anchor')) }, 'name', 'rows')) }, 'name', 'sheets')),
  tool('read_xlsx', 'Read worksheet names and a cell range such as A1:F25. data_only returns existing cached values, if any. A missing value may mean the formula is awaiting calculation.',
    object({ version_id, sheet: string, range: string, data_only: boolean }, 'version_id')),
  tool('edit_xlsx', 'Set cells, ranges, styles or native bar and line charts in a workbook or template. Inspect the source with read_xlsx first. Use A1 notation, then read the final version to verify important values and formulas before delivery. Formulas are written for the spreadsheet app to calculate.',
    object({
      version_id, name: string,
      cells: array(object({ sheet: string, cell: string, value: cell, ...cellStyle }, 'sheet', 'cell')),
      ranges: array(object({ sheet: string, range: string, values: rows, ...cellStyle }, 'sheet', 'range')),
      charts: array(object({ sheet: string, ...chartFields }, 'sheet', 'type', 'title', 'data_range', 'anchor')),
    }, 'version_id')),
  tool('create_pptx', 'Create a PowerPoint file from slide titles and body text.',
    object({ name: string, slides }, 'name', 'slides')),
  tool('template_pptx', 'Create slides using an attached PowerPoint template. Use read_pptx to find zero-based layout indices. Set keep_template_slides to retain existing slides.',
    object({ version_id, name: string, slides, keep_template_slides: boolean }, 'version_id', 'name', 'slides')),
  tool('read_pptx', 'Read slide text, picture shape indices, and available layout indices. Follow next_offset to continue.',
    object({ version_id, offset: integer }, 'version_id')),
  tool('edit_pptx', 'Replace exact text or existing pictures, or add or remove slides in a new PowerPoint version. Slide and picture indices start at 1. Use attached PNG or JPEG files by image_version_id.',
    object({
      version_id, name: string,
      replacements: array(object({ old_text: string, new_text: string, slide: integer }, 'old_text', 'new_text')),
      replace_images: array(object({ slide: integer, shape: integer, image_version_id: version_id }, 'slide', 'shape', 'image_version_id')),
      add_slides: slides,
      remove_slides: array(integer),
    }, 'version_id')),
] as const
