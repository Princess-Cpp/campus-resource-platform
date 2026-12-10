# 数据库迁移（Migration）流程

数据库迁移是“把数据库结构的变更写成仓库里有编号的脚本，按顺序执行，并在一张账本表里记录执行到了哪一步”。
组员新增表或字段时提交的是迁移文件，不是在某个数据库里手工执行 SQL，因此每个人的结构变更都能随代码一起评审、
一起测试、一起部署。

## 1. 迁移在代码里的位置

| 内容 | 位置 |
| --- | --- |
| 迁移脚本 | `backend/migrations/NNN_说明.sql`，编号从 001 连续递增 |
| 执行与账本 | `backend/migrations/migrate.go`：账本表 `m1_schema_migrations(version, checksum)` |
| 中断续跑 | `backend/migrations/resume.go`：`ADD COLUMN` / `ADD INDEX` 执行到一半断开后，核对结构再继续 |
| 迁移测试 | `backend/migrations/*_test.go` |
| 部署时执行 | `deploy/run-user.sh` 调用 `campus-server migrate` |

执行规则：

1. 每个文件按第一个下划线前的三位数作为版本号，按版本号顺序执行，一个文件执行完才在账本里记一行。
2. 账本里已有的版本不再执行；同一编号的文件内容变了（校验和不一致）会直接报错，防止旧库和新代码对不上。
3. 文件里的 SQL 用分号分隔语句，字符串和注释里不能出现分号。
4. 同一时间只允许一个迁移执行（`GET_LOCK`）。MySQL 的 DDL 不能回滚，所以迁移只前进；需要撤销时写一个新的迁移。

## 2. 新增字段或表的操作步骤

1. 拉取最新 `main`，看 `backend/migrations/` 里最大的编号。
2. 新建“最大编号加一”的文件，例如 `019_m3_repair_warranty.sql`，只写这次要加的结构。
3. 不修改已有迁移文件的内容，不手工在任何数据库里改结构。
4. 本地验证：

   ```bash
   cd backend
   go test ./migrations            # 空库执行全部迁移、已有数据升级、中断续跑
   go test ./...                   # 与迁移相关的业务测试
   ```

   需要设置 `MIGRATION_TEST_DSN`，指向一个专门用于测试的数据库（如 `campus_migration_check`）。
5. 在 PR 里写明“新增迁移 0XX：做了什么结构变更、影响哪些表”。表结构变更属于公共层变更，由相关模块组评审后合并。
6. 两人同时新增了同一个编号时，CI 的 `TestMigrationFilesAreNumberedOnce` 会让流水线失败；后合并的人改用下一个编号，重新验证后再合并。

## 3. CI 中的迁移检查

`python3 scripts/check-m3-delivery.py` 在一次性 MySQL 上执行全部后端测试，以下迁移测试必须实际执行并通过，缺少或跳过都算流水线失败：

| 测试 | 验证内容 |
| --- | --- |
| `TestMigrationFilesAreNumberedOnce` | 编号连续且唯一（不需要数据库） |
| `TestMigrationStatementsSplitCleanly` | 字符串和注释里没有会被误切分的分号 |
| `TestAppliedVersionsReportsTheLedger` | 账本报告与实际执行一致 |
| `TestResumedMigrationLeavesTheSameSchema` | DDL 执行中断开后续跑，结构与一次性执行相同 |
| `TestUpgradeKeepsExistingData` | 带着旧版本数据执行新迁移，原有行数不变 |
| `TestInterruptedMigrationResumesAndRejectsMismatch` | 续跑时结构不一致会被拒绝 |

流水线失败时不会进入部署阶段。

在华为云码道上，这一步由「编译构建」任务 `campus-full-test` 执行，构建命令只有一行：`bash scripts/ci/codearts-check.sh`（见 `scripts/ci/README.md`）。
截至 2026-12-11，码道流水线的第一阶段还没有调用这个任务，需要在流水线里加入这一步；
加入之前，测试环境部署时的迁移保护由第 4 节的部署脚本完成（测试机上的 `run-user.sh` 已是这一版）。

## 4. 部署时怎样执行迁移

`deploy/run-user.sh <发布包> [版本]` 的顺序：

1. 解包新版本。
2. 用 `mysqldump` 备份当前数据库到 `backups/`，保留最近 10 份；备份失败则中止，旧版本继续运行。
3. 旧进程仍在服务时，用新版本执行 `campus-server migrate`，输出 `schema before/after … N new`。
4. 迁移成功后停旧进程、启动新版本，检查 `/health/ready`。
5. 迁移失败：退出，旧版本继续运行，数据库没有被改动到一半的账本记录。
6. 新版本启动失败：把 `current` 软链切回上一版并重新启动。

回滚时应用回到上一版，数据库保留迁移后的结构；需要恢复数据时，用第 2 步的备份文件还原：

```bash
gunzip -c backups/campus-<时间>-before-<版本>.sql.gz | mysql <目标库>
```

## 5. 验证记录

- 2026-12-10：迁移测试在本机 MySQL 8.4 上通过；故意制造“编号重复”“注释含分号”“迁移违反已有数据”“迁移删除数据”四种错误实现时，对应测试均失败，恢复后通过。
- 2026-12-10：在测试服务器 `119.3.164.172` 的隔离目录和隔离数据库上演练 `deploy/run-user.sh`：带旧数据升级（18 → 19，行数不变）、迁移失败（旧版本继续服务）、新版本起不来（自动回到上一版）、备份文件可还原，四条路径结果均符合预期。8080 测试实例未受影响。
- 2026-12-11：`campus-full-test` 在华为云码道默认构建机上连续三次通过（`#20261210.11`、`#20261211.1`、`#20261211.2`）：构建机上以普通用户启动一次性 MySQL 8.0，后端阶段包含 7 个迁移测试，另有 `go vet`、打包、前端测试和插件检查；4 个浏览器阶段在该构建机上记为“未运行”（本机通过）。这三次运行用的是提交 `3b99ef1` 的文件。
