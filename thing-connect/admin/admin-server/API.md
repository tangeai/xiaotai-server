# Admin API Reference

Admin API 默认前缀为 `/v1/admin`，响应使用统一结构：

```json
{"code":200,"msg":"ok","data":{}}
```

## 首次安装 API

首次安装接口使用独立前缀 `/v1/setup`，只在部署目录具有显式 `first-run.allowed` 或存在未完成安装状态时工作。除状态查询外，请求必须携带启动时生成的一次性令牌：

```http
X-Setup-Token: <one-time-setup-token>
Content-Type: application/json
```

| 方法 | 路径 | 说明 |
|---|---|---|
| GET | `/v1/setup/status` | 读取 `fresh/recovery/installed/normal` 模式和脱敏进度 |
| POST | `/v1/setup/preview` | 测试 MySQL 和 Redis，并只读生成数据库计划 |
| POST | `/v1/setup/execute` | 携带 `draft` 和 `plan_digest` 执行 Admin 安装或对账本机同一未完成任务 |

`preview` 不执行建库、建表、配置写入或进程控制。首次安装只接受不存在或完全无表的专用数据库。其他已有表的数据库经只读识别后返回 `409`，不会建表、迁移、补数据、清空或覆盖。

只有数据库安装标记、本地 journal 和目标库名中的操作标识全部一致时，才允许恢复本机同一未完成任务。

`draft.database` 必须同时提供迁移账号和运行账号的用户名、密码，允许两者使用同一账号。生产环境建议使用独立的 DML 运行账号。迁移账号只用于初始化不存在或无表的专用库。`preview` 在不选择目标数据库、不执行写入的情况下验证运行账号能否登录；安装阶段等表结构就绪后，再用零行语句验证 DML 权限。

运行账号会写入生成的服务配置。安装器生成七个业务服务的基础配置，但不启动任何业务服务。`draft.optional_services` 和 `draft.mqtt` 只为旧客户端保留解码兼容，服务端会忽略其值。密码字段都是只写输入，不会出现在计划或状态响应中。

`GET /v1/setup/status` 的 `available_services[]` 来自服务清单，包含 `name`、`display_name`、`business`、`required` 和 `uses_mqtt`。页面将业务服务标记为“安装后配置”。

恢复状态中的 `can_resume=true` 表示 Admin 配置和数据库安装状态可以完成对账，不表示业务服务已就绪，也不会触发进程控制。

首次安装、创建管理员和修改管理员密码使用同一密码策略：按 Unicode 字符计数至少 8 位，并同时包含 ASCII 大写字母、小写字母和数字；中文和特殊字符可以作为其余字符使用。

Redis 或 MySQL 连接预检失败时返回 `503`，`msg` 只标识失败依赖和检查方向，不包含上游原始错误、内网地址、账号或密码；脱敏后的详细原因只写入 Admin 服务日志，日志不记录安装请求体。迁移账号连接失败使用诊断码 `MYSQL_UNAVAILABLE`；运行账号登录、来源授权或 DML 权限检查失败使用 `MYSQL_RUNTIME_ACCOUNT_INVALID`。MQTT 由安装完成后的服务器启动预检验证。

安装错误响应的 `data` 提供结构化诊断信息：`code` 是安装器诊断码，`message` 是页面主提示，`suggestions` 是可直接执行的处理建议。客户端仍按响应顶层的数值 `code` 判断 HTTP 业务结果，不按诊断文案分支。

例如：

```json
{
  "code": 503,
  "msg": "MySQL 连接检查失败",
  "data": {
    "code": "MYSQL_UNAVAILABLE",
    "message": "MySQL 连接检查失败",
    "suggestions": [
      "确认 MySQL 地址和端口可从安装服务器访问",
      "检查 TLS 模式、迁移账号密码，以及 MySQL 对安装服务器来源地址的授权"
    ]
  }
}
```

安装状态中的顶层 `problem` 使用相同结构。`services[]` 表示安装器为七个业务服务生成基础配置的进度，不表示它们已启动。原始进程输出和依赖错误不进入状态响应。

首次安装接口的响应设置 `Cache-Control: no-store`。安装令牌、数据库/Redis 密码、首个管理员密码和生成密钥不出现在状态响应中。安装完成后写接口返回 `410`；重新授权只能在服务器本地执行部署流程，普通配置错误不会重新开放这些接口。

常规管理接口使用 `Authorization: Bearer <access_token>`。登录、MFA 验证、TOTP 首次绑定、刷新和退出分别按下表传递凭证。刷新令牌保存在 HttpOnly Cookie `admin_refresh` 中；Admin Web 只在页面内存中保存短期访问令牌，页面重新加载时通过刷新 Cookie 恢复会话。

仅使用 Cookie 的刷新（`refresh`）与退出（`logout`）强制校验 `X-Admin-Request: 1`，以阻止跨站表单触发会话操作。列表接口通常接受 `page`、`page_size` 和页面对应的筛选参数。

## 认证

| 方法 | 路径 | 说明 |
|---|---|---|
| POST | `/v1/admin/auth/login` | 邮箱和密码登录；返回完整会话、MFA challenge 或首次绑定令牌 `mfa_setup_token` |
| POST | `/v1/admin/auth/mfa/verify` | 使用 TOTP 或恢复码完成 challenge |
| POST | `/v1/admin/auth/refresh` | 使用刷新 Cookie 换取访问令牌并轮换刷新令牌 |
| POST | `/v1/admin/auth/logout` | 注销当前刷新会话 |
| POST | `/v1/admin/me/mfa/totp/enroll` | 首次绑定使用 `Authorization: Bearer <mfa_setup_token>` 获取 TOTP 绑定信息 |
| POST | `/v1/admin/me/mfa/totp/confirm` | 沿用 enroll 的同一 `mfa_setup_token` 作为 Bearer，另提交 `{"code":"123456"}` 确认绑定并获取会话和恢复码 |
| GET | `/v1/admin/me` | 当前管理员信息 |
| PUT | `/v1/admin/me/password` | 修改当前管理员密码 |
| GET | `/v1/admin/permissions` | 当前管理员权限列表 `data.permissions` |
| GET | `/v1/admin/me/navigation` | 当前管理员可见菜单 |
| POST | `/v1/admin/me/mfa/recovery-codes/regenerate` | 重新生成恢复码 |

登录请求：

```json
{"email":"admin@example.com","password":"your-password"}
```

已绑定 TOTP 的管理员登录后，使用 `POST /v1/admin/auth/mfa/verify` 完成 MFA 验证：

```json
{"mfa_challenge_token":"...","code":"123456"}
```

也可提交 `recovery_code` 替代 `code`。访问令牌默认有效期 15 分钟，刷新令牌默认有效期 7 天，具体值由系统会话策略控制。

`PUT /v1/admin/me/password` 接受 `current_password` 和 `new_password`，不要求 MFA 验证码。成功后撤销当前账号全部会话，返回 `changed=true`、`reauthenticate=true`，客户端重新登录。

MFA 用于登录及首次绑定确认。登录后的管理写操作和恢复码重新生成不重复要求 MFA，权限检查、操作原因和审计要求保持适用；修改 MFA 策略仍需对应权限及 `current_password`。旧客户端附带的 `current_mfa_code`、`current_recovery_code` 不参与校验，也不消耗恢复码。

## 管理资源

