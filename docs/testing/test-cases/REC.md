# AI识别

[断言及覆盖状态](../req-coverage.md) · [执行环境](../README.md)

| 用例 | 需求 | 层级 | 前置 | 步骤 | 预期 | 脚本 |
|---|---|---|---|---|---|---|
| <a id="tc-srv-rec-001"></a>TC-SRV-REC-001 | REQ-REC-01 | L1 | 声音、会议、识图与私有方案 | 重排、重复选择、提交9项，访客修改可见项 | 保留版本与顺序，重复及超限被拒，私有方案受保护 | [`recognition.test.ts`](../../../thing-connect-client/tests/recognition.test.ts)<br>[`device-workflows.test.ts`](../../../thing-connect-client/tests/device-workflows.test.ts)<br>[`shared-recognition.test.ts`](../../../thing-connect-client/tests/shared-recognition.test.ts)<br>[`recognition_sharing_test.go`](../../../thing-connect/internal/store/mysql/recognition_sharing_test.go) |
| <a id="tc-srv-rec-002"></a>TC-SRV-REC-002 | REQ-REC-01 | L1 | 两端同时读取同一配置版本 | 先后提交不同选择，后写端刷新 | 旧版本提交提示冲突，回读保留先写结果 | 无，待补齐 |
| <a id="tc-srv-rec-003"></a>TC-SRV-REC-003 | REQ-REC-02 | L0 | 我的及一条模拟声音记录 | 打开全部识别记录，再进入详情 | 列表和详情均显示 AI 来源及仅供参考说明，底 #EEF5FC、边 #CFE2F5、徽标底 #2563EB | [`taro-console.browser.cjs`](../../../thing-connect-client/tests/taro-console.browser.cjs) |
| <a id="tc-srv-rec-004"></a>TC-SRV-REC-004 | REQ-REC-02 | L1 | 模拟识别提供方与测试字体 | 切换管线条件，读取逐字稿和原声链接，导出，检查图库键 | 时长过滤限会议，签名链接区分下载与播放，字体存在时 PDF 文件头正确，图片键稳定 | [`recognition.test.ts`](../../../thing-connect-client/tests/recognition.test.ts)<br>[`recognition_unified_integration_test.go`](../../../thing-connect/internal/store/mysql/recognition_unified_integration_test.go)<br>[`recognition_image_integration_test.go`](../../../thing-connect/internal/store/mysql/recognition_image_integration_test.go) |
| <a id="tc-srv-rec-005"></a>TC-SRV-REC-005 | REQ-REC-02 | L1 | 三类记录和可播放模拟媒体 | 切换管线，点原声、图库及导出 | 选中底 #EBF5EF、边 #B7E1C9，图音对应记录，PDF 可打开，声明正文 #1E3A5F | 无，待补齐 |
