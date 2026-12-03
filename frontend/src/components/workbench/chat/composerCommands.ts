import type Icon from '@/components/icons/Icon.vue'

export interface ComposerCommand {
  id: string
  label: string
  description?: string
  aliases?: string[]
  icon?: InstanceType<typeof Icon>['$props']['name']
  insertText?: string
}

export function findComposerCommandToken(value: string, caret: number) {
  const token = value.slice(0, caret).match(/(?:^|\s)[/\\]([\p{L}\p{N}_.:\/-]*)$/u)
  if (!token) return null
  const query = token[1]!
  const suffix = value.slice(caret).match(/^[\p{L}\p{N}_.:\/-]*/u)?.[0] || ''
  return { query: query.toLowerCase(), start: caret - query.length - 1, end: caret + suffix.length }
}

export function filterComposerCommands(commands: ComposerCommand[], query: string): ComposerCommand[] {
  if (!query) return commands
  return commands.filter(command => [command.label.replace(/^\//, ''), ...(command.aliases || [])]
    .some(name => name.toLowerCase().startsWith(query)))
}

export function applyComposerCommand(value: string, token: { start: number; end: number }, insertText = '') {
  const before = value.slice(0, token.start)
  const after = value.slice(token.end)
  const space = insertText && !/^\s/.test(after) ? ' ' : ''
  return {
    value: before + insertText + space + after,
    caret: before.length + insertText.length + space.length + (insertText && /^[ \t]/.test(after) ? 1 : 0),
  }
}
