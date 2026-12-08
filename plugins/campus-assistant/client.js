// The account is bound by the local launcher. Tool arguments never select a host,
// provide credentials or carry confirmation IDs.
export function campusURL(value = 'http://127.0.0.1:8080') {
  if (!/^http:\/\/127\.0\.0\.1:[1-9]\d{0,4}$/.test(value) || Number(value.split(':')[2]) > 65535) {
    throw new Error('CAMPUS_URL 需为 http://127.0.0.1 加本地端口。')
  }
  return value
}

async function call(origin, path, { token, csrf, body, signal }) {
  const headers = { 'Content-Type': 'application/json' }
  if (token) headers.Cookie = 'campus_session=' + token
  if (csrf) headers['X-CSRF-Token'] = csrf
  const deadline = AbortSignal.timeout(30000)
  let response
  try {
    response = await fetch(origin + '/api/v1/' + path, {
      headers, method: body ? 'POST' : 'GET', redirect: 'error',
      body: body && JSON.stringify(body),
      signal: signal ? AbortSignal.any([signal, deadline]) : deadline,
    })
  } catch {
    throw new Error('未收到校园服务响应，请先核对办理结果。')
  }
  if (response.status === 401) throw new Error('校园账号未登录或会话已过期，请重新登录。')
  if (response.status === 403) throw new Error('当前账号无权办理该操作或登录信息已失效。')
  if (!response.ok) throw new Error('校园服务返回 HTTP ' + response.status + '，请在校园助手中核对当前状态。')
  return response
}

export async function login(origin, schoolNumber, password) {
  const response = await call(campusURL(origin), 'auth/login', { body: { schoolNumber, password } })
  const token = response.headers.get('set-cookie')?.match(/^campus_session=([a-f0-9]{64});/)?.[1]
  if (!token) throw new Error('未取得有效的校园登录会话。')
  return token
}

export function createClient(origin, token) {
  origin = campusURL(origin)
  if (!/^[a-f0-9]{64}$/.test(token)) throw new Error('请通过 dsh-campus.sh start 登录。')
  return async function run(message, ask, signal) {
    if (typeof message !== 'string' || !message.trim() || [...message].length > 1000) {
      throw new Error('请输入 1 至 1000 字的校园业务请求。')
    }
    const auth = await call(origin, 'auth/session', { token, signal })
    const csrf = (await auth.json()).data?.csrfToken
    if (!csrf) throw new Error('缺少校园会话验证信息，请重新登录。')
    async function turn(body) {
      const response = await call(origin, 'assistant/turn', { token, csrf, signal, body })
      const { data } = await response.json()
      if (!data || typeof data.message !== 'string') throw new Error('校园助手响应格式异常。')
      return data
    }

    let data = await turn({ message })
    if (data.confirmation) {
      const { summary, id } = data.confirmation
      if (!summary || !id) throw new Error('确认单不完整，未发起提交。')
      // Only the host's human-answer service can approve the exact proposal.
      const approve = data.pending ? '用原操作号重试' : '确认提交'
      const result = await ask({
        id: 'campus-confirm', header: '校园助手',
        question: (data.pending ? '上次结果尚不明确，是否重试同一笔操作？' : '是否提交以下操作？') + '\n' + summary,
        options: [{ label: '暂不提交' }, { label: approve }],
      })
      const answer = result?.answers?.[0]
      if (answer?.id !== 'campus-confirm' || answer.custom || answer.selected?.length !== 1 || answer.selected[0] !== approve) {
        if (data.pending) return '未重试。上次结果仍需核对，请查看校园助手。'
        if (answer?.selected?.[0] === '暂不提交') await turn({ reset: true })
        return '没有获得确认，本次未提交。'
      }
      data = await turn({ confirm: id })
    }

    const lines = [data.message]
    // Personal history includes finished records, so its row numbers can differ
    // from the subset that still allows cancellation. Ask for a fresh shortlist.
    const action = data.options?.[0]?.label.match(/^(取消预约|撤回申请|取消工单) /)?.[1]
    if (action && !data.message.includes('请选择要办理的记录')) {
      lines.push('如需办理，请先发送“' + action + '”，然后从可操作的记录中选择。')
    } else if (data.options?.length) {
      for (const [i, option] of data.options.entries()) lines.push((i + 1) + '. ' + option.label)
      lines.push('请让用户选择后再发送“第几个”。')
    }
    if (data.pending) lines.push('结果仍需核对，请勿重复发起。')
    return lines.join('\n')
  }
}