| 接口 | 权限码 |
|---|---|
| `GET /v1/admin/overview/summary` | `dashboard.read` |
| `GET /v1/admin/overview/weekly` | `dashboard.read` |
| `GET /v1/admin/overview/geo` | `dashboard.read` |
| `GET /v1/admin/services/status` | `dashboard.read` |
| `GET /v1/admin/services/:service/status` | `service.status.read` |
| `GET /v1/admin/users` | `user.read` |
| `GET /v1/admin/sms-logs` | `sms_log.read` |
| `GET /v1/admin/users/:id` | `user.read` |
| `PUT /v1/admin/users/:id/status` | `user.status.write` |
| `PUT /v1/admin/users/:id/bind-quota` | `user.quota.write` |
| `POST /v1/admin/users/:id/password-reset-email` | `user.password_reset` |
| `GET /v1/admin/devices` | `device.read` |
| `GET /v1/admin/device-pool` | `device.read` |
| `GET /v1/admin/devices/:device_id` | `device.read` |
| `GET /v1/admin/devices/:device_id/bind-logs` | `device.read` |
| `POST /v1/admin/devices/:device_id/force-unbind` | `device.unbind` |
| `GET /v1/admin/roles` | `role.read` |
| `POST /v1/admin/roles` | `role.manage` |
| `PUT /v1/admin/roles/:id` | `role.manage` |
| `PUT /v1/admin/roles/:id/permissions` | `role.manage` |
| `GET /v1/admin/roles/:id/menus` | `role.read` |
| `PUT /v1/admin/roles/:id/menus` | `role.manage` |
| `GET /v1/admin/admin-users` | `admin.read` |
| `POST /v1/admin/admin-users` | `admin.write` |
| `PUT /v1/admin/admin-users/:id` | `admin.write` |
| `PUT /v1/admin/admin-users/:id/roles` | `admin.write` |
| `GET /v1/admin/admin-users/:id/sessions` | `admin.read` |
| `POST /v1/admin/admin-users/:id/sessions/revoke` | `admin.session.revoke` |
| `POST /v1/admin/admin-users/:id/mfa/reset` | `security.mfa.write` |
| `GET /v1/admin/menus` | `role.read` |
| `POST /v1/admin/menus` | `menu.manage` |
| `PUT /v1/admin/menus/:id` | `menu.manage` |
| `GET /v1/admin/dict-types` | `dictionary.read` |
| `POST /v1/admin/dict-types` | `dictionary.write` |
| `PUT /v1/admin/dict-types/:id` | `dictionary.write` |
| `GET /v1/admin/dict-types/:code/items` | `dictionary.read` |
| `POST /v1/admin/dict-types/:code/items` | `dictionary.write` |
| `PUT /v1/admin/dict-items/:id` | `dictionary.write` |
| `GET /v1/admin/dictionaries/:code` | `dictionary.read` |
| `GET /v1/admin/login-logs` | `login_log.read` |
| `GET /v1/admin/audit-logs` | `audit.read` |
| `GET /v1/admin/voip/shared-cancellations` | `voip.app.read` |
| `GET /v1/admin/voip/apps` | `voip.app.read` |
| `GET /v1/admin/voip/apps/:app_id` | `voip.app.read` |
| `GET /v1/admin/voip/apps/:app_id/devices` | `voip.app.read` |
| `GET /v1/admin/voip/devices/:device_id/profile` | `voip.profile.read` |
| `POST /v1/admin/device-pool/imports` | `device.import` |
| `GET /v1/admin/jobs` | `job.read` |
| `GET /v1/admin/jobs/:id` | `job.read` |
| `GET /v1/admin/jobs/:id/result` | `job.read` |
| `POST /v1/admin/jobs/:id/retry` | `job.retry` |

