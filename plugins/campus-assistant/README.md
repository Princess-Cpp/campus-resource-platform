# Campus Assistant · DeepSeek Harness

在独立的 DSH Web 窗口里使用 `campus_assistant`，将用户原话转给本机校园助手。学生可以查座位、预约、申请教室、报修和管理本人记录。需要写入时，DSH 会弹出带业务摘要的选择框，只有本人点选提交才会送出确认单。

先启动校园平台，准备一个能登录的学生演示账号。以下命令在项目根目录执行，使用项目的 Node.js 25.6.1 和 npm。DSH 安装插件时还会调用 pnpm。

```sh
bash scripts/dsh-campus.sh check
npm install -g @deepseek-ai/dsh@0.2.2-rc.5 pnpm@11.25.0
bash scripts/dsh-campus.sh install
bash scripts/dsh-campus.sh start
```

启动时在终端输入校园学工号和密码，打开终端显示的 DSH 本地地址。DSH 的对话模型在其设置中单独配置。输入“请用 campus_assistant 帮我查明天上午 9 点到 11 点的空座”，选座后核对确认框，回到校园平台的「我的预约」检查结果。

- 本机平台默认使用 `http://127.0.0.1:8080`，端口变化时在启动前设置 `CAMPUS_URL`。每次启动绑定一个校园账号，请勿将窗口共享给其他用户。
- 默认使用独立目录 `~/.dsh-campus` 下的 `campus` 配置。安装脚本通过 DSH 官方 bundle 机制加载本地目录，并核对合成配置。
- `cordis.patch.yml` 声明插件，`index.js` 注册工具和人工确认，`client.js` 通过登录会话调用校园 HTTP 接口。对话模型只接收业务文字，登录凭证不进入工具参数及返回值。
