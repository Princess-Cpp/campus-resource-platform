# 华为云码道上的完整检查

| 文件 | 作用 |
| --- | --- |
| `codearts-check.sh` | 码道「编译构建」步骤调用的入口：`bash scripts/ci/codearts-check.sh` |
| `mysql-user-space.sh` | 在构建机上以普通用户启动一次性 MySQL 8.0，不需要 root 和 Docker |

## 码道构建步骤怎么填

编译构建任务 `campus-full-test` 的「Go语言构建」步骤，命令框里是下面这段。
构建步骤开始时的工作目录不在仓库里，所以先进入检出的代码目录 `$WORKSPACE`：

```bash
set +e
set +x
cd "$WORKSPACE" || { echo "cd WORKSPACE failed"; exit 1; }
if [ -n "$BRANCH" ]; then
  echo "PR mode: fetching $BRANCH from GitHub"
  ok=0
  for i in 1 2 3; do
    if git fetch --depth=1 -- https://github.com/Princess-Cpp/campus-resource-platform.git "$BRANCH"; then ok=1; break; fi
    echo "git fetch attempt $i failed; retrying in 15s"
    sleep 15
  done
  if [ "$ok" != 1 ]; then echo "git fetch failed: GitHub is not reachable from this executor; run the task again later"; exit 1; fi
  git checkout --detach -f FETCH_HEAD || { echo "git checkout failed"; exit 1; }
fi
echo "tested commit: $(git rev-parse HEAD)"
bash scripts/ci/codearts-check.sh
```

`BRANCH` 是任务里的自定义参数（字符串，默认留空，运行时可改）：

| 参数值 | 检查哪份代码 | 用在什么时候 |
| --- | --- | --- |
| 留空 | 码道仓库当前检出的代码（流水线用这种） | 流水线第一阶段：检查的就是随后要构建、部署的那份代码 |
| GitHub 分支名、提交号或 `refs/pull/N/head` | 先从 GitHub 拉取这个版本，再检查 | PR 合并前：在码道上检查还没合并的分支，把构建记录写进 PR |

命令框里不要写单引号、反斜杠和 `${…}`：码道会把这段命令包进 Groovy，出现这些字符时构建在启动时就会失败。
最后一条命令是 `bash scripts/ci/codearts-check.sh`，它的退出码就是构建步骤的结果：检查失败时码道构建失败。

## 两种用法的差别

- `BRANCH` 留空不访问 GitHub，流水线用这一种。
- `BRANCH` 填 GitHub 引用时，构建机要能连上 GitHub。这条连接时通时不通（2026-12-11 凌晨四次里通三次，一次连接超时），所以命令里带了三次重试；仍然连不上时任务失败并在日志里写 `git fetch failed`，不会把没检查的代码记成通过，过一会儿再点一次“执行”即可。
- 两种用法都在日志里打印 `tested commit`，写进 PR 时以这一行为准。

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
