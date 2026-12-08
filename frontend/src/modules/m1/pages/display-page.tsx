import { useEffect, useState } from "react"
import { RefreshCwIcon } from "lucide-react"

import { Button } from "@/components/ui/button"
import { Card, CardContent } from "@/components/ui/card"
import { describeError, request } from "@/modules/common/api"
import { Page } from "@/modules/common/page"
import { useRequest } from "@/modules/common/use-request"

type DisplayRoom = { id: string; name: string; area: string }
type DailyCode = { roomId: string; code: string; date: string; expiresAt: string; serverTime: string }

function RoomCode({ room }: { room: DisplayRoom }) {
  const [current, setCurrent] = useState<DailyCode>()
  const [error, setError] = useState("")

  useEffect(() => {
    let active = true
    let timer: number
    let sequence = 0
    const refresh = async () => {
      const id = ++sequence
      window.clearTimeout(timer)
      try {
        const data = await request<DailyCode>(`/m1/display/rooms/${encodeURIComponent(room.id)}/code`, {
          cache: "no-store", signal: AbortSignal.timeout(10000),
        })
        if (!active || id !== sequence) return
        setCurrent(data)
        setError("")
        // Follow campus time even when the browser's time zone is different.
        const remaining = Date.parse(data.expiresAt) - Date.parse(data.serverTime)
        timer = window.setTimeout(() => {
          if (remaining <= 60000) setCurrent(undefined)
          void refresh()
        }, Math.min(60000, remaining + 50))
      } catch (reason) {
        if (!active || id !== sequence) return
        setCurrent(undefined)
        setError(describeError(reason))
        timer = window.setTimeout(refresh, 30000)
      }
    }
    const onVisibility = () => {
      if (!document.hidden) {
        setCurrent(undefined)
        void refresh()
      }
    }
    void refresh()
    document.addEventListener("visibilitychange", onVisibility)
    return () => {
      active = false
      window.clearTimeout(timer)
      document.removeEventListener("visibilitychange", onVisibility)
    }
  }, [room.id])

  return (
    <Card>
      <CardContent className="flex flex-col items-center gap-4 py-10 text-center">
        <h2 className="text-2xl font-semibold">{room.area} · {room.name}</h2>
        {error ? <p role="alert">{error}</p> : current ? (
          <>
            <p className="text-muted-foreground">{current.date} · 今日签到码</p>
            <output id="daily-code" className="font-mono text-[clamp(2rem,8vw,7rem)] leading-tight font-bold tracking-widest">{current.code}</output>
            <p>打开「我的预约」，选择本教室的预约并输入上方签到码。</p>
            <p className="text-sm text-muted-foreground">从预约开始前 15 分钟起可签到，开始后满 15 分钟截止。</p>
          </>
        ) : <p>正在读取当日签到码…</p>}
      </CardContent>
    </Card>
  )
}

export function DisplayPage() {
  const [id, setId] = useState("")
  const { data, error, loading, reload } = useRequest(() => request<DisplayRoom[]>("/m1/display/rooms"), [])
  const room = data?.find((r) => r.id === id)

  return (
    <Page title="教室签到码" description="仅展示所选教室的当日编码，按北京时间每日零点自动更新。">
      <div className="grid gap-4 px-4 lg:px-6">
        <div className="flex flex-wrap items-center gap-3">
          <label htmlFor="display-room" className="text-sm font-medium">展示教室</label>
          <select id="display-room" className="h-9 rounded-md border bg-background px-3 text-sm" value={id} disabled={loading || !!error} onChange={(e) => setId(e.target.value)}>
            <option value="">请选择教室</option>
            {data?.map((r) => <option key={r.id} value={r.id}>{r.area} · {r.name}</option>)}
          </select>
          <Button size="sm" variant="outline" disabled={loading} onClick={reload}><RefreshCwIcon />刷新</Button>
        </div>
        {error ? <p role="alert">{describeError(error)}</p> : loading ? <p>正在加载教室…</p> :
          room ? <RoomCode key={room.id} room={room} /> : !data?.length && <p>辖区内暂无启用的教室。</p>}
      </div>
    </Page>
  )
}
