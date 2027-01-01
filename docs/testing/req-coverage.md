# 需求追踪与强制重测

每行仅评价所列场景。点击用例查看前置、操作和预期。脚本后列出 Go 测试名、Node 测试标题的唯一片段、浏览器函数或顶层断言定位词。执行入口见[测试指南](README.md)。同一用例可验证多个需求。

## 变更重测

PR 写明受影响 REQ-ID，更新对应 TC、本表及 L1 断言。每类变更都跑完整 L0、相关模块全部 L1，涉及平台能力时附必要 L2 脱敏证据。多类变更取并集。

| 变更 | 追加范围 |
|---|---|
| 需求 | 对照验收边界补正反例及跨端差异 |
| 交互 | 中英文、320px、1.6倍字号、键盘和触摸、返回及取消，核对微信真机 |
| 接口或协议 | 全量契约及所有消费者回归，影响 APP 时同步跨仓验证 |
| 权限 | 主人、访客、无关账号、撤权和旧会话，直调接口与前端入口双验，联动 APP |
| Bug | 留下可复现的自动化反例，单跑原缺陷及相邻边界 |
| 构建或发布 | 更新 REQ-REL-01 离线断言，验证 CI 打包、镜像来源和发布顺序 |

## 需要单独判定的风险

- 对话与识别声明均检测底色 #EEF5FC、上边框 #CFE2F5 和徽标背景 #2563EB，正文 #1E3A5F 另验。

## 账号与鉴权

