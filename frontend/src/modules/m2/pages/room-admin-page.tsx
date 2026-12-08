import { useState } from "react"
import { Button } from "@/components/ui/button"
import { ApiError, describeError, request } from "@/modules/common/api"
import { Page } from "@/modules/common/page"
import { useSession } from "@/modules/common/session"
import { useRequest } from "@/modules/common/use-request"

type Room = { id: string; name: string; area: string; status: string }
type Result = { bookings: number; activities: number; status: string }
type EnableResult = { status: string }

export function RoomAdminPage() {
  const rooms = useRequest(() => request<Room[]>("/admin/rooms"), [])
  const session = useSession()
  const [roomId, setRoomId] = useState("")
  const [reason, setReason] = useState("")
  const [busy, setBusy] = useState(false)
  const [inUse, setInUse] = useState(false)
  const [message, setMessage] = useState("")
  const room = rooms.data?.find(item => item.id === roomId)
  const canForce = session.data?.actor.permissions.includes("room.force_disable")
  const canEnable = session.data?.actor.permissions.includes("room.enable")
  const disabled = room?.status === "DISABLED"

  async function disable(force: boolean) {
    if (!room || busy) return
    setBusy(true)
    setInUse(false)
    try {
      const result = await request<Result>(`/admin/rooms/${encodeURIComponent(room.id)}/disable`, {
        method: "POST", body: JSON.stringify({ reason, force }),
      })
      setMessage(`${room.name}已停用。取消个人预约 ${result.bookings} 条，已安排处理教室活动 ${result.activities} 场。`)
      setRoomId("")
      setReason("")
      rooms.reload()
    } catch (error) {
      setMessage(describeError(error))
      setInUse(error instanceof ApiError && error.code === "ROOM_IN_USE")
    } finally {
      setBusy(false)
    }
  }

  async function enable() {
    if (!room || busy) return
    setBusy(true)
    try {
      await request<EnableResult>(`/admin/rooms/${encodeURIComponent(room.id)}/enable`, {
        method: "POST", body: JSON.stringify({ reason }),
      })
      setMessage(`${room.name}已重新启用，恢复接受座位预约和教室申请。`)
      setRoomId("")
      setReason("")
      rooms.reload()
    } catch (error) {
      setMessage(describeError(error))
    } finally {
      setBusy(false)
    }
  }

  return <Page title="教室停用与启用">
    <div className="mx-4 grid max-w-xl gap-4 rounded-lg border p-5 lg:mx-6">
      <label className="grid gap-1">辖区教室
        <select className="rounded-md border p-2" value={roomId} disabled={busy || rooms.loading}
          onChange={e => { setRoomId(e.target.value); setInUse(false); setMessage(""); setReason("") }}>
          <option value="">请选择教室</option>
          {rooms.data?.map(r => <option key={r.id} value={r.id} disabled={r.status === "RETIRED"}>
            {r.area} · {r.name}{r.status === "DISABLED" ? "（已停用）" : r.status === "RETIRED" ? "（已注销）" : ""}
          </option>)}
        </select>
      </label>
      <label className="grid gap-1">{disabled ? "启用原因" : "停用原因"}
        <textarea className="rounded-md border p-2" maxLength={500} value={reason} disabled={busy}
          onChange={e => { setReason(e.target.value); setInUse(false); setMessage("") }} />
      </label>
      {rooms.error ? <p role="alert">{describeError(rooms.error)}</p> : null}
      {message && <p role="status">{message}</p>}
      {disabled
        ? <Button disabled={!canEnable || !reason.trim() || busy} onClick={enable}>重新启用教室</Button>
        : inUse && canForce
          ? <Button variant="destructive" disabled={busy} onClick={() => disable(true)}>确认紧急停用并处理已有使用</Button>
          : <Button disabled={!room || !reason.trim() || busy} onClick={() => disable(false)}>停用教室</Button>}
    </div>
  </Page>
}
