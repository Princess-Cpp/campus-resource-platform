// Smoke tests for the packaged application. All business changes use public HTTP APIs.
import { checkAssistant } from './assistant.mjs'
import { testMailbox } from './local-mail.mjs'
import { authFlows } from './scripts/auth-flows.mjs'
import assert from 'node:assert/strict'
import { execFileSync, spawn } from 'node:child_process'
import { createHash, randomBytes, randomUUID } from 'node:crypto'
import { once } from 'node:events'
import { mkdtemp, readFile, rm, writeFile } from 'node:fs/promises'
import { createServer } from 'node:net'
import { fileURLToPath } from 'node:url'
import { tmpdir } from 'node:os'
import { join, resolve } from 'node:path'
import { setTimeout as delay } from 'node:timers/promises'
import { chromium, request } from 'playwright-core'

const [binary, mode, script] = process.argv.slice(2)
assert(binary && ['pages', 'integration', 'assistant', 'auth'].includes(mode), 'usage: m3-runtime.mjs <binary> pages|integration|assistant|auth [script-id]')
const dsn = process.env.M3_E2E_TEST_DSN ?? ''
assert(/^[^?]*@(?:tcp|unix)\([^)]*\)\/campus_m3_e2e_check(?:\?.*)?$/.test(dsn), 'isolated campus_m3_e2e_check required')
const seedPassword = process.env.M3_E2E_SEED_PASSWORD ?? ''
assert(Buffer.byteLength(seedPassword) >= 10 && Buffer.byteLength(seedPassword) <= 72, 'isolated seed password required')

const unique = randomBytes(6).toString('hex').toUpperCase()
const assistantRoom = '自习室' + (10000 + parseInt(unique.slice(0,7),16)%90000)
const roomID = 'room-' + unique
const seatID = 'seat-' + unique
const reporterNumber = 'REPORT' + unique
const secret = () => randomBytes(32).toString('hex')
const tokens = { M1: secret(), M2: secret(), M3: secret() }
const accounts = []
let baseURL

async function startAddress() {
  const socket = createServer()
  socket.listen(0, '127.0.0.1')
  await once(socket, 'listening')
  const port = socket.address().port
  await new Promise((done, reject) => socket.close(error => error ? reject(error) : done()))
  return '127.0.0.1:' + port
}

async function writeFixtures(dir) {
  const fixture = JSON.parse(await readFile(new URL('../../backend/dev-fixture.json', import.meta.url), 'utf8'))
  const room = { ...fixture.rooms[0], id: roomID, name: mode==='assistant' ? assistantRoom : '联调教室 ' + unique, status: 'ACTIVE',
    seats: [{ ...fixture.rooms[0].seats[0], id: seatID }] }
  const {id, name, area, department, openHour, closeHour, status, seats} = room
  const manifest = join(dir, 'catalog.json')
  await writeFile(manifest, JSON.stringify([{id, name, area, department, openHour, closeHour, status, seats, capacity:fixture.m2Rooms[0].capacity}]), {mode:0o600})
  execFileSync('go', ['run','-mod=readonly','./cmd/catalog-provision',manifest], {
    cwd:new URL('../../backend/', import.meta.url), env:{...process.env, MYSQL_DSN:dsn}, stdio:'inherit',
  })
  // The random test room is available only from the SQL catalog.
  await writeFile(join(dir, 'rooms.json'), JSON.stringify(fixture), {mode: 0o600})
}

async function account(number, login = false) {
  const http = await request.newContext({baseURL, timeout: 6000})
  accounts.push(http)
  const body = {schoolNumber: number, password: login ? seedPassword : secret()}
  if (!login) Object.assign(body, {name: '联调用户', confirmPassword: body.password})
  const session = await api({http}, '/api/v1/auth/' + (login ? 'login' : 'register'), body)
  return {http, csrf: session.csrfToken}
}

