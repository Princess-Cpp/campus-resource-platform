import { readFileSync, closeSync } from 'node:fs'
import { defineTool } from '@deepseek-ai/dsh-tools'
import { createClient } from './client.js'

export const name = 'campus-assistant'
export const inject = ['tools', 'userQuestions']

export function apply(ctx) {
  // The launcher passes a single ephemeral cookie through a private pipe.
  // It never appears in DSH launch settings or the model's shell environment.
  if (process.env.CAMPUS_AUTH_PIPE !== '9') throw new Error('请通过 dsh-campus.sh start 登录。')
  const token = readFileSync(9, 'utf8')
  closeSync(9)
  delete process.env.CAMPUS_AUTH_PIPE
  const run = createClient(process.env.CAMPUS_URL, token)
  ctx.tools.register(defineTool({
    name: 'campus_assistant',
    description: '查询和预约自习座位、申请或撤销教室、报修或取消工单。转交用户原话，缺信息时向用户追问。写操作由工具单独请求用户确认。仅按实际返回结果答复。',
    parameters: {
      message: { type: 'string', required: true, description: '用户本轮校园业务需求或对追问的补充，不含密码与登录信息。' },
    },
    output: {
      schema: { type: 'string' },
      render: (_args, value) => [{ type: 'text', text: value }],
    },
    async execute({ message }, exec) {
      return run(message, question => ctx.userQuestions.ask({
        questions: [question], agent: exec.agent, signal: exec.signal,
      }), exec.signal)
    },
  }))
}
