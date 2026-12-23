# 端到端测试脚本

这里的每个 `.md` 是一份**自然语言测试脚本**：写清楚前置条件、操作步骤和预期结果，
不写代码。同编号的自动化写在 `auth-flows.mjs`（登录、注册这一组）里，由 AI 根据脚本生成，
人负责评审脚本和运行结果。

## 脚本流程

1. **写脚本**：按业务需求写 `.md`，编号规则 `E2E-<模块>-<序号>`，预期结果必须能直接判断真假。
2. **生成自动化**：把脚本交给 AI，让它在本目录的同名条目里实现；只允许操作公开页面和 HTTP 接口。
3. **本地运行**：`node frontend/e2e/m3-runtime.mjs <campus-server> auth [脚本编号]`，
   不带编号时运行整组。运行时会启动打包后的应用和一个一次性数据库。
4. **评审**：脚本和自动化在同一个 PR 里提交。
5. **CI 反复执行**：`python3 scripts/check-m3-delivery.py` 的 `auth-flows` 阶段每次构建都会跑一遍。

## 当前脚本

| 编号 | 名称 | 依赖 |
| --- | --- | --- |
| [E2E-AUTH-001](E2E-AUTH-001-register.md) | 注册学生账号并自动登录 | 无 |
| [E2E-AUTH-002](E2E-AUTH-002-register-validation.md) | 注册输入校验 | 001 |
| [E2E-AUTH-003](E2E-AUTH-003-login.md) | 已注册账号登录 | 001 |
| [E2E-AUTH-004](E2E-AUTH-004-login-wrong-password.md) | 密码错误时登录失败 | 001 |
| [E2E-AUTH-005](E2E-AUTH-005-protected-redirect.md) | 未登录访问受保护页面 | 无 |
| [E2E-AUTH-006](E2E-AUTH-006-logout.md) | 退出登录后会话失效 | 001 |

对应需求：[D-01.1 账户与登录](../../../../docs/requirements/d.md)。新增脚本时同步更新本表和
`auth-flows.mjs`。座位预约、教室申请、报修的浏览器流程见上级目录的 `m3-runtime.mjs`
（`pages` 与 `integration` 两种模式）。
