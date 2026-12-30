# AI角色与对话

[断言及覆盖状态](../req-coverage.md) · [执行环境](../README.md)

| 用例 | 需求 | 层级 | 前置 | 步骤 | 预期 | 脚本 |
|---|---|---|---|---|---|---|
| <a id="tc-srv-ai-001"></a>TC-SRV-AI-001 | REQ-AI-01 | L1 | 预设、自建角色和访客 | 导出预设，导入副本，查看访客角色，保存后重开音色 | 预设只读，文件内容匹配，访客仅见当前名，模型音色保持 | [`taro-console.browser.cjs`](../../../thing-connect-client/tests/taro-console.browser.cjs)<br>[`role-types.test.ts`](../../../thing-connect-client/tests/role-types.test.ts)<br>[`agent_test.go`](../../../thing-connect/ai-server/handler/agent_test.go) |
| <a id="tc-srv-ai-002"></a>TC-SRV-AI-002 | REQ-AI-01 | L1 | 自建角色与错误格式文件 | 试听、调整语速语调、导入错误格式后删除副本 | 试听使用所选参数，错误文件不覆盖角色，删除仅影响副本 | 无，待补齐 |
| <a id="tc-srv-ai-003"></a>TC-SRV-AI-003 | REQ-AI-02 | L1 | 模拟云资源和失败响应 | 重试关联文档，超额创建工具，删除插件时模拟云失败 | 不重复上传，超额被拒，云端未确认时保留索引 | [`knowledge-documents.test.ts`](../../../thing-connect-client/tests/knowledge-documents.test.ts)<br>[`agent_test.go`](../../../thing-connect/ai-server/handler/agent_test.go)<br>[`plugin_cloud_test.go`](../../../thing-connect/ai-server/handler/plugin_cloud_test.go) |
| <a id="tc-srv-ai-004"></a>TC-SRV-AI-004 | REQ-AI-03 | L0 | 一条模拟会话 | 进入历史，点击列表项并读取回答 | 详情带引用头，示例回答可见，两页均有 AI 提示，底 #EEF5FC、边 #CFE2F5、徽标底 #2563EB | [`taro-console.browser.cjs`](../../../thing-connect-client/tests/taro-console.browser.cjs) |
| <a id="tc-srv-ai-005"></a>TC-SRV-AI-005 | REQ-AI-03 | L1 | 模拟历史服务 | 请求列表、详情、删除并注入无权错误 | 正确传递标识和引用，拒绝映射为403 | [`conversations_test.go`](../../../thing-connect/ai-server/handler/conversations_test.go) |
| <a id="tc-srv-ai-006"></a>TC-SRV-AI-006 | REQ-AI-03 | L1 | 第二页仅一条会话 | 取消后确认删除，观察回退 | 取消无写，确认仅删除一次，回前页且声明文字 #2563EB | 无，待补齐 |
