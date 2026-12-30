# 发布验证

[断言及覆盖状态](../req-coverage.md) · [执行环境](../README.md)

| 用例 | 需求 | 层级 | 前置 | 步骤 | 预期 | 脚本 |
|---|---|---|---|---|---|---|
| <a id="tc-srv-rel-001"></a>TC-SRV-REL-001 | REQ-REL-01 | L0 | 本地发布工作流 | 读取版本规则，输入正式版、候选版、缺段、含路径值及128和129字符版本 | 合法样例最长128字符，超长拒绝，次版本捕获正确，全程离线 | [`release-version.sh`](../release-version.sh) |
| <a id="tc-srv-rel-002"></a>TC-SRV-REL-002 | REQ-REL-01 | L1 | Bash、jq、Ruby 和离线 GitHub 元数据样本 | 依次模拟仅标签、草稿、异提交、CI失败和匹配正式发布 | 前四种拒绝推送。轻量或附注标签须指向构建提交，版本和镜像名匹配，最近完成的 CI、`test` 和 `mini-program` 均成功。并行运行中的标签 CI 不影响已有绿灯 | [`release-gate.sh`](../release-gate.sh) |
