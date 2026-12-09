// Run against the packaged application. Inspect each write independently via
// the original module's personal list, not just a successful chat response.
import assert from 'node:assert/strict'
import { spawn } from 'node:child_process'
import { once } from 'node:events'
import { writeFile } from 'node:fs/promises'
import { join } from 'node:path'
import { fileURLToPath } from 'node:url'
import { chromium } from 'playwright-core'

export async function checkAssistant({baseURL, actor, other, api, room, roomID, dir}) {
  const route = '/api/v1/assistant/turn'
  const send = body => api(actor, route, body)
  const say = message => send({message})
  const status = () => api(actor,'/api/v1/assistant/session')
  const bookings = async () => (await api(actor,'/api/v1/m1/bookings')) ?? []
  const applications = async () => (await api(actor,'/api/v1/m2/applications')).items ?? []
  const orders = async () => (await api(actor,'/api/v1/m3/workorders?view=mine')).items ?? []
  assert.equal((await fetch(baseURL+'/api/v1/assistant/session')).status,401)
  assert.equal((await actor.http.post(route,{data:{message:'我的预约'}})).status(),403)
  await assert.rejects(send({message:'查座位',action:'approve',userId:'other'}), /HTTP 400/)
  assert.equal((await status()).mode,'local')

  const browser = await chromium.launch({executablePath:process.env.M3_CHROME_BIN || undefined})
  try {
    const page = await browser.newPage({baseURL,storageState:await actor.http.storageState()})
    page.setDefaultTimeout(10000)
    await page.goto('/assistant')
    const input = page.getByRole('textbox',{name:'输入消息'})
    const button = name => page.getByRole('button',{name,exact:true})
    async function submit(message) {
      await input.fill(message)
      await button('发送').click()
    }
    await submit('明天下午两点到四点，A楼'+room+'有哪些空座？')
    await page.getByRole('button',{name:/A01/}).click()
    await button('确认执行').waitFor()
    const denied = (await status()).confirmation.id
    await button('暂不执行').click()
    await page.getByText('今天想办什么？').waitFor()
    await send({confirm:denied})
    assert.equal((await bookings()).length,0)
    await submit('明天 14:00 到 16:00，A楼'+room+'有哪些空座？')
    await page.getByRole('button',{name:/A01/}).waitFor()
    await submit('选第一个')
    await button('确认执行').waitFor()
    const {id} = (await status()).confirmation
    assert.notEqual(id,denied)
    assert.equal((await say('确认')).confirmation.id,id)
    assert.equal((await api(other,route,{confirm:id})).confirmation,undefined)
    assert.equal((await bookings()).length,0)
    await page.reload()
    await button('确认执行').click()
    await page.getByText(/预约回执/).waitFor()
    assert.match((await send({confirm:id})).message,/已预约/)
    assert.deepEqual((await bookings()).map(b=>[b.roomId,b.status]),[[roomID,'RESERVED']])
    await submit('查询我的预约')
    await page.getByRole('button',{name:/取消预约 1/}).click()
    await button('确认执行').click()
    await page.getByText(/预约回执.*已取消/s).waitFor()
    assert.equal((await bookings())[0].status,'CANCELLED')
  } finally { await browser.close() }

  const missing = await say('我想预约一间教室')
  assert.match(missing.message,/日期.*起止时间.*区域.*人数.*用途/)
  assert(!missing.confirmation)
  await say('后天 15:00 到 17:00，A楼'+room)
  const purpose = '软件工程课程的小组答辩排练'
  const app = await say('12人，用于'+purpose+'。哪间教室合适？')
  assert.match(app.confirmation.summary,/12 人/)
  assert.ok(app.confirmation.summary.split('\n').includes(purpose))
  assert.equal((await applications()).length,0)
  await Promise.all([send({confirm:app.confirmation.id}),send({confirm:app.confirmation.id})])
  assert.deepEqual((await applications()).map(a=>[a.roomId,a.status,a.details.purpose]),[[roomID,'SUBMITTED',purpose]])
  assert.match((await say('查询我的教室申请')).message,/待院系审批/)
  const withdraw = await say('撤回教室申请')
  assert.equal(withdraw.options.length,1)
  const selected = await send({choice:withdraw.options[0].value})
  assert.match((await send({confirm:selected.confirmation.id})).message,/已撤销/)
  assert.equal((await applications())[0].status,'CANCELLED')

  const order = await say('A楼'+room+'前排照明灯持续闪烁影响阅读，普通报修')
  assert.match(order.confirmation.summary,/照明/)
  assert.equal((await orders()).length,0)
  assert.match((await send({confirm:order.confirmation.id})).message,/待派单/)
  assert.deepEqual((await orders()).map(o=>[o.roomId,o.state]),[[roomID,'REPORTED']])
  assert.match((await say('查询我的工单')).message,/待派单/)
  const cancel = await say('取消我的工单')
  assert.equal(cancel.options.length,1)
  const proposal = await say('第一个')
  assert.match((await send({confirm:proposal.confirmation.id})).message,/已取消/)
  assert.equal((await orders())[0].state,'CANCELLED')
  if (process.env.CAMPUS_CHECK_DSH === '1') {
    const patch = join(dir, 'dsh-probe.yml')
    const probe = fileURLToPath(new URL('./dsh-probe.mjs',import.meta.url))
    await writeFile(patch, '- insert:\n    - id: campus-ci-read\n      name: '+JSON.stringify(probe)+'\n')
    const token = (await actor.http.storageState()).cookies.find(c=>c.name==='campus_session').value
    const child = spawn('dsh',['--profile','campus','--patch',patch,'--no-open','--host','127.0.0.1','--port','39392'],{
      timeout:60000, stdio:[...Array(9).fill('ignore'),'pipe'],
      env:{PATH:process.env.PATH,HOME:process.env.HOME,DSH_HOME:process.env.DSH_HOME,
        DSH_TELEMETRY_DISABLED:'1',CAMPUS_AUTH_PIPE:'9',CAMPUS_URL:baseURL,CAMPUS_EXPECTED_ORDER:(await orders())[0].id},
    })
    child.stdio[9].end(token)
    const [code] = await once(child,'exit')
    assert.equal(code,0,'DSH must read the same cancelled work order via the registered plugin')
    console.log('Installed DSH plugin verified the same cancelled order through campus_assistant.')
  }
  console.log('Campus assistant passed: packaged browser, ten actions, public API readback, clarification, consent, replay, session isolation and CSRF.')
}
