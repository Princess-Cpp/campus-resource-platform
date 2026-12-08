import { useState } from "react"

import { Input } from "@/components/ui/input"
import { Card, CardContent } from "@/components/ui/card"
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from "@/components/ui/table"
import { describeError, request } from "@/modules/common/api"
import { Page } from "@/modules/common/page"
import { campusToday } from "@/modules/common/time"
import { useRequest } from "@/modules/common/use-request"

type SeatUsage = { id: string; name: string; area: string; bookedHours: number; checkedInHours: number; noShows: number }

export function SeatStatsPage() {
  const [date, setDate] = useState(campusToday())
  const { data, error, loading } = useRequest(
    () => date ? request<SeatUsage[]>(`/m1/stats?date=${encodeURIComponent(date)}`) : Promise.resolve([]), [date],
  )
  return (
    <Page title="座位使用统计" description="按北京时间统计辖区内各教室的个人预约。已取消预约不计入时长，未签到违约单独计数。">
      <div className="grid gap-4 px-4 lg:px-6">
        <div className="flex items-center gap-3">
          <label htmlFor="usage-date" className="text-sm font-medium">统计日期</label>
          <Input id="usage-date" type="date" className="w-auto" value={date} onChange={(e) => setDate(e.target.value)} />
        </div>
        {!date ? <p>请选择日期。</p> : loading ? <p>正在加载…</p> : error ? <p role="alert">{describeError(error)}</p> :
          !data?.length ? <p>辖区内暂无教室。</p> : (
            <Card>
              <CardContent>
                <Table>
                  <TableHeader>
                    <TableRow><TableHead>教室</TableHead><TableHead>有效预约（小时）</TableHead><TableHead>已签到预约（小时）</TableHead><TableHead>未签到违约（次）</TableHead></TableRow>
                  </TableHeader>
                  <TableBody>
                    {data.map((room) => (
                      <TableRow key={room.id}>
                        <TableCell>{room.area} · {room.name}</TableCell>
                        <TableCell>{room.bookedHours}</TableCell>
                        <TableCell>{room.checkedInHours}</TableCell>
                        <TableCell>{room.noShows}</TableCell>
                      </TableRow>
                    ))}
                  </TableBody>
                </Table>
                <p className="mt-4 text-sm text-muted-foreground">已签到时长按签到预约的计划时段计算，未采集实际离座时间。</p>
              </CardContent>
            </Card>
          )}
      </div>
    </Page>
  )
}
