import assert from "node:assert/strict"
import test from "node:test"

import { businessLink, Conversation, type Reply, type Turn } from "./conversation.ts"

const start: Reply = { mode: "local", message: "请选择座位", options: [{ label: "前排 01", value: "seat-choice" }] }
const review: Reply = { mode: "local", message: "请核对", confirmation: { id: "proposal-1", summary: "预约前排 01" } }
const result: Reply = { mode: "local", message: "预约成功" }

test("仅接受本轮选项和确认，连续点击只发出一次请求", async () => {
  const calls: (Turn | undefined)[] = []
  const chat = new Conversation(async turn => {
    calls.push(turn)
    return !turn ? start : "choice" in turn ? review : result
  })
  await chat.run()
  assert.equal(await chat.run({ choice: "unrelated" }), false)
  await chat.run({ choice: "seat-choice" })
  assert.equal(await chat.run({ choice: "seat-choice" }), false)
  assert.equal(await chat.run({ confirm: "stale" }), false)
  const request = { confirm: "proposal-1" }
  const outcomes = await Promise.all([chat.run(request), chat.run(request)])
  assert.deepEqual(outcomes, [true, false])
  assert.deepEqual(calls, [undefined, { choice: "seat-choice" }, request])
  assert.equal(await chat.run(request), false)
  assert.equal(chat.snapshot().history.at(-1)?.reply.message, "预约成功")
})

test("文字回复只能发消息，修改后旧确认单立即失效", async () => {
  const calls: (Turn | undefined)[] = []
  const chat = new Conversation(async turn => {
    calls.push(turn)
    if (turn && "message" in turn && turn.message === "改到下午") {
      return { ...review, confirmation: { id: "proposal-2", summary: "改到下午" } }
    }
    return review
  })
  await chat.run()
  await chat.run({ message: "确认" })
  await chat.run({ message: "改到下午" })
  assert.equal(await chat.run({ confirm: "proposal-1" }), false)
  assert.deepEqual(calls, [undefined, { message: "确认" }, { message: "改到下午" }])
})

test("确认请求丢失时禁用其他动作，仅允许同一操作重试；刷新不会自动提交", async () => {
  const calls: (Turn | undefined)[] = []
  const chat = new Conversation(async turn => {
    calls.push(turn)
    if (!turn) return calls.length === 1 ? review : { ...review, pending: true }
    if (calls.length === 2) throw new Error("断网")
    return result
  })
  await chat.run()
  const original = { confirm: "proposal-1" }
  assert.equal(await chat.run(original), false)
  assert.equal(chat.snapshot().history.at(-1)?.reply.pending, true)
  assert.equal(await chat.run({ reset: true }), false)
  assert.equal(await chat.run({ message: "重新预约" }), false)
  await chat.run()
  assert.deepEqual(calls, [undefined, original, undefined])
  assert.equal(await chat.run({ confirm: "another" }), false)
  await chat.run(original)
  assert.deepEqual(calls.at(-1), original)
  assert.equal(chat.snapshot().history.at(-1)?.reply.pending, undefined)
})

test("过期确认被拒绝后只能先同步，新会话及其他账号不继承旧记录", async () => {
  let initial = true
  const chat = new Conversation(async turn => {
    if (turn) throw Object.assign(new Error("已变化"), { status: 409 })
    if (initial) { initial = false; return review }
    return result
  })
  await chat.run()
  await chat.run({ confirm: "proposal-1" })
  assert.equal(chat.snapshot().stale, true)
  assert.equal(await chat.run({ confirm: "proposal-1" }), false)
  await chat.run()
  assert.equal(chat.snapshot().stale, undefined)
  assert.deepEqual(chat.snapshot().history, [{ reply: result }])
  const other = new Conversation(async () => start)
  assert.deepEqual(other.snapshot().history, [])
})

test("会话里的跳转只允许三个业务模块的站内链接", () => {
  assert.equal(businessLink("/m2/applications?id=123"), true)
  assert.equal(businessLink("/m3/workorders/abc"), true)
  for (const link of ["//external.example", "javascript:alert(1)", "/api/v1/auth", "/m2/../login", "/m1/%2E./admin", "/m3/\\external"]) {
    assert.equal(businessLink(link), false)
  }
})