| 需求 | 用例 | 状态 | 断言位置或待验行为 |
|---|---|---|---|
| REQ-AUTH-01 | [TC-SRV-AUTH-001](test-cases/AUTH.md#tc-srv-auth-001) | 已自动化 | [`thing-connect-client/tests/taro-console.browser.cjs`](../../thing-connect-client/tests/taro-console.browser.cjs) · `verifyAuthentication`<br>[`thing-connect-client/tests/phone-auth.weapp.test.ts`](../../thing-connect-client/tests/phone-auth.weapp.test.ts) · `小程序页面请求短信、注册、密码登录、找回并用新密码登录` |
| REQ-AUTH-01 | [TC-SRV-AUTH-002](test-cases/AUTH.md#tc-srv-auth-002) | 已自动化 | [`thing-connect/tests/integration_test.go`](../../thing-connect/tests/integration_test.go) · `TestLogin`、`TestLoginWrongPassword` |
| REQ-AUTH-01 | [TC-SRV-AUTH-003](test-cases/AUTH.md#tc-srv-auth-003) | 已自动化 | [`thing-connect-client/tests/taro-console.browser.cjs`](../../thing-connect-client/tests/taro-console.browser.cjs) · `verifyAuthentication` |
| REQ-AUTH-01 | [TC-SRV-AUTH-004](test-cases/AUTH.md#tc-srv-auth-004) | 仅 L2 手工 | 彻底结束进程，重开再访问设备页 → 有效会话保持，过期会话回登录 |
| REQ-AUTH-02 | [TC-SRV-AUTH-003](test-cases/AUTH.md#tc-srv-auth-003) | 已自动化 | [`thing-connect-client/tests/taro-console.browser.cjs`](../../thing-connect-client/tests/taro-console.browser.cjs) · `verifyAuthentication` |
| REQ-AUTH-02 | [TC-SRV-AUTH-005](test-cases/AUTH.md#tc-srv-auth-005) | 已自动化 | [`thing-connect-client/tests/taro-console.browser.cjs`](../../thing-connect-client/tests/taro-console.browser.cjs) · `verifyAuthentication`<br>[`thing-connect/user-server/handler/phone_language_test.go`](../../thing-connect/user-server/handler/phone_language_test.go) · `TestEnglishPhoneRegistrationStopsBeforeDependencies`<br>[`thing-connect/tests/integration_test.go`](../../thing-connect/tests/integration_test.go) · `TestEmailRegistrationVerification` |
| REQ-AUTH-02 | [TC-SRV-AUTH-006](test-cases/AUTH.md#tc-srv-auth-006) | 待补齐 | 发码后在第59秒和60秒尝试重发 → 前者禁用，后者仅发送一次 |
| REQ-AUTH-02 | [TC-SRV-AUTH-007](test-cases/AUTH.md#tc-srv-auth-007) | 仅 L2 手工 | 真机取消人机验证后重试注册和找回 → 取消不发码，验证后收码并完成重置 |
| REQ-AUTH-03 | [TC-SRV-AUTH-008](test-cases/AUTH.md#tc-srv-auth-008) | 已自动化 | [`thing-connect-client/tests/taro-console.browser.cjs`](../../thing-connect-client/tests/taro-console.browser.cjs) · `verifyAccountAndRecords`<br>[`thing-connect-client/tests/api-lifecycle.test.ts`](../../thing-connect-client/tests/api-lifecycle.test.ts) · `并发 JWT 过期只跳转一次，业务权限拒绝不清除登录` |
| REQ-AUTH-03 | [TC-SRV-AUTH-009](test-cases/AUTH.md#tc-srv-auth-009) | 已自动化 | [`thing-connect-client/tests/taro-console.browser.cjs`](../../thing-connect-client/tests/taro-console.browser.cjs) · `verifyAccountAndRecords`（退出确认使用探鸽绿 #07C160） |
| REQ-AUTH-04 | [TC-SRV-AUTH-010](test-cases/AUTH.md#tc-srv-auth-010) | 已自动化 | [`thing-connect-client/tests/browser-i18n.test.mjs`](../../thing-connect-client/tests/browser-i18n.test.mjs) · `platform and player copy have English translations`<br>[`thing-connect-client/tests/legal-documents.test.mjs`](../../thing-connect-client/tests/legal-documents.test.mjs) · `both legal documents include the support address and language scripts`<br>[`thing-connect-client/tests/taro-console.browser.cjs`](../../thing-connect-client/tests/taro-console.browser.cjs) · `verifyAuthentication` |
| REQ-AUTH-04 | [TC-SRV-AUTH-011](test-cases/AUTH.md#tc-srv-auth-011) | 待补齐 | 逐个打开用户协议和隐私政策，返回 → 正确语言正文可见，返回原页面无白屏 |

## 设备与分享

| 需求 | 用例 | 状态 | 断言位置或待验行为 |
|---|---|---|---|
| REQ-DEV-01 | [TC-SRV-DEV-001](test-cases/DEV.md#tc-srv-dev-001) | 已自动化 | [`thing-connect-client/tests/taro-console.browser.cjs`](../../thing-connect-client/tests/taro-console.browser.cjs) · `verify`<br>[`thing-connect-client/tests/device-page-lifecycle.test.ts`](../../thing-connect-client/tests/device-page-lifecycle.test.ts) · `设备页失败后返回不自动重试` |
| REQ-DEV-01 | [TC-SRV-DEV-002](test-cases/DEV.md#tc-srv-dev-002) | 已自动化 | [`thing-connect/tests/device_profile_integration_test.go`](../../thing-connect/tests/device_profile_integration_test.go) · `TestDeviceProfileReportToUserDeviceList`<br>[`thing-connect-client/tests/device-directory.test.ts`](../../thing-connect-client/tests/device-directory.test.ts) · `切换账号隔离缓存与在途请求` |
| REQ-DEV-01 | [TC-SRV-DEV-003](test-cases/DEV.md#tc-srv-dev-003) | 待补齐 | 比较身份标记与在线图标、卡片描边 → 分享标记无歧义，在线底 #EBF5EF、边 #A8D4BE |
| REQ-DEV-02 | [TC-SRV-DEV-004](test-cases/DEV.md#tc-srv-dev-004) | 已自动化 | [`thing-connect-client/tests/taro-console.browser.cjs`](../../thing-connect-client/tests/taro-console.browser.cjs) · `verifyBindEntry`<br>[`thing-connect-client/tests/device-bind-entry.test.ts`](../../thing-connect-client/tests/device-bind-entry.test.ts) · `cancel does not loop` |
| REQ-DEV-02 | [TC-SRV-DEV-005](test-cases/DEV.md#tc-srv-dev-005) | 已自动化 | [`thing-connect/tests/integration_test.go`](../../thing-connect/tests/integration_test.go) · `TestBindWrongCode`、`TestBindDeviceOffline`、`TestBindQuotaExhausted`、`TestBindByDeviceID_Success` |
| REQ-DEV-02 | [TC-SRV-DEV-006](test-cases/DEV.md#tc-srv-dev-006) | 仅 L2 手工 | 相机扫码后核对预填，取消，再扫后确认 → 取消不绑定，确认只增一台 |
| REQ-DEV-03 | [TC-SRV-DEV-007](test-cases/DEV.md#tc-srv-dev-007) | 已自动化 | [`thing-connect-client/tests/taro-console.browser.cjs`](../../thing-connect-client/tests/taro-console.browser.cjs) · `verifyShareEntry`<br>[`thing-connect-client/tests/device-share-entry.test.ts`](../../thing-connect-client/tests/device-share-entry.test.ts) · `外部扫码使用当前会话领取且重复显示只提交一次` |
| REQ-DEV-03 | [TC-SRV-DEV-008](test-cases/DEV.md#tc-srv-dev-008) | 已自动化 | [`thing-connect/internal/store/mysql/device_shares_integration_test.go`](../../thing-connect/internal/store/mysql/device_shares_integration_test.go) · `TestDeviceShareLifecycle`<br>[`thing-connect-client/tests/device-actions.test.ts`](../../thing-connect-client/tests/device-actions.test.ts) · `小程序退出分享只清理已退出或失效的分享` |
| REQ-DEV-03 | [TC-SRV-DEV-009](test-cases/DEV.md#tc-srv-dev-009) | 待补齐 | 分别取消和确认撤回、退出 → 均先询问，取消零写入，确认只提交一次 |
| REQ-DEV-04 | [TC-SRV-DEV-010](test-cases/DEV.md#tc-srv-dev-010) | 已自动化 | [`thing-connect-client/tests/taro-console.browser.cjs`](../../thing-connect-client/tests/taro-console.browser.cjs) · `verifyAccountAndRecords`、`verify`<br>[`thing-connect-client/tests/device-actions.test.ts`](../../thing-connect-client/tests/device-actions.test.ts) · `设备入口顺序和更多菜单保留当前设备` |
| REQ-DEV-04 | [TC-SRV-DEV-011](test-cases/DEV.md#tc-srv-dev-011) | 已自动化 | [`thing-connect/internal/store/mysql/device_shares_integration_test.go`](../../thing-connect/internal/store/mysql/device_shares_integration_test.go) · `TestDeviceShareLifecycle`<br>[`thing-connect/user-server/handler/player_controls_test.go`](../../thing-connect/user-server/handler/player_controls_test.go) · `TestPlayerControlsLifecycle` |
| REQ-DEV-04 | [TC-SRV-DEV-012](test-cases/DEV.md#tc-srv-dev-012) | 已自动化 | [`thing-connect/user-server/handler/device_shares_test.go`](../../thing-connect/user-server/handler/device_shares_test.go) · `TestGuestForbiddenShareAndResetRoutes` |
| REQ-DEV-05 | [TC-SRV-DEV-013](test-cases/DEV.md#tc-srv-dev-013) | 已自动化 | [`thing-connect-client/tests/device-info.test.ts`](../../thing-connect-client/tests/device-info.test.ts) · `未上报不能显示为不支持`<br>[`thing-connect-client/tests/taro-console.browser.cjs`](../../thing-connect-client/tests/taro-console.browser.cjs) · `verify`、`verifyAccountAndRecords`<br>[`thing-connect/internal/service/user_test.go`](../../thing-connect/internal/service/user_test.go) · `TestUserService_UpdateDeviceName` |
| REQ-DEV-05 | [TC-SRV-DEV-014](test-cases/DEV.md#tc-srv-dev-014) | 已自动化 | [`thing-connect-client/tests/taro-console.browser.cjs`](../../thing-connect-client/tests/taro-console.browser.cjs) · `verifyAccountAndRecords`<br>[`thing-connect-client/tests/device-actions.test.ts`](../../thing-connect-client/tests/device-actions.test.ts) · `解绑菜单和确认弹窗`<br>[`thing-connect/user-server/handler/user_name_test.go`](../../thing-connect/user-server/handler/user_name_test.go) · `TestPutDeviceNameCodePoints` |

## 实时查看

| 需求 | 用例 | 状态 | 断言位置或待验行为 |
|---|---|---|---|
| REQ-LIVE-01 | [TC-SRV-LIVE-001](test-cases/LIVE.md#tc-srv-live-001) | 已自动化 | [`thing-connect-client/tests/player-redesign.browser.cjs`](../../thing-connect-client/tests/player-redesign.browser.cjs) · `check`、`lifecycle`<br>[`thing-connect-client/tests/player-session.test.ts`](../../thing-connect-client/tests/player-session.test.ts) · `only a live transport gets three retries` |
| REQ-LIVE-01 | [TC-SRV-LIVE-002](test-cases/LIVE.md#tc-srv-live-002) | 仅 L2 手工 | 播放、静音、横竖屏切换并切网 → 画音恢复，静音生效，竖屏布局复原 |
| REQ-LIVE-01 | [TC-SRV-LIVE-003](test-cases/LIVE.md#tc-srv-live-003) | 已自动化 | [`thing-connect-client/tests/player-redesign.browser.cjs`](../../thing-connect-client/tests/player-redesign.browser.cjs) · `geometry` |
| REQ-LIVE-02 | [TC-SRV-LIVE-001](test-cases/LIVE.md#tc-srv-live-001) | 已自动化 | [`thing-connect-client/tests/player-redesign.browser.cjs`](../../thing-connect-client/tests/player-redesign.browser.cjs) · `check`、`lifecycle`<br>[`thing-connect-client/tests/player-session.test.ts`](../../thing-connect-client/tests/player-session.test.ts) · `only a live transport gets three retries` |
| REQ-LIVE-02 | [TC-SRV-LIVE-004](test-cases/LIVE.md#tc-srv-live-004) | 已自动化 | [`thing-connect-client/tests/player-redesign.browser.cjs`](../../thing-connect-client/tests/player-redesign.browser.cjs) · `check`<br>[`thing-connect-client/tests/player-receipt.browser.cjs`](../../thing-connect-client/tests/player-receipt.browser.cjs) · `check` |
| REQ-LIVE-03 | [TC-SRV-LIVE-005](test-cases/LIVE.md#tc-srv-live-005) | 已自动化 | [`thing-connect-client/tests/player-session.test.ts`](../../thing-connect-client/tests/player-session.test.ts) · `in-call watch suppresses hardware controls` |
| REQ-LIVE-03 | [TC-SRV-LIVE-006](test-cases/LIVE.md#tc-srv-live-006) | 待补齐 | 打开抽屉，检查占用条和抽屉 → 两者浅底深字，关闭无暗色残影 |

## 单击对讲

| 需求 | 用例 | 状态 | 断言位置或待验行为 |
|---|---|---|---|
| REQ-TALK-01 | [TC-SRV-TALK-001](test-cases/TALK.md#tc-srv-talk-001) | 已自动化 | [`thing-connect-client/tests/player-redesign.browser.cjs`](../../thing-connect-client/tests/player-redesign.browser.cjs) · `check`<br>[`thing-connect-client/tests/player-session.test.ts`](../../thing-connect-client/tests/player-session.test.ts) · `release timeout stays locked across reconnect` |
| REQ-TALK-01 | [TC-SRV-TALK-002](test-cases/TALK.md#tc-srv-talk-002) | 已自动化 | [`thing-connect-client/tests/player-positive.browser.cjs`](../../thing-connect-client/tests/player-positive.browser.cjs) · `check`<br>[`thing-connect-client/tests/player-session.test.ts`](../../thing-connect-client/tests/player-session.test.ts) · `disconnect releases subscriptions` |
| REQ-TALK-01 | [TC-SRV-TALK-003](test-cases/TALK.md#tc-srv-talk-003) | 仅 L2 手工 | 首次点按授权、再次点按停止，重开后退后台 → 远端只在开启时听到，后台停麦，返回不自启 |
| REQ-TALK-02 | [TC-SRV-TALK-004](test-cases/TALK.md#tc-srv-talk-004) | 已自动化 | [`thing-connect-client/tests/player-session.test.ts`](../../thing-connect-client/tests/player-session.test.ts) · `known failure types are actionable`、`attach failure requests cleanup` |
| REQ-TALK-02 | [TC-SRV-TALK-005](test-cases/TALK.md#tc-srv-talk-005) | 仅 L2 手工 | 拔掉唯一输入再开对讲，恢复后手动重试 → 提示中文处理方法，不循环开麦，恢复后可用 |

## 硬件遥控

| 需求 | 用例 | 状态 | 断言位置或待验行为 |
|---|---|---|---|
| REQ-CTRL-01 | [TC-SRV-CTRL-001](test-cases/CTRL.md#tc-srv-ctrl-001) | 已自动化 | [`thing-connect-client/tests/player-session.test.ts`](../../thing-connect-client/tests/player-session.test.ts) · `a mismatched control cannot consume`、`310ms ping failures stop at 510ms` |
| REQ-CTRL-01 | [TC-SRV-CTRL-002](test-cases/CTRL.md#tc-srv-ctrl-002) | 已自动化 | [`thing-connect-client/tests/player-session.test.ts`](../../thing-connect-client/tests/player-session.test.ts) · `old pings and transport failures`、`holds stop before teardown` |
| REQ-CTRL-01 | [TC-SRV-CTRL-003](test-cases/CTRL.md#tc-srv-ctrl-003) | 仅 L2 手工 | 低风险模式依次按方向、回中和配置为长按的 K1–K7，再松手 → 回执匹配，续期间隔约200ms，松手后动作和续期停止 |
| REQ-CTRL-02 | [TC-SRV-CTRL-004](test-cases/CTRL.md#tc-srv-ctrl-004) | 已自动化 | [`thing-connect-client/tests/controls.test.ts`](../../thing-connect-client/tests/controls.test.ts) · `single direction owner` |
| REQ-CTRL-02 | [TC-SRV-CTRL-005](test-cases/CTRL.md#tc-srv-ctrl-005) | 已自动化 | [`thing-connect-client/tests/player-control-safety.cjs`](../../thing-connect-client/tests/player-control-safety.cjs) · `safety` |
| REQ-CTRL-02 | [TC-SRV-CTRL-006](test-cases/CTRL.md#tc-srv-ctrl-006) | 已自动化 | [`thing-connect-client/tests/controls.test.ts`](../../thing-connect-client/tests/controls.test.ts) · `same heading transfers ownership`<br>[`thing-connect-client/tests/player-control-safety.cjs`](../../thing-connect-client/tests/player-control-safety.cjs) · `TC-SRV-CTRL-006` |
| REQ-CTRL-03 | [TC-SRV-CTRL-001](test-cases/CTRL.md#tc-srv-ctrl-001) | 已自动化 | [`thing-connect-client/tests/player-session.test.ts`](../../thing-connect-client/tests/player-session.test.ts) · `a mismatched control cannot consume`、`310ms ping failures stop at 510ms` |
| REQ-CTRL-03 | [TC-SRV-CTRL-007](test-cases/CTRL.md#tc-srv-ctrl-007) | 已自动化 | [`thing-connect-client/tests/player-control-safety.cjs`](../../thing-connect-client/tests/player-control-safety.cjs) · `busySwitch`、`latePing` |
| REQ-CTRL-04 | [TC-SRV-CTRL-008](test-cases/CTRL.md#tc-srv-ctrl-008) | 已自动化 | [`thing-connect-client/tests/player-redesign.browser.cjs`](../../thing-connect-client/tests/player-redesign.browser.cjs) · `check`<br>[`thing-connect-client/tests/player-control-safety.cjs`](../../thing-connect-client/tests/player-control-safety.cjs) · `check`<br>[`thing-connect/user-server/handler/player_controls_test.go`](../../thing-connect/user-server/handler/player_controls_test.go) · `TestPlayerControlsLifecycle` |
| REQ-CTRL-04 | [TC-SRV-CTRL-009](test-cases/CTRL.md#tc-srv-ctrl-009) | 待补齐 | 切换确认开关并保存，重开按键 → 开关生效，标签最多两行省略且不重叠 |

## 联系人与通话

| 需求 | 用例 | 状态 | 断言位置或待验行为 |
|---|---|---|---|
| REQ-CALL-01 | [TC-SRV-CALL-001](test-cases/CALL.md#tc-srv-call-001) | 已自动化 | [`thing-connect/tests/call_integration_test.go`](../../thing-connect/tests/call_integration_test.go) · `TestContacts_SameAccountAutoLinked`、`TestContacts_RequestRespondAndList`、`TestContacts_UserRespondRequiresResponderOwnership`、`TestContacts_UserRemarkUsesDeviceAndPeerID`<br>[`thing-connect-client/tests/contacts.test.ts`](../../thing-connect-client/tests/contacts.test.ts) · `搜索与分类取交集` |
| REQ-CALL-01 | [TC-SRV-CALL-002](test-cases/CALL.md#tc-srv-call-002) | 待补齐 | 切换筛选，尝试备注、删除及直接提交修改 → 选中底 #EBF5EF、边 #B7E1C9，访客只读，服务端拒绝修改 |
| REQ-CALL-02 | [TC-SRV-CALL-003](test-cases/CALL.md#tc-srv-call-003) | 已自动化 | [`thing-connect-client/tests/device-workflows.test.ts`](../../thing-connect-client/tests/device-workflows.test.ts) · `roomPayload`、`leavePayload`<br>[`thing-connect/internal/store/mysql/room_test.go`](../../thing-connect/internal/store/mysql/room_test.go) · `TestIntercomTransactions`<br>[`thing-connect-client/tests/taro-console.browser.cjs`](../../thing-connect-client/tests/taro-console.browser.cjs) · `verify` |
| REQ-CALL-02 | [TC-SRV-CALL-006](test-cases/CALL.md#tc-srv-call-006) | 已自动化 | [`thing-connect/internal/deviceprofile/profile_test.go`](../../thing-connect/internal/deviceprofile/profile_test.go) · `TestProjectCallProfiles`<br>[`thing-connect/internal/store/mysql/device_profile_test.go`](../../thing-connect/internal/store/mysql/device_profile_test.go) · `TestGetCallProfiles`<br>[`thing-connect/internal/mqttc/call_notifications_test.go`](../../thing-connect/internal/mqttc/call_notifications_test.go) · `TestCallNotificationProfiles`<br>[`thing-connect/call-server/handler/call_profiles_test.go`](../../thing-connect/call-server/handler/call_profiles_test.go) · `TestCallProfileLookupFallback`<br>[`thing-connect/tests/call_integration_test.go`](../../thing-connect/tests/call_integration_test.go) · `TestCall_VideoProfilesPropagationAndFallbacks` |
| REQ-CALL-02 | [TC-SRV-CALL-007](test-cases/CALL.md#tc-srv-call-007) | 已自动化 | [`thing-connect/tests/call_integration_test.go`](../../thing-connect/tests/call_integration_test.go) · `TestCall_RoomLockRecovery`、`TestCall_DuplicateRequestReturnsBusyWithExistingRoom`<br>[`thing-connect/internal/cache/call_rooms_test.go`](../../thing-connect/internal/cache/call_rooms_test.go) · `TestCallRoomsOwnershipAndTTLUpgrade`、`TestCallRoomsDelayedWeakAnswerAcrossProofUpgradeAndHangup` |
| REQ-CALL-03 | [TC-SRV-CALL-004](test-cases/CALL.md#tc-srv-call-004) | 已自动化 | [`thing-connect-client/tests/taro-console.browser.cjs`](../../thing-connect-client/tests/taro-console.browser.cjs) · `verify`<br>[`thing-connect/voip-server/handler/server_test.go`](../../thing-connect/voip-server/handler/server_test.go) · `TestWeChatLoginAndDeviceOwnershipChecks`<br>[`thing-connect/internal/mqttc/voip_cleanup_integration_test.go`](../../thing-connect/internal/mqttc/voip_cleanup_integration_test.go) · `TestVoipCancellationBrokerChannels` |
| REQ-CALL-03 | [TC-SRV-CALL-005](test-cases/CALL.md#tc-srv-call-005) | 仅 L2 手工 | 拒绝再允许授权，双向呼叫接听及铃响中取消 → 拒绝不发起呼叫，接听双向可用，取消后双方退场 |

## AI角色与对话

| 需求 | 用例 | 状态 | 断言位置或待验行为 |
|---|---|---|---|
| REQ-AI-01 | [TC-SRV-AI-001](test-cases/AI.md#tc-srv-ai-001) | 已自动化 | [`thing-connect-client/tests/taro-console.browser.cjs`](../../thing-connect-client/tests/taro-console.browser.cjs) · `verify`<br>[`thing-connect-client/tests/role-types.test.ts`](../../thing-connect-client/tests/role-types.test.ts) · `all documented TTS models`<br>[`thing-connect/ai-server/handler/agent_test.go`](../../thing-connect/ai-server/handler/agent_test.go) · `TestCreateRole_Success`、`TestRoleWriteRequiresCompleteConfiguration` |
| REQ-AI-01 | [TC-SRV-AI-002](test-cases/AI.md#tc-srv-ai-002) | 待补齐 | 试听、调整语速语调、导入错误格式后删除副本 → 试听使用所选参数，错误文件不覆盖角色，删除仅影响副本 |
| REQ-AI-02 | [TC-SRV-AI-003](test-cases/AI.md#tc-srv-ai-003) | 已自动化 | [`thing-connect-client/tests/knowledge-documents.test.ts`](../../thing-connect-client/tests/knowledge-documents.test.ts) · `association failure retains the uploaded ID`<br>[`thing-connect/ai-server/handler/agent_test.go`](../../thing-connect/ai-server/handler/agent_test.go) · `TestCreateAppMCPTool_QuotaExceeded`、`TestListKnowledgeDocuments_ForbiddenIfNotOwner`<br>[`thing-connect/ai-server/handler/plugin_cloud_test.go`](../../thing-connect/ai-server/handler/plugin_cloud_test.go) · `TestPluginDeletePreservesIndexOnUnconfirmedCloudFailure` |
| REQ-AI-03 | [TC-SRV-AI-004](test-cases/AI.md#tc-srv-ai-004) | 已自动化 | [`thing-connect-client/tests/taro-console.browser.cjs`](../../thing-connect-client/tests/taro-console.browser.cjs) · `verifyAccountAndRecords` |
| REQ-AI-03 | [TC-SRV-AI-005](test-cases/AI.md#tc-srv-ai-005) | 已自动化 | [`thing-connect/ai-server/handler/conversations_test.go`](../../thing-connect/ai-server/handler/conversations_test.go) · `TestConversationRoutes` |
| REQ-AI-03 | [TC-SRV-AI-006](test-cases/AI.md#tc-srv-ai-006) | 待补齐 | 取消后确认删除，观察回退 → 取消无写，确认仅删除一次，回前页且声明正文 #1E3A5F |

## AI识别

| 需求 | 用例 | 状态 | 断言位置或待验行为 |
|---|---|---|---|
| REQ-REC-01 | [TC-SRV-REC-001](test-cases/REC.md#tc-srv-rec-001) | 已自动化 | [`thing-connect-client/tests/recognition.test.ts`](../../thing-connect-client/tests/recognition.test.ts) · `recognitionPayload enforces max 8 types and uniqueness`<br>[`thing-connect-client/tests/device-workflows.test.ts`](../../thing-connect-client/tests/device-workflows.test.ts) · `expected_revision`<br>[`thing-connect-client/tests/shared-recognition.test.ts`](../../thing-connect-client/tests/shared-recognition.test.ts) · `访客能启用可分享的会议和识图`<br>[`thing-connect/internal/store/mysql/recognition_sharing_test.go`](../../thing-connect/internal/store/mysql/recognition_sharing_test.go) · `TestSharedRecognitionSelection` |
| REQ-REC-01 | [TC-SRV-REC-002](test-cases/REC.md#tc-srv-rec-002) | 待补齐 | 先后提交不同选择，后写端刷新 → 旧版本提交提示冲突，回读保留先写结果 |
| REQ-REC-02 | [TC-SRV-REC-003](test-cases/REC.md#tc-srv-rec-003) | 已自动化 | [`thing-connect-client/tests/taro-console.browser.cjs`](../../thing-connect-client/tests/taro-console.browser.cjs) · `verifyAccountAndRecords` |
| REQ-REC-02 | [TC-SRV-REC-004](test-cases/REC.md#tc-srv-rec-004) | 已自动化 | [`thing-connect-client/tests/recognition.test.ts`](../../thing-connect-client/tests/recognition.test.ts) · `recordsPath encodes unified filters`、`image gallery helpers keep stable keys`<br>[`thing-connect/internal/store/mysql/recognition_unified_integration_test.go`](../../thing-connect/internal/store/mysql/recognition_unified_integration_test.go) · `TestUnifiedAIRecognitionEndToEndIntegration`<br>[`thing-connect/internal/store/mysql/recognition_image_integration_test.go`](../../thing-connect/internal/store/mysql/recognition_image_integration_test.go) · `TestImageRecognitionEndToEndMySQL` |
| REQ-REC-02 | [TC-SRV-REC-005](test-cases/REC.md#tc-srv-rec-005) | 待补齐 | 切换管线，点原声、图库及导出 → 选中底 #EBF5EF、边 #B7E1C9，图音对应记录，PDF 可打开，声明正文 #1E3A5F |

## 异常提醒

| 需求 | 用例 | 状态 | 断言位置或待验行为 |
|---|---|---|---|
| REQ-REMIND-01 | [TC-SRV-REMIND-001](test-cases/REMIND.md#tc-srv-remind-001) | 已自动化 | [`thing-connect-client/tests/notification-frequency.test.ts`](../../thing-connect-client/tests/notification-frequency.test.ts) · `区分当前间隔与编辑建议值`<br>[`thing-connect-client/tests/notification-subscription.test.ts`](../../thing-connect-client/tests/notification-subscription.test.ts) · `模板变更时旧授权不能写入新模板`<br>[`thing-connect/internal/store/mysql/push_shared_test.go`](../../thing-connect/internal/store/mysql/push_shared_test.go) · `TestSharedAlarmLifecycle` |
| REQ-REMIND-01 | [TC-SRV-REMIND-002](test-cases/REMIND.md#tc-srv-remind-002) | 待补齐 | 分别在72小时之前和到期后打开详情 → 有效期可读，到期明确提示且不泄漏原文 |
| REQ-REMIND-01 | [TC-SRV-REMIND-003](test-cases/REMIND.md#tc-srv-remind-003) | 仅 L2 手工 | 拒绝再订阅，触发测试提醒，点击进入详情 → 拒绝不订阅，授权后收到对应设备提醒 |

## 个人中心

| 需求 | 用例 | 状态 | 断言位置或待验行为 |
|---|---|---|---|
| REQ-ME-01 | [TC-SRV-AUTH-008](test-cases/AUTH.md#tc-srv-auth-008) | 已自动化 | [`thing-connect-client/tests/taro-console.browser.cjs`](../../thing-connect-client/tests/taro-console.browser.cjs) · `verifyAccountAndRecords`<br>[`thing-connect-client/tests/api-lifecycle.test.ts`](../../thing-connect-client/tests/api-lifecycle.test.ts) · `并发 JWT 过期只跳转一次，业务权限拒绝不清除登录` |
| REQ-ME-01 | [TC-SRV-ME-001](test-cases/ME.md#tc-srv-me-001) | 已自动化 | [`thing-connect-client/tests/taro-console.browser.cjs`](../../thing-connect-client/tests/taro-console.browser.cjs) · `verifyAccountAndRecords` |
| REQ-ME-01 | [TC-SRV-ME-002](test-cases/ME.md#tc-srv-me-002) | 待补齐 | 逐个进入改密、用户协议、隐私政策并返回 → 进入正确页面，无空白或文字越界 |

## 交互与布局

| 需求 | 用例 | 状态 | 断言位置或待验行为 |
|---|---|---|---|
| REQ-UI-01 | [TC-SRV-UI-001](test-cases/UI.md#tc-srv-ui-001) | 已自动化 | [`thing-connect-client/tests/taro-console.browser.cjs`](../../thing-connect-client/tests/taro-console.browser.cjs) · `verifyNarrowConfirmation`、`verifyAccountAndRecords` |
| REQ-UI-01 | [TC-SRV-UI-002](test-cases/UI.md#tc-srv-ui-002) | 已自动化 | [`thing-connect-client/tests/player-control-safety.cjs`](../../thing-connect-client/tests/player-control-safety.cjs) · `check` |
| REQ-UI-01 | [TC-SRV-UI-003](test-cases/UI.md#tc-srv-ui-003) | 已自动化 | [`thing-connect-client/tests/taro-console.browser.cjs`](../../thing-connect-client/tests/taro-console.browser.cjs) · `verifyAccessibilityScale`、`verifyNarrowConfirmation`、`verifyDiscardLayout` |

## 管理后台

| 需求 | 用例 | 状态 | 断言位置或待验行为 |
|---|---|---|---|
| REQ-ADMIN-01 | [TC-SRV-ADMIN-001](test-cases/ADMIN.md#tc-srv-admin-001) | 已自动化 | [`thing-connect/admin/admin-web/src/api-client.test.ts`](../../thing-connect/admin/admin-web/src/api-client.test.ts) · `concurrent 401 responses`、`failed refresh clears the session`<br>[`thing-connect/admin/admin-web/src/pages/access/hierarchy.test.ts`](../../thing-connect/admin/admin-web/src/pages/access/hierarchy.test.ts) · `inheritance stops at disabled roles` |
| REQ-ADMIN-01 | [TC-SRV-ADMIN-002](test-cases/ADMIN.md#tc-srv-admin-002) | 已自动化 | [`thing-connect/admin/admin-web/src/setup.test.ts`](../../thing-connect/admin/admin-web/src/setup.test.ts) · `setup form renders services supplied by the shared catalog`<br>[`thing-connect/admin/admin-web/tests/pages.browser.cjs`](../../thing-connect/admin/admin-web/tests/pages.browser.cjs) · `businessRequests`<br>[`thing-connect/internal/admin/rbac_authorization_integration_test.go`](../../thing-connect/internal/admin/rbac_authorization_integration_test.go) · `TestRBACSavedGrantsNavigationAndRevocation`<br>[`thing-connect/internal/admin/crypto_test.go`](../../thing-connect/internal/admin/crypto_test.go) · `TestTOTPValidationRejectsReplay`<br>[`thing-connect/internal/store/mysql/admin/device_commands_integration_test.go`](../../thing-connect/internal/store/mysql/admin/device_commands_integration_test.go) · `TestForceUnbindCommitsCanonicalMutationAndAudit` |
| REQ-ADMIN-01 | [TC-SRV-ADMIN-003](test-cases/ADMIN.md#tc-srv-admin-003) | 待补齐 | 取消强解绑，再尝试越权修改用户、设备池及绑定 → 取消无写，越权请求拒绝，原数据不变 |
| REQ-ADMIN-01 | [TC-SRV-ADMIN-004](test-cases/ADMIN.md#tc-srv-admin-004) | 已自动化 | [`thing-connect/internal/admin/overview_test.go`](../../thing-connect/internal/admin/overview_test.go) · `TestOverviewReports`、`TestOverviewRefreshLimits`、`TestServiceStatusOverviewMetrics`、`TestOverviewLiveExternalData`<br>[`thing-connect/internal/cache/admin/overview_test.go`](../../thing-connect/internal/cache/admin/overview_test.go) · `TestOverviewSharedCache`、`TestOverviewCacheTimeoutFallback`<br>[`thing-connect/internal/store/mysql/admin/overview_test.go`](../../thing-connect/internal/store/mysql/admin/overview_test.go) · `TestOverviewBoundaries`、`TestOverviewCrossTimezoneTopologies`<br>[`thing-connect/internal/iplocation/geo_test.go`](../../thing-connect/internal/iplocation/geo_test.go) · `TestGeoDivisions`<br>[`thing-connect/internal/featureusage/counter_test.go`](../../thing-connect/internal/featureusage/counter_test.go) · `TestConcurrentUsageRetryShutdown`<br>[`thing-connect/voip-server/handler/shared_authorization_integration_test.go`](../../thing-connect/voip-server/handler/shared_authorization_integration_test.go) · `TestSharedDeviceWeChatAuthorization`<br>[`thing-connect/voip-server/handler/notification_dedupe_test.go`](../../thing-connect/voip-server/handler/notification_dedupe_test.go) · `TestVoipNotificationConcurrentReplay`、`TestVoipNotificationOwnership`<br>[`thing-connect/ai-server/handler/ai_test.go`](../../thing-connect/ai-server/handler/ai_test.go) · `TestGetAIToken_Success`<br>[`thing-connect/tests/call_integration_test.go`](../../thing-connect/tests/call_integration_test.go) · `TestCall_DuplicateRequestReturnsBusyWithExistingRoom` |
| REQ-ADMIN-01 | [TC-SRV-ADMIN-005](test-cases/ADMIN.md#tc-srv-admin-005) | 已自动化 | [`thing-connect/admin/admin-web/src/pages/overview/report.test.ts`](../../thing-connect/admin/admin-web/src/pages/overview/report.test.ts) · `natural weeks use Beijing midnight and ISO week years`<br>[`thing-connect/admin/admin-web/tests/overview.browser.cjs`](../../thing-connect/admin/admin-web/tests/overview.browser.cjs) · `PASS overview interactions` |
| REQ-ADMIN-01 | [TC-SRV-ADMIN-006](test-cases/ADMIN.md#tc-srv-admin-006) | 已自动化 | [`thing-connect/admin/admin-server/main_test.go`](../../thing-connect/admin/admin-server/main_test.go) · `TestExternalDataFallback`、`TestOptionalGeoFiles`、`TestGeoEncodingAndReplacement`<br>[`thing-connect/admin/admin-web/tests/overview.browser.cjs`](../../thing-connect/admin/admin-web/tests/overview.browser.cjs) · `abstract-canvas.png`、`city-canvas.png`、`city-mobile.png` |

## 发布验证

| 需求 | 用例 | 状态 | 断言位置或待验行为 |
|---|---|---|---|
| REQ-REL-01 | [TC-SRV-REL-001](test-cases/REL.md#tc-srv-rel-001) | 已自动化 | [`docs/testing/release-version.sh`](release-version.sh) · `BASH_REMATCH`（本地） |
| REQ-REL-01 | [TC-SRV-REL-002](test-cases/REL.md#tc-srv-rel-002) | 已自动化 | [`docs/testing/release-gate.sh`](release-gate.sh) · `TC-SRV-REL-002` |
