# 校园资源服务平台

软件过程管理与工程伦理课程实践项目。以自习座位预约为核心，提供整教室申请审批和物业报修服务，关注需求追踪、人机协作、跨模块集成和可验证的工程交付。

> 本集成分支支持在同一个 Go 服务中使用座位预约、教室审批和物业报修。三个模块通过同一个 SQL 空间目录识别教室与座位。

## 在线演示

课程演示环境：http://119.3.164.172:8080（校园助手：http://119.3.164.172:8080/assistant）

该环境使用独立的开发数据库、虚构账号和演示数据，仅用于课程演示，不等同于生产部署。演示账号密码由部署环境单独设置，不保存在仓库中。本地开发与测试仍按下文「本地运行三个模块」执行。

## 技术栈

| 层次 | 选择 |
| --- | --- |
| 前端 | React + Vite |
| 后端 | Go + Gin |
| 数据库 | MySQL |
| 组织与部署 | 同仓库、单应用部署；Go 后端提供前端构建产物，MySQL 独立运行 |

依赖版本已在 `go.mod`、`package.json` 和锁文件中固定。本地启动脚本为 `scripts/dev.sh`（M1）和 `scripts/dev-m2.sh`（M1+M2），构建脚本为 `scripts/build.sh`，MySQL 由 `docker-compose.yml` 启动。首次启动先复制 `.env.example` 为 `.env` 并设置数据库密码，再设置 `MYSQL_DSN`、`M1_CODE_SECRET`（M1）或 `M2_SERVICE_TOKEN`（M1+M2）；具体见 [身份实现记录](docs/implementation/identity-code.md) 和 [M2 代码说明](docs/implementation/m2-code.md)。详细设计见 [架构文档](docs/architecture/proposal.md)。

## 本地运行三个模块

准备 Go 1.27.4、Node 25.6.1、npm 和 MySQL 8.4。按上面的 Compose 说明准备独立开发库。将开发库连接串导出为 `MYSQL_DSN`，包含 `parseTime=true&multiStatements=true`。设置并保存至少 32 字节的 `M1_CODE_SECRET` 和 10–72 字节的 `AUTH_DEV_PASSWORD`。然后执行：

```sh
bash scripts/build.sh
bash scripts/dev-integrated.sh
```

本地启动后打开 http://127.0.0.1:8080 ，注册虚构学生账号即可查座位、申请教室和报修；线上演示地址为 http://119.3.164.172:8080（见[在线演示](#在线演示)）。默认演示空间是 A 楼的自习室101。演示账号使用首次初始化设置的 `AUTH_DEV_PASSWORD`。

| 登录号 | 教室业务角色 | A 楼维修角色 |
| --- | --- | --- |
| `DEV-ROOM-001` | A 楼教室签到屏、普通及紧急停用、重新启用 | 无 |
| `DEV-DEP-001` | 院系审批 | 接单、维修、完工 |
| `DEV-VENUE-001` | 场地终审、已批准活动查询与紧急终止 | 独立验收 |
| `DEV-OP-001` | 座位、活动统计 | 紧急复核、派单、维修统计和升级查看 |
| `DEV-REPAIR-002` | 无 | 第二名维修人员，可接收改派 |
| `DEV-SUP-001` | 无 | 物业主管，接收和查看超时升级 |

管理员在「座位预约 → 教室签到码」选择教室，学生在「我的预约」输入现场编码。场地审批员可从「已批准活动」重新进入进行中的活动。预约和申请的站内消息与邮件投递状态分开显示。开发邮件仅支持本地测试接收器，配置和回归方法见[核心流程验证记录](docs/implementation/core-workflows.md)。

入口仅监听回环地址，服务间凭证按进程生成，也可显式配置。演示账号与物业角色绑定用于本地开发。已有 SQL 目录可设置 `M2_CATALOG_DEV_SEED=false` 跳过示例空间。集成验证使用七个独立测试库，见[交付门禁](scripts/check-m3-delivery.py)和[CI 环境](.github/workflows/m3-delivery.yml)。

## 模块与责任

| 模块组 | 业务职责 | D 公共能力（建议分配） |
| --- | --- | --- |
| M1 组 | 搜索、座位预约、签到、提醒与违约、历史与统计 | 资源冲突仲裁、来源追溯、资源 HTTP 契约 |
| M2 组 | 整教室申请、多级审批、撤销与超时处理 | 身份/服务身份、角色权限、空间主数据、审计、前端外壳与最小任务基础 |
| M3 组 | 故障上报、派单、维修、超时升级、验收与评价 | 通知、站内消息、迁移与部署；指定发布协调人 |

D 不单设第四组，各公共子域指定负责组，其他组负责各自接入。每组维护自己的前后端、测试和数据库迁移。详见 [模块组分工与协作边界](docs/process/module-ownership.md)。

## 文档阅读路径

文档按“来源 → 需求 → 集成与设计 → 执行 → 验证”组织。第一次了解项目按下面顺序阅读；开发某个模块时先看对应需求，再查它的公共依赖和集成约束。

### 1. 课程要求：为什么做、必须交付什么

