// Loaded only by the isolated CI profile. Exercise the official DSH dispatcher
// without model credentials or a synthetic confirmation handler.
export const name = 'campus-ci-read'
export const inject = ['tools']
export function apply(ctx) {
  const timeout = setTimeout(() => process.exit(2), 30000)
  const poll = setInterval(async () => {
    if (!ctx.tools.get('campus_assistant')) return
    clearInterval(poll)
    const {results} = await ctx.tools.execute({
      calls: [{type:'tool-call', id:crypto.randomUUID(), name:'campus_assistant',
        arguments:JSON.stringify({message:'查询我的工单'})}],
      signal:AbortSignal.timeout(15000),
    })
    const reply = results[0]?.result
    const text = reply?.content?.[0]?.text ?? ''
    const ok = !reply?.isError && text.includes('已取消') && text.includes(process.env.CAMPUS_EXPECTED_ORDER)
    clearTimeout(timeout)
    process.exit(ok ? 0 : 3)
  },200)
}
