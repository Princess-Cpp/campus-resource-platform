# M3 紧急复核与打包验收

2026-12-01。开发基线为 `codex/m3-review-fixes@d643960`。本次涉及 M3-01.1、M3-01.2、INT-02、INT-04 和 D-05.2。

## 紧急工单复核

报修人的原始 `severity` 始终保留。辖区调度员在详情页选择“确认为紧急”或“改判为一般”。服务端在初次派发紧急工单前检查复核结果。复核只更新业务版本、复核结果和时间线，沿用原阶段、期限、派单顺序和资源来源。旧的处理中紧急工单可补录复核，已结束的旧工单显示“上报紧急（未复核）”。

两个动作沿用 M3 v1 的动作接口、版本检查和幂等键，结果通过可选字段 `reviewedSeverity` 返回。快照、复核人、时间、审计和通知意图在同一事务提交。快照兼容历史 JSON，无需数据库迁移。接口字段见 [M3 OpenAPI](../../contracts/m3.openapi.json)。

## 复跑

准备 Go 1.27、Node、npm、Python 3 和 MySQL 8.4。建立以下七个专用测试库，以有迁移权限的测试账号配置 DSN。测试会使用虚构数据，业务测试会清理自己的隔离库。每套测试库同时供一个验收进程使用。

| 环境变量 | 数据库 |
| --- | --- |
| CATALOG_TEST_DSN | campus_catalog_check |
| M1_TEST_DSN | campus_m1_check |
| M2_TEST_DSN | campus_m2_check |
| IDENTITY_TEST_DSN | campus_identity_check |
| M3_TEST_DSN | campus_m3_check |
| MIGRATION_TEST_DSN | campus_migration_check |
| M3_E2E_TEST_DSN | campus_m3_e2e_check |

DSN 需要 `parseTime=true&multiStatements=true`。设置 `M3_E2E_SEED_PASSWORD` 作为隔离库审批演示账号的口令，长度为 10–72 字节。复用同一个端到端库时保持该值一致，种子不会覆盖已有账号的密码。浏览器可通过 `M3_CHROME_BIN` 指向本机 Chrome/Chromium，或在 frontend 目录运行 `npm ci`、`npx --no-install playwright-core install chromium`。Linux 新 runner 可使用 `install --with-deps chromium`。

从仓库根目录执行：

```sh
python3 -m unittest discover -s scripts/tests -v
python3 scripts/check-m3-delivery.py
```

验收入口运行后端竞态测试、vet、正式打包、前端测试、打包页面与三模块网络测试。原始日志和 summary.json 位于 `.git/m3-checks/<运行标识>/`。GitHub Actions 的 M3 delivery 使用独立 MySQL 和 Chromium 运行同一入口。

仅复现某项时，沿用上述环境执行：

```sh
bash scripts/build.sh
node frontend/e2e/m3-runtime.mjs backend/server pages
node frontend/e2e/m3-runtime.mjs backend/server integration
```

打包脚本按锁文件安装依赖，在临时目录嵌入本次 Vite 产物后编译 Go，默认输出 backend/server。页面检查从最终二进制请求报修页，核对 HTML、JS、CSS 的响应与构建内容，再用真实浏览器分角色复核一张紧急工单，并刷新核对时间线。

## 联调验收出口

用正常 HTTP 创建同室不同时段的个人预约与已批准整室活动，再上报、复核、派单、接单和开始维修。检查 M1 的维修取消原因、M2 的最终取消与来源释放、M3 验收前的持续阻塞，以及独立验收后的座位可约性。测试只观察自动投递，超时输出关联工单的事件状态和尝试次数，并令交付门禁失败。

