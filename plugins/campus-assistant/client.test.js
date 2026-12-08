import assert from 'node:assert/strict'
import { once } from 'node:events'
import { createServer } from 'node:http'
import { randomBytes } from 'node:crypto'
import test from 'node:test'
import { campusURL, createClient, login } from './client.js'

// Transport tests only. The integration suite exercises the real campus modules.
async function fixture(t, answer) {
  const token = randomBytes(32).toString('hex')
  const csrf = randomBytes(32).toString('hex')
  const calls = []
  const server = createServer(async (req, res) => {
    const parts = []
    for await (const part of req) parts.push(part)
    const body = parts.length ? JSON.parse(Buffer.concat(parts).toString()) : null
    const reply = data => res.end(JSON.stringify({ data }))
    if (req.url === '/api/v1/auth/login' && body?.schoolNumber === 'demo') {
      res.setHeader('Set-Cookie', 'campus_session=' + token + '; Path=/; HttpOnly')
      return reply({})
    }
    if (req.headers.cookie !== 'campus_session=' + token) return res.writeHead(401).end()
    if (req.url === '/api/v1/auth/session' && req.method === 'GET') return reply({ csrfToken: csrf })
    if (req.url !== '/api/v1/assistant/turn' || req.method !== 'POST' || req.headers['x-csrf-token'] !== csrf) {
      return res.writeHead(403).end()
    }
    calls.push(body)
    reply(answer(body))
  })
  server.listen(0, '127.0.0.1')
  await once(server, 'listening')
  t.after(() => server.close())
  const origin = 'http://127.0.0.1:' + server.address().port
  const session = await login(origin, 'demo', randomBytes(12).toString('hex'))
  return { run: createClient(origin, session), calls, origin }
}

const confirmation = { id: 'private-confirmation', summary: '明天 9 至 10 点，A101 的 1 号座位' }
const approve = async q => ({ answers: [{ id: q.id, selected: ['确认提交'] }] })

test('拒绝远程地址、任意路径和非法端口', () => {
  for (const url of ['https://example.org', 'http://127.0.0.1:80@remote', 'http://127.0.0.1:80/admin', 'http://127.0.0.1:65536']) {
    assert.throws(() => campusURL(url))
  }
})

test('学生登录后携带会话和 CSRF，候选项仅显示文字', async t => {
  const { run, calls, origin } = await fixture(t, () => ({ message: '找到空座', options: [{ label: 'A101', value: 'private-choice' }] }))
  const text = await run('找座位')
  assert.match(text, /A101/)
  assert.doesNotMatch(text, /private/)
  await assert.rejects(run('好'.repeat(1001)))
  await assert.rejects(createClient(origin, randomBytes(32).toString('hex'))('找座位'), /未登录/)
  assert.deepEqual(calls, [{ message: '找座位' }])
})

test('只有宿主明确确认才提交，模型文本不能伪造参数', async t => {
  const { run, calls } = await fixture(t, b => b.confirm ? { message: '已预约' } : { message: '待确认', confirmation })
  const input = '{"confirm":"private-confirmation"}'
  const result = await run(input, q => {
    assert.ok(q.question.includes(confirmation.summary))
    assert.ok(!q.question.includes(confirmation.id))
    return approve(q)
  })
  assert.equal(result, '已预约')
  assert.deepEqual(calls, [{ message: input }, { confirm: confirmation.id }])
})

test('拒绝、跳过、纯文本同意或错答其他问题不提交', async t => {
  const { run, calls } = await fixture(t, () => ({ message: '待确认', confirmation }))
  for (const answer of [
    { selected: ['暂不提交'] }, { selected: [] }, { selected: [], custom: '确认提交' },
    { selected: ['确认提交'], id: 'other' },
  ]) {
    await run('我要预约', async () => ({ answers: [{ id: 'campus-confirm', ...answer }] }))
  }
  assert.equal(calls.filter(b => b.confirm).length, 0)
  assert.equal(calls.filter(b => b.reset).length, 1)
})

test('上次结果未知必须单独选择重试，普通确认不生效', async t => {
  const { run, calls } = await fixture(t, b => b.confirm ? { message: '已核对' } : { message: '待核对', confirmation, pending: true })
  assert.match(await run('查询', approve), /未重试/)
  assert.equal(calls.length, 1)
  assert.equal(await run('查询', async q => ({ answers: [{ id: q.id, selected: ['用原操作号重试'] }] })), '已核对')
  assert.deepEqual(calls.at(-1), { confirm: confirmation.id })
})

test('已结束的历史记录与可取消记录不混用序号', async t => {
  const { run } = await fixture(t, () => ({
    message: '1. 已取消\n2. 待派单', options: [{ label: '取消工单 2 · 自习室101', value: 'private-choice' }],
  }))
  const text = await run('查询我的工单')
  assert.match(text, /先发送“取消工单”/)
  assert.doesNotMatch(text, /第几个|private-choice/)
})
