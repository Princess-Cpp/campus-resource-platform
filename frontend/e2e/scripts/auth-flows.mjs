// Browser automation for the natural-language scripts E2E-AUTH-001 … 006 in this
// directory. One script = one { id, title, run } entry below, in the same order.
import assert from 'node:assert/strict'
import { randomBytes } from 'node:crypto'
import { chromium } from 'playwright-core'

const path = page => new URL(page.url()).pathname
const session = async context => (await context.request.get('/api/v1/auth/session')).json()

async function submitRegister(page, student, change = {}) {
  await page.goto('/register')
  await page.getByLabel('学工号', { exact: true }).fill(student.schoolNumber)
  await page.getByLabel('姓名', { exact: true }).fill(student.name)
  await page.getByLabel('密码', { exact: true }).fill(change.password ?? student.password)
  await page.getByLabel('确认密码', { exact: true }).fill(change.confirm ?? change.password ?? student.password)
  await page.getByRole('button', { name: '注册并登录' }).click()
}

async function submitLogin(page, student, password = student.password) {
  await page.goto('/login')
  await page.getByLabel('学工号', { exact: true }).fill(student.schoolNumber)
  await page.getByLabel('密码', { exact: true }).fill(password)
  await page.getByRole('button', { name: '登录', exact: true }).click()
}

async function landsOnStudentHome(page, context, student) {
  await page.waitForURL('**/m1/search')
  await page.getByRole('heading', { name: '查找座位', exact: true }).waitFor()
  const { data } = await session(context)
  assert.equal(data.actor.schoolNumber, student.schoolNumber)
  assert.deepEqual(data.actor.roles, ['student'])
  await page.getByText(student.name, { exact: true }).first().waitFor()
}

const scripts = [
  {
    id: 'E2E-AUTH-001', title: '注册学生账号并自动登录',
    run: async ({ page, context, student }) => {
      await submitRegister(page, student)
      await landsOnStudentHome(page, context, student)
    },
  },
  {
    id: 'E2E-AUTH-002', title: '注册输入校验：两次密码不一致、学工号已注册', requires: 'E2E-AUTH-001',
    run: async ({ page, student }) => {
      let registrations = 0
      page.on('request', request => { if (request.url().endsWith('/api/v1/auth/register')) registrations++ })
      await submitRegister(page, student, { confirm: student.password + 'x' })
      await page.getByText('两次输入的密码不一致', { exact: true }).waitFor()
      assert.equal(await path(page), '/register')
      assert.equal(registrations, 0, 'mismatched passwords must be rejected before any request')
      await page.reload()
      await submitRegister(page, student)
      await page.getByText('该学工号已注册，请直接登录', { exact: true }).waitFor()
      await page.getByText('注册失败', { exact: true }).waitFor()
      assert.equal(await path(page), '/register')
    },
  },
  {
    id: 'E2E-AUTH-003', title: '已注册账号用正确密码登录', requires: 'E2E-AUTH-001',
    run: async ({ page, context, student }) => {
      await submitLogin(page, student)
      await landsOnStudentHome(page, context, student)
    },
  },
  {
    id: 'E2E-AUTH-004', title: '密码错误时登录失败且不建立会话', requires: 'E2E-AUTH-001',
    run: async ({ page, context, student }) => {
      await submitLogin(page, student, student.password + 'wrong')
      await page.getByText('学工号或密码错误', { exact: true }).waitFor()
      await page.getByText('登录失败', { exact: true }).waitFor()
      assert.equal(await path(page), '/login')
      assert.equal((await context.request.get('/api/v1/auth/session')).status(), 401)
    },
  },
  {
    id: 'E2E-AUTH-005', title: '未登录访问受保护页面时跳转到登录页',
    run: async ({ page }) => {
      await page.goto('/m1/search')
      await page.waitForURL('**/login')
      await page.getByText('登录校园资源服务平台', { exact: true }).waitFor()
    },
  },
  {
    id: 'E2E-AUTH-006', title: '退出登录后会话失效', requires: 'E2E-AUTH-001',
    run: async ({ page, context, student }) => {
      await submitLogin(page, student)
      await page.waitForURL('**/m1/search')
      await page.getByText(student.name, { exact: true }).first().click()
      await page.getByRole('menuitem', { name: '退出登录' }).click()
      await page.waitForURL('**/login')
      assert.equal((await context.request.get('/api/v1/auth/session')).status(), 401)
      await page.goto('/m1/search')
      await page.waitForURL('**/login')
    },
  },
]

// Run every script, or the named one together with the scripts it depends on.
export async function authFlows({ baseURL, only }) {
  const selected = only ? scripts.filter(s => s.id === only || s.id === scripts.find(x => x.id === only)?.requires) : scripts
  assert(selected.length, 'unknown script: ' + only)
  const student = {
    schoolNumber: 'E2E' + randomBytes(5).toString('hex').toUpperCase(),
    name: '端到端测试学生', password: randomBytes(12).toString('base64url'),
  }
  const browser = await chromium.launch({ executablePath: process.env.M3_CHROME_BIN || undefined })
  const results = []
  try {
    for (const script of selected) {
      const context = await browser.newContext({ baseURL })
      const page = await context.newPage()
      const errors = []
      page.on('pageerror', error => errors.push(error.message))
      try {
        await script.run({ page, context, student })
        assert.deepEqual(errors, [], 'browser runtime errors')
        results.push({ id: script.id, status: 'passed' })
        console.log(script.id + ' ' + script.title + ': passed')
      } catch (error) {
        results.push({ id: script.id, status: 'failed' })
        console.log(script.id + ' ' + script.title + ': FAILED')
        throw error
      } finally {
        await context.close()
      }
    }
  } finally {
    await browser.close()
  }
  console.log('auth end-to-end scripts: ' + results.length + ' passed (' + student.schoolNumber + ')')
}
