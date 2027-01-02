# Security Policy

## Supported versions

安全修复面向最新公开版本和主分支。部署者应及时升级，并在升级前备份数据库和配置。

## Reporting a vulnerability

请使用 GitHub 仓库的 Private vulnerability reporting / Security Advisory 私下报告安全问题。不要在公开 Issue 中披露可利用细节、真实密钥、用户数据或设备凭证。

报告中请包含受影响版本、组件、复现条件、潜在影响和建议缓解方式。维护者确认问题前，不要对不属于你的线上系统进行测试。

## Deployment baseline

- 所有公网流量使用 HTTPS，MQTT 使用 TLS。
- MySQL、Redis、MQTT 和 `/v1/internal/*` 仅限受信内网访问。内部配置接口可返回明文凭据，禁止通过公网代理转发。
- 七个业务服务共享业务 JWT 密钥，Admin 使用独立 JWT 密钥；所有公开占位值必须替换。
- `trusted_proxies` 只填写实际反向代理地址。
- Admin 的 `security.config_encryption_key` 保护管理员 TOTP 和 3 项只写动态凭据。另有 12 项动态凭据以明文 JSON 存储在 MySQL，详见[字段清单与查看权限](thing-connect/admin/admin-server/README.md#动态凭据存储与查看权限)。
- MySQL 使用独立的应用运行账号，只授予目标库所需的最小 DML 权限。DDL 使用独立迁移账号。Admin RBAC 按职责最小授权，定期复核可查看凭据原值的角色及继承权限。
- 加密宿主机磁盘或数据卷，限制数据库、配置目录和备份的访问。含凭据的独立配置文件权限设为 `0600`，容器挂载遵循 [Docker 部署说明](deploy/docker/README.md)。加密备份数据库和配置，将密钥及其 ID 与数据库分开保管，定期演练[恢复](thing-connect/admin/admin-server/README.md#加密密钥与恢复)。
- 定期检查登录日志、操作日志、服务状态和依赖告警。
