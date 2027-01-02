# 小钛系统架构

[项目首页](../README.md) · [产品功能与权限](xiaotai-product.md) · [开发者文档](../thing-connect/README.md) · [部署指南](../thing-connect/deployment.md)

适用版本为 `v1.12.0-beta.2`（`470f18b`）。下图展示仓库提供的逻辑关系。服务可以分机部署，图中连线不代表实际实例数或线上启用状态。

## 整体架构

```mermaid
flowchart TB
    web["H5、微信小程序和播放器"] --> edge["Nginx / HTTPS"]
    staff["管理员"] --> edge
    hw["硬件或模拟器"] -->|设备 HTTP API| edge
    edge --> site["可选官网静态文件"]
    subgraph services["Go 服务"]
        admin["Admin 配置与运营"]
        user["User 账号与设备"]
        device["Device 接入与在线状态"]
        voip["VoIP 微信通话"]
        call["Call 互呼与房间"]
        ai["AI 角色与会话"]
        rec["Recognition 识别"]
        push["Push 订阅投递"]
    end
    edge -->|按路径转发| services
    services --> db[("MySQL")]
    services --> redis[("Redis")]
    hw <-->|心跳、指令和回执| broker["EMQX"]
    broker <--> device
    user --> broker
    voip --> broker
    call --> broker
    rec --> broker
    web <-->|实时媒体| rtc["TiRTC"]
    hw <-->|媒体与 AI 会话| rtc
    ai --> rtc
    call --> rtc
    voip --> rtc
    voip <--> wx["微信平台"]
    rec --> model["语音、视觉与语言模型"]
    rec --> storage["对象存储"]
    admin --> storage
    rec -->|内部告警事件| push
    push --> wx
```

- [用户客户端](../thing-connect-client/README.md)使用 Taro、React 和 TypeScript。User 承载 H5 与独立播放器，小程序通过 WebView 打开播放器。微信通话使用小程序原生能力和插件。实时媒体通过 TiRTC 传输，播放控制复用设备连接。
- [官网和客户端](../thing-connect/client-web-architecture.md)各自构建。Admin 生成公开页面并管理板卡资料。User 和 Admin 都注册了开发板查询接口，[主机网关](../thing-connect/deploy/nginx/thing-connect.nginx.conf)与[容器网关](../deploy/docker/nginx/default.conf)都把公开目录、详情和图片请求转给 Admin。
- 设备可按配置启用的 [GET /services](../thing-connect/user-server/service_discovery.go) 发现接入地址，另行连接 MQTT 和 TiRTC。发现结果描述配置地址，服务可用性由就绪检查和实际业务验证确定。

## 服务边界

三个核心进程提供安装、设备接入与用户端。其余五个按需启用。服务名链接到实际组合根，端口为默认值。

| 服务 | HTTP 入口与职责 | MQTT | 主要协作方 |
|---|---|---|---|
| [Admin 9000](../thing-connect/admin/admin-server/main.go) | `/admin/`、`/v1/admin/`、首次安装 `/v1/setup/`，RBAC、配置、状态、任务、识别方案、固件发布 | 无常驻连接 | 业务服务拉取配置，Device 接收升级检查请求 |
| [Device 9001](../thing-connect/device-server/main.go) | `/v1/device/`，上报、绑定码与播码、换证、媒体能力、在线状态、OTA | 是 | EMQX 事件和管理 API |
| [User 9002](../thing-connect/user-server/main.go) | `/v1/user/`、`/v1/config/`、`/player`，账号、绑定、分享、观看票据及按键 | 是 | 邮件、短信、人机验证，解绑时通知相关服务 |
| [VoIP 9003](../thing-connect/voip-server/main.go) | `/v1/voip/`，微信身份与授权、双向呼叫、微信回调、共享通话撤销 | 是 | 微信、TiRTC |
| [AI 9004](../thing-connect/ai-server/main.go) | `/v1/ai/`，设备对话凭证、角色、音色、知识库、插件、MCP、文字会话 | 否 | Admin 角色类型、TiRTC 云端资源及会话 |
| [Call 9005](../thing-connect/call-server/main.go) | `/v1/call/`，联系人、设备互呼、多人对讲关系和连接租约 | 是 | TiRTC、设备与微信联系人数据 |
| [Recognition 9006](../thing-connect/recognition-server/main.go) | `/v1/recognition/`，策略、协商、媒体提交、异步分析、记录、导出 | 是 | 模型服务、私有对象存储，可选 Push |
| [Push 9007](../thing-connect/push-server/main.go) | `/v1/push/user/`，订阅、提醒间隔、消息详情与投递 | 否 | Recognition 内部事件、微信订阅消息 |

