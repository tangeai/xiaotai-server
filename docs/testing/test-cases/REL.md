# 发布验证

[断言及覆盖状态](../req-coverage.md) · [执行环境](../README.md)

| 用例 | 需求 | 层级 | 前置 | 步骤 | 预期 | 脚本 |
|---|---|---|---|---|---|---|
| <a id="tc-srv-rel-001"></a>TC-SRV-REL-001 | REQ-REL-01 | L0 | 本地发布工作流 | 抽取版本正则，输入正式版、候选版、缺段及含路径值 | 仅合法样例匹配，次版本捕获正确，全程离线 | [`release-version.sh`](../../../docs/testing/release-version.sh) |
| <a id="tc-srv-rel-002"></a>TC-SRV-REL-002 | REQ-REL-01 | L1 | 隔离 CI 与 Release 元数据样本 | 依次模拟仅标签、草稿、异提交、CI失败和匹配正式发布 | 前四种禁止 GHCR 推送，仅同提交绿灯正式版可发布，镜像名及版本与来源一致 | 无，待补齐 |