async function api(actor, path, data, key = randomUUID()) {
  const options = data === undefined ? {} : {
    method: 'POST', data, headers: {'X-CSRF-Token': actor.csrf ?? '', 'Idempotency-Key': key},
  }
  const response = await actor.http.fetch(path, options)
  const envelope = await response.json()
  assert(response.ok() && 'data' in envelope, path + ' HTTP ' + response.status() + ' ' + (envelope.error?.code ?? 'missing data'))
  return envelope.data
}

async function internal(module, path) {
  const r = await fetch(baseURL + '/api/v1/internal/resources/' + path, {
    headers:{Authorization:'Bearer ' + tokens[module]}, signal:AbortSignal.timeout(5000),
  })
  assert.equal(r.status, 200, path)
  return (await r.json()).data
}

async function report(actor, severity) {
  return api(actor, '/api/v1/m3/workorders', {roomId:roomID, category:'LIGHTING', severity, description:'联调教室的前排照明灯连续闪烁，请检修。'})
}

async function packagedPages() {
  const reporter = await account(reporterNumber)
  const dispatcher = await account('DEV-OP-001', true)
  const order = await report(reporter, 'URGENT')
  const browser = await chromium.launch({executablePath:process.env.M3_CHROME_BIN || undefined})
  try {
    const context = await browser.newContext({baseURL, storageState:await reporter.http.storageState()})
    const page = await context.newPage()
    const errors = []
    page.on('pageerror', e => errors.push(e.message))
    for (const [route, title] of [['/m1/search','查找座位'], ['/m2/apply','申请教室']]) {
      await page.goto(route)
      await page.getByRole('heading', {name:title, exact:true}).waitFor()
    }
    const response = await page.goto('/m3/report')
    assert.equal(response.status(), 200)
    const digest = bytes => createHash('sha256').update(bytes).digest('hex')
    assert.equal(digest(await response.body()), digest(await readFile(new URL('../dist/index.html', import.meta.url))), 'HTML differs from the Vite build')
    const assets = await page.locator('script[type=module][src],link[rel=stylesheet][href]').evaluateAll(nodes =>
      nodes.map(node => ({path:node.getAttribute('src') ?? node.getAttribute('href'), script:node.tagName === 'SCRIPT'})))
    assert(assets.some(a => a.script) && assets.some(a => !a.script), 'missing JavaScript or CSS entry')
    for (const {path, script} of assets) {
      assert.match(path, /^\/assets\/[A-Za-z0-9_.-]+$/)
      const asset = await context.request.get(path)
      assert.equal(asset.status(), 200, path)
      assert.match(asset.headers()['content-type'] ?? '', script ? /javascript/ : /text\/css/, path)
      assert.equal(digest(await asset.body()), digest(await readFile(new URL('../dist' + path, import.meta.url))), 'asset differs: ' + path)
    }
    await page.getByRole('heading', {name:'故障报修', exact:true}).waitFor()
    await page.locator('#m3-room').selectOption(roomID)
    const detailPath = '/m3/workorders/' + order.id
    await page.goto(detailPath)
    await page.getByText('紧急（待复核）', {exact:true}).waitFor()
    assert.equal(await page.getByRole('button', {name:'改判为一般'}).count(), 0)
    const staff = await browser.newContext({baseURL, storageState:await dispatcher.http.storageState()})
    const staffPage = await staff.newPage()
    staffPage.on('pageerror', e => errors.push(e.message))
    await staffPage.goto(detailPath)
    // This request never reached the server. A second tab then resolves the review.
    const otherTab = await staff.newPage()
    await otherTab.goto(detailPath)
    await staffPage.route('**/actions', route => route.abort('internetdisconnected'), {times:1})
    await staffPage.getByRole('button', {name:'确认为紧急'}).click()
    const retry = staffPage.getByRole('button', {name:'重试原操作'})
    await retry.waitFor()
    await otherTab.getByRole('button', {name:'改判为一般'}).click()
    await otherTab.getByText('已复核为一般', {exact:true}).waitFor()
    const result = staffPage.waitForResponse(r => r.url().endsWith('/actions'))
    await retry.click()
    assert.equal((await result).status(),409)
    await staffPage.locator('#m3-assignee').waitFor()
    await staffPage.reload()
    await staffPage.locator('#m3-assignee option[value="repair-2"]').waitFor({state:'attached'})
    assert.equal(await retry.count(),0)
    console.log('M3 recovered from interrupted review and stale retry across tabs and reload.')
    await staffPage.getByText('已复核为一般', {exact:true}).waitFor()
    await page.reload()
    await page.getByText('已复核为一般', {exact:true}).waitFor()
    await page.getByText('调度员复核为一般', {exact:true}).waitFor()
    assert.deepEqual(errors, [])
    console.log('Packaged M3 report and detail rendered. JS/CSS bytes matched the build. Dispatcher review persisted across sessions.')
  } finally {
    await browser.close()
  }
}