业务服务共用用户和设备令牌的签名配置，接口分别校验身份、绑定和操作权限。Admin 使用独立的管理员会话和权限码。服务间的配置读取、解绑清理、事件交付和升级唤醒使用内部 HTTP 与共同的 `internal.key`，所有内部路径均留在受信网络。详见[业务契约](../thing-connect/api-reference.md)和[管理契约](../thing-connect/admin/admin-server/API.md)。

## 数据与一致性

服务共享 MySQL 8 和 Redis。下表按业务责任归类，跨域查询和后台管理也会访问相同数据。完整结构见[建表脚本](../thing-connect/scripts/schema.sql)和[迁移入口](../thing-connect/internal/store/mysql/migrate/migrate.go)。

| 数据 | 持久化与运行时分工 |
|---|---|
| 账号、设备、分享 | MySQL 的 `users`、`device_pool`、`device_bind`、`device_shares` 保存归属与授权。设备绑定记录和代次共同标识一次绑定，访客权限还关联本次领取。Redis 保存临时绑定信息、验证码和在线状态 |
| 通信 | 设备互呼使用 Redis 房间和忙线锁。MySQL 的 `call_contact`、`voip_device_auth`、`voip_shared_rooms` 记录联系人、微信授权与共享通话，`call_rooms`、`call_assignments`、`call_leases` 管理多人房间、分配与租约 |
| 角色、识别与提醒 | MySQL 保存 AI 角色引用和设备选择，文字会话由云端提供。识别方案版本、任务快照、媒体索引、逐字稿和推送订阅、窗口、投递结果落库。原声与图片按留存策略存放于私有对象存储 |
| 管理与发布 | 管理员、角色、审计、任务、配置版本、板卡资料、OTA 发布和设备进度落库。官网图片使用部署目录，固件可用对象存储或外部下载地址 |

需要可靠传播的操作将业务变化与待处理记录一起提交。后台任务再执行远程调用，例如 `cleanup_outbox`、`config_publish_outbox` 和 `recognition_user_event_outbox`。排查时分别检查数据库提交、队列积压和下游确认，避免把受理成功当成远端已完成。

## 六条关键链路

### 1. 上线、绑定与撤权

1. 无凭证设备通过 [Device 上报](../thing-connect/internal/service/device.go)获取绑定码和临时连接身份。有持久凭证时先签名换证，收到 HTTP 410 且业务码为 `6006` 时按[上线协议](../thing-connect/device-integration.md)重新签名上报。
2. [Device 在线状态模块](../thing-connect/internal/presence/presence.go)处理 Broker 连接、心跳和在线核对。断开事件不直接删除记录，正式设备离线按最后有效观测后的 150 秒 TTL 收敛。状态来源不健康时可能显示未知或查询失败。
3. [User 绑定](../thing-connect/internal/service/bind.go)核对在线证明、归属及额度，完成绑定并通知设备。主人可生成单次邀请。退出或撤权使原分享失效，解绑另行释放额度，由[清理任务](../thing-connect/internal/cleanup/)通知已配置的 AI、VoIP 和 Call。

### 2. 实时观看与硬件控制

[播放器](../thing-connect-client/player/api.ts)向 [User](../thing-connect/user-server/handler/rtc.go) 提交 `POST /v1/user/device/watch`，取得连接票据、媒体能力和合并后的按键配置，再用 TiRTC 订阅设备媒体。开麦和遥控通过同一实时连接发送。旧 `rtc-token` 仅限主人。两种建连票据均有效 120 秒。

