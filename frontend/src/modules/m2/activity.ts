import type { Actor, Application } from "./api"

export function canTerminateActivity(b: Application, actor: Actor | undefined, now: number) {
  return !!actor && b.userId !== actor.id && b.status === "APPROVED" && b.syncStatus === "IDLE" &&
    actor.permissions.includes("approval.final") && actor.permissions.includes("classroom.terminate") &&
    actor.areas.some(area => area === "*" || area === b.area) && b.details.finalApprovers.includes(actor.id) &&
    now >= Date.parse(b.startAt) && now < Date.parse(b.endAt)
}
