# 管理后台

[断言及覆盖状态](../req-coverage.md) · [执行环境](../README.md)

| 用例 | 需求 | 层级 | 前置 | 步骤 | 预期 | 脚本 |
|---|---|---|---|---|---|---|
| <a id="tc-srv-admin-001"></a>TC-SRV-ADMIN-001 | REQ-ADMIN-01 | L0 | 模拟后台会话和禁用角色 | 并发返回401、刷新失败，解析角色继承 | 仅一次刷新，失败清会话，禁用角色与循环不继续继承 | [`api-client.test.ts`](../../../thing-connect/admin/admin-web/src/api-client.test.ts)<br>[`hierarchy.test.ts`](../../../thing-connect/admin/admin-web/src/pages/access/hierarchy.test.ts) |
| <a id="tc-srv-admin-002"></a>TC-SRV-ADMIN-002 | REQ-ADMIN-01 | L1 | 安装表单、受限管理员、绑定设备 | 测试首次安装表单、角色撤权、重放动态码、强解绑后查审计 | 安装按目录展示，撤权生效，重放被拒，解绑和审计共同落库，无权页面零业务请求 | [`setup.test.ts`](../../../thing-connect/admin/admin-web/src/setup.test.ts)<br>[`pages.browser.cjs`](../../../thing-connect/admin/admin-web/tests/pages.browser.cjs)<br>[`rbac_authorization_integration_test.go`](../../../thing-connect/internal/admin/rbac_authorization_integration_test.go)<br>[`crypto_test.go`](../../../thing-connect/internal/admin/crypto_test.go)<br>[`device_commands_integration_test.go`](../../../thing-connect/internal/store/mysql/admin/device_commands_integration_test.go) |
| <a id="tc-srv-admin-003"></a>TC-SRV-ADMIN-003 | REQ-ADMIN-01 | L1 | 受限管理员和高危操作确认页 | 取消强解绑，再尝试越权修改用户、设备池及绑定 | 取消无写，越权请求拒绝，原数据不变 | 无，待补齐 |