async function waitFor(read, predicate, description, summarize, timeout = 45000) {
  const end = Date.now() + timeout
  let last
  do {
    last = await read()
    if (predicate(last)) return last
    await delay(500)
  } while (Date.now() < end)
  throw new Error(description + ' timed out: ' + JSON.stringify(summarize(last)))
}

async function threeModules() {
  const reporter = await account(reporterNumber)
  const dispatcher = await account('DEV-OP-001', true)
  const supervisor = await account('DEV-SUP-001', true)
  await api(supervisor, '/api/v1/m3/escalations')
  await api(dispatcher, '/api/v1/m3/stats')
  await assert.rejects(api(reporter, '/api/v1/m3/stats'), /HTTP 403/)
  const worker = await account('DEV-DEP-001', true)
  const acceptor = await account('DEV-VENUE-001', true)
  const department = await account('DEV-DEP-001', true)
  const venue = await account('DEV-VENUE-001', true)
  // 10:00 tomorrow in Shanghai. The server requires future whole-hour slots.
  const tomorrow = new Date(Date.now() + (24 + 8) * 3600000).toISOString().slice(0,10)
  const slot = n => tomorrow + 'T' + (10 + n) + ':00:00+08:00'
  const availability = new URLSearchParams({startAt:slot(0),endAt:slot(1)})
  const seatAvailable = async () => {
    const seats = await api(reporter, '/api/v1/resources/availability?' + availability)
    return seats.some(s => s.room.id === roomID && s.seat.id === seatID)
  }
  assert.equal(await seatAvailable(), true, 'SQL seat must be initially available')
  const bookingInput = {roomId:roomID, seatId:seatID, startAt:slot(2), endAt:slot(3)}
  const activityInput = {roomId:roomID, startAt:slot(0), endAt:slot(1),
    purpose:'跨模块联调测试的虚构教学活动', attendees:2, contactRef:'campus-email'}
  const appState = (id, status) => waitFor(() => api(reporter, '/api/v1/m2/applications/' + id),
    a => a.status === status && a.syncStatus === 'IDLE', 'M2 ' + status,
    a => ({id:a.id,status:a.status,sync:a.syncStatus}))
  async function approveActivity() {
    let app = await api(reporter, '/api/v1/m2/applications', activityInput)
    for (const approver of [department, venue]) {
      app = await api(approver, '/api/v1/m2/applications/' + app.id + '/actions',
        {action:'APPROVE', expectedVersion:app.version, comment:'同意申请'})
    }
    return appState(app.id, 'APPROVED')
  }
  const booking = await api(reporter, '/api/v1/m1/bookings', bookingInput)
  assert.equal(booking.status, 'RESERVED')
  const application = await approveActivity()
  assert((await api(venue,'/api/v1/m2/activities?roomId='+roomID)).items.some(a=>a.id===application.id))
  await assert.rejects(api(reporter,'/api/v1/m2/activities'), /HTTP 403/)
  assert.equal(await seatAvailable(), false, 'approved classroom must exclude individual bookings')
  let order = await report(reporter, 'URGENT')
  const orderPath = () => '/api/v1/m3/workorders/' + order.id
  const act = (actor, action, fields = {}) => api(actor, orderPath() + '/actions', {action, expectedVersion:order.version, ...fields})
  const orderState = state => waitFor(() => api(reporter, orderPath()), o => o.state === state && o.syncState === 'IDLE',
    'M3 ' + state, o => ({id:o.id,state:o.state,sync:o.syncState}))
  const activeSource = async (module, id) => {
    const source = (await internal(module, 'sources')).find(s => s.sourceBusinessId === id)
    assert(source, module + ' source missing: ' + id)
    return source.active
  }
  const taskVisible = async (actor,kind) => (await api(actor,'/api/v1/m3/notifications')).items.some(n=>n.workorderId===order.id && n.kind===kind && n.canOpen)
  assert(await taskVisible(dispatcher,'WORKORDER_DISPATCH_DUE'))
  order = await act(dispatcher, 'CONFIRM_URGENCY')
  order = await act(dispatcher, 'ASSIGN', {assigneeId:'department-1', comment:'请检查照明线路'})
  order = await act(worker, 'ACCEPT_ASSIGNMENT')
  order = await act(worker, 'START')
  order = await orderState('IN_PROGRESS')
  assert.equal(await activeSource('M3',order.id), true)
  const affected = (await api(reporter, '/api/v1/m1/bookings')).find(b => b.id === booking.id)
  assert.equal(affected?.status, 'CANCELLED')
  assert.equal(affected.reason, 'MAINTENANCE')
  console.log('M3',order.id,'blocked room',roomID,'and M1',booking.id,'was cancelled for maintenance.')
  try {
    await appState(application.id, 'CANCELLED')
  } catch (error) {
    const pending = (await internal('M3','maintenance-impacts')).find(e => e.sourceBusinessId === order.id)
    console.error('M1 delivery for this order:', JSON.stringify(pending ?? null))
    throw error
  }
  assert.equal(await activeSource('M2',application.id), false)
  assert.equal(await activeSource('M3',order.id), true)
  order = await act(worker, 'FINISH', {comment:'已经修复照明并完成现场检查'})
  assert.equal(order.state,'AWAITING_ACCEPTANCE')
  assert(await taskVisible(acceptor,'WORKORDER_ACCEPTANCE_DUE'))
  assert.equal(await activeSource('M3',order.id),true)
  assert.equal(await seatAvailable(), false, 'unfinished acceptance must keep the seat blocked')
  order = await act(acceptor, 'APPROVE_ACCEPTANCE', {comment:'独立验收通过'})
  order = await orderState('COMPLETED')
  assert.equal(await activeSource('M3',order.id),false)
  assert.equal(await seatAvailable(), true, 'seat unavailable after both releases')
  console.log('M2 cancelled the activity and released its source. Independent acceptance released M3 and restored the seat.')

  const secondBooking = await api(reporter, '/api/v1/m1/bookings', bookingInput)
  const secondActivity = await approveActivity()
  const admin = await account('DEV-ROOM-001', true)
  const disablePath = '/api/v1/admin/rooms/' + roomID + '/disable'
  const reason = '供电检修，需要暂停使用教室'
  await assert.rejects(api(reporter, disablePath, {reason, force:true}), /HTTP 403 FORBIDDEN/)
  const browser = await chromium.launch({executablePath:process.env.M3_CHROME_BIN || undefined})
  try {
    const page = await browser.newPage({baseURL, storageState:await admin.http.storageState()})
    const venuePage = await browser.newPage({baseURL,storageState:await venue.http.storageState()})
    await venuePage.goto('/m2/activities')
    await venuePage.getByRole('row').filter({hasText:unique}).getByRole('button').first().click()
    await venuePage.getByRole('dialog').getByText('申请编号 '+secondActivity.id).waitFor()
    const studentPage = await browser.newPage({baseURL,storageState:await reporter.http.storageState()})
    await studentPage.goto('/m2/notifications')
    await studentPage.getByRole('button',{name:'标为已读'}).first().click()
    await studentPage.getByRole('link',{name:'查看申请'}).first().click()
    await studentPage.getByRole('dialog').getByText('申请编号 '+secondActivity.id).waitFor()
    await studentPage.goto('/m1/notifications')
    await studentPage.getByText('维修下架',{exact:true}).waitFor()
    await page.goto('/m2/rooms/admin')
    await page.getByLabel('辖区教室').selectOption(roomID)
    await page.getByLabel('停用原因').fill(reason)
    await page.getByRole('button', {name:'停用教室',exact:true}).click()
    await page.getByText(/受影响的个人预约 1 条，教室活动 1 场/).waitFor()
    assert.equal((await api(reporter, '/api/v1/m1/bookings')).find(b => b.id === secondBooking.id)?.status, 'RESERVED')
    await page.getByRole('button', {name:'确认紧急停用并处理已有使用'}).click()
    await page.getByText(/已停用。取消个人预约 1 条/).waitFor()
  } finally {
    await browser.close()
  }
  const cancelled = (await api(reporter, '/api/v1/m1/bookings')).find(b => b.id === secondBooking.id)
  assert.equal(cancelled?.status, 'CANCELLED')
  assert.equal(cancelled.reason, 'ROOM_DISABLED')
  const finalActivity = await appState(secondActivity.id, 'CANCELLED')
  assert.equal(finalActivity.events.filter(e => e.action === 'ROOM_DISABLED').length, 1)
  assert.equal(await activeSource('M2',secondActivity.id), false)
  assert.equal((await api(admin, disablePath, {reason, force:true})).status, 'DISABLED')
  await assert.rejects(api(reporter, '/api/v1/m1/bookings', bookingInput), /HTTP 409 RESOURCE_UNAVAILABLE/)
  await assert.rejects(api(reporter, '/api/v1/m2/applications', activityInput), /HTTP 409 RESOURCE_UNAVAILABLE/)

  order = await report(reporter, 'URGENT')
  order = await act(dispatcher, 'CONFIRM_URGENCY')
  order = await act(dispatcher, 'ASSIGN', {assigneeId:'department-1', comment:'检查停用教室'})
  order = await act(worker, 'ACCEPT_ASSIGNMENT')
  order = await act(worker, 'START')
  order = await orderState('IN_PROGRESS')
  assert.equal(await activeSource('M3',order.id), true)
  order = await act(worker, 'FINISH', {comment:'现场已完成检修'})
  order = await act(acceptor, 'APPROVE_ACCEPTANCE', {comment:'现场独立复核通过'})
  order = await orderState('COMPLETED')
  assert.equal(await activeSource('M3',order.id), false)
  assert.equal(await seatAvailable(), false, 'repair acceptance must preserve administrative disable')
  console.log('Administrator disabled', roomID, 'via packaged UI. Booking', secondBooking.id,
    'cancelled; activity', secondActivity.id, 'cancelled and released; independent repair acceptance preserved DISABLED.')
  const enablePath = '/api/v1/admin/rooms/' + roomID + '/enable'
  await assert.rejects(api(reporter, enablePath, {reason:'检修完成'}), /HTTP 403 FORBIDDEN/)
  const reopen = await chromium.launch({executablePath:process.env.M3_CHROME_BIN || undefined})
  try {
    const page = await reopen.newPage({baseURL, storageState:await admin.http.storageState()})
    await page.goto('/m2/rooms/admin')
    await page.getByLabel('辖区教室').selectOption(roomID)
    await page.getByLabel('启用原因').fill('检修完成，恢复开放')
    await page.getByRole('button', {name:'重新启用教室',exact:true}).click()
    await page.getByText(/已重新启用/).waitFor()
  } finally {
    await reopen.close()
  }
  assert.equal((await api(admin, enablePath, {reason:'重复请求'})).status, 'ACTIVE')
  assert.equal(await seatAvailable(), true, 'enabling must restore the same seat')
  await api(reporter, '/api/v1/m1/bookings', bookingInput)
  for (const [module,text] of [['m1','座位预约'],['m2','教室申请']]) {
    const items = await waitFor(() => api(reporter,'/api/v1/'+module+'/notifications'),
      rows=>rows.some(n=>n.status==='DELIVERED'),module+' delivery',rows=>rows.map(n=>n.status),15000)
    const event = items.find(n=>n.status==='DELIVERED').eventId
    const path = '/api/v1/'+module+'/notifications/'+encodeURIComponent(event)+'/read'
    await assert.rejects(api(admin,path,{}),/HTTP 404/)
    await api(reporter,path,{})
    assert((await api(reporter,'/api/v1/'+module+'/notifications')).find(n=>n.eventId===event).readAt)
    assert(mailbox.messages.some(m=>m.includes(text+'有新的消息') && m.includes('To: student@example.test')))
  }
  console.log('M1/M2 inbox ownership, local SMTP delivery, M2 activity and notification links, M3 task recipients passed.')
  console.log('Administrator enabled', roomID, 'via packaged UI after repair acceptance; the same seat is bookable again.')


}

