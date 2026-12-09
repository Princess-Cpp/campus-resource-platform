import { useEffect, useLayoutEffect, useRef, useState, useSyncExternalStore } from "react"
import { Link } from "react-router"
import {
  ArmchairIcon, ArrowRightIcon, ArrowUpIcon, ArrowUpRightIcon, Building2Icon, CheckIcon,
  ClipboardCheckIcon, MessagesSquareIcon, RefreshCwIcon, SquarePenIcon, WrenchIcon,
} from "lucide-react"

import { Button } from "@/components/ui/button"
import { Spinner } from "@/components/ui/spinner"
import { Textarea } from "@/components/ui/textarea"
import { request } from "@/modules/common/api"
import { ensureSession, useSession } from "@/modules/common/session"
import { businessLink, Conversation, type Reply, type Turn } from "./conversation"

const suggestions = [
  { icon: ArmchairIcon, title: "找自习座位", prompt: "明天 14:00 到 16:00，A楼有哪些空座？" },
  { icon: Building2Icon, title: "申请整间教室", prompt: "我要申请一间教室" },
  { icon: WrenchIcon, title: "上报故障", prompt: "A楼自习室101前排照明灯持续闪烁影响阅读，普通报修" },
]

function Welcome({ message, send }: { message: string; send: (turn: Turn) => void }) {
  return (
    <div className="my-auto py-4">
      <div className="mb-5 flex items-center gap-3 sm:mb-8 sm:flex-col sm:text-center">
        <span className="grid size-11 shrink-0 place-items-center rounded-2xl bg-teal-50 text-teal-700 dark:bg-teal-950 dark:text-teal-300">
          <MessagesSquareIcon className="size-6" />
        </span>
        <div>
          <h1 className="mb-1 text-xl font-semibold tracking-tight sm:text-2xl">今天想办什么？</h1>
          <p className="text-sm leading-relaxed text-muted-foreground">{message}</p>
        </div>
      </div>
      <div className="grid gap-2 sm:grid-cols-3 sm:gap-3">
        {suggestions.map(({ icon: Icon, title, prompt }) => (
          <button
            type="button" key={title} onClick={() => send({ message: prompt })}
            className="group flex cursor-pointer items-center gap-3 rounded-xl border bg-card p-3 text-left transition-colors hover:border-teal-600/50 hover:bg-muted/40 focus-visible:ring-2 sm:flex-col sm:items-start sm:p-4"
          >
            <Icon className="size-5 shrink-0 text-teal-700 dark:text-teal-300" />
            <span className="flex-1 text-sm font-medium sm:flex-none">{title}
              <span className="mt-1 block text-xs leading-relaxed font-normal text-muted-foreground sm:text-sm">{prompt}</span>
            </span>
            <ArrowUpRightIcon className="size-4 shrink-0 text-muted-foreground group-hover:text-foreground sm:absolute sm:ml-auto sm:self-end" />
          </button>
        ))}
      </div>
      <div className="mt-4 flex flex-wrap justify-center gap-1 sm:mt-6 sm:gap-2">
        {["我的预约", "我的教室申请", "我的工单"].map(label => (
          <Button key={label} size="sm" variant="secondary" className="rounded-full" onClick={() => send({ message: "查询" + label })}>
            {label}<ArrowRightIcon />
          </Button>
        ))}
      </div>
    </div>
  )
}

function Answer({ reply, active, send }: { reply: Reply; active: boolean; send: (turn: Turn) => void }) {
  const { confirmation, pending } = reply
  return (
    <div className="flex items-start gap-3">
      <div className="grid size-8 shrink-0 place-items-center rounded-xl bg-teal-50 text-teal-700 dark:bg-teal-950 dark:text-teal-300">
        <MessagesSquareIcon className="size-4" />
      </div>
      <div className="min-w-0 space-y-3 pt-1">
        <p className="whitespace-pre-wrap">{reply.message}</p>
        {active && !pending && !confirmation && !!reply.options?.length && (
          <div className="flex flex-wrap gap-2">
            {reply.options.map(({ label, value }) => (
              <Button key={value} variant="outline" className="h-auto min-h-9 max-w-full py-2 text-left whitespace-normal" onClick={() => send({ choice: value })}>
                {label}
              </Button>
            ))}
          </div>
        )}
        {confirmation && (
          <div className="space-y-3 rounded-xl border bg-muted/40 p-4">
            <div className="flex items-center gap-2 font-medium">
              <ClipboardCheckIcon className="size-4" />{active ? pending ? "待核对结果" : "请核对操作" : "操作内容"}
            </div>
            <p className="whitespace-pre-wrap">{confirmation.summary}</p>
            {active && (
              <div className="flex flex-wrap gap-2">
                <Button onClick={() => send({ confirm: confirmation.id })}>
                  {pending ? <RefreshCwIcon /> : <CheckIcon />}{pending ? "重试原操作" : "确认执行"}
                </Button>
                {!pending && <Button variant="outline" onClick={() => send({ reset: true })}>暂不执行</Button>}
              </div>
            )}
          </div>
        )}
        {!!reply.links?.length && (
          <div className="flex flex-wrap gap-x-4 gap-y-1">
            {reply.links.filter(link => businessLink(link.path)).map(({ path, label }) => (
              <Link key={path} to={path} className="inline-flex items-center gap-1 font-medium text-teal-700 hover:underline dark:text-teal-300">
                {label}<ArrowRightIcon className="size-3.5" />
              </Link>
            ))}
          </div>
        )}
      </div>
    </div>
  )
}

