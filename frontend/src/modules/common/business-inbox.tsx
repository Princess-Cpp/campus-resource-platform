import { useEffect, useState } from "react"
import { Link } from "react-router"
import { RefreshCwIcon } from "lucide-react"
import { Badge } from "@/components/ui/badge"
import { Button } from "@/components/ui/button"
import { Card } from "@/components/ui/card"
import { Skeleton } from "@/components/ui/skeleton"
import { request, describeError } from "./api"
import { Page } from "./page"
import { formatDateTime } from "./time"
import { useRequest } from "./use-request"

type Notice = {
  eventId: string
  bookingId?: string
  applicationId?: string
  createdAt: string
  readAt: string | null
  kind: string
  status: string
  toStatus?: string
  roomName: string
  seatLabel?: string
  startAt: string
  inbox?: boolean
  reason?: string
}

const mail: Record<string, string> = {
  PENDING: "邮件待投递", SENDING: "邮件发送中", DELIVERED: "邮件已投递",
  SUPPRESSED: "邮件已停止发送", UNCONFIGURED: "仅站内通知", FAILED: "邮件投递失败",
}
const titles: Record<string, string> = {
  CREATED: "预约成功", CANCELLED: "预约已取消", PRE_REMINDER: "即将开始，请签到",
  LATE_REMINDER: "尚未签到，请尽快签到", SUBMIT: "申请已提交", REJECT: "申请已驳回",
  CANCEL: "已申请撤销", TERMINATE: "正在终止活动", RETRY: "正在重新核对场地",
  MAINTENANCE_CANCEL: "维修影响活动，正在取消", MAINTENANCE_TERMINATE: "维修影响活动，正在终止",
  ROOM_DISABLED: "教室已停用，正在处理活动", RESOURCE_FAILED: "场地同步失败，请查看申请", EXPIRE: "申请已过期",
}
const states: Record<string, string> = {
  APPROVED: "教室申请已批准", CANCELLED: "活动已取消", TERMINATED: "活动已终止", EXPIRED: "申请已过期",
}
const reasons: Record<string, string> = {
  USER_CANCELLED: "本人取消", MAINTENANCE: "维修下架", ROOM_DISABLED: "教室停用", NO_SHOW: "未签到自动取消",
}

function title(item: Notice) {
  if (item.inbox) return item.toStatus === "SUBMITTED" ? "待院系审批" : "待场地审批"
  if (item.kind === "CANCELLED") return reasons[item.reason ?? ""] ?? titles.CANCELLED
  if (item.kind === "APPROVE") return "审批进度更新，请查看申请"
  if (item.kind === "RESOURCE_CONFIRMED") return states[item.toStatus ?? ""] ?? "场地同步完成"
  return titles[item.kind] ?? "申请进度更新"
}

export function BusinessInbox({ module }: { module: "m1" | "m2" }) {
  const path = "/" + module + "/notifications"
  const { data, error, loading, reload } = useRequest(() => request<Notice[]>(path), [path])
  const [saving, setSaving] = useState("")
  const [failure, setFailure] = useState("")
  const notices = data ?? []
  const unread = notices.filter(item => !item.readAt).length
  useEffect(() => {
    const timer = setInterval(() => { if (!document.hidden) reload() }, 30000)
    return () => clearInterval(timer)
  }, [reload])
  async function markRead(event: string) {
    setSaving(event)
    setFailure("")
    try {
      await request(path + "/" + encodeURIComponent(event) + "/read", { method: "POST" })
      reload()
    } catch (e) {
      setFailure(describeError(e))
    } finally {
      setSaving("")
    }
  }
  return (
    <Page title={module === "m1" ? "通知记录" : "申请消息"} description={`最近 100 条站内通知，${unread} 条未读。邮件状态单独显示。`}
      actions={<Button variant="outline" size="sm" onClick={reload} disabled={loading}><RefreshCwIcon />刷新</Button>}>
      <div className="space-y-3 px-4 lg:px-6">
        {(error || failure) ? <p role="alert" className="text-destructive">{failure || describeError(error)}</p> : null}
        {loading && !data ? <Skeleton className="h-48" /> : !error && !notices.length ? <p className="text-muted-foreground">暂无通知</p> : null}
        {notices.map(item => (
          <Card key={item.eventId} className="flex flex-col gap-3 p-4 sm:flex-row sm:items-center sm:justify-between">
            <div className="space-y-1">
              <div className="flex flex-wrap items-center gap-2">
                {!item.readAt && <Badge>未读</Badge>}<strong>{title(item)}</strong>
              </div>
              <p className="text-sm">{item.roomName} {item.seatLabel} · {formatDateTime(item.startAt)} 开始</p>
              <p className="text-xs text-muted-foreground">{formatDateTime(item.createdAt)} 收到 · {mail[item.status] ?? "邮件状态待核对"}</p>
            </div>
            <div className="flex shrink-0 gap-2">
              {!item.readAt && <Button variant="outline" size="sm" disabled={!!saving} onClick={() => markRead(item.eventId)}>标为已读</Button>}
              <Button variant="secondary" size="sm" render={<Link to={item.applicationId
                ? (item.inbox ? "/m2/approvals" : "/m2/applications") + "?applicationId=" + encodeURIComponent(item.applicationId)
                : "/m1/bookings"} />}>{item.applicationId ? "查看申请" : "我的预约"}</Button>
            </div>
          </Card>
        ))}
      </div>
    </Page>
  )
}
