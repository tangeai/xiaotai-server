# 个人中心

[断言及覆盖状态](../req-coverage.md) · [执行环境](../README.md)

| 用例 | 需求 | 层级 | 前置 | 步骤 | 预期 | 脚本 |
|---|---|---|---|---|---|---|
| <a id="tc-srv-me-001"></a>TC-SRV-ME-001 | REQ-ME-01 | L1 | 已登录个人页 | 核对账号后打开全部记录，返回后退出 | 账号可读，识别列表出现，取消保留会话，确认回登录 | [`taro-console.browser.cjs`](../../../thing-connect-client/tests/taro-console.browser.cjs) |
| <a id="tc-srv-me-002"></a>TC-SRV-ME-002 | REQ-ME-01 | L1 | 我的页面 | 逐个进入改密、用户协议、隐私政策并返回 | 进入正确页面，无空白或文字越界 | 无，待补齐 |
