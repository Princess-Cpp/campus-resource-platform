import assert from "node:assert/strict"
import test from "node:test"
import { canTerminateActivity } from "./activity.ts"
import type { Actor, Application } from "./api.ts"

const actor: Actor = { id: "venue", department: "CS", permissions: ["approval.final", "classroom.terminate"], areas: ["A"], contactRefs: [] }
const activity: Application = {
  id: "app", userId: "student", department: "CS", roomId: "r", roomName: "101", area: "A",
  startAt: "2030-01-11T09:00:00+08:00", endAt: "2030-01-11T11:00:00+08:00",
  createdAt: "2030-01-10T08:00:00+08:00", deadlineAt: "2030-01-11T08:00:00+08:00",
  status: "APPROVED", version: 4, syncStatus: "IDLE",
  details: { purpose: "课程小组讨论及汇报", attendees: 10, capacity: 30, departmentApprovers: ["dept"], finalApprovers: ["venue"], departmentActor: "dept" },
}
const start = Date.parse(activity.startAt), end = Date.parse(activity.endAt)

test("emergency termination is available only while a confirmed activity is running", () => {
  assert.equal(canTerminateActivity(activity, actor, start - 1), false)
  assert.equal(canTerminateActivity(activity, actor, start), true)
  assert.equal(canTerminateActivity(activity, actor, end - 1), true)
  assert.equal(canTerminateActivity(activity, actor, end), false)
  for (const syncStatus of ["PENDING", "UNKNOWN", "FAILED"]) {
    assert.equal(canTerminateActivity({ ...activity, syncStatus }, actor, start), false)
  }
  assert.equal(canTerminateActivity({ ...activity, status: "TERMINATED" }, actor, start), false)
})

test("termination requires current scope, frozen reviewer membership and a separate permission", () => {
  for (const rejected of [undefined, { ...actor, areas: ["B"] }, { ...actor, id: "new" },
    { ...actor, permissions: ["approval.final"] }, { ...actor, permissions: ["classroom.terminate"] }]) {
    assert.equal(canTerminateActivity(activity, rejected, start), false)
  }
  assert.equal(canTerminateActivity({ ...activity, userId: actor.id }, actor, start), false)
  assert.equal(canTerminateActivity(activity, { ...actor, areas: ["*"] }, start), true)
})
