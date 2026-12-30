# 异常提醒

[断言及覆盖状态](../req-coverage.md) · [执行环境](../README.md)

| 用例 | 需求 | 层级 | 前置 | 步骤 | 预期 | 脚本 |
|---|---|---|---|---|---|---|
| <a id="tc-srv-remind-001"></a>TC-SRV-REMIND-001 | REQ-REMIND-01 | L1 | 模拟提醒表单和订阅会话 | 输入59、60、86400、86401秒，重试失败保存，替换模板再回调 | 仅闭区间内写入，重试保留值，旧授权不覆盖新模板 | [`notification-frequency.test.ts`](../../../thing-connect-client/tests/notification-frequency.test.ts)<br>[`notification-subscription.test.ts`](../../../thing-connect-client/tests/notification-subscription.test.ts)<br>[`push_shared_test.go`](../../../thing-connect/internal/store/mysql/push_shared_test.go) |
| <a id="tc-srv-remind-002"></a>TC-SRV-REMIND-002 | REQ-REMIND-01 | L1 | 可控发送时间的提醒 | 分别在72小时之前和到期后打开详情 | 有效期可读，到期明确提示且不泄漏原文 | 无，待补齐 |
| <a id="tc-srv-remind-003"></a>TC-SRV-REMIND-003 | REQ-REMIND-01 | L2 | 测试微信、沙箱模板和事件 | 拒绝再订阅，触发测试提醒，点击进入详情 | 拒绝不订阅，授权后收到对应设备提醒 | 无，仅 L2 手工 |
