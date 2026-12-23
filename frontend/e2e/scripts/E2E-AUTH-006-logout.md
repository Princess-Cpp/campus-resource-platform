# E2E-AUTH-006 退出登录后会话失效

| 项 | 内容 |
| --- | --- |
| 需求 | D-01.1 账户与登录：支持退出，过期或退出会话不能操作 |
| 自动化 | `auth-flows.mjs` 中的 `E2E-AUTH-006` |
| 依赖 | E2E-AUTH-001（账号已经注册成功） |
| 单独运行 | `node frontend/e2e/m3-runtime.mjs <campus-server> auth E2E-AUTH-006`（会先执行 001） |

## 前置条件

- E2E-AUTH-001 已执行。
- 浏览器没有本站会话。

## 操作步骤

1. 打开 `/login`，用该账号登录。
2. 点击侧边栏的账号名称，在菜单里点击「退出登录」。
3. 再次打开 `/m1/search`。

## 预期结果

1. 退出后浏览器被带到 `/login`。
2. `/api/v1/auth/session` 返回 401。
3. 再次打开 `/m1/search` 仍被带到 `/login`。