阅读 [原始任务书 PDF](docs/source/Pj-任务书.pdf)，确认考核与交付约束。[来源对应表](docs/source/README.md)说明课程章节落在哪份项目文档，区分课程原文和项目补充。

### 2. 需求基线：系统要做什么

从 [需求入口](docs/requirements/README.md)了解共用规则，结合 [基线与加固范围](docs/requirements/scope.md)确定首版交付，再按业务读：

| 业务需求 | 公共依赖与关系 |
| --- | --- |
| [M1 座位预约](docs/requirements/m1.md) | 从 PDF 附件 1 整理；依赖 D 身份、空间、资源仲裁与通知 |
| [M2 整室申请审批](docs/requirements/m2.md) | 依赖 D 权限；最终审批占用 M1 所在教室的座位 |
| [M3 物业报修](docs/requirements/m3.md) | 依赖 D 派单权限与通知；维修下架、验收恢复 M1 资源 |
| [D 公共能力](docs/requirements/d.md) | 三个业务模块共同使用，按子域分配维护责任 |

然后读 [跨模块集成与待定决策](docs/requirements/integration-and-decisions.md)，确认模块之间怎样互相影响。模块验收与集成验收都要满足，不能各组单独完成就视为整个系统完成。

### 3. 设计与分工：怎么做、谁负责

**三组和 AI 先共同读取 [模块设计与集成总约定](docs/architecture/module-design-and-integration.md)**，统一边界、字段、接口、失败处理和验收，再读各自模块需求。

[架构](docs/architecture/proposal.md)将需求落实到 React、Go/Gin、MySQL 和模块接口；[分工](docs/process/module-ownership.md)指定业务及 D 子域负责组、接入责任和联调方。技术已选，业务政策与 D 分工仍有待评审项。接着读 [模块协作与集成开发](docs/process/module-collaboration.md)，明确接口如何共同确认、两端如何分别实现、失败怎样恢复和联调如何验收。

### 4. 迭代与交付：先做什么、如何发布

[项目计划](docs/project-plan.md)按迭代列出三组并行交付和共同出口；[AI 协作规则](AGENTS.md)约束每项任务的实现和验证；[Review 与版本流程](docs/process/reviews-and-versioning.md)约束评审、提交、部署与回滚。

[第一次项目讨论](docs/process/first-discussion.md)把 3×45 分钟的讨论安排、代码走读、待决问题、风险登记和下一迭代任务放在一起；其中未决内容不会被当成已经批准的需求。

### 5. 追踪与验收：完成了什么、证据在哪

本轮在同一提交上复跑了座位预约、整室审批、维修下架和独立验收恢复。具体提交号、测试结果与尚待验证的场景见[三模块统一版本联调记录](docs/implementation/m1-m2-m3-integration.md)。各模块证据与课程需求的对应关系见[需求索引](docs/requirements/baseline.json)。

## 开发与验收原则

- 先明确方案、约束和验收，再实现可审查的迭代；未完成需求持续记录。
- M2/M3 通过公开 HTTP 资源接口写回，不直接改写 M1 资源数据；状态记录 M1/M2/M3 来源。
- SQL 结构使用版本化迁移，种子幂等；测试验证权限、并发、时间边界和重试恢复。
- AI 变更经人工验收后提交，公共层、跨模块与 schema 变更共同评审；代码冲突由人处理。
- 构建测试失败阻止后续部署；生产人工审批并保留可追溯版本与回滚方案。

组员可按上面的步骤启动同一候选版本，重点复核维修期间已有使用的处理和验收后的座位状态。

## 校园助手与 DeepSeek Harness 插件

按「本地运行三个模块」启动后，用学生账号打开 [校园助手](http://127.0.0.1:8080/assistant)。支持查空座、预约、查历史和取消预约，提交、查询和撤回教室申请，以及报修、查询和取消工单。参见[课堂演示与源码定位](docs/implementation/campus-assistant.md)。

默认使用本地中文规则。使用 DeepSeek 时，在构建完成后于本机 Bash 终端启动以下子进程。密钥仅供本次服务使用，退出后不保留在当前终端。模型默认使用 `deepseek-flash`，可用 `CAMPUS_DEEPSEEK_MODEL` 切换。当前消息和上轮动作名称交给模型提取字段，确认、查询和业务写入由本机服务完成。

```bash
(
  read -rs -p "DeepSeek API Key " CAMPUS_DEEPSEEK_API_KEY
  echo
  export CAMPUS_DEEPSEEK_API_KEY
  exec bash scripts/dev-integrated.sh
)
```

也可以把 Key 写进项目根目录的 `.env.deepseek`（已被 Git 忽略），再执行 `bash scripts/dev-deepseek.sh`；模板见 `.env.deepseek.example`。Key 只放在部署环境或本机该文件中，不要提交到仓库；其他人部署时各自配置自己的 Key。

[DSH 插件](plugins/campus-assistant/README.md)使用同一套[会话接口](contracts/assistant.openapi.json)。网页可独立运行。安装独立 DSH 插件还需 pnpm，团队本地验证使用 11.25.0。项目的[交付检查](scripts/check-m3-delivery.py)验证三模块回读、打包页面和插件边界。CI 另在临时配置中安装 DSH 并经工具注册表复查同一张工单，无需模型密钥。