`PUT /v1/admin/users/:id/status` 在 `status=0` 时禁用账号并使相关分享失效。事务提交后，Admin 将名下设备和已领取分享的设备去重，按每批最多 200 台写入共享 Redis 队列，由 User 下发 [`watch_revoke`](../../device-h5-live.md#权限撤销与实时中断)（`account_disabled`）。接口成功表示状态变更已提交，设备可能尚未断流。

`GET /v1/admin/services/status` 返回 `services` 和最近五条 `recent_audits`。可选 `include_metrics=1`（默认）同时返回 `metrics`，复用概览汇总的 `user_count`、`bound_devices`、`available_pool`、`binds_24h`、`unbinds_24h`、`cleanup_pending`、`failed_admin_jobs` 七项指标。`include_metrics=0` 跳过汇总并省略 `metrics`。其他值或重复传参返回 HTTP 400、业务码 `40000`。

服务状态的 `instances[]` 可包含 `metrics` 整数映射。Device 实例提供 `presence_queued`、`presence_rejected_total`、`presence_write_failures_total`、`connection_pending`、`connection_oldest_pending_age_ms`、`connection_backlog_measured_at_ms`，分别表示内存队列长度、累计拒收数、累计投影失败数、待补写设备数、最老待写年龄（毫秒）和指标采样时间（Unix 毫秒）。

七个业务服务通过 `instances[].metrics` 上报[请求预算](../../deployment.md#请求预算)。本地写通道的 `request_write_active`、`request_write_limit` 表示当前并发数和上限。`request_write_rejected_total`、`request_write_completed_total`、`request_write_deadline_exceeded_total`、`request_write_duration_ms_total` 分别为进程累计满额拒绝次数、已结束请求数、超时次数和总耗时（毫秒）。已结束请求包括失败和超时，不含满额拒绝。

Device 的 `presence` 表示实时在线投影，`presence_connections` 表示上线 IP 补写。补写失败、缺少采样、采样超过 60 秒或最老待写超过 150 秒时，`presence_connections` 不健康，Device 的 `/health/ready` 返回 503。补写成功且新样本确认无超时积压时恢复。单独的补写异常不影响设备列表的在线判断，详见[在线覆盖条件](../../deployment.md#写入缓冲与-readiness)。

User 实例提供 `cleanup_pending`、`cleanup_oldest_pending_age_ms`、`cleanup_unknown_target`、`cleanup_backlog_measured_at_ms`，分别表示解绑清理待处理任务数、最老任务等待时长（毫秒，自首次入队起）、未配置目标任务数和采样时间（Unix 毫秒）；最老任务超过 15 分钟或采样过期时 `cleanup_outbox` 依赖不健康，但不影响 User 的 `/health/ready`。另一个运行中的进程使用同一 `SERVICE_INSTANCE_ID` 时，两个实例的 `instance_id` 依赖都不健康，不影响 `/health/ready`。旧实例或其他服务可以省略该字段。

User 的 `instances[].metrics` 还包含以下观看撤权指标。

| 指标 | 含义 |
|---|---|
| `watch_revoke_pending`、`watch_revoke_oldest_pending_age_ms`、`watch_revoke_backlog_measured_at_ms` | 待发设备数、最老记录自首次入队起的等待毫秒数、采样时间（Unix 毫秒） |
| `watch_revoke_enqueued_total`、`watch_revoke_delivered_total`、`watch_revoke_expired_total` | Redis 共享累计入队、设备 ACK 确认、自然到期次数 |
| `watch_revoke_retry_total` | 未确认后重新排队次数（最后一次排期可能直接过期） |
| `watch_revoke_enqueue_failed_total`、`watch_revoke_publish_failed_total` | 本实例累计入队失败及 Broker 传输失败次数 |

`watch_revoke` 依赖每 15 秒采样。待发记录滞留超过 240 秒、缺少采样、采样超过 60 秒，或 5 分钟内 Redis 或 Broker 连续 3 次传输失败时显示不健康。积压消退、采样恢复且对应传输恢复成功或故障移出窗口后恢复健康。该探针不影响 `/health/ready`。设备离线导致的 ACK 超时及 180 秒自然到期不触发故障，`mqtt_ack_timeout_total` 也包含这些设备的 ACK 超时。

排查离线补发时，可对照 Redis 的 `watch_revoke:items`（按设备 ID 索引）、`watch_revoke:stats`（累计计数）和 `watch_revoke:delivered`（按送达毫秒时间排序，保留 1 小时，最多 10000 条）。送达记录包含 `device_id`、`reason`、`revoked_at`（Unix 秒）、`first_enqueued_ms`、`delivered_ms`、`attempts`（含成功当次）。

`GET /v1/admin/services/:service/status` 在实例状态外返回 `configuration_ready`、`required_configurations[]`、`start_command` 和 `restart_command`。`required_configurations[]` 列出未发布或无效的启动阻断项。命令仅用于管理员复制到部署服务器执行，Admin 不执行主机进程控制。

写操作由权限码控制。超级管理员默认拥有 [permissions.go](../../internal/admin/permissions.go) 中列出的全部权限，其他角色按后台配置授权。

`GET /v1/admin/roles` 同时返回 `registered_permissions` 兼容权限码列表和 `permission_definitions` 元数据。元数据包含稳定的 `code`、面向管理员的中文 `name`、`group` 与 `description`；自定义后台可以直接按该元数据分组展示，不需要自行维护权限码文案。

`GET /v1/admin/users` 和 `GET /v1/admin/users/:id` 的用户对象包含 `registration_ip`、`last_login_ip` 和可选的 `last_login_at`。注册 IP 只在创建账号时记录；最近登录字段只在成功登录时更新。已有账号的未知 IP 返回空字符串，未知时间省略。来源地址由 HTTP 可信代理配置决定，不接受请求体自报 IP。

`GET /v1/admin/devices` 和 `GET /v1/admin/devices/:device_id` 的设备对象包含 `last_online_ip` 和可选的 `last_online_at`，表示最近观测到的正式 MQTT 连接来源和时间，来自 Broker 连接事件并异步持久化。未收到有效 IP 时返回空字符串，未知时间省略；离线后保留最近记录。这两个字段不表示当前在线状态，也不是心跳时间。

上述用户对象可带 `registration_ip_location`、`last_login_ip_location`，设备对象可带 `last_online_ip_location`（用户详情中的设备同样适用）。原始 IP 为空时省略对应归属地对象。归属地对象包含 `status`，以及可选的中文 `country`、`province`、`city`、`region`、`isp`；`region` 为优先展示的完整地区，缺失时组合国家、省、市。`isp` 表示运营商或网络所属机构，不保证是终端接入运营商。

`status` 为 `found`（至少有一个中文归属字段）、`unknown`（无匹配）、`unavailable`（库不可用）、`loopback`、`private`、`reserved`、`invalid` 或 `empty`。部分地区或运营商未知时字段省略，客户端不得自行推断。查询使用服务器离线库，不修改原始 IP 或历史时间；归属地随库版本变化，不代表设备的精确物理位置。


`GET /v1/admin/devices`、`GET /v1/admin/devices/:device_id` 和 `GET /v1/admin/users/:id` 中的设备对象包含在线状态字段：

```json
{"online":true,"presence_known":true,"last_seen_at":"2026-08-20T12:30:45Z"}
```

Admin 按设备返回状态：

| `presence_known` | `online` | 含义 |
|---|---|---|
| `true` | `true` | Redis 中存在有效期内且值非空的 MQTT 在线记录 |
| `true` | `false` | 在线记录缺失或值为空，且 Device 的在线状态消费覆盖有效 |
| `false` | `false` | 状态未知。Redis 读取失败，或在消费覆盖不足时发现在线记录缺失或值为空 |

设备心跳或 Broker 连接事件会刷新在线记录。无法确认连接代次的断开事件不直接删除记录，设备离线可能需要等待最后一次有效观测后的 150 秒 TTL 到期。在线设备的 `last_seen_at` 可能为空；设备产生下一次心跳后会写入最近观测时间。消费覆盖的排查步骤见[部署指南](../../deployment.md#设备在线状态消费与升级验收)。

`GET /v1/admin/devices` 列表与设备详情可返回 `firmware_family`、`firmware_version` 和 `build_number`，来自最近的设备上报。

`GET /v1/admin/devices/:device_id` 还可返回设备上报的 `hardware.hw_rev`、`hardware.chip_model` 和 `hardware.board_model`。未上报这些字段的旧设备不返回对应字段。设备详情同时返回可选的 `profiles` 对象，包含已上报且通过校验的 `stream`（实时音视频）、`call`（设备通话）、`voip`（微信通话）能力字段；无可展示场景时省略。此字段沿用 `device.read` 权限，不依赖微信授权记录。敏感字段和未知场景不返回；VoIP 中的 `has_camera`、`has_screen`、`voip_room_type` 为根据上报值推导的能力。

用户和设备列表的排序规则如下：

| 接口 | 默认排序 | 可选排序 |
|---|---|---|
| `GET /v1/admin/users` | `created_at DESC, id DESC` | `sort_by=created_at`，`sort_order=asc\|desc` |
| `GET /v1/admin/devices` | 设备记录 ID 倒序 | `sort_by=active_time\|bind_time`，`sort_order=asc\|desc` |

所有排序都会追加同方向的 ID，保证结果稳定。注册时间、账号状态与注册时间组合、首次活跃时间和绑定时间均有对应索引。

用户列表和详情需要 `user.read`，响应带有 `Cache-Control: no-store`。用户对象包含 `email` 和可选的脱敏 `phone`。纯手机号账号的 `email` 是空字符串。`GET /v1/admin/users` 的 `keyword` 接受完整手机号。`POST /v1/admin/users/:id/password-reset-email` 对启用但没有邮箱的账号返回 HTTP 400、业务码 `40000`，用户可自行通过手机号找回密码。

关联设备可通过 `GET /v1/admin/devices`、`GET /v1/admin/device-pool` 和 `GET /v1/admin/voip/apps/:app_id/devices` 按精确用户 ID 查询。设备的用户邮箱字段为空且绑定用户 ID 大于零时，Admin Web 显示用户 ID。

强制解绑使用 `POST /v1/admin/devices/:device_id/force-unbind`，需要 `device.unbind` 权限。路径中的 `device_id` 为 1 至 64 个字符。请提交当前主人 ID、非空原因（最多 512 字符）和二次确认。

```json
{"expected_user_id":42,"reason":"主人申请解除绑定","confirm":true}
```

HTTP 200 的 `data` 包含 `device_id`、`unbound: true` 和 `cleanup_targets` 数组。目标由[用户服务](../../api-reference.md#post-v1internaldevicesforceunbind)决定，核心模式为 `[]`，全量模式为 `["ai","voip","call"]`。仅在用户服务明确确认成功后记录成功审计。

设备不存在返回 HTTP 404（`404`），已解绑或归属变更返回 HTTP 409（`409`）。参数无效或未确认返回 HTTP 400（`40000`）。下游超时、响应无效（如网关返回 HTML 404）或审计失败返回 HTTP 500（`50000`），绑定可能已解除，请先刷新设备并核对绑定日志。

页码分页使用 `OFFSET`。数据量较大时应限制深翻页，不要通过连续遍历高页码完成大批量导出或无限滚动。

`GET /v1/admin/device-pool` 只返回设备池元数据，不返回 `device_key`。`keyword` 可按设备 ID 或精确用户 ID 查询。支持 `state=available|allocated|released`：`available` 表示从未绑定且可分配，`allocated` 表示已分配，`released` 表示已解绑但按设备身份保留、不会重新分配。返回对象包含 `ever_bound`、当前归属、导入任务编号和导入文件名；初始化或外部写入的数据没有导入任务编号。

`GET /v1/admin/voip/apps/:app_id/devices` 分页返回指定微信小程序的授权设备，支持以下可选查询参数：

- `keyword`：匹配设备 ID、授权设备名称、微信 OpenID、设备型号、所属用户邮箱或精确用户 ID。
- `auth_status=active|invalid`：按有效或失效状态筛选。
- `profile_reported=true|false`：按设备是否上报 VoIP 属性筛选。

列表默认按授权记录 ID 倒序排列。筛选条件同时作用于 `items` 和 `total`，Admin Web 使用 `page_size=20` 分页查询，不会一次加载全部授权记录。

`GET /v1/admin/voip/devices/:device_id/profile` 通过 `profile` 和 `attributes` 返回 VoIP 属性，过滤旧固件上报的 `no_video`。设备已经上报时还可返回 `hardware`、`firmware_family`、`firmware_version` 与 `build_number`。

`GET /v1/admin/voip/shared-cancellations` 需要 `voip.app.read`。使用 `cause=revoked|guest_hangup` 筛选权限撤销或访客挂断，默认 `revoked`。使用 `page`、`page_size` 分页，返回 `items`、`total`、`page` 和 `page_size`。各行按开始等待时间倒序排列。

| 字段 | 含义 |
|---|---|
| `wx_app_id`、`room_id`、`device_id`、`cause` | 微信应用、房间、设备与取消原因 |
| `state` | `waiting_online`、`presence_unknown`、`guarded`、`publish_failed`、`dispatching`、`unverified`、`confirmed` 或 `closed` |
| `dispatches` | 常规投递收到 Broker 确认的次数，最多 3 |
| `pending_since`、`last_online_at`、`unlinked_ack_at`、`unverified_at` | 首次等待、最后可信连接、最近未关联的设备 MQTT 应答、进入待核实的时间 |
| `ended_at`、`tracking_closed_at` | 设备结束回执到达时间与调度结束跟踪时间。迟到回执可使两个字段同时存在，此时状态为 `confirmed` |
| `past_receipt` | 进入待核实且设备在最近 30 天内曾回执，用于排查 |

时间字段使用 RFC 3339。可选时间没有对应证据时返回 `null`。

登录日志和操作日志保留稳定的英文动作码用于筛选与二次开发。`GET /v1/admin/login-logs` 的每条记录包含登录时提交的 `email`；`GET /v1/admin/audit-logs` 的每条记录包含 `admin_user_id` 和当前可查询到的 `email`，账号不存在或已离线清理时 `email` 为空。

`GET /v1/admin/sms-logs` 需要 `sms_log.read` 权限。传入 `date=YYYY-MM-DD` 选择北京时间的查询日期，缺省为当天。支持 `page`、`page_size`，结果按请求时间和记录 ID 从新到旧排列。响应的 `items` 包含 `id`、Unix 毫秒时间 `requested_at_ms`、脱敏号码 `phone_mask`、用途 `purpose`（`registration` 或 `password_reset`）、`status` 和原因码 `reason`。非法日期返回 HTTP 400 + `40000`。

| 状态 | 含义 |
|---|---|
| `not_sent` | 账号条件或内部处理未达到供应商提交条件 |
| `rejected` | 阿里云明确拒绝提交 |
| `accepted` | 阿里云确认受理，运营商送达情况请在阿里云查询 |
| `unconfirmed` | 流程尚未完成，或提交结果无法确认 |

| 常见原因码 | 含义 |
|---|---|
| `provider_permission_denied` | 阿里云明确拒绝发送权限 |
| `provider_auth_invalid` | 阿里云拒绝凭据或请求签名 |
| `queue_stopped` | 服务停机时任务仍在本机队列，未提交 |
| `processing_expired` | 处理记录超时，无法确认是否提交 |
| `submission_unconfirmed` | 请求已尝试，供应商提交结果未知 |
| `code_unavailable` | 供应商确认受理，用户服务未能确认验证码写入 |

## 数据概览

三个 GET 接口均要求 `dashboard.read`。默认 `refresh=0`，优先读 Redis 共享缓存，Redis 异常时回退到实例内缓存。同一实例对相同参数的并发查询共享结果。日期格式为 `YYYY-MM-DD`，按北京时间计算，起止日均计入，最多 366 天。非法参数、缺少配对日期或起止反转返回 HTTP 400、业务码 `40000`。

传 `refresh=1` 请求刷新。每个统计范围共享 10 秒冷却，冷却内优先返回现有结果，成功时返回 HTTP 200 和 `X-Overview-Cache: cooldown`。普通读取不占刷新额度。三个接口按管理员合计每 10 秒固定窗口允许 15 次刷新请求，超过返回 HTTP 429、业务码 `429`。查询失败且无有效结果时缓存失败状态 5 秒，期间返回脱敏 HTTP 500。

比率按小数返回，分母为零时返回 `null`。分布数组按数量降序、同量按名称升序，元素含 `name`、`count`、`share`，占比分母为对应对象总数。各项返回全量分布，客户端可截取前 N 项。

### 经营与硬件概览

`GET /v1/admin/overview/summary` 缓存 30 秒。`as_of` 为统计时刻，周指标从本周一零点算起，除 `activity` 外的 24 小时和 7 日指标采用滚动窗口。

| 字段 | 含义 |
|---|---|
| `user_total`、`bound_users`、`conversion_rate`、`devices_per_bound_user`、`new_users` | 用户总数、持设备用户、持设备用户占比、每位持设备用户的平均设备数、本周注册量 |
| `bound_total`、`weekly_binds`、`weekly_unbinds`、`weekly_net`、`weekly_unbind_rate` | 在绑设备总数、绑定次数、解绑次数、绑定减解绑、解绑次数除以在绑总数与解绑次数之和 |
| `online_devices`、`online_known`、`online_rate` | 在绑设备在线数、在线状态是否可信、在线占比。Redis 或在线观测覆盖不足时 `online_known=false`，忽略数量，在线率为 `null` |
| `active_devices_7d`、`active_rate_7d`、`login_users_7d` | 最近 7 日连接过的在绑设备数、占全部在绑设备比例、最近 7 日登录用户数 |
| `pulse` | `available_pool` 可分配设备，`binds_24h`、`unbinds_24h` 为绑定、解绑次数，`voip_authorized` 为有有效授权的在绑设备数，`cleanup_pending` 为待清理任务，`failed_admin_jobs` 为异常管理任务 |
| `activity` | `dau_devices`、`dau_users`、`login_users_1d` 分别为今日活跃正式设备、活跃用户和登录用户的估算去重数。`wau_devices`、`wau_users`、`login_users_7d` 为对应的近七个自然日（含今天）估算去重数。Redis 读取失败、超时或未配置活跃数据源时六项均为 `null`，汇总仍返回 HTTP 200 |
| `pulse.active_shares` | 统计时刻已领取且设备、所有者和绑定代次仍匹配的共享关系数 |
| `pulse.push_delivery_rate_7d` | 近 7 日推送 accepted 数除以 accepted、failed、expired、unknown、unsubscribed 总数 |
| `pulse.sms_acceptance_rate_7d` | 近 7 日短信 accepted 数除以 accepted、rejected、unconfirmed 总数 |
| `hardware` | `firmware_versions`、`chip_models`、`board_models` 分别为在绑设备的固件、芯片、板型分布，设备档案的板型、芯片、固件版本和系列遇到空值或去除两端空格后等于 `null`（忽略大小写）时使用后备资料，缺少资料归入“未上报” |
| `hardware.ota` | `latest`、`latest_rate` 为版本与构建号均匹配同板型、芯片和固件系列最近公开发布版本的设备数及占比。优先匹配硬件修订号，无对应发布时取通用版本。`in_progress` 为下载、校验或重启中，`failed` 含失败和回滚 |

### 周报

`GET /v1/admin/overview/weekly` 缓存 60 秒。可同时指定 `start_date`、`end_date`，默认从七周前的周一到今天。`weeks` 按周一至周日升序，`start_date`、`end_date` 为实际范围，非完整周标记 `truncated=true`。

- `new_users` 为新增用户，`new_users_wow` 为相对上行的增幅，首行与前一完整自然周比较。
- `weekly_binds`、`weekly_unbinds` 为区间内操作次数，`cumulative_bound_devices` 为该行结束日在绑设备存量。
- `board_models` 取该行结束日的板型分布。历史回填或实时重算使用计算时可用的板型资料。优先设备档案，再取 OTA 上报，缺失时取 OTA 目标版本关联的开发板或目标版本记录的板型。已登记型号使用资料库标准名称，其他型号统一大写。
- `push_accepted`、`push_terminal_total` 为推送受理数、终态总数，缺少已封账快照时仅能回查含今天在内的最近七个北京自然日，周内任一日超出回查窗口且无有效归档计数时两项均为 `null`。`sms_accepted`、`sms_submitted_total` 为短信受理数、提交总数。状态范围与汇总中的相应比率一致。
- `wau_devices`、`wau_users` 取该行结束日快照中的近七个自然日活跃设备数和用户数，缺失为 `null`，截断周也取七日窗口。
- 新增用户、绑定与解绑、存量、板型、推送和短信优先取日快照。历史日期缺失或未封账时按区间从现存业务数据重算，孤立解绑不扣减存量，已清理的投递记录无法恢复。今日缺少快照或请求刷新时仅重算今日，历史快照仍可用。
- 每周和区间 `totals` 均含五项使用次数。`ai_recognition` 计已计费识别任务，`multi_intercom` 计创建的全部多人房间。`ai_talk` 计 60 秒缓存未命中且签发成功的凭证，`device_call` 计成功新建设备通话，`voip_call` 计主人和访客设备外呼成功及小程序来电下发成功，跳过外呼回调和重复回调。
- 后三项从启用计数起按日异步累计。`usage_since` 是三项中最早有记录的日期，无记录为 `null`。异常退出可能损失未刷盘次数，统计仅用于趋势分析。

#### 功能使用设备数

顶层 `features` 按 `sort_order` 升序提供 `key`、`label`、`unit`（台）、`category`、`subject_type`（`device`）、`source`、`sort_order` 和 `since`。每周 `device_usage` 和顶层 `device_usage_totals` 均以功能键映射到整数或 `null`。

| 功能键 | 设备计入条件 |
|---|---|
| `ai_talk`、`voip_call` | 对应凭证签发或呼叫计数涉及的设备 |
| `ai_recognition` | 有已计费识别任务，历史未回填或未封账时查询任务，已封账的零使用日计 0，今日刷新或缺快照时用实时任务替代今日明细 |
| `device_call` | 主叫或首次成功接听的被叫，未接振铃不计 |
| `multi_intercom` | 成功接入多人对讲 |
| `device_watch` | 成功打开实时查看 |
| `device_share_claim` | 成功领取共享 |

每个实际周区间和完整查询区间分别按设备 ID 精确去重。同设备跨日、跨周使用同一功能在区间总计中只算一台，不能累加日数或周数。设备日明细独立于活跃估算的 35 天保留窗口。

- `rollup_sql` 的识别功能支持全历史，`since=null`，无记录返回 0。
- 六个 `collector` 功能共用启用日 `since`。取最早设备采集明细日、今日刷新任务的最早统计日、core 42 迁移的北京日期三者中的最早可用值，均缺失时取今天。整段早于启用日返回 `null`，包含启用日或更晚日期时返回实际台数，无记录为 0。

### 地域分布

`GET /v1/admin/overview/geo` 缓存 120 秒。`scope=all` 默认统计全部用户及当前在绑设备。`scope=range` 须同时传 `start_date` 和 `end_date`，分别按用户注册时间、设备当前绑定时间筛选。用户取最近登录 IP，缺失时取注册 IP，设备取最近上线 IP。

全部范围优先取今日可用的全量地域快照。日期范围要求每天均有可用地域快照且历史日均已封账，按日累计新增用户和新绑设备的地域分布。快照缺失、地域库标记不可用或刷新包含今天的统计时，整个范围实时查询。仅刷新历史日期时可复用日快照。

顶层 `external_data` 反映当前实例，不参与统计缓存。两个对象的 `source` 为 `explicit`（单项指定）、`external_data`（指定统一根）、`default`、`legacy` 或 `none`。响应不包含物理目录。

- `ipdb` 提供 `available`（可定位）、`loaded_files`（已打开的库文件名数组）、`partial`（加载时发生错误）和 `source`。
- `geo` 提供 `available`（底图为大小合规的常规文件）、`has_meta`（有对应元数据文件）和底图的 `source`。客户端仍需校验内容。

`users`、`devices` 各含 `total`、`provinces`、`cities`、`overseas` 和 `coverage`。城市元素另含 `province`，仅能定位到省时不计入城市。直辖市和港澳使用同名城市。覆盖统计中的 `domestic`、`hmt`、`overseas`、`unknown_ip` 分别为大陆、港澳台、海外和无法定位的数量，合计等于总数。`ipdb_available` 反映生成该统计时的地域库状态，实时查询无可用地域库时为 `false`，全部计入未知。

### 概览地图静态资源

| 方法 | 路径 | 说明 |
|---|---|---|
| GET | `/admin/geo/china.json` | 外置地图 |
| GET | `/admin/geo/meta.json` | 可选来源与审图标注 |

两者均为公开静态文件，不使用业务响应封装或会话鉴权。成功返回 HTTP 200、`Content-Type: application/json; charset=utf-8`、`Cache-Control: no-cache`。两条路径均按 `Accept-Encoding` 协商 gzip（`gzip;q=0` 禁用），响应含 `Vary: Accept-Encoding` 和对应编码的 `ETag`。`If-None-Match` 命中时返回 304。单文件超过 20 MiB 返回 413。缺失文件、目录、文件符号链接及目录下其他路径返回 HTTP 404，不返回单页应用。格式和运维约束见[数据概览离线地图](README.md#数据概览离线地图)。

## 动态配置

### 阿里云短信服务

配置键为 `user-server/sms.aliyun`，使用全局作用域，运行时生效。`value` 包含 `enabled`、`sign_name`、`registration_template`、`reset_template` 和 `code_parameter`。发布时校验已启用的网易易盾配置，以及短信签名、模板和凭据的完整性。停用网易易盾或切换人机验证服务前，先发布停用短信的配置。

写入或轮换凭据时，`secrets` 一并提供 `access_key_id` 和 `access_key_secret`，需要 `config.secret.write` 权限。省略 `secrets` 可保留已保存的凭据。管理端的列表、详情和保存响应只返回 `secret_configured`，凭据保存在加密字段中。

### 开发板目录

开发板管理页面使用独立接口编辑官网 `/boards` 的目录内容。每条开发板资料单独存储和修改。读接口需要 `board.read` 权限，写接口需要 `board.write` 权限。所有接口均使用管理员访问令牌，完整路径带 `/v1/admin` 前缀。

| 方法 | 路径 | 权限码 | 说明 |
|---|---|---|---|
| GET | `/v1/admin/boards` | `board.read` | 读取全部草稿、已上架和已下架条目 |
| POST | `/v1/admin/boards/images` | `board.write` | 上传一张开发板产品图片 |
| POST | `/v1/admin/boards` | `board.write` | 新增开发板；服务端生成 ID，初始状态固定为草稿 |
| PUT | `/v1/admin/boards/:id` | `board.write` | 修改一条开发板资料，不改变上架状态 |
| PUT | `/v1/admin/boards/:id/status` | `board.write` | 上架或下架一条开发板 |
| DELETE | `/v1/admin/boards/:id` | `board.write` | 删除一条开发板资料 |

`GET /v1/admin/boards` 无请求参数。成功为 HTTP 200：

```json
{
  "code": 200,
  "msg": "ok",
  "data": {
    "items": []
  }
}
```

新增和编辑请求分别使用 `POST /v1/admin/boards` 和 `PUT /v1/admin/boards/:id`：

```json
{
  "board": {
    "vendor": "示例厂商",
    "name": "音视频开发板",
    "model": "BOARD-S3-01",
    "chip": "ESP32-S3",
    "summary": "适合体验实时音视频和多人对讲。",
    "capabilities": ["实时音视频", "多人对讲"],
    "adaptation_status": "ready",
    "image_url": "https://cdn.example.com/board.webp",
    "detail_slug": "board-s3-01",
    "sort_order": 10,
    "publish_status": "draft"
  },
  "expected_revision": 2,
  "reason": "更新固件资料"
}
```

| 字段 | 类型 | 必填 | 说明 |
|---|---|:---:|---|
| `board` | object | 是 | 开发板资料；字段见 [API Reference 的开发板返回字段](../../api-reference.md#get-v1boards) |
| `expected_revision` | integer | 编辑时是 | GET 返回的该条目 `revision`；新增时省略 |
| `reason` | string | 是 | 操作说明，写入审计记录 |

后台列表的每条记录除公开字段外还包含 `revision`、`created_by` 和 `updated_by`。`revision` 用于并发修改校验，后两个字段分别是创建管理员和最后修改管理员的数字 ID。

新增接口忽略请求中的 ID、版本和上架状态，返回服务端生成的记录并固定为 `draft`。编辑接口从路径读取 ID，仅修改资料字段。

上架或下架请求为 `{"status":"published","expected_revision":2,"reason":"资料验证完成"}`，`status` 只接受 `published` 或 `offline`。详情标识在首次发布后固定。下架保留最后公开的详情；重新上架使用同一地址。删除请求为 `{"expected_revision":2,"reason":"型号停止维护"}`。每次成功修改后 `revision` 加 1；旧版本请求返回冲突，客户端应刷新列表后重新操作。

产品图片可以使用 HTTPS 地址，也可以先调用 `POST /v1/admin/boards/images` 上传。购买、仓库、固件、在线烧录、烧录指南和视频地址只接受 HTTPS。

`web_flasher_url` 是该型号的在线烧录工具地址，`flashing_guide_url` 是该型号的操作指南。编辑时省略 `web_flasher_url` 会保留原值，传空字符串可移除在线烧录入口。

`detail_slug` 只允许小写字母、数字和连字符，且目录内唯一；`model` 在数据库中忽略大小写唯一。最多允许 100 条记录同时处于 `published` 状态。

图片上传请求使用 `multipart/form-data`，文件字段名为 `file`。支持 JPG、PNG 和 WebP，单张不超过 5 MB。服务端按图片内容生成稳定文件名，相同内容重复上传返回相同地址。

```http
POST /v1/admin/boards/images
Authorization: Bearer <access_token>
Content-Type: multipart/form-data; boundary=...
```

成功为 HTTP 200：

```json
{
  "code": 200,
  "msg": "ok",
  "data": {
    "url": "/v1/board-images/4f8ca9134f8ca9134f8ca9134f8ca9134f8ca9134f8ca9134f8ca9134f8ca913.webp",
    "size": 248310,
    "type": "image/webp"
  }
}
```

| 返回字段 | 类型 | 说明 |
|---|---|---|
| `data.url` | string | 可直接保存到开发板 `image_url` 的站内图片地址 |
| `data.size` | integer | 图片字节数 |
| `data.type` | string | 检测到的 MIME 类型：`image/jpeg`、`image/png` 或 `image/webp` |

文件缺失、格式不支持或超过大小限制时返回 HTTP 400 + `40000`；文件存储失败返回 HTTP 500 + `50000`。图片保存在部署根目录的 `var/board-images`，发布更新不会覆盖。删除或替换开发板资料不会立即删除旧图片，以免影响仍引用相同图片的其他条目。

成功响应返回更新后的单条开发板；删除成功为 `{"code":200,"msg":"ok"}`。参数错误返回 HTTP 400 + `40000`；记录不存在返回 HTTP 404 + `40400`；型号或详情地址重复、版本冲突、上架数量达到上限时返回 HTTP 409 + `40901`；无权限返回 HTTP 403 + `40300`；存储或官网生成失败返回 HTTP 500 + `50000`。提示资料已保存时，刷新后台查看记录，官网会自动重试生成。新增、编辑、上下架和删除与操作审计在同一数据库事务提交。

### 配置读写与在线测试

指定 `voip-server` 命名空间读取时需要 `voip.app.read`，其他读取（包括未指定命名空间的全量列表）使用 `config.read`。验证、测试和发布 `voip-server/wechat.apps` 需要 `voip.app.write`，其余写入使用 `config.write`。纯校验仅需对应的配置写权限。在线测试或发布时提交 `secrets` 还需 `config.secret.write`，其中 `voip-server/wechat.apps` 仅需 `voip.app.write`。发布 `system/mfa.policy` 还需 `security.mfa.write` 和当前密码 `current_password`。

| 方法 | 路径 | 权限码 | 说明 |
|---|---|---|---|
| GET | `/v1/admin/config-definitions` | `config.read` / `voip.app.read` | 获取配置定义、类型、范围和密钥字段元数据 |
| GET | `/v1/admin/configs` | `config.read` / `voip.app.read` | 按命名空间和范围查询有效配置；未发布项返回注册表默认值 |
| GET | `/v1/admin/configs/:namespace/:config_key` | `config.read` / `voip.app.read` | 读取配置及修订号 |
| POST | `/v1/admin/configs/:namespace/:config_key/validate` | `config.write` / `voip.app.write` | 只验证，不发布 |
| POST | `/v1/admin/configs/:namespace/:config_key/test` | `config.write` / `voip.app.write` | 使用待发布值测试连接、存储或发送测试邮件，不发布配置 |
| PUT | `/v1/admin/configs/:namespace/:config_key` | `config.write` / `voip.app.write` | 发布配置；需要提交当前修订号以避免并发覆盖，非空 `test_kind` 对应的检查在写入前自动执行 |

配置定义中的 `name`、`group`、`description`、`default`、`required`、`blocking`、`test_kind`、`reload`、`secret_paths` 和 `fields` 用于生成管理表单。

- `required` 表示必须发布可运行值。
- `blocking` 表示缺失配置会阻塞定义中说明的业务能力。
- 非空 `test_kind` 表示表单提供对应类型的在线测试，发布接口也会自动执行同一测试；`mqtt` 检查网络、TLS 与账号认证，`ota_storage` 和 `recognition_storage` 分别测试固件和识别对象存储。
- 测试时填写 `reason`。在 `user-server` 下测试 `smtp` 或 `email.template.*` 时另填收件地址 `test_recipient`。前者使用待发布的 SMTP 配置，后者通过生效的 SMTP 配置发送待发布模板的测试邮件。邮件测试独立于 `test_kind`，发布时不自动发送。
- `reload=restart` 表示发布后需要重启目标服务，其他配置按服务实现热加载。

`fields` 是后端注册表提供的字段事实源。每项包含字段路径 `path`、中文名称 `label`、控件类型 `kind`，还可以包含 `description`、`options`、`secret`、`providers`、`required`、`required_when_enabled`、`blocking` 和 `min`。

`resource_refs` 控件编辑 `[{"id":"...","name":"..."}]` 结构，用于 AI 默认 MCP、设备插件和知识库资源。Admin Web 根据这些元数据生成输入控件和基础校验；只有使用自定义编辑器的复杂配置才维护独立页面。

Device、User、VoIP、Call、Recognition 的 `mqtt.connection` 支持连接测试：

- 测试使用请求中的 `value` 和可选 `secrets`；没有提交 `secrets` 时，沿用已发布密码。
- 测试只建立临时 MQTT 连接，不订阅、不发布消息、不写 Redis，也不发布配置项。
- 固定 ClientID 模式仍使用相同账号认证，但测试连接改用临时 ClientID，避免断开在线业务服务。
- 正式 ClientID 由服务器启动预检确认。

连接、TLS 或认证失败时返回 `503` 和可操作的中文提示。Broker 客户端原始错误及内网地址只写入受保护日志。

配置响应中的 `using_default=true` 表示数据库尚无发布记录，`value` 是当前有效的注册表默认值，`revision` 为 `0`。

配置列表和详情按项检查密钥权限。只写凭据和无权查看的凭据仅返回 `secret_configured` 状态。可查看且已配置的凭据在 `secrets` 中返回原值。保存响应不含 `secrets`。详见[动态凭据存储与查看权限](README.md#动态凭据存储与查看权限)。

系统只定义 `scope_type=global`。管理接口和内部读取接口都会拒绝 `instance` 等未注册范围。增加新的配置范围前，需要先在配置注册表定义其语义和生效目标。

<a id="send-limits"></a>

**用户验证码发送配置**

启用 `user-server/smtp` 需要已发布且启用的人机验证和对应完整凭据。启用 `sms.aliyun` 还要求服务商为网易易盾。停用人机验证前先停用两个渠道，切换到其他服务商前先停用短信。

`user-server/email.send_rate_limit` 与 `user-server/sms.send_rate_limit` 是全局、运行时生效的独立配置，无密钥。各上限独立判定，所有限制都允许时才计数。时长使用 Go 时长字符串（正整数毫秒精度），次数为正整数，最大 2147483647。拒绝未知字段、显式空值及无效数值。

| 字段 | 邮件默认值 | 短信默认值 | 作用 |
|---|---|---|---|
| `window` | `15m` | `15m` | 目标和 IP 的短窗口 |
| `max_per_email` 或 `max_per_phone` | 5 | 5 | 分别用于邮件或短信的单目标短窗上限 |
| `max_per_ip` | 20 | 20 | 单 IP 短窗上限 |
| `cooldown` | `60s` | `60s` | 单目标冷却 |
| `max_per_target_day` | 10 | 10 | 单目标 24 小时上限 |
| `max_per_ip_day` | 200 | 200 | 单 IP 24 小时上限 |
| `max_per_minute` | 30 | 20 | 全渠道每分钟上限 |
| `max_per_day` | 2000 | 1000 | 全渠道 24 小时上限 |

前三项必填，其余省略时按表取值。例如 `{"window":"24h","max_per_email":20,"max_per_ip":250}` 可直接加载，仍受默认单目标 10 次、单 IP 200 次的 24 小时上限约束。

`user-server/captcha` 的 `provider` 在 `yidun`、`geetest`、`aliyun` 和 `tencent` 之间切换。Provider 发生变化时，写请求必须同时提交新供应商要求的完整 `secrets`；服务端不会合并或复用旧供应商的密钥。Provider 不变时，留空的密钥字段继续保留原值。

`push-server/wechat.notifications` 作用域为 global，目标为 push-server，发布后运行时应用。公开值包含 `app_id`、`page`、`suggested_seconds`（0–86400）、`max_attempts`（1–10）和 `backlog_seconds`（1–86400）。`alarm` 为 AI 异常提醒配置，包含可选的自由文本标签字段名 `label_key` 以及 `enabled`、`template_id`、`time_key`、`device_key`、`hint_key`、`hint`、`location_key`、`location`。空字段名省略该字段；同一模板配置内字段名应唯一。密钥字段为 `secrets.app_secret`。变更 AppID 时，启用的提醒需要同时提供新密钥。首次发布前服务使用本地 YAML 回退值。

`push-server/event.delivery_policy` 为无密钥 global 配置，识别与推送服务运行时应用。`enabled` 控制来源，`event_ttl_seconds` 为 30–600 秒，`source_max_attempts` 为 1–10 次（含首次）。`source_capacity` 和 `delivery_capacity` 均为 32–1000000，`wechat_requests_per_second` 为 1–10000。已有任务沿用登记时的截止和次数上限。

## 内部读取接口

仅限服务间网络访问，请求必须携带 `X-Internal-Key`，禁止经公网代理转发。响应设置 `Cache-Control: no-store`。

| 方法 | 路径 | 说明 |
|---|---|---|
| GET | `/v1/internal/configs/:namespace/:config_key` | 查询示例 `?scope_type=global&scope_id=`。鉴权失败返回 HTTP 401（`code=401`）。拒绝读取 `system/ota.storage`，返回 HTTP 403（`code=40301`） |
| GET | `/v1/internal/ai-role-types` | AI 服务读取启用且已配置音色的条目，返回形状与角色类型列表相同。无效凭证返回 HTTP 403（`code=40301`） |

配置响应包含有效 `value`、明文 `secrets` 和 `revision`。数据库没有发布记录时返回注册表默认值和 `revision=0`。

## 兼容与安全约束

- 业务用户 JWT 与管理员 JWT 相互独立。
- 更新普通配置不改变现有用户会话。
- 修改管理员昵称、备注或角色显示名称不撤销登录会话；密码、邮箱、账号状态、角色成员、角色继承和权限变化会撤销受影响管理员会话。
- 更新 `jwt_secret` 会使所有使用该业务密钥的现有令牌失效。
- 密钥原值的返回范围见[配置读写与在线测试](#配置读写与在线测试)和[内部读取接口](#内部读取接口)。所有相关响应均禁止缓存。
- 管理员密码、MFA、角色、菜单、用户状态和设备解绑等操作写入审计日志。密码重置邮件返回 HTTP 202 时，命令及关联审计均已提交，可通过审计中的 `command_id` 核对投递。
- 角色或权限变更已保存、权限快照暂时无法加载时返回 HTTP 503。稍后刷新查看结果；服务重新读到已提交的策略后恢复受保护操作。

## AI识别

菜单「业务管理 → AI 识别」与「服务配置 → AI 识别」采用 2 + 2 页签结构，统一管理 `recognition-server` 的识别类型（声音检测 `audio_direct` / AI 会议纪要 `audio_asr_llm` / AI 识图 `image_batch_llm`）、服务连接、设备额度与统一识别记录。以下接口均使用管理员访问令牌和对应权限。

| 方法 | 路径 | 权限 | 用途 |
|---|---|---|---|
| GET | `/v1/admin/recognition/schemes` | `recognition.read` | 查询最近 200 个识别类型草稿、流水线、留存策略与发布状态 |
| POST | `/v1/admin/recognition/schemes` | `recognition.write` | 按 `pipeline` 保存草稿、发布不可变版本或启停 |
| GET | `/v1/admin/recognition/requests` | `recognition.read` | 服务端筛选与游标分页查询统一识别记录（每页 50 条）及 `recognition_call` 账本 |
| POST | `/v1/admin/recognition/requests/:id/reprocess` | `recognition.write` | 重新识别指定记录 |
| GET | `/v1/admin/recognition/requests/:id/media/:media_id/url` | `recognition.media.read` | 获取非 `owner_only` 识图记录的原图短期签名链接（`owner_only=true` 返回 `403/40300`；每次签发写入 `recognition.media.view` 审计日志，按管理员限流超限返回 `429`） |
| GET | `/v1/admin/devices/:device_id/recognition` | `device.read` | 查询设备选择、协商能力、月次数、月录音秒数与月识图张数用量 |
| PUT | `/v1/admin/devices/:device_id/recognition` | `device.recognition.write` | 调整设备许可、`monthly_limit`、`monthly_audio_seconds` 与 `monthly_image_limit` |

### 识别类型管理（`POST /v1/admin/recognition/schemes`）

请求体为 `{ "scheme": {...}, "action": "save|publish|status", "expected_revision": 0, "reason": "..." }`。`save` 立即校验并生成新不可变版本快照生效；`publish` 使用服务器已保存草稿生成不可变版本快照；`status` 仅切换 `enabled`，不编辑发布内容。错误 `40000` 表示字段不合法或未启用私有 OSS 时为 `audio_direct` 设置了 `media_days > 0`，`40901` 表示编辑版本冲突，`40400` 表示资源不存在。

- 公共字段：`scheme_id`（新建为空）、`pipeline`（`audio_direct` | `audio_asr_llm` | `image_batch_llm`，创建后不可变更）、`media_type`（`audio` | `image`）、`name`（1–50 字）、`description`（≤300 字）、`owner_only`（后台内容脱敏及分享历史保护。对于会议和识图，开启后有效分享用户仍可使用该方案并查看本次领取后的记录。`audio_asr_llm` 固定 `true`，`image_batch_llm` 默认 `true` 且允许关闭）、`retention`（`media_days`: `0–3650`，`0` 为终态即删；`result_days`: `0–3650`，`0` 为长期保留，非 `0` 时须 ≥ `media_days`）、`enabled`。
- `audio_direct` 专属字段：`model`、`prompt`、`output_mode`（`text`/`audio`/`text_audio`）、`voice`、`limits.max_file_bytes`（≤5 MiB）、`limits.max_audio_seconds`（1–60 秒）。成功的分析子项以 `alarm=true` 触发异常提醒；旧类型的 `scheme.event_labels` 仅供兼容读取。
- `audio_asr_llm`（AI 会议纪要）专属字段：`limits.max_file_bytes`（≤24 MiB）、`limits.max_audio_seconds`（固定 `0`，不限时长）、`limits.format_limits`（`ogg`/`wav` 字节上限）、`asr`（`model`、`diarization_enabled`）、`summary`（`enabled`、`model`、`prompt`、`output_schema` 声明式 `FormatSpec` / `rich_doc`、`max_input_bytes` 1024–524288）、`capabilities`（`playback_enabled`、`download_audio_enabled`、`export_pdf_enabled`、`export_text_enabled`）。
- `image_batch_llm`（AI 识图）专属字段：`model`（视觉多模态模型，如 `qwen3-vl-plus`）、`prompt`、`limits`（`max_batch_files` 1–16 默认 9、`max_file_bytes` ≤10 MiB 默认 4 MiB、`max_batch_bytes` ≤24 MiB 默认 24 MiB）、`capabilities`（`view_media_enabled`、`download_media_enabled`）、`vision`（`batch_mode` 固定 `single_request`、`max_output_tokens` 256–8192 默认 4096、`output_schema` 声明式 `FormatSpec` / `rich_doc`、`schema_version` 随输出模板变更自动递增、`fallback_on_invalid` 默认 `false`、`critical_min_confidence` 0–1 默认 `0.8`、`url_ttl_seconds` 60–600 默认 300、`formats` 支持 `jpeg`/`png`/`webp`）。

### 统一识别记录查询（`GET /v1/admin/recognition/requests`）

支持查询参数：`device_id`、`user_id`（正整数）、`pipeline`（`audio_direct`|`audio_asr_llm`|`image_batch_llm`）、`scheme_id`、`status`、`cursor`（非负整数游标，按任务主键倒序分页）。返回 `{ "items": [...], "next_cursor": 123 | null }`，每页最多 50 条。

- 每条记录包含 `id`、`public_id`、`device_id`、`user_id`、`pipeline`、`primary_scheme_id`、`media_type`、`media_count`、`file_bytes`、`duration_ms`、`status`、`owner_only`、`task`、`calls`（`recognition_call` 逐阶段账本，含 `analysis`/`tts`/`asr`/`summary`/`vision`/`vision_repair`）及 `media`（`image_batch_llm` 记录的源图元数据列表，含 `media_id`/`seq`/`container`/`width`/`height`/`file_bytes`/`available`，不含对象路径或链接）。
- **隐私边界与审计**：对 `owner_only=true` 的记录（包含全部 `audio_asr_llm` 会议纪要与默认开启 `owner_only` 的识图记录），服务端自动脱敏 `task.question`、`task.results[].result`、`speech.url`、`summary_stage.structured_result` 与 `vision_stage.fallback_text`，管理后台不展示原声/原图链接、提问、逐字稿与正文，仅保留状态元信息与模型调用账本供运维排障。对 `owner_only=false` 的 `image_batch_llm` 记录，具备 `recognition.media.read` 权限的管理员可通过 `GET /v1/admin/recognition/requests/:id/media/:media_id/url` 获取短期签名链接预览原图（响应 `Cache-Control: no-store`）；每次成功签发强制写入 `recognition.media.view` 审计事件（记录操作者、`task_id`、`media_id` 与序号，不记录签名链接或对象路径），并按管理员维度限流（默认每分钟 60 次，超限返回 `429`）。

### 重新识别（`POST /v1/admin/recognition/requests/:id/reprocess`）

需要 `recognition.write` 权限，请求体可选 `{ "reason": "..." }`（省略时默认记录「管理后台触发重新识别」）。复用指定终态识别记录的原声或逐字稿，按对应识别类型当前最新保存的提示词与输出模板（`FormatSpec`）重新入队执行，完成后直接覆盖原记录结果，不重复扣减设备月度配额，并写入审计日志（`recognition.reprocess`）：

- `audio_asr_llm`（AI 会议纪要）：已有逐字稿时直接复用逐字稿并仅重跑 `summary` 阶段；无逐字稿但仍保留有效原声时从 `asr_submit` 重跑全链路。
- `audio_direct`（声音检测）：复用仍保留的源音频，按最新方案重新执行分析与语音合成。
- `image_batch_llm` 不支持管理后台重跑。
- 若记录仍在处理中、设备已解绑、方案已禁用或原声与逐字稿均已清理，返回 `409 / 40901`。

### 设备额度管理（`PUT /v1/admin/devices/:device_id/recognition`）

请求体为 `{ "allowed": true, "monthly_limit": 100, "monthly_audio_seconds": 36000, "monthly_image_limit": 300, "expected_revision": 1, "reason": "..." }`（`monthly_audio_seconds` 与 `monthly_image_limit` 可选，范围均为 `0–10000000`，默认分别为 36000 秒与 300 张）。管理员不覆盖用户开关与类型选择。

### 动态服务配置（`namespace=recognition-server`）

通过标准 `/v1/admin/configs/recognition-server/:config_key` 管理（含密钥读写权限与审计）：

- `recognition.models`：`base_url`（分析/总结 OpenAI 兼容接口）、`asr_base_url`（百炼异步文件转写根地址）、`tts_url`、`tts_model`、可选 `vision_base_url`（AI 识图独立多模态接口，留空复用 `base_url`）及明文 JSON 保存的 `api_key`、可选独立 `asr_api_key`、可选独立 `vision_api_key`（留空复用 `api_key`，均运行时热生效）。
- `recognition.storage`：私有读对象存储（`enabled`、`endpoint`、`region`、`bucket`、`key_prefix`、`force_path_style`、`signed_url_ttl_seconds`、`asr_url_ttl_seconds` 及加密密钥 `access_key_id`、`access_key_secret`），支持 `POST /v1/admin/configs/recognition-server/recognition.storage/test` 一键连通探测（Put/PresignGet/Delete，运行时热生效）。
- `mqtt.connection`：MQTT 连接配置，支持连接测试，发布后需重启 `recognition-server`。

## 用户页面语言配置

`user-server`、`ai-server` 和 `call-server` 分别注册全局配置 `web.language`，通过 `PUT /v1/admin/configs/:namespace/:config_key` 接口独立发布：

```json
{"value":{"default":"en","allow_switch":true},"status":1,"expected_revision":0,"reason":"海外站默认英文","confirm":true}
```

`default` 为 `auto`、`zh-CN` 或 `en`；`allow_switch` 为布尔值。两个字段均必填，未知字段、其他语言值和非布尔开关会被拒绝。注册表默认值为 `{"default":"auto","allow_switch":true}`，不含密钥，`reload=runtime`，每个定义的目标仅为本服务。revision 为 0 时，各服务使用本地 YAML 回退值；已发布值优先。配置运行时应用不改变已打开页面的语言，浏览器在下次打开页面时读取对应服务的有效版本。

### 官网名称与公开网址

`user-server/web.site` 使用现有配置读取、保存和发布接口，作用域为全局，`reload=runtime`，目标仅为 user-server，无密钥字段。默认值为 `{"name":"探鸽 · 小钛","name_en":"Tange · Xiaotai","public_url":""}`。

`name` 必填，`name_en` 必须为字符串且允许为空；两者最多 40 个字符，不含控制字符或首尾空白。`public_url` 可省略或为空，非空时必须是 HTTPS 根地址，不包含账号、子路径、查询参数或片段。未知字段和非法值拒绝发布。revision 为 0 时使用 YAML 回退值；有效发布经 Admin 自动重新生成页面后反映到官网标题、品牌及搜索元数据。

## AI 角色类型

角色类型是用户新建或编辑 AI 角色时使用的默认模板，由名称、音色和提示词组成。接口路径统一带 `/v1/admin` 前缀，使用管理员访问令牌。读取需要 `ai_role_type.read`，写入需要 `ai_role_type.write`。

| 方法 | 路径 | 权限码 | 行为 |
|---|---|---|---|
| GET | `/v1/admin/ai-role-types` | `ai_role_type.read` | 返回 `data.items`，包含草稿、启用和停用条目，按排序值、名称、ID 排序 |
| GET | `/v1/admin/ai-role-types/voices` | `ai_role_type.read` | 返回 `data.items`，每项包含 `id/name/model/languages/sample_url`；试听地址可省略 |
| POST | `/v1/admin/ai-role-types` | `ai_role_type.write` | 创建草稿，服务端分配 ID 与修订号 |
| PUT | `/v1/admin/ai-role-types/:id` | `ai_role_type.write` | 修改字段，保持当前启用状态 |
| PUT | `/v1/admin/ai-role-types/:id/status` | `ai_role_type.write` | 启用或停用，不修改内容 |

创建和修改请求：

```json
{"role_type":{"name":"温暖伙伴","voice_id":"longantai_v3","voice_model":"cosyvoice-v3-flash","prompt":"用自然、简短的语言回答。","sort_order":10},"expected_revision":1,"reason":"调整默认设定"}
```

创建忽略 `expected_revision`；修改和状态操作必须提交最近读取的修订号。状态请求为 `{"status":"published","expected_revision":1,"reason":"供用户选择"}`，`status` 只接受 `published` 和 `offline`。成功响应的 `data` 是完整条目，包含 `id/name/voice_id/voice_model/prompt/sort_order/status/revision/language/source_voice_id/match_kind`，每次写入修订号递增。每条记录独立保存，与审计日志在同一事务提交。

名称为 1～64 个字符且唯一，提示词最多 12000 个字符（启用时不能为空），排序为 0～99999，操作原因必填且不超过 500 字节。`language` 为最长 16 字符的语言代码，新增默认 `zh`。`source_voice_id` 与 `match_kind` 是目录来源及关联依据；关联依据为 `exact/version/substitute/missing/manual`（`substitute` 表示经确认采用的风格替代，不代表原音色或同系列版本），手动更换音色时标记为 `manual`。启用支持 `cosyvoice-v3`、`cosyvoice-v3-flash` 和 `seed-tts-2.0`；其他模型可保留为草稿。草稿可暂不配置音色或提示词；更换音色及启用时校验云端音色 ID 与模型的完整组合。目录不可用时仍可停用类型，或只编辑已有类型的名称和提示词。

参数错误返回 HTTP 400 + `40000`；名称重复或修订冲突为 409 + `40901`；记录不存在为 404 + `40400`；音色目录不可用为 502 + `50200`；存储失败为 500 + `50000`。冲突后读取最新记录再编辑。

AI 服务的读取规则见[内部读取接口](#内部读取接口)。

## 固件升级

推荐使用 `/v1/admin/ota` 前缀，服务端自动设置 `Cache-Control: no-store`。兼容前缀 `/admin/v1/ota` 默认不附加该缓存头。请求沿用 Admin Bearer Token。所有写操作须填写 `reason`。修改已有发布须传入列表中的 `expected_revision`，冲突时返回 HTTP 409、业务码 40901，请刷新并核对最新数据。

| 方法及路径 | 权限 | 参数与结果 |
|---|---|---|
| GET `/v1/admin/ota/releases` | ota.read | 支持 board_model、chip_model、publish_status 筛选，返回 items、total、page、page_size |
| POST `/v1/admin/ota/releases` | ota.write | 提交 `{release,reason}` 创建草稿，返回含 id、revision 的记录 |
| PUT `/v1/admin/ota/releases/:id` | ota.write | 提交 `{release,expected_revision,reason}` 编辑草稿 |
| POST `/v1/admin/ota/releases/:id/status` | ota.publish | 提交 `{status,expected_revision,reason}`，状态为 draft、canary、published 或 offline。灰度须有白名单。具名来源灰度或全量发布要求所有在线 device-server 实例心跳声明来源匹配能力；无法确认时返回 HTTP 409、业务码 40902 |
| DELETE `/v1/admin/ota/releases/:id` | ota.write | 提交 `{expected_revision,reason}`，只可删除草稿或已下架记录 |
| GET `/v1/admin/ota/upload-capability` | ota.read | 返回 enabled、max_file_bytes、当前存储配置 revision 和用户的 can_write、can_publish |
| POST `/v1/admin/ota/files/authorize` | ota.write | 提交 `{name,size,sha256,reason}`，返回 `{action,fields,download_url}`。10 分钟内向 action 提交 multipart POST，先附上全部 fields，最后附上 file。上传返回 2xx 后用 download_url、原始字节数及 SHA-256 保存版本。同秒同名时，S3 兼容存储的授权可返回 409/40901，阿里云 OSS 在上传时拒绝覆盖。重新申请授权再上传。 |
| POST `/v1/admin/ota/files` | ota.write | multipart 字段 file、reason，返回 url、size 和 sha256。支持 .bin、.rbl、.ota、.img |
| GET `/v1/admin/ota/devices` | ota.read | 可按 board_model、chip_model、status 筛选，返回设备 ID、固件来源 `firmware_family`、硬件修订 `hw_rev`、当前版本 `current_version`、目标版本 `target_version`、进度、错误详情与检查/上报时间。当前和目标构建号已知时分别返回 `build_number` 和 `target_build_number` |
| POST `/v1/admin/ota/devices/:device_id/notify-check` | ota.publish | 提交 `{reason}`，等待设备确认。未绑定、离线和确认超时的业务码分别为 6006、6002 和 5001 |

列表分页默认每页 20 条，可用 page、page_size 指定页码和数量（每页最多 100）。release 必填 board_model、chip_model、firmware_version、download_url、file_size、sha256。构建号 build_number 范围为 1–4294967295，省略时使用 1，显式传 0 返回 HTTP 400。同一来源、板型、芯片和硬件修订可发布同版本的不同构建。可选 firmware_family、board_id、hw_rev、min_from_version、signature、force_upgrade、changelog、allowlist_device_ids。firmware_family 最多 128 个字符，去除首尾空白后区分大小写。设备与发布的来源标识须一致，留空只匹配默认来源。同型号、同硬件修订的不同来源可使用相同版本号。下载地址使用完整 HTTP 或 HTTPS URL，最多 255 字节，SHA-256 使用 64 位十六进制。未配置存储时可手动录入外部文件元数据。

`signature` 为空表示未配置签名。配置时提供以十六进制或标准 Base64 编码的 64 字节 Ed25519 签名，由设备按产品约定验签。`force_upgrade` 作为升级提示返回给设备，是否打断用户操作以及何时安装由设备决定。

## 官网公开共享接口

正常模式下无需登录。默认 Nginx 的转发目标见[官网公开配置](../../api-reference.md#官网公开配置)。

| 方法 | 路径 | Admin 启用条件 | 说明 |
|---|---|---|---|
| GET | `/v1/boards` | 始终注册 | [开发板列表](../../api-reference.md#get-v1boards) |
| GET | `/v1/boards/:slug` | 始终注册 | [开发板详情](../../api-reference.md#get-v1boardsslug) |
| GET | `/v1/board-images/:name` | 始终注册 | [开发板图片](../../api-reference.md#get-v1board-imagesname) |
| GET | `/v1/config/site` | 启用官网模板目录 `website/` | [站点配置](../../api-reference.md#get-v1configsite) |
| GET | `/v1/config/language.js` | 启用官网模板目录 `website/` | [语言脚本](../../api-reference.md#get-v1configlanguagejs) |

## 健康检查

直接访问 Admin 服务端口（默认 9000），无需登录或安装令牌。Admin 使用统一响应信封，[业务服务](../../api-reference.md#健康检查)使用裸 JSON。

| 方法 | 路径 | 正常模式 |
|---|---|---|
| GET | `/health/live` | HTTP 200，`{"code":200,"msg":"ok","data":{"status":"live"}}` |
| GET | `/health/ready` | 依次检查 MySQL、Redis，共用 2 秒超时。成功返回 HTTP 200，`{"code":200,"msg":"ok","data":{"status":"ready"}}`。任一失败返回 HTTP 503，`{"code":503,"msg":"not ready"}` |

数据库迁移版本在启动时校验。首次安装（Setup）模式下，`live` 返回 HTTP 200 和 `{"code":200,"msg":"ok","data":{"status":"live","mode":"setup"}}`，`ready` 返回 HTTP 503 和 `{"code":503,"msg":"等待首次安装完成"}`。
