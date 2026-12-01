# M3 紧急复核与打包验收

2026-12-01。开发基线为 `codex/m3-review-fixes@d643960`。本次涉及 M3-01.1、M3-01.2、INT-02、INT-04 和 D-05.2。

## 紧急工单复核

报修人的原始 `severity` 始终保留。辖区调度员在详情页选择“确认为紧急”或“改判为一般”。服务端在初次派发紧急工单前检查复核结果。复核只更新业务版本、复核结果和时间线，沿用原阶段、期限、派单顺序和资源来源。旧的处理中紧急工单可补录复核，已结束的旧工单显示“上报紧急（未复核）”。

两个动作沿用 M3 v1 的动作接口、版本检查和幂等键，结果通过可选字段 `reviewedSeverity` 返回。快照、复核人、时间、审计和通知意图在同一事务提交。快照兼容历史 JSON，无需数据库迁移。接口字段见 [M3 OpenAPI](../../contracts/m3.openapi.json)。

## 复跑

准备 Go 1.27、Node、npm、Python 3 和 MySQL 8.4。建立以下六个专用测试库，以有迁移权限的测试账号配置 DSN。测试会使用虚构数据，业务测试会清理自己的隔离库。每套测试库同时供一个验收进程使用。

| 环境变量 | 数据库 |
| --- | --- |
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
