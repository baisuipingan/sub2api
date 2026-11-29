import type { Message } from '@earendil-works/pi-ai'
import type { NativeCheckPoint } from './protocol'

export function visibleMessages(messages: Message[]): Message[] {
  return messages.flatMap<Message>(message => {
    if (message.role === 'system' || message.role === 'toolResult') return []
    if (message.role === 'user') {
      const text = typeof message.content === 'string' ? message.content : message.content
        .map(part => part.type === 'text' ? part.text : '').join('')
      return [{ role: 'user', content: text, timestamp: message.timestamp }]
    }
    const text = message.content.map(part => part.type === 'text' ? part.text : '').join('')
    return text ? [{ ...message, content: [{ type: 'text', text }], diagnostics: undefined }] : []
  })
}

export function projectCheckpoint(checkpoint: NativeCheckPoint): NativeCheckPoint {
  return { ...checkpoint, pending: undefined, messages: visibleMessages(checkpoint.messages) }
}