分享撤销或退出、解绑、账号禁用会触发[设备端观看中断](../thing-connect/device-h5-live.md#权限撤销与实时中断)。Admin 和 User 将任务写入共享 Redis，User 等待设备 ACK 并在 180 秒内补发。已签票据和上游 `signalingServerToken` 在各自有效期内仍可能被复用。

历史字段 `watch_lease_v1` 仅作兼容，不能据此判断观看权限。小程序的 [playback 页面](../thing-connect-client/src/pages/playback/index.tsx)打开实时播放器，仓库未见历史监控录像检索或回放入口。识别原声回放走独立的记录媒体接口。

### 3. 三种通话入口

- **微信双向通话**由小程序或设备发起。[VoIP](../thing-connect/voip-server/handler/server.go)关联微信身份、设备授权、回调和来电信令。项目客户端会核验授权，H5 引导用户转到小程序。
- **设备互呼**由[设备请求](../thing-connect/call-server/handler/call.go)发起，用户页面管理联系人。请求可包含多个被叫目标，重复目标合并，互呼房间与多人对讲使用不同接口。
- **多人对讲**由用户端或设备管理[房间分配](../thing-connect/internal/room/room.go)。MQTT 通知触发重新读取分配，设备再申请连接票据并上报在房状态。配置成功后仍需确认设备已入房。

### 4. AI 角色与会话

[角色管理](../thing-connect/ai-server/handler/agent.go)关联云资源、账号与设备。设备获取对话凭证后按[设备协议](../thing-connect/device-ai.md)建立会话。查询或删除[历史会话](../thing-connect/internal/ai/conversations/history.go)时复核当前访问权及列表返回的会话引用。旧共享角色切换入口只保留兼容响应，合法切换请求返回 403。

### 5. 识别与微信提醒

设备协商并上传媒体，[识别流水线](../thing-connect/internal/recognition/pipeline.go)分别处理环境声直判、长音频转写与总结、多图分析。识别可独立于 AI 对话运行。未配置模型凭证时可管理配置，新模型任务无法受理。

结果可供用户查询，并按方案通过 MQTT 通知设备或提供合成语音。环境声分析成功且[命中异常](../thing-connect/internal/recognition/task.go)时产生 `alarm` 事件。启用转发后，Recognition 经 `/v1/push/internal/events` 交给 [Push](../thing-connect/internal/push/service.go)，再按有效授权、间隔及投递时效发送。会议纪要和识图警告不走这条环境声提醒路径。

### 6. OTA 发布与设备升级

[Admin 发布](../thing-connect/internal/admin/ota_http.go)固件后，设备主动检查，或由管理员经 Device 唤醒检查。[匹配逻辑](../thing-connect/internal/ota/ota.go)核对来源、板型、芯片、硬件修订、版本、构建号和灰度名单。设备负责下载、安装及上报，后台依据上报显示进度。

## 部署与验收

| 方式 | 初始化与启用 |
|---|---|
| [主机安装](../thing-connect/deployment.md) | 安装器生成八个服务的基础配置，首次仅启动 Admin。完成 Web 安装并发布必要配置，预检后启动 Device、User 和已启用的可选服务。Admin 展示操作指引，进程由主机脚本或 Supervisor 管理 |
| [Docker Compose](../deploy/docker/README.md) | 迁移后通过 init 配置组初始化管理员，跳过 Web 安装向导。核心模式含三个核心服务和 MySQL、Redis、EMQX、Nginx，full 模式加五个可选服务。实际媒体业务需替换启动验证用的占位配置 |
| [本地联调](../thing-connect/deployment-local.md) | 按目标环境选择统一入口或隔离部署。静态资源整体发布，同一进程只交给一个管理器 |

1. 使用迁移账号执行 DDL，运行账号使用 DML 权限。变更表结构前验证备份可恢复，结构发生变化后禁止直接回退旧二进制。
2. YAML 提供启动参数，[Admin 注册表](../thing-connect/internal/admin/config_registry.go)定义动态配置。服务接收 Redis 发布通知并定期核对版本。按页面区分热加载与重启项，重点核对 MQTT、TiRTC 及各服务所需的外部依赖。
3. 推荐拓扑为单 Admin 和按需扩展的业务实例。多实例使用独立实例标识，MQTT 使用用户名认证，Device 多实例须配置 Broker 管理 API 对账。
4. 先查 `/health/live` 确认进程存活，再查 `/health/ready` 和 Admin 汇总的依赖、配置版本、心跳与队列指标。最后用绑定、出图、实际通话或识别任务验收所启用的能力。

## 历史设计与验证边界

历史 Admin 需求稿中的角色分工仅用于理解预置角色。部署时请以当前[后台权限与菜单](../thing-connect/admin/admin-server/README.md)及实际角色授权为准。

- 首次安装的监听地址取决于启动方式。[Admin 二进制](../thing-connect/admin/admin-server/main.go)的安装监听默认值为回环地址，[主机安装脚本](../thing-connect/scripts/install.sh)默认显式指定所有网卡。按实际启动参数核对。
- 部署指南保留老固件 `mac_*` ACL 示例，当前在线状态模块仅接受 `tmp_*` 和 `sn_*`。老固件仅凭 ACL 能否完成绑定仍需对应版本联调，新接入使用当前上线协议。
- [会话抢占与恢复](../thing-connect/device-session-model.md)描述设备端参考设计。固件是否执行、微信真机行为、云端能力与实际部署拓扑需在目标环境确认。
