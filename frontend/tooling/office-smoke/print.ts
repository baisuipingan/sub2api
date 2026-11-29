import { renderAsync } from 'docx-preview'

async function showPrintFixture() {
  const url = new URL('./fixtures/print-sample.docx', import.meta.url)
  const bytes = await (await fetch(url)).arrayBuffer()
  await renderAsync(bytes, document.querySelector('main')!, document.head, {
    renderAltChunks: false,
    useBase64URL: true,
  })
  const styles = document.createElement('style')
  styles.textContent = `
    @page { size: A4; margin: 0 }
    body { margin: 0 }
    .docx-wrapper { padding: 0 !important; }
    .docx-wrapper > section.docx { margin: 0 !important; }
  `
  document.head.append(styles)
  await document.fonts.ready
  document.body.dataset.ready = 'true'
}

void showPrintFixture()
