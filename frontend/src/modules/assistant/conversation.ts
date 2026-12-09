export type Reply = {
  mode: "deepseek" | "local"
  message: string
  welcome?: boolean
  options?: { label: string; value: string }[]
  links?: { label: string; path: string }[]
  confirmation?: { id: string; summary: string }
  pending?: boolean
}
export type Turn = { message: string } | { choice: string } | { confirm: string } | { reset: true }
type Exchange = { question?: string; reply: Reply }
type State = {
  history: Exchange[]
  busy?: boolean
  sending?: string
  error?: string
  stale?: boolean
}

// Only the current reply can authorize a choice or a confirmation. Never send
// history, user identities, rendered summaries or model-generated parameters.
function questionFor(reply: Reply, turn: Turn) {
  if ("confirm" in turn) {
    if (turn.confirm && turn.confirm === reply.confirmation?.id) return reply.pending ? "重试原操作" : "确认执行"
    return
  }
  if (reply.pending) return
  if ("reset" in turn) return "新对话"
  if ("choice" in turn && reply.confirmation) return
  if ("choice" in turn) return reply.options?.find(option => option.value === turn.choice)?.label
  return turn.message.trim()
}

export function businessLink(path: string) {
  return /^\/m[123]\//.test(path) && !/[\\\s]/.test(path) && !/(?:^|\/)(?:\.|%2e){1,2}(?:\/|$|[?#])/i.test(path)
}

// Each mounted account gets its own in-memory conversation. Refresh only
// reads server state; a lost confirmation response must never auto-resubmit.
export class Conversation {
  private state: State = { history: [] }
  private listeners = new Set<() => void>()
  private exchange: (turn?: Turn) => Promise<Reply>

  constructor(exchange: (turn?: Turn) => Promise<Reply>) {
    this.exchange = exchange
  }

  snapshot = () => this.state
  subscribe = (notify: () => void) => {
    this.listeners.add(notify)
    return () => { this.listeners.delete(notify) }
  }
  private update(state: State) {
    this.state = state
    this.listeners.forEach(notify => notify())
  }

  async run(turn?: Turn) {
    const { history, busy, stale } = this.state
    const last = history.at(-1)?.reply
    if (busy || (turn && (stale || !last))) return false
    const question = turn && last ? questionFor(last, turn) : undefined
    if (turn && !question) return false
    const restart = !turn || "reset" in turn
    this.update({ history, busy: true, sending: restart ? undefined : question })
    try {
      const reply = await this.exchange(turn)
      if (!reply?.message || !["deepseek", "local"].includes(reply.mode)) throw new Error("暂时无法读取回复，请同步会话")
      const next = restart ? [{ reply }] : [...history.slice(-39), { question, reply }]
      this.update({ history: next })
      return true
    } catch (error) {
      const status = error && typeof error === "object" && "status" in error ? Number(error.status) : 0
      const message = error instanceof Error ? error.message : "连接失败，请同步会话"
      const rejected = status >= 400 && status < 500 && ![408, 429].includes(status)
      if (turn && "confirm" in turn && last && !rejected) {
        const current = { ...history.at(-1)!, reply: { ...last, pending: true } }
        this.update({ history: [...history.slice(0, -1), current], error: message })
      } else {
        // Disallow outdated actions when another tab has changed this session.
        this.update({ history, error: message, stale: stale || status === 409 || status === 410 })
      }
      return false
    }
  }
}
