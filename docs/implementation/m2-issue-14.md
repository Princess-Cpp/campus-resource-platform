# M2 #14 空间目录与维修影响接收

- 范围：D-02.1、D-02.2 的目录读取与初次导入，M2-02.3/INT-04 的 M2 STARTED 接收和按来源释放。实施基线为 `feat/m2-login@ed8a525`，总约定 v0.2。对照 `origin/main@8f3fe32` 和 [PR #15 候选版本](https://github.com/Princess-Cpp/campus-resource-platform/pull/15) 的 `3fb93b7`。组内评审与人工验收待完成。
- 数据：迁移 012 增加 D-02 的教室和座位表，013 增加 M2 的事件收件箱。迁移 013 中 M2 表定义与候选 011 一致，候选已有该表时按 `CREATE TABLE IF NOT EXISTS` 跳过。已有申请、审批历史和资源表不迁移、不覆盖。

## 正式目录

同一 SQL 目录给 M2 申请和当前 M1 资源目录提供教室、容量、开放时段、院系、生命周期和座位。共享 Go 入口为 `catalog.Store.Rooms`。资源端可传入其现有事务；M3 授权适配器可调用 `ReportableRooms`，传入服务端认证得出的院系和管辖区域。报修目录包含可见的 ACTIVE/DISABLED 教室，排除 RETIRED，由调用方先检查报修动作权限，提交时重新核对目标。

SQL 只保存 `status`；M1/M2 的布尔字段由 `status == ACTIVE` 派生。M1 适配器同时传递显式 `Status`。按 #12 已合入主分支的规则，ACTIVE 可新增整室占用或维修阻塞，DISABLED 仅可新增维修阻塞，RETIRED 或矛盾状态拒绝两种操作。释放维修来源不改变目录状态。工作分支在旧 `internal/m1` 路径引入同一状态判定，以便独立验证评审修复。

带空库运行 `scripts/dev-m2.sh` 时默认种下虚构的 room-101，`M2_CATALOG_DEV_SEED=false` 关闭此行为。不通过迁移写入虚构空间。实际空间由有数据库迁移权限的环境维护者以私有 JSON 清单初始化。从 `backend` 执行 `go run ./cmd/catalog-provision /absolute/path/to/rooms.json`，连接通过私有 `MYSQL_DSN` 注入。示例为虚构清单：

```json
[
  {
    "id":"room-demo", "name":"演示教室", "area":"A楼", "department":"",
    "capacity":30, "status":"ACTIVE", "openHour":8, "closeHour":22,
    "seats":[{"id":"seat-demo-01","label":"A01","active":true,"outlet":true}]
  }
]
```

相同清单可以重放。已有 ID 对应的数据不一致、重复座位 ID/编号或非法输入会回滚整批。空间修改、停用、注销需要先接入统一资源锁与既有业务影响检查，暂不开放写入口。周/日期规则、正式参数管理以及新版 M3 报修适配尚未验收。当前审批政策仍来自开发配置。

## M2 维修事件接收

后端为 M2 配置独立的 `M1_IMPACT_SERVICE_TOKEN` 时开放 `POST /api/v1/internal/m2/maintenance-impacts`。经专用服务鉴权、校验并持久化事件后才返回 202。重放使用同一 eventId，同 ID 不同内容返回 409。接收端契约与 PR #15 的 v1 事件结构兼容，见 [M2 接收 OpenAPI](../../contracts/m2-maintenance-impacts.openapi.json)。

M2 后台从收件箱读取并锁定目标申请，校验教室、申请来源版本及生效时间。等待未知审批或释放结果核对；无法匹配的事件保存在收件箱中，状态为 REJECTED。业务、审计、通知意图和释放请求同事务保存。未来活动走 CANCELLED，正在进行的活动走 TERMINATED。既有资源客户端经 HTTP 处理本申请的 M2 来源，收到回执才更新业务终态。审计与通知意图写入本地 outbox。

本次实现 ROOM_MAINTENANCE_STARTED。ROOM_MAINTENANCE_ENDED、ROOM_DISABLED、M3 正式通知接入以及 PR #16 自动发送后的三模块验收继续跟踪。最终验收用统一候选提交和真实 HTTP/MySQL，记录自动投递、活动终态、M2 来源释放、M3 阻塞保持以及重复/迟到情况。

## 本地验证（2026-12-03）

- 基线 `ed8a525` 加本工作区改动。对本次一次性 MySQL 8.4 的三个隔离库注入 `M1_TEST_DSN`、`M2_TEST_DSN`、`IDENTITY_TEST_DSN`。运行 `go test -race -count=1 -v ./...`，21 项顶层测试通过，0 失败、0 跳过。
- `TestCatalogPersistsLifecycleAndScopesReporting` 覆盖导入重放、清单冲突的整批回滚、保留停用状态和报修范围。`TestM2MaintenanceImpactHTTPReleaseAndReplay` 用真实 HTTP 建立 M3 阻塞并显式投递，验证重试、接收后重建服务、取消/终止、M2 来源释放及 M3 阻塞保留。
- 通过临时 Go overlay 移除申请来源版本检查，`go test -overlay <临时文件> -count=1 -run TestM2MaintenanceImpactHTTPReleaseAndReplay -v ./internal/m2` 的两个子案例均按预期失败，陈旧事件把申请错误改成同步中。未使用 overlay 的全量回归随后通过。
- 在另一个空的隔离库实际运行目录导入命令和编译后的服务。关闭开发目录种子、注册虚构用户后，M2 查询仅返回清单中的开放教室及 SQL 容量，停用教室被过滤；事件端点返回 401 拒绝携带 Cookie 的请求。 `go vet ./...` 和 `git diff --check` 通过。
- 最终候选自动投递、人工界面和跨组三模块验收未运行。

## PR #17 M1 评审修复（2026-12-04）

- 基线为 `feat/m2-login@f13610f` 加工作区修复。按总约定 v0.2、D-02.1、D-04.2 和 INT-02 验证目录状态映射，规则对照主分支 `8f3fe32` 的 #12。HTTP v1 路径和数据库迁移版本未变。
- `TestSQLCatalogResourceOperations` 在独立 `campus_catalog_check` 里导入 SQL 房间，使用真实 M1 HTTP 检查 ACTIVE、DISABLED、RETIRED，以及 ACTIVE/false、DISABLED/true 两种矛盾组合。矛盾输入在目录提供方边界构造，因为 SQL 只存一个状态。测试覆盖整室占用、维修阻塞、释放后停用仍不能预约，以及资源操作不改写目录状态。
- 在临时副本移除 `Room.State()` 的一致性检查，两个矛盾用例都按预期失败，HTTP 把原应拒绝的操作错误确认。随后用原始文件执行 `go test -race -count=1 -v ./...`，四个隔离 MySQL 8.4 库上共 22 项顶层测试通过，0 失败、0 跳过。联调 #16 的自动投递与 M2 接收端仍待三组用统一候选版本执行。
- 增补释放前后的实际来源断言后，以 `go test -race -count=2 -run TestSQLCatalogResourceOperations -v ./cmd/server` 连跑两次，五种情况均通过。 `go vet ./...` 与 `git diff --check` 通过。

干跑合并 `origin/main@8f3fe32` 和 `f13610f` 已确认实际冲突，工作区未进入合并状态。人工处理时需要核对：

- `backend/cmd/server/identity_adapters.go`、`backend/cmd/server/main.go`。以新版 `booking/classroom/identity` 装配为基线，保留 SQL 目录、M2 接收端，并核对主分支服务凭证配置。
- `backend/internal/m2/` 下的 `catalog_integration_test.go`、`maintenance_impacts.go`、`maintenance_impacts_test.go`。迁至 `backend/internal/classroom/` 后同步包名、引用与测试。资源测试也要改用 `booking`。
- `docs/requirements/baseline.json`。合并各自的证据和更新后的路径，保留待验收状态。

## 合并工作区回归

合并结果以 `d96e103` 和 `8f3fe32` 为父版本。M1 使用 `booking`，M2 使用 `classroom`，身份使用 `identity`。保留主分支的服务身份配置和 M2 的 SQL 目录、状态映射、维修接收端。HTTP 路径和数据库迁移没有新增变更。

已在四个隔离 MySQL 8.4 库配置真实连接并运行 `go test -race -count=1 -v ./...`。SQL 状态、停用阻塞和来源隔离、M2 接收、审批和身份回归通过。前端五项测试、构建和 `go vet ./...` 通过。#16 自动发送与三模块全链路验收仍待联合候选验证。
