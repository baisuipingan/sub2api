(() => {
  const result = new URLSearchParams(location.search)
  history.replaceState(null, '', location.pathname)
  const status = document.getElementById('status')
  const state = result.get('state')
  if (!state || !/^[A-Za-z0-9_-]{43}$/.test(state) || typeof BroadcastChannel !== 'function') {
    status.textContent = '授权状态无效，请关闭此窗口并在工作台重试。'
    return
  }
  const channel = new BroadcastChannel('hahacode-mcp-oauth:' + state)
  const timer = setTimeout(() => {
    channel.close()
    status.textContent = '工作台未收到授权结果，请返回工作台重试。'
  }, 5000)
  channel.onmessage = ({ data }) => {
    if (data?.received !== true) return
    clearTimeout(timer)
    channel.close()
    status.textContent = '授权结果已返回，可以关闭此窗口。'
    window.close()
  }
  channel.postMessage({ state, code: result.get('code'), error: result.get('error'), issuer: result.get('iss') })
})()
