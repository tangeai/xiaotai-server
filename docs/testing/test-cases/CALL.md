# 联系人与通话

[断言及覆盖状态](../req-coverage.md) · [执行环境](../README.md)

| 用例 | 需求 | 层级 | 前置 | 步骤 | 预期 | 脚本 |
|---|---|---|---|---|---|---|
| <a id="tc-srv-call-001"></a>TC-SRV-CALL-001 | REQ-CALL-01 | L1 | 两台同账号和一台外部测试设备 | 自动关联，跨账号申请审批，编辑备注，搜索后删除 | 同账号自动出现，只有授权方能审批，搜索与分类取交集，自动关系不可删 | [`call_integration_test.go`](../../../thing-connect/tests/call_integration_test.go)<br>[`contacts.test.ts`](../../../thing-connect-client/tests/contacts.test.ts) |
| <a id="tc-srv-call-002"></a>TC-SRV-CALL-002 | REQ-CALL-01 | L1 | 访客打开联系人 | 切换筛选，尝试备注、删除及直接提交修改 | 选中底 #EBF5EF、边 #B7E1C9，访客只读，服务端拒绝修改 | 无，待补齐 |
| <a id="tc-srv-call-003"></a>TC-SRV-CALL-003 | REQ-CALL-02 | L1 | 隔离房间与可控租约 | 建房，以6位房号和4位密码加入，连错再试，确认退出，推进空房时间 | 前导零保留，错密触发限流，退房携带版本，空房到期清理 | [`device-workflows.test.ts`](../../../thing-connect-client/tests/device-workflows.test.ts)<br>[`room_test.go`](../../../thing-connect/internal/store/mysql/room_test.go)<br>[`taro-console.browser.cjs`](../../../thing-connect-client/tests/taro-console.browser.cjs) |
| <a id="tc-srv-call-004"></a>TC-SRV-CALL-004 | REQ-CALL-03 | L1 | 测试微信身份、离线设备和H5 | 打开微信引导，伪造身份，模拟取消 | 引导图可解码，身份不符拒绝，取消消息到达测试 Broker | [`taro-console.browser.cjs`](../../../thing-connect-client/tests/taro-console.browser.cjs)<br>[`server_test.go`](../../../thing-connect/voip-server/handler/server_test.go)<br>[`voip_cleanup_integration_test.go`](../../../thing-connect/internal/mqttc/voip_cleanup_integration_test.go) |
| <a id="tc-srv-call-005"></a>TC-SRV-CALL-005 | REQ-CALL-03 | L2 | 测试微信原生 VoIP 授权和双端设备 | 拒绝再允许授权，双向呼叫接听及铃响中取消 | 拒绝不发起呼叫，接听双向可用，取消后双方退场 | 无，仅 L2 手工 |
| <a id="tc-srv-call-006"></a>TC-SRV-CALL-006 | REQ-CALL-02 | L1 | MySQL、Redis、可注入失败的 MQTT，设备分别上报视频、纯音频、仅连接校验或不上报 | 查设备和微信联系人，多目标呼叫并抢答，接听前后查房间，模拟通知失败重启补发及能力查询超时 | 仅设备按三态返回能力，来电与接听响应指向主叫，接听通知含建房类型与胜出方能力，房间按角色返回对端。重试消息 ID 一致，查询失败只省略能力 | [`profile_test.go`](../../../thing-connect/internal/deviceprofile/profile_test.go)<br>[`device_profile_test.go`](../../../thing-connect/internal/store/mysql/device_profile_test.go)<br>[`call_notifications_test.go`](../../../thing-connect/internal/mqttc/call_notifications_test.go)<br>[`call_profiles_test.go`](../../../thing-connect/call-server/handler/call_profiles_test.go)<br>[`call_integration_test.go`](../../../thing-connect/tests/call_integration_test.go) |
