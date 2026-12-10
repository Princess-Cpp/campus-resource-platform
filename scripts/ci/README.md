# 华为云码道上的完整检查

| 文件 | 作用 |
| --- | --- |
| `codearts-check.sh` | 码道「编译构建」步骤里唯一需要填的命令：`bash scripts/ci/codearts-check.sh` |
| `mysql-user-space.sh` | 在构建机上以普通用户启动一次性 MySQL 8.0，不需要 root 和 Docker |

## 执行顺序

1. 准备 Go 和 Node.js（构建机没有时，从华为云镜像站装到用户目录）。
2. 启动一次性 MySQL，建立 7 个互相隔离的检查库。
3. 调用与开发机相同的入口 `python3 scripts/check-m3-delivery.py`：
   后端测试（含数据库迁移测试）、`go vet`、打包、前端单元测试、插件检查；
   浏览器端到端阶段在有 Chromium 的执行机上运行，没有时明确记为“未运行”。
4. 任一已执行阶段失败 → 脚本以非零退出，码道构建失败，流水线不会进入部署。

## 看结果

构建日志末尾有一行 `summary: {...}`：

```json
{"status": "passed_with_not_run_stages",
 "stages": {"backend": "passed", "vet": "passed", "package": "passed", "frontend": "passed",
            "packaged-pages": "not_run", "auth-flows": "not_run", "three-module-http": "not_run",
            "assistant-http": "not_run", "dsh-plugin": "passed"},
 "notRun": ["packaged-pages", "auth-flows", "three-module-http", "assistant-http"]}
```

- `passed`：该阶段实际执行并通过。
- `not_run`：该执行机没有浏览器，阶段没有执行，不计为通过。
- `failed`：阶段执行失败。

迁移相关的测试（`backend/migrations` 包）属于必须执行的测试，缺少或跳过都会让后端阶段失败，
详见 [数据库迁移流程](../../docs/process/database-migrations.md)。

## 本地运行

```bash
bash scripts/ci/codearts-check.sh          # 与码道相同的入口（macOS 构建机不支持该用户态 MySQL 脚本时，直接用下面的命令）
python3 scripts/check-m3-delivery.py       # 开发机：自行准备 7 个检查库的 DSN 和 M3_E2E_SEED_PASSWORD
```

CI 使用的 MySQL 是华为云镜像站上的 8.0.29（几秒下载完，不需要 root）；测试机运行的是 8.0.46。
设置 `CAMPUS_CI_MYSQL_VERSION=8.0.46` 可改为从 MySQL 官网下载同版本（较慢）。

环境变量：`CAMPUS_CI_MYSQL_PORT`（默认 13306）、`CAMPUS_E2E_NO_BROWSER`（码道默认 1；执行机有 Chromium 时设为 0）、
`M3_CHROME_BIN`（浏览器可执行文件）。
