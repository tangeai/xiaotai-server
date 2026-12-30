# 账号与鉴权

[断言及覆盖状态](../req-coverage.md) · [执行环境](../README.md)

| 用例 | 需求 | 层级 | 前置 | 步骤 | 预期 | 脚本 |
|---|---|---|---|---|---|---|
| <a id="tc-srv-auth-001"></a>TC-SRV-AUTH-001 | REQ-AUTH-01 | L0 | 中英文登录页和模拟验证码 | 按邮箱、手机登录，重置后用新旧密码重试 | 英文只显示邮箱，手机号带人机凭证，旧密码被拒，新密码进入设备页 | [`taro-console.browser.cjs`](../../../thing-connect-client/tests/taro-console.browser.cjs)<br>[`phone-auth.weapp.test.ts`](../../../thing-connect-client/tests/phone-auth.weapp.test.ts) |
| <a id="tc-srv-auth-002"></a>TC-SRV-AUTH-002 | REQ-AUTH-01 | L1 | 隔离库已注册邮箱 | 用正确和错误密码请求登录 | 成功返回会话，错密拒绝 | [`integration_test.go`](../../../thing-connect/tests/integration_test.go) |
| <a id="tc-srv-auth-003"></a>TC-SRV-AUTH-003 | REQ-AUTH-01、REQ-AUTH-02 | L1 | 手机号注册与登录页 | 分别不勾选协议提交，再勾选提交 | 未同意时提示阅读协议，注册无手机号接口请求，登录无登录请求，勾选后才提交 | [`taro-console.browser.cjs`](../../../thing-connect-client/tests/taro-console.browser.cjs) |
| <a id="tc-srv-auth-004"></a>TC-SRV-AUTH-004 | REQ-AUTH-01 | L2 | 测试微信和浏览器，已登录 | 彻底结束进程，重开再访问设备页 | 有效会话保持，过期会话回登录 | 无，仅 L2 手工 |
| <a id="tc-srv-auth-005"></a>TC-SRV-AUTH-005 | REQ-AUTH-02 | L1 | 模拟易盾与验证码 | 英文注册并切回中文，提交错误码再使用正确码，找回密码 | 依次填账号、验证码、密码，错误码不进入设密，重置后可登录 | [`taro-console.browser.cjs`](../../../thing-connect-client/tests/taro-console.browser.cjs)<br>[`phone_language_test.go`](../../../thing-connect/user-server/handler/phone_language_test.go)<br>[`integration_test.go`](../../../thing-connect/tests/integration_test.go) |
| <a id="tc-srv-auth-006"></a>TC-SRV-AUTH-006 | REQ-AUTH-02 | L1 | 可控时钟与发码计数器 | 发码后在第59秒和60秒尝试重发 | 前者禁用，后者仅发送一次 | 无，待补齐 |
| <a id="tc-srv-auth-007"></a>TC-SRV-AUTH-007 | REQ-AUTH-02 | L2 | 隔离短信邮箱与验证沙箱 | 真机取消人机验证后重试注册和找回 | 取消不发码，验证后收码并完成重置 | 无，仅 L2 手工 |
| <a id="tc-srv-auth-008"></a>TC-SRV-AUTH-008 | REQ-AUTH-03、REQ-ME-01 | L0 | 已登录并打开我的 | 核对我的账号并进入全部识别记录，返回后取消退出再确认退出，模拟并发过期 | 取消保留会话，确认清会话并回登录，同时过期只跳转一次 | [`taro-console.browser.cjs`](../../../thing-connect-client/tests/taro-console.browser.cjs)<br>[`api-lifecycle.test.ts`](../../../thing-connect-client/tests/api-lifecycle.test.ts) |
| <a id="tc-srv-auth-009"></a>TC-SRV-AUTH-009 | REQ-AUTH-03 | L1 | H5 退出确认可见 | 检查确认色与初始焦点，按 Tab、Escape | 确认使用探鸽绿 #07C160，标题初始聚焦无蓝框，取消后焦点归还且仍登录 | [`taro-console.browser.cjs`](../../../thing-connect-client/tests/taro-console.browser.cjs) |
| <a id="tc-srv-auth-010"></a>TC-SRV-AUTH-010 | REQ-AUTH-04 | L1 | 中英文词典、协议资源 | 扫描词条与两份协议并切换登录页语言 | 界面词条有英译，两份协议具备语言脚本及支持地址 | [`browser-i18n.test.mjs`](../../../thing-connect-client/tests/browser-i18n.test.mjs)<br>[`legal-documents.test.mjs`](../../../thing-connect-client/tests/legal-documents.test.mjs)<br>[`taro-console.browser.cjs`](../../../thing-connect-client/tests/taro-console.browser.cjs) |
| <a id="tc-srv-auth-011"></a>TC-SRV-AUTH-011 | REQ-AUTH-04 | L1 | 我的中英文页面 | 逐个打开用户协议和隐私政策，返回 | 正确语言正文可见，返回原页面无白屏 | 无，待补齐 |
