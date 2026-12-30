# 硬件遥控

[断言及覆盖状态](../req-coverage.md) · [执行环境](../README.md)

| 用例 | 需求 | 层级 | 前置 | 步骤 | 预期 | 脚本 |
|---|---|---|---|---|---|---|
| <a id="tc-srv-ctrl-001"></a>TC-SRV-CTRL-001 | REQ-CTRL-01、REQ-CTRL-03 | L0 | 两个独立长按键，虚拟时钟 | 同时按下，在199和200ms采样，注入错配及匹配失败回执，再松手 | 仅200ms发送首次续期，错配不消耗请求，匹配失败仅停对应键，另一键停止一次 | [`player-session.test.ts`](../../../thing-connect-client/tests/player-session.test.ts) |
| <a id="tc-srv-ctrl-002"></a>TC-SRV-CTRL-002 | REQ-CTRL-01 | L1 | 模拟控制传输 | 松开重按、换方向、重启，重放旧代回执 | 旧失败不影响新按压，关闭前发送停止 | [`player-session.test.ts`](../../../thing-connect-client/tests/player-session.test.ts) |
| <a id="tc-srv-ctrl-003"></a>TC-SRV-CTRL-003 | REQ-CTRL-01 | L2 | 测试硬件置于安全台架，具备独立断电保护 | 低风险模式依次按方向、回中和配置为长按的 K1–K7，再松手 | 回执匹配，续期间隔约200ms，松手后动作和续期停止 | 无，仅 L2 手工 |
| <a id="tc-srv-ctrl-004"></a>TC-SRV-CTRL-004 | REQ-CTRL-02 | L0 | 方向组与独立按键 | 同一输入滑切方向再释放 | 滑切直接切至新方向，中间不发停止，结束仅停当前方向 | [`controls.test.ts`](../../../thing-connect-client/tests/controls.test.ts) |
| <a id="tc-srv-ctrl-005"></a>TC-SRV-CTRL-005 | REQ-CTRL-02 | L1 | 模拟方向盘触摸 | 沿上方滑向右方，再移回中心 | 单指仅发上、右启动和右停止 | [`player-control-safety.cjs`](../../../thing-connect-client/tests/player-control-safety.cjs) |
| <a id="tc-srv-ctrl-006"></a>TC-SRV-CTRL-006 | REQ-CTRL-02 | L1 | 两指依次按上、右 | 主控指抬起或取消，旧指继续移动再松开，交换释放顺序并同时长按 K1 | 主控释放立即停，旧指不能恢复方向或续期，旧指先松不影响主控，K1 独立续期 | [`controls.test.ts`](../../../thing-connect-client/tests/controls.test.ts)<br>[`player-control-safety.cjs`](../../../thing-connect-client/tests/player-control-safety.cjs) |
| <a id="tc-srv-ctrl-007"></a>TC-SRV-CTRL-007 | REQ-CTRL-03 | L1 | 控制通道积压，迟到失败回执 | 阻塞时滑切再释放积压，另测两次延迟失败 | 停旧方向且不重启，迟到失败停心跳，只提示一次中文中断 | [`player-control-safety.cjs`](../../../thing-connect-client/tests/player-control-safety.cjs) |
| <a id="tc-srv-ctrl-008"></a>TC-SRV-CTRL-008 | REQ-CTRL-04 | L1 | 带覆盖配置和长标签 | 展开编辑器，检查标签，保存再重置 | 不含原始 dpad 或重复标签，重置有确认，恢复设备默认值 | [`player-redesign.browser.cjs`](../../../thing-connect-client/tests/player-redesign.browser.cjs)<br>[`player-control-safety.cjs`](../../../thing-connect-client/tests/player-control-safety.cjs)<br>[`player_controls_test.go`](../../../thing-connect/user-server/handler/player_controls_test.go) |
| <a id="tc-srv-ctrl-009"></a>TC-SRV-CTRL-009 | REQ-CTRL-04 | L1 | 超长中英文标签 | 切换确认开关并保存，重开按键 | 开关生效，标签最多两行省略且不重叠 | 无，待补齐 |
