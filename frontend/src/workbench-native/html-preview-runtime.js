// This source runs inside QuickJS. Browser objects are represented by bounded
// commands and plain values, with no host objects passed into this global.
// eslint-disable-next-line @typescript-eslint/no-unused-vars -- The Worker loads the factory as a raw script.
function createPreviewRuntime(data, canvasCall) {
  const nodes = new Map()
  const layouts = new Map(data.elements.map(item => [item.id, item.rect]))
  const listeners = new Map()
  const timers = new Map()
  const frames = new Map()
  const storage = new Map()
  let nextCallback = 1
  let nextGradient = 1
  let now = 0
  let updates = new Map()
  let canvasCommands = []
  let readyState = 'loading'
  const maxCallbacks = 128
  const maxUpdates = 256
  const maxCommands = 4096
  const update = (id, field, value, name) => {
    if (!updates.has(id + field + name) && updates.size >= maxUpdates) throw new Error('页面更新过多。')
    updates.set(id + field + name, { id, field, value, name })
  }
  const kebab = name => String(name).replace(/[A-Z]/g, character => '-' + character.toLowerCase())
  function target(key) {
    return {
      addEventListener(type, callback, options) {
        if (typeof callback !== 'function' || typeof type !== 'string' || type.length > 32) return
        const eventKey = key + ':' + type
        const entries = listeners.get(eventKey) ?? new Map()
        if (listeners.size >= maxCallbacks && !listeners.has(eventKey) || entries.size >= 16) throw new Error('事件监听器过多。')
        entries.set(callback, options?.once === true)
        listeners.set(eventKey, entries)
      },
      removeEventListener(type, callback) { listeners.get(key + ':' + type)?.delete(callback) },
    }
  }
  function dispatch(input) {
    const node = nodes.get(input.target)
    const event = {
      ...input, target: node ?? document, currentTarget: null, defaultPrevented: false,
      preventDefault() { this.defaultPrevented = true },
      stopPropagation() { this.stopped = true },
      stopImmediatePropagation() { this.stopped = true; this.immediate = true },
    }
    const path = []
    for (let item = node; item; item = item.parentElement) path.push([item.previewId, item])
    if (input.type !== 'load' && input.type !== 'resize' && input.type !== 'blur') path.push(['document', document])
    if (input.type !== 'DOMContentLoaded') path.push(['window', globalThis])
    for (const [id, current] of path) {
      event.currentTarget = current
      if (typeof current['on' + input.type] === 'function') current['on' + input.type](event)
      const entries = listeners.get(id + ':' + input.type)
      if (entries) for (const [callback, once] of entries) {
        if (event.immediate) break
        if (once) entries.delete(callback)
        callback.call(current, event)
      }
      if (event.stopped) break
    }
  }

  const selector = (value, root) => {
    if (typeof value !== 'string' || value.length > 144) return []
    const wanted = value.split(',').map(item => item.trim())
    const matches = (node, part) => {
      const pattern = /^([a-z][a-z0-9-]*)?(?:#([\w-]+))?(?:\.([\w-]+))?(?:\[([\w-]+)(?:=["']?([^"']+?)["']?)?\])?$/i.exec(part)
      if (!pattern || !part) return false
      const [, tag, id, className, attribute, attributeValue] = pattern
      return (!tag || node.tagName === tag.toUpperCase()) && (!id || node.id === id) &&
        (!className || node.classList.contains(className)) &&
        (!attribute || (node.hasAttribute(attribute) && (attributeValue === undefined || node.getAttribute(attribute) === attributeValue)))
    }
    return [...nodes.values()].filter(node => {
      if (root) {
        let parent = node.parentElement
        while (parent && parent !== root) parent = parent.parentElement
        if (!parent) return false
      }
      return wanted.some(part => matches(node, part))
    })
  }

  const enqueue = (...command) => {
    if (canvasCommands.length >= maxCommands) throw new Error('画布绘制命令超过单帧上限。')
    canvasCommands.push(command)
  }
  const methods = new Set(['clearRect', 'fillRect', 'strokeRect', 'beginPath', 'closePath', 'stroke', 'fill', 'clip',
    'moveTo', 'lineTo', 'arc', 'arcTo', 'rect', 'ellipse', 'roundRect', 'quadraticCurveTo', 'bezierCurveTo',
    'save', 'restore', 'translate', 'rotate', 'scale', 'transform', 'setTransform', 'resetTransform',
    'fillText', 'strokeText', 'setLineDash', 'reset'])
  const canvasProperties = new Set(['fillStyle', 'strokeStyle', 'font', 'lineWidth', 'lineCap', 'lineJoin',
    'miterLimit', 'lineDashOffset', 'textAlign', 'textBaseline', 'direction', 'globalAlpha', 'globalCompositeOperation',
    'shadowBlur', 'shadowColor', 'shadowOffsetX', 'shadowOffsetY', 'imageSmoothingEnabled'])
  const gradients = new WeakMap()
  function flushCanvas() {
    if (!canvasCommands.length) return
    canvasCall(JSON.stringify(canvasCommands))
    canvasCommands = []
  }
  function contextFor(canvas) {
    const id = canvas.previewId
    const properties = { fillStyle: '#000000', strokeStyle: '#000000', font: '10px sans-serif', lineWidth: 1, globalAlpha: 1 }
    const context = { canvas }
    for (const method of methods) {
      context[method] = (...args) => {
        if (method === 'fillText' || method === 'strokeText') args[0] = String(args[0]).slice(0, 2000)
        enqueue(id, 'call', method, args)
      }
    }
    for (const property of canvasProperties) Object.defineProperty(context, property, {
      get() { return properties[property] },
      set(value) {
        properties[property] = value
        if (gradients.has(value)) enqueue(id, 'gradient-style', property, gradients.get(value))
        else if (typeof value === 'string' || typeof value === 'boolean' || typeof value === 'number') enqueue(id, 'style', property, value)
      },
    })
    for (const method of ['createLinearGradient', 'createRadialGradient', 'createConicGradient']) {
      context[method] = (...args) => {
        const gradientId = nextGradient++
        enqueue(id, 'gradient', method, gradientId, args)
        const gradient = { addColorStop(offset, color) { enqueue(id, 'stop', gradientId, offset, String(color)) } }
        gradients.set(gradient, gradientId)
        return gradient
      }
    }
    context.measureText = text => {
      flushCanvas()
      return JSON.parse(canvasCall(JSON.stringify([[id, 'measure', String(text).slice(0, 2000)]])))
    }
    return context
  }

  function element(spec) {
    const { id, tag, attributes } = spec
    const properties = { text: spec.text, value: spec.value ?? '', checked: !!spec.checked, disabled: !!spec.disabled,
      hidden: 'hidden' in attributes, class: attributes.class ?? '' }
    const styles = new Map()
    const node = {
      ...target(id), previewId: id, tagName: tag.toUpperCase(), nodeName: tag.toUpperCase(),
      get id() { return attributes.id ?? '' },
      get parentElement() { return nodes.get(spec.parent) ?? null },
      get children() { return spec.children.map(key => nodes.get(key)).filter(Boolean) },
      get firstElementChild() { return this.children[0] ?? null },
      getAttribute(name) { return attributes[String(name)] ?? null },
      hasAttribute(name) { return Object.prototype.hasOwnProperty.call(attributes, String(name)) },
      querySelector(value) { return selector(value, this)[0] ?? null },
      querySelectorAll(value) { return selector(value, this) },
      getBoundingClientRect() {
        const { x, y, width, height } = layouts.get(id)
        return { x, y, width, height, left: x, top: y, right: x + width, bottom: y + height }
      },
      get clientWidth() { return layouts.get(id).width },
      get clientHeight() { return layouts.get(id).height },
      click() { dispatch({ type: 'click', target: id }) },
      focus() {},
      setAttribute(name, value) {
        if (name === 'class') this.className = value
        else if (name === 'hidden') this.hidden = true
        else if (name === 'value') this.value = value
      },
      removeAttribute(name) {
        if (name === 'hidden') this.hidden = false
      },
      style: new Proxy({}, {
        get(_target, name) {
          if (name === 'setProperty') return (property, value) => { node.style[property] = value }
          if (name === 'getPropertyValue') return property => styles.get(kebab(property)) ?? ''
          if (name === 'removeProperty') return property => { node.style[property] = '' }
          return styles.get(kebab(name)) ?? ''
        },
        set(_target, name, value) {
          const property = kebab(name)
          if (data.styleProperties.includes(property)) {
            const text = String(value).slice(0, 320)
            styles.set(property, text)
            update(id, 'style', text, property)
          }
          return true
        },
      }),
      get dataset() {
        return Object.fromEntries(Object.entries(attributes).filter(([name]) => name.startsWith('data-'))
          .map(([name, value]) => [name.slice(5).replace(/-([a-z])/g, (_match, letter) => letter.toUpperCase()), value]))
      },
    }
    const fields = { textContent: 'text', innerText: 'text', className: 'class', hidden: 'hidden', checked: 'checked', disabled: 'disabled', value: 'value' }
    for (const [property, field] of Object.entries(fields)) Object.defineProperty(node, property, {
      get() { return properties[field] },
      set(value) {
        const visible = typeof properties[field] === 'boolean' ? Boolean(value) : String(value).slice(0, 1200)
        properties[field] = visible
        update(id, field, visible)
      },
    })
    Object.defineProperty(node, 'innerHTML', {
      get() { return node.textContent },
      set() { throw new Error('交互预览支持 textContent。动态 HTML 需要下载原件运行。') },
    })
    node.classList = {
      contains(name) { return node.className.split(/\s+/).includes(name) },
      add(...names) { node.className = [...new Set([...node.className.split(/\s+/).filter(Boolean), ...names])].join(' ') },
      remove(...names) { node.className = node.className.split(/\s+/).filter(name => !names.includes(name)).join(' ') },
      toggle(name, force) {
        const added = force ?? !this.contains(name)
        added ? this.add(name) : this.remove(name)
        return added
      },
    }
    if (tag === 'canvas') {
      let context
      const size = { width: Number(attributes.width ?? 300), height: Number(attributes.height ?? 150) }
      for (const property of ['width', 'height']) Object.defineProperty(node, property, {
        get() { return size[property] },
        set(value) {
          const next = Math.max(1, Math.min(data.maxCanvasDimension, Math.floor(Number(value)) || 0))
          size[property] = next
          enqueue(id, 'resize', property, next)
        },
      })
      node.getContext = type => type === '2d' ? (context ??= contextFor(node)) : null
    }
    return node
  }
  for (const spec of data.elements) nodes.set(spec.id, element(spec))
  const document = {
    ...target('document'),
    get readyState() { return readyState },
    get body() { return [...nodes.values()].find(node => node.tagName === 'BODY') ?? null },
    get documentElement() { return document.body },
    getElementById(value) { return [...nodes.values()].find(node => node.id === String(value)) ?? null },
    querySelector(value) { return selector(value)[0] ?? null },
    querySelectorAll(value) { return selector(value) },
    getElementsByTagName(value) { return selector(value) },
    createElement() { throw new Error('交互预览使用 HTML 文件中已有的元素。') },
  }
  function schedule(repeat, callback, delay, args) {
    if (typeof callback !== 'function') return 0
    if (timers.size >= maxCallbacks) throw new Error('定时器过多。')
    const id = nextCallback++
    const period = Math.max(16, Math.min(86_400_000, Number(delay) || 0))
    timers.set(id, { repeat, callback, args, at: now + period, period })
    return id
  }
  const sessionStore = {
    getItem(name) { return storage.get(String(name)) ?? null },
    setItem(name, value) {
      const key = String(name).slice(0, 128)
      if (storage.size < 64 || storage.has(key)) storage.set(key, String(value).slice(0, 2048))
    },
    removeItem(name) { storage.delete(String(name)) },
    clear() { storage.clear() },
  }
  Object.assign(globalThis, target('window'), {
    window: globalThis, self: globalThis, document, devicePixelRatio: 1,
    innerWidth: data.width, innerHeight: data.height, performance: { now: () => now },
    localStorage: sessionStore, sessionStorage: sessionStore,
    console: { log() {}, info() {}, warn() {}, error() {} },
    setTimeout: (callback, delay, ...args) => schedule(false, callback, delay, args),
    setInterval: (callback, delay, ...args) => schedule(true, callback, delay, args),
    clearTimeout: id => timers.delete(id),
    clearInterval: id => timers.delete(id),
    requestAnimationFrame(callback) {
      if (typeof callback !== 'function') return 0
      if (frames.size >= maxCallbacks) throw new Error('动画回调过多。')
      const id = nextCallback++
      frames.set(id, callback)
      return id
    },
    cancelAnimationFrame: id => frames.delete(id),
  })
  const stringify = JSON.stringify
  const parse = JSON.parse
  return {
    ready() {
      readyState = 'interactive'
      dispatch({ type: 'DOMContentLoaded' })
      readyState = 'complete'
      dispatch({ type: 'load' })
    },
    frame(raw) {
      const { time, events, width, height, layouts: sizes } = parse(raw)
      now = time
      if (sizes) for (const [id, rect] of Object.entries(sizes)) layouts.set(id, rect)
      if (globalThis.innerWidth !== width || globalThis.innerHeight !== height) {
        globalThis.innerWidth = width
        globalThis.innerHeight = height
        dispatch({ type: 'resize' })
      }
      for (const input of events) {
        const node = nodes.get(input.target)
        if (input.pointerType === 'touch') input.changedTouches = input.touches = [{
          clientX: input.clientX, clientY: input.clientY,
        }]
        if (node && input.value !== undefined) node.value = input.value
        if (node && input.checked !== undefined) node.checked = input.checked
        dispatch(input)
      }
      for (const [id, timer] of [...timers]) {
        if (!timers.has(id) || timer.at > now) continue
        if (timer.repeat) timer.at = now + timer.period
        else timers.delete(id)
        timer.callback(...timer.args)
      }
      for (const id of [...frames.keys()]) {
        const callback = frames.get(id)
        frames.delete(id)
        callback?.(now)
      }
    },
    drain() {
      flushCanvas()
      const result = stringify({ updates: [...updates.values()], active: frames.size > 0 || timers.size > 0 })
      updates = new Map()
      return result
    },
  }
}
