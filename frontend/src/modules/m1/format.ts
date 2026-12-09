import type { Booking } from "@/modules/m1/api"

type Tone = "default" | "secondary" | "outline" | "destructive"

const STATUS: Record<string, { label: string; tone: Tone }> = {
  RESERVED: { label: "待签到", tone: "default" },
  CHECKED_IN: { label: "使用中", tone: "secondary" },
  FINISHED: { label: "已完成", tone: "outline" },
  CANCELLED: { label: "已取消", tone: "outline" },
}

const REASONS: Record<string, string> = {
  USER_CANCELLED: "本人取消",
  NO_SHOW: "未签到自动取消",
  MAINTENANCE: "维修下架",
  ROOM_DISABLED: "管理员停用教室",
}

export function bookingStatus(booking: Booking) {
  const base = STATUS[booking.status] ?? { label: booking.status, tone: "outline" as Tone }
  if (booking.status === "CANCELLED" && booking.reason === "NO_SHOW") return { ...base, label: "违约", tone: "destructive" as Tone }
  return base
}

export function bookingReason(booking: Booking) {
  return booking.reason ? (REASONS[booking.reason] ?? booking.reason) : ""
}

export function isUsed(booking: Booking) {
  return booking.status === "CHECKED_IN" || booking.status === "FINISHED"
}

export function isNoShow(booking: Booking) {
  return booking.status === "CANCELLED" && booking.reason === "NO_SHOW"
}

// 违约记录需保留以便申诉，与服务端规则一致。
export function canDelete(booking: Booking) {
  return booking.status === "FINISHED" || (booking.status === "CANCELLED" && !isNoShow(booking))
}
