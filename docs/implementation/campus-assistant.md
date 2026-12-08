# 校园助手｜自然语言业务代理汇报稿

学生只要说出想办的事，校园助手就能帮他找座位、申请教室或报修。信息不够时，助手会继续问。学生确认后，系统用他的登录身份调用原有业务接口，返回真实编号。在原模块里也能查到同一笔记录。

## 现场演示，先讲教室申请

按 [README](../../README.md#本地运行三个模块) 启动项目，用学生账号登录，点击左侧 **校园助手**，或从工作台点 **打开校园助手**。默认演示教室是 A 楼自习室101。[首页截图](evidence/campus-assistant/welcome.png) · [追问与确认单截图](evidence/campus-assistant/confirmation.png)

1. 输入 **我要预约一间教室**。停一下，让大家看到助手追问日期、时间、区域、人数和用途。
2. 回复 **后天15点到17点，A楼，15人，用于软件工程课程小组讨论与答辩排练**。核对确认单上的教室、时间和人数。若有多间候选，先选一间。
3. 点击 **确认执行**。指出回执上的申请编号和「待院系审批」，再点 **查看申请详情**，让大家对照同一编号。这里提交的是申请，仍需原审批流程批准。
4. 回到助手，输入 **查询我的教室申请**，点击对应记录的 **撤回申请** 并确认。回执显示「已撤销」。

| 另外两组演示 | 可以直接输入 | 在哪里看结果 |
| --- | --- | --- |
| M1 座位 | 明天 14:00 到 16:00，A楼有哪些空座？ → 第一个 → 确认执行 → 查询我的预约 | 「我的预约」里对照座位和时段，再取消预约 |
| M3 报修 | A楼自习室101前排照明灯持续闪烁影响阅读，普通报修 → 确认执行 → 查询我的工单 | 「我的报修」里对照工单号和「待派单」，再取消工单 |

## 展示代码时打开哪里

以下路径从项目根目录 `campus-resource-platform/` 开始。时间有限时，打开前三行就能讲清一次真实调用。

| 展示内容 | 文件和定位 |
| --- | --- |
| 对话框、候选按钮、确认单 | [frontend/src/modules/assistant/page.tsx](../../frontend/src/modules/assistant/page.tsx) 的 `Answer` |
| 多轮追问与确认后提交 | [backend/internal/assistant/session.go](../../backend/internal/assistant/session.go) 的 `advance` 和 `confirm` |
| 如何调用原模块 | [backend/internal/assistant/tools.go](../../backend/internal/assistant/tools.go) 的 `applyRoom` 组织申请，[client.go](../../backend/internal/assistant/client.go) 的 `Call` 发 HTTP 请求，[tools_records.go](../../backend/internal/assistant/tools_records.go) 的 `receipt` 读取回执 |
| 模型如何理解中文 | [backend/internal/assistant/deepseek.go](../../backend/internal/assistant/deepseek.go) 的 `extract` 提取动作和参数。未配置密钥时，[language.go](../../backend/internal/assistant/language.go) 用本地规则处理示例 |
| 课程 DSH 插件 | [plugins/campus-assistant/index.js](../../plugins/campus-assistant/index.js) 注册 `campus_assistant`，由 DSH 弹出确认框。[安装和启动](../../plugins/campus-assistant/README.md) |
| 如何验证 | [frontend/e2e/assistant.mjs](../../frontend/e2e/assistant.mjs) 在助手里办理，再调三个模块的原接口核对结果 |

**老师如果问“怎么证明代理真的调用了系统？”** 可以现场打开「我的申请」对照编号。代码里，助手先通过 `GET /api/v1/m2/rooms` 查教室，确认后才向 `POST /api/v1/m2/applications` 提交。权限、冲突和审批仍由原模块判断。
