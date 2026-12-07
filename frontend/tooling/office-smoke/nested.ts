import { BrowserOfficeClient, type OfficeRequest } from '../../src/workbench-native/office/client'
const office = new BrowserOfficeClient()
const listener = globalThis as unknown as {
  onmessage: (event: MessageEvent<OfficeRequest>) => void
  postMessage: (value: unknown) => void
}
listener.onmessage = async (event) => {
  try {
    listener.postMessage(await office.run(event.data))
  } catch (error) {
    listener.postMessage({ error: String(error) })
  } finally {
    office.dispose()
  }
}