M1 投递接线由 [Issue #13](https://github.com/Princess-Cpp/campus-resource-platform/issues/13) 跟踪。M2 正式目录与维修事件接收契约由 [Issue #14](https://github.com/Princess-Cpp/campus-resource-platform/issues/14) 跟踪。[PR #12 的 M3 技术评审](https://github.com/Princess-Cpp/campus-resource-platform/pull/12#pullrequestreview-6124135221) 记录了正常和停用空间的真实资源调用结果。

## 2026-12-01 本地验证

- MySQL 8.4、Go 1.27.4 的全后端竞态回归通过 104 个顶层测试、36 个子测试，失败和跳过均为 0。前端 37 项、交付检查器 6 项、Go vet 和最终打包通过。
- 已打包的 Go 进程通过浏览器验收。报修人能看到待复核且无法操作，辖区调度员改判为一般，报修人刷新后看到复核结论和时间线。构建产物中的 JS 和 CSS 内容与 HTTP 响应一致。
- 将旧的内嵌页面交给同一页面检查，因 HTML 与当前构建不一致而被拒绝。临时 Go overlay 把“改判一般”错误地保存为紧急，旧工单行为测试按预期失败。
- 正常三模块测试失败在 INT-04。M3 已建立阻塞，M1 个人预约以 MAINTENANCE 原因取消，M2 活动在 45 秒后仍为 APPROVED。M1 公开诊断接口返回 PENDING，尝试次数为 0。失败返回非零并阻止交付。
- 单独验证接收端时，测试驱动显式把已持久化的事件送给 M2。随后实际观察到 M2 取消活动、释放自身来源、M3 保持阻塞，独立验收后座位恢复可约。这一步只验证接收及后续链路，正式验收入口仍要求后台自动投递。

## 2026-12-05 INT-04 自动投递复测

按[共同设计 0.2](../architecture/module-design-and-integration.md)和上方复跑步骤，在本机隔离库验证了两个候选版本。**[PR #16](https://github.com/Princess-Cpp/campus-resource-platform/pull/16) 的维修自动投递通过。** 它基于 [PR #15](https://github.com/Princess-Cpp/campus-resource-platform/pull/15) 的 `3fb93b7`，额外包含 M1 的后台投递修复。#15 原版本的失败记录仍然有效。

### #16 · `04a2382` · 六库与打包制品

- Go 1.27.4、Node 25.6.1、MySQL 8.4.13。检查器 6 项、后端竞态回归 104 个顶层测试和 36 个子测试、前端 37 项全部通过，无失败或跳过。Go vet 和打包通过。
- Chrome 从打包的 Go 服务加载报修页和工单详情，HTML、JS、CSS 与本次构建一致。报修人没有改判按钮，调度员将紧急改为一般，报修人刷新后能看到结论和时间线。
- 正常进程通过 HTTP 完成维修联调，全程未手动投递或重试。M1 以 `MAINTENANCE` 取消个人预约，M2 取消未来活动并只释放自己的来源。按同一事件 ID 回查，M1 为 `DELIVERED`，尝试 1 次，M2 仅有 1 条接收记录且为 `DONE`。完工待验收时 M3 仍阻塞，独立验收通过后原座位恢复可约。

### #17 · `d03e89f` · 独立验证和待办

[PR #17](https://github.com/Princess-Cpp/campus-resource-platform/pull/17) 在另一个 MySQL 容器使用 `campus_catalog_check` 和 `campus_m2_check`。设置 `CATALOG_TEST_DSN`、`M2_TEST_DSN` 后，在该版本的 `backend` 目录复跑：

```sh
go test -race -mod=readonly -count=1 -run '^(TestSQLCatalogResourceOperations|TestCatalogPersistsLifecycleAndScopesReporting|TestM2MaintenanceImpactHTTPReleaseAndReplay)$' ./cmd/server ./internal/classroom
```

3 个顶层测试和 7 个子测试全部通过，覆盖 SQL 目录状态映射、未来活动取消、进行中活动终止和事件重放。两个版本的 `MaintenanceImpact` 请求结构、接口路径、鉴权方式及响应码一致。

#16 使用开发目录。与 #17 的只读合并检查发现 12 个冲突文件，涉及服务入口、资源仲裁、事件接收和前端等。请 M1（[#13](https://github.com/Princess-Cpp/campus-resource-platform/issues/13)）和 M2（[#14](https://github.com/Princess-Cpp/campus-resource-platform/issues/14)）协调保留后台投递、SQL 目录和接收端，合并冲突由组员处理。M3 待统一版本就绪后再跑同一门禁。本轮未验证合并版本、全部停用场景、远端 CI 或生产部署。
