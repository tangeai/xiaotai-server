# 设备与分享

[断言及覆盖状态](../req-coverage.md) · [执行环境](../README.md)

| 用例 | 需求 | 层级 | 前置 | 步骤 | 预期 | 脚本 |
|---|---|---|---|---|---|---|
| <a id="tc-srv-dev-001"></a>TC-SRV-DEV-001 | REQ-DEV-01 | L0 | 自有、分享及故障响应 | 首屏失败后重试，手动刷新，再进功能页后退 | 失败不误报空列表，状态点更新，后退不重复拉取，分享卡可进播放器 | [`taro-console.browser.cjs`](../../../thing-connect-client/tests/taro-console.browser.cjs)<br>[`device-page-lifecycle.test.ts`](../../../thing-connect-client/tests/device-page-lifecycle.test.ts) |
| <a id="tc-srv-dev-002"></a>TC-SRV-DEV-002 | REQ-DEV-01 | L1 | 设备上报媒体能力 | 读取设备列表，对比上报值，切换账号 | 列表包含设备能力，旧请求不污染新账号 | [`device_profile_integration_test.go`](../../../thing-connect/tests/device_profile_integration_test.go)<br>[`device-directory.test.ts`](../../../thing-connect-client/tests/device-directory.test.ts) |
| <a id="tc-srv-dev-003"></a>TC-SRV-DEV-003 | REQ-DEV-01 | L1 | 同屏自有和分享卡各有在线和离线样本 | 比较身份标记与在线图标、卡片描边 | 分享标记无歧义，在线底 #EBF5EF、边 #A8D4BE | 无，待补齐 |
| <a id="tc-srv-dev-004"></a>TC-SRV-DEV-004 | REQ-DEV-02 | L0 | 合法码、设备标识及错误链接 | 用两种链接恢复登录，取消再手动确认绑定 | 正确预填，取消不循环，确认才提交，错误值不预填 | [`taro-console.browser.cjs`](../../../thing-connect-client/tests/taro-console.browser.cjs)<br>[`device-bind-entry.test.ts`](../../../thing-connect-client/tests/device-bind-entry.test.ts) |
| <a id="tc-srv-dev-005"></a>TC-SRV-DEV-005 | REQ-DEV-02 | L1 | 测试设备池及不同额度用户 | 用错码、离线设备、满额账号和正常标识分别绑定 | 前三种拒绝，正常绑定成功 | [`integration_test.go`](../../../thing-connect/tests/integration_test.go) |
| <a id="tc-srv-dev-006"></a>TC-SRV-DEV-006 | REQ-DEV-02 | L2 | 测试小程序及临时二维码 | 相机扫码后核对预填，取消，再扫后确认 | 取消不绑定，确认只增一台 | 无，仅 L2 手工 |
| <a id="tc-srv-dev-007"></a>TC-SRV-DEV-007 | REQ-DEV-03 | L0 | 模拟分享链接及不同会话 | 扫码登录，重复进入，切换账号，打开过期邀请 | 同会话仅提交一次，切号阻止误领，过期明确提示 | [`taro-console.browser.cjs`](../../../thing-connect-client/tests/taro-console.browser.cjs)<br>[`device-share-entry.test.ts`](../../../thing-connect-client/tests/device-share-entry.test.ts) |
| <a id="tc-srv-dev-008"></a>TC-SRV-DEV-008 | REQ-DEV-03 | L1 | 主人和两名访客，含零配额 | 核对默认15分钟期限，并发领、过期领、撤权后重放、退出 | 仅一次成功，配额不变，过期及重放拒绝，退出清缓存 | [`device_shares_integration_test.go`](../../../thing-connect/internal/store/mysql/device_shares_integration_test.go)<br>[`device-actions.test.ts`](../../../thing-connect-client/tests/device-actions.test.ts) |
| <a id="tc-srv-dev-009"></a>TC-SRV-DEV-009 | REQ-DEV-03 | L1 | 已有分享及有效邀请 | 分别取消和确认撤回、退出 | 均先询问，取消零写入，确认只提交一次 | 无，待补齐 |
| <a id="tc-srv-dev-010"></a>TC-SRV-DEV-010 | REQ-DEV-04 | L0 | 主人和访客菜单 | 展开更多，进入访客角色，再模拟撤权 | 主人可分享、管理和解绑，访客的分享操作仅限退出，角色页无写入口，撤权清空角色 | [`taro-console.browser.cjs`](../../../thing-connect-client/tests/taro-console.browser.cjs)<br>[`device-actions.test.ts`](../../../thing-connect-client/tests/device-actions.test.ts) |
| <a id="tc-srv-dev-011"></a>TC-SRV-DEV-011 | REQ-DEV-04 | L1 | 已有分享授权 | 访客尝试创建、管理邀请及修改或重置遥控 | 前两项业务层拒绝，遥控写入 HTTP 403、业务码 40300，访客可读生效值 | [`device_shares_integration_test.go`](../../../thing-connect/internal/store/mysql/device_shares_integration_test.go)<br>[`player_controls_test.go`](../../../thing-connect/user-server/handler/player_controls_test.go) |
| <a id="tc-srv-dev-012"></a>TC-SRV-DEV-012 | REQ-DEV-04 | L1 | 主人与有效访客，HTTP 测试路由 | 访客直调创建分享、管理列表、取消邀请、撤销授权及设备解绑，主人逐次回读 | 创建与列表 HTTP 403（40300），取消与撤销 HTTP 404（40401），解绑 HTTP 404（4040）。主人回读绑定、邀请和授权均未变，访客仍可查看设备，`cleanup_outbox` 无新增 | [`thing-connect/user-server/handler/device_shares_test.go`](../../../thing-connect/user-server/handler/device_shares_test.go) · `TestGuestForbiddenShareAndResetRoutes` |
| <a id="tc-srv-dev-013"></a>TC-SRV-DEV-013 | REQ-DEV-05 | L1 | 设备信息与编辑页 | 检查媒体能力，改名后放弃，取消解绑 | 未上报不等于不支持，放弃前有确认，取消解绑不发重置请求 | [`device-info.test.ts`](../../../thing-connect-client/tests/device-info.test.ts)<br>[`taro-console.browser.cjs`](../../../thing-connect-client/tests/taro-console.browser.cjs)<br>[`user_test.go`](../../../thing-connect/internal/service/user_test.go) |
| <a id="tc-srv-dev-014"></a>TC-SRV-DEV-014 | REQ-DEV-05 | L1 | 含补充平面字符的设备名 | 分别保存13和14码点，打开解绑框 | 13码点保留，超限不写入，危险色 #C8332B | 无，待补齐 |
