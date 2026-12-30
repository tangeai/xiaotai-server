# 单击对讲

[断言及覆盖状态](../req-coverage.md) · [执行环境](../README.md)

| 用例 | 需求 | 层级 | 前置 | 步骤 | 预期 | 脚本 |
|---|---|---|---|---|---|---|
| <a id="tc-srv-talk-001"></a>TC-SRV-TALK-001 | REQ-TALK-01 | L0 | 模拟音频和麦克风 | 单击开关对讲，注入释放超时再重连 | 停止胶囊随状态变化，释放失败锁定，重连不自行开麦 | [`player-redesign.browser.cjs`](../../../thing-connect-client/tests/player-redesign.browser.cjs)<br>[`player-session.test.ts`](../../../thing-connect-client/tests/player-session.test.ts) |
| <a id="tc-srv-talk-002"></a>TC-SRV-TALK-002 | REQ-TALK-01 | L1 | 模拟音轨与连接 | 启动对讲时遥控，停止后重开，再模拟断开 | 音频标记持续，停止释放订阅和对讲，重开仍可采集 | [`player-positive.browser.cjs`](../../../thing-connect-client/tests/player-positive.browser.cjs)<br>[`player-session.test.ts`](../../../thing-connect-client/tests/player-session.test.ts) |
| <a id="tc-srv-talk-003"></a>TC-SRV-TALK-003 | REQ-TALK-01 | L2 | 真机和测试设备，重置麦克风授权 | 首次点按授权、再次点按停止，重开后退后台 | 远端只在开启时听到，后台停麦，返回不自启 | 无，仅 L2 手工 |
| <a id="tc-srv-talk-004"></a>TC-SRV-TALK-004 | REQ-TALK-02 | L1 | 模拟采集与挂接失败 | 注入错误再观察清理和手动重试 | 可恢复错误可重试，挂接失败请求清理 | [`player-session.test.ts`](../../../thing-connect-client/tests/player-session.test.ts) |
| <a id="tc-srv-talk-005"></a>TC-SRV-TALK-005 | REQ-TALK-02 | L2 | 可断开输入的测试终端 | 拔掉唯一输入再开对讲，恢复后手动重试 | 提示中文处理方法，不循环开麦，恢复后可用 | 无，仅 L2 手工 |