function Question({ text }: { text: string }) {
  return <p className="ml-auto w-fit max-w-[88%] rounded-2xl rounded-tr-sm bg-primary px-4 py-2.5 whitespace-pre-wrap text-primary-foreground">{text}</p>
}

export function AssistantPage() {
  const { data } = useSession()
  return data && <Chat key={data.actor.id} />
}

function Chat() {
  const [chat] = useState(() => new Conversation(turn => {
    const signal = AbortSignal.timeout(45_000)
    return turn
      ? request<Reply>("/assistant/turn", { method: "POST", body: JSON.stringify(turn), signal })
      : request<Reply>("/assistant/session", { cache: "no-store", signal })
  }))
  const { history, busy, sending, error, stale } = useSyncExternalStore(chat.subscribe, chat.snapshot)
  const latest = history.at(-1)?.reply
  const blocked = !latest || stale || !!latest.pending
  const welcome = history.length === 1 && latest?.welcome && !blocked && !sending
  const [draft, setDraft] = useState("")
  const log = useRef<HTMLDivElement>(null)

  useEffect(() => {
    void chat.run()
    const verify = () => { if (!document.hidden) void ensureSession(true) }
    document.addEventListener("visibilitychange", verify)
    return () => document.removeEventListener("visibilitychange", verify)
  }, [chat])

  useLayoutEffect(() => {
    if (log.current) log.current.scrollTop = welcome ? 0 : log.current.scrollHeight
  }, [history, sending, welcome, error])

  async function send(turn: Turn) {
    if (await chat.run(turn)) setDraft("")
  }

  return (
    <section className="mx-auto flex h-[calc(100dvh-var(--header-height))] w-full max-w-3xl min-w-0 flex-col px-4 md:h-[calc(100dvh-var(--header-height)-1rem)] lg:px-6">
      <div className="flex shrink-0 items-center justify-between gap-2 pt-3 pb-1 sm:pt-5">
        <span className="flex items-center gap-2 text-xs text-muted-foreground">
          {latest && <><span className="size-1.5 rounded-full bg-teal-600 dark:bg-teal-400" />{latest.mode === "deepseek" ? "DeepSeek" : "本地解析"}</>}
        </span>
        <Button variant="ghost" size="sm" disabled={busy || !latest || latest.pending || stale} onClick={() => send({ reset: true })}>
          <SquarePenIcon />新对话
        </Button>
      </div>
      <div ref={log} role="log" aria-label="会话记录" className="flex min-h-0 flex-1 flex-col gap-6 overflow-y-auto overscroll-contain px-1 py-4 text-sm leading-6 [overflow-wrap:anywhere]">
        {welcome ? <Welcome message={latest.message} send={send} /> : history.map(({ question, reply }, index) => (
          <div key={index} className="space-y-5">
            {question && <Question text={question} />}
            <Answer reply={reply} active={index === history.length - 1 && !busy && !stale} send={send} />
          </div>
        ))}
        {sending && <Question text={sending} />}
        {busy && <p className="flex items-center gap-2 text-sm text-muted-foreground"><Spinner />{sending ? "正在处理…" : "正在同步会话…"}</p>}
      </div>
      <div className="shrink-0 space-y-2 pt-2 pb-4 sm:pb-6">
        {(error || latest?.pending) && (
          <div role="alert" className="flex flex-wrap items-center gap-2 rounded-xl border border-amber-500/30 bg-amber-500/5 p-3 text-sm">
            <div className="min-w-40 flex-1">
              {error && <p>{error}</p>}
              {latest?.pending && <p>操作结果尚未确认，请先同步会话，或使用原操作重试。</p>}
            </div>
            <Button variant="outline" size="sm" disabled={busy} onClick={() => void chat.run()}><RefreshCwIcon />同步会话</Button>
          </div>
        )}
        <form
          onSubmit={event => {
            event.preventDefault()
            if (!busy && !blocked && draft.trim()) void send({ message: draft.trim() })
          }}
          className="flex items-end gap-2 rounded-2xl border bg-card p-2 shadow-sm focus-within:border-teal-600/60 focus-within:ring-2 focus-within:ring-teal-600/10"
        >
          <Textarea
            aria-label="输入消息" autoComplete="off" maxLength={1000} rows={2} value={draft} disabled={blocked} readOnly={busy}
            placeholder={latest?.pending ? "请先核对上面的操作" : latest?.confirmation ? "想修改内容？告诉我需要调整的地方…" : "告诉我你想办理的事…"}
            className="max-h-32 min-h-12 resize-none rounded-none border-0 shadow-none focus-visible:ring-0 dark:bg-transparent"
            onChange={event => setDraft(event.target.value)}
            onKeyDown={event => {
              if (event.key === "Enter" && !event.shiftKey && !event.nativeEvent.isComposing && event.keyCode !== 229) {
                event.preventDefault()
                event.currentTarget.form?.requestSubmit()
              }
            }}
          />
          <Button type="submit" aria-label="发送" size="icon" className="size-9 rounded-xl" disabled={busy || blocked || !draft.trim()}>
            <ArrowUpIcon />
          </Button>
        </form>
        <p className="text-center text-xs leading-5 text-muted-foreground">
          {latest?.mode === "deepseek" ? "消息将交给 DeepSeek 理解，请勿输入密码或个人隐私。" : "预约、申请、报修和取消都需要你确认。"}
          <span className="ml-2 hidden sm:inline">Enter 发送，Shift + Enter 换行</span>
        </p>
      </div>
    </section>
  )
}
