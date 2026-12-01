export interface SnakePreviewSpec {
  version: 1
  engine: 'snake'
  title: string
  columns: number
  rows: number
  stepMs: number
  colors: { background: string; snake: string; food: string }
}

const manifestId = 'hahacode-playable'
const defaultColors = { background: '#172028', snake: '#8bce73', food: '#f2b663' }
const manifestKeys = new Set(['version', 'engine', 'title', 'columns', 'rows', 'stepMs', 'colors'])

function object(value: unknown): value is Record<string, unknown> {
  return !!value && typeof value === 'object' && !Array.isArray(value)
}

function boundedInteger(value: unknown, fallback: number, min: number, max: number) {
  if (value === undefined) return fallback
  return typeof value === 'number' && Number.isSafeInteger(value) && value >= min && value <= max ? value : undefined
}

export function readPlayableHtml(fragment: DocumentFragment): SnakePreviewSpec | undefined {
  const manifests = fragment.querySelectorAll(`[id="${manifestId}"]`)
  if (manifests.length !== 1) return
  const element = manifests[0]!
  if (element.localName !== 'script' || element.getAttribute('type') !== 'application/json' || element.hasAttribute('src')) return
  const content = element.textContent ?? ''
  if (!content || content.length > 4096) return
  let raw: unknown
  try { raw = JSON.parse(content) } catch { return }
  if (!object(raw) || raw.version !== 1 || raw.engine !== 'snake' || Object.keys(raw).some(key => !manifestKeys.has(key))) return
  const { title = '贪吃蛇', colors = defaultColors } = raw
  if (typeof title !== 'string' || !title.trim() || title.length > 80 ||
      [...title].some(character => character.charCodeAt(0) < 32 || character.charCodeAt(0) === 127)) return
  if (!object(colors) || Object.keys(colors).length !== 3) return
  const { background, snake, food } = colors
  const validColor = (value: unknown): value is string => typeof value === 'string' && /^#[a-f0-9]{6}$/i.test(value)
  if (!validColor(background) || !validColor(snake) || !validColor(food)) return
  const columns = boundedInteger(raw.columns, 16, 8, 32)
  const rows = boundedInteger(raw.rows, 16, 8, 32)
  const stepMs = boundedInteger(raw.stepMs, 180, 90, 900)
  if (columns === undefined || rows === undefined || stepMs === undefined) return
  return { version: 1, engine: 'snake', title: title.trim(), columns, rows, stepMs, colors: { background, snake, food } }
}

export type SnakeDirection = 'up' | 'down' | 'left' | 'right'
interface Point { x: number; y: number }
export interface SnakeState {
  body: Point[]
  food?: Point
  direction: SnakeDirection
  score: number
  status: 'playing' | 'lost' | 'won'
}

const deltas: Record<SnakeDirection, Point> = {
  up: { x: 0, y: -1 }, down: { x: 0, y: 1 }, left: { x: -1, y: 0 }, right: { x: 1, y: 0 },
}
const opposite: Record<SnakeDirection, SnakeDirection> = { up: 'down', down: 'up', left: 'right', right: 'left' }
const samePoint = (left: Point, right?: Point) => Boolean(right && left.x === right.x && left.y === right.y)

function nextFood(spec: SnakePreviewSpec, body: Point[]): Point | undefined {
  const occupied = new Set(body.map(point => point.y * spec.columns + point.x))
  const free = spec.columns * spec.rows - occupied.size
  if (!free) return
  let index = Math.floor(Math.random() * free)
  for (let y = 0; y < spec.rows; y++) {
    for (let x = 0; x < spec.columns; x++) {
      if (!occupied.has(y * spec.columns + x) && index-- === 0) return { x, y }
    }
  }
}

export function startSnake(spec: SnakePreviewSpec): SnakeState {
  const x = Math.floor(spec.columns / 2)
  const y = Math.floor(spec.rows / 2)
  const body = [{ x, y }, { x: x - 1, y }, { x: x - 2, y }]
  return { body, food: nextFood(spec, body), direction: 'right', score: 0, status: 'playing' }
}

export function advanceSnake(spec: SnakePreviewSpec, state: SnakeState, desired: SnakeDirection): SnakeState {
  if (state.status !== 'playing') return state
  const direction = desired === opposite[state.direction] ? state.direction : desired
  const delta = deltas[direction]
  const origin = state.body[0]!
  const head = { x: origin.x + delta.x, y: origin.y + delta.y }
  const eating = samePoint(head, state.food)
  const retained = eating ? state.body : state.body.slice(0, -1)
  if (head.x < 0 || head.x >= spec.columns || head.y < 0 || head.y >= spec.rows || retained.some(part => samePoint(part, head))) {
    return { ...state, status: 'lost' }
  }
  const body = [head, ...retained]
  const food = eating ? nextFood(spec, body) : state.food
  return { body, food, direction, score: state.score + Number(eating), status: food ? 'playing' : 'won' }
}
