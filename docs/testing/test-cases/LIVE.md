# 实时查看

[断言及覆盖状态](../req-coverage.md) · [执行环境](../README.md)

| 用例 | 需求 | 层级 | 前置 | 步骤 | 预期 | 脚本 |
|---|---|---|---|---|---|---|
| <a id="tc-srv-live-001"></a>TC-SRV-LIVE-001 | REQ-LIVE-01、REQ-LIVE-02 | L0 | 模拟媒体帧和可控时钟 | 切静音，横屏点舞台，断线再模拟403 | 声音状态切换，HUD 显隐，断线末帧模糊，按1/2/4秒退避，403仅返回列表 | [`player-redesign.browser.cjs`](../../../thing-connect-client/tests/player-redesign.browser.cjs)<br>[`player-session.test.ts`](../../../thing-connect-client/tests/player-session.test.ts) |
| <a id="tc-srv-live-002"></a>TC-SRV-LIVE-002 | REQ-LIVE-01 | L2 | 测试设备和真机，隔离无线网络 | 播放、静音、横竖屏切换并切网 | 画音恢复，静音生效，竖屏布局复原 | 无，仅 L2 手工 |
| <a id="tc-srv-live-003"></a>TC-SRV-LIVE-003 | REQ-LIVE-01 | L1 | 中英文竖屏播放器 | 测量两个胶囊，检查上下透明边缘命中与舞台背景 | 均高44px，舞台 #101917 | [`player-redesign.browser.cjs`](../../../thing-connect-client/tests/player-redesign.browser.cjs) |
| <a id="tc-srv-live-004"></a>TC-SRV-LIVE-004 | REQ-LIVE-02 | L1 | 模拟断线、释放失败和按键回执 | 逐个注入致命、提示与麦克风异常 | 致命错误在画中，按键提示可聚焦，释放锁在顶栏下方 | [`player-redesign.browser.cjs`](../../../thing-connect-client/tests/player-redesign.browser.cjs)<br>[`player-receipt.browser.cjs`](../../../thing-connect-client/tests/player-receipt.browser.cjs) |
| <a id="tc-srv-live-005"></a>TC-SRV-LIVE-005 | REQ-LIVE-03 | L1 | 设备通话占用 | 建立占用态观看会话 | 硬件控制被抑制 | [`player-session.test.ts`](../../../thing-connect-client/tests/player-session.test.ts) |
| <a id="tc-srv-live-006"></a>TC-SRV-LIVE-006 | REQ-LIVE-03 | L1 | 通话占用并可开诊断抽屉 | 打开抽屉，检查占用条和抽屉 | 两者浅底深字，关闭无暗色残影 | 无，待补齐 |