const dir = await mkdtemp(join(tmpdir(), 'campus-m3-runtime-'))
let child, exit, mailbox
try {
  await writeFixtures(dir)
  const recipients = join(dir,'test-mail.json')
  if (mode==='integration') {
    mailbox = await testMailbox()
    await writeFile(recipients,JSON.stringify({[reporterNumber]:'student@example.test'}),{mode:0o600})
  }
  const address = await startAddress()
  baseURL = 'http://' + address
  const launcher = fileURLToPath(new URL('../../scripts/dev-integrated.sh', import.meta.url))
  child = spawn(launcher, [resolve(binary)], {stdio:['ignore','inherit','inherit'], env:{
    ...process.env, CAMPUS_DEEPSEEK_API_KEY:'', LISTEN_ADDR:address, GIN_MODE:'release', MYSQL_DSN:dsn, COOKIE_SECURE:'false',
    AUTH_DEV_PASSWORD:seedPassword, M1_CODE_SECRET:tokens.M1, M2_CATALOG_DEV_SEED:'false',
    M1_DEV_FIXTURE:join(dir,'rooms.json'),
    M2_SERVICE_TOKEN:tokens.M2, M3_SERVICE_TOKEN:tokens.M3, M1_IMPACT_SERVICE_TOKEN:secret(),
    M3_DEV_SMTP_ADDR:mailbox?.address ?? '', M3_DEV_NOTIFICATION_RECIPIENTS:mailbox ? recipients : '',
  }})
  exit = once(child,'exit')
  await Promise.race([waitFor(async () => {
    try { return (await fetch(baseURL+'/health/ready',{signal:AbortSignal.timeout(1000)})).status } catch { return 0 }
  }, status => status===200, 'server readiness', status => status, 20000), exit.then(([code]) => {throw new Error('server exited: '+code)})])
  if (mode === 'pages') await packagedPages()
  else if (mode === 'assistant') await checkAssistant({
    baseURL, actor:await account(reporterNumber), other:await account('OTHER'+unique), api, room:assistantRoom, roomID, dir,
  })
  else if (mode === 'auth') await authFlows({ baseURL, only: script })
  else await threeModules()
} finally {
  if (child?.pid && child.exitCode === null && !child.signalCode) {child.kill(); await exit}
  mailbox?.close()
  await Promise.all(accounts.map(http => http.dispose()))
  await rm(dir,{recursive:true,force:true})
}
