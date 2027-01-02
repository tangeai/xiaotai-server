# API Reference

> 面向开发者和二次开发的完整接口文档。业务流程和架构说明见 [ThingConnect 开发者文档](README.md)。

## 快速查找

| 要做什么 | 接口章节 | 操作与接入说明 |
|---|---|---|
| 获取服务地址 | [服务发现](#服务发现) | [设备上线](device-integration.md) |
| 设备上线、获取凭证、上报能力 | [device-server](#device-server) | [设备上线](device-integration.md) |
| 注册登录、绑定设备、用户配置 | [user-server](#user-server) | [开发者文档](README.md) |
| 查询官网开发板及固件资源 | [开发板列表](#get-v1boards) | 官网 `/boards` 页面 |
| 检查固件与上报 OTA 状态 | [设备固件升级](#设备固件升级ota) | [固件接入](device-integration.md#检查固件升级) |
| 设备二维码分享 | [创建与领取邀请](#设备二维码分享) | [分享流程](../thing-connect-client/README.md#设备分享) |
| 播放页硬件控制 | [观看会话](#post-v1userdevicewatch)、[保存配置](#put-v1userdeviceplayer-controls) | [控制协议](device-h5-live.md#硬件控制) |
| 微信 VoIP 呼叫与授权 | [voip-server](#voip-server) | [微信 VoIP](device-voip.md) |
| 统一 AI 识别（声音检测、AI 会议纪要与 AI 识图） | [recognition-server](#recognition-server统一-ai-识别) | [AI 识别接入](device-recognition.md) |
| 订阅 AI 异常提醒、设置提醒间隔 | [小程序设备提醒](#小程序设备提醒) | [推送服务部署](deployment.md#小程序设备提醒服务) |
| AI 对话、角色与知识库 | [ai-server](#ai-server) | [AI 接入](device-ai.md) |
| 设备互呼、联系人管理 | [call-server](#call-server) | [设备互呼](device-call.md) |
| 创建对讲房间、加入和续租 | [多人对讲](#多人对讲call-server) | [多人对讲接入](device-room.md) |
| 判断请求是否成功 | [响应约定](#约定)、[错误码汇总](#错误码汇总) | [错误响应规范](error-response-policy.md) |
| 打开二维码、加载页面资源 | [公开入口与前端资源](#公开入口与前端资源) | [微信校验](deployment.md#绑定引导码) |
| 检查服务存活和就绪状态 | [健康检查](#健康检查) | [Admin 探针](admin/admin-server/API.md#健康检查) |
| 维护旧固件 | [废弃兼容接口](#废弃兼容接口) | [统一能力上报](#post-v1deviceprofile) |

“调用方”标明接口的接入用途：设备包括开发板和模拟器，Web 包括 H5 页面，小程序指微信小程序原生页面。共用接口列出多个调用方；小程序内嵌 Web 页面使用对应的 Web 接口。调用方标记不代替鉴权，仍须使用各接口指定的凭证。

接口列表中的 JWT 均通过 `Authorization: Bearer <token>` 传入；HMAC 使用签名请求头，内部密钥使用 `X-Internal-Key`。具体字段见[鉴权方式](#鉴权方式)及各接口详情。无需登录的接口仍可能要求邮箱验证码或人机验证。

Admin 接口见 [Admin API](admin/admin-server/API.md)。标记为内部服务的接口仅供服务间调用，不应暴露到公网。

<a id="service-discovery"></a>

## 服务发现

**接口列表**

| 接口名称 | 调用方 | 方法 | 路径 | 鉴权要求与方式 |
|---|---|---|---|---|
| [获取服务地址](#get-services) | 设备、Web、小程序 | GET | `/services` | 无需登录鉴权 |

<a id="get-services"></a>

### 获取服务地址

**接口**：`GET /services`

**调用方**：设备、Web、小程序。

**请求参数**：无。

设备启动时通过该接口获取各业务服务和 TiRTC 的入口地址，无需鉴权。自托管环境需要在 user-server 中启用 `discovery.enabled`，并配置设备可访问的公网地址。

向 `fetch_services()` 传入入口根地址后，Linux C 参考实现会请求根地址下的 `/services`。演示环境按接入协议提供两个入口：

| 接入方式 | 服务发现入口 |
|---|---|
| HTTP | `http://ep-open.tangeopen.com/services` |
| HTTPS | `https://ep-open.tangeopen.com/services` |

HTTPS 接入使用 HTTPS 入口，返回 HTTPS 业务服务地址和 MQTT TLS 地址。客户端应直接使用返回的完整地址，包括协议和端口，不要自行替换协议。

**成功响应示例**（HTTP 200）

以下分别展示演示环境两个入口的响应，实际接入时以接口返回为准。

**HTTP 入口响应**

```jsonc
{
  "device-srv": "http://srv-open.tangeopen.com", // device-server 根地址
  "user-srv": "http://srv-open.tangeopen.com", // user-server 根地址，供支持用户端入口发现的客户端使用
  "voip-srv": "http://srv-open.tangeopen.com", // voip-server 根地址
  "ai-srv": "http://srv-open.tangeopen.com", // ai-server 根地址
  "call-srv": "http://srv-open.tangeopen.com", // call-server 根地址
  "recognition-srv": "http://srv-open.tangeopen.com", // 可选，recognition-server 根地址
  "mqtt-srv": "mqtt://mqtt-open.tangeopen.com:8884", // MQTT 地址，格式 mqtt://host:port 或 mqtts://host:port
  "tirtc-srv": "http://ep-tirtc.tange365.com" // TiRTC SDK 服务入口；用于 TIRTC_OPT_SERVICE_ENDPOINT
}
```

**HTTPS 入口响应**

```jsonc
{
  "device-srv": "https://srv-open.tangeopen.com", // device-server 根地址
  "user-srv": "https://srv-open.tangeopen.com", // user-server 根地址，供支持用户端入口发现的客户端使用
  "voip-srv": "https://srv-open.tangeopen.com", // voip-server 根地址
  "ai-srv": "https://srv-open.tangeopen.com", // ai-server 根地址
  "call-srv": "https://srv-open.tangeopen.com", // call-server 根地址
  "recognition-srv": "https://srv-open.tangeopen.com", // 可选，recognition-server 根地址
  "mqtt-srv": "mqtts://mqtt-open.tangeopen.com:8883", // MQTT 地址，格式 mqtt://host:port 或 mqtts://host:port
  "tirtc-srv": "https://ep-tirtc.tange365.com" // TiRTC SDK 服务入口；用于 TIRTC_OPT_SERVICE_ENDPOINT
}
```

**成功响应**（HTTP 200），JSON 对象：

| 字段 | 必填 | 说明 |
|------|:--:|------|
| `device-srv` | ✅ | device-server 根地址 |
| `user-srv` | — | user-server 根地址，供支持用户端入口发现的客户端使用 |
| `voip-srv` | ✅ | voip-server 根地址 |
| `ai-srv` | ✅ | ai-server 根地址 |
| `call-srv` | ✅ | call-server 根地址 |
| `recognition-srv` | — | AI识别服务根地址；未提供时设备不启用识别入口 |
| `mqtt-srv` | ✅ | MQTT 地址，格式 `mqtt://host:port` 或 `mqtts://host:port` |
| `tirtc-srv` | ✅ | TiRTC SDK 服务入口；用于 `TIRTC_OPT_SERVICE_ENDPOINT` |

设备应使用服务发现返回的地址，不要将各业务服务地址或 `tirtc-srv` 固化在固件中。Linux C 参考实现见 [`fetch_services()`](https://github.com/tangeai/xiaotai-sim/blob/main/device-sim-c/src/device_flow.c)。

---

### 一对一通话与多人对讲

两类房间均由 `call-server` 管理，但接口、用途和生命周期不同，`room_id` 不能混用。

| 区别 | 一对一通话房间 | 多人对讲房间 |
|---|---|---|
| 用途 | 设备发起呼叫，对方接听后通话 | 多台设备加入同一房间进行对讲 |
| 创建方式 | [发起设备呼叫](#post-v1callrequest)，服务端为本次呼叫创建房间 | Web 或设备调用多人对讲 `create` 接口 |
| 设备查询 | `GET /v1/call/room` | `GET /v1/call/group/device/assignment` |
| Web 查询 | 本文不提供一对一通话房间的 Web 查询接口 | `GET /v1/call/group/web/device/:device_id` |
| 房间 ID | `d_roomid_` 开头，仅用于本次通话 | `group_room_` 开头；已有 `xiaotai_room_` ID 仍有效 |
| 加入方式 | 来电设备调用 `/v1/call/device/info` 接听 | 使用六位 `room_code` 加入，再领取连接凭证 |
| 结束或退出 | `/v1/call/cancel`、`reject`、`hangup`，按通话阶段调用 | 多人对讲 `leave` 接口；设备断线不等于退出房间关系 |

`room_code` 是多人对讲的六位房间号，不是 `room_id`。客户端应保存服务端返回的完整 `room_id`，按业务流程选择接口，不自行生成、截取或替换前缀。微信 VoIP 的 `wx_room_id` 属于微信呼叫流程，也不能与这两类 ID 混用。

## 约定

### 示例阅读说明

请求与响应示例使用 `jsonc` 展示完整字段，并用 `//` 注释说明含义。实际 HTTP 正文使用标准 JSON，发送前须移除注释；`Content-Type` 仍为 `application/json`。

- 字段表说明类型、必填性、范围和返回条件；示例值不代表默认值。可选字段按实际需要传入，只读字段只出现在响应中。
- 示例展开嵌套对象和数组元素的字段；数组仅列出代表性元素。`metadata`、`public_config`、`user_params` 等动态键值对象按提供方或业务配置取值，不存在固定的全部键列表。
- 有条件返回的字段在示例中展示其存在时的形态，实际响应仍可能省略；空对象、空数组、`null` 与字段省略按各接口说明区分。
- 凭证、密钥和上游生成的连接地址使用 `<说明>` 占位值，调用时使用实际返回值。不同服务类型和兼容请求形态分别展示，不将互斥配置混在同一个请求中。

### 响应格式

| 顶层字段 | 类型 | 返回条件与说明 |
|---|---|---|
| `code` | integer | 业务结果码，成功值按服务区分，见下表 |
| `msg` | string | 结果说明；成功为 `ok`，错误为可展示的提示，不能用于程序分支 |
| `data` | object / array / null | 接口业务数据，字段结构见各接口；普通操作接口无业务数据时省略；多人对讲 `presence` 成功和部分云端资源空结果会返回 `null`，具体见接口说明 |


| 服务 | 成功 `code` | 成功 `msg` | 错误 HTTP 状态 | 说明 |
|------|:--:|:--:|:--:|------|
| device-server | 200 | `"ok"` | 实际状态码 | 错误通过 HTTP 状态码 + body `code` 字段区分 |
| user-server | 200 | `"ok"` | 实际状态码 | 同上 |
| ai-server | 200 | `"ok"` | 通常为实际状态码 | `/v1/ai/token` 的上游错误例外使用 HTTP 200，见该接口错误表 |
| recognition-server | 200 | `"ok"` | 实际状态码 | 新任务受理为 HTTP 202；查询和幂等重试为 HTTP 200 |
| push-server | 200 | `"ok"` | 实际状态码 | 内网鉴权探测成功返回 HTTP 204，响应体为空 |
| voip-server | 0 | `"ok"` | 200（鉴权 401 除外） | 错误通过 body `code` 字段区分 |
| call-server | 200 | `"ok"` | 200（鉴权 401 除外） | 成功码为 200；业务错误仍返回 HTTP 200，以 body `code` 判断 |

> 上表适用于使用统一业务响应体的接口。这些接口成功时都包含 `"msg":"ok"`；下文业务响应示例均保留该字段。
>
> 服务发现和微信回调使用各自的响应格式：`GET /services` 直接返回地址对象，`GET /v1/voip/notification/:wx_app_id` 返回纯文本，`POST /v1/voip/notification/:wx_app_id` 返回 `errcode/errmsg`。
>
> 客户端必须按数值 `code` 分支，不得比较 `msg` 文本；错误说明允许在不改变
> `code`、HTTP 状态和 JSON 字段的前提下优化。完整规则见
> [API 错误响应规范](error-response-policy.md)。

### Web 页面语言初始化

页面按服务加载[语言初始化脚本](#get-v1configlanguagejs)。英文 Web 按数值业务码和操作场景展示本地化提示，不依赖中文 `msg` 判断业务。

### 官网公开配置

首页和开发板页复用内嵌的站点配置及已上架目录。静态预览或内嵌数据不可用时，页面读取[站点配置](#get-v1configsite)和[开发板列表](#get-v1boards)。

下表中的接口由 user-server 和 admin-server 共同提供，默认 Nginx 按路径选择服务，直连 Admin 的启用条件见[官网公开共享接口](admin/admin-server/API.md#官网公开共享接口)。

| 路径 | 默认转发目标 |
|---|---|
| `/v1/boards`、`/v1/boards/:slug`、`/v1/board-images/:name` | admin-server |
| `/v1/config/site`、`/v1/config/language.js` | user-server（`location /`） |

### 鉴权与业务错误

JWT 缺失、无效、过期或缺少必要 claim 时返回 HTTP 401 + `code=401`。JWT
鉴权通过后，各类业务错误按下表处理：

| 服务/场景 | 响应 | 客户端动作 |
|---|---|---|
| voip-server：微信登录状态无效/OpenID 不匹配 | HTTP 200 + `40203` | 重新完成微信登录 |
| voip-server：微信 VoIP 授权不存在或失效 | HTTP 200 + `40205` | 刷新授权列表并引导恢复授权 |
| voip-server：无权访问设备或资源 | HTTP 200 + `40300` | 停止当前资源操作 |
| voip-server：设备已解绑 | HTTP 200 + `6006` | 重新走设备绑定 |
| call-server：无权操作房间、设备或联系人 | HTTP 200 + `40300` | 停止当前资源操作 |
| voip/call-server：内部服务凭证无效 | HTTP 200 + `40301` | 检查共享 `X-Internal-Key` |
| ai-server：内部服务凭证无效 | HTTP 403 + `40301` | 检查共享 `X-Internal-Key` |

### 鉴权方式

| 调用方 | 鉴权方式 | Token 来源 |
|--------|---------|-----------|
| IoT 设备 | `Authorization: Bearer <mqtt_token>` | `POST /v1/device/token` 返回的 `mqtt_token` |
| 待绑定设备 TTS | `Authorization: Bearer <temp_token>` | 同一次 `POST /v1/device/report` 返回的 `temp_token` |
| H5、小程序用户 | `Authorization: Bearer <user_jwt>` | `POST /v1/user/register` 或 `/v1/user/login` 返回的 `token` |
| 微信服务器 | 签名校验（微信标准） | — |
| 内部服务 | `X-Internal-Key: <shared-key>` | 各服务共同配置的内部调用密钥 |
| 公开接口 | 无 | — |

业务 JWT 使用 HS256，必须包含有效的 `exp`。`user_id` 和 `device_id` 只能出现一个，另一字段即使为 `null` 也会导致鉴权失败。

**设备 JWT** 由 device-server 签发，`device_id` 为 1 至 64 字节的字符串。正式 `mqtt_token` 使用设备 ID，不能以 `tmp_` 开头。临时 `temp_token` 使用以 `tmp_` 开头的 `temp_client_id`，在 HTTP 接口中仅可用于同一次上报的配网 TTS。VoIP、设备互呼和多人对讲的设备接口均要求正式凭证。

**用户 JWT** 包含正整数 `user_id`、`auth_revision`、`iat` 和 `exp`。由 user-server 签发，user-server、
voip-server、ai-server、call-server、recognition-server 和 push-server 使用相同的 `jwt_secret` 验证。账号禁用、密码修改或认证版本递增后，只拒绝该用户的旧令牌；历史令牌缺少 `auth_revision` 时按版本 1 兼容。

### Content-Type

业务接口的 POST / PUT 请求默认使用 `Content-Type: application/json`。文件上传使用
`multipart/form-data`；微信 VoIP 通知回调的请求体是 XML，不适用上述 JSON 约定。GET
接口通常无需设置 `Content-Type`。

### 请求预算与过载

业务服务对 token、查询、上传及其余上游/写请求设置独立的进程并发上限和总预算，配置见[部署指南](deployment.md#请求预算与队列观测)。达到并发上限时不继续排队，返回现有 `50000` 错误及 `Retry-After: 1`；Device/User/AI/Recognition/Push 使用 HTTP 500，Call/VoIP 使用 HTTP 200。微信通知仍使用 HTTP 200、`errcode=10`。健康检查和静态资源不受此并发限制。

客户端重试应有次数上限并加入随机退避。写操作或上传超时后先查询原结果；识别请求保留原 `request_id`，不得通过更换编号重复占用额度。已有业务限频、鉴权、错误码及字段约定保持各接口所述含义。

---

<a id="device-server"></a>

## 设备上线与能力

服务：`device-server`

面向 IoT 硬件设备，处理设备注册上线。

**接口列表**

| 接口名称 | 调用方 | 方法 | 路径 | 鉴权要求与方式 |
|---|---|---|---|---|
| [获取设备绑定验证码](#post-v1devicereport) | 设备 | POST | `/v1/device/report` | 可选：设备 HMAC 签名 |
| [获取验证码语音](#get-v1devicetts) | 设备 | GET | `/v1/device/tts` | 必需：临时设备 JWT（temp_token） |
| [获取设备登录凭证](#post-v1devicetoken) | 设备 | POST | `/v1/device/token` | 必需：设备 HMAC 签名 |
| [上报设备能力](#post-v1deviceprofile) | 设备 | POST | `/v1/device/profile` | 必需：正式设备 JWT（mqtt_token） |
| [检查固件版本](#post-v1deviceotacheck) | 设备 | POST | `/v1/device/ota/check` | 正式设备 JWT（mqtt_token） |
| [上报升级状态](#post-v1deviceotastatus) | 设备 | POST | `/v1/device/ota/status` | 正式设备 JWT（mqtt_token） |
| [通知设备检查固件](#post-v1internalotanotifycheck) | 内部服务 | POST | `/v1/internal/ota/notify-check` | X-Internal-Key |

<a id="post-v1devicereport"></a>

### 获取设备绑定验证码

**接口**：`POST /v1/device/report`

**调用方**：设备。

上报设备 MAC，获取 6 位验证码和临时 MQTT 连接凭证。

**鉴权**： 无（可选 HMAC 签名）

**请求头**

| 字段 | 必填 | 说明 |
|------|:--:|------|
| Content-Type | ✅ | `application/json` |
| X-Device-Id | 签名上报时必填 | 设备 ID |
| X-Timestamp | 签名上报时必填 | Unix 秒级时间戳，与服务器偏差 ≤300s |
| X-Nonce | 签名上报时必填 | 随机串，建议使用 16 位十六进制；300 秒内不可重复，服务端不限定为 16 位 |
| X-Signature | 签名上报时必填 | `Base64(HMAC-SHA256(device_key, device_id + timestamp + nonce))` |

> 签名上报必须带齐四个签名请求头，否则返回 `6008`。未签名上报不带这四个请求头。

**请求体**

| 字段 | 类型 | 必填 | 说明 |
|------|------|:--:|------|
| mac | string | ✅ | 设备 MAC 地址，建议使用 `AA:BB:CC:DD:EE:FF` 格式；不能为空 |

**请求示例**

```jsonc
{
  "mac": "AA:BB:CC:DD:EE:FF" // 必填，设备 MAC 地址，建议使用 AA:BB:CC:DD:EE:FF 格式；不能为空
}
```

**旧客户端兼容字段**

| 字段 | 类型 | 说明 |
|---|---|---|
| `device_id` | string | 未签名请求不得传非空值，否则返回 `6014`；签名请求以 `X-Device-Id` 为准，忽略此字段 |
| `chip_uid` | string | 接受但不使用，新接入省略 |
| `device_rand` | string | 接受但不使用，新接入省略 |

**两种请求形态**

| 情况 | Header 签名 | 处理方式 |
|------|:--:|---------|
| 签名上报 | ✅ 四个全带且验签通过 | 跳过 L1、L2、L4 限制，仍执行 L3 同 MAC 限频，校验设备 ID 与 MAC 是否一致，返回验证码 |
| 未签名上报 | ❌ | 执行完整的四层限频检查，返回验证码 |

**成功响应**（HTTP 200）

```jsonc
{
  "code": 200, // 业务码：本接口成功为 200
  "msg": "ok", // 结果说明，业务判断使用 code
  "data": { // 业务数据
    "code": "386236", // 六位绑定验证码字符串，与顶层业务码 code 区分
    "temp_token": "<实际返回的 temp_token>", // 临时设备 JWT，供本次绑定的 MQTT 和 TTS 使用
    "temp_client_id": "tmp_a1b2c3d4" // 临时 MQTT ClientID / Username
  }
}
```

| 字段 | 说明 |
|------|------|
| data.code | string，6 位验证码，供用户绑定设备；与顶层数字业务码 code 区分 |
| data.temp_token | string，JWT，临时 MQTT 连接 Password，TTL = `code_ttl` |
| data.temp_client_id | string，临时 MQTT ClientID / Username，格式 `tmp_{8位hex}` |

**错误码**

| code | HTTP | 含义 |
|------|------|------|
| 40000 | 400 | 请求体 JSON 解析失败 |
| 6008 | 401 | 签名不完整、签名失败、时间戳偏差过大、Nonce 重放；时间戳格式或偏差错误会在 `msg` 中给出具体原因 |
| 6010 | 400 | mac 为空 |
| 6013 | 403 | 签名上报中的 MAC 与该 device_id 已记录的 MAC 不一致 |
| 6014 | 400 | 未签名上报的请求体包含非空 device_id |
| 40901 | 409 | 该 MAC 已有未消费验证码且本次未命中幂等重放（详见下方「重复上报同一 MAC 的行为」），附 `Retry-After` 头 |
| 429 | 429 | L2 单 IP 新 MAC 过多 / L3 同 MAC 请求超限 / L4 全局待处理码超限，附 `Retry-After` 头 |
| 50000 | 500 | 服务器内部错误（Redis/DB/系统异常） |

**未签名上报的单 IP 限额（L2）**

同一 IP 从首个通过 L2 的 MAC 开始计时，默认每个固定窗口 60 秒、最多 50 个不同 MAC。窗口内重复上报同一 MAC 不重复计数，后续准入和拒绝均不延长窗口。满额时新 MAC 返回 HTTP 429、业务码 `429`，`Retry-After` 取配置的 IP 窗口整秒数。窗口到期后重新计数，相邻窗口交界处可能集中通过两批请求。

未签名请求通过 L2 后才执行下表的同 MAC 限频与重放判断。若当前集合因旧实例写入或调低上限而超额，固定窗口实例对已有 MAC 也返回限频错误。参见[滚动发布与回退](deployment.md#device-ip-window)。

**重复上报同一 MAC 的行为**

验证码按 MAC 加锁：锁存活时间 = `code_ttl`（默认 190s）；**绑定消费验证码后立即释放锁**，TTS 播报（`/v1/device/tts`）只读取、不释放锁。同一 MAC 在同一个 `rate_limit_window`（默认 190s）内重复上报，结果取决于第几次上报：

| 上报次序（同一 `rate_limit_window` 内） | 返回 | 说明 |
|------|------|------|
| 第 1 次 | 200 | 生成新验证码，或重放同一设备仍有效的签名上报结果 |
| 第 2 ~ `rate_limit_max_hits` 次（默认 ≤10） | 200，**返回与首次完全相同的 `code` / `temp_token` / `temp_client_id`** | 幂等重放：设备重启或重连后重复上报不会换码、也不报错，并绕过全局待处理码上限 |
| 超过 `rate_limit_max_hits` 次 | 429 | 同一 MAC 限频，`Retry-After` = `rate_limit_window` |

同一设备以相同 MAC 签名重试时，每次须使用新的有效 Nonce。签名升级成功但响应丢失时，首次合法重试在 L3 限额内即返回原 `code`、`temp_token` 和 `temp_client_id`，待绑定名额与原有效期保持不变。重复使用 Nonce 返回 HTTP 401 / `6008`。

**409（40901）触发条件**

409 表示该 MAC 仍持有未消费验证码，但本次请求没有命中上表的幂等重放，而是在新建验证码时遇到已有锁。这是并发与缓存时序边界的兜底返回，`Retry-After` = `code_ttl`。

常见原因如下：

- **并发重复上报**：同一 MAC 几乎同时发来两笔 Report，先抢到锁的返回 200，后到的拿 409。
- **限频窗口已过、验证码锁仍在**：当部署配置 `rate_limit_window < code_ttl` 时（默认两者相等，均为 190s），计数器先于锁过期，下一笔匿名上报可能直接申请新码并撞到仍有效的锁。
- **签名 / 匿名上报交错**：签名升级按匿名回放中的凭证核销原验证码，再申请新码。并发请求可能在此期间撞锁。匿名回放中的凭证与仍有效的验证码记录不一致时，签名升级保留该记录并返回 409。

收到 409 属瞬态错误，按 `Retry-After` 重试即可（重试通常会命中幂等重放，返回原码）。

---

<a id="get-v1devicetts"></a>

### 获取验证码语音

**接口**：`GET /v1/device/tts`

**调用方**：设备。

把 `/v1/device/report` 返回的 6 位设备验证码合成为 8kHz、单声道、16-bit little-endian PCM。该接口只接受与验证码同一次 Report 返回的 `temp_token`，不能使用正式 `mqtt_token` 或其他设备的临时 token。

**鉴权**： ✅ `Authorization: Bearer <temp_token>`

**查询参数**: `code` 为同一次 Report 返回的 6 位验证码；`fmt=wav` 时返回带 44 字节 RIFF/WAV 头的 `audio/wav`，不传时返回 `audio/pcm;rate=8000;channels=1;format=s16le`。

```http
GET /v1/device/tts?code=386236&fmt=wav
Authorization: Bearer <temp_token>
```

**成功响应**: HTTP 200，二进制音频；响应包含 `Cache-Control: no-store`。

**错误码**

| code | HTTP | 含义 |
|------|------|------|
| 40000 | 400 | 查询参数缺少 code |
| 401 | 401 | temp_token 缺失、过期或签名错误 |
| 40013 | 404 | code 无效、过期，或不属于该 temp_token |
| 50000 | 500 | Redis 或音频构建失败 |

**查询参数明细**

| 参数 | 类型 | 必填 | 说明 |
|---|---|---|---|
| `code` | string | 是 | 本次 report 返回的六位验证码 |
| `fmt` | string | 否 | wav 返回 WAV；省略或其他值返回裸 PCM |

---

<a id="post-v1devicetoken"></a>

### 获取设备登录凭证

**接口**：`POST /v1/device/token`

**调用方**：设备。

已持有 device_id + device_key 的设备，用 HMAC 签名换取正式 MQTT 连接 token。

**鉴权**： 无（HMAC 签名）

**请求头**

| 字段 | 必填 | 说明 |
|------|:--:|------|
| X-Device-Id | ✅ | 设备 ID |
| X-Timestamp | ✅ | Unix 秒级时间戳，与服务器偏差 ≤300s |
| X-Nonce | ✅ | 随机串，建议使用 16 位十六进制；300 秒内不可重复，服务端不限定为 16 位 |
| X-Signature | ✅ | `Base64(HMAC-SHA256(device_key, device_id + timestamp + nonce))` |
| X-MAC | 否 | 设备 MAC。带上才启用 device_id↔MAC 一致性校验（不一致→`6013`）与「同账号同 MAC 不能绑多个 device_id」校验（冲突→`6015`）；省略则跳过这两项校验 |

**无请求体**

**成功响应**（HTTP 200）

```jsonc
{
  "code": 200, // 业务码：本接口成功为 200
  "msg": "ok", // 结果说明，业务判断使用 code
  "data": { // 业务数据
    "mqtt_token": "<实际返回的 mqtt_token>" // 正式设备 JWT，用于 MQTT Password 和设备 HTTP Bearer
  }
}
```

**错误码**

| code | HTTP | 含义 | 设备动作 |
|------|------|------|---------|
| 6006 | 410 | 设备已解绑（user_id=0），需重新绑定 | 调用 Report（带签名 Header）获取验证码，重新走绑定流程 |
| 6008 | 401 | 任一 Header 字段为空、时间戳无效、签名不匹配、Nonce 重放；时间戳错误会返回“格式错误”或“设备与服务器时间偏差超过 300 秒” | 时间错误先同步设备时钟；其它情况检查 device_key 和签名算法 |
| 6013 | 403 | 带 X-MAC 且与设备已绑 MAC 不一致（疑似换 MAC/克隆） | 核对 X-MAC 与设备真实 MAC |
| 6015 | 409 | 带 X-MAC 且该 MAC 已绑定至本账号其它 device_id | 该 MAC 已在本账号其它设备绑定 |
| 50000 | 500 | 服务器内部错误 | 重试 |

> 签名算法：`Base64(HMAC-SHA256(device_key, device_id + timestamp + nonce))`

**签名示例 (C — mbedTLS)**

```c
#include <stddef.h>
#include <stdio.h>
#include <string.h>
#include <mbedtls/base64.h>
#include <mbedtls/md.h>

/* 成功返回 0；参数、缓冲区或加密操作失败返回 -1。
 * 调用方须提供秒级 timestamp 和每次请求不同的 nonce。
 * sig_out 至少 45 字节：32 字节 SHA-256 摘要编码为 44 字符，再加结束符。 */
int device_sign(const char *device_id, const char *device_key,
                const char *timestamp, const char *nonce,
                char *sig_out, size_t sig_size)
{
    if (device_id == NULL || device_key == NULL || timestamp == NULL ||
        nonce == NULL || sig_out == NULL || sig_size < 45 ||
        device_id[0] == '\0' || device_key[0] == '\0' ||
        timestamp[0] == '\0' || nonce[0] == '\0') {
        return -1;
    }
    sig_out[0] = '\0';

    /* 签名原文不含分隔符；检查截断，不能对不完整原文计算签名。 */
    char raw[256];
    int raw_len = snprintf(raw, sizeof(raw), "%s%s%s", device_id, timestamp, nonce);
    if (raw_len < 0 || (size_t)raw_len >= sizeof(raw)) {
        return -1;
    }
    const mbedtls_md_info_t *md = mbedtls_md_info_from_type(MBEDTLS_MD_SHA256);
    unsigned char digest[32];
    if (md == NULL || mbedtls_md_hmac(md,
            (const unsigned char *)device_key, strlen(device_key),
            (const unsigned char *)raw, (size_t)raw_len, digest) != 0) {
        return -1;
    }

    /* 编码的是二进制 HMAC 摘要，不是摘要的十六进制文本。 */
    size_t written = 0;
    if (mbedtls_base64_encode((unsigned char *)sig_out, sig_size,
                             &written, digest, sizeof(digest)) != 0 ||
        written >= sig_size) {
        return -1;
    }
    sig_out[written] = '\0';
    return 0;
}
```

**返回字段**

| 字段 | 类型 | 说明 |
|---|---|---|
| `data.mqtt_token` | string | 正式设备 JWT，用于 MQTT Password 和设备 HTTP Bearer 鉴权；有效期以 token 的 exp 为准 |

---

<a id="post-v1deviceprofile"></a>

### 上报设备能力

**接口**：`POST /v1/device/profile`

**调用方**：设备。

> **每个随请求提交的场景都会被整份替换。** 添加 `profiles.stream.controls` 时，须在同一份 `stream` 中带齐要保留的流 ID、编解码等媒体字段。只传 `controls` 会清除原有的流配置。若同时上报 `call` 或 `voip`，也须带齐该场景要保留的字段。未提交的场景保持原样。

`controls` 内可只配置部分字段，每个按键条目须指定 `slot`。未上报的槽位使用系统默认值，隐藏按键请显式设置 `"visible": false`。主人保存的配置按字段优先于设备上报值，恢复默认后使用设备上报的配置。

设备信息上报接口。请求体中的 `profiles` 提供媒体能力，供“我的设备 → 更多 → 设备信息”按场景展示。该接口不修改正在进行的通话或媒体协商参数。

**鉴权**：正式设备 `mqtt_token`。设备身份仅取自 JWT，不接受请求体中的 `device_id`；用户 token、临时 token、缺少过期时间或已过期的 token 返回 HTTP 401 + `code=401`。

```jsonc
{
  "hardware": { // 可选，设备自报的硬件标识；字符串由设备定义，服务端不解释
    "hw_rev": "1.3", // 可选，硬件修订
    "chip_model": "ESP32-S3", // 可选，芯片或 SoC 型号
    "board_model": "ESP32-S3-KORVO-2" // 可选，开发板或硬件平台型号
  },
  "firmware_family": "xiaotai", // 可选，当前固件来源
  "build_number": 112, // 可选，当前固件构建号
  "firmware_version": "1.4.2", // 可选，当前运行的固件版本
  "profiles": { // 按场景保存的设备媒体能力
    "stream": { // 实时查看场景；仅声明本机实际支持的能力
      "controls": {"dpad":{"visible":false},"keys":[{"slot":"k1","label":"开锁","mode":"confirm"}]},
      "up_audio_streamid": 10, // 可选，设备发送音频的流 ID
      "up_video_streamid": 11, // 可选，设备发送视频的流 ID
      "down_audio_streamid": 14, // 可选，设备接收对讲音频的流 ID
      "down_video_streamid": 15, // 可选，设备接收对讲视频的流 ID
      "up_audio_mt": ["alaw"], // 可选，设备发送音频的编码列表，按首选顺序排列
      "up_video_mt": ["h264"], // 可选，设备发送视频的编码；stream/call 为数组，voip 为单个字符串
      "down_audio_mt": ["alaw"], // 可选，设备接收音频的编码；stream/call 为数组，voip 为单个字符串
      "down_video_mt": ["h264"], // 可选，设备接收视频的编码；stream/call 为数组，voip 为单个字符串
      "audio_rate": 8000, // 可选，音频采样率，单位 Hz
      "audio_channels": 1, // 可选，声道数：1 或 2
      "camera_rotation": 0, // 可选，画面顺时针旋转角度：0、90、180、270
      "hor_mirror": false, // 可选，是否水平镜像
      "vert_mirror": false, // 可选，是否垂直镜像
      "aspect_ratio": "4:3", // 可选，画面宽高比；统一接口支持正数或宽:高字符串
      "object_fit": "contain" // 可选，画面缩放方式；voip 为 fill/contain，其他场景另支持 cover
    },
    "call": { // 设备通话场景；仅声明本机实际支持的能力
      "connection_proof_v1": true, // 可选，校验同端点设备互呼的连接凭证
      "up_audio_mt": ["alaw"], // 可选，设备发送音频的编码列表，按首选顺序排列
      "up_video_mt": ["h264"], // 可选，设备发送视频的编码；stream/call 为数组，voip 为单个字符串
      "down_audio_mt": ["opus", "amr"], // 可选，设备接收音频的编码；stream/call 为数组，voip 为单个字符串
      "down_video_mt": ["h264", "mjpeg"], // 可选，设备接收视频的编码；stream/call 为数组，voip 为单个字符串
      "audio_rate": 16000, // 可选，音频采样率，单位 Hz
      "audio_channels": 1, // 可选，声道数：1 或 2
      "camera_rotation": 0, // 可选，画面顺时针旋转角度：0、90、180、270
      "hor_mirror": false, // 可选，是否水平镜像
      "vert_mirror": false, // 可选，是否垂直镜像
      "aspect_ratio": "4:3", // 可选，画面宽高比；统一接口支持正数或宽:高字符串
      "object_fit": "contain" // 可选，画面缩放方式；voip 为 fill/contain，其他场景另支持 cover
    },
    "voip": { // 微信 VoIP 场景；仅声明本机实际支持的能力
      "screen_width": 640, // 可选，设备显示区域宽度，单位像素
      "screen_height": 480, // 可选，设备显示区域高度，单位像素
      "up_video_mt": "h264", // 可选，设备发送视频的编码；stream/call 为数组，voip 为单个字符串
      "down_video_mt": "mjpeg", // 可选，设备接收视频的编码；stream/call 为数组，voip 为单个字符串
      "up_audio_mt": "alaw", // 设备发送给微信小程序的音频编码，仅用于能力展示
      "down_audio_mt": "amr", // 可选，设备接收音频的编码；stream/call 为数组，voip 为单个字符串
      "audio_rate": 8000, // 可选，音频采样率，单位 Hz
      "audio_channels": 1, // 可选，声道数：1 或 2
      "camera_rotation": 90, // 可选，画面顺时针旋转角度：0、90、180、270
      "down_video_rotation": 1, // 可选，微信下行编码方向：0 默认、1 正向、2 保留旋转
      "aspect_ratio": 1.7777777778, // 可选，画面宽高比；统一接口支持正数或宽:高字符串
      "hor_mirror": true, // 可选，是否水平镜像
      "vert_mirror": false, // 可选，是否垂直镜像
      "object_fit": "contain", // 可选，画面缩放方式；voip 为 fill/contain，其他场景另支持 cover
      "video_res_mode": "fit_screen", // 可选，下行视频尺寸模式：auto/fit_screen/fill_screen
      "calling_timeout_sec": 30 // 可选，呼叫超时，1–300 秒
    }
  }
}
```

`profiles` 必须包含至少一个场景：`stream`（实时查看）、`call`（设备通话）、`voip`（微信 VoIP）。正文最大 16 KiB。每个场景的字段均可省略，未知字段和 `null` 被拒绝。服务端接受旧设备上报的 `no_video`，并在保存与返回能力时忽略该字段。历史字段 `stream.watch_lease_v1` 接受布尔值 `true` 或 `false`，随公开能力保留，不参与观看授权。`hardware.hw_rev`、`hardware.chip_model`、`hardware.board_model` 都是可选的硬件标识字符串。固件版本使用三段十进制数字 `x.y.z`，每段除 0 本身外不能以 0 开头。构建号单独放在 `build_number`。

| 字段 | 类型 | 适用场景 | 必填 | 说明 |
|---|---|---|:---:|---|
| `connection_proof_v1` | boolean | `call` | 否 | 是否支持同端点设备互呼的连接凭证校验。见[同端点连接校验](device-call.md#同端点连接校验) |
| `controls` | object | `stream` | 否 | 配置方向盘、中心键（名称 1～4 字）和 `k1`～`k7`（名称各 1～6 字）的操作模式与可见性。见[完整字段与约束](#put-v1userdeviceplayer-controls)和[硬件控制上报示例与指令协议](device-h5-live.md#硬件控制) |
| `up_audio_mt` | string[] | `stream`、`call` | 否 | 设备发送音频的编码，最多 8 项，按首选顺序排列 |
| `down_audio_mt` | string[] | `stream`、`call` | 否 | 设备接收音频的编码，最多 8 项，按首选顺序排列 |
| `up_audio_mt` | string | `voip` | 否 | 设备发送给微信小程序的音频编码，仅用于能力展示 |
| `down_audio_mt` | string | `voip` | 否 | 设备接收微信小程序音频的编码 |
| `up_video_mt` | string[] | `stream`、`call` | 否 | 设备发送视频的编码，最多 8 项。`stream` 按首选顺序排列；`call` 由服务端保序去重透传，互呼选码按固定优先级 `h265 > h264 > mjpeg`，见[视频能力透传与编码协商](device-call.md#4-视频能力透传与编码协商) |
| `down_video_mt` | string[] | `stream`、`call` | 否 | 设备接收视频的编码，最多 8 项。`stream` 按首选顺序排列；`call` 由服务端保序去重透传，互呼选码按固定优先级 `h265 > h264 > mjpeg`，见[视频能力透传与编码协商](device-call.md#4-视频能力透传与编码协商) |
| `up_video_mt` | string | `voip` | 否 | 设备发送给微信小程序的视频编码。`h264`、`h265`、`mjpeg` 或 `none`，省略等同于 `none` |
| `down_video_mt` | string | `voip` | 否 | 设备接收微信小程序视频的编码。微信 VoIP 支持 `h264`、`mjpeg` 或 `none`，省略等同于 `none` |
| `up_audio_streamid` | integer | `stream` | 否 | 设备发送音频的流 ID，0–15；`stream` 默认 10 |
| `up_video_streamid` | integer | `stream` | 否 | 设备发送视频的流 ID，0–15；`stream` 默认 11 |
| `down_audio_streamid` | integer | `stream` | 否 | 设备接收音频的流 ID，0–15；`stream` 默认 14 |
| `down_video_streamid` | integer | `stream` | 否 | 设备接收视频的流 ID，0–15；`stream` 默认 15 |
| `audio_rate` | integer | 全部 | 否 | 音频采样率：8000、16000、24000、32000、44100 或 48000 Hz |
| `audio_channels` | integer | 全部 | 否 | 音频声道数：1 或 2 |
| `camera_rotation` | integer | 全部 | 否 | 画面顺时针旋转角度：0、90、180 或 270 |
| `down_video_rotation` | integer | `voip` | 否 | 微信下行视频编码方向：`0` 使用默认行为，`1` 输出正向画面，`2` 保留旋转画面；默认 `0`，可省略 |
| `hor_mirror` | boolean | 全部 | 否 | 是否水平镜像 |
| `vert_mirror` | boolean | 全部 | 否 | 是否垂直镜像 |
| `aspect_ratio` | number 或 string | 全部 | 否 | 正数比例，或 `宽:高` 字符串；字符串中的宽、高为 1–9999 |
| `object_fit` | string | 全部 | 否 | `stream`、`call` 支持 `fill`、`contain`、`cover`；`voip` 支持 `fill`、`contain` |
| `screen_width` | integer | `voip` | 否 | 设备显示区域像素宽度，范围 1–16384 |
| `screen_height` | integer | `voip` | 否 | 设备显示区域像素高度，范围 1–16384 |
| `video_res_mode` | string | `voip` | 否 | 下行视频尺寸模式：`auto`、`fit_screen` 或 `fill_screen` |
| `calling_timeout_sec` | integer | `voip` | 否 | 呼叫超时秒数，范围 1–300 |

音频编码支持 `alaw`、`g711a`、`pcm`、`opus`、`amr`、`amr_nb`、`amr_wb`、`aac`；视频编码支持 `h264`、`h265`、`mjpeg`、`none`。`stream`、`call` 的编码字段也接受以逗号、斜杠、分号、竖线或空白分隔的字符串，服务端按分隔符转换为能力列表；`voip` 的编码字段只接受单个字符串。

新设备按场景上报实际可用的收发能力。同一硬件在不同场景中可使用不同编码。缺少硬件或该场景不支持对应能力时，省略相应的编码字段。

| 设备在该场景中的能力 | 上报字段 |
|---|---|
| 麦克风采集并发送声音 | `up_audio_mt` |
| 扬声器播放接收的声音 | `down_audio_mt` |
| 摄像头采集并发送画面 | `up_video_mt` |
| 解码并在屏幕上显示接收的画面 | `down_video_mt` |

`stream` 和 `call` 兼容旧设备传入空列表，各场景均兼容视频编码 `none`。两种写法都表示该方向没有可用编码。服务端使用上下行字段向探鸽云申请 VoIP 通话凭证时，会将缺省的视频方向填为 `none`。历史 VoIP 数据中的统一视频编码 `video_mt` 可补齐缺少方向编码的字段，旧版统一编码仍可用于签发凭证。

每次请求**完整替换携带场景的能力快照**，未携带的场景保留。`{"profiles":{"call":{}}}` 清除设备通话场景的已报字段。不要把同一场景拆成多次字段增量上报；同场景请求须串行，重试复用原快照。重复请求幂等；合并后的完整快照没有变化时，服务端不重复更新数据库。最后提交的不同快照生效，不同场景并发上报不会相互覆盖。

设备级元数据按字段更新：未携带 `firmware_family`、`hardware`、`build_number` 或 `firmware_version` 时保留已存值；`hardware` 中只携带一个型号时，另一个型号同样保留。只携带 `profiles` 的请求不修改设备元数据。这些值来自设备自报，适合展示、诊断和统计，不能单独作为鉴权、可信硬件识别或 OTA 包兼容性判断依据。

**响应**：成功为 HTTP 200，`{"code":200,"msg":"ok"}`。参数错误为 HTTP 400 + `40000`；设备不存在或已解绑为 HTTP 410 + `6006`；存储失败为 HTTP 500 + `50000`。已解绑设备不能写入，设备能力不包含用户信息，重绑后仍可展示并由设备重新上报覆盖。

用户设备列表、微信 VoIP 呼入和设备呼出均读取这里保存的 `profiles.voip`。设备应在上线后、接受微信来电前完成上报。

**顶层请求字段**

| 字段 | 类型 | 必填 | 说明 |
|---|---|---|---|
| `hardware` | object | 否 | 设备自报的硬件标识；省略时保留已存值 |
| `hardware.hw_rev` | string | 否 | 硬件修订，例如 `"1.3"`；省略保留已上报值 |
| `hardware.chip_model` | string | 否 | 芯片或 SoC 型号，任意字符串，服务端不解释 |
| `hardware.board_model` | string | 否 | 开发板或硬件平台型号，任意字符串，服务端不解释 |
| `firmware_family` | string | 否 | 当前固件来源，去除首尾空白后最多 128 个字符，区分大小写，不含控制字符。省略保留已存值，显式空串表示默认来源 |
| `build_number` | integer | 否 | 当前固件构建号，范围 0–4294967295，省略保留已存值 |
| `firmware_version` | string | 否 | 当前固件版本，例如 `1.4.2`。省略或传入无效值时保留已存版本，其他合法能力正常保存 |
| `profiles` | object | 是 | 场景快照集合，至少包含一个允许的场景 |
| `profiles.stream` | object | 三选一或多选 | 实时查看能力快照 |
| `profiles.call` | object | 三选一或多选 | 设备通话能力快照 |
| `profiles.voip` | object | 三选一或多选 | 微信 VoIP 能力快照 |

场景中 `up_*` 表示设备发送能力，`down_*` 表示设备接收能力。`audio_rate`、`audio_channels`、`camera_rotation`、`down_video_rotation` 为整数；`hor_mirror`、`vert_mirror` 为布尔值。`down_video_rotation` 缺省时按 `0` 处理。服务端只返回设备实际已报的 streamid，不补齐缺省字段；显式 `0` 保留。字段或整个场景缺失时，由客户端逐字段使用默认值：`stream` 上行音频/视频为 `10/11`、下行音频/视频为 `14/15`。四个 streamid 字段仅适用于 `stream` 场景。其他字段无隐式补全值。

设备在建立实时查看连接前通过 `profiles.stream` 上报 streamid，并使实际发送、接收、订阅及关键帧处理使用相同值。同一连接的音频与视频不能共用流 ID。客户端订阅 `up_*_streamid`，向设备发送时使用 `down_*_streamid`；值为 `0` 时不能当成缺省。Web 实时查看读取 `profiles.stream` 的上行音视频和下行音频 ID；当前页面不发送视频。上报不会改写设备固件的媒体参数，也不会切换现有连接；修改后应重新建立连接。

---

<a id="user-server"></a>

## 账号与设备管理

服务：`user-server`

面向 H5 浏览器和微信小程序，处理账号与设备管理。

**接口列表**

| 接口名称 | 调用方 | 方法 | 路径 | 鉴权要求与方式 |
|---|---|---|---|---|
| [获取人机验证配置](#get-v1configcaptcha) | Web、小程序 | GET | `/v1/config/captcha` | 无需登录鉴权 |
| [发送注册验证码](#post-v1usersend-code) | Web、小程序 | POST | `/v1/user/send-code` | 无需登录鉴权 |
| [验证注册邮箱验证码](#verify-registration-email-code) | Web、小程序 | POST | `/v1/user/register/verify-code` | 无需登录鉴权 |
| [验证注册短信验证码](#verify-registration-phone-code) | Web、小程序 | POST | `/v1/user/phone/register/verify-code` | 无需登录鉴权 |
| [注册账号](#post-v1userregister) | Web、小程序 | POST | `/v1/user/register` | 无需登录；邮箱验证码校验 |
| [登录账号](#post-v1userlogin) | Web、小程序 | POST | `/v1/user/login` | 无需登录鉴权 |
| [发送密码重置验证码](#post-v1userpassword-resetsend-code) | Web、小程序 | POST | `/v1/user/password-reset/send-code` | 无需登录鉴权 |
| [重置密码](#post-v1userpassword-reset) | Web、小程序 | POST | `/v1/user/password-reset` | 无需登录；邮箱验证码校验 |
| [获取注册短信验证码](#post-v1userphonesend-code) | Web、小程序 | POST | `/v1/user/phone/send-code` | 无需登录；人机验证 |
| [注册手机号账号](#post-v1userphoneregister) | Web、小程序 | POST | `/v1/user/phone/register` | 无需登录；短信验证码校验 |
| [手机号密码登录](#post-v1userphonelogin) | Web、小程序 | POST | `/v1/user/phone/login` | 无需登录；人机验证 |
| [获取找回短信验证码](#post-v1userphonepassword-resetsend-code) | Web、小程序 | POST | `/v1/user/phone/password-reset/send-code` | 无需登录；人机验证 |
| [重置手机号账号密码](#post-v1userphonepassword-reset) | Web、小程序 | POST | `/v1/user/phone/password-reset` | 无需登录；短信验证码校验 |
| [查询设备绑定额度](#get-v1userquota) | Web、小程序 | GET | `/v1/user/quota` | 必需：用户 JWT（user_jwt） |
| [查询我的设备](#get-v1userdevicelist) | Web、小程序 | GET | `/v1/user/device/list` | 必需：用户 JWT（user_jwt） |
| [查询收到的设备](#get-shared-devices) | Web、小程序 | GET | `/v1/user/device/shares` | 必需：用户 JWT（user_jwt） |
| [查询设备分享记录](#get-device-share-management) | Web、小程序 | GET | `/v1/user/device/shares/manage` | 必需：用户 JWT（user_jwt） |
| [创建分享邀请](#post-device-share-invite) | Web、小程序 | POST | `/v1/user/device/shares/invites` | 必需：用户 JWT（user_jwt） |
| [预览分享邀请](#post-device-share-preview) | Web、小程序 | POST | `/v1/user/device/shares/preview` | 必需：用户 JWT（user_jwt） |
| [领取共享设备](#post-device-share-claim) | Web、小程序 | POST | `/v1/user/device/shares/claim` | 必需：用户 JWT（user_jwt） |
| [取消未领取邀请](#delete-device-share-invite) | Web、小程序 | DELETE | `/v1/user/device/shares/invites/:id` | 必需：用户 JWT（user_jwt） |
| [撤销已授予访问](#delete-device-share-grant) | Web、小程序 | DELETE | `/v1/user/device/shares/grants/:id` | 必需：用户 JWT（user_jwt） |
| [退出收到的分享](#delete-received-device-share) | Web、小程序 | DELETE | `/v1/user/device/shares/received/:id` | 必需：用户 JWT（user_jwt） |
| [修改设备名称](#put-v1userdevicename) | Web、小程序 | PUT | `/v1/user/device/name` | 必需：用户 JWT（user_jwt） |
| [通过验证码绑定设备](#post-v1userdevicebind) | Web、小程序 | POST | `/v1/user/device/bind` | 必需：用户 JWT（user_jwt） |
| [通过设备 ID 绑定](#post-v1userdevicebind-by-id) | Web、小程序 | POST | `/v1/user/device/bind-by-id` | 必需：用户 JWT（user_jwt） |
| [解绑设备](#delete-v1userdevicereset) | Web、小程序 | DELETE | `/v1/user/device/reset` | 必需：用户 JWT（user_jwt） |
| [强制解绑设备（内部）](#post-v1internaldevicesforceunbind) | 内部服务 | POST | `/v1/internal/devices/force-unbind` | 必需：内部密钥（X-Internal-Key） |
| [获取实时音视频凭证](#get-v1userdevicertc-token) | Web、小程序 | GET | `/v1/user/device/rtc-token` | 必需：用户 JWT（user_jwt） |
| [保存播放页控制配置](#put-v1userdeviceplayer-controls) | Web、小程序 | PUT | `/v1/user/device/player-controls` | 必需：用户 JWT（user_jwt） |
| [创建实时查看会话](#post-v1userdevicewatch) | Web、小程序 | POST | `/v1/user/device/watch` | 必需：用户 JWT（user_jwt） |
| [查询已上架开发板](#get-v1boards) | Web | GET | `/v1/boards` | 无需登录鉴权 |
| [查询开发板详情](#get-v1boardsslug) | Web | GET | `/v1/boards/:slug` | 无需登录鉴权 |
| [读取开发板图片](#get-v1board-imagesname) | Web | GET | `/v1/board-images/:name` | 无需登录鉴权 |
| [获取顶部导航链接](#get-v1confignavigation) | Web | GET | `/v1/config/navigation` | 无需登录鉴权 |
| [获取官网公开配置](#get-v1configsite) | Web | GET | `/v1/config/site` | 无需登录鉴权 |
| [查询当前账号](#get-v1userme) | Web、小程序 | GET | `/v1/user/me` | 必需：用户 JWT（user_jwt） |

<a id="get-v1configcaptcha"></a>

### 获取人机验证配置

**接口**：`GET /v1/config/captcha`

**调用方**：Web、小程序。

获取当前人机验证 Provider 及其可公开的控件配置，用于初始化客户端控件。

**鉴权**： 无

**无请求参数**

**成功响应**（HTTP 200）

```jsonc
{
  "code": 200, // 业务码：本接口成功为 200
  "msg": "ok", // 结果说明，业务判断使用 code
  "data": { // 业务数据
    "provider": "yidun", // 当前人机验证提供方标识
    "enabled": true, // 是否启用人机验证
    "public_config": { // 提供方的公开控件参数，无密钥
      "captcha_id": "<实际返回的 captcha_id>", // 配置验证码控件 ID 时返回
      "mini_program_captcha_id": "<按实际配置返回的小程序控件ID>" // 可选，单独配置的小程序控件 ID
    },
    "captcha_id": "<实际返回的 captcha_id>" // 兼容旧客户端的控件 ID；未配置时为空
  }
}
```

`public_config` 仅包含可下发给客户端的配置，绝不包含密钥。`captcha_id` 为易盾兼容字段；新客户端应读取 `provider`、`enabled` 和 `public_config`。

**返回字段**

| 字段 | 类型 | 说明 |
|---|---|---|
| `data.provider` | string | 当前人机验证提供方标识 |
| `data.enabled` | boolean | 是否启用人机验证 |
| `data.public_config` | object<string,string> | 提供方的公开控件参数，无密钥 |
| `data.public_config.captcha_id` | string | 配置验证码控件 ID 时返回 |
| `data.captcha_id` | string | 兼容旧客户端的控件 ID；未配置时为空 |

---

<a id="user-code-limits"></a>

### 用户验证码发送限制 / Verification code limits

- 注册和找回密码共用同一渠道的目标、IP 和全站额度，邮件与短信分别计数。默认每个目标冷却 60 秒，每 15 分钟单目标 5 次、单 IP 20 次，每 24 小时单目标 10 次、单 IP 200 次。全站邮件每分钟 30 次、24 小时 2000 次，短信分别为 20 次、1000 次。实际值由后台配置。各固定窗口从首次准入起算。邮箱本地部分的 `+tag` 只在限流时归并，收件和账号仍使用完整邮箱。
- 触发限额返回 HTTP 429 和业务码 `429`，`Retry-After` 为所有阻断窗口中最长剩余时间向上取整的秒数。拒绝不扣其他额度。队列繁忙也可返回 429，不保证附带该响应头。
- 周期轮询或收到 Pub/Sub 通知后读取 Admin 配置时遇连接故障、超时或 HTTP 5xx，仅当前有效且启用的人机验证继续生效。否则邮箱登录和发码均返回 503，直到恢复合法配置。
- 发码必须通过人机验证。关闭、配置缺失或不可用时返回 HTTP 503 和业务码 `503`。短信还要求启用网易易盾与短信渠道。找回密码受理返回 HTTP 200 和 `{"code":200,"msg":"ok"}`，后台仅向已注册且正常的账号投递，响应不指示账号状态。

Registration and password reset share limits within each channel. Defaults per destination are a 60-second cooldown, 5 requests per 15 minutes and 10 per 24 hours. Each IP gets 20 per 15 minutes and 200 per 24 hours. Site-wide limits per minute and per 24 hours are 30 and 2000 for email, 20 and 1000 for SMS. Email tags after the first plus sign count toward the base address for throttling only. HTTP 429 includes the longest remaining quota delay rounded up to whole seconds in `Retry-After`. Queue saturation can also return 429 without this header.

During periodic or Pub/Sub-triggered Admin refreshes, connection failures, timeouts and HTTP 5xx preserve an active CAPTCHA verifier. Without one, email login and code requests return 503 until valid configuration is available.

Code requests require CAPTCHA. Disabled or unavailable CAPTCHA returns HTTP 503. SMS requires YiDun. Only an explicit disabled setting allows email password login without CAPTCHA. Missing or invalid configuration also blocks login with 503. Admission returns HTTP 200 regardless of account status. Registration SMS delivery is independent of account status. Password reset codes are sent asynchronously only to registered, active accounts.

<a id="post-v1usersend-code"></a>

### 发送注册验证码

**接口**：`POST /v1/user/send-code`

**调用方**：Web、小程序。

发送邮箱验证码（注册前调用）。见[用户验证码发送限制](#user-code-limits)。

**鉴权**： 无

**请求头**

| 字段 | 必填 | 说明 |
|------|:--:|------|
| Content-Type | ✅ | `application/json` |

**请求体**

| 字段 | 类型 | 必填 | 说明 |
|------|------|:--:|------|
| email | string | ✅ | 接收验证码的邮箱地址 |
| captcha | object | | 通用人机验证载荷，旧版易盾兼容字段可替代 |
| captcha.provider | string | | 签发验证票据的 Provider |
| captcha.token | string | | Provider 返回的验证票据 |
| captcha.metadata | object | | Provider 所需的非敏感附加字段 |
| captcha_id / validate / user | string | | 易盾兼容字段；新接入请使用 `captcha` |

**请求示例**

```jsonc
{
  "email": "user@example.com", // 必填，接收验证码的邮箱地址
  "captcha": { // 通用人机验证载荷，旧版易盾兼容字段可替代
    "provider": "yidun", // 人机验证提供方标识
    "token": "<客户端验证控件返回的票据>", // 验证控件返回的一次性票据
    "metadata": { // 提供方要求的附加参数，值为字符串
      "captcha_id": "<公开配置返回的控件ID>" // 易盾校验使用的控件 ID，取自公开配置；其他提供方按实际要求填写
    }
  }
}
```

**易盾兼容请求示例**（供旧客户端使用；新接入使用上面的 `captcha` 对象）：

```jsonc
{
  "email": "user@example.com", // 必填，接收验证码的邮箱地址
  "captcha_id": "<易盾控件ID>", // 易盾兼容字段，控件 ID
  "validate": "<易盾验证票据>", // 易盾兼容字段，控件返回的验证票据
  "user": "example-user" // 易盾兼容字段，用户标识
}
```

**成功响应**（HTTP 200）

```jsonc
{
  "code": 200, // 业务码：本接口成功为 200
  "msg": "ok" // 结果说明，业务判断使用 code
}
```

**错误码**

| code | HTTP | 含义 |
|------|------|------|
| 40000 | 400 | 请求体 JSON 解析失败或 email 格式无效 |
| 40012 | 400 | 人机验证失败 |
| 503 | 503 | 图形验证码服务暂不可用，请稍后重试 |
| 429 | 429 | 触发[用户验证码发送限制](#user-code-limits)，按 `Retry-After` 等待 |
| 50000 | 500 | 邮件发送失败或服务器内部错误 |

---

<a id="verify-registration-email-code"></a>

### 验证注册邮箱验证码

**接口**：`POST /v1/user/register/verify-code`

**调用方**：Web、小程序。

请求体包含 `email` 和 6 位验证码字符串 `code`，保留前导零。成功返回 HTTP 200 + `200`，`data.registration_token` 为注册凭证字符串。

验证码在验证成功后即作废。注册凭证从签发起有效 5 分钟，绑定当前邮箱，只可完成一次注册。凭证过期或已使用时，重新获取验证码。请勿记录或持久化注册凭证。

| code | HTTP | 含义 |
|---|---|---|
| 40000 | 400 | JSON 格式或必填字段校验失败 |
| 40013 | 400 | 验证码无效、过期或已使用 |
| 4090 | 409 | 验证码已验证，但该邮箱已注册 |
| 429 | 429 | 同一邮件验证码最多尝试 5 次，同一 IP 在验证码有效期内最多尝试 30 次，与直接使用验证码注册共享限制 |
| 50000 | 500 | 服务器内部错误 |

---

<a id="post-v1userregister"></a>

### 注册账号

**接口**：`POST /v1/user/register`

**调用方**：Web、小程序。

使用注册凭证或邮箱验证码注册新用户。

**鉴权**： 无

**请求头**

| 字段 | 必填 | 说明 |
|------|:--:|------|
| Content-Type | ✅ | `application/json` |

**请求体**

| 字段 | 类型 | 必填 | 说明 |
|------|------|:--:|------|
| email | string | ✅ | 邮箱地址 |
| password | string | ✅ | 密码，最少 6 位 |
| code | string | 二选一 | 邮箱收到的 6 位验证码 |
| registration_token | string | 二选一 | [独立验码](#verify-registration-email-code)返回的邮箱注册凭证 |

**请求示例**

```jsonc
{
  "email": "user@example.com", // 必填，邮箱地址
  "password": "ExamplePassword123!", // 必填，密码，最少 6 位
  "code": "386236" // 必填，注册邮箱收到的六位验证码
}
```

**成功响应**（HTTP 200）

```jsonc
{
  "code": 200, // 业务码：本接口成功为 200
  "msg": "ok", // 结果说明，业务判断使用 code
  "data": { // 业务数据
    "token": "<实际返回的 token>", // 用户 JWT，供后续 Bearer 鉴权使用
    "user_id": 1 // 注册账号的数字 ID
  }
}
```

> `token` 为后续鉴权接口的 Bearer JWT，包含 `user_id`、`auth_revision`、`iat` 和 `exp`。新用户的设备绑定额度取注册时生效的 `user-server.service.quota_per_user`；未发布后台配置时读取 YAML，默认值为 10。账号状态、密码或认证版本变化时，仅该用户的旧令牌失效；缺少 `auth_revision` 的历史令牌按初始版本 1 兼容处理。

**错误码**

| code | HTTP | 含义 |
|------|------|------|
| 40000 | 400 | 请求体 JSON 解析失败或字段校验不通过 |
| 40013 | 400 | 验证码或注册凭证无效、过期或已使用 |
| 429 | 429 | 邮箱验证码校验达到次数限制，与独立验码接口共享账号及 IP 计数 |
| 4090 | 409 | 该邮箱已注册 |
| 50000 | 500 | 服务器内部错误 |

**返回字段说明**

| 字段 | 类型 | 说明 |
|---|---|---|
| `data.token` | string | 用户 JWT，供后续 Bearer 鉴权使用 |
| `data.user_id` | integer | 注册账号的数字 ID |

---

<a id="post-v1userlogin"></a>

### 登录账号

**接口**：`POST /v1/user/login`

**调用方**：Web、小程序。

邮箱密码登录。仅服务端明确关闭人机验证时免验证。启用时必须提交有效票据，配置缺失、无效或服务不可用时返回 503。

**鉴权**： 无

**请求头**

| 字段 | 必填 | 说明 |
|------|:--:|------|
| Content-Type | ✅ | `application/json` |

**请求体**

| 字段 | 类型 | 必填 | 说明 |
|------|------|:--:|------|
| email | string | ✅ | 邮箱地址 |
| password | string | ✅ | 密码 |
| captcha | object | | 通用人机验证载荷，字段含义同发送验证码接口 |
| captcha_id / validate / user | string | | 易盾兼容字段；新接入请使用 `captcha` |

**请求示例**

```jsonc
{
  "email": "user@example.com", // 必填，邮箱地址
  "password": "ExamplePassword123!", // 必填，密码
  "captcha": { // 启用时必填，通用人机验证载荷，字段含义同发送验证码接口
    "provider": "yidun", // 人机验证提供方标识
    "token": "<客户端验证控件返回的票据>", // 验证控件返回的一次性票据
    "metadata": { // 提供方要求的附加参数，值为字符串
      "captcha_id": "<公开配置返回的控件ID>" // 易盾校验使用的控件 ID，取自公开配置；其他提供方按实际要求填写
    }
  }
}
```

**易盾兼容请求示例**（供旧客户端使用；新接入使用上面的 `captcha` 对象）：

```jsonc
{
  "email": "user@example.com", // 必填，邮箱地址
  "password": "ExamplePassword123!", // 必填，密码
  "captcha_id": "<易盾控件ID>", // 易盾兼容字段，控件 ID
  "validate": "<易盾验证票据>", // 易盾兼容字段，控件返回的验证票据
  "user": "example-user" // 易盾兼容字段，用户标识
}
```

**成功响应**（HTTP 200）

```jsonc
{
  "code": 200, // 业务码：本接口成功为 200
  "msg": "ok", // 结果说明，业务判断使用 code
  "data": { // 业务数据
    "token": "<实际返回的 token>", // 用户 JWT，过期时间取自 exp
    "user_id": 1 // 当前账号的数字 ID
  }
}
```

**错误码**

| code | HTTP | 含义 |
|------|------|------|
| 40000 | 400 | 请求体 JSON 解析失败或字段校验不通过 |
| 40012 | 400 | 人机验证失败 |
| 503 | 503 | 图形验证码服务暂不可用，请稍后重试 |
| 4091 | 401 | 帐号不存在或密码错误 |
| 4093 | 403 | 密码正确，但帐号已停用 |
| 429 | 429 | 15 分钟内，同一来源 IP 对同一邮箱最多保留 10 次失败，同一来源 IP 全部邮箱合计最多保留 40 次失败。正在校验的请求临时占用名额，密码验证通过后释放。换用其他来源 IP 时使用该来源自己的计数 |
| 50000 | 500 | 服务器内部错误 |

**返回字段说明**

| 字段 | 类型 | 说明 |
|---|---|---|
| `data.token` | string | 用户 JWT，过期时间取自 exp |
| `data.user_id` | integer | 当前账号的数字 ID |

**人机验证子字段**

| 字段 | 类型 | 说明 |
|---|---|---|
| `captcha.provider` | string | 票据提供方 |
| `captcha.token` | string | 验证控件返回的票据 |
| `captcha.metadata` | object<string,string> | 提供方所需附加参数，值为字符串 |

仅服务端明确关闭人机验证时，邮箱密码登录才可省略人机验证载荷。配置缺失或非法时返回 HTTP 503。

---

<a id="post-v1userpassword-resetsend-code"></a>

### 发送密码重置验证码

**接口**：`POST /v1/user/password-reset/send-code`

**调用方**：Web、小程序。

发送找回密码的邮箱验证码。通过格式、人机验证和限频检查后异步受理，只有正常账号会收到邮件。邮箱注册状态在提交有效验证码后才返回。未收到邮件时可在冷却结束后重试。

**鉴权**： 无

**请求头**

| 字段 | 必填 | 说明 |
|------|:--:|------|
| Content-Type | ✅ | `application/json` |

**请求体**

| 字段 | 类型 | 必填 | 说明 |
|------|------|:--:|------|
| email | string | ✅ | 注册邮箱地址 |
| captcha | object | | 通用人机验证载荷，字段含义同发送验证码接口 |
| captcha_id / validate / user | string | | 易盾兼容字段；新接入请使用 `captcha` |

**请求示例**

```jsonc
{
  "email": "user@example.com", // 必填，注册邮箱地址
  "captcha": { // 通用人机验证载荷，字段含义同发送验证码接口
    "provider": "yidun", // 人机验证提供方标识
    "token": "<客户端验证控件返回的票据>", // 验证控件返回的一次性票据
    "metadata": { // 提供方要求的附加参数，值为字符串
      "captcha_id": "<公开配置返回的控件ID>" // 易盾校验使用的控件 ID，取自公开配置；其他提供方按实际要求填写
    }
  }
}
```

**易盾兼容请求示例**（供旧客户端使用；新接入使用上面的 `captcha` 对象）：

```jsonc
{
  "email": "user@example.com", // 必填，注册邮箱地址
  "captcha_id": "<易盾控件ID>", // 易盾兼容字段，控件 ID
  "validate": "<易盾验证票据>", // 易盾兼容字段，控件返回的验证票据
  "user": "example-user" // 易盾兼容字段，用户标识
}
```

**成功响应**（HTTP 200）

```jsonc
{
  "code": 200, // 业务码：本接口成功为 200
  "msg": "ok" // 结果说明，业务判断使用 code
}
```

**错误码**

| code | HTTP | 含义 |
|------|------|------|
| 40000 | 400 | 请求体 JSON 解析失败或 email 格式无效 |
| 40012 | 400 | 人机验证失败 |
| 503 | 503 | 图形验证码服务暂不可用，请稍后重试 |
| 429 | 429 | 邮件处理繁忙，或触发[用户验证码发送限制](#user-code-limits)，按 `Retry-After` 等待 |
| 50000 | 500 | 服务器内部错误 |

---

<a id="post-v1userpassword-reset"></a>

### 重置密码

**接口**：`POST /v1/user/password-reset`

**调用方**：Web、小程序。

使用找回密码验证码设置新密码。验证码仅可使用一次，且不能用于注册。

**鉴权**： 无

**请求头**

| 字段 | 必填 | 说明 |
|------|:--:|------|
| Content-Type | ✅ | `application/json` |

**请求体**

| 字段 | 类型 | 必填 | 说明 |
|------|------|:--:|------|
| email | string | ✅ | 注册邮箱地址 |
| password | string | ✅ | 新密码，最少 6 位 |
| code | string | ✅ | 找回密码邮件中的 6 位验证码 |

**请求示例**

```jsonc
{
  "email": "user@example.com", // 必填，注册邮箱地址
  "password": "NewExamplePassword123!", // 必填，新密码，最少 6 位
  "code": "386236" // 必填，找回密码邮件中的六位验证码
}
```

**成功响应**（HTTP 200）

```jsonc
{
  "code": 200, // 业务码：本接口成功为 200
  "msg": "ok" // 结果说明，业务判断使用 code
}
```

**错误码**

| code | HTTP | 含义 |
|------|------|------|
| 40000 | 400 | 请求体 JSON 解析失败或字段校验不通过 |
| 40013 | 400 | 验证码无效或已过期 |
| 4092 | 404 | 验证码有效，但帐号尚未注册 |
| 4093 | 403 | 验证码有效，但帐号已停用 |
| 429 | 429 | 同一注册邮箱尝试超过 5 次，或同一 IP 尝试超过 20 次；限制窗口为验证码有效期 |
| 50000 | 500 | 服务器内部错误 |

---

<a id="phone-auth"></a>

### 手机号认证

`phone` 只接受中国大陆移动号码。可使用 11 位号码或带 `+86`、`0086`、`86` 前缀的号码，服务端统一保存为 `+86` 加 11 位号码。其他地区使用邮箱注册、登录和找回密码。手机号账号与邮箱账号独立。

客户端在注册发码、验码和最终注册请求中通过 `Accept-Language` 声明当前应用语言。首选语言为 `en` 或 `en-*` 时，这三个手机号注册接口返回 HTTP 400、业务码 `40015`，客户端应引导用户使用邮箱。最终注册的 `code` 和 `registration_token` 两种方式均适用。使用标准 `Accept-Language`，按权重从高到低选取第一个可接受语言。格式无效时返回 HTTP 400、业务码 `40000`。中文、其他非英语首选语言及未声明语言的客户端可使用手机号注册。手机号登录与找回密码接受所有语言，继续使用各自的验证方式。

`captcha` 使用[人机验证配置](#get-v1configcaptcha)给出的网易易盾组件，提交 `provider`（`yidun`）、`token` 和 `metadata.captcha_id`。验证码请求成功表示已受理，受理响应与账号状态无关。短信异步发送，注册验证码投递不受账号状态影响，找回密码验证码仅投递给已注册且正常的账号。注册或找回时，服务端在验证有效验证码后返回账号状态。

`code` 为 6 位数字字符串，包含前导零。验证码按用途和号码分别校验，有效期 5 分钟，最多允许 5 次错误尝试，成功后立即作废。注册和找回共用[短信发送限额](#user-code-limits)。密码至少 6 个字符，编码后最多 72 字节。重置密码会使旧登录凭证失效。

| code | HTTP | 含义 |
|---|---|---|
| `40000` | 400 | JSON 格式或密码长度不符合要求 |
| `40012` | 400 | 人机凭证无效，请重新验证 |
| `40013` | 400 | 验证码错误、过期或已使用 |
| `40014` | 400 | 请输入中国大陆手机号，其他地区请使用邮箱 |
| `40015` | 400 | 英语注册须使用邮箱 |
| `4091` | 401 | 帐号不存在或密码错误 |
| `4092` | 404 | 找回验证码有效，但帐号尚未注册 |
| `4093` | 403 | 密码或找回验证码有效，但帐号已停用 |
| `429` | 429 | 发送或验证请求过多，请稍后重试 |
| `503` | 503 | 人机验证或短信服务未就绪 |
| `50000` | 500 | 服务器内部错误 |

<a id="post-v1userphonesend-code"></a>

#### 获取注册短信验证码

**接口**：`POST /v1/user/phone/send-code`

**调用方**：Web、小程序。

请求提交 `phone`、`captcha`。成功受理返回 HTTP 200 + `200`，省略 `data`。429 与 503 见[用户验证码发送限制](#user-code-limits)。

<a id="verify-registration-phone-code"></a>

#### 验证注册短信验证码

**接口**：`POST /v1/user/phone/register/verify-code`

**调用方**：Web、小程序。

请求提交 `phone` 和 6 位验证码字符串 `code`，保留前导零。同一 IP 在 5 分钟内最多验证 30 次。成功返回 HTTP 200 + `200`，`data.registration_token` 为注册凭证字符串。

验证码验证成功后，若该手机号已注册，返回 HTTP 409 + `4090`。

验证码在验证成功后即作废。注册凭证从签发起有效 5 分钟，绑定当前手机号，只可完成一次注册。凭证过期或已使用时，重新获取验证码。请勿记录或持久化注册凭证。

<a id="post-v1userphoneregister"></a>

#### 注册手机号账号

**接口**：`POST /v1/user/phone/register`

**调用方**：Web、小程序。

请求提交 `phone`、`password`，并在注册短信 `code` 和[独立验码](#verify-registration-phone-code)返回的 `registration_token` 中任选一项。凭证无效、过期或已使用时返回 `40013`。成功返回 HTTP 200 + `200`，`data` 包含用户 JWT `token` 和数字 `user_id`。

凭证验证通过但手机号已注册时返回 HTTP 409 + `4090`。

<a id="post-v1userphonelogin"></a>

#### 手机号密码登录

**接口**：`POST /v1/user/phone/login`

**调用方**：Web、小程序。

请求提交 `phone`、`password`、`captcha`。同一帐号 15 分钟最多尝试 10 次，同一 IP 最多尝试 40 次。成功返回 HTTP 200 + `200`，`data` 包含用户 JWT `token` 和数字 `user_id`。

<a id="post-v1userphonepassword-resetsend-code"></a>

#### 获取找回短信验证码

**接口**：`POST /v1/user/phone/password-reset/send-code`

**调用方**：Web、小程序。

请求提交 `phone`、`captcha`。成功受理返回 HTTP 200 + `200`，省略 `data`。429 与 503 见[用户验证码发送限制](#user-code-limits)。

<a id="post-v1userphonepassword-reset"></a>

#### 重置手机号账号密码

**接口**：`POST /v1/user/phone/password-reset`

**调用方**：Web、小程序。

请求提交 `phone`、找回短信 `code`、新 `password`。验证码错误、过期或已使用时返回 `40013`；验证码有效时根据帐号状态返回 `4092` 或 `4093`。成功返回 HTTP 200 + `200`，省略 `data`。

### 用户接口鉴权

```
Authorization: Bearer <user_jwt>
```

用户接口使用 register / login 返回的 `token`，含 `user_id` claim。缺失或无效返回 **401**；公开配置接口无需鉴权，以各接口说明为准。

---

<a id="get-v1userquota"></a>

### 查询设备绑定额度

**接口**：`GET /v1/user/quota`

**调用方**：Web、小程序。

查询当前用户剩余设备配额。

**鉴权**： ✅

**无请求体**

**成功响应**（HTTP 200）

```jsonc
{
  "code": 200, // 业务码：本接口成功为 200
  "msg": "ok", // 结果说明，业务判断使用 code
  "data": { // 业务数据
    "quota": 8 // 当前用户剩余可绑定设备数
  }
}
```

**错误码**

| code | HTTP | 含义 |
|------|------|------|
| 401 | 401 | 未登录或 token 无效 |
| 50000 | 500 | 服务器内部错误 |

**返回字段说明**

| 字段 | 类型 | 说明 |
|---|---|---|
| `data.quota` | integer | 当前用户剩余可绑定设备数 |

**请求参数**：无。

---

<a id="get-v1userdevicelist"></a>

### 查询我的设备

**接口**：`GET /v1/user/device/list`

**调用方**：Web、小程序。

响应设备条目的 `firmware_family`、`build_number`、`hardware`、`firmware_version` 和 `profiles` 来自 device-server 的设备信息上报接口。`profiles` 按业务场景提供明确上报的媒体字段，包含可选的 `stream`、`call`、`voip` 对象。没有场景键时表示该场景能力未上报，不能从其他场景补值。媒体字段只出现在 `profiles` 中；设备未上报的硬件或固件字段省略。

可选对象 `profiles.stream.controls` 仅适用于实时查看，字段和校验见[播放页控制配置](#put-v1userdeviceplayer-controls)。

获取当前用户已绑定设备列表（含在线状态）。

**鉴权**： ✅

**无请求体**

**成功响应**（HTTP 200）

```jsonc
{
  "code": 200, // 业务码：本接口成功为 200
  "msg": "ok", // 结果说明，业务判断使用 code
  "data": [ // 业务数据
    {
      "device_id": "TIRZ00000001", // 设备 ID
      "device_name": "客厅学习机", // 用户设置的设备名称；新绑定默认空字符串，VoIP 授权前应先设置
      "status": 1, // 固定为 1，表示已绑定
      "mac": "AA:BB:CC:DD:EE:FF", // 设备 MAC 地址
      "bind_time": "2026-06-18T12:00:00", // 绑定时间，格式 YYYY-MM-DDTHH:MM:SS；无记录时为 null
      "online": true, // 设备当前是否在线
      "hardware": { // 可选，设备自报的硬件标识
        "hw_rev": "1.3", // 可选，硬件修订
        "chip_model": "ESP32-S3", // 可选，芯片或 SoC 型号
        "board_model": "ESP32-S3-KORVO-2" // 可选，开发板或硬件平台型号
      },
      "firmware_version": "1.4.2", // 可选，设备自报的固件版本
      "profiles": { // 按场景保存的设备媒体能力
        "stream": { // 实时查看场景；仅声明本机实际支持的能力
          "up_audio_mt": ["alaw"], // 设备发送音频的编码列表，按首选顺序排列
          "up_video_mt": ["h264"], // 设备发送视频的编码；stream/call 为数组，voip 为单个字符串
          "down_audio_mt": ["alaw"], // 设备接收音频的编码；stream/call 为数组，voip 为单个字符串
          "down_video_mt": ["h264"], // 设备接收视频的编码；stream/call 为数组，voip 为单个字符串
          "audio_rate": 8000, // 音频采样率，单位 Hz
          "audio_channels": 1, // 声道数：1 或 2
          "camera_rotation": 0, // 画面顺时针旋转角度：0、90、180、270
          "hor_mirror": false, // 是否水平镜像
          "vert_mirror": false, // 是否垂直镜像
          "aspect_ratio": "4:3", // 画面宽高比；统一接口支持正数或宽:高字符串
          "object_fit": "contain" // 画面缩放方式；voip 为 fill/contain，其他场景另支持 cover
        },
        "call": { // 设备通话场景；仅声明本机实际支持的能力
          "up_audio_mt": ["alaw"], // 设备发送音频的编码列表，按首选顺序排列
          "up_video_mt": ["h264"], // 设备发送视频的编码；stream/call 为数组，voip 为单个字符串
          "down_audio_mt": ["opus", "amr"], // 设备接收音频的编码；stream/call 为数组，voip 为单个字符串
          "down_video_mt": ["h264", "mjpeg"], // 设备接收视频的编码；stream/call 为数组，voip 为单个字符串
          "audio_rate": 16000, // 音频采样率，单位 Hz
          "audio_channels": 1, // 声道数：1 或 2
          "camera_rotation": 0, // 画面顺时针旋转角度：0、90、180、270
          "hor_mirror": false, // 是否水平镜像
          "vert_mirror": false, // 是否垂直镜像
          "aspect_ratio": "4:3", // 画面宽高比；统一接口支持正数或宽:高字符串
          "object_fit": "contain" // 画面缩放方式；voip 为 fill/contain，其他场景另支持 cover
        },
        "voip": { // 微信 VoIP 场景；仅声明本机实际支持的能力
          "screen_width": 640, // 设备显示区域宽度，单位像素
          "screen_height": 480, // 设备显示区域高度，单位像素
          "up_video_mt": "h264", // 设备发送视频的编码；stream/call 为数组，voip 为单个字符串
          "down_video_mt": "mjpeg", // 设备接收视频的编码；stream/call 为数组，voip 为单个字符串
          "up_audio_mt": "alaw", // 设备发送给微信小程序的音频编码，仅用于能力展示
          "down_audio_mt": "amr", // 设备接收音频的编码；stream/call 为数组，voip 为单个字符串
          "audio_rate": 8000, // 音频采样率，单位 Hz
          "audio_channels": 1, // 声道数：1 或 2
          "camera_rotation": 90, // 画面顺时针旋转角度：0、90、180、270
          "down_video_rotation": 1, // 微信下行编码方向：0 默认、1 正向、2 保留旋转
          "aspect_ratio": 1.7777777778, // 画面宽高比；统一接口支持正数或宽:高字符串
          "hor_mirror": true, // 是否水平镜像
          "vert_mirror": false, // 是否垂直镜像
          "object_fit": "contain", // 画面缩放方式；voip 为 fill/contain，其他场景另支持 cover
          "video_res_mode": "fit_screen", // 下行视频尺寸模式：auto/fit_screen/fill_screen
          "calling_timeout_sec": 30, // 呼叫超时，1–300 秒
          "has_camera": true, // 只读，服务端派生的设备上行视频能力
          "has_screen": true, // 只读，服务端派生的设备下行视频能力
          "voip_room_type": "video" // 只读，有任一方向视频能力为 video，否则为 voice
        }
      }
    }
  ]
}
```

| 字段 | 类型 | 说明 |
|------|------|------|
| `data` | array | 当前用户的设备列表；没有设备时为空数组 |
| `data[].device_id` | string | 设备 ID |
| `data[].device_name` | string | 用户设置的设备名称；新绑定默认空字符串，VoIP 授权前应先设置 |
| `data[].status` | integer | 固定为 `1`，表示已绑定 |
| `data[].mac` | string | 设备 MAC 地址 |
| `data[].bind_time` | string 或 null | 绑定时间，格式 `YYYY-MM-DDTHH:MM:SS`；无记录时为 `null` |
| `data[].online` | boolean | 设备当前是否在线 |
| `data[].hardware` | object | 可选，设备自报的硬件标识；设备未上报时省略 |
| `data[].hardware.hw_rev` | string | 可选，设备上报的硬件修订 |
| `data[].hardware.chip_model` | string | 可选，芯片或 SoC 型号 |
| `data[].hardware.board_model` | string | 可选，开发板或硬件平台型号 |
| `data[].firmware_family` | string | 可选，设备自报的固件来源，未上报时省略 |
| `data[].build_number` | integer | 可选，设备自报的固件构建号 |
| `data[].firmware_version` | string | 可选，设备自报的固件版本；设备未上报时省略 |
| `data[].profiles` | object | 按 `stream`、`call`、`voip` 场景组织的设备能力；未上报时为空对象 |
| `data[].profiles.voip.down_video_rotation` | integer | 微信下行视频编码方向；`0` 或省略表示使用默认行为，`1` 输出正向画面，`2` 保留旋转画面 |

**错误码**

| code | HTTP | 含义 |
|------|------|------|
| 401 | 401 | 未登录或 token 无效 |
| 503 | 503 | 设备在线状态暂不可用，请稍后刷新。客户端可保留上次成功加载的列表。 |
| 50000 | 500 | 服务器内部错误 |

**能力字段与空值**

| 字段 | 类型 | 说明 |
|---|---|---|
| `data[].profiles` | object | 按场景返回设备能力快照 |
| `data[].profiles.stream` | object | 可选，实时查看能力 |
| `data[].profiles.call` | object | 可选，设备通话能力 |
| `data[].profiles.voip` | object | 可选，微信 VoIP 工作配置 |
| `data[].profiles.voip.has_camera` | boolean | 服务端根据 `up_video_mt` 派生，表示设备能否向小程序发送视频 |
| `data[].profiles.voip.has_screen` | boolean | 服务端根据 `down_video_mt` 派生，表示设备能否接收小程序视频 |
| `data[].profiles.voip.voip_room_type` | string | 服务端派生；有任一方向视频能力时为 `video`，否则为 `voice` |

由 `/v1/device/profile` 上报的场景，其完整字段、类型与枚举见 [`POST /v1/device/profile`](#post-v1deviceprofile)。`has_camera`、`has_screen` 和 `voip_room_type` 仅在 `profiles.voip` 中由服务端补充，设备不能上报。`bind_time` 在没有绑定时间时可为 `null`；镜像、旋转、宽高比和缩放方式未上报时可能省略。

**请求参数**：无。

---

### 设备二维码分享

默认领取窗口为 15 分钟，创建时确定截止时间。已领取的访问在撤销、退出、设备绑定失效或相关账号停用前有效。查看页面、预览或未登录扫码均保留邀请，领取由登录后的客户端发起。访客可查看设备当前使用的 AI 角色名称、修改设备名称、使用环境声音检测、AI 会议纪要及 AI 识图，独立订阅异常提醒，查看该设备的 [AI 对话记录](#会话记录)，以及让设备创建、加入或退出多人对讲房间。访客使用本人微信授权发起和接听设备通话，也可[实时查看](#post-v1userdevicewatch)、按住说话和操作硬件。创建分享、管理分享、删除 AI 对话记录和解绑设备由设备主人执行。

下列分享接口均要求用户 JWT，成功返回 HTTP 200 和 `code=200`。常用错误如下。

| HTTP / code | 含义与处理 |
|---|---|
| 400 / 40000 | 参数格式错误，检查设备 ID、凭证或共享编号 |
| 401 / 401 | 用户 JWT 无效，登录后重新进入链接 |
| 403 / 40300 | 当前账号没有分享管理权限，或设备主人尝试领取 |
| 404 / 40401 | 邀请或共享不可用，刷新列表或请设备主人生成新码 |
| 409 / 409 | 当前账号已获此设备的共享访问 |
| 503 / 503 | 无法确认收到设备的在线状态，稍后刷新 |

**分享示例**（路径相对 `/v1/user/device/shares`，响应仅展示 `data`，凭证用占位符表示）

| 请求 | 请求体 | 成功数据 |
|---|---|---|
| 主人 `POST /invites` | `{"device_id":"TIRZ00000001"}` | `{"id":"42","expires_at":1893456000,"token":"<分享凭证>"}` |
| 访客 `POST /preview` | `{"token":"<分享凭证>"}` | `{"device_name":"客厅小钛","expires_at":1893456000}` |
| 访客 `POST /claim` | `{"token":"<分享凭证>"}` | `{"share_id":"42"}` |

<a id="get-shared-devices"></a>

#### 查询收到的设备

**接口**：`GET /v1/user/device/shares`

**调用方**：Web、小程序。

**请求参数**：无。成功返回 `data` 数组，每项包含字符串 `share_id`、`device_id`、`device_name`、布尔值 `online` 和整数 `status=1`。设备已上报的公开媒体能力放在 `profiles`，另可返回 `hardware`、`firmware_family`、`firmware_version` 和 `build_number`。每项固定返回 `watch_lease_v1: true`，供旧版小程序打开播放器。该字段不表示设备能力或观看权限。无有效共享时返回空数组。
`GET /v1/user/device/list` 为绑定设备列表，收到的分享在本接口读取。接收分享保留账号的原有绑定额度。

<a id="get-device-share-management"></a>

#### 查询设备分享记录

**接口**：`GET /v1/user/device/shares/manage`

**调用方**：Web、小程序。

**请求参数**：查询参数 `device_id` 为主人绑定的设备 ID。成功返回 `data` 数组，仅包含仍可领取的邀请和当前有效的授权。

| 字段 | 类型 | 说明 |
|---|---|---|
| `id` | string | 邀请或共享编号 |
| `expires_at` | integer | 邀请领取截止时间，Unix 秒。已领取的授权按共享生命周期持续有效 |
| `claimed` | boolean | `true` 表示已领取，使用撤销访问接口。 `false` 表示待领取，使用取消邀请接口 |
| `recipient_email` | string | 兼容字段。访客有邮箱时返回。客户端使用 `claimed` 决定操作 |

<a id="post-device-share-invite"></a>

#### 创建分享邀请

**接口**：`POST /v1/user/device/shares/invites`

**调用方**：Web、小程序。

**请求体**：`{"device_id":"TIRZ00000001"}`。需为当前绑定设备的主人。成功返回 `data.id`（字符串）、`data.expires_at`（整数，Unix 秒）和 `data.token`（43 字符的 Base64URL 凭证，一次返回）。
二维码使用用户 H5 域名，生成与回退规则见[分享二维码入口](#get-device-share-qr-open)。两种链接均可在 H5 或小程序设备列表的「扫一扫」中使用，领取 API 在 JSON 请求体内接收凭证。微信扫码规则见[设备分享](../thing-connect-client/README.md#设备分享)。

<a id="post-device-share-preview"></a>

#### 预览分享邀请

**接口**：`POST /v1/user/device/shares/preview`

**调用方**：Web、小程序。

**请求体**：`{"token":"<分享凭证>"}`。成功返回 `data.device_name` 和 `data.expires_at`（整数，Unix 秒）。预览不会兑现邀请。

<a id="post-device-share-claim"></a>

#### 领取共享设备

**接口**：`POST /v1/user/device/shares/claim`

**调用方**：Web、小程序。

**请求体**：`{"token":"<分享凭证>"}`。首个完成鉴权且成功提交领取的其他账号获得访问。成功返回 `data.share_id`（字符串）。已领取账号在授权有效时重复提交得到相同结果。已有该设备的其他有效分享时返回 409，当前邀请仍可供另一个账号领取。

<a id="delete-device-share-invite"></a>

#### 取消未领取邀请

**接口**：`DELETE /v1/user/device/shares/invites/:id`

**调用方**：Web、小程序。

| 路径参数 | 类型 | 说明 |
|---|---|---|
| `id` | string | 设备主人从管理列表获得的待领取邀请编号 |

成功返回 `code=200`，无 `data`。同一邀请先被领取时，使用撤销访问接口。

<a id="delete-device-share-grant"></a>

#### 撤销已授予访问

**接口**：`DELETE /v1/user/device/shares/grants/:id`

**调用方**：Web、小程序。

| 路径参数 | 类型 | 说明 |
|---|---|---|
| `id` | string | 设备主人从管理列表获得的已领取共享编号 |

成功返回 `code=200`，无 `data`。提交后触发[观看中断](device-h5-live.md#权限撤销与实时中断)（`share_revoked`）。

<a id="delete-received-device-share"></a>

#### 退出收到的分享

**接口**：`DELETE /v1/user/device/shares/received/:id`

**调用方**：Web、小程序。

| 路径参数 | 类型 | 说明 |
|---|---|---|
| `id` | string | 接收账号从列表获得的分享编号 `share_id` |

成功返回 `code=200`，无 `data`。提交后触发[观看中断](device-h5-live.md#权限撤销与实时中断)（`share_left`）。对应分享已经失效或当前账号已无此分享时，返回 HTTP 404 和 `code=40401`。客户端可从当前列表和缓存移除对应卡片。其他失败按错误提示处理，可再次尝试退出。

---

<a id="put-v1userdevicename"></a>

### 修改设备名称

**接口**：`PUT /v1/user/device/name`

**调用方**：Web、小程序。

修改当前用户绑定或已获共享访问的设备名称。名称用于 `wx.requestDeviceVoIP.deviceName` 和
`wmpfVoip.callDevice.deviceName`；最多 13 个 Unicode 字符。修改接口只保存当前名称，
不会修改微信已保存的授权名称。

**鉴权**： ✅

**请求体**

```jsonc
{
  "device_id": "TIRZ00000001", // 设备 ID
  "device_name": "客厅学习机" // 用户设置的设备名称，最多 13 个字符
}
```

**成功响应**（HTTP 200）

```jsonc
{
  "code": 200, // 业务码：本接口成功为 200
  "msg": "ok", // 结果说明，业务判断使用 code
  "data": { // 业务数据
    "device_id": "TIRZ00000001", // 修改的设备 ID
    "device_name": "客厅学习机" // 保存后的设备名称
  }
}
```

已完成微信授权后再改名时，微信仍显示授权时的名称。用户需在微信“最近使用”中删除
本小程序以清空授权记录，再重新进入并授权，新的名称才会生效。

**错误码**

| code | HTTP | 含义 |
|------|------|------|
| 40000 | 400 | JSON 解析失败、device_id 为空或名称超过 13 个字符 |
| 401 | 401 | 未登录或 token 无效 |
| 4040 | 404 | 设备不存在；部分用户接口为避免泄露归属信息，也用于设备不属于当前用户 |
| 50000 | 500 | 服务器内部错误 |

**返回字段说明**

| 字段 | 类型 | 说明 |
|---|---|---|
| `data.device_id` | string | 修改的设备 ID |
| `data.device_name` | string | 保存后的设备名称 |

---

<a id="post-v1userdevicebind"></a>

### 通过验证码绑定设备

**接口**：`POST /v1/user/device/bind`

**调用方**：Web、小程序。

验证码绑定设备（用户输入设备 TTS 播报的 6 位码）。

[绑定引导入口](#get-bind-qr-open)可预填绑定码，用户确认后客户端才调用绑定接口。

**鉴权**： ✅

**请求头**

| 字段 | 必填 | 说明 |
|------|:--:|------|
| Authorization | ✅ | `Bearer <user_jwt>` |
| Content-Type | ✅ | `application/json` |

**请求体**

| 字段 | 类型 | 必填 | 说明 |
|------|------|:--:|------|
| code | string | ✅ | 6 位验证码 |

**请求示例**

```jsonc
{
  "code": "386236" // 必填，设备本次上报的六位绑定验证码
}
```

**成功响应**（HTTP 200）

```jsonc
{
  "code": 200, // 业务码：本接口成功为 200
  "msg": "ok", // 结果说明，业务判断使用 code
  "data": { // 业务数据
    "device_id": "TIRZ00000001", // 绑定成功的设备 ID
    "msg": "bind success" // 绑定结果说明，固定 bind success
  }
}
```

**错误码**

| code | HTTP | 含义 |
|------|------|------|
| 40000 | 400 | 请求体 JSON 解析失败或 code 字段校验不通过 |
| 4002 | 400 | 验证码无效或已过期（含输错验证码、码不存在） |
| 4003 | 422 | 设备配额已用完 |
| 401 | 401 | 未登录或 token 无效 |
| 4040 | 404 | 预烧 device_id 不在 device_pool 中（扫码预烧绑定路径） |
| 5001 | 504 | MQTT 下发 auth_grant 超时 |
| 6002 | 503 | 设备离线（上报与扫码间临时 MQTT 连接已断） |
| 6004 | 409 | 设备已被其他用户绑定 |
| 6010 | 400 | mac 为空 |
| 6011 | 403 | MAC 不符，疑似克隆 |
| 6012 | 503 | 设备池已耗尽 |
| 6013 | 403 | 预烧路径上报 MAC 与已绑 MAC 不一致 |
| 6015 | 409 | 该 MAC 已绑定至本账号其它 device_id |
| 6016 | 409 | 设备解绑清理中，等待清理完成后重试绑定 |
| 429 | 429 | 绑定失败次数过多，当前用户处于冷却期，附 `Retry-After` 头；规则见下方“绑定失败限制” |
| 50000 | 500 | 服务器内部错误 |

<a id="bind-failure-limit"></a>

**绑定失败限制**

本接口与[通过设备 ID 绑定](#post-v1userdevicebind-by-id)按登录用户共用同一个失败计数。计入失败的结果：

- 本接口返回 `4002`；
- 通过设备 ID 绑定时设备不存在（`4040`）、无主设备没有有效的签名上报或待绑定状态（`6002`）、设备已被其他用户绑定（`6004`）、MAC 不符（`6011`、`6013`）。

无主设备的临时 MQTT 连接刚断开时同样返回 `6002`，但不计入。默认 10 分钟内累计 10 次失败时，该次请求返回 `429`，随后 1 小时内该用户的两个绑定接口都返回 `429`，跳过绑定校验。`Retry-After` 为剩余冷却秒数，`msg` 给出需要等待的分钟数。绑定成功和其他错误码不计入，成功绑定也不会清零已有失败次数。统计周期、次数上限和冷却时间由 Admin 配置 `user-server/user.bind_attempt_policy` 调整；客户端按 `code=429` 停止重试并展示 `msg`。

**返回字段说明**

| 字段 | 类型 | 说明 |
|---|---|---|
| `data.device_id` | string | 绑定成功的设备 ID |
| `data.msg` | string | 绑定结果说明，固定 bind success |

---

<a id="post-v1userdevicebind-by-id"></a>

### 通过设备 ID 绑定

**接口**：`POST /v1/user/device/bind-by-id`

**调用方**：Web、小程序。

按 device_id 直接绑定（无需验证码，device_id 须已存在于 `device_pool`）。

[绑定引导入口](#get-bind-qr-open)可通过 `device_id` 预填设备编号。

**鉴权**： ✅

**请求头**

| 字段 | 必填 | 说明 |
|------|:--:|------|
| Authorization | ✅ | `Bearer <user_jwt>` |
| Content-Type | ✅ | `application/json` |

**请求体**

| 字段 | 类型 | 必填 | 说明 |
|------|------|:--:|------|
| device_id | string | ✅ | 设备 ID（须在 device_pool 中） |
| mac | string | 否 | 设备 MAC。带上才启用 MAC 一致性校验（`6013`）与同账号同 MAC 查重（`6015`）；省略则沿用该 device_id 已存指纹。公开绑定 UI 通常只提交 device_id |

旧客户端还可传 `chip_uid`（string，芯片标识）和 `device_rand`（string，设备随机标识），随设备指纹保存。MAC 是设备一致性校验依据，新接入无需提供这两个兼容字段。

**请求示例**

```jsonc
{
  "device_id": "TIRZ00000001", // 必填，设备 ID（须在 device_pool 中）
  "mac": "AA:BB:CC:DD:EE:FF" // 可选，设备 MAC；用于一致性校验和同账号查重，省略时沿用已存 MAC
}
```

**成功响应**（HTTP 200）

```jsonc
{
  "code": 200, // 业务码：本接口成功为 200
  "msg": "ok", // 结果说明，业务判断使用 code
  "data": { // 业务数据
    "device_id": "TIRZ00000001", // 绑定成功的设备 ID
    "msg": "bind success" // 绑定结果说明，固定 bind success
  }
}
```

> **在线证明**：当目标 device_id 尚无归属时，要求设备近期已通过签名 Report 证明持有对应 device_key（已建立临时 MQTT 连接），否则返回 6002。若设备已归属当前用户（重复绑定）或归属他人，不受此限制。

**错误码**

| code | HTTP | 含义 |
|------|------|------|
| 40000 | 400 | 请求体 JSON 解析失败或 device_id 为空 |
| 4003 | 422 | 设备配额已用完 |
| 401 | 401 | 未登录或 token 无效 |
| 4040 | 404 | device_id 不在 device_pool 中 |
| 6002 | 503 | 设备无主且未通过在线证明 |
| 6004 | 409 | 设备已被其他用户绑定 |
| 6011 | 403 | MAC 不符，疑似克隆 |
| 6013 | 403 | 上报 MAC 与已绑 MAC 不一致（仅当请求带 mac） |
| 6015 | 409 | 该 MAC 已绑定至本账号其它 device_id（仅当请求带 mac） |
| 6016 | 409 | 设备解绑清理中，等待清理完成后重试绑定 |
| 429 | 429 | 绑定失败次数过多，当前用户处于冷却期，附 `Retry-After` 头；与验证码绑定共用计数，规则见[绑定失败限制](#bind-failure-limit) |
| 50000 | 500 | 服务器内部错误 |

**返回字段说明**

| 字段 | 类型 | 说明 |
|---|---|---|
| `data.device_id` | string | 绑定成功的设备 ID |
| `data.msg` | string | 绑定结果说明，固定 bind success |

---

<a id="delete-v1userdevicereset"></a>

### 解绑设备

**接口**：`DELETE /v1/user/device/reset`

**调用方**：Web、小程序。

解绑设备并释放配额。提交后服务端先尝试发送 `unbind`，再触发[观看中断](device-h5-live.md#权限撤销与实时中断)（`unbound`）。由设备处理解绑通知并断开连接，服务端不通过删除在线缓存模拟断开。成功响应表示绑定关系已解除、配额已释放，设备名称和 VoIP profile 在同一事务内清除，其他设备 profile 保留。VoIP 授权、AI 角色绑定及通话关系通过后台任务清理，响应时这些任务可能尚未完成；清理失败会重试。该设备仍有清理任务时，重新绑定返回 HTTP 409、业务码 6016，等待清理完成后可重试。

**鉴权**： ✅

**请求头**

| 字段 | 必填 | 说明 |
|------|:--:|------|
| Authorization | ✅ | `Bearer <user_jwt>` |
| Content-Type | ✅ | `application/json` |

**请求体**

| 字段 | 类型 | 必填 | 说明 |
|------|------|:--:|------|
| device_id | string | ✅ | 要解绑的设备 ID |

**请求示例**

```jsonc
{
  "device_id": "TIRZ00000001" // 必填，要解绑的设备 ID
}
```

**成功响应**（HTTP 200）

```jsonc
{
  "code": 200, // 业务码：本接口成功为 200
  "msg": "ok", // 结果说明，业务判断使用 code
  "data": { // 业务数据
    "msg": "reset success" // 解绑结果说明，固定 reset success
  }
}
```

**错误码**

| code | HTTP | 含义 |
|------|------|------|
| 40000 | 400 | 请求体 JSON 解析失败或 device_id 为空 |
| 401 | 401 | 未登录或 token 无效 |
| 4040 | 404 | 设备不存在或不属于当前用户 |
| 50000 | 500 | 服务器内部错误 |

**返回字段说明**

| 字段 | 类型 | 说明 |
|---|---|---|
| `data.msg` | string | 解绑结果说明，固定 reset success |

---

<a id="post-v1internaldevicesforceunbind"></a>

### 强制解绑设备（内部）

**接口**：`POST /v1/internal/devices/force-unbind`

**调用方**：内部服务。

Admin 经内网向 user-server 提交 JSON，请求头 `X-Internal-Key` 使用共享的 `internal.key`。禁止通过公网代理。

| 必填字段 | 类型 | 说明 |
|---|---|---|
| `device_id` | string | 非空设备 ID，最多 64 个字符 |
| `expected_user_id` | integer | 管理员确认的当前主人 ID，须为正整数 |

```json
{"device_id":"TIRZ00000001","expected_user_id":42}
```

user-server 在[解绑事务](#delete-v1userdevicereset)内核对归属并使分享失效。仅为配置了非空 `server_url` 的 `ai`、`voip`、`call` 写入清理任务。提交后向 `device/sn_<device_id>/cmd` 发布 QoS 1 消息 `{"type":"unbind"}`，随后触发[观看中断](device-h5-live.md#权限撤销与实时中断)（`unbound`）。成功表示事务已提交，设备可能离线，通知发布失败会记录告警。

HTTP 200 返回本次入队的目标列表。核心模式不写清理任务，返回空数组。

```json
{"code":200,"msg":"ok","data":{"device_id":"TIRZ00000001","unbound":true,"cleanup_targets":[]}}
```

| HTTP | code | 处理 |
|---|---|---|
| 400 | 40000 | 检查 JSON 和两个必填字段 |
| 403 | 40301 | 核对两端内部密钥及请求头 |
| 404 | 404 | 核对设备 ID 和绑定记录 |
| 409 | 409 | 设备已解绑或归属已变化，请刷新后重新确认 |
| 500 | 50000 | 查询当前绑定状态并排查用户服务日志 |

---

<a id="get-v1userdevicertc-token"></a>

### 获取实时音视频凭证

**接口**：`GET /v1/user/device/rtc-token`

**调用方**：Web、小程序。

此接口仅供设备主人兼容取票。共享访客须使用[创建实时查看会话](#post-v1userdevicewatch)。

**鉴权**： ✅

**请求头**

| 字段 | 必填 | 说明 |
|------|:--:|------|
| Authorization | ✅ | `Bearer <user_jwt>` |

**查询参数**

| 参数 | 必填 | 说明 |
|------|:--:|------|
| device_id | ✅ | 设备 ID |

**成功响应**（HTTP 200）

```jsonc
{
  "code": 200, // 业务码：本接口成功为 200
  "msg": "ok", // 结果说明，业务判断使用 code
  "data": { // 业务数据
    "token": "<实际返回的 token>", // 连接设备所需的 TiRTC 凭证
    "app_id": "2818153", // TiRTC 应用 ID
    "endpoint": "https://api-tirtc.tange365.com", // TiRTC 服务入口
    "in_call": false, // 设备是否正在一对一通话；不阻止本次发放凭证
    "profiles": { // 按场景保存的设备媒体能力
      "stream": { // 实时查看场景；仅声明本机实际支持的能力
        "up_audio_mt": ["alaw"], // 设备发送音频的编码列表，按首选顺序排列
        "up_video_mt": ["h264"], // 设备发送视频的编码；stream/call 为数组，voip 为单个字符串
        "down_audio_mt": ["alaw"], // 设备接收音频的编码；stream/call 为数组，voip 为单个字符串
        "down_video_mt": ["h264"], // 设备接收视频的编码；stream/call 为数组，voip 为单个字符串
        "audio_rate": 8000, // 音频采样率，单位 Hz
        "audio_channels": 1, // 声道数：1 或 2
        "camera_rotation": 0, // 画面顺时针旋转角度：0、90、180、270
        "hor_mirror": false, // 是否水平镜像
        "vert_mirror": false, // 是否垂直镜像
        "aspect_ratio": "4:3", // 画面宽高比；统一接口支持正数或宽:高字符串
        "object_fit": "contain" // 画面缩放方式；voip 为 fill/contain，其他场景另支持 cover
      },
      "call": { // 设备通话场景；仅声明本机实际支持的能力
        "up_audio_mt": ["alaw"], // 设备发送音频的编码列表，按首选顺序排列
        "up_video_mt": ["h264"], // 设备发送视频的编码；stream/call 为数组，voip 为单个字符串
        "down_audio_mt": ["opus", "amr"], // 设备接收音频的编码；stream/call 为数组，voip 为单个字符串
        "down_video_mt": ["h264", "mjpeg"], // 设备接收视频的编码；stream/call 为数组，voip 为单个字符串
        "audio_rate": 16000, // 音频采样率，单位 Hz
        "audio_channels": 1, // 声道数：1 或 2
        "camera_rotation": 0, // 画面顺时针旋转角度：0、90、180、270
        "hor_mirror": false, // 是否水平镜像
        "vert_mirror": false, // 是否垂直镜像
        "aspect_ratio": "4:3", // 画面宽高比；统一接口支持正数或宽:高字符串
        "object_fit": "contain" // 画面缩放方式；voip 为 fill/contain，其他场景另支持 cover
      },
      "voip": { // 微信 VoIP 场景；仅声明本机实际支持的能力
        "screen_width": 640, // 设备显示区域宽度，单位像素
        "screen_height": 480, // 设备显示区域高度，单位像素
        "up_video_mt": "h264", // 设备发送视频的编码；stream/call 为数组，voip 为单个字符串
        "down_video_mt": "mjpeg", // 设备接收视频的编码；stream/call 为数组，voip 为单个字符串
        "up_audio_mt": "alaw", // 设备发送给微信小程序的音频编码，仅用于能力展示
        "down_audio_mt": "amr", // 设备接收音频的编码；stream/call 为数组，voip 为单个字符串
        "audio_rate": 8000, // 音频采样率，单位 Hz
        "audio_channels": 1, // 声道数：1 或 2
        "camera_rotation": 90, // 画面顺时针旋转角度：0、90、180、270
        "down_video_rotation": 1, // 微信下行编码方向：0 默认、1 正向、2 保留旋转
        "aspect_ratio": 1.7777777778, // 画面宽高比；统一接口支持正数或宽:高字符串
        "hor_mirror": true, // 是否水平镜像
        "vert_mirror": false, // 是否垂直镜像
        "object_fit": "contain", // 画面缩放方式；voip 为 fill/contain，其他场景另支持 cover
        "video_res_mode": "fit_screen", // 下行视频尺寸模式：auto/fit_screen/fill_screen
        "calling_timeout_sec": 30, // 呼叫超时，1–300 秒
        "has_camera": true, // 只读，服务端派生的设备上行视频能力
        "has_screen": true, // 只读，服务端派生的设备下行视频能力
        "voip_room_type": "video" // 只读，有任一方向视频能力为 video，否则为 voice
      }
    }
  }
}
```

**返回字段说明**

| 字段 | 类型 | 说明 |
|---|---|---|
| `data.token` | string | 连接设备所需的 TiRTC 建连凭证，有效期 2 分钟（120 秒），scope=`connect:device://{device_id}` |
| `data.app_id` | string | TiRTC 应用 ID |
| `data.endpoint` | string | TiRTC API 地址 |
| `data.in_call` | boolean | 设备是否正在进行一对一通话（对讲）。`true` 时仍正常签发 token，H5 自行决定是否提示用户 |
| `data.profiles` | object | 可选。按 `stream`、`call`、`voip` 场景组织的设备能力，与 `GET /v1/user/device/list` 的 `profiles` 同构，投影时丢弃无效字段；设备未上报或读取失败时省略该字段。H5 实时查看读取 `profiles.stream` 自适应画布。场景内字段类型与枚举见 [`POST /v1/device/profile`](#post-v1deviceprofile) |

**错误码**

| code | HTTP | 含义 |
|------|------|------|
| 40000 | 400 | 缺少 device_id 参数 |
| 401 | 401 | 未登录或 token 无效 |
| 40300 | 403 | device_id 不存在或不属于当前用户 |
| 50000 | 500 | 服务器内部错误或 token 构建失败 |

---

<a id="post-v1userdevicewatch"></a>

### 创建实时查看会话

**接口**：`POST /v1/user/device/watch`

**调用方**：Web、小程序。

**鉴权**：`Authorization: Bearer <user_jwt>`

请求体包含必填字符串 `device_id`，例如 `{"device_id":"TIRZ00000001"}`。每次申请都校验当前绑定和账号状态。仅账号正常的当前主人或持有效分享的访客可领取票据。访客与主人账号均须为 `status=1`，分享须匹配设备、当前主人、绑定记录和绑定代次。设备无需上报 `profiles`。

TiRTC 建连票据有效期为 2 分钟（120 秒），到期不影响已建立的连接。撤销或退出分享、解绑或账号停用后，失权账号无法领取新票据。服务端发送 `watch_revoke` 指示设备断开全部实时查看连接，未收到设备 ACK 时在 180 秒内补发。已签票据在剩余有效期内和上游 `signalingServerToken` 在其有效期内仍可能用于重连。详见[权限撤销与实时中断](device-h5-live.md#权限撤销与实时中断)。

**访客成功响应**（HTTP 200）

```json
{
  "code":200,
  "msg":"ok",
  "data":{
    "token":"<有效期 120 秒的 TiRTC 连接票据>",
    "app_id":"<TiRTC app ID>",
    "endpoint":"<TiRTC 地址>",
    "in_call":false,
    "device_name":"客厅小钛",
    "profiles":{"stream":{"up_video_streamid":11}},
    "player_controls":{
      "can_edit":false,
      "has_override":false,
      "effective":{
        "default_collapsed":true,
        "dpad":{"visible":true,"field":"dpad","mode":"hold","values":{"up":"up","down":"down","left":"left","right":"right","stop":"stop"}},
        "center":{"visible":true,"label":"重置","field":"center","value":"reset","stop_value":"","mode":"click","confirm_text":""},
        "keys":[
          {"slot":"k1","visible":true,"label":"K1","field":"k1","value":"1","stop_value":"","mode":"click","confirm_text":""},
          {"slot":"k2","visible":true,"label":"K2","field":"k2","value":"1","stop_value":"","mode":"click","confirm_text":""},
          {"slot":"k3","visible":true,"label":"K3","field":"k3","value":"1","stop_value":"","mode":"click","confirm_text":""},
          {"slot":"k4","visible":true,"label":"K4","field":"k4","value":"1","stop_value":"","mode":"click","confirm_text":""},
          {"slot":"k5","visible":true,"label":"K5","field":"k5","value":"1","stop_value":"","mode":"click","confirm_text":""},
          {"slot":"k6","visible":true,"label":"K6","field":"k6","value":"1","stop_value":"","mode":"click","confirm_text":""},
          {"slot":"k7","visible":true,"label":"K7","field":"k7","value":"1","stop_value":"","mode":"click","confirm_text":""}
        ]
      }
    }
  }
}
```

示例中设备和主人均未设置 `default_collapsed`，播放页按系统默认值 `true` 隐藏硬件按键。点击「显示按键」即可展开。

`data.player_controls` 包含布尔值 `can_edit`（仅主人）、`has_override`（有主人覆盖）及完整配置 `effective`。按系统、设备、主人顺序逐字段覆盖，keys 按 slot 合并并按 k1～k7 输出。主人另获未应用覆盖的 `device_default`。访客可操作。覆盖读取失败时使用设备默认。字段见[保存播放页控制配置](#put-v1userdeviceplayer-controls)，命令 `0x00018004` 和可选回执 `0x00018005` 见[硬件控制](device-h5-live.md#硬件控制)。

`data.profiles` 为可选的公开能力快照。设备未上报或读取失败时省略，播放器使用默认媒体参数。访客不得使用旧的 `GET /v1/user/device/rtc-token` 接口。

| code | HTTP | 含义 |
|------|------|------|
| 40000 | 400 | 请求体超过 1 KiB、JSON 无效或 `device_id` 为空或超过 64 字节 |
| 401 | 401 | 用户登录凭证无效 |
| 40300 | 403 | 当前账号无权查看该设备 |
| 50000 | 500 | 暂时无法创建观看会话 |

---

<a id="put-v1userdeviceplayer-controls"></a>

### 保存播放页控制配置

**接口**：`PUT /v1/user/device/player-controls`

**调用方**：Web、小程序。

**鉴权**：`Authorization: Bearer <user_jwt>`，仅设备主人。

**请求参数**（最多 16 KiB）

```json
{"device_id":"dev-001","controls":{"default_collapsed":false,"dpad":{"values":{"stop":"0"}},"keys":[{"slot":"k1","label":"开锁","field":"lock","value":"open","mode":"confirm","confirm_text":"确认开锁？"}]}}
```

请求字段名区分大小写，不能重复。`device_id` 不得含控制字符，去除两端空格后不能为空，最多 64 字节。用 `controls` 替换当前绑定代次的主人覆盖，或用 `{"device_id":"dev-001","reset":true}` 删除覆盖。二者必须且只能指定一个。解绑后旧配置隔离。

设备和主人均可局部配置，单段 JSON 最多 4096 字节，拒绝未知字段和 null。除键槽编号外均可省略。字符串不得含控制字符，长度按去除两端空白后的 Unicode 字符数计算。

| 字段 | 约束与系统默认值 |
|---|---|
| default_collapsed | 布尔值，系统默认 `true`（进入播放页时隐藏按键）。设备或主人可显式设为 `false`（进入时展开） |
| dpad | 对象，visible 默认 true，field 默认 dpad，mode 为 hold（默认）或 click。values 对象的 up、down、left、right、stop 默认取同名字符串，每项 1～64 字符 |
| center | 按钮对象，默认显示，label 为 1～4 个字符，默认「重置」，field 为 center，value 为 reset |
| keys | 最多七个按钮的数组，必须提供唯一 slot（k1～k7），默认显示，label 为 1～6 个字符，默认使用大写槽名，field 为槽名，value 为字符串 1 |
| 按钮字段 | visible 为布尔值，value 为 1～64 字符。mode 为 click（默认）、hold 或 confirm。stop_value 最多 64 字符，空时使用 stop。confirm_text 最多 80 字符，空时按名称询问 |
| 所有 field | 1～32 位英文字母、数字、下划线、点或连字符 |

设备上报和主人保存时，服务端对超长名称均返回 HTTP 400、业务码 40000。窄屏或圆形按键上仍可能出现折行或截断。建议固件使用 2～4 字的简明名称，把区分操作的关键信息放在前面。

**成功响应**（HTTP 200）

`code=200`，`msg=ok`，`data` 与[创建实时查看会话](#post-v1userdevicewatch)的 `data.player_controls` 结构相同，恢复后 `has_override=false`。

| code | HTTP | 含义 |
|------|------|------|
| 40000 | 400 | 请检查设备编号、配置字段和大小 |
| 401 | 401 | 请重新登录 |
| 40300 | 403 | 仅设备主人可修改播放页控制配置 |
| 50000 | 500 | 暂时无法保存，请稍后重试 |

---

<a id="get-v1boards"></a>

### 查询已上架开发板

**接口**：`GET /v1/boards`

**调用方**：Web。

返回官网开发板目录。列表、详情和图片的服务归属见[官网公开配置](#官网公开配置)。只包含后台已上架的条目，按 `sort_order` 从小到大排列；顺序相同时按名称排列。页面首次打开时请求一次，不定时刷新。

**鉴权**：无。

**请求参数**：无。

**成功响应**（HTTP 200）

```jsonc
{
  "code": 200, // 业务码：本接口成功为 200
  "msg": "ok", // 结果说明，业务判断使用 code
  "data": { // 业务数据
    "boards": [ // 已上架开发板，最多 100 条；无已上架条目时为空数组
      {
        "id": "6c349438-7fd4-44f1-a363-d728d62ae057", // 开发板条目的稳定标识
        "vendor": "示例厂商", // 厂商名称
        "name": "音视频开发板", // 页面展示名称
        "model": "BOARD-S3-01", // 完整型号，目录内唯一
        "chip": "ESP32-S3", // 芯片或平台名称
        "summary": "适合体验实时音视频、微信 VoIP、设备互呼和多人对讲。", // 简介，最多 160 个字符
        "capabilities": ["实时音视频", "微信 VoIP", "多人对讲"], // 能力标签，最多 10 项
        "adaptation_status": "ready", // 适配状态：ready、adapting 或 planned
        "image_url": "https://cdn.example.com/boards/board-s3-01.webp", // HTTPS 产品图片地址，或后台上传生成的 /v1/board-images/<name> 站内地址
        "purchase_url": "https://shop.example.com/board-s3-01", // HTTPS 购买地址；未配置时不返回
        "repository_url": "https://github.com/example/board-s3-01", // HTTPS 源码仓库地址；未配置时不返回
        "firmware_url": "https://downloads.example.com/board-s3-01.bin", // HTTPS 固件下载地址；未配置时不返回
        "web_flasher_url": "https://flash.example.com/board-s3-01", // HTTPS 板型专用在线烧录地址；未配置时不返回
        "flashing_guide_url": "https://docs.example.com/board-s3-01", // HTTPS 烧录指南地址；未配置时不返回
        "effect_video_url": "https://video.example.com/board-s3-01", // HTTPS 效果视频地址；未配置时不返回
        "detail_slug": "board-s3-01", // 详情地址标识，用于 /boards#<detail_slug> 和详情接口
        "sort_order": 10, // 展示顺序，数值越小越靠前
        "publish_status": "published", // 返回条目固定为 published
        "created_at": "2026-09-10T10:00:00+08:00", // 后台创建时间，ISO 8601；未记录时不返回
        "updated_at": "2026-09-10T10:00:00+08:00", // 后台最后修改时间，ISO 8601；未记录时不返回
        "published_at": "2026-09-10T10:00:00+08:00" // 最近上架时间，ISO 8601
      }
    ]
  }
}
```

**返回字段**

| 字段 | 类型 | 说明 |
|---|---|---|
| `data.boards` | object[] | 已上架开发板，最多 100 条；无已上架条目时为空数组 |
| `data.boards[].id` | string | 开发板条目的稳定标识 |
| `data.boards[].vendor` | string | 厂商名称 |
| `data.boards[].name` | string | 页面展示名称 |
| `data.boards[].model` | string | 完整型号，目录内唯一 |
| `data.boards[].chip` | string | 芯片或平台名称 |
| `data.boards[].summary` | string | 简介，最多 160 个字符 |
| `data.boards[].capabilities` | string[] | 能力标签，最多 10 项 |
| `data.boards[].adaptation_status` | string | 适配状态：`ready`、`adapting` 或 `planned` |
| `data.boards[].image_url` | string | HTTPS 产品图片地址，或后台上传生成的 `/v1/board-images/<name>` 站内地址 |
| `data.boards[].purchase_url` | string | HTTPS 购买地址；未配置时不返回 |
| `data.boards[].repository_url` | string | HTTPS 源码仓库地址；未配置时不返回 |
| `data.boards[].firmware_url` | string | HTTPS 固件下载地址；未配置时不返回 |
| `data.boards[].web_flasher_url` | string | HTTPS 板型专用在线烧录地址；未配置时不返回 |
| `data.boards[].flashing_guide_url` | string | HTTPS 烧录指南地址；未配置时不返回 |
| `data.boards[].effect_video_url` | string | HTTPS 效果视频地址；未配置时不返回 |
| `data.boards[].detail_slug` | string | 详情地址标识，用于 `/boards#<detail_slug>` 和详情接口 |
| `data.boards[].sort_order` | integer | 展示顺序，数值越小越靠前 |
| `data.boards[].publish_status` | string | 返回条目固定为 `published` |
| `data.boards[].published_at` | string | 最近上架时间，ISO 8601 |
| `data.boards[].created_at` | string | 后台创建时间，ISO 8601；未记录时不返回 |
| `data.boards[].updated_at` | string | 后台最后修改时间，ISO 8601；未记录时不返回 |

响应使用 `Cache-Control: no-store`。页面每次进入时读取最新目录，不定时刷新。

---

<a id="get-v1boardsslug"></a>

### 查询开发板详情

**接口**：`GET /v1/boards/:slug`

**调用方**：Web。

按详情标识查询公开资料。开发板下架后，原地址仍返回下架前的公开内容；在后台编辑的内容在重新上架后可见。

**鉴权**：无。

**路径参数**

| 参数 | 类型 | 必填 | 说明 |
|---|---|:---:|---|
| `slug` | string | 是 | 开发板的 `detail_slug`，由小写字母、数字和连字符组成 |

**成功响应**（HTTP 200）

```jsonc
{
  "code": 200, // 业务码：本接口成功为 200
  "msg": "ok", // 结果说明，业务判断使用 code
  "data": { // 业务数据
    "id": "6c349438-7fd4-44f1-a363-d728d62ae057", // 开发板条目的稳定标识
    "vendor": "示例厂商", // 厂商名称
    "name": "音视频开发板", // 页面展示名称
    "model": "BOARD-S3-01", // 完整型号，目录内唯一
    "chip": "ESP32-S3", // 芯片或平台名称
    "summary": "适合体验实时音视频、微信 VoIP、设备互呼和多人对讲。", // 简介，最多 160 个字符
    "capabilities": ["实时音视频", "微信 VoIP", "多人对讲"], // 能力标签，最多 10 项
    "adaptation_status": "ready", // 适配状态：ready、adapting 或 planned
    "image_url": "https://cdn.example.com/boards/board-s3-01.webp", // HTTPS 产品图片地址，或后台上传生成的 /v1/board-images/<name> 站内地址
    "purchase_url": "https://shop.example.com/board-s3-01", // HTTPS 购买地址；未配置时不返回
    "repository_url": "https://github.com/example/board-s3-01", // HTTPS 源码仓库地址；未配置时不返回
    "firmware_url": "https://downloads.example.com/board-s3-01.bin", // HTTPS 固件下载地址；未配置时不返回
    "web_flasher_url": "https://flash.example.com/board-s3-01", // HTTPS 板型专用在线烧录地址；未配置时不返回
    "flashing_guide_url": "https://docs.example.com/board-s3-01", // HTTPS 烧录指南地址；未配置时不返回
    "effect_video_url": "https://video.example.com/board-s3-01", // HTTPS 效果视频地址；未配置时不返回
    "detail_slug": "board-s3-01", // 详情地址标识，用于 /boards#<detail_slug> 和详情接口
    "sort_order": 10, // 展示顺序，数值越小越靠前
    "publish_status": "published", // 返回条目固定为 published
    "created_at": "2026-09-10T10:00:00+08:00", // 后台创建时间，ISO 8601；未记录时不返回
    "updated_at": "2026-09-10T10:00:00+08:00", // 后台最后修改时间，ISO 8601；未记录时不返回
    "published_at": "2026-09-10T10:00:00+08:00" // 最近上架时间，ISO 8601
  }
}
```

`data` 字段与目录接口的 `data.boards[]` 相同。未配置的可选资源链接和时间字段不返回。响应使用 `Cache-Control: no-store`。

**错误码**

| code | HTTP | 含义 |
|---|---|---|
| 40400 | 404 | 开发板不存在或从未上架 |

---

<a id="get-v1board-imagesname"></a>

### 读取开发板图片

**接口**：`GET /v1/board-images/:name`

**调用方**：Web。

读取后台上传的开发板图片。`name` 只能使用上传接口返回的文件名，不应由客户端自行拼接。

**鉴权**：无。

**路径参数**

| 参数 | 类型 | 必填 | 说明 |
|---|---|:---:|---|
| `name` | string | 是 | 64 位小写十六进制内容摘要及扩展名；扩展名为 `jpg`、`png` 或 `webp` |

**成功响应**（HTTP 200），响应体为对应图片二进制，`Content-Type` 与图片格式一致。图片地址由内容生成且不可变，响应使用 `Cache-Control: public, max-age=31536000, immutable`。

图片不存在或名称格式无效时返回 HTTP 404，无 JSON 响应体。

---

<a id="get-v1confignavigation"></a>

### 获取顶部导航链接

**接口**：`GET /v1/config/navigation`

**调用方**：Web。

公开读取用户 Web 的顶部导航，无需鉴权。成功为 HTTP 200：

```jsonc
{
  "code": 200, // 业务码：本接口成功为 200
  "msg": "ok", // 结果说明，业务判断使用 code
  "data": { // 业务数据
    "links": [ // 已启用链接，最多 3 项，无配置为 []
      {
        "name": "接入文档", // 链接显示名称
        "url": "https://docs.example.com", // 跳转地址
        "enabled": true // 返回项均为 true
      }
    ],
    "revision": 1 // 配置版本；0 表示本地回退配置
  }
}
```

仅返回已启用链接，最多 3 项，按配置列表顺序排列；无配置时 `links` 为 `[]`，前端隐藏入口。使用 `_blank` 和 `rel="noopener noreferrer"` 打开。响应 `Cache-Control: no-store`；页面首次加载读取，不定时刷新。`revision=0` 表示使用本地回退配置。

**请求参数**：无。

**返回字段**

| 字段 | 类型 | 说明 |
|---|---|---|
| `data.links` | object[] | 已启用链接，最多 3 项，无配置为 [] |
| `data.links[].name` | string | 链接显示名称 |
| `data.links[].url` | string | 跳转地址 |
| `data.links[].enabled` | boolean | 返回项均为 true |
| `data.revision` | integer | 配置版本；0 表示本地回退配置 |

<a id="get-v1configsite"></a>

### 获取官网公开配置

**接口**：`GET /v1/config/site`

**调用方**：Web。

公开读取站点名称和正式站点地址，无需鉴权。成功为 HTTP 200，响应 `Cache-Control: no-store`：

```jsonc
{
  "code": 200, // 业务码：本接口成功为 200
  "msg": "ok", // 结果说明，业务判断使用 code
  "data": { // 业务数据
    "name": "探鸽 · 小钛", // 站点名称
    "name_en": "Tange · Xiaotai", // 英文站点名称；为空时英文界面沿用 name
    "public_url": "https://example.com", // 正式站点 HTTPS 根地址；未配置时为空
    "revision": 3 // 配置版本；0 表示 YAML 回退值
  }
}
```

响应类型为 `application/json`，不含服务凭证。调用时机与服务归属见[官网公开配置](#官网公开配置)。

**请求参数**：无。

**返回字段**

| 字段 | 类型 | 说明 |
|---|---|---|
| `data.name` | string | 站点名称 |
| `data.name_en` | string | 英文站点名称；为空时英文界面沿用 `name` |
| `data.public_url` | string | 正式站点 HTTPS 根地址；未配置时为空 |
| `data.revision` | integer | 配置版本；0 表示 YAML 回退值 |

<a id="get-v1userme"></a>

### 查询当前账号

**接口**：`GET /v1/user/me`

**调用方**：Web、小程序。

使用用户 JWT 查询当前账号，不接受用户 ID 参数。成功为 HTTP 200：

```jsonc
{
  "code": 200, // 业务码：本接口成功为 200
  "msg": "ok", // 结果说明，业务判断使用 code
  "data": { // 业务数据
    "user_id": 1, // 当前账号 ID
    "email": "user@example.com" // 当前账号邮箱
  }
}
```

响应禁止缓存，不返回密码或令牌。鉴权失败返回 HTTP 401 + `401`，内部错误为 HTTP 500 + `50000`。Web 遇到受保护接口的鉴权失败时清除失效令牌，进入登录页并提示重新登录。

**请求参数**：无。

**返回字段**

| 字段 | 类型 | 说明 |
|---|---|---|
| `data.user_id` | integer | 当前账号 ID |
| `data.email` | string | 当前账号邮箱，纯手机号账号为空字符串 |
| `data.phone` | string | 已验证的大陆手机号，格式为 `+86` 加 11 位号码；邮箱账号省略此字段 |

---

<a id="voip-server"></a>

## 微信 VoIP

服务：`voip-server`

处理微信 IoT VoIP 通话全流程。

> **响应格式约定**：`/voip/device/*`、`/voip/user/*` 和 `/voip/internal/*`
> 成功时返回 HTTP 200 + `code=0`，业务失败时返回 HTTP 200 + 非零业务码。
> 只有 JWT 中间件鉴权失败返回 HTTP 401 + `code=401`。其中 `40203` 表示微信登录
> 状态无效，`40205` 表示微信 VoIP 授权无效，`40300` 表示无权访问资源，
> `40301` 表示内部服务凭证无效，`6006` 表示设备已解绑。
> `/voip/notification/*` 是微信回调，响应字段使用 `errcode`，不使用 `code`。

**接口列表**

| 接口名称 | 调用方 | 方法 | 路径 | 鉴权要求与方式 |
|---|---|---|---|---|
| [验证微信回调地址](#get-v1voipnotificationwx_app_id) | 微信服务器 | GET | `/v1/voip/notification/:wx_app_id` | 必需：微信签名 |
| [接收微信呼叫通知](#post-v1voipnotificationwx_app_id) | 微信服务器 | POST | `/v1/voip/notification/:wx_app_id` | 必需：微信签名；AES 模式另验消息签名 |
| [查询设备的微信联系人](#get-v1voipdevicecontacts) | 设备 | GET | `/v1/voip/device/contacts` | 必需：正式设备 JWT（mqtt_token） |
| [查询微信联系人（兼容字段）](#get-v1voipdevicecallers) | 设备 | GET | `/v1/voip/device/callers` | 必需：正式设备 JWT（mqtt_token） |
| [设备发起微信呼叫](#post-v1voipdevicecall) | 设备 | POST | `/v1/voip/device/call` | 必需：正式设备 JWT（mqtt_token） |
| [确认设备微信通话结束](#post-v1voipdevicecall-ended) | 设备 | POST | `/v1/voip/device/call-ended` | 必需：正式设备 JWT（mqtt_token） |
| [关联微信登录](#post-v1voipuserwechat-mini-login) | 小程序 | POST | `/v1/voip/user/wechat-mini-login` | 必需：用户 JWT（user_jwt） |
| [查询指定设备的微信联系人](#get-v1voipusercontacts) | Web | GET | `/v1/voip/user/contacts` | 必需：用户 JWT（user_jwt） |
| [查询微信授权设备](#get-v1voipuserauth-list) | 小程序 | GET | `/v1/voip/user/auth-list` | 必需：用户 JWT（user_jwt） |
| [查询微信联系人名称](#get-v1voipusercontact-remark) | 小程序 | GET | `/v1/voip/user/contact-remark` | 必需：用户 JWT（user_jwt） |
| [修改微信联系人名称](#put-v1voipusercontact-remark) | 小程序 | PUT | `/v1/voip/user/contact-remark` | 必需：用户 JWT（user_jwt） |
| [保存微信设备授权](#post-v1voipuserreport-auth) | 小程序 | POST | `/v1/voip/user/report-auth` | 必需：用户 JWT（user_jwt） |
| [移除微信设备授权](#post-v1voipuserdelete-auth) | 小程序 | POST | `/v1/voip/user/delete-auth` | 必需：用户 JWT（user_jwt） |
| [获取微信设备授权票据](#post-v1voipusersn-ticket) | 小程序 | POST | `/v1/voip/user/sn-ticket` | 必需：用户 JWT（user_jwt） |
| [获取共享设备通话票据](#post-shared-voip-call-ticket) | 小程序 | POST | `/v1/voip/user/shared-call-ticket` | 必需：用户 JWT（user_jwt） |
| [取消微信呼叫](#post-v1voipusercancel) | 小程序 | POST | `/v1/voip/user/cancel` | 必需：用户 JWT（user_jwt） |
| [清理设备业务关联（内部）](#post-v1voipinternalunbind) | 内部服务 | POST | `/v1/voip/internal/unbind` | 必需：内部密钥（X-Internal-Key） |

<a id="get-v1voipnotificationwx_app_id"></a>

### 验证微信回调地址

**接口**：`GET /v1/voip/notification/:wx_app_id`

**调用方**：微信服务器。

微信服务器 URL 验证回调。

**鉴权**： 微信签名校验

**成功响应**（HTTP 200）

返回 `echostr` 参数值（纯文本）。

**路径参数**

| 参数 | 类型 | 必填 | 说明 |
|---|---|---|---|
| `wx_app_id` | string | 是 | 已配置的微信小程序 AppID |

**查询参数**

| 参数 | 类型 | 必填 | 说明 |
|---|---|---|---|
| `signature` | string | 是 | 微信 Token、timestamp、nonce 的签名 |
| `timestamp` | string | 是 | 微信请求时间戳 |
| `nonce` | string | 是 | 微信随机串 |
| `echostr` | string | 是 | 验证成功后原样返回的字符串 |

**请求体**：无。失败仍返回 HTTP 200 的 JSON：`errcode`（integer）为 3（应用未配置）或 5（签名无效），`errmsg`（string）为错误说明。

---

<a id="post-v1voipnotificationwx_app_id"></a>

### 接收微信呼叫通知

**接口**：`POST /v1/voip/notification/:wx_app_id`

**调用方**：微信服务器。

微信服务器事件推送。处理 `iot_voip_notify` 事件。

**鉴权**： 微信签名校验 + AES 解密（若 `encrypt_type=aes`）

**流程**：

1. 校验签名
2. AES 解密（若加密）
3. 若 `action=join_voip_room`，校验联系人微信授权。访客通话同时校验分享关系和呼叫凭证，小程序主动呼叫使用共享设备通话票据。
4. 检查所需的设备音视频能力，调用 TiRTC Token 服务获取连接凭证。
5. 再次检查授权，然后通过 MQTT 向设备推送 `call_incoming`。

**成功响应**（HTTP 200）

```jsonc
{
  "errcode": 0, // 微信回调结果码，0 为成功
  "errmsg": "ok" // 微信回调结果说明
}
```

**错误码**

| errcode | 含义 |
|---------|------|
| 0 | 成功 |
| 2 | 意外的微信消息类型（非 `iot_voip_notify`） |
| 3 | `wx_app_id` 对应的微信 App 未配置 |
| 4 | 意外的 action、微信身份不一致或通话授权已失效 |
| 5 | 查询参数 signature 校验失败 |
| 9 | 请求体为空、解析失败、AES 消息签名 msg_signature 无效或解密失败 |
| 10 | 视频呼叫缺少可用视频编码、向设备推送 `call_incoming` 失败，或同一房间 10 分钟内重复回调仍在处理中 |

> **去重 / 重试**：以 `voip:notify:{wx_app_id}:{room_id}` 为键做 10 分钟去重。微信重试时，若上一笔仍在处理中 → `errcode 10`；若已完成 → `errcode 0`（幂等返回成功，避免重复建立 TiRTC 会话或向设备重复推送 `call_incoming`）。明确未下发时可重试。若无法确认 MQTT 下发结果或完成标记写入失败，窗口内保留占用，重推可能返回 `errcode 10`，不会据此再次下发。

**推送设备消息格式** (topic: `device/sn_{id}/cmd`):

```jsonc
{
  "type": "call_incoming", // 消息类型，固定 call_incoming
  "channel": "wx", // 通道，固定 wx
  "payload": { // 通知业务数据，字段含义如下
    "peer_id": "<实际返回的 peer_id>", // TiRTC WHIP 连接 URL
    "token": "<实际返回的 token>", // TiRTC JWT token
    "wx_app_id": "<实际返回的 wx_app_id>", // 微信 AppID
    "wx_model_id": "<实际返回的 wx_model_id>", // VoIP 硬件型号 ID
    "wx_room_id": "<实际返回的 wx_room_id>", // 微信 VoIP 房间 ID
    "wx_user_openid": "<实际返回的 wx_user_openid>", // 主叫用户 openid
    "wx_user_remark": "客厅联系人", // 当前设备联系人列表中该微信身份的独立备注名，未设置时为空
    "wx_server_token": "<实际返回的 wx_server_token>", // 微信服务端 token（设备接听时回传）
    "wx_session_key": "<实际返回的 wx_session_key>", // 微信会话密钥
    "wx_call_id": "<实际返回的 wx_call_id>", // Payload.id（Payload 可解析时携带）；服务端自动生成 Payload 时等于 /voip/device/call 返回的 call_id
    "wx_from": "<实际返回的 wx_from>", // 主叫标识（Payload 可解析时携带）
    "wx_room_type": "video", // 房间类型 voice/video
    "wx_payload": "eyJpZCI6Ii4uLiJ9" // 微信原始 Payload 字符串（通常是 Base64 文本），始终携带；服务端不改写该值
  }
}
```

| 字段 | 说明 |
|------|------|
| type | 消息类型，固定 `call_incoming` |
| channel | 通道，固定 `wx` |
| payload.peer_id | TiRTC WHIP 连接 URL |
| payload.token | TiRTC JWT token |
| payload.wx_app_id | 微信 AppID |
| payload.wx_model_id | VoIP 硬件型号 ID |
| payload.wx_room_id | 微信 VoIP 房间 ID |
| payload.wx_user_openid | 主叫用户 openid |
| payload.wx_user_remark | 当前设备联系人列表中该微信身份的独立备注名，未设置时为空 |
| payload.wx_server_token | 微信服务端 token（设备接听时回传） |
| payload.wx_session_key | 微信会话密钥 |
| payload.wx_payload | 微信原始 `Payload` 字符串（通常是 Base64 文本），始终携带；服务端不改写该值 |
| payload.wx_call_id | `Payload.id`（Payload 可解析时携带）；服务端自动生成 Payload 时等于 `/voip/device/call` 返回的 call_id |
| payload.wx_from | 主叫标识（Payload 可解析时携带） |
| payload.wx_room_type | 房间类型 `voice` 或 `video`，与 TiRTC 凭证一致。回调中的透传 Payload 无法解析、缺少类型或类型未知时，按旧版兼容规则使用 `voice` |

**路径参数**

| 参数 | 类型 | 必填 | 说明 |
|---|---|---|---|
| `wx_app_id` | string | 是 | 已配置的微信小程序 AppID |

**查询参数**

| 参数 | 类型 | 必填 | 说明 |
|---|---|---|---|
| `signature` | string | 是 | 微信 Token、timestamp、nonce 的签名 |
| `timestamp` | string | 是 | 微信请求时间戳 |
| `nonce` | string | 是 | 微信随机串 |
| `encrypt_type` | string | 否 | aes 表示加密 XML；其他值按明文 XML 解析 |
| `msg_signature` | string | AES 模式 | 包含密文的微信消息签名 |
| `openid` | string | 否 | 微信用户 OpenID；缺省时尝试从 Payload.to 获取 |

**XML 请求体**

根节点为 `xml`。AES 模式外层包含 `ToUserName`（string，接收方）和 `Encrypt`（string，加密消息）；解密后的内容与明文使用以下字段。

| 字段 | 类型 | 说明 |
|---|---|---|
| `ToUserName` | string | 接收方账号 |
| `FromUserName` | string | 发送方账号 |
| `CreateTime` | integer | 微信事件创建时间戳 |
| `MsgType` | string | 固定 event |
| `Event` | string | 固定 iot_voip_notify |
| `Action` | string | 固定 join_voip_room |
| `Sn` | string | 目标设备 ID |
| `RoomId` | string | 微信房间 ID |
| `SessionKey` | string | 微信会话密钥 |
| `ServerToken` | string | 微信服务端凭证 |
| `ModelId` | string | 设备型号 ID |
| `Payload` | string | 微信原始附加信息，通常为 Base64 JSON；解析后的 id/from/to/room_type 均为字符串，分别表示呼叫 ID、来源、目标 OpenID 和房间类型 |

**明文通知正文示例**

以下字段由微信产生；占位凭证不能用于建立呼叫。`Payload` 示例为 Base64 编码的 JSON，包含 `id`（呼叫 ID）、`from`（主叫标识）、`to`（目标 OpenID）、`room_type`（voice/video）。

```xml
<xml>
  <ToUserName>example_receiver</ToUserName> <!-- 接收方账号 -->
  <FromUserName>example_openid</FromUserName> <!-- 发送方账号 -->
  <CreateTime>1720000000</CreateTime> <!-- 事件创建时间，Unix 秒 -->
  <MsgType>event</MsgType> <!-- 固定为 event -->
  <Event>iot_voip_notify</Event> <!-- 固定的微信 VoIP 事件名 -->
  <Action>join_voip_room</Action> <!-- 加入微信 VoIP 房间 -->
  <Sn>TIRZ00000001</Sn> <!-- 目标设备 ID -->
  <RoomId>example_wx_room</RoomId> <!-- 本次微信房间 ID -->
  <SessionKey>WECHAT_SESSION_KEY</SessionKey> <!-- 微信会话密钥，占位值 -->
  <ServerToken>WECHAT_SERVER_TOKEN</ServerToken> <!-- 微信服务端凭证，占位值 -->
  <ModelId>HRHY_example</ModelId> <!-- 微信设备型号 ID -->
  <Payload>eyJpZCI6ImNhbGxfZXhhbXBsZV8wMDEiLCJmcm9tIjoiZXhhbXBsZV9vcGVuaWQiLCJ0byI6ImV4YW1wbGVfb3BlbmlkIiwicm9vbV90eXBlIjoidmlkZW8ifQ==</Payload> <!-- 微信原始透传信息，服务端不改写 -->
</xml>
```

**AES 模式外层正文示例**（与明文正文二选一；查询参数同时携带 `encrypt_type=aes` 和 `msg_signature`）：

```xml
<xml>
  <ToUserName>example_receiver</ToUserName> <!-- 接收方账号 -->
  <Encrypt>WECHAT_ENCRYPTED_MESSAGE</Encrypt> <!-- 微信生成的加密消息，占位值 -->
</xml>
```

这些字段由微信生成，设备和 H5 不直接构造此回调。返回 `errcode` 为 integer，`errmsg` 为 string；含义见本接口错误表。

---

<a id="get-v1voipdevicecontacts"></a>

### 查询设备的微信联系人

**接口**：`GET /v1/voip/device/contacts`

**调用方**：设备。

设备查询有效授权的小程序 VoIP 联系人。此接口只返回 `voip_device_auth` 中
`auth_status=active` 的联系人，
不包含设备联系人；查询完整联系人列表使用 call-server 的
`GET /v1/call/device/contacts`。

**鉴权**： ✅ `Authorization: Bearer <mqtt_token>`（JWT 需含 `device_id` claim）

**成功响应**（HTTP 200）

```jsonc
{
  "code": 0, // 业务码：本接口成功为 0
  "msg": "ok", // 结果说明，业务判断使用 code
  "data": { // 业务数据
    "contacts": [ // 当前设备的有效 VoIP 联系人，按授权创建时间倒序排列；没有联系人时为 []
      {
        "wx_open_id": "<实际返回的 wx_open_id>", // 微信用户 OpenID；发起外呼时作为 wx_user_openid
        "wx_app_id": "<实际返回的 wx_app_id>", // 授权所属的微信小程序 AppID
        "wx_model_id": "<实际返回的 wx_model_id>", // 授权对应的微信设备型号 ID；发起外呼时服务端从授权记录读取
        "remark": "小雨", // 当前设备对该 wx_open_id + wx_app_id 的独立备注；未设置时为空字符串
        "created_at": "2026-06-18T12:00:00Z" // 该设备授权记录的创建时间，RFC 3339 格式
      }
    ]
  }
}
```

`code`、`msg` 遵循 voip-server 的统一响应约定；`data` 字段如下：

| 字段 | 类型 | 说明 |
|------|------|------|
| data.contacts | object[] | 当前设备的有效 VoIP 联系人，按授权创建时间倒序排列；没有联系人时为 `[]` |
| data.contacts[].wx_open_id | string | 微信用户 OpenID；发起外呼时作为 `wx_user_openid` |
| data.contacts[].wx_app_id | string | 授权所属的微信小程序 AppID |
| data.contacts[].wx_model_id | string | 授权对应的微信设备型号 ID；发起外呼时服务端从授权记录读取 |
| data.contacts[].remark | string | 当前设备对该 `wx_open_id + wx_app_id` 的独立备注；未设置时为空字符串 |
| data.contacts[].created_at | string | 该设备授权记录的创建时间，RFC 3339 格式 |

**错误码**

| code | HTTP | 含义 |
|------|------|------|
| 401 | 401 | JWT 鉴权失败 |
| 50000 | 200 | 数据库查询失败 |

**请求参数**：无。

---

<a id="get-v1voipdevicecallers"></a>

### 查询微信联系人（兼容字段）

**接口**：`GET /v1/voip/device/callers`

**调用方**：设备。

查询设备的微信联系人，供使用 `list` 返回字段的既有设备调用。

**鉴权**：`Authorization: Bearer <mqtt_token>`（设备 JWT）。

**请求参数**：无。

**成功响应示例**（HTTP 200）

```jsonc
{
  "code": 0, // 业务码：本接口成功为 0
  "msg": "ok", // 结果说明，业务判断使用 code
  "data": { // 业务数据
    "list": [ // 联系人列表，无联系人时为 []
      {
        "wx_open_id": "example_openid", // 微信用户 OpenID
        "wx_app_id": "example_appid", // 微信小程序 AppID
        "wx_model_id": "example_model", // 授权设备型号 ID
        "remark": "小雨", // 联系人名称，未设置时为空
        "created_at": "2026-06-18T12:00:00Z" // 授权记录创建时间
      }
    ]
  }
}
```

**成功响应**：HTTP 200，`code=0`、`msg=ok`。

| 返回字段 | 类型 | 说明 |
|---|---|---|
| `data.list` | object[] | 联系人列表，无联系人时为 [] |
| `data.list[].wx_open_id` | string | 微信用户 OpenID |
| `data.list[].wx_app_id` | string | 微信小程序 AppID |
| `data.list[].wx_model_id` | string | 授权设备型号 ID |
| `data.list[].remark` | string | 联系人名称，未设置时为空 |
| `data.list[].created_at` | string | 授权记录创建时间 |

**错误码**：HTTP 401 + `401` 表示设备凭证无效；HTTP 200 + `50000` 表示查询失败。

---

<a id="post-v1voipdevicecall"></a>

### 设备发起微信呼叫

**接口**：`POST /v1/voip/device/call`

**调用方**：设备。

设备主动呼叫用户。

**鉴权**： ✅ `Authorization: Bearer <mqtt_token>`（JWT 需含 `device_id` claim）

**请求头**

| 字段 | 必填 | 说明 |
|------|:--:|------|
| Authorization | ✅ | `Bearer <mqtt_token>` |
| Content-Type | ✅ | `application/json` |

**请求体**

| 字段 | 类型 | 必填 | 说明 |
|------|------|:--:|------|
| device_id | string | ✅ | 主叫设备 ID |
| wx_user_openid | string | ✅ | 被叫用户 openid |
| wx_room_type | string | ✅ | `voice` 或 `video` |
| wx_app_id | string | | 微信 AppID，不传则用默认；必须与有效授权记录一致 |
| wx_version_type | int | | 版本类型：`0`=正式版、`1`=开发版、`2`=体验版 |
| wx_listener_name | string | | 被叫方展示名称 |
| wx_query | string | | 自定义查询参数 |
| wx_caller_camera_status | int | | 主叫摄像头状态：`0`=开启、`1`=关闭 |
| wx_listener_camera_status | int | | 被叫摄像头状态：`0`=开启、`1`=关闭 |
| payload | string | | 自定义 payload |

**视频 UI 参数**

| 场景 | 行为 |
|------|------|
| profile 已上报视频 UI 字段 | 呼叫使用 profile 中的 `camera_rotation`、`aspect_ratio`、`hor_mirror`、`vert_mirror`、`object_fit` |
| profile 的 `down_video_rotation` 为 `1` 或 `2` | 设备呼小程序时写入微信 query 的 `encodeVideoRotation`，并传给 TiRTC 的 `down_video_rotation` |
| profile 未上报 `down_video_rotation`，或值为 `0` | 不传旋转参数，使用微信和 TiRTC 的默认行为 |
| `wx_query` 包含同名字段 | 以 profile 为准 |
| profile 未上报某个字段 | 不向 query 添加该字段，使用小程序插件默认值 |

调用方不需要在每次 `/device/call` 请求中重复传视频 UI 参数。
小程序视频 UI 使用 `query`，不读取 `payload` 或 `wxa_payload`。

**payload 行为**

| 请求方式 | 行为 |
|----------|------|
| 省略 `payload` | 接口生成包含 `id`、`from`、`to`、`room_type` 的 JSON；`id` 等于响应中的 `call_id` |
| 传入自定义 `payload` | JSON 对象中的自定义字段保留，其他文本存入 `custom_payload`。服务端统一写入 `id`、`from`、`to`、`room_type` |

`payload` / `wxa_payload` 仅用于加入房间和设备通知链路，微信和 TiRTC 不解析其业务内容。

**发起条件**

| 检查项 | 规则 |
|--------|------|
| 设备状态 | 设备必须仍处于绑定状态 |
| 视频能力 | `wx_room_type=video` 时，上行或下行至少上报一种有效的视频编码；`none` 不表示视频能力 |
| VoIP 媒体参数 | `audio_rate` 为 8000 或 16000，`audio_channels` 为 1 或 2。已报的下行音频和上下行视频编码须符合 [探鸽云 Token 接口](https://docs.tange.ai/products/wxvoip/api-reference/server-api.html) |
| 联系人授权 | 指定 OpenID 对此设备的授权必须为 `active`。访客的分享关系还须有效。每次请求发给所选的一个微信账号，`wx_model_id` 取自授权记录。 |
| 小程序 | `wx_app_id` 用于选择小程序并匹配授权；省略时使用默认 AppID |
| 重复呼叫 | 同一设备或联系人 30 秒内不能重复发起；微信房间通知成功下发到在线设备后解除限制 |

**请求示例**

```jsonc
{
  "device_id": "TIRZ00000001", // 必填，主叫设备 ID
  "wx_user_openid": "<联系人列表中的wx_open_id>", // 必填，被叫用户 openid
  "wx_room_type": "video", // 必填，voice 或 video
  "wx_app_id": "<联系人列表中的wx_app_id>", // 可选，微信 AppID，不传则用默认；必须与有效授权记录一致
  "wx_version_type": 0, // 可选，版本类型：0=正式版、1=开发版、2=体验版
  "wx_listener_name": "小雨", // 可选，被叫方展示名称
  "wx_query": "source=device", // 可选，自定义查询参数
  "wx_caller_camera_status": 0, // 可选，主叫摄像头状态：0=开启、1=关闭
  "wx_listener_camera_status": 0, // 可选，被叫摄像头状态：0=开启、1=关闭
  "payload": "{\"id\":\"call_example_001\",\"from\":\"TIRZ00000001\",\"to\":\"example_openid\",\"room_type\":\"video\"}" // 可选，自定义 payload
}
```

**成功响应**（HTTP 200）

```jsonc
{
  "code": 0, // 业务码：本接口成功为 0
  "msg": "ok", // 结果说明，业务判断使用 code
  "data": { // 业务数据
    "call_id": "<实际返回的 call_id>" // 本次微信 VoIP 呼叫的关联 ID
  }
}
```

**错误码**

| code | HTTP | 含义 |
|------|------|------|
| 401 | 401 | JWT 缺失、无效、过期或缺少 `device_id` claim |
| 40000 | 200 | JSON 解析失败、必填字段缺失、wx_room_type 非法、device_id 与 JWT 不一致，或 VoIP 媒体参数缺失或不符合签发要求 |
| 40205 | 200 | 微信 VoIP 授权不存在或已失效 |
| 40900 | 200 | 同一设备或联系人短时间内重复发起 |
| 50001 | 200 | 微信 App 未配置 |
| 50002 | 200 | 微信 API 调用失败 |
| 50000 | 200 | 服务器内部错误（profile/授权查询、call_id 生成、Redis 预留等失败） |
| 6006 | 200 | 设备已解绑，需要重新完成设备绑定 |

微信主叫 API 返回错误码 `9` 时，服务端将授权标记为 `invalid`，通知设备刷新联系人，
并返回业务码 `40205`。该错误表示微信侧授权已不可用，不应直接等同于“用户主动取消”；
小程序需要重新检查微信授权状态并引导恢复。

**返回字段说明**

| 字段 | 类型 | 说明 |
|---|---|---|
| `data.call_id` | string | 本次微信 VoIP 呼叫的关联 ID |

---

<a id="post-v1voipdevicecall-ended"></a>

### 确认设备微信通话结束

**接口**：`POST /v1/voip/device/call-ended`

**调用方**：设备。

设备在指定房间的等待态和媒体连接均已关闭后上报。设备 JWT 的 `device_id`
须为该房间的设备，重复确认幂等。调度结束跟踪后仍接受对应保留记录的迟到回执。未知房间不改变任何记录。

**鉴权**： ✅ `Authorization: Bearer <mqtt_token>`

**请求体**

| 字段 | 类型 | 必填 | 说明 |
|------|------|:--:|------|
| wx_app_id | string | ✅ | 微信 AppID，最多 64 字符 |
| wx_room_id | string | ✅ | 微信房间 ID，最多 128 字符 |

**成功响应**（HTTP 200）

```json
{"code":0,"msg":"ok"}
```

| code | HTTP | 含义 |
|------|------|------|
| 401 | 401 | 设备 JWT 无效 |
| 40000 | 200 | 应用或房间字段无效 |
| 50000 | 200 | 暂时无法保存结束确认 |

---

<a id="post-v1voipuserwechat-mini-login"></a>

### 关联微信登录

**接口**：`POST /v1/voip/user/wechat-mini-login`

**调用方**：小程序。

微信 code 换 openid。

**鉴权**： ✅ `Authorization: Bearer <user_jwt>`（JWT 需含 `user_id` claim）

成功后服务端会将当前用户、`wx_app_id` 与返回的 `wx_user_openid` 关联 24 小时，
供后续 `contact-remark` / `auth-list` / `report-auth` / `delete-auth` 校验；小程序在查询或上报授权前
应重新调用本接口。

**请求头**

| 字段 | 必填 | 说明 |
|------|:--:|------|
| Authorization | ✅ | `Bearer <user_jwt>` |
| Content-Type | ✅ | `application/json` |

**请求体**

| 字段 | 类型 | 必填 | 说明 |
|------|------|:--:|------|
| code | string | ✅ | 微信登录 code |
| wx_app_id | string | | 微信 AppID，不传则用默认 |

**请求示例**

```jsonc
{
  "code": "<wx.login刚返回的code>", // 必填，wx.login 刚返回的临时代码
  "wx_app_id": "<实际小程序AppID>" // 可选，微信 AppID，不传则用默认
}
```

**成功响应**（HTTP 200）

```jsonc
{
  "code": 0, // 业务码：本接口成功为 0
  "msg": "ok", // 结果说明，业务判断使用 code
  "data": { // 业务数据
    "wx_user_openid": "<实际返回的 wx_user_openid>" // 当前用户在所指定小程序中的 OpenID
  }
}
```

**错误码**

| code | HTTP | 含义 |
|------|------|------|
| 401 | 401 | JWT 鉴权失败 |
| 40000 | 200 | JSON 解析失败或 code 为空 |
| 50001 | 200 | 微信 App 未配置 |
| 50002 | 200 | 微信 API 调用失败 |
| 50000 | 200 | 服务器内部错误（如 24h 登录绑定写入失败） |

**返回字段说明**

| 字段 | 类型 | 说明 |
|---|---|---|
| `data.wx_user_openid` | string | 当前用户在所指定小程序中的 OpenID |

---

<a id="get-v1voipusercontacts"></a>

### 查询指定设备的微信联系人

**接口**：`GET /v1/voip/user/contacts`

**调用方**：Web。

H5 查询指定设备的小程序 VoIP 联系人。此接口与设备接口分开鉴权，且只返回
`voip_device_auth` 中的联系人；查询完整联系人列表使用 call-server 的
`GET /v1/call/user/contacts?device_id=...`。

**鉴权**： ✅ `Authorization: Bearer <user_jwt>`（JWT 需含 `user_id` claim）

**查询参数**

| 字段 | 必填 | 说明 |
|------|:--:|------|
| device_id | ✅ | 当前用户名下的设备 ID |

**成功响应**（HTTP 200）

```jsonc
{
  "code": 0, // 业务码：本接口成功为 0
  "msg": "ok", // 结果说明，业务判断使用 code
  "data": { // 业务数据
    "contacts": [ // 指定设备的有效 VoIP 联系人，按授权创建时间倒序排列；没有联系人时为 []
      {
        "wx_open_id": "<实际返回的 wx_open_id>", // 微信用户 OpenID
        "wx_app_id": "<实际返回的 wx_app_id>", // 授权所属的微信小程序 AppID
        "wx_model_id": "<实际返回的 wx_model_id>", // 授权对应的微信设备型号 ID
        "remark": "小雨", // 当前设备对该 wx_open_id + wx_app_id 的独立备注；未设置时为空字符串
        "created_at": "2026-06-18T12:00:00Z" // 该设备授权记录的创建时间，RFC 3339 格式
      }
    ]
  }
}
```

`code`、`msg` 遵循 voip-server 的统一响应约定；`data.contacts` 的字段、排序和空列表行为与
`GET /v1/voip/device/contacts` 相同：

| 字段 | 类型 | 说明 |
|------|------|------|
| data.contacts | object[] | 指定设备的有效 VoIP 联系人，按授权创建时间倒序排列；没有联系人时为 `[]` |
| data.contacts[].wx_open_id | string | 微信用户 OpenID |
| data.contacts[].wx_app_id | string | 授权所属的微信小程序 AppID |
| data.contacts[].wx_model_id | string | 授权对应的微信设备型号 ID |
| data.contacts[].remark | string | 当前设备对该 `wx_open_id + wx_app_id` 的独立备注；未设置时为空字符串 |
| data.contacts[].created_at | string | 该设备授权记录的创建时间，RFC 3339 格式 |

**错误码**

| code | HTTP | 含义 |
|------|------|------|
| 401 | 401 | JWT 鉴权失败 |
| 40000 | 200 | 缺少 device_id |
| 40300 | 200 | 设备不属于当前用户 |
| 50000 | 200 | 数据库查询失败 |

---

<a id="get-v1voipuserauth-list"></a>

### 查询微信授权设备

**接口**：`GET /v1/voip/user/auth-list`

**调用方**：小程序。

查询当前微信用户在自有设备和收到的共享设备上的 VoIP 授权。每行 `remark` 为设备独立保存的备注。

**鉴权**： ✅ `Authorization: Bearer <user_jwt>`（JWT 需含 `user_id` claim）

**查询参数**

| 字段 | 必填 | 说明 |
|------|:--:|------|
| wx_app_id | | 微信 AppID，不传则使用默认 AppID |

服务端根据最近一次 `wechat-mini-login` 获取当前微信 OpenID，只返回同时满足以下条件的有效记录：

- 设备属于当前账号，或该授权关联当前账号仍有效的分享
- 授权记录属于当前微信 OpenID
- 授权记录属于指定小程序 AppID
- `auth_status=active`

**成功响应**（HTTP 200）

```jsonc
{
  "code": 0, // 业务码：本接口成功为 0
  "msg": "ok", // 结果说明，业务判断使用 code
  "data": { // 业务数据
    "list": [ // 当前微信身份在可访问设备上的有效授权记录；没有授权时为 []
      {
        "device_id": "TIRZ00000001", // 已授权的设备 ID
        "remark": "小雨", // 当前设备对该 wx_open_id + wx_app_id 的独立备注；未设置时为空字符串
        "authorized_device_name": "客厅学习机", // 创建该微信授权时使用的设备名称；不是设备当前绑定名称
        "auth_status": "active" // 授权状态；本接口只返回有效记录，因此固定为 active
      }
    ]
  }
}
```

| 字段 | 类型 | 说明 |
|------|------|------|
| data.list | object[] | 当前微信身份在可访问设备上的有效授权记录；没有授权时为 `[]` |
| data.list[].device_id | string | 已授权的设备 ID |
| data.list[].remark | string | 当前设备对该 `wx_open_id + wx_app_id` 的独立备注；未设置时为空字符串 |
| data.list[].authorized_device_name | string | 创建该微信授权时使用的设备名称；不是设备当前绑定名称 |
| data.list[].auth_status | string | 授权状态；本接口只返回有效记录，因此固定为 `active` |

**错误码**

| code | HTTP | 含义 |
|------|------|------|
| 401 | 401 | JWT 鉴权失败 |
| 40203 | 200 | 尚未完成 `wechat-mini-login`，微信登录状态不存在或已过期 |
| 50000 | 200 | Redis 或数据库查询失败 |

---

<a id="get-v1voipusercontact-remark"></a>

### 查询微信联系人名称

**接口**：`GET /v1/voip/user/contact-remark`

**调用方**：小程序。

兼容旧小程序查询当前 OpenID，`remark` 固定为空字符串。小程序应先调用 `wechat-mini-login`；服务端
据此确定 OpenID，客户端不传 `wx_open_id`。

**鉴权**： ✅ `Authorization: Bearer <user_jwt>`

**查询参数**

| 字段 | 必填 | 说明 |
|------|:--:|------|
| wx_app_id | | 微信 AppID，不传则使用默认 AppID |

**成功响应**

```jsonc
{
  "code": 0, // 业务码：本接口成功为 0
  "msg": "ok", // 结果说明，业务判断使用 code
  "data": { // 业务数据
    "wx_open_id": "<实际返回的 wx_open_id>", // 当前微信登录状态对应的 OpenID
    "remark": "" // 兼容字段，固定为空字符串
  }
}
```

| 字段 | 类型 | 说明 |
|------|------|------|
| data.wx_open_id | string | 最近一次 `wechat-mini-login` 确定的当前微信用户 OpenID |
| data.remark | string | 兼容字段，固定为 `""` |

**错误码**

| code | HTTP | 含义 |
|------|------|------|
| 401 | 401 | JWT 鉴权失败 |
| 40203 | 200 | 尚未完成 `wechat-mini-login`，微信登录状态不存在或已过期 |
| 50000 | 200 | Redis 或数据库查询失败 |

**返回字段说明**

| 字段 | 类型 | 说明 |
|---|---|---|
| `data.wx_open_id` | string | 当前微信登录状态对应的 OpenID |
| `data.remark` | string | 兼容字段，固定为空字符串 |

---

<a id="put-v1voipusercontact-remark"></a>

### 修改微信联系人名称

**接口**：`PUT /v1/voip/user/contact-remark`

**调用方**：小程序。

此兼容路径不写入备注。使用控制台联系人编辑，或 call-server 的设备联系人备注接口，按设备分别修改。

**鉴权**：`Authorization: Bearer <user_jwt>`。

旧请求字段 `wx_app_id`、`remark` 可以继续发送。通过 JWT 鉴权后返回 HTTP 200：

```json
{"code":40300,"msg":"请在控制台联系人列表中修改备注"}
```

JWT 无效返回 HTTP 401、`code=401`。本接口不影响授权关系、设备呼叫或联系人查询。

---

<a id="post-v1voipuserreport-auth"></a>

### 保存微信设备授权

**接口**：`POST /v1/voip/user/report-auth`

**调用方**：小程序。

上报 VoIP 授权（用户在小程序完成 `wx.requestDeviceVoIP` 后调用）。成功后推送 `callers_update` 通知到设备。

**鉴权**： ✅ `Authorization: Bearer <user_jwt>`（JWT 需含 `user_id` claim）

当前用户须拥有目标设备或持有有效分享。填写本人最近一次
`wechat-mini-login` 返回的 `wx_open_id`。同一设备可以分别保存多个微信联系人的授权。

**请求头**

| 字段 | 必填 | 说明 |
|------|:--:|------|
| Authorization | ✅ | `Bearer <user_jwt>` |
| Content-Type | ✅ | `application/json` |

**请求体**

| 字段 | 类型 | 必填 | 说明 |
|------|------|:--:|------|
| device_id | string | ✅ | 设备 ID |
| wx_open_id | string | ✅ | 微信用户 openid |
| wx_app_id | string | | 微信 AppID，不传则用默认 |
| wx_model_id | string | | 型号 ID，不传则用 App 配置的默认 model_id |
| remark | string | | 旧客户端兼容字段，接受 string 但忽略，不修改任何设备备注，也不因其长度拒绝授权 |
| device_name | string | `authorization_created=true` | 本次微信授权使用的设备名称，最多 13 个 Unicode 字符；必须与当前绑定名称一致 |
| authorization_created | bool | | 本次是否新建了微信授权；新授权为 `true`，微信已授权或状态恢复上报为 `false` |

`remark` 不参与授权更新。联系人备注按 `device_id + wx_open_id + wx_app_id` 独立保存，
通过 call-server 联系人备注接口编辑。旧共享备注不迁移、不作为回退；未设置时返回空字符串，控制台显示“微信用户”。

**请求示例**

```jsonc
{
  "device_id": "TIRZ00000001", // 必填，设备 ID
  "wx_open_id": "<wechat-mini-login返回的OpenID>", // 必填，微信用户 openid
  "wx_app_id": "<实际小程序AppID>", // 可选，微信 AppID，不传则用默认
  "remark": "小雨", // 可选，旧客户端兼容字段，接受 string 但忽略，不修改任何设备备注，也不因其长度拒绝授权
  "device_name": "客厅学习机", // authorization_created=true 时提供，本次微信授权使用的设备名称，最多 13 个 Unicode 字符；必须与当前绑定名称一致
  "authorization_created": true, // 可选，本次是否新建了微信授权；新授权为 true，微信已授权或状态恢复上报为 false
  "wx_model_id": "HRHY_example" // 可选，型号 ID，不传则用 App 配置的默认 model_id
}
```

**成功响应**（HTTP 200）

```jsonc
{
  "code": 0, // 业务码：本接口成功为 0
  "msg": "ok" // 结果说明，业务判断使用 code
}
```

成功响应不包含 `data` 字段。

**错误码**

| code | HTTP | 含义 |
|------|------|------|
| 401 | 401 | JWT 鉴权失败 |
| 40000 | 200 | JSON/必填字段错误、名称超长，或新授权使用的设备名与当前绑定名称不一致 |
| 40203 | 200 | 尚未完成微信登录，或 wx_open_id 与当前微信登录不一致 |
| 40300 | 200 | 当前账号无设备授权权限，或微信身份已关联另一账号的同设备授权 |
| 50000 | 200 | 数据库保存失败 |

---

<a id="post-v1voipuserdelete-auth"></a>

### 移除微信设备授权

**接口**：`POST /v1/voip/user/delete-auth`

**调用方**：小程序。

删除授权。实际删除到授权记录时推送 `callers_update` 通知到设备；重复删除保持幂等，
不会重复推送。

**鉴权**： ✅ `Authorization: Bearer <user_jwt>`（JWT 需含 `user_id` claim）

当前用户须拥有目标设备或持有有效分享。填写本人最近一次
`wechat-mini-login` 返回的 `wx_open_id`。只移除当前账号的授权。

**请求头**

| 字段 | 必填 | 说明 |
|------|:--:|------|
| Authorization | ✅ | `Bearer <user_jwt>` |
| Content-Type | ✅ | `application/json` |

**请求体**

| 字段 | 类型 | 必填 | 说明 |
|------|------|:--:|------|
| device_id | string | ✅ | 设备 ID |
| wx_open_id | string | ✅ | 微信用户 openid |
| wx_app_id | string | | 微信 AppID，不传则用默认 |

**请求示例**

```jsonc
{
  "device_id": "TIRZ00000001", // 必填，设备 ID
  "wx_open_id": "<wechat-mini-login返回的OpenID>", // 必填，微信用户 openid
  "wx_app_id": "<实际小程序AppID>" // 可选，微信 AppID，不传则用默认
}
```

**成功响应**（HTTP 200）

```jsonc
{
  "code": 0, // 业务码：本接口成功为 0
  "msg": "ok" // 结果说明，业务判断使用 code
}
```

成功响应不包含 `data` 字段。

**错误码**

| code | HTTP | 含义 |
|------|------|------|
| 401 | 401 | JWT 鉴权失败 |
| 40000 | 200 | JSON 解析失败或 device_id / wx_open_id 缺失 |
| 40203 | 200 | 尚未完成微信登录，或 wx_open_id 与当前微信登录不一致 |
| 40300 | 200 | 当前账号无设备授权权限 |
| 50000 | 200 | 数据库删除失败 |

---

<a id="post-v1voipusersn-ticket"></a>

### 获取微信设备授权票据

**接口**：`POST /v1/voip/user/sn-ticket`

**调用方**：小程序。

获取 SN ticket。当前用户须拥有目标设备或持有有效分享。
响应中的 `device_name` 为设备绑定名称，未设置名称时返回 `device_id`。

**鉴权**： ✅ `Authorization: Bearer <user_jwt>`（JWT 需含 `user_id` claim）

**请求头**

| 字段 | 必填 | 说明 |
|------|:--:|------|
| Authorization | ✅ | `Bearer <user_jwt>` |
| Content-Type | ✅ | `application/json` |

**请求体**

| 字段 | 类型 | 必填 | 说明 |
|------|------|:--:|------|
| device_id | string | ✅ | 设备 ID |
| wx_app_id | string | | 微信 AppID，不传则用默认 |

**请求示例**

```jsonc
{
  "device_id": "TIRZ00000001", // 必填，设备 ID
  "wx_app_id": "<实际小程序AppID>" // 可选，微信 AppID，不传则用默认
}
```

**成功响应**（HTTP 200）

```jsonc
{
  "code": 0, // 业务码：本接口成功为 0
  "msg": "ok", // 结果说明，业务判断使用 code
  "data": { // 业务数据
    "sn_ticket": "<实际返回的 sn_ticket>", // 用于小程序微信设备授权的票据
    "model_id": "<微信设备型号>", // 申请该票据时使用的型号
    "device_name": "客厅学习机" // 当前设备名称，用于微信授权展示
  }
}
```

小程序必须将响应中的 `device_name` 原样传给
`wx.requestDeviceVoIP.deviceName`，并在 `report-auth` 中同步上报，避免页面缓存名称与
服务端当前名称不一致。

**错误码**

| code | HTTP | 含义 |
|------|------|------|
| 401 | 401 | JWT 鉴权失败 |
| 40000 | 200 | JSON 解析失败或 device_id 为空 |
| 40300 | 200 | 当前账号无设备授权权限，或微信身份已关联另一账号的同设备授权 |
| 50001 | 200 | 微信 App 未配置或缺少 model_id |
| 50002 | 200 | 微信 API 调用失败 |
| 50000 | 200 | 服务器内部错误（设备归属校验或名称查询失败） |

**返回字段说明**

| 字段 | 类型 | 说明 |
|---|---|---|
| `data.sn_ticket` | string | 用于小程序微信设备授权的票据 |
| `data.device_name` | string | 当前设备名称，用于微信授权展示 |

---

<a id="post-shared-voip-call-ticket"></a>

### 获取共享设备通话票据

**接口**：`POST /v1/voip/user/shared-call-ticket`

**调用方**：小程序。

**鉴权**：用户 JWT。

持有设备分享的账号完成微信登录和设备通话授权后，在呼叫设备前提交 `device_id` 和 `wx_app_id` 两个字符串。成功返回 `code=0`，数据包含 `call_id` 和当前微信身份 `wx_open_id`。在微信呼叫的 JSON `payload` 中设置 `id=call_id`、`from=wx_open_id`、`to=device_id` 和 `device_share_call=true`。票据三分钟内可用，首次成功校验时绑定一个微信房间，并允许该房间的回调重试。分享或该微信授权失效时票据随之失效。

| 业务码 | 说明 |
|---|---|
| 40000 | 设备 ID 或微信应用 ID 为空或格式错误 |
| 40300 | 当前账号的分享或微信通话授权不可用 |
| 40203 | 微信登录无效，请重新登录微信 |
| 50000 | 通话服务暂不可用 |

---

<a id="post-v1voipusercancel"></a>

### 取消微信呼叫

**接口**：`POST /v1/voip/user/cancel`

**调用方**：小程序。

取消呼叫（小程序挂断后调用）。主人可向自有设备推送 `call_cancel`。访客可取消本人微信身份在当前分享下的对应房间，服务端登记取消后按部署配置重试下发。若启用有界调度，最长跟踪至房间创建后 24 小时。成功响应表示服务端已登记取消。

**鉴权**： ✅ `Authorization: Bearer <user_jwt>`（JWT 需含 `user_id` claim）

**请求头**

| 字段 | 必填 | 说明 |
|------|:--:|------|
| Authorization | ✅ | `Bearer <user_jwt>` |
| Content-Type | ✅ | `application/json` |

**请求体**

| 字段 | 类型 | 必填 | 说明 |
|------|------|:--:|------|
| device_id | string | ✅ | 设备 ID |
| wx_room_id | string | 访客必填 | 微信房间 ID |
| wx_app_id | string | 访客必填 | 微信小程序 AppID |

**请求示例**

```jsonc
{
  "device_id": "TIRZ00000001", // 必填，设备 ID
  "wx_room_id": "<本次微信通话的房间ID>" // 可选，微信房间 ID
}
```

**成功响应**（HTTP 200）

```jsonc
{
  "code": 0, // 业务码：本接口成功为 0
  "msg": "ok" // 结果说明，业务判断使用 code
}
```

**错误码**

| code | HTTP | 含义 |
|------|------|------|
| 401 | 401 | JWT 鉴权失败 |
| 40000 | 200 | JSON 解析失败或 device_id 为空 |
| 40300 | 200 | 设备不属于当前用户 |
| 50000 | 200 | MQTT 推送失败 |

---

<a id="post-v1voipinternalunbind"></a>

### 清理设备业务关联（内部）

**接口**：`POST /v1/voip/internal/unbind`

**调用方**：内部服务。

服务间调用：设备解绑后清理该设备未完成的外呼防重状态，删除全部 VoIP 授权记录，并发布 `callers_update` 通知设备刷新联系人。设备名称和 VoIP profile 由解绑事务清除，本接口不修改这两项。

调用方必须同时检查 HTTP 状态和业务码，本接口仅 `code=0` 表示清理成功；HTTP 200 下的 `code=50000` 仍表示失败。后台清理任务在失败时退避重试；MQTT 发布成功不代表设备已收到或完成刷新。

清理只处理仍处于解绑状态的设备。对已重新绑定的设备，迟到的请求返回成功并保留当前授权和通话。

**鉴权**：`X-Internal-Key` 请求头，值需匹配服务端配置的内部调用密钥。

**请求体**：

```jsonc
{
  "device_id": "TIRZ00000001" // 必填，需要清理业务关联的设备 ID
}
```



**成功响应**：

```jsonc
{
  "code": 0, // 业务码：本接口成功为 0
  "msg": "ok" // 结果说明，业务判断使用 code
}
```



| code | HTTP | 含义 |
|------|------|------|
| 40000 | 200 | JSON 解析失败或缺少 device_id |
| 40301 | 200 | 内部服务凭证未配置或不匹配 |
| 50000 | 200 | 数据库清理、外呼防重状态释放或联系人刷新通知发布失败 |

**请求体字段**

| 字段 | 类型 | 必填 | 说明 |
|---|---|---|---|
| `device_id` | string | 是 | 需要清理业务关联的设备 ID |

---

<a id="ai-server"></a>

## AI 对话与角色

服务：`ai-server`

面向 IoT 硬件设备和 H5 管理端，提供 AI 语音对话连接凭证与智能体配置。

H5 智能体管理页面由 user-server 的 `GET /agent?device_id=xxx` 提供。
旧页面链接使用 [AI 页面兼容入口](#get-v1aiagent)。
同源部署时，页面路径由 user-server 承载，`/v1/ai/*` 代理到 ai-server，参见
[`thing-connect.nginx.conf`](deploy/nginx/thing-connect.nginx.conf)。

**接口列表**

| 接口名称 | 调用方 | 方法 | 路径 | 鉴权要求与方式 |
|---|---|---|---|---|
| [获取 AI 对话凭证](#get-v1aitoken) | 设备 | GET | `/v1/ai/token` | 必需：正式设备 JWT（mqtt_token） |
| [列出角色](#get-v1airoles) | Web（含小程序内嵌页面） | GET | `/v1/ai/roles` | 必需：用户 JWT（user_jwt） |
| [查询默认角色](#get-v1airolesdefault) | Web（含小程序内嵌页面） | GET | `/v1/ai/roles/default` | 必需：用户 JWT（user_jwt） |
| [创建角色](#post-v1airoles) | Web（含小程序内嵌页面） | POST | `/v1/ai/roles` | 必需：用户 JWT（user_jwt） |
| [查询角色](#get-v1airolesid) | Web（含小程序内嵌页面） | GET | `/v1/ai/roles/:id` | 必需：用户 JWT（user_jwt） |
| [查询角色已关联的设备插件说明](#get-v1airolesidpluginsplugin_id) | Web、小程序 | GET | `/v1/ai/roles/:id/plugins/:plugin_id` | 必需：用户 JWT（user_jwt） |
| [导出角色配置](#get-v1airolesidexport) | Web、小程序 | GET | `/v1/ai/roles/:id/export` | 必需：用户 JWT（user_jwt） |
| [导入角色配置](#post-v1airolesimport) | Web、小程序 | POST | `/v1/ai/roles/import` | 必需：用户 JWT（user_jwt） |
| [预览新角色草稿](#post-v1airolesimportpreview) | Web、小程序 | POST | `/v1/ai/roles/import/preview` | 必需：用户 JWT（user_jwt） |
| [预览现有角色草稿](#post-v1airolesidimportpreview) | Web、小程序 | POST | `/v1/ai/roles/:id/import/preview` | 必需：用户 JWT（user_jwt） |
| [保存现有角色的导入草稿](#put-v1airolesidimport) | Web、小程序 | PUT | `/v1/ai/roles/:id/import` | 必需：用户 JWT（user_jwt） |
| [更新角色](#put-v1airolesid) | Web（含小程序内嵌页面） | PUT | `/v1/ai/roles/:id` | 必需：用户 JWT（user_jwt） |
| [删除角色](#delete-v1airolesid) | Web（含小程序内嵌页面） | DELETE | `/v1/ai/roles/:id` | 必需：用户 JWT（user_jwt） |
| [查询设备角色](#get-v1aidevicedevice_idrole) | Web（含小程序内嵌页面） | GET | `/v1/ai/device/:device_id/role` | 必需：用户 JWT（user_jwt） |
| [批量读取设备角色名](#device-role-cards) | Web、小程序 | POST | `/v1/ai/device-roles/summaries` | 用户 JWT |
| [读取设备当前角色名称](#get-device-role-summary) | Web、小程序 | GET | `/v1/ai/device/:device_id/role/summary` | 必需：用户 JWT（user_jwt） |
| [查询共享设备的当前角色（旧版）](#get-device-role-choices) | Web、小程序 | GET | `/v1/ai/device/:device_id/role/choices` | 必需：用户 JWT（user_jwt） |
| [共享设备旧版角色切换入口](#put-device-role-choices) | Web、小程序 | PUT | `/v1/ai/device/:device_id/role/choices` | 必需：用户 JWT（user_jwt） |
| [设置设备角色](#put-v1aidevicedevice_idrole) | Web（含小程序内嵌页面） | PUT | `/v1/ai/device/:device_id/role` | 必需：用户 JWT（user_jwt） |
| [清除设备角色](#delete-v1aidevicedevice_idrole) | Web（含小程序内嵌页面） | DELETE | `/v1/ai/device/:device_id/role` | 必需：用户 JWT（user_jwt） |
| [批量绑定角色](#post-v1aidevice-roles) | Web（含小程序内嵌页面） | POST | `/v1/ai/device-roles` | 必需：用户 JWT（user_jwt） |
| [批量查询角色绑定](#post-v1aidevice-rolesquery) | Web（含小程序内嵌页面） | POST | `/v1/ai/device-roles/query` | 必需：用户 JWT（user_jwt） |
| [批量删除角色绑定](#delete-v1aidevice-roles) | Web（含小程序内嵌页面） | DELETE | `/v1/ai/device-roles` | 必需：用户 JWT（user_jwt） |
| [列出角色类型](#get-v1airole-types) | Web（含小程序内嵌页面） | GET | `/v1/ai/role-types` | 必需：用户 JWT（user_jwt） |
| [查询会话记录](#get-v1aidevicedevice_idconversations) | Web（含小程序内嵌页面） | GET | `/v1/ai/device/:device_id/conversations` | 必需：用户 JWT（user_jwt） |
| [查看会话详情](#get-v1aidevicedevice_idconversationsid) | Web（含小程序内嵌页面） | GET | `/v1/ai/device/:device_id/conversations/:id` | 必需：用户 JWT 与会话记录凭证 |
| [删除会话记录](#delete-v1aidevicedevice_idconversationsid) | Web（含小程序内嵌页面） | DELETE | `/v1/ai/device/:device_id/conversations/:id` | 必需：设备主人的用户 JWT 与会话记录凭证 |
| [查询 TTS 音色](#get-v1aivoiceslanguagezh-cn) | Web（含小程序内嵌页面） | GET | `/v1/ai/voices` | 必需：用户 JWT（user_jwt） |
| [列出全局 MCP 工具](#get-v1aimcptools) | Web（含小程序内嵌页面） | GET | `/v1/ai/mcp/tools` | 必需：用户 JWT（user_jwt） |
| [查询全局 MCP 工具](#get-v1aimcptoolsid) | Web（含小程序内嵌页面） | GET | `/v1/ai/mcp/tools/:id` | 必需：用户 JWT（user_jwt） |
| [列出应用 MCP 工具](#get-v1aimcpapp-tools) | Web（含小程序内嵌页面） | GET | `/v1/ai/mcp/app-tools` | 必需：用户 JWT（user_jwt） |
| [创建应用 MCP 工具](#post-v1aimcpapp-tools) | Web（含小程序内嵌页面） | POST | `/v1/ai/mcp/app-tools` | 必需：用户 JWT（user_jwt） |
| [查询应用 MCP 工具](#get-v1aimcpapp-toolsid) | Web（含小程序内嵌页面） | GET | `/v1/ai/mcp/app-tools/:id` | 必需：用户 JWT（user_jwt） |
| [更新应用 MCP 工具](#put-v1aimcpapp-toolsid) | Web（含小程序内嵌页面） | PUT | `/v1/ai/mcp/app-tools/:id` | 必需：用户 JWT（user_jwt） |
| [删除应用 MCP 工具](#delete-v1aimcpapp-toolsid) | Web（含小程序内嵌页面） | DELETE | `/v1/ai/mcp/app-tools/:id` | 必需：用户 JWT（user_jwt） |
| [列出设备插件](#get-v1aiplugins) | Web（含小程序内嵌页面） | GET | `/v1/ai/plugins` | 必需：用户 JWT（user_jwt） |
| [创建设备插件](#post-v1aiplugins) | Web（含小程序内嵌页面） | POST | `/v1/ai/plugins` | 必需：用户 JWT（user_jwt） |
| [查询设备插件](#get-v1aipluginsid) | Web（含小程序内嵌页面） | GET | `/v1/ai/plugins/:id` | 必需：用户 JWT（user_jwt） |
| [更新设备插件](#put-v1aipluginsid) | Web（含小程序内嵌页面） | PUT | `/v1/ai/plugins/:id` | 必需：用户 JWT（user_jwt） |
| [删除设备插件](#delete-v1aipluginsid) | Web（含小程序内嵌页面） | DELETE | `/v1/ai/plugins/:id` | 必需：用户 JWT（user_jwt） |
| [列出知识库索引](#get-v1aiknowledgeindexes) | Web（含小程序内嵌页面） | GET | `/v1/ai/knowledge/indexes` | 必需：用户 JWT（user_jwt） |
| [创建知识库索引](#post-v1aiknowledgeindexes) | Web（含小程序内嵌页面） | POST | `/v1/ai/knowledge/indexes` | 必需：用户 JWT（user_jwt） |
| [查询知识库索引](#get-v1aiknowledgeindexesid) | Web（含小程序内嵌页面） | GET | `/v1/ai/knowledge/indexes/:id` | 必需：用户 JWT（user_jwt） |
| [更新知识库索引](#put-v1aiknowledgeindexesid) | Web（含小程序内嵌页面） | PUT | `/v1/ai/knowledge/indexes/:id` | 必需：用户 JWT（user_jwt） |
| [删除知识库索引](#delete-v1aiknowledgeindexesid) | Web（含小程序内嵌页面） | DELETE | `/v1/ai/knowledge/indexes/:id` | 必需：用户 JWT（user_jwt） |
| [分页查询知识库文档](#get-v1aiknowledgeindexesiddocumentspage1page_size20) | Web（含小程序内嵌页面） | GET | `/v1/ai/knowledge/indexes/:id/documents` | 必需：用户 JWT（user_jwt） |
| [列出知识库文件](#get-v1aiknowledgefiles) | Web（含小程序内嵌页面） | GET | `/v1/ai/knowledge/files` | 必需：用户 JWT（user_jwt） |
| [上传知识库文件](#post-v1aiknowledgefiles) | Web（含小程序内嵌页面） | POST | `/v1/ai/knowledge/files` | 必需：用户 JWT（user_jwt） |
| [删除知识库文件](#delete-v1aiknowledgefilesid) | Web（含小程序内嵌页面） | DELETE | `/v1/ai/knowledge/files/:id` | 必需：用户 JWT（user_jwt） |
| [清理设备业务关联（内部）](#post-v1aiinternalunbind) | 内部服务 | POST | `/v1/ai/internal/unbind` | 必需：内部密钥（X-Internal-Key） |

<a id="get-v1aitoken"></a>

### 获取 AI 对话凭证

**接口**：`GET /v1/ai/token`

**调用方**：设备。

获取 AI 连接凭证。服务端每次请求都在读取凭证缓存前检查设备是否仍绑定用户。

**鉴权**：`Authorization: Bearer <mqtt_token>`（正式设备 JWT，需含 `device_id` claim）

**请求头**

| 字段 | 必填 | 说明 |
|------|:--:|------|
| Authorization | ✅ | `Bearer <mqtt_token>`，由 device-server `/v1/device/token` 签发 |

**无请求体 / 查询参数**

**成功响应**（HTTP 200）

```jsonc
{
  "code": 200, // 业务码：本接口成功为 200
  "msg": "ok", // 结果说明，业务判断使用 code
  "data": { // 业务数据
    "peer_id": "<实际返回的 peer_id>", // AI 会话 TiRTC 连接目标
    "token": "<实际返回的 token>", // AI 会话连接凭证
    "role_id": "fin63bby1og0" // 实际使用的 AI 角色 ID
  }
}
```

| 字段 | 说明 |
|------|------|
| peer_id | WHIP 连接 URL，含 AI 角色信息 |
| token | TiRTC JWT token，用于建立 WHIP 连接 |
| role_id | 当前使用的角色 ID（优先设备绑定角色，否则 default_role_id） |

> 角色优先使用[设置设备角色](#put-v1aidevicedevice_idrole)保存的绑定。设备已绑定用户但未指定角色或角色读取失败时，使用 `default_role_id`。批量角色接口管理的云端绑定不参与这里的角色选择。

同一实例为同一设备、同一角色缓存成功凭证 60 秒。命中缓存不占用额度，失败结果不缓存。并发请求未命中时，同一实例将相同设备、角色和配置版本的请求合并为一次上游调用。

每台设备从首次调用上游起 60 秒内最多调用 6 次，所有角色和实例共享额度。上游调用失败也计次。超限时按响应头 `Retry-After` 指定的秒数等待后再试。

**错误码**

| code | HTTP | 含义 |
|------|------|------|
| 401 | 401 | 缺少 Authorization 头、JWT 无效或缺少 device_id claim |
| 6006 | 410 | 设备已解绑或无绑定记录，响应不含 `data`。停止重试，重新签名上报并完成绑定后再获取凭证 |
| 429 | 429 | 请求过于频繁，请稍后重试。响应头 `Retry-After` 为剩余等待秒数，最少 1 秒 |
| -1 | 200 | 上游探鸽云 API 网络/解析错误 |
| 上游透传 | 200 | 探鸽云返回的非零业务码直接透传给客户端 |
| 50000 | 500 | 无法确认设备绑定状态等内部错误，稍后重试 |

**返回字段说明**

| 字段 | 类型 | 说明 |
|---|---|---|
| `data.peer_id` | string | AI 会话 TiRTC 连接目标 |
| `data.token` | string | AI 会话连接凭证 |
| `data.role_id` | string | 实际使用的 AI 角色 ID |

### AI 角色管理

以下接口需要配置 `tirtc_aichat`，并使用用户 JWT 鉴权。角色由探鸽云保存，本站记录角色归属和供设备获取 AI 凭证时使用的角色绑定。

应用 MCP 工具、设备插件和知识库列表包含用户自己的资源及配置的默认资源。默认资源可读取；更新或删除资源要求当前用户拥有该资源。

创建或更新角色、应用 MCP 工具、设备插件和知识库时，若 AI 云服务以 HTTP 400 或 422 拒绝提交的配置（例如所选服务要求的模型或音色缺失），返回 HTTP 400、`code=40000`，`msg` 提示检查必填项和取值，不包含云端原始说明；修正请求后重试。网络故障、超时、云端其他失败以及查询、删除操作被云端拒绝时返回 HTTP 502、`code=50200`。

#### AI 资源字段

以下结构用于角色及资源接口。可选字段未配置时可能省略；上游返回的时间字符串原样保留。服务端没有声明的数值范围或默认值，由所选 AI 服务校验，客户端不要自行假定。

**角色请求体**

| 字段 | 类型 | 必填与说明 |
|---|---|---|
| `name` | string | 创建、更新均必填，非空且最多 64 个 Unicode 字符 |
| `region` | string | 创建时可选，国内 `cn01`、海外 `sg01`；去除首尾空白后缺省 `cn01`，最多 32 个 Unicode 字符。更新已有角色不会迁移地域，跨地域使用须新建角色 |
| `avatar` | string | 可选，头像地址 |
| `parent_role_id` | string | 可选，继承的角色 ID；须属同一应用，不能指向自身，最多一级父子关系 |
| `agent_config` | object | 可选，行为配置，子字段见下表 |
| `service_config` | object | 创建、更新均必填，模型与语音服务配置，子字段见下表 |
| `user_params` | object | 可选，自定义键值参数，值可为任意 JSON 类型 |

**`agent_config` 子字段**

| 字段 | 类型 | 必填与说明 |
|---|---|---|
| `prompt` | string | 可选，角色提示词 |
| `welcome_text` | string | 可选，静态欢迎语；使用 AI 欢迎语时传空字符串 |
| `welcome_prompt` | string | 可选，AI 欢迎语提示词；非空时每次新会话由当前大模型生成欢迎语。切回静态欢迎语时传空字符串清除 |
| `ali_rag` | object / null | 知识库绑定；显式传 `null` 清除绑定 |
| `ali_rag.index_id` | string | 设置知识库绑定时提供索引 ID |
| `ali_memory` | object | 可选，记忆配置 |
| `ali_memory.enable` | boolean | 记忆开关 |
| `video.enable` | boolean | 视频识别开关；`custom-compose` 使用，`false` 明确关闭，未设置时沿用基础配置。抽帧间隔及图片数量由云端统一管理 |
| `asr.hotwords` | string[] | 角色级 ASR 热词；空数组清除原有热词 |
| `voiceprint.enable` | boolean | `custom-compose` 的目标说话人声纹识别开关 |
| `enable_emotion` | boolean | 情感表达开关；`false` 明确关闭 |
| `mcp_tools` | string[] | 可选，绑定的 MCP 工具 ID |
| `device_plugins` | string[] | 可选，绑定的设备插件 ID |

**`service_config` 子字段**

| 字段 | 类型 | 必填与说明 |
|---|---|---|
| `name` | string | 必填，服务配置名称 |
| `type` | string | 必填，服务类型：`custom-compose`、`coze` 或 `qwen-agent` |
| `config` | object | 对应服务类型的配置 |
| `config.llm` | object | `custom-compose` 的文字模型配置；创建角色时建议明确提供 |
| `config.llm.provider` | string | LLM 提供方，使用 `ali-llm` |
| `config.llm.provider_params.model` | string | 模型名称：`qwen3.5-flash` 或 `qwen3.7-plus` |
| `config.tts` | object | `custom-compose` 的 TTS 组件 |
| `config.tts.provider` | string | TTS 提供方标识，使用 `ali-tts` 或 `ve-seed-tts-2` |
| `config.tts.provider_params` | object | TTS 参数 |
| `config.tts.provider_params.model` | string | 配置 TTS 时必填，使用音色列表中对应的 `model`（如 `cosyvoice-v3-flash`） |
| `config.tts.provider_params.voice` | string | `ali-tts` 必填，音色 ID，通过音色列表获取；与 `model` 成对提交 |
| `config.tts.provider_params.audio.voice_type` | string | `ve-seed-tts-2` 必填，选择 `seed-tts-2.0` 目录中的音色 ID |
| `config.tts.provider_params.audio.speech_rate` | integer | Seed 语速，-50～100，默认 0 |
| `config.tts.provider_params.audio.pitch_rate` | integer | Seed 音调，-12～12，默认 0 |
| `config.tts.provider_params.volume` | integer | 音量，范围由 TTS 提供方定义 |
| `config.tts.provider_params.rate` | number | 语速，范围由 TTS 提供方定义 |
| `config.tts.provider_params.pitch` | number | 音调，范围由 TTS 提供方定义 |
| `config.tts.provider_params.language_hints` | string[] | 语言提示列表 |
| `config.app_id` | string | `coze` 或 `qwen-agent` 的应用 ID |
| `config.bot_id` | string | `coze` 的 Bot ID |
| `config.private_key` | string | `coze` 的私钥，敏感字段；与 `public_key_id` 成对提供，或改用 `api_key` |
| `config.public_key_id` | string | `coze` 的公钥 ID |
| `config.workflow_id` | string | `coze` 的可选工作流 ID |
| `config.api_key` | string | `qwen-agent` 配置中的必填 API 密钥；`coze` 可用它替代私钥和公钥 ID 组合，敏感字段 |
| `config.workspace_id` | string | `qwen-agent` 配置中的必填工作空间 ID |

角色更新为全量替换：应先读取详情，再提交需要保留的完整角色配置；遗漏的行为配置不会自动保留。角色请求按上述结构转发，空字符串和空数组通常省略，在全量更新中用于清除原配置。若携带 `agent_config` 却省略 `ali_rag`，该字段仍会以 `null` 转发；仅修改其他行为配置时，应同时带上需要保留的知识库绑定。

创建、更新和导入时均校验资源。父角色须由当前账号拥有或为当前默认角色。知识库须由当前账号拥有或获得显式共享授权。可关联全局 MCP 目录中的工具、当前账号拥有或获得显式共享授权的 MCP 和设备插件，以及当前默认角色关联且未由其他账号私有持有的应用 MCP 和设备插件。

**服务配置的互斥形态**

角色示例展开 `custom-compose` 的完整字段。使用其他服务时，将整个 `service_config` 替换为以下对应结构；请求和响应使用相同结构，可选字段的实际返回取决于云端配置。

`coze`：

```jsonc
{
  "service_config": { // 模型与语音服务配置；创建、更新请求中必填，不同 type 的 config 结构不同
    "name": "Coze 服务", // 服务配置名称，请求中必填
    "type": "coze", // 服务类型：custom-compose、coze 或 qwen-agent
    "config": { // 所选服务类型的配置
      "app_id": "<Coze应用ID>", // 所选 Coze/Qwen 服务的应用 ID
      "bot_id": "<Coze Bot ID>", // Coze Bot ID
      "private_key": "<Coze私钥>", // Coze 私钥，敏感字段；示例仅为占位值
      "public_key_id": "<Coze公钥ID>", // Coze 公钥 ID
      "workflow_id": "<Coze工作流ID>" // 可选，Coze 工作流 ID
    }
  }
}
```

`qwen-agent`：

```jsonc
{
  "service_config": { // 模型与语音服务配置；创建、更新请求中必填，不同 type 的 config 结构不同
    "name": "Qwen Agent 服务", // 服务配置名称，请求中必填
    "type": "qwen-agent", // 服务类型：custom-compose、coze 或 qwen-agent
    "config": { // 所选服务类型的配置
      "app_id": "<Qwen应用ID>", // 所选 Coze/Qwen 服务的应用 ID
      "api_key": "<Qwen API密钥>", // Qwen 配置必填 API 密钥，敏感字段
      "workspace_id": "<Qwen工作空间ID>" // Qwen 配置必填工作空间 ID
    }
  }
}
```

**角色返回对象**

| 字段 | 类型 | 返回条件与说明 |
|---|---|---|
| `id` | string | 角色 ID |
| `region` | string | 可选，云端实际地域；旧数据或上游未返回时省略，不据此推断地域 |
| `name` | string | 可选，角色名称 |
| `avatar` | string | 可选，头像地址 |
| `app_id` | string | 可选，云端应用 ID |
| `user_id` | string | 可选，云端用户 ID，与本站数字用户 ID 区分 |
| `parent_role_id` | string | 可选，父角色 ID |
| `agent_config` | object | 可选，行为配置，子字段见上表 |
| `service_config` | object | 可选，服务配置，子字段见上表 |
| `user_params` | object | 可选，自定义参数 |
| `created_at` | string | 可选，云端创建时间 |
| `updated_at` | string | 可选，云端更新时间 |

**应用级 MCP 工具对象**

| 字段 | 类型 | 请求与返回说明 |
|---|---|---|
| `id` | string | 仅返回，工具 ID |
| `app_id` | string | 仅返回，可选的云端应用 ID |
| `enabled` | boolean | 请求可选，工具是否启用；返回包含实际值 |
| `config` | object | 创建必填，更新可选；返回可能省略 |
| `config.enable` | boolean | 可选，运行时开关；与外层 `enabled` 是不同字段 |
| `config.name` | string | 工具名称 |
| `config.url` | string | MCP 服务地址 |
| `config.description` | string | 可选，工具描述 |
| `config.type` | string | 可选，传输协议 `sse` 或 `streamableHttp` |
| `config.authentication` | object | 可选，服务认证配置 |
| `config.authentication.type` | string | 认证类型 `BearerToken` |
| `config.authentication.bearer_token` | string | 认证凭证，敏感字段 |

**设备插件对象**

| 字段 | 类型 | 请求与返回说明 |
|---|---|---|
| `id` | string | 仅返回，插件 ID |
| `app_id` | string | 仅返回，可选的云端应用 ID |
| `name` | string | 创建和更新必填，插件名称 |
| `action` | string | 创建和更新必填，设备指令标识 |
| `description` | string | 可选，插件说明 |
| `input_params` | object[] | 可选，输入参数定义 |
| `return_params` | object[] | 可选，返回参数定义，与输入参数使用相同结构 |
| `created_at` | string | 仅返回，可选的创建时间 |
| `updated_at` | string | 仅返回，可选的更新时间 |

`input_params[]` 和 `return_params[]` 的每项包含：

| 字段 | 类型 | 说明 |
|---|---|---|
| `name` | string | 参数名称，可选字段 |
| `type` | string | 参数类型：`string`、`integer`、`boolean`、`array` 或 `object` |
| `description` | string | 可选，参数说明 |
| `required` | boolean | 参数是否必填；未传时为 `false` |
| `enum` | string[] | 可选，允许的取值列表 |
| `default_value` | string | 可选，默认值的字符串表示 |

**知识库索引返回对象**

| 字段 | 类型 | 说明 |
|---|---|---|
| `index_id` | string | 知识库索引 ID |
| `name` | string | 索引名称 |
| `description` | string | 可选，索引描述 |
| `document_ids` | string[] | 可选，关联文档 ID 列表 |

<a id="get-v1airole-types"></a>

#### 列出角色类型

**接口**：`GET /v1/ai/role-types`

**调用方**：Web（含小程序内嵌页面）。

**鉴权**：`Authorization: Bearer <user_jwt>`（用户 JWT）。

列出管理员启用的角色类型，按 `sort_order/name/id` 升序排列。

**成功响应**（HTTP 200）

```json
{"code":200,"data":{"items":[{"id":"preset-022","name":"春溪知音","voice_id":"longxiaochun_v3","voice_model":"cosyvoice-v3-flash","prompt":"角色默认提示词","sort_order":10,"status":"published","revision":4}]}}
```

使用 `/v1/ai/voices` 中匹配 `voice_id` 与 `voice_model` 的音色取得试听地址；试听不选中类型。选择类型后将 `prompt` 复制到角色的 `agent_config.prompt`，音色与模型按所属提供方复制到 `service_config.config.tts.provider_params`：阿里使用 `provider=ali-tts`、`model=cosyvoice-v3-flash` 和 `voice`；Seed 使用 `provider=ve-seed-tts-2`、`model=seed-tts-2.0` 和 `audio.voice_type`。跨提供方切换时语速、音调恢复该模型的默认值，不复用原提供方的密钥和专有参数。用户可编辑提示词，再通过原有创建或更新角色接口保存。模板后续修改或停用不会覆盖用户已保存的角色。 用户端的新建与编辑共用“角色”面板，默认提示词可通过“自定义”开关编辑；“语音设置”位于同一面板下方。保存时可在 `user_params` 中记录 `role_type_id`、`role_type_revision` 和 `role_type_custom`，用于再次编辑时回显选择与自定义状态。这些可选字段不触发服务端模板同步；没有这些字段的旧角色保持原有音色和提示词。

**错误响应**：目录不可用返回 HTTP 503 + `code=503`，用户端仍可手动编辑角色；JWT 无效按统一鉴权响应处理。

<a id="get-v1airoles"></a>

#### 列出角色

**接口**：`GET /v1/ai/roles`

**调用方**：Web（含小程序内嵌页面）。

列出当前用户创建的非默认角色。云端详情按有界并发读取，按本地索引顺序返回，读取失败或超时的角色跳过。

**鉴权**：`Authorization: Bearer <user_jwt>`（用户 JWT）

**成功响应**（HTTP 200）

```jsonc
{
  "code": 200, // 业务码：本接口成功为 200
  "msg": "ok", // 结果说明，业务判断使用 code
  "data": { // 业务数据
    "items": [ // 结果列表；元素示例完整展示对象字段
      {
        "id": "finxxxxxxxx", // 只读，角色 ID
        "name": "我的助手", // 名称
        "avatar": "https://cdn.example.com/assistant.png", // 可选，角色头像地址
        "app_id": "2818153", // 只读，云端应用 ID
        "user_id": "cloud_user_example", // 只读，云端用户 ID，与本站数字用户 ID 区分
        "parent_role_id": "fin_parent_example", // 可选，继承的父角色 ID
        "agent_config": { // 可选，角色行为配置
          "prompt": "你是一个智能助手，请用简体中文回答。", // 可选，角色提示词
          "welcome_text": "你好！有什么可以帮你？", // 可选，开场白
          "ali_rag": { // 知识库绑定；null 表示未绑定
            "index_id": "idx_001" // 知识库索引 ID
          },
          "ali_memory": { // 可选，记忆配置
            "enable": true // 记忆开关
          },
          "mcp_tools": ["app_tool_001"], // 可选，绑定的 MCP 工具 ID 列表
          "device_plugins": ["plg_001"] // 可选，绑定的设备插件 ID 列表
        },
        "service_config": { // 模型与语音服务配置；创建、更新请求中必填，不同 type 的 config 结构不同
          "name": "中文语音服务", // 服务配置名称，请求中必填
          "type": "custom-compose", // 服务类型：custom-compose、coze 或 qwen-agent
          "config": { // 所选服务类型的配置
            "llm": { "provider": "ali-llm", "provider_params": { "model": "qwen3.5-flash" } }, // 文字模型配置
            "tts": { // 可选，custom-compose 的语音合成组件
              "provider": "ali-tts", // 阿里 TTS 提供方标识
              "provider_params": { // TTS 参数，取值范围由提供方定义
                "model": "cosyvoice-v3-flash", // 必填，与所选音色匹配的 TTS 模型
                "voice": "<音色列表返回的ID>", // 音色列表返回的 ID
                "volume": 50, // 音量，范围由提供方定义
                "rate": 1.0, // 语速，范围由提供方定义
                "pitch": 1.0, // 音调，范围由提供方定义
                "language_hints": ["zh-CN"] // 语言提示列表
              }
            }
          }
        },
        "user_params": { // 可选，自定义参数对象，值可为任意 JSON 类型
          "locale": "zh-CN" // 自定义参数示例键，非固定协议字段
        },
        "created_at": "2026-09-01T10:00:00Z", // 只读，创建时间，保留云端返回格式
        "updated_at": "2026-09-01T10:00:00Z" // 只读，更新时间，保留云端返回格式
      }
    ],
    "total": 1 // 结果数量，计数规则见本接口字段表
  }
}
```

**返回字段**：`data.items` 为角色对象数组，`data.total` 为本次返回的角色数（integer）；每项的完整字段见 [AI 资源字段](#ai-资源字段)。

**请求参数**：无。

<a id="get-v1airolesdefault"></a>

#### 查询默认角色

**接口**：`GET /v1/ai/roles/default`

**调用方**：Web（含小程序内嵌页面）。

获取全局默认角色的公开配置。服务凭据、服务连接参数及未公开的扩展配置省略。知识库关联只向拥有该索引或获得显式共享授权的账号返回。

**鉴权**：`Authorization: Bearer <user_jwt>`（用户 JWT）

**成功响应**（HTTP 200）

```jsonc
{
  "code": 200, // 业务码：本接口成功为 200
  "msg": "ok", // 结果说明，业务判断使用 code
  "data": { // 业务数据
    "id": "fin63bby1og0", // 只读，角色 ID
    "name": "默认助手", // 名称
    "avatar": "https://cdn.example.com/assistant.png", // 可选，角色头像地址
    "app_id": "2818153", // 只读，云端应用 ID
    "user_id": "cloud_user_example", // 只读，云端用户 ID，与本站数字用户 ID 区分
    "parent_role_id": "fin_parent_example", // 可选，继承的父角色 ID
    "agent_config": { // 可选，角色行为配置
      "prompt": "你是一个智能助手，请用简体中文回答。", // 可选，角色提示词
      "welcome_text": "你好！有什么可以帮你？", // 可选，开场白
      "ali_rag": { // 知识库绑定；null 表示未绑定
        "index_id": "idx_001" // 知识库索引 ID
      },
      "ali_memory": { // 可选，记忆配置
        "enable": true // 记忆开关
      },
      "mcp_tools": ["app_tool_001"], // 可选，绑定的 MCP 工具 ID 列表
      "device_plugins": ["plg_001"] // 可选，绑定的设备插件 ID 列表
    },
    "service_config": { // 模型与语音服务配置；创建、更新请求中必填，不同 type 的 config 结构不同
      "name": "中文语音服务", // 服务配置名称，请求中必填
      "type": "custom-compose", // 服务类型：custom-compose、coze 或 qwen-agent
      "config": { // 所选服务类型的配置
        "llm": { "provider": "ali-llm", "provider_params": { "model": "qwen3.5-flash" } }, // 文字模型配置
        "tts": { // 可选，custom-compose 的语音合成组件
          "provider": "ali-tts", // 阿里 TTS 提供方标识
          "provider_params": { // TTS 参数，取值范围由提供方定义
            "model": "cosyvoice-v3-flash", // 必填，与所选音色匹配的 TTS 模型
            "voice": "<音色列表返回的ID>", // 音色列表返回的 ID
            "volume": 50, // 音量，范围由提供方定义
            "rate": 1.0, // 语速，范围由提供方定义
            "pitch": 1.0, // 音调，范围由提供方定义
            "language_hints": ["zh-CN"] // 语言提示列表
          }
        }
      }
    },
    "user_params": { // 可选，自定义参数对象，值可为任意 JSON 类型
      "locale": "zh-CN" // 自定义参数示例键，非固定协议字段
    },
    "created_at": "2026-09-01T10:00:00Z", // 只读，创建时间，保留云端返回格式
    "updated_at": "2026-09-01T10:00:00Z" // 只读，更新时间，保留云端返回格式
  }
}
```

**错误码**

| code | HTTP | 含义 |
|------|------|------|
| 401 | 401 | 未登录或 token 无效 |
| 40400 | 404 | 未配置 default_role_id，或 AI 云服务中不存在该默认角色 |
| 50200 | 502 | AI 云服务暂不可用 |

**返回字段**：`data` 为角色返回对象，完整字段见 [AI 资源字段](#ai-资源字段)。

`data.device_plugin_refs` 为默认角色已关联设备插件的只读名称列表，元素包含 `id` 和 `name`，按关联顺序去重。无关联时返回 `[]`。插件不存在、名称查询失败或超时时保留 `id`，`name` 为空字符串。名称查询结果独立于角色详情状态以及插件详情、修改和删除权限。关联 ID 来自 `agent_config.device_plugins`。

**请求参数**：无。

<a id="post-v1airoles"></a>

#### 创建角色

**接口**：`POST /v1/ai/roles`

**调用方**：Web（含小程序内嵌页面）。

创建角色（代理至探鸽云，成功后记录到本地 `ai_user_role`）。

**鉴权**：`Authorization: Bearer <user_jwt>`（用户 JWT）

**请求头**

| 字段 | 必填 | 说明 |
|------|:--:|------|
| Authorization | ✅ | `Bearer <user_jwt>` |
| Content-Type | ✅ | `application/json` |

**请求体**

| 字段 | 类型 | 必填 | 说明 |
|------|------|:--:|------|
| name | string | ✅ | 角色名称 |
| agent_config | object | | 角色配置（prompt、welcome_text 等） |

**请求示例**

```jsonc
{
  "name": "我的助手", // 必填，角色名称
  "avatar": "https://cdn.example.com/assistant.png", // 可选，角色头像地址
  "parent_role_id": "fin_parent_example", // 可选，继承的父角色 ID
  "agent_config": { // 可选，角色配置（prompt、welcome_text 等）
    "prompt": "你是一个智能助手，请用简体中文回答。", // 可选，角色提示词
    "welcome_text": "你好！有什么可以帮你？", // 可选，开场白
    "ali_rag": { // 可选，知识库绑定；null 表示清除
      "index_id": "idx_001" // 知识库索引 ID
    },
    "ali_memory": { // 可选，记忆配置
      "enable": true // 记忆开关
    },
    "mcp_tools": ["app_tool_001"], // 可选，绑定的 MCP 工具 ID 列表
    "device_plugins": ["plg_001"] // 可选，绑定的设备插件 ID 列表
  },
  "service_config": { // 模型与语音服务配置；创建、更新请求中必填，不同 type 的 config 结构不同
    "name": "中文语音服务", // 服务配置名称，请求中必填
    "type": "custom-compose", // 服务类型：custom-compose、coze 或 qwen-agent
    "config": { // 所选服务类型的配置
      "llm": { "provider": "ali-llm", "provider_params": { "model": "qwen3.5-flash" } }, // 文字模型配置
      "tts": { // 可选，custom-compose 的语音合成组件
        "provider": "ali-tts", // 阿里 TTS 提供方标识
        "provider_params": { // TTS 参数，取值范围由提供方定义
          "model": "cosyvoice-v3-flash", // 必填，与所选音色匹配的 TTS 模型
          "voice": "<音色列表返回的ID>", // 音色列表返回的 ID
          "volume": 50, // 音量，范围由提供方定义
          "rate": 1.0, // 语速，范围由提供方定义
          "pitch": 1.0, // 音调，范围由提供方定义
          "language_hints": ["zh-CN"] // 语言提示列表
        }
      }
    }
  },
  "user_params": { // 可选，自定义参数对象，值可为任意 JSON 类型
    "locale": "zh-CN" // 自定义参数示例键，非固定协议字段
  }
}
```

**成功响应**（HTTP 200）

```jsonc
{
  "code": 200, // 业务码：本接口成功为 200
  "msg": "ok", // 结果说明，业务判断使用 code
  "data": { // 业务数据
    "id": "finxxxxxxxx", // 只读，角色 ID
    "name": "我的助手", // 角色名称
    "avatar": "https://cdn.example.com/assistant.png", // 可选，角色头像地址
    "app_id": "2818153", // 只读，云端应用 ID
    "user_id": "cloud_user_example", // 只读，云端用户 ID，与本站数字用户 ID 区分
    "parent_role_id": "fin_parent_example", // 可选，继承的父角色 ID
    "agent_config": { // 角色配置（prompt、welcome_text 等）
      "prompt": "你是一个智能助手，请用简体中文回答。", // 可选，角色提示词
      "welcome_text": "你好！有什么可以帮你？", // 可选，开场白
      "ali_rag": { // 知识库绑定；null 表示未绑定
        "index_id": "idx_001" // 知识库索引 ID
      },
      "ali_memory": { // 可选，记忆配置
        "enable": true // 记忆开关
      },
      "mcp_tools": ["app_tool_001"], // 可选，绑定的 MCP 工具 ID 列表
      "device_plugins": ["plg_001"] // 可选，绑定的设备插件 ID 列表
    },
    "service_config": { // 模型与语音服务配置；创建、更新请求中必填，不同 type 的 config 结构不同
      "name": "中文语音服务", // 服务配置名称，请求中必填
      "type": "custom-compose", // 服务类型：custom-compose、coze 或 qwen-agent
      "config": { // 所选服务类型的配置
        "llm": { "provider": "ali-llm", "provider_params": { "model": "qwen3.5-flash" } }, // 文字模型配置
        "tts": { // 可选，custom-compose 的语音合成组件
          "provider": "ali-tts", // 阿里 TTS 提供方标识
          "provider_params": { // TTS 参数，取值范围由提供方定义
            "model": "cosyvoice-v3-flash", // 必填，与所选音色匹配的 TTS 模型
            "voice": "<音色列表返回的ID>", // 音色列表返回的 ID
            "volume": 50, // 音量，范围由提供方定义
            "rate": 1.0, // 语速，范围由提供方定义
            "pitch": 1.0, // 音调，范围由提供方定义
            "language_hints": ["zh-CN"] // 语言提示列表
          }
        }
      }
    },
    "user_params": { // 可选，自定义参数对象，值可为任意 JSON 类型
      "locale": "zh-CN" // 自定义参数示例键，非固定协议字段
    },
    "created_at": "2026-09-01T10:00:00Z", // 只读，创建时间，保留云端返回格式
    "updated_at": "2026-09-01T10:00:00Z" // 只读，更新时间，保留云端返回格式
  }
}
```

**完整请求与返回字段**：见 [AI 资源字段](#ai-资源字段)中的角色请求体、嵌套配置与角色返回对象。创建成功后若详情读取失败，`data` 只保证包含 `id`，客户端可通过详情接口重试读取。

<a id="get-v1airolesidexport"></a>

#### 导出角色配置

**接口**：`GET /v1/ai/roles/:id/export`

**调用方**：Web、小程序。

**鉴权**：`Authorization: Bearer <user_jwt>`（用户 JWT）。

| 路径参数 | 说明 |
|---|---|
| `id` | 当前账号拥有的角色 ID，或查询默认角色接口返回的当前默认角色 ID |

登录账号可导出自建角色及[当前全局默认角色](#get-v1airolesdefault)。文件可包含该角色已关联的工具和设备插件的脱敏配置。默认角色为只读，可通过[导入角色配置](#post-v1airolesimport)创建独立副本。成功返回 HTTP 200，`data.document` 是可直接保存为文件的 UTF-8 JSON 文本，最大 256 KiB。

文件包含 `version: 1`、`role`、`resources`，以及需要重新填写的 `credential_fields`。应用 MCP 以 ID 复用，文件仅记录启用状态、名称、协议和认证类型等可公开设置。角色文件不包含 MCP 连接地址、凭据、设备绑定、会话或已保存的长期记忆。

默认角色文件保留公开的服务和行为配置。默认角色关联的知识库仅在调用者拥有或获得显式共享授权时保留，私有且未获授权的 MCP 和插件关联也会省略。副本复用保留的资源和索引，知识库的所有权及内容权限沿用原索引。

无权导出返回 HTTP 403、`code=40300`。角色不存在返回 HTTP 404、`code=40400`。角色正在删除或处理返回 HTTP 409、`code=40900`。依赖无法解析或文件超过限制时返回 HTTP 400、`code=40000`。云服务故障返回 HTTP 502、`code=50200`。

<a id="post-v1airolesimport"></a>

#### 导入角色配置

**接口**：`POST /v1/ai/roles/import`

**调用方**：Web、小程序。

**鉴权**：`Authorization: Bearer <user_jwt>`（用户 JWT）。

导入请求的 `Content-Type` 为 `application/json`。请求体提交 `document` 原文。若文件声明 `credential_fields`，用 `credentials` 对象按字段路径单独提交凭据，例如 `{"/service_config/config/api_key":"<重新输入的密钥>"}`。已配置授权的应用 MCP 继续使用目标账号可访问的工具凭据。知识库文档由其索引管理。

客户端在用户保存时可以传 `edits`，其中每条包含 `path`（从角色对象出发的字段名数组，如 `["agent_config","prompt"]`）和可选的 `value`。省略 `value` 表示清除字段，显式 `null` 表示写入 JSON null。服务端依据文件原文应用草稿编辑，核验资源访问权限与凭据。

若用户在草稿中移除了关联，保存请求应带上预览时使用的 `remove_resources`。每项都须匹配文件原文中的 `kind` 和 `id`，服务端先移除这些关联，再核验剩余资源和编辑。

导入创建独立的角色 ID。父角色、MCP、插件和知识库必须在当前应用存在且对账号可用，导入前会核查 MCP、插件和知识库快照。目标资源变化时请核对资源并重新导出。移除副本上的资源关联仅影响副本，修改共用资源定义会影响引用该资源的角色。

当前应用的默认角色所关联的应用 MCP 和设备插件可用于导入副本。服务端以实时读取的默认角色关联为准，校验资源的应用范围和文件快照；其他账号的私有资源仍需通过已配置的共享授权。资源管理接口继续按独立权限控制详情、更新和删除。

成功返回 HTTP 200，`data` 包含新角色的 `id` 和 `name`。文件、凭据或依赖校验失败返回 HTTP 400、`code=40000`。账号操作冲突返回 HTTP 409、`code=40900`。云服务故障返回 HTTP 502、`code=50200`。

若提示云端创建结果或清理结果待确认，请联系管理员核对后再导入。

<a id="post-v1airolesimportpreview"></a>

#### 预览新角色草稿

**接口**：`POST /v1/ai/roles/import/preview`

**调用方**：Web、小程序。

**鉴权**：用户 JWT。

请求体使用[导入角色配置](#post-v1airolesimport)的 `document` 和 `credentials`，可选 `remove_resources` 接收用户明确选择移除的文件关联，每项包含 `kind` 和 `id`，格式与文件清单一致。成功返回 HTTP 200，`data` 是供客户端填充草稿的角色配置，凭据字段已移除。关联资源缺失或账号无权访问时，`data.resource_issues` 列出 `kind`、`id`、可选文件内名称 `name` 和 `message`，客户端保留原关联并禁止保存。在草稿获取资源访问权限后可以重新校验，也可显式移除选定关联再校验。资源配置与文件不符时返回 HTTP 400，上游服务故障时返回 HTTP 502。用户点「保存」时，客户端提交原始文件、草稿编辑和同一份 `remove_resources`，服务端重新验证剩余关联。预览中的移除只影响当前草稿。

`data.device_plugin_refs` 提供已通过校验的插件显示名称，格式与[查询角色](#get-v1airolesid)相同。

<a id="post-v1airolesidimportpreview"></a>

#### 预览现有角色草稿

**接口**：`POST /v1/ai/roles/:id/import/preview`

**调用方**：Web、小程序。

**鉴权**：用户 JWT。目标须是当前账号拥有且可编辑的角色。

| 路径参数 | 说明 |
|---|---|
| `id` | 当前账号拥有的角色 ID |

请求及返回与[预览新角色草稿](#post-v1airolesimportpreview)相同。服务端还核对目标角色及地域。预览期间，其他客户端继续读到已保存的配置。

<a id="put-v1airolesidimport"></a>

#### 保存现有角色的导入草稿

**接口**：`PUT /v1/ai/roles/:id/import`

**调用方**：Web、小程序。

**鉴权**：用户 JWT。目标须是当前账号拥有且可编辑的角色。

| 路径参数 | 说明 |
|---|---|
| `id` | 当前账号拥有的角色 ID |

请求体与[导入角色配置](#post-v1airolesimport)一致。以文件和 `edits` 的最终内容全量替换可迁移配置。角色 ID、地域、设备绑定、会话及已保存的长期记忆由原角色保留。文件地域须与目标角色相同，省略时沿用目标地域。

成功返回 HTTP 200。可读取的角色详情位于 `data`。写入已确认但详情暂不可读时，使用[查询角色](#get-v1airolesid)重试读取。文件、关联资源或地域错误返回 HTTP 400、`code=40000`。无权修改、角色不存在或删除中分别返回 HTTP 403、404、409。云端结果未确认时返回 HTTP 502、`code=50200`，可查询当前配置或重试同一保存请求。

<a id="get-v1airolesid"></a>

#### 查询角色

**接口**：`GET /v1/ai/roles/:id`

**调用方**：Web（含小程序内嵌页面）。

查看角色详情。

**鉴权**：`Authorization: Bearer <user_jwt>`（用户 JWT）

**路径参数**

| 参数 | 类型 | 必填 | 说明 |
|---|---|---|---|
| `id` | string | 是 | 路径参数，当前用户可访问的角色 ID |

**成功响应示例**（HTTP 200）

```jsonc
{
  "code": 200, // 业务码：本接口成功为 200
  "msg": "ok", // 结果说明，业务判断使用 code
  "data": { // 业务数据
    "id": "finxxxxxxxx", // 只读，角色 ID
    "name": "我的助手", // 名称
    "avatar": "https://cdn.example.com/assistant.png", // 可选，角色头像地址
    "app_id": "2818153", // 只读，云端应用 ID
    "user_id": "cloud_user_example", // 只读，云端用户 ID，与本站数字用户 ID 区分
    "parent_role_id": "fin_parent_example", // 可选，继承的父角色 ID
    "device_plugin_refs": [{ "id": "plg_001", "name": "设置音量" }], // 只读，已关联且已授权的插件名称
    "agent_config": { // 可选，角色行为配置
      "prompt": "你是一个智能助手，请用简体中文回答。", // 可选，角色提示词
      "welcome_text": "你好！有什么可以帮你？", // 可选，开场白
      "ali_rag": { // 知识库绑定；null 表示未绑定
        "index_id": "idx_001" // 知识库索引 ID
      },
      "ali_memory": { // 可选，记忆配置
        "enable": true // 记忆开关
      },
      "mcp_tools": ["app_tool_001"], // 可选，绑定的 MCP 工具 ID 列表
      "device_plugins": ["plg_001"] // 可选，绑定的设备插件 ID 列表
    },
    "service_config": { // 模型与语音服务配置；创建、更新请求中必填，不同 type 的 config 结构不同
      "name": "中文语音服务", // 服务配置名称，请求中必填
      "type": "custom-compose", // 服务类型：custom-compose、coze 或 qwen-agent
      "config": { // 所选服务类型的配置
        "llm": { "provider": "ali-llm", "provider_params": { "model": "qwen3.5-flash" } }, // 文字模型配置
        "tts": { // 可选，custom-compose 的语音合成组件
          "provider": "ali-tts", // 阿里 TTS 提供方标识
          "provider_params": { // TTS 参数，取值范围由提供方定义
            "model": "cosyvoice-v3-flash", // 必填，与所选音色匹配的 TTS 模型
            "voice": "<音色列表返回的ID>", // 音色列表返回的 ID
            "volume": 50, // 音量，范围由提供方定义
            "rate": 1.0, // 语速，范围由提供方定义
            "pitch": 1.0, // 音调，范围由提供方定义
            "language_hints": ["zh-CN"] // 语言提示列表
          }
        }
      }
    },
    "user_params": { // 可选，自定义参数对象，值可为任意 JSON 类型
      "locale": "zh-CN" // 自定义参数示例键，非固定协议字段
    },
    "created_at": "2026-09-01T10:00:00Z", // 只读，创建时间，保留云端返回格式
    "updated_at": "2026-09-01T10:00:00Z" // 只读，更新时间，保留云端返回格式
  }
}
```

**返回字段**：`data` 为角色返回对象，完整字段及嵌套配置见 [AI 资源字段](#ai-资源字段)。

`data.device_plugin_refs` 提供已关联且当前账号有权使用的设备插件显示名称，每项包含 `id` 和 `name`，按关联顺序去重。目录缺少对应记录或暂不可读时，已确认授权的插件名称为空字符串。权限未通过或无法确认的插件省略名称引用。客户端可用已授权目录按 ID 补名，仍缺名称时显示「插件名称暂不可用」。请始终以 `agent_config.device_plugins` 中的 ID 作为关联和保存依据，保留名称缺失的绑定。配置说明权限见[查询角色已关联的设备插件说明](#get-v1airolesidpluginsplugin_id)。

**空结果**：本地所有权校验通过后，若云端角色已不存在并返回空数据，本接口仍为 HTTP 200 + `code=200`，`data=null`。这与默认角色接口的 HTTP 404 不同。

<a id="get-v1airolesidpluginsplugin_id"></a>

#### 查询角色已关联的设备插件说明

**接口**：`GET /v1/ai/roles/:id/plugins/:plugin_id`

**调用方**：Web、小程序。

**鉴权**：`Authorization: Bearer <user_jwt>`（用户 JWT）。

| 路径参数 | 说明 |
|---|---|
| `id` | 当前账号拥有的角色或当前默认角色 ID |
| `plugin_id` | 该角色已保存的插件 ID |

插件须由当前账号拥有、获显式共享授权，或关联于当前默认角色且未由其他账号私有持有。成功时 `data` 包含插件名称、指令、说明及输入与返回参数定义，字段参见 [AI 资源字段](#ai-资源字段)。

无权访问角色或插件未关联时返回 HTTP 403、`code=40300`。角色不存在返回 HTTP 404、`code=40400`。插件不可访问或不可用返回 HTTP 400、`code=40000`。云服务故障返回 HTTP 502、`code=50200`。

<a id="put-v1airolesid"></a>

#### 更新角色

**接口**：`PUT /v1/ai/roles/:id`

**调用方**：Web（含小程序内嵌页面）。

更新当前账号拥有的自建角色。默认角色为只读，尝试更新时返回 HTTP 403、`code=40300`。

**鉴权**：`Authorization: Bearer <user_jwt>`（用户 JWT）

**请求体**：[AI 资源字段](#ai-资源字段)中的角色请求体。`name`、`service_config` 必填；服务配置中的 `name`、`type` 必填。更新为全量替换，应重新提交需要保留的父角色、行为配置、服务配置和自定义参数。

**路径参数**

| 参数 | 类型 | 必填 | 说明 |
|---|---|---|---|
| `id` | string | 是 | 路径参数，当前用户创建的角色 ID |

**请求示例**

```jsonc
{
  "name": "我的助手 v2", // 必填，角色名称，最多 64 个字符
  "avatar": "https://cdn.example.com/assistant.png", // 可选，角色头像地址
  "parent_role_id": "fin_parent_example", // 可选，继承的父角色 ID
  "agent_config": { // 可选，角色行为配置
    "prompt": "你是一个智能助手，请用简体中文回答。", // 可选，角色提示词
    "welcome_text": "你好！有什么可以帮你？", // 可选，开场白
    "ali_rag": { // 可选，知识库绑定；null 表示清除
      "index_id": "idx_001" // 知识库索引 ID
    },
    "ali_memory": { // 可选，记忆配置
      "enable": true // 记忆开关
    },
    "mcp_tools": ["app_tool_001"], // 可选，绑定的 MCP 工具 ID 列表
    "device_plugins": ["plg_001"] // 可选，绑定的设备插件 ID 列表
  },
  "service_config": { // 模型与语音服务配置；创建、更新请求中必填，不同 type 的 config 结构不同
    "name": "中文语音服务", // 服务配置名称，请求中必填
    "type": "custom-compose", // 服务类型：custom-compose、coze 或 qwen-agent
    "config": { // 所选服务类型的配置
      "llm": { "provider": "ali-llm", "provider_params": { "model": "qwen3.5-flash" } }, // 文字模型配置
      "tts": { // 可选，custom-compose 的语音合成组件
        "provider": "ali-tts", // 阿里 TTS 提供方标识
        "provider_params": { // TTS 参数，取值范围由提供方定义
          "model": "cosyvoice-v3-flash", // 必填，与所选音色匹配的 TTS 模型
          "voice": "<音色列表返回的ID>", // 音色列表返回的 ID
          "volume": 50, // 音量，范围由提供方定义
          "rate": 1.0, // 语速，范围由提供方定义
          "pitch": 1.0, // 音调，范围由提供方定义
          "language_hints": ["zh-CN"] // 语言提示列表
        }
      }
    }
  },
  "user_params": { // 可选，自定义参数对象，值可为任意 JSON 类型
    "locale": "zh-CN" // 自定义参数示例键，非固定协议字段
  }
}
```

成功返回角色 ID 和提交的配置；云端未返回时间等元数据时，这些字段省略。需要核对云端最终配置时，调用详情接口。

**成功响应示例**（HTTP 200）

```jsonc
{
  "code": 200, // 业务码：本接口成功为 200
  "msg": "ok", // 结果说明，业务判断使用 code
  "data": { // 业务数据
    "id": "finxxxxxxxx", // 只读，角色 ID
    "name": "我的助手 v2", // 名称
    "avatar": "https://cdn.example.com/assistant.png", // 可选，角色头像地址
    "app_id": "2818153", // 只读，云端应用 ID
    "user_id": "cloud_user_example", // 只读，云端用户 ID，与本站数字用户 ID 区分
    "parent_role_id": "fin_parent_example", // 可选，继承的父角色 ID
    "agent_config": { // 可选，角色行为配置
      "prompt": "你是一个智能助手，请用简体中文回答。", // 可选，角色提示词
      "welcome_text": "你好！有什么可以帮你？", // 可选，开场白
      "ali_rag": { // 知识库绑定；null 表示未绑定
        "index_id": "idx_001" // 知识库索引 ID
      },
      "ali_memory": { // 可选，记忆配置
        "enable": true // 记忆开关
      },
      "mcp_tools": ["app_tool_001"], // 可选，绑定的 MCP 工具 ID 列表
      "device_plugins": ["plg_001"] // 可选，绑定的设备插件 ID 列表
    },
    "service_config": { // 模型与语音服务配置；创建、更新请求中必填，不同 type 的 config 结构不同
      "name": "中文语音服务", // 服务配置名称，请求中必填
      "type": "custom-compose", // 服务类型：custom-compose、coze 或 qwen-agent
      "config": { // 所选服务类型的配置
        "llm": { "provider": "ali-llm", "provider_params": { "model": "qwen3.5-flash" } }, // 文字模型配置
        "tts": { // 可选，custom-compose 的语音合成组件
          "provider": "ali-tts", // 阿里 TTS 提供方标识
          "provider_params": { // TTS 参数，取值范围由提供方定义
            "model": "cosyvoice-v3-flash", // 必填，与所选音色匹配的 TTS 模型
            "voice": "<音色列表返回的ID>", // 音色列表返回的 ID
            "volume": 50, // 音量，范围由提供方定义
            "rate": 1.0, // 语速，范围由提供方定义
            "pitch": 1.0, // 音调，范围由提供方定义
            "language_hints": ["zh-CN"] // 语言提示列表
          }
        }
      }
    },
    "user_params": { // 可选，自定义参数对象，值可为任意 JSON 类型
      "locale": "zh-CN" // 自定义参数示例键，非固定协议字段
    },
    "created_at": "2026-09-01T10:00:00Z", // 只读，创建时间，保留云端返回格式
    "updated_at": "2026-09-01T10:00:00Z" // 只读，更新时间，保留云端返回格式
  }
}
```

**返回字段**：`data` 为角色返回对象，完整字段及嵌套配置见 [AI 资源字段](#ai-资源字段)。

**完整请求与返回字段**：见 [AI 资源字段](#ai-资源字段)中的角色请求体、嵌套配置与角色返回对象。

<a id="delete-v1airolesid"></a>

#### 删除角色

**接口**：`DELETE /v1/ai/roles/:id`

**调用方**：Web（含小程序内嵌页面）。

删除当前用户的非默认角色。任意设备仍关联此角色时禁止删除，离线设备也计入；本地角色选择、云端角色绑定和待确认的绑定操作都纳入检查。先切换角色或解除所有关联，再删除。

使用中返回 HTTP 409、`code=40900`，`data.devices` 包含受影响设备的 `device_id` 和 `device_name`（名称可能为空）。并发操作或未完成的删除也返回 `40900`。云端失败返回 `50200`，保留删除中标记并拒绝新绑定；可重试删除。删除成功后返回原成功结构。

**鉴权**：`Authorization: Bearer <user_jwt>`（用户 JWT）

**路径参数**

| 参数 | 类型 | 必填 | 说明 |
|---|---|---|---|
| `id` | string | 是 | 路径参数，当前用户创建的角色 ID |

**请求体**：无。

**成功响应**：HTTP 200，

```jsonc
{
  "code": 200, // 业务码：本接口成功为 200
  "msg": "ok" // 结果说明，业务判断使用 code
}
```

无 `data` 字段。

#### 角色 CRUD 通用错误码

| code | HTTP | 含义 |
|------|------|------|
| 40000 | 400 | 请求体解析失败或必填字段缺失 |
| 401 | 401 | 未登录或 token 无效 |
| 40300 | 403 | 角色不属于当前用户（无权操作） |
| 50200 | 502 | AI 服务暂不可用（探鸽云 API 调用失败） |
| 50000 | 500 | 服务器内部错误 |

---

<a id="get-v1aidevicedevice_idrole"></a>

#### 查询设备角色

**接口**：`GET /v1/ai/device/:device_id/role`

**调用方**：Web（含小程序内嵌页面）。

查询设备的角色绑定。

**鉴权**：`Authorization: Bearer <user_jwt>`（用户 JWT）

**成功响应**（HTTP 200）

```jsonc
{
  "code": 200, // 业务码：本接口成功为 200
  "msg": "ok", // 结果说明，业务判断使用 code
  "data": { // 业务数据
    "default_role_id": "fin63bby1og0", // 全局默认角色 ID
    "role_id": "finxxxxxxxx" // 设备显式绑定的角色 ID，未设置时为空并使用默认角色
  }
}
```

> 设备未绑定时 `role_id` 为空字符串。

**返回字段说明**

| 字段 | 类型 | 说明 |
|---|---|---|
| `data.default_role_id` | string | 全局默认角色 ID |
| `data.role_id` | string | 设备显式绑定的角色 ID，未设置时为空并使用默认角色 |

**路径参数**

| 参数 | 类型 | 必填 | 说明 |
|---|---|---|---|
| `device_id` | string | 是 | 当前用户绑定的设备 ID |

<a id="device-role-cards"></a>

##### 批量读取设备角色名 / Device role names

**接口**：`POST /v1/ai/device-roles/summaries`

**调用方**：Web、小程序。

与[批量读取识别开关](#recognition-cards)共用以下约定。使用 `Authorization: Bearer <user_jwt>` 和 JSON 请求体，最多 32 KiB。每批 1–50 台，`device_id` 为不重复的 1–64 字符设备 ID。自有设备省略 `share_id`，分享设备传分享列表中的当前正整数十进制字符串。

```json
{"devices":[{"device_id":"a"},{"device_id":"b","share_id":"12"}]}
```

两接口只读，HTTP 200、`code=200` 时 `data` 为按请求顺序返回的数组。无权、找不到设备、绑定或分享失效、单项无法确认时省略该项，不返回失败原因，客户端按设备 ID 合并并将缺项显示为未知。参数错误为 HTTP 400 / 40000，缺少或无效用户凭证为 HTTP 401 / 401，整批读取失败为 HTTP 500 / 50000。各域独立降级，基本列表仍可用。

角色名按当前绑定和运行时默认角色解析，同批相同角色只查询一次。云端返回后复核配置、绑定代次、分享编号及角色选择。只返回设备 ID 和当前角色名，无角色时名称为空字符串。云端失败或超时不等同于未设置。

```json
{"code":200,"msg":"ok","data":[{"device_id":"a","role_name":"助手"},{"device_id":"b","role_name":""}]}
```

Both read-only endpoints require a user bearer JWT. Send 1–50 distinct device IDs (1–64 characters) in a JSON body of at most 32 KiB. Omit `share_id` for owned devices and pass the current decimal grant ID as a string for shared devices. Successful responses (HTTP 200, code 200) preserve request order. Match by ID. Missing entries mean unknown, including denied access, changed grants, missing devices and failed lookups. Invalid input returns 400/40000, invalid credentials 401/401 and database errors 500/50000. Keep the list and other domain visible on failure.

The role endpoint returns only `device_id` and `role_name`. An empty name means no selected or default role. It resolves each distinct role once per batch and rechecks runtime configuration, binding generation, grant and selection after cloud reads. See [client compatibility and rollout](../thing-connect-client/README.md#device-cards).

<a id="get-device-role-summary"></a>

##### 读取设备当前角色名称

**接口**：`GET /v1/ai/device/:device_id/role/summary`

**调用方**：Web、小程序。

| 路径参数 | 类型 | 说明 |
|---|---|---|
| `device_id` | string | 当前用户绑定或获分享的设备 ID |

成功返回 HTTP 200、业务码 200、`data.role_name`（字符串）。无可用角色名称时返回空字符串。此接口仅用于显示设备当前角色名，访问角色配置及变更角色仍使用各自接口的权限。无设备访问权限返回 HTTP 403、业务码 40300；AI 服务暂不可用返回 HTTP 502、业务码 50200。

<a id="get-device-role-choices"></a>

#### 查询共享设备的当前角色（旧版）

**接口**：`GET /v1/ai/device/:device_id/role/choices`

**调用方**：Web、小程序。

**鉴权**：用户 JWT。

**路径参数**

| 参数 | 类型 | 必填 | 说明 |
|---|---|---|---|
| `device_id` | string | 是 | 当前账号获分享的设备 ID |

HTTP 200、业务码 200 时返回 `data.using_default`（布尔值）。当前使用主人配置的角色时，名称通过 `data.assigned_name` 返回。当前使用系统默认角色时，名称通过 `data.default_name` 返回。无可用名称时省略名称字段。访客仅可查看设备当前角色名称，客户端可使用[读取设备当前角色名称](#get-device-role-summary)接口。访问已失效时返回 HTTP 403、业务码 40300。

<a id="put-device-role-choices"></a>

#### 共享设备旧版角色切换入口

**接口**：`PUT /v1/ai/device/:device_id/role/choices`

**调用方**：Web、小程序。

**鉴权**：用户 JWT。

**路径参数**

| 参数 | 类型 | 必填 | 说明 |
|---|---|---|---|
| `device_id` | string | 是 | 当前账号获分享的设备 ID |

| 请求体字段 | 类型 | 必填 | 说明 |
|---|---|---|---|
| `mode` | string | 是 | `default` 使用系统默认角色，`assigned` 恢复设备已配置角色 |

格式正确的请求返回 HTTP 403、业务码 40300。格式错误的请求返回 HTTP 400、业务码 40000。设备所有者通过[设置设备角色](#put-v1aidevicedevice_idrole)接口切换角色。

<a id="put-v1aidevicedevice_idrole"></a>

#### 设置设备角色

**接口**：`PUT /v1/ai/device/:device_id/role`

**调用方**：Web（含小程序内嵌页面）。

绑定设备到角色。

**鉴权**：`Authorization: Bearer <user_jwt>`（用户 JWT）

**请求头**

| 字段 | 必填 | 说明 |
|------|:--:|------|
| Authorization | ✅ | `Bearer <user_jwt>` |
| Content-Type | ✅ | `application/json` |

**请求体**

| 字段 | 类型 | 必填 | 说明 |
|------|------|:--:|------|
| role_id | string | ✅ | 当前用户创建的角色 ID |

**请求示例**

```jsonc
{
  "role_id": "<本账号创建的角色ID>" // 必填，当前用户创建的角色 ID
}
```

**成功响应**（HTTP 200）

```jsonc
{
  "code": 200, // 业务码：本接口成功为 200
  "msg": "ok" // 结果说明，业务判断使用 code
}
```

**路径参数**

| 参数 | 类型 | 必填 | 说明 |
|---|---|---|---|
| `device_id` | string | 是 | 当前用户绑定的设备 ID |

<a id="delete-v1aidevicedevice_idrole"></a>

#### 清除设备角色

**接口**：`DELETE /v1/ai/device/:device_id/role`

**调用方**：Web（含小程序内嵌页面）。

解除设备角色绑定。

**鉴权**：`Authorization: Bearer <user_jwt>`（用户 JWT）

**成功响应**（HTTP 200）

```jsonc
{
  "code": 200, // 业务码：本接口成功为 200
  "msg": "ok" // 结果说明，业务判断使用 code
}
```

**路径参数**

| 参数 | 类型 | 必填 | 说明 |
|---|---|---|---|
| `device_id` | string | 是 | 当前用户绑定的设备 ID |

**请求体**：无。

#### 设备角色绑定通用错误码

| code | HTTP | 含义 |
|------|------|------|
| 40000 | 400 | 请求体解析失败或缺少 role_id |
| 401 | 401 | 未登录或 token 无效 |
| 40300 | 403 | 设备或角色不属于当前用户 |
| 50000 | 500 | 服务器内部错误 |

---

#### 设备角色批量操作（V2 代理）

这些接口通过探鸽云 `/v2/ai/device-roles` 管理云端绑定，需要用户 JWT。批量操作与单设备角色接口管理的绑定独立，不会同步修改 `/v1/ai/token` 使用的设备角色。要切换设备获取 AI 凭证时使用的角色，请调用[设置设备角色](#put-v1aidevicedevice_idrole)。

<a id="post-v1aidevice-roles"></a>

##### 批量绑定角色

**接口**：`POST /v1/ai/device-roles`

**调用方**：Web（含小程序内嵌页面）。

批量创建设备-角色绑定。

**鉴权**：`Authorization: Bearer <user_jwt>`（用户 JWT）

**请求体**

| 字段 | 类型 | 必填 | 说明 |
|------|------|:--:|------|
| device_ids | string[] | ✅ | 设备 ID 列表 |
| role_id | string | ✅ | 角色 ID |

**请求示例**

```jsonc
{
  "device_ids": ["TIRZ00000001", "TIRZ00000002"], // 必填，设备 ID 列表
  "role_id": "<本账号创建的角色ID>" // 必填，角色 ID
}
```

**成功响应**（HTTP 200）

```jsonc
{
  "code": 200, // 业务码：本接口成功为 200
  "msg": "ok" // 结果说明，业务判断使用 code
}
```

<a id="post-v1aidevice-rolesquery"></a>

##### 批量查询角色绑定

**接口**：`POST /v1/ai/device-roles/query`

**调用方**：Web（含小程序内嵌页面）。

批量查询设备-角色绑定。

**鉴权**：`Authorization: Bearer <user_jwt>`（用户 JWT）

**请求体**

| 字段 | 类型 | 必填 | 说明 |
|------|------|:--:|------|
| device_ids | string[] | ✅ | 设备 ID 列表 |

**请求示例**

```jsonc
{
  "device_ids": ["TIRZ00000001", "TIRZ00000002"] // 必填，设备 ID 列表
}
```

**成功响应**（HTTP 200）

```jsonc
{
  "code": 200, // 业务码：本接口成功为 200
  "msg": "ok", // 结果说明，业务判断使用 code
  "data": { // 业务数据
    "items": [ // 设备与角色绑定记录
      {
        "device_id": "TIRZ00000001", // 设备 ID
        "role_id": "finxxxxxxxx", // 绑定的角色 ID
        "created_at": 1720000000, // 云端返回的创建时间戳
        "updated_at": 1720000000 // 云端返回的更新时间戳
      }
    ]
  }
}
```

**返回字段说明**

| 字段 | 类型 | 说明 |
|---|---|---|
| `data.items` | object[] | 设备与角色绑定记录 |
| `data.items[].device_id` | string | 设备 ID |
| `data.items[].role_id` | string | 绑定的角色 ID |
| `data.items[].created_at` | integer | 云端返回的创建时间戳 |
| `data.items[].updated_at` | integer | 云端返回的更新时间戳 |

### 会话记录

从设备卡片的“更多 → AI 对话记录”进入列表，选择会话查看详情。记录按设备查询，包含该设备使用不同角色时的会话。打开页面、翻页和点击“刷新列表”时请求数据，不定时轮询。

设备主人和有效分享访客均可查看列表和详情。仅设备主人可删除会话，H5 和微信小程序对访客隐藏“删除会话”。分享撤销后该访客失去访问权限，设备解绑后原主人和访客均失去访问权限。

<a id="get-v1aidevicedevice_idconversations"></a>

#### 查询会话记录

**接口**：`GET /v1/ai/device/:device_id/conversations`

**调用方**：Web（含小程序内嵌页面）。鉴权：用户 JWT；设备须由当前用户绑定或分享给当前用户。响应包含 `Cache-Control: no-store`。

| 参数 | 位置 | 类型 | 说明 |
|---|---|---|---|
| device_id | 路径 | string | 本人绑定或已获共享访问的设备 ID |
| page | 查询 | integer | 默认 1，范围 1–100000 |
| page_size | 查询 | integer | 默认 10，范围 1–50 |

成功响应（HTTP 200）：

```json
{
  "code": 200,
  "msg": "ok",
  "data": {
    "items": [{
      "id": "conversation-001",
      "device_id": "DEVICE001",
      "assistant_id": "role-001",
      "started_at": "2026-11-07T01:00:00Z",
      "reference": "<服务端返回的会话记录凭证>"
    }],
    "page": 1,
    "page_size": 10,
    "has_more": false
  }
}
```

`started_at` 可能为 null。`has_more` 表示上游返回满页，继续查询可能为空；上游不提供总条数。`reference` 是一小时内有效的会话归属凭证，与用户、设备、会话和上游应用关联。客户端原样保存于当前窗口内存，详情和删除请求通过 `X-Conversation-Reference` 请求头携带；凭证不能替代用户 JWT，不能跨设备、跨用户使用。过期或上游应用配置变化后重新查询列表。

<a id="get-v1aidevicedevice_idconversationsid"></a>

#### 查看会话详情

**接口**：`GET /v1/ai/device/:device_id/conversations/:id`

**调用方**：Web（含小程序内嵌页面）。携带用户 JWT 和列表中该会话的 `X-Conversation-Reference`，服务端重新校验当前的设备访问权限。路径 `id` 为会话 ID。

| 路径参数 | 类型 | 说明 |
|---|---|---|
| device_id | string | 本人绑定或已获共享访问的设备 ID |
| id | string | 列表返回的会话 ID |

成功响应（HTTP 200）：

```json
{
  "code": 200,
  "msg": "ok",
  "data": {
    "items": [
      {"role": "user", "content": "你好", "time": "2026-11-07T01:00:00Z"},
      {"role": "assistant", "content": "你好，有什么可以帮你？", "time": "2026-11-07T01:00:01Z"}
    ]
  }
}
```

`items` 保留上游消息顺序，可能为空。`role` 为说话角色，`content` 为纯文本，`time` 为时间字符串。接口只返回文字记录，不提供语音下载或播放地址。

<a id="delete-v1aidevicedevice_idconversationsid"></a>

#### 删除会话记录

**接口**：`DELETE /v1/ai/device/:device_id/conversations/:id`

**调用方**：Web（含小程序内嵌页面）。仅限当前设备主人。携带用户 JWT，并在 `X-Conversation-Reference` 请求头中传入列表返回的 `reference`，无请求体。用户确认后删除，成功为 HTTP 200、`{"code":200,"msg":"ok"}`。上游已不存在的记录视为删除成功；网络失败时保留当前记录，允许重试。删除成功后刷新当前页，当前页只剩该条且不是第一页时返回上一页。

| 路径参数 | 类型 | 说明 |
|---|---|---|
| device_id | string | 本人绑定的设备 ID |
| id | string | 列表返回的会话 ID |

三个接口的错误处理：

| HTTP / code | 含义与处理 |
|---|---|
| 400 / 40000 | 参数不正确，检查设备、分页参数 |
| 401 / 401 | 用户 JWT 无效，重新登录 |
| 403 / 40300 | 当前账号无权访问设备、访客尝试删除会话，或会话凭证无效、过期。访客应停止删除，其他情况刷新列表后仍失败时停止访问 |
| 404 / 40400 | 会话不存在，刷新列表 |
| 502 / 50200 | 上游服务失败或超时，稍后手动重试 |
| 500 / 50000 | 内部错误，稍后重试 |

<a id="delete-v1aidevice-roles"></a>

##### 批量删除角色绑定

**接口**：`DELETE /v1/ai/device-roles`

**调用方**：Web（含小程序内嵌页面）。

批量删除设备-角色绑定。

**鉴权**：`Authorization: Bearer <user_jwt>`（用户 JWT）

**请求体**

| 字段 | 类型 | 必填 | 说明 |
|---|---|---|---|
| `device_ids` | string[] | 是 | 设备 ID 列表，设备须属于当前用户 |
| `role_id` | string | 否 | 角色 ID；省略时按设备删除绑定 |


**请求示例**

```jsonc
{
  "device_ids": ["TIRZ00000001", "TIRZ00000002"], // 必填，设备 ID 列表，设备须属于当前用户
  "role_id": "finxxxxxxxx" // 可选，角色 ID；省略时按设备删除绑定
}
```

**成功响应**（HTTP 200）

```jsonc
{
  "code": 200, // 业务码：本接口成功为 200
  "msg": "ok" // 结果说明，业务判断使用 code
}
```

**批量操作通用错误码**

| code | HTTP | 含义 |
|------|------|------|
| 40000 | 400 | 请求体解析失败或必填字段缺失 |
| 401 | 401 | 未登录或 token 无效 |
| 40300 | 403 | 设备或角色不属于当前用户 |
| 50200 | 502 | AI 服务暂不可用（探鸽云 API 调用失败） |
| 50000 | 500 | 服务器内部错误 |

---

#### TTS 音色

<a id="get-v1aivoiceslanguagezh-cn"></a>

##### 查询 TTS 音色

**接口**：`GET /v1/ai/voices?language=zh-CN`

**调用方**：Web（含小程序内嵌页面）。

获取可用 TTS 音色列表。音色须与 `service_config.config.tts.provider` 对应的引擎匹配；不同引擎的音色 ID 不能混用。Web 角色编辑页支持 `ali-tts/cosyvoice-v3-flash` 和 `ve-seed-tts-2/seed-tts-2.0`。音色目录可以返回其他模型，但未适配的模型不进入可选类型。已有其他服务商的配置在页面中保持只读并原样保存；仅修改角色名称时保留原有服务配置。没有 `sample_url` 的音色显示暂无试听音频。

**鉴权**：`Authorization: Bearer <user_jwt>`（用户 JWT）

**查询参数**

| 参数 | 必填 | 说明 |
|------|:--:|------|
| language | | 语言过滤（如 `zh-CN`），空则不限制语言 |
| model | | TTS 模型过滤，空则不限制模型 |

**成功响应**（HTTP 200）

```jsonc
{
  "code": 200, // 业务码：本接口成功为 200
  "msg": "ok", // 结果说明，业务判断使用 code
  "data": { // 业务数据
    "items": [ // 音色列表
      {
        "id": "voice_001", // 音色 ID
        "name": "小云", // 音色名称
        "languages": ["zh-CN"], // 可选，支持的语言
        "model": "cosyvoice-v3-flash", // 可选，语音模型
        "scene": "default", // 可选，适用场景
        "sample_url": "<实际返回的 sample_url>" // 可选，试听音频地址
      }
    ]
  }
}
```

**返回字段说明**

| 字段 | 类型 | 说明 |
|---|---|---|
| `data.items` | object[] | 音色列表 |
| `data.items[].id` | string | 音色 ID |
| `data.items[].name` | string | 音色名称 |
| `data.items[].languages` | string[] | 可选，支持的语言 |
| `data.items[].model` | string | 可选，语音模型 |
| `data.items[].scene` | string | 可选，适用场景 |
| `data.items[].sample_url` | string | 可选，试听音频地址 |

---

#### MCP 工具（全局）

**空列表**：上游返回空数组时 `data.items` 为 `[]`；上游省略列表或返回 `null` 时，本接口的 `data.items` 也为 `null`。客户端需兼容这两种无结果形式。

<a id="get-v1aimcptools"></a>

##### 列出全局 MCP 工具

**接口**：`GET /v1/ai/mcp/tools`

**调用方**：Web（含小程序内嵌页面）。

列出内置全局 MCP 工具。

**鉴权**：`Authorization: Bearer <user_jwt>`（用户 JWT）

**成功响应**（HTTP 200）

```jsonc
{
  "code": 200, // 业务码：本接口成功为 200
  "msg": "ok", // 结果说明，业务判断使用 code
  "data": { // 业务数据
    "items": [ // 全局 MCP 工具列表
      {
        "id": "tool_001", // 只读，MCP 工具 ID
        "name": "web_search", // 工具名称
        "description": "搜索互联网" // 可选，工具描述
      }
    ]
  }
}
```

**返回字段说明**

| 字段 | 类型 | 说明 |
|---|---|---|
| `data.items` | object[] | 全局 MCP 工具列表 |
| `data.items[].id` | string | 工具 ID |
| `data.items[].name` | string | 工具名称 |
| `data.items[].description` | string | 可选，工具描述 |

**请求参数**：无。

**空列表**：上游返回空数组时 `data.items` 为 `[]`；上游省略列表或返回 `null` 时，本接口的 `data.items` 也为 `null`。客户端需兼容这两种无结果形式。

<a id="get-v1aimcptoolsid"></a>

##### 查询全局 MCP 工具

**接口**：`GET /v1/ai/mcp/tools/:id`

**调用方**：Web（含小程序内嵌页面）。

查看单个全局 MCP 工具详情。

**鉴权**：`Authorization: Bearer <user_jwt>`（用户 JWT）

**成功响应**（HTTP 200）

```jsonc
{
  "code": 200, // 业务码：本接口成功为 200
  "msg": "ok", // 结果说明，业务判断使用 code
  "data": { // 业务数据
    "id": "tool_001", // 只读，MCP 工具 ID
    "name": "web_search", // 工具名称
    "description": "搜索互联网" // 可选，工具描述
  }
}
```

**返回字段说明**

| 字段 | 类型 | 说明 |
|---|---|---|
| `data.id` | string | 工具 ID |
| `data.name` | string | 工具名称 |
| `data.description` | string | 可选，工具描述 |

**路径参数**

| 参数 | 类型 | 必填 | 说明 |
|---|---|---|---|
| `id` | string | 是 | 全局 MCP 工具 ID |

---

#### MCP 工具（应用级）

> 应用级 MCP 工具在全局工具基础上添加自定义配置（URL、认证等）。所有接口需鉴权。

<a id="get-v1aimcpapp-tools"></a>

##### 列出应用 MCP 工具

**接口**：`GET /v1/ai/mcp/app-tools`

**调用方**：Web（含小程序内嵌页面）。

列出当前用户创建的应用级 MCP 工具，以及配置为全局默认的 MCP 工具。列表从本地索引
读取，只返回轻量引用；完整配置需调用单项详情接口。

**鉴权**：`Authorization: Bearer <user_jwt>`（用户 JWT）

**成功响应**（HTTP 200）

```jsonc
{
  "code": 200, // 业务码：本接口成功为 200
  "msg": "ok", // 结果说明，业务判断使用 code
  "data": { // 业务数据
    "items": [ // 当前用户资源与配置的默认资源引用
      {
        "id": "app_tool_001", // 只读，MCP 工具 ID
        "name": "my_tool" // 资源名称
      }
    ]
  }
}
```

**返回字段说明**

| 字段 | 类型 | 说明 |
|---|---|---|
| `data.items` | object[] | 当前用户资源与配置的默认资源引用 |
| `data.items[].id` | string | 资源 ID，用于查询详情 |
| `data.items[].name` | string | 资源名称 |

**请求参数**：无。

<a id="post-v1aimcpapp-tools"></a>

##### 创建应用 MCP 工具

**接口**：`POST /v1/ai/mcp/app-tools`

**调用方**：Web（含小程序内嵌页面）。

创建应用级 MCP 工具。

**鉴权**：`Authorization: Bearer <user_jwt>`（用户 JWT）

**请求体**

| 字段 | 类型 | 必填 | 说明 |
|------|------|:--:|------|
| config | object | ✅ | 工具配置 |
| config.name | string | ✅ | 工具名称 |
| config.url | string | ✅ | MCP 服务 URL |
| config.description | string | | 工具描述 |
| config.type | string | | 传输协议：`sse` 或 `streamableHttp`；省略时由上游决定 |
| config.authentication | object | | 认证配置，`type` 仅支持 `BearerToken` |
| enabled | bool | | 是否启用；省略时由上游决定 |

**请求示例**

```jsonc
{
  "config": { // 必填，工具配置
    "enable": true, // 可选，工具运行时开关，与外层 enabled 区分
    "name": "my_tool", // 工具名称
    "url": "https://mcp.example.com/sse", // MCP 服务地址
    "description": "自定义工具", // 可选，工具说明
    "type": "sse", // 可选，传输协议：sse 或 streamableHttp
    "authentication": { // 可选，MCP 服务认证配置
      "type": "BearerToken", // 认证类型，目前为 BearerToken
      "bearer_token": "<MCP服务认证凭证>" // MCP 认证凭证，敏感字段；示例仅为占位值
    }
  },
  "enabled": true // 可选，是否启用；省略时由上游决定
}
```

**成功响应**（HTTP 200）

```jsonc
{
  "code": 200, // 业务码：本接口成功为 200
  "msg": "ok", // 结果说明，业务判断使用 code
  "data": { // 业务数据
    "id": "app_tool_001", // 只读，MCP 工具 ID
    "app_id": "2818153", // 只读，云端应用 ID
    "config": { // 工具配置
      "enable": true, // 可选，工具运行时开关，与外层 enabled 区分
      "name": "my_tool", // 工具名称
      "url": "https://mcp.example.com/sse", // MCP 服务地址
      "description": "自定义工具", // 可选，工具说明
      "type": "sse", // 可选，传输协议：sse 或 streamableHttp
      "authentication": { // 可选，MCP 服务认证配置
        "type": "BearerToken", // 认证类型，目前为 BearerToken
        "bearer_token": "<MCP服务认证凭证>" // MCP 认证凭证，敏感字段；示例仅为占位值
      }
    },
    "enabled": true // 是否启用；省略时由上游决定
  }
}
```

**完整字段**：请求和返回的所有子字段见 [AI 资源字段](#ai-资源字段)中的应用级 MCP 工具对象。

<a id="get-v1aimcpapp-toolsid"></a>

##### 查询应用 MCP 工具

**接口**：`GET /v1/ai/mcp/app-tools/:id`

**调用方**：Web（含小程序内嵌页面）。

查看单个应用级 MCP 工具。通过默认资源授权查询且调用者未拥有该工具时，`config.url` 为空，认证凭据省略。

**鉴权**：`Authorization: Bearer <user_jwt>`（用户 JWT）

**路径参数**

| 参数 | 类型 | 必填 | 说明 |
|---|---|---|---|
| `id` | string | 是 | 路径参数，当前用户可访问的工具 ID |

**成功响应示例**（HTTP 200）

```jsonc
{
  "code": 200, // 业务码：本接口成功为 200
  "msg": "ok", // 结果说明，业务判断使用 code
  "data": { // 业务数据
    "id": "app_tool_001", // 只读，MCP 工具 ID
    "app_id": "2818153", // 只读，云端应用 ID
    "config": { // 工具配置对象
      "enable": true, // 可选，工具运行时开关，与外层 enabled 区分
      "name": "my_tool", // 工具名称
      "url": "https://mcp.example.com/sse", // MCP 服务地址
      "description": "自定义工具", // 可选，工具说明
      "type": "sse", // 可选，传输协议：sse 或 streamableHttp
      "authentication": { // 可选，MCP 服务认证配置
        "type": "BearerToken", // 认证类型，目前为 BearerToken
        "bearer_token": "<MCP服务认证凭证>" // MCP 认证凭证，敏感字段；示例仅为占位值
      }
    },
    "enabled": true // 是否启用
  }
}
```

**返回字段**：`data` 为应用级 MCP 工具对象，完整字段及嵌套配置见 [AI 资源字段](#ai-资源字段)。

<a id="put-v1aimcpapp-toolsid"></a>

##### 更新应用 MCP 工具

**接口**：`PUT /v1/ai/mcp/app-tools/:id`

**调用方**：Web（含小程序内嵌页面）。

更新应用级 MCP 工具。

**鉴权**：`Authorization: Bearer <user_jwt>`（用户 JWT）

**请求体**：`config` 和 `enabled` 均可选。只切换启用状态时传 `enabled`，支持显式传 `false`。修改 `config` 时应提供要保留的完整配置，不要假定云端会保留省略的嵌套字段。

**请求示例**

```jsonc
{
  "config": { // 工具配置对象
    "enable": true, // 可选，工具运行时开关，与外层 enabled 区分
    "name": "my_tool", // 工具名称
    "url": "https://mcp.example.com/sse", // MCP 服务地址
    "description": "自定义工具", // 可选，工具说明
    "type": "sse", // 可选，传输协议：sse 或 streamableHttp
    "authentication": { // 可选，MCP 服务认证配置
      "type": "BearerToken", // 认证类型，目前为 BearerToken
      "bearer_token": "<MCP服务认证凭证>" // MCP 认证凭证，敏感字段；示例仅为占位值
    }
  },
  "enabled": false // 是否启用
}
```

成功返回当前提交的工具配置；只修改启用状态时，其余配置沿用更新前读取的值。需要核对云端最终配置时，调用详情接口。

**成功响应**（HTTP 200）

```jsonc
{
  "code": 200, // 业务码：本接口成功为 200
  "msg": "ok", // 结果说明，业务判断使用 code
  "data": { // 业务数据
    "id": "app_tool_001", // 只读，MCP 工具 ID
    "app_id": "2818153", // 只读，云端应用 ID
    "config": { // 工具配置对象
      "enable": true, // 可选，工具运行时开关，与外层 enabled 区分
      "name": "my_tool", // 工具名称
      "url": "https://mcp.example.com/sse", // MCP 服务地址
      "description": "自定义工具", // 可选，工具说明
      "type": "sse", // 可选，传输协议：sse 或 streamableHttp
      "authentication": { // 可选，MCP 服务认证配置
        "type": "BearerToken", // 认证类型，目前为 BearerToken
        "bearer_token": "<MCP服务认证凭证>" // MCP 认证凭证，敏感字段；示例仅为占位值
      }
    },
    "enabled": false // 是否启用
  }
}
```

**路径参数**

| 参数 | 类型 | 必填 | 说明 |
|---|---|---|---|
| `id` | string | 是 | 路径参数，当前用户创建的工具 ID |

**返回字段**：`data` 为应用级 MCP 工具对象，完整字段及嵌套配置见 [AI 资源字段](#ai-资源字段)。

<a id="delete-v1aimcpapp-toolsid"></a>

##### 删除应用 MCP 工具

**接口**：`DELETE /v1/ai/mcp/app-tools/:id`

**调用方**：Web（含小程序内嵌页面）。

删除应用级 MCP 工具。若角色仍引用该工具，应先更新相关角色解除引用，再删除。

**鉴权**：`Authorization: Bearer <user_jwt>`（用户 JWT）

**MCP 工具通用错误码**

| code | HTTP | 含义 |
|------|------|------|
| 40000 | 400 | 请求体解析失败或必填字段缺失 |
| 401 | 401 | 未登录或 token 无效 |
| 40300 | 403 | 工具不属于当前用户（无权操作） |
| 40400 | 404 | 工具不存在 |
| 42900 | 429 | 工具创建额度已用尽（受 `tirtc_aichat.resource_quota.mcp` 限制） |
| 50200 | 502 | AI 服务暂不可用 |
| 50000 | 500 | 服务器内部错误 |

**路径参数**

| 参数 | 类型 | 必填 | 说明 |
|---|---|---|---|
| `id` | string | 是 | 路径参数，当前用户创建的工具 ID |

**请求体**：无。

**成功响应**：HTTP 200，

```jsonc
{
  "code": 200, // 业务码：本接口成功为 200
  "msg": "ok" // 结果说明，业务判断使用 code
}
```

无 `data` 字段。

---

#### 设备插件

> 探鸽云设备插件 CRUD 代理。所有接口需鉴权。

<a id="get-v1aiplugins"></a>

##### 列出设备插件

**接口**：`GET /v1/ai/plugins`

**调用方**：Web（含小程序内嵌页面）。

列出当前用户创建的设备插件，以及配置为全局默认的设备插件。列表从本地索引读取，
只返回轻量引用；完整配置需调用单项详情接口。

**鉴权**：`Authorization: Bearer <user_jwt>`（用户 JWT）

**成功响应**（HTTP 200）

```jsonc
{
  "code": 200, // 业务码：本接口成功为 200
  "msg": "ok", // 结果说明，业务判断使用 code
  "data": { // 业务数据
    "items": [ // 当前用户资源与配置的默认资源引用
      {
        "id": "plg_001", // 只读，设备插件 ID
        "name": "开灯" // 资源名称
      }
    ]
  }
}
```

**返回字段说明**

| 字段 | 类型 | 说明 |
|---|---|---|
| `data.items` | object[] | 当前用户资源与配置的默认资源引用 |
| `data.items[].id` | string | 资源 ID，用于查询详情 |
| `data.items[].name` | string | 资源名称 |

**请求参数**：无。

<a id="post-v1aiplugins"></a>

##### 创建设备插件

**接口**：`POST /v1/ai/plugins`

**调用方**：Web（含小程序内嵌页面）。

创建设备插件。

**鉴权**：`Authorization: Bearer <user_jwt>`（用户 JWT）

**请求体**

| 字段 | 类型 | 必填 | 说明 |
|------|------|:--:|------|
| name | string | ✅ | 插件名称 |
| action | string | ✅ | 设备端指令标识，仅允许 `[a-zA-Z0-9_]`，长度 1-64 |
| description | string | | 描述 |
| input_params | object[] | | 输入参数定义。子字段：`name`(string), `type`(string: `string`/`integer`/`boolean`/`array`/`object`), `description`(string), `required`(bool), `enum`(string[]), `default_value`(string) |
| return_params | object[] | | 返回值定义，格式同 `input_params` |

**请求示例**

```jsonc
{
  "name": "开灯", // 必填，插件名称
  "action": "turn_on", // 必填，设备端指令标识，仅允许 [a-zA-Z0-9_]，长度 1-64
  "description": "打开设备灯", // 可选，描述
  "input_params": [ // 可选，输入参数定义，各子字段见下方注释
    {
      "name": "mode", // 可选，输入参数名称
      "type": "string", // 参数类型：string/integer/boolean/array/object
      "description": "开灯模式", // 可选，输入参数含义
      "required": false, // 是否必填，未传时为 false
      "enum": ["normal", "night"], // 可选，允许值列表
      "default_value": "normal" // 可选，默认值的字符串表示
    }
  ],
  "return_params": [ // 可选，返回值定义，格式同 input_params
    {
      "name": "result", // 可选，返回参数名称
      "type": "string", // 参数类型：string/integer/boolean/array/object
      "description": "执行结果", // 可选，返回参数含义
      "required": true, // 是否必填，未传时为 false
      "enum": ["ok", "failed"], // 可选，允许值列表
      "default_value": "ok" // 可选，默认值的字符串表示
    }
  ]
}
```

**成功响应**（HTTP 200）

```jsonc
{
  "code": 200, // 业务码：本接口成功为 200
  "msg": "ok", // 结果说明，业务判断使用 code
  "data": { // 业务数据
    "id": "plg_001", // 只读，设备插件 ID
    "app_id": "2818153", // 只读，云端应用 ID
    "name": "开灯", // 插件名称
    "action": "turn_on", // 设备端指令标识，仅允许 [a-zA-Z0-9_]，长度 1-64
    "description": "打开设备灯", // 描述
    "input_params": [ // 输入参数定义，各子字段见下方注释
      {
        "name": "mode", // 可选，输入参数名称
        "type": "string", // 参数类型：string/integer/boolean/array/object
        "description": "开灯模式", // 可选，输入参数含义
        "required": false, // 是否必填，未传时为 false
        "enum": ["normal", "night"], // 可选，允许值列表
        "default_value": "normal" // 可选，默认值的字符串表示
      }
    ],
    "return_params": [ // 返回值定义，格式同 input_params
      {
        "name": "result", // 可选，返回参数名称
        "type": "string", // 参数类型：string/integer/boolean/array/object
        "description": "执行结果", // 可选，返回参数含义
        "required": true, // 是否必填，未传时为 false
        "enum": ["ok", "failed"], // 可选，允许值列表
        "default_value": "ok" // 可选，默认值的字符串表示
      }
    ],
    "created_at": "2026-09-01T10:00:00Z", // 只读，创建时间，保留云端返回格式
    "updated_at": "2026-09-01T10:00:00Z" // 只读，更新时间，保留云端返回格式
  }
}
```

**完整字段**：请求和返回的所有子字段见 [AI 资源字段](#ai-资源字段)中的设备插件对象。

<a id="get-v1aipluginsid"></a>

##### 查询设备插件

**接口**：`GET /v1/ai/plugins/:id`

**调用方**：Web（含小程序内嵌页面）。

查看单个设备插件。

**鉴权**：`Authorization: Bearer <user_jwt>`（用户 JWT）

**路径参数**

| 参数 | 类型 | 必填 | 说明 |
|---|---|---|---|
| `id` | string | 是 | 路径参数，当前用户可访问的插件 ID |

**成功响应示例**（HTTP 200）

```jsonc
{
  "code": 200, // 业务码：本接口成功为 200
  "msg": "ok", // 结果说明，业务判断使用 code
  "data": { // 业务数据
    "id": "plg_001", // 只读，设备插件 ID
    "app_id": "2818153", // 只读，云端应用 ID
    "name": "开灯", // 名称
    "action": "turn_on", // 设备指令标识，须与设备实现一致
    "description": "打开设备灯", // 说明文本
    "input_params": [ // 可选，设备指令的输入参数定义
      {
        "name": "mode", // 可选，输入参数名称
        "type": "string", // 参数类型：string/integer/boolean/array/object
        "description": "开灯模式", // 可选，输入参数含义
        "required": false, // 是否必填，未传时为 false
        "enum": ["normal", "night"], // 可选，允许值列表
        "default_value": "normal" // 可选，默认值的字符串表示
      }
    ],
    "return_params": [ // 可选，设备指令的返回参数定义
      {
        "name": "result", // 可选，返回参数名称
        "type": "string", // 参数类型：string/integer/boolean/array/object
        "description": "执行结果", // 可选，返回参数含义
        "required": true, // 是否必填，未传时为 false
        "enum": ["ok", "failed"], // 可选，允许值列表
        "default_value": "ok" // 可选，默认值的字符串表示
      }
    ],
    "created_at": "2026-09-01T10:00:00Z", // 只读，创建时间，保留云端返回格式
    "updated_at": "2026-09-01T10:00:00Z" // 只读，更新时间，保留云端返回格式
  }
}
```

**返回字段**：`data` 为设备插件对象，完整字段及嵌套配置见 [AI 资源字段](#ai-资源字段)。

<a id="put-v1aipluginsid"></a>

##### 更新设备插件

**接口**：`PUT /v1/ai/plugins/:id`

**调用方**：Web（含小程序内嵌页面）。

更新设备插件。

**鉴权**：`Authorization: Bearer <user_jwt>`（用户 JWT）

**请求体**：[AI 资源字段](#ai-资源字段)中的设备插件对象。`name`、`action` 必填；`description`、`input_params`、`return_params` 可选；`id`、`app_id` 和时间字段只用于返回。

**路径参数**

| 参数 | 类型 | 必填 | 说明 |
|---|---|---|---|
| `id` | string | 是 | 路径参数，当前用户创建的插件 ID |

**请求示例**

```jsonc
{
  "name": "开灯", // 名称
  "action": "turn_on", // 设备指令标识，须与设备实现一致
  "description": "打开设备灯", // 说明文本
  "input_params": [ // 可选，设备指令的输入参数定义
    {
      "name": "mode", // 可选，输入参数名称
      "type": "string", // 参数类型：string/integer/boolean/array/object
      "description": "开灯模式", // 可选，输入参数含义
      "required": false, // 是否必填，未传时为 false
      "enum": ["normal", "night"], // 可选，允许值列表
      "default_value": "normal" // 可选，默认值的字符串表示
    }
  ],
  "return_params": [ // 可选，设备指令的返回参数定义
    {
      "name": "result", // 可选，返回参数名称
      "type": "string", // 参数类型：string/integer/boolean/array/object
      "description": "执行结果", // 可选，返回参数含义
      "required": true, // 是否必填，未传时为 false
      "enum": ["ok", "failed"], // 可选，允许值列表
      "default_value": "ok" // 可选，默认值的字符串表示
    }
  ]
}
```

成功返回插件 ID 和本次提交的配置；云端未返回时间等元数据时，这些字段省略。需要完整详情时，调用详情接口。

**成功响应示例**（HTTP 200）

```jsonc
{
  "code": 200, // 业务码：本接口成功为 200
  "msg": "ok", // 结果说明，业务判断使用 code
  "data": { // 业务数据
    "id": "plg_001", // 只读，设备插件 ID
    "app_id": "2818153", // 只读，云端应用 ID
    "name": "开灯", // 名称
    "action": "turn_on", // 设备指令标识，须与设备实现一致
    "description": "打开设备灯", // 说明文本
    "input_params": [ // 可选，设备指令的输入参数定义
      {
        "name": "mode", // 可选，输入参数名称
        "type": "string", // 参数类型：string/integer/boolean/array/object
        "description": "开灯模式", // 可选，输入参数含义
        "required": false, // 是否必填，未传时为 false
        "enum": ["normal", "night"], // 可选，允许值列表
        "default_value": "normal" // 可选，默认值的字符串表示
      }
    ],
    "return_params": [ // 可选，设备指令的返回参数定义
      {
        "name": "result", // 可选，返回参数名称
        "type": "string", // 参数类型：string/integer/boolean/array/object
        "description": "执行结果", // 可选，返回参数含义
        "required": true, // 是否必填，未传时为 false
        "enum": ["ok", "failed"], // 可选，允许值列表
        "default_value": "ok" // 可选，默认值的字符串表示
      }
    ],
    "created_at": "2026-09-01T10:00:00Z", // 只读，创建时间，保留云端返回格式
    "updated_at": "2026-09-01T10:00:00Z" // 只读，更新时间，保留云端返回格式
  }
}
```

**返回字段**：`data` 为设备插件对象，完整字段及嵌套配置见 [AI 资源字段](#ai-资源字段)。

<a id="delete-v1aipluginsid"></a>

##### 删除设备插件

**接口**：`DELETE /v1/ai/plugins/:id`

**调用方**：Web（含小程序内嵌页面）。

删除设备插件。若角色仍引用该插件，应先更新相关角色解除引用，再删除。

删除要求当前用户拥有本站的插件记录。云端明确返回插件不存在时，删除仍清理本站记录并返回成功；云端鉴权、网络或响应解析失败时保留本站记录。本地记录清理失败返回 `50000`，可重试删除。查询详情时，云端明确返回不存在对应本站 `40400`。

**鉴权**：`Authorization: Bearer <user_jwt>`（用户 JWT）

**设备插件通用错误码**

| code | HTTP | 含义 |
|------|------|------|
| 40000 | 400 | 请求体解析失败或 name/action 缺失 |
| 401 | 401 | 未登录或 token 无效 |
| 40300 | 403 | 插件不属于当前用户（无权操作） |
| 40400 | 404 | 插件不存在 |
| 42900 | 429 | 插件创建额度已用尽（受 `tirtc_aichat.resource_quota.device_plugin` 限制） |
| 50200 | 502 | AI 服务暂不可用 |
| 50000 | 500 | 服务器内部错误 |

**路径参数**

| 参数 | 类型 | 必填 | 说明 |
|---|---|---|---|
| `id` | string | 是 | 路径参数，当前用户创建的插件 ID |

**请求体**：无。

**成功响应**：HTTP 200，

```jsonc
{
  "code": 200, // 业务码：本接口成功为 200
  "msg": "ok" // 结果说明，业务判断使用 code
}
```

无 `data` 字段。

---

#### 知识库管理

> 探鸽云知识库 CRUD 代理。支持索引管理、文档列表和文件管理。所有接口需鉴权。

<a id="get-v1aiknowledgeindexes"></a>

##### 列出知识库索引

**接口**：`GET /v1/ai/knowledge/indexes`

**调用方**：Web（含小程序内嵌页面）。

列出当前用户创建的知识库索引，以及配置为全局默认的知识库索引。

**鉴权**：`Authorization: Bearer <user_jwt>`（用户 JWT）

**成功响应**（HTTP 200）

```jsonc
{
  "code": 200, // 业务码：本接口成功为 200
  "msg": "ok", // 结果说明，业务判断使用 code
  "data": { // 业务数据
    "items": [ // 当前用户资源与配置的默认资源引用
      {
        "id": "idx_001", // 只读，知识库索引引用 ID
        "name": "产品手册" // 资源名称
      }
    ],
    "total": 1 // 返回的 items 数量
  }
}
```

> 列表从本地索引读取，仅返回 `{id, name}` 引用；`total` 等于 `items` 数量，包含当前
> 用户资源和配置的默认资源。索引完整信息见 `GET /v1/ai/knowledge/indexes/:id`；
> 索引下文档见 `GET /v1/ai/knowledge/indexes/:id/documents`。

**返回字段说明**

| 字段 | 类型 | 说明 |
|---|---|---|
| `data.items` | object[] | 当前用户资源与配置的默认资源引用 |
| `data.items[].id` | string | 资源 ID，用于查询详情 |
| `data.items[].name` | string | 资源名称 |
| `data.total` | integer | 返回的 items 数量 |

**请求参数**：无。

<a id="post-v1aiknowledgeindexes"></a>

##### 创建知识库索引

**接口**：`POST /v1/ai/knowledge/indexes`

**调用方**：Web（含小程序内嵌页面）。

创建知识库索引。返回的 `data` 为[AI 资源字段](#ai-资源字段)中的知识库索引对象，包含 `index_id`、`name` 及可选的 `description`、`document_ids`。

**鉴权**：`Authorization: Bearer <user_jwt>`（用户 JWT）

**请求体**

| 字段 | 类型 | 必填 | 说明 |
|------|------|:--:|------|
| name | string | ✅ | 索引名称 |
| description | string | ✅ | 索引描述 |

**请求示例**

```jsonc
{
  "name": "产品手册", // 必填，索引名称
  "description": "产品知识库" // 必填，索引描述
}
```

**成功响应**（HTTP 200）

```jsonc
{
  "code": 200, // 业务码：本接口成功为 200
  "msg": "ok", // 结果说明，业务判断使用 code
  "data": { // 业务数据
    "index_id": "idx_001", // 知识库索引 ID
    "name": "产品手册", // 索引名称
    "description": "产品知识库", // 索引描述
    "document_ids": [] // 关联的文档 ID 列表，不是上传文件 ID
  }
}
```

<a id="get-v1aiknowledgeindexesid"></a>

##### 查询知识库索引

**接口**：`GET /v1/ai/knowledge/indexes/:id`

**调用方**：Web（含小程序内嵌页面）。

查看单个知识库索引。

**鉴权**：`Authorization: Bearer <user_jwt>`（用户 JWT）

**路径参数**

| 参数 | 类型 | 必填 | 说明 |
|---|---|---|---|
| `id` | string | 是 | 路径参数，当前用户可访问的知识库索引 ID |

**成功响应示例**（HTTP 200）

```jsonc
{
  "code": 200, // 业务码：本接口成功为 200
  "msg": "ok", // 结果说明，业务判断使用 code
  "data": { // 业务数据
    "index_id": "idx_001", // 知识库索引 ID
    "name": "产品手册", // 名称
    "description": "产品知识库", // 说明文本
    "document_ids": ["doc_001"] // 关联的文档 ID 列表，不是上传文件 ID
  }
}
```

**返回字段**：`data` 为知识库索引返回对象，完整字段及嵌套配置见 [AI 资源字段](#ai-资源字段)。

<a id="put-v1aiknowledgeindexesid"></a>

##### 更新知识库索引

**接口**：`PUT /v1/ai/knowledge/indexes/:id`

**调用方**：Web（含小程序内嵌页面）。

更新知识库索引。只更新传入字段；`description: ""` 清空描述，`document_ids: []` 清空全部文档关联。

**鉴权**：`Authorization: Bearer <user_jwt>`（用户 JWT）

**请求体**

| 字段 | 类型 | 必填 | 说明 |
|------|------|:--:|------|
| name | string | | 索引名称 |
| description | string | | 索引描述 |
| document_ids | string[] | | 全量关联文档 ID 列表；传 `[]` 清除全部关联，省略或 `null` 保留原关联 |

**请求示例**

```jsonc
{
  "name": "产品手册 v2", // 可选，索引名称
  "description": "产品知识库", // 可选，索引描述
  "document_ids": ["doc_001", "doc_003"] // 可选，关联文档 ID 列表
}
```

**路径参数**

| 参数 | 类型 | 必填 | 说明 |
|---|---|---|---|
| `id` | string | 是 | 路径参数，当前用户创建的知识库索引 ID |

成功响应可能仅包含 `index_id`，其余信息以详情接口为准。

**成功响应示例**（HTTP 200）

```jsonc
{
  "code": 200, // 业务码：本接口成功为 200
  "msg": "ok", // 结果说明，业务判断使用 code
  "data": { // 业务数据
    "index_id": "idx_001", // 知识库索引 ID
    "name": "产品手册 v2", // 索引名称
    "description": "产品知识库", // 索引描述
    "document_ids": ["doc_001", "doc_003"] // 关联文档 ID 列表
  }
}
```

**返回字段**：`data` 为知识库索引返回对象，完整字段及嵌套配置见 [AI 资源字段](#ai-资源字段)。

<a id="delete-v1aiknowledgeindexesid"></a>

##### 删除知识库索引

**接口**：`DELETE /v1/ai/knowledge/indexes/:id`

**调用方**：Web（含小程序内嵌页面）。

删除知识库索引。

**鉴权**：`Authorization: Bearer <user_jwt>`（用户 JWT）

**路径参数**

| 参数 | 类型 | 必填 | 说明 |
|---|---|---|---|
| `id` | string | 是 | 路径参数，当前用户创建的知识库索引 ID |

**请求体**：无。

**成功响应**：HTTP 200，

```jsonc
{
  "code": 200, // 业务码：本接口成功为 200
  "msg": "ok" // 结果说明，业务判断使用 code
}
```

无 `data` 字段。

<a id="get-v1aiknowledgeindexesiddocumentspage1page_size20"></a>

##### 分页查询知识库文档

**接口**：`GET /v1/ai/knowledge/indexes/:id/documents?page=1&page_size=20`

**调用方**：Web（含小程序内嵌页面）。

分页列出索引下的文档。当前用户必须拥有该索引，配置的默认知识库也允许读取。

**鉴权**：`Authorization: Bearer <user_jwt>`（用户 JWT）

非当前用户资源返回 HTTP 403 + `code=40300`，并且不会向上游 AI 服务查询。

**查询参数**

| 参数 | 必填 | 默认值 | 说明 |
|------|:--:|:--:|------|
| page | | 1 | 页码；非正整数按默认值处理 |
| page_size | | 20 | 每页条数，范围 1–100；非法值按默认值处理 |

**成功响应**（HTTP 200）

```jsonc
{
  "code": 200, // 业务码：本接口成功为 200
  "msg": "ok", // 结果说明，业务判断使用 code
  "data": { // 业务数据
    "items": [ // 本页文档列表
      {
        "document_id": "doc_001", // 文档 ID
        "name": "快速入门.pdf", // 文档名称
        "status": "ready", // 可选，云端文档处理状态；服务端不固定枚举
        "size": 102400, // 可选，文档大小，单位字节
        "modified_at": 1720000000 // 可选，云端最后修改时间戳
      }
    ],
    "total": 2 // 上游返回的文档总数
  }
}
```

**返回字段说明**

| 字段 | 类型 | 说明 |
|---|---|---|
| `data.items` | object[] | 本页文档列表 |
| `data.total` | integer | 上游返回的文档总数 |
| `data.items[].document_id` | string | 文档 ID |
| `data.items[].name` | string | 文档名称 |
| `data.items[].status` | string | 可选，云端文档处理状态；服务端不固定枚举 |
| `data.items[].size` | integer | 可选，文档大小，单位字节 |
| `data.items[].modified_at` | integer | 可选，云端最后修改时间戳 |

**路径参数**

| 参数 | 类型 | 必填 | 说明 |
|---|---|---|---|
| `id` | string | 是 | 当前用户可访问的知识库索引 ID |

**空列表**：上游返回空数组时 `data.items` 为 `[]`；上游省略列表或返回 `null` 时，本接口的 `data.items` 也为 `null`。客户端需兼容这两种无结果形式。

<a id="get-v1aiknowledgefiles"></a>

##### 列出知识库文件

**接口**：`GET /v1/ai/knowledge/files`

**调用方**：Web（含小程序内嵌页面）。

列出当前用户已上传的知识库文件。服务端按本地所有权记录过滤上游结果，
不会返回其他用户上传的文件。

**鉴权**：`Authorization: Bearer <user_jwt>`（用户 JWT）

**成功响应**（HTTP 200）

```jsonc
{
  "code": 200, // 业务码：本接口成功为 200
  "msg": "ok", // 结果说明，业务判断使用 code
  "data": { // 业务数据
    "items": [ // 当前用户拥有的文件
      {
        "file_id": "file_001", // 文件 ID
        "file_name": "manual.pdf", // 文件名称
        "file_type": "pdf", // 可选，文件类型
        "status": "done", // 可选，云端处理状态；服务端不固定枚举
        "size_in_bytes": 204800, // 可选，文件大小，单位字节
        "create_time": "2026-01-01T00:00:00Z" // 可选，云端创建时间
      }
    ]
  }
}
```

**返回字段说明**

| 字段 | 类型 | 说明 |
|---|---|---|
| `data.items` | object[] | 当前用户拥有的文件 |
| `data.items[].file_id` | string | 文件 ID |
| `data.items[].file_name` | string | 文件名称 |
| `data.items[].file_type` | string | 可选，文件类型 |
| `data.items[].status` | string | 可选，云端处理状态；服务端不固定枚举 |
| `data.items[].size_in_bytes` | integer | 可选，文件大小，单位字节 |
| `data.items[].create_time` | string | 可选，云端创建时间 |

服务端遍历云端文件游标后按当前用户归属过滤；分页读取失败时返回错误，不将部分结果作为完整列表。

**请求参数**：无。

<a id="post-v1aiknowledgefiles"></a>

##### 上传知识库文件

**接口**：`POST /v1/ai/knowledge/files`

**调用方**：Web（含小程序内嵌页面）。

上传知识库文件。上传成功后，文件 ID 会记录为当前用户资源，供后续列表
过滤和删除鉴权使用。

**鉴权**：`Authorization: Bearer <user_jwt>`（用户 JWT）

**Content-Type**: `multipart/form-data`

| 表单字段 | 类型 | 必填 | 说明 |
|----------|------|:--:|------|
| file | file | ✅ | 要上传的文件；服务端保留原始文件名并转发给上游 AI 服务 |

**请求示例**

`AI_SERVER` 为 ai-server 根地址，`USER_JWT` 为用户登录返回的 token，`manual.pdf` 为本地文件。`curl -F` 自动设置 multipart boundary。

```bash
# file 是必填文件字段；不手工设置 Content-Type。
curl -X POST "$AI_SERVER/v1/ai/knowledge/files" \
  -H "Authorization: Bearer $USER_JWT" \
  -F "file=@manual.pdf"
```

**成功响应**（HTTP 200）

```jsonc
{
  "code": 200, // 业务码：本接口成功为 200
  "msg": "ok", // 结果说明，业务判断使用 code
  "data": { // 业务数据
    "file_id": "file_001" // 上传后的文件 ID
  }
}
```

**错误码**： `40000`（缺少 file 或读取失败）、`401`（鉴权失败）、`50200`（上游 AI 服务不可用）、`50000`（上传响应缺少文件 ID 或本地所有权记录失败）

**返回字段说明**

| 字段 | 类型 | 说明 |
|---|---|---|
| `data.file_id` | string | 上传后的文件 ID |

<a id="delete-v1aiknowledgefilesid"></a>

##### 删除知识库文件

**接口**：`DELETE /v1/ai/knowledge/files/:id`

**调用方**：Web（含小程序内嵌页面）。

删除当前用户拥有的知识库文件。文件 ID 不属于当前用户时返回 HTTP 403 +
`code=40300`，且不会调用上游删除接口。

**鉴权**：`Authorization: Bearer <user_jwt>`（用户 JWT）

**知识库错误码**

| code | HTTP | 含义 |
|------|------|------|
| 40000 | 400 | 请求体解析失败或必填字段缺失 |
| 401 | 401 | 未登录或 token 无效 |
| 40300 | 403 | 索引或知识文件不属于当前用户，或无权访问该资源 |
| 40400 | 404 | 单项索引不存在 |
| 42900 | 429 | 创建索引额度已用尽（受 `tirtc_aichat.resource_quota.kb` 限制） |
| 50200 | 502 | AI 服务暂不可用 |
| 50000 | 500 | 服务器内部错误 |

**路径参数**

| 参数 | 类型 | 必填 | 说明 |
|---|---|---|---|
| `id` | string | 是 | 当前用户上传的文件 ID |

**请求体**：无。

**成功响应**：HTTP 200，

```jsonc
{
  "code": 200, // 业务码：本接口成功为 200
  "msg": "ok" // 结果说明，业务判断使用 code
}
```

无 `data` 字段。

---

<a id="post-v1aiinternalunbind"></a>

### 清理设备业务关联（内部）

**接口**：`POST /v1/ai/internal/unbind`

**调用方**：内部服务。

服务间调用：设备解绑后删除本地设备角色绑定，并清理 AI 云服务中的设备角色绑定。

**鉴权**：`X-Internal-Key` 请求头，值需匹配服务端配置的内部调用密钥。

**请求体**：

```jsonc
{
  "device_id": "TIRZ00000001" // 必填，需要清理业务关联的设备 ID
}
```



**成功响应**：

```jsonc
{
  "code": 200, // 业务码：本接口成功为 200
  "msg": "ok" // 结果说明，业务判断使用 code
}
```



| code | HTTP | 含义 |
|------|------|------|
| 40000 | 400 | JSON 解析失败或缺少 device_id |
| 40301 | 403 | 内部服务凭证未配置或不匹配 |
| 50200 | 502 | AI 云服务解绑失败 |
| 50000 | 500 | 本地设备角色绑定清理失败 |

**请求体字段**

| 字段 | 类型 | 必填 | 说明 |
|---|---|---|---|
| `device_id` | string | 是 | 需要清理业务关联的设备 ID |

---

<a id="call-server"></a>

## 设备互呼与联系人

服务：`call-server`

提供设备间音视频通话，以及设备端和 Web 端的联系人管理接口。

> **响应格式约定：**
>
> - 成功时返回 HTTP 200 + `code=200`。
> - 业务失败时返回 HTTP 200 + 非 200 业务码。
> - JWT 中间件鉴权失败返回 HTTP 401 + `code=401`。
> - JWT 鉴权后的资源权限错误使用 `40300`，内部服务凭证错误使用 `40301`。
> - 所有端点都可能返回 HTTP 200 + `code=50000`（服务器内部错误），下列端点省略该通用错误。
>
> **跨域**: call-server 不加 CORS。H5 联系人页面通过 nginx 反向代理跟 user-server 统一到同一个域名下（见 [`thing-connect.nginx.conf`](deploy/nginx/thing-connect.nginx.conf)：公开 `/v1/call/*` 接口转发到 call-server，页面由 user-server 提供；内部接口禁止公网访问），浏览器全程同源。

### 设备端接口

用于设备发起和处理通话、管理本机联系人。请求头使用 `Authorization: Bearer <mqtt_token>`（正式设备 JWT）。

**接口列表**

| 接口名称 | 调用方 | 方法 | 路径 | 鉴权要求与方式 |
|---|---|---|---|---|
| [发起设备呼叫](#post-v1callrequest) | 设备 | POST | `/v1/call/request` | 必需：正式设备 JWT（mqtt_token） |
| [获取接听凭证](#post-v1calldeviceinfo) | 设备 | POST | `/v1/call/device/info` | 必需：正式设备 JWT（mqtt_token） |
| [核验设备通话连接](#post-v1calldeviceconnectionclaim) | 设备 | POST | `/v1/call/device/connection/claim` | 必需：正式设备 JWT（mqtt_token） |
| [拒绝呼叫](#post-v1callreject) | 设备 | POST | `/v1/call/reject` | 必需：正式设备 JWT（mqtt_token） |
| [挂断通话](#post-v1callhangup) | 设备 | POST | `/v1/call/hangup` | 必需：正式设备 JWT（mqtt_token） |
| [取消呼叫](#post-v1callcancel) | 设备 | POST | `/v1/call/cancel` | 必需：正式设备 JWT（mqtt_token） |
| [查询一对一通话房间](#get-v1callroom) | 设备 | GET | `/v1/call/room` | 必需：正式设备 JWT（mqtt_token） |
| [查询本机联系人](#get-v1calldevicecontacts) | 设备 | GET | `/v1/call/device/contacts` | 必需：正式设备 JWT（mqtt_token） |
| [查询本机待审批申请](#get-v1calldevicecontactspending) | 设备 | GET | `/v1/call/device/contacts/pending` | 必需：正式设备 JWT（mqtt_token） |
| [发起联系人申请](#post-v1calldevicecontactsrequest) | 设备 | POST | `/v1/call/device/contacts/request` | 必需：正式设备 JWT（mqtt_token） |
| [审批联系人申请](#post-v1calldevicecontactsrespond) | 设备 | POST | `/v1/call/device/contacts/respond` | 必需：正式设备 JWT（mqtt_token） |
| [修改本机联系人备注](#put-v1calldevicecontactsremark) | 设备 | PUT | `/v1/call/device/contacts/remark` | 必需：正式设备 JWT（mqtt_token） |
| [删除本机联系人](#delete-v1calldevicecontacts) | 设备 | DELETE | `/v1/call/device/contacts` | 必需：正式设备 JWT（mqtt_token） |

<a id="post-v1callrequest"></a>

#### 发起设备呼叫

**接口**：`POST /v1/call/request`

**调用方**：设备。

发起呼叫（一对多）。

**鉴权**： ✅ `Authorization: Bearer <mqtt_token>`（设备 JWT，含 `device_id` claim）

**请求体**

| 字段 | 类型 | 必填 | 说明 |
|------|------|:--:|------|
| targets | string[] | ✅ | 被叫设备 ID 数组；重复 ID 按一个目标处理 |
| call_type | string | ✅ | `audio` 或 `video` |

**请求示例**

```jsonc
{
  "targets": ["TIRZ00000002", "TIRZ00000003"], // 必填，被叫设备 ID 数组
  "call_type": "video" // 必填，audio 或 video
}
```

**成功响应**（HTTP 200）

```jsonc
{
  "code": 200, // 业务码：本接口成功为 200
  "msg": "ok", // 结果说明，业务判断使用 code
  "data": { // 业务数据
    "room_id": "d_roomid_c5b745c0bf61494e84a8432b199a693e", // 房间 ID，格式 d_roomid_ + 32 位十六进制（UUID v4 去横线）
    "online": { // 目标设备在线状态映射，true=在线、false=离线
      "TIRZ00000002": true, // 映射键为被叫设备 ID，值表示是否在线
      "TIRZ00000003": false // 映射键为被叫设备 ID，值表示是否在线
    },
    "offline": ["TIRZ00000003"] // string[] / null；建房时离线的设备 ID 列表，直接计入 rejected_by；所有被叫在线时为 null
  }
}
```

| 字段 | 说明 |
|------|------|
| room_id | 房间 ID，格式 `d_roomid_` + 32 位十六进制（UUID v4 去横线） |
| online | 目标设备在线状态映射，`true`=在线、`false`=离线 |
| offline | string[] / null；建房时离线的设备 ID 列表，直接计入 rejected_by；所有被叫在线时为 null |

> `room_id` 前缀 `d_` 与微信 VoIP 的 `wx_room_id` 区分，避免跨系统排查时混淆。

通话创建、接听、拒接和结束的通知与房间状态一起保存。接口成功表示状态及待通知消息已保存；MQTT 暂时不可用时由服务端重试，应用重启后可续传。同一事件重试保持 `msg_id` 不变，设备按 `room_id` 隔离会话，并幂等处理重复通知；通知使用 QoS 1，Broker 接受不等于设备已执行。来电与接听通知见 [MQTT 通知类型](device-call.md#3-mqtt-通知类型)。

**错误码**

| code | 含义 |
|------|------|
| 40000 | targets 为空或 call_type 不是 audio/video，或呼叫了自己 |
| 40205 | 存在非"已接受"联系人的 target（整单失败，不做部分过滤） |
| 40201 | 所有 target 均离线 |
| 40202 | 主叫已在其他房间中（`data.room_id` 为已有房间，可调用 `/v1/call/hangup` 或 `/v1/call/cancel` 结束后重呼，异常释放见[房间通知与异常恢复](device-call.md#房间通知与异常恢复)） |

> 建房间时离线的 target 直接计入 `rejected_by`（它们收不到 `call_incoming`，永远不会主动拒接）。

---

<a id="post-v1calldeviceinfo"></a>

#### 获取接听凭证

**接口**：`POST /v1/call/device/info`

**调用方**：设备。

接听来电（`purpose=call`）。该操作会修改通话状态并安排 MQTT 通知，因此使用 POST。

同一被叫可在连接凭证消费前重试接听请求。主叫要求连接校验时，重试生成新的一次性凭证并替代前一个。只有其他被叫抢先接听时返回 `40210`。凭证生成失败不会提交接听或切换原房间；重试时房间仍须存在。

**鉴权**： ✅ `Authorization: Bearer <mqtt_token>`（设备 JWT）

**请求体**

| 字段 | 类型 | 必填 | 说明 |
|------|------|:--:|------|
| device_id | string | ✅ | 主叫设备 ID（从 `call_incoming` 中获取） |
| room_id | string | ✅ | 房间 ID（从 `call_incoming` 中获取） |
| purpose | string | ✅ | 必须为 `call` |
| connection_proof | boolean | | 被叫能够在现有 TiRTC 命令通道完成带凭证的连接校验 |

**请求示例**

```jsonc
{
  "device_id": "TIRZ00000001", // 必填，主叫设备 ID（从 call_incoming 中获取）
  "room_id": "d_roomid_c5b745c0bf61494e84a8432b199a693e", // 必填，房间 ID（从 call_incoming 中获取）
  "purpose": "call" // 必填，必须是 "call"（call-server 不实现 live_preview）
}
```

**成功响应**（HTTP 200）

```jsonc
{
  "code": 200, // 业务码：本接口成功为 200
  "msg": "ok", // 结果说明，业务判断使用 code
  "data": { // 业务数据
    "token": "<实际返回的 token>", // 被叫连接主叫所需的 TiRTC token
    "device_id": "TIRZ00000001", // 主叫设备 ID
    "call_type": "video", // 建房时的通话类型
    "profiles": {"call": {"up_video_mt": ["h265", "h264"], "down_video_mt": ["mjpeg"]}} // 可选，主叫能力
  }
}
```

**错误码**

| code | HTTP | 含义 |
|------|------|------|
| 401 | 401 | JWT 鉴权失败 |
| 40000 | 200 | 缺少 device_id/room_id，或 purpose 不是 call |
| 40210 | 200 | 房间已被其他设备抢接 |
| 40300 | 200 | 调用者不是该房间的合法 caller/target |
| 40400 | 200 | 房间不存在（已取消或已过期） |

> 接听者如果已锁定在另一个房间，服务端会先释放原房间，并通过 `room_cancel{reason:"caller_left"}` 通知原房间对方，然后接听新来电。该流程没有“忙”分支；设备不想切换房间时，应调用 `/v1/call/reject` 拒接。

**返回字段说明**

| 字段 | 类型 | 说明 |
|---|---|---|
| `data.token` | string | 被叫连接主叫所需的 TiRTC token |
| `data.device_id` | string | 主叫设备 ID |
| `data.call_type` | string | 建房时的 `audio` 或 `video` |
| `data.profiles` | object | 可选，主叫的[视频能力](device-call.md#4-视频能力透传与编码协商)。能力未知时省略，方向数组为空表示该方向无可用视频编码 |
| `data.call_grant` | string | 主叫要求连接校验时返回，45 秒内用于一条 TiRTC 连接。仅胜出的被叫可获取。 |

---

<a id="post-v1calldeviceconnectionclaim"></a>

#### 核验设备通话连接

**接口**：`POST /v1/call/device/connection/claim`

**调用方**：设备。

**鉴权**：`Authorization: Bearer <mqtt_token>`

主叫收到命令通道上的通话凭证后，使用正在核验的原生连接编号进行校验。服务端只接受当前已接听房间的正确主叫，以及该房间唯一已接听设备拿到的短时凭证。同一连接重试幂等。

| 字段 | 类型 | 必填 | 说明 |
|------|------|:--:|------|
| room_id | string | 是 | 通话房间编号 |
| call_grant | string | 是 | 已接听设备收到的 43 字符 base64url 凭证 |
| connection_id | string | 是 | 主叫为原生连接生成的 32 位小写十六进制编号 |

**成功响应**（HTTP 200）

```json
{"code":200,"msg":"ok","data":{"room_id":"d_roomid_example","peer_id":"TIRZ00000002"}}
```

| code | HTTP | 含义 |
|------|------|------|
| 401 | 401 | 缺少正式设备登录凭证 |
| 40000 | 200 | 凭证、房间或连接字段格式无效 |
| 40300 | 200 | 呼叫已失效，或凭证与目标设备、获胜被叫或连接不一致 |

---

<a id="post-v1callreject"></a>

#### 拒绝呼叫

**接口**：`POST /v1/call/reject`

**调用方**：设备。

拒接来电。

**鉴权**： ✅ 设备 JWT，且必须是该房间的 target 之一

**请求体**：

```jsonc
{
  "room_id": "d_roomid_c5b745c0bf61494e84a8432b199a693e", // 必填，要拒绝的一对一通话房间 ID
  "reason": "busy" // 可选，拒绝原因，默认 decline；传入值转发给主叫
}
```

（`reason` 建议值 `busy` | `decline`，默认 `decline`；服务端不校验，原样透传给对端）

**成功响应**:

```jsonc
{
  "code": 200, // 业务码：本接口成功为 200
  "msg": "ok" // 结果说明，业务判断使用 code
}
```



**错误码**： `401`（JWT 鉴权失败，HTTP 401）、`40000`（缺 room_id）、`40300`（不是该房间 target，HTTP 200）、`40400`（房间不存在）

> 所有 target（含离线预拒接的）都拒接后，房间解散，主叫收到 `room_cancel{reason:"all_rejected"}`。已接听房间收到迟到的拒接请求时返回成功，不改变当前通话；结束已接听通话使用 `/v1/call/hangup`。

**请求体字段**

| 字段 | 类型 | 必填 | 说明 |
|---|---|---|---|
| `room_id` | string | 是 | 要拒绝的一对一通话房间 ID |
| `reason` | string | 否 | 拒绝原因，默认 decline；传入值转发给主叫 |

---

<a id="post-v1callhangup"></a>

#### 挂断通话

**接口**：`POST /v1/call/hangup`

**调用方**：设备。

挂断，释放房间。**鉴权**： ✅ 设备 JWT，且必须是 caller 或 answered_by。

**请求体**：

```jsonc
{
  "room_id": "d_roomid_c5b745c0bf61494e84a8432b199a693e", // 必填，已接通的一对一通话房间 ID
  "reason": "hangup" // 可选，默认 hangup；可传 p2p_error 等原因，原样转发
}
```

（`reason` 建议值 `hangup` | `p2p_error`，默认 `hangup`；服务端不校验，原样透传给对端）

**成功响应**:

```jsonc
{
  "code": 200, // 业务码：本接口成功为 200
  "msg": "ok" // 结果说明，业务判断使用 code
}
```



**错误码**： `401`（JWT 鉴权失败，HTTP 401）、`40000`、`40300`（不是 caller/answered_by，HTTP 200）、`40400`

**请求体字段**

| 字段 | 类型 | 必填 | 说明 |
|---|---|---|---|
| `room_id` | string | 是 | 已接通的一对一通话房间 ID |
| `reason` | string | 否 | 默认 hangup；可传 p2p_error 等原因，原样转发 |

---

<a id="post-v1callcancel"></a>

#### 取消呼叫

**接口**：`POST /v1/call/cancel`

**调用方**：设备。

主叫取消呼叫（仅 caller 可调用）。**鉴权**： ✅ 设备 JWT。

**请求体**：

```jsonc
{
  "room_id": "d_roomid_c5b745c0bf61494e84a8432b199a693e" // 必填，主叫要取消的房间 ID
}
```



**成功响应**:

```jsonc
{
  "code": 200, // 业务码：本接口成功为 200
  "msg": "ok" // 结果说明，业务判断使用 code
}
```



**错误码**： `401`（JWT 鉴权失败，HTTP 401）、`40000`、`40300`（非 caller，HTTP 200）、`40400`

**请求体字段**

| 字段 | 类型 | 必填 | 说明 |
|---|---|---|---|
| `room_id` | string | 是 | 主叫要取消的房间 ID |

---

<a id="get-v1callroom"></a>

#### 查询一对一通话房间

**接口**：`GET /v1/call/room`

**调用方**：设备。

查询当前设备的一对一通话房间，用于进程重启后恢复状态。多人对讲的房间关系使用 [`GET /v1/call/group/device/assignment`](#get-v1callroomdeviceassignment) 查询。

**鉴权**： ✅ 设备 JWT

**成功响应** — 不在一对一通话房间时省略 `data`；这不表示设备未加入多人对讲房间

```jsonc
{
  "code": 200, // 业务码：本接口成功为 200
  "msg": "ok", // 结果说明，业务判断使用 code
  "data": { // 业务数据
    "room_id": "d_roomid_c5b745c0bf61494e84a8432b199a693e", // 一对一通话房间 ID，格式 d_roomid_ + 32 位十六进制；不能用于多人对讲接口
    "status": "answered", // active=呼叫中（未接听）、answered=已接听
    "caller": "TIRZ00000001", // 主叫设备 ID
    "call_type": "video", // audio 或 video
    "role": "callee", // 当前设备在该房间中的角色：caller 或 callee
    "answered_by": "TIRZ00000002", // 胜出被叫 ID
    "profiles": {"call": {"up_video_mt": ["h265", "h264"], "down_video_mt": ["mjpeg"]}} // 可选，此处为主叫能力
  }
}
```

| 字段 | 说明 |
|------|------|
| room_id | 一对一通话房间 ID，格式 `d_roomid_` + 32 位十六进制；不能用于多人对讲接口 |
| status | `active`=呼叫中（未接听）、`answered`=已接听 |
| caller | 主叫设备 ID |
| call_type | `audio` 或 `video` |
| role | 当前设备在该房间中的角色：`caller` 或 `callee` |
| answered_by | 仅 `answered` 返回，值为胜出被叫设备 ID |
| profiles | `active` 省略。`answered` 时主叫可见胜出被叫、被叫可见主叫的[视频能力](device-call.md#4-视频能力透传与编码协商)，能力未知时省略 |

**请求参数**：无。

---

<a id="get-v1calldevicecontacts"></a>

#### 查询本机联系人

**接口**：`GET /v1/call/device/contacts`

**调用方**：设备。

设备侧联系人列表，同时返回**设备联系人**（`call_contact` 表）和 **VoIP 联系人**（`voip_device_auth` 表，微信小程序授权用户）。用 `type` 字段区分。

**鉴权**： ✅ 设备 JWT。

**成功响应**

```jsonc
{
  "code": 200, // 业务码：本接口成功为 200
  "msg": "ok", // 结果说明，业务判断使用 code
  "data": { // 业务数据
    "contacts": [ // 联系人对象数组；没有联系人时为 []
      {
        "device_id": "TIRZ00000002", // device 联系人为对方设备 ID；voip 联系人为 wx_open_id（无独立设备身份）
        "type": "device", // 联系人类型：device（设备联系人）或 voip（微信授权联系人）；设备必须按此字段选择呼叫接口
        "remark": "门铃", // device 优先返回独立备注，为空时使用联系人设备名称；voip 为当前设备对该 wx_open_id + wx_app_id 的独立备注；未设置时为空字符串
        "source": "manual", // 联系人来源：manual（跨账号申请）、auto（同账号自动关联）或 voip（小程序授权）
        "online": true, // 对方设备当前是否在线
        "profiles": {"call": {"up_video_mt": ["mjpeg"], "down_video_mt": ["h265", "h264"]}} // 可选，设备联系人能力
      },
      {
        "id": 3, // voip_device_auth 表主键；PUT /v1/call/device/contacts/remark 不使用它，而是使用 peer_id
        "device_id": "<实际返回的 device_id>", // device 联系人为对方设备 ID；voip 联系人为 wx_open_id（无独立设备身份）
        "type": "voip", // 联系人类型：device（设备联系人）或 voip（微信授权联系人）；设备必须按此字段选择呼叫接口
        "source": "voip", // 联系人来源：manual（跨账号申请）、auto（同账号自动关联）或 voip（小程序授权）
        "remark": "妈妈", // device 优先返回独立备注，为空时使用联系人设备名称；voip 为当前设备对该 wx_open_id + wx_app_id 的独立备注；未设置时为空字符串
        "wx_open_id": "<实际返回的 wx_open_id>", // 微信用户 OpenID；与该项的 device_id 相同
        "wx_app_id": "<实际返回的 wx_app_id>", // 授权所属的微信小程序 AppID
        "wx_model_id": "<实际返回的 wx_model_id>" // 授权对应的微信设备型号 ID；发起 VoIP 外呼时由 voip-server 从授权记录读取
      }
    ]
  }
}
```

`code`、`msg` 遵循 call-server 的统一响应约定；`data` 字段如下。标记为“仅 device”或
“仅 voip”的字段在另一种联系人对象中不返回，而不是返回 `null`。

| 字段 | 适用 type | 说明 |
|------|:--:|------|
| data.contacts | — | 联系人对象数组；没有联系人时为 `[]` |
| data.contacts[].device_id | 全部 | device 联系人为对方设备 ID；voip 联系人为 `wx_open_id`（无独立设备身份） |
| data.contacts[].type | 全部 | 联系人类型：`device`（设备联系人）或 `voip`（微信授权联系人）；设备必须按此字段选择呼叫接口 |
| data.contacts[].id | 仅 voip | `voip_device_auth` 表主键；`PUT /v1/call/device/contacts/remark` 不使用它，而是使用 `peer_id` |
| data.contacts[].remark | 全部 | device 优先返回独立备注，为空时使用联系人设备名称；voip 为当前设备对该 `wx_open_id + wx_app_id` 的独立备注；未设置时为空字符串 |
| data.contacts[].source | 全部 | 联系人来源：`manual`（跨账号申请）、`auto`（同账号自动关联）或 `voip`（小程序授权） |
| data.contacts[].online | 仅 device | 对方设备当前是否在线 |
| data.contacts[].profiles | 仅 device | 联系人设备的[视频能力](device-call.md#4-视频能力透传与编码协商)，能力未知时省略 |
| data.contacts[].wx_open_id | 仅 voip | 微信用户 OpenID；与该项的 `device_id` 相同 |
| data.contacts[].wx_app_id | 仅 voip | 授权所属的微信小程序 AppID |
| data.contacts[].wx_model_id | 仅 voip | 授权对应的微信设备型号 ID；发起 VoIP 外呼时由 voip-server 从授权记录读取 |

> **设备联系人**：同账号下的其他设备会在首次拉取时懒创建为 `source:"auto"` 的已接受联系人（无需事件驱动）。跨账号需走 `request`/`respond` 申请流程。
>
> **VoIP 联系人**：只要用户在小程序完成授权（`voip-server` 的 `POST /v1/voip/user/report-auth`）即出现在列表里，无需设备侧申请/审批。设备呼叫时根据 `type` 选择走 `POST /v1/call/request`（device）还是 `POST /v1/voip/device/call`（voip），两条呼叫链路完全独立。

**请求参数**：无。

---

<a id="get-v1calldevicecontactspending"></a>

#### 查询本机待审批申请

**接口**：`GET /v1/call/device/contacts/pending`

**调用方**：设备。

查询当前设备可以审批的联系人申请。只返回当前设备是非发起方的 pending 请求。

**鉴权**： ✅ 设备 JWT

**成功响应**:

```jsonc
{
  "code": 200, // 业务码：本接口成功为 200
  "msg": "ok", // 结果说明，业务判断使用 code
  "data": { // 业务数据
    "pending": [ // 当前设备可审批的联系人申请；没有待审批申请时为 []
      {
        "type": "device", // 联系人类型；申请流程只适用于设备联系人，因此固定为 device
        "peer_device_id": "TIRZ00000001", // 发起申请的对方设备 ID；审批时作为 peer_device_id
        "created_at": "2026-07-22T14:00:00+08:00" // 申请创建时间，RFC 3339 格式
      }
    ]
  }
}
```

| 字段 | 类型 | 说明 |
|------|------|------|
| data.pending | object[] | 当前设备可审批的联系人申请；没有待审批申请时为 `[]` |
| data.pending[].type | string | 联系人类型；申请流程只适用于设备联系人，因此固定为 `device` |
| data.pending[].peer_device_id | string | 发起申请的对方设备 ID；审批时作为 `peer_device_id` |
| data.pending[].created_at | string | 申请创建时间，RFC 3339 格式 |

收到 `channel:"device"` 的 `callers_update` 后，设备应同时刷新联系人列表和 pending 列表。当前没有 `contacts_update` 事件。

`callers_update.payload` 字段：

| 字段 | 说明 |
|------|------|
| action | `request`（申请）/ `accept`（同意）/ `reject`（拒绝）/ `delete`（删除）/ `remark`（备注变化） |
| contact_type | `device` 或 `voip`；联系人申请相关动作固定为 `device` |
| peer_id | 对端标识；device 为设备 ID，voip 为 `wx_open_id` |

**请求参数**：无。

---

<a id="post-v1calldevicecontactsrequest"></a>

#### 发起联系人申请

**接口**：`POST /v1/call/device/contacts/request`

**调用方**：设备。

发起跨账号联系人申请。同账号设备会直接自动接受，不走 pending 流程。该接口只适用于设备联系人；VoIP 联系人没有申请流程。

**鉴权**： ✅ 设备 JWT

**请求体**：

```jsonc
{
  "target_device_id": "TIRZ00000002" // 必填，对端设备 ID，不可为本机
}
```



**成功响应**:

```jsonc
{
  "code": 200, // 业务码：本接口成功为 200
  "msg": "ok", // 结果说明，业务判断使用 code
  "data": { // 业务数据
    "status": "pending", // 跨账号申请为 pending；同账号设备直接建立联系人时为 accepted
    "source": "manual" // 跨账号申请为 manual；同账号自动联系人为 auto
  }
}
```

| 字段 | 说明 |
|------|------|
| data.status | 跨账号申请为 `pending`；同账号设备直接建立联系人时为 `accepted` |
| data.source | 跨账号申请为 `manual`；同账号自动联系人为 `auto` |

成功后向目标设备的 `device/sn_{target_device_id}/notify` 推送：

```jsonc
{
  "type": "callers_update", // 固定为 callers_update，通知设备刷新联系人
  "channel": "device", // 固定为 device，设备联系人通知通道
  "payload": { // 通知业务数据，字段含义如下
    "action": "request", // 联系人变更动作，本例 request 表示收到申请
    "contact_type": "device", // 联系人类型：device 或 voip；申请流程固定为 device
    "peer_id": "TIRZ00000001" // 申请发起方设备 ID
  }
}
```

目标设备收到后应提示联系人申请，并重新拉取联系人和 pending 列表。

**错误码**： `40000`（缺参数/呼叫自己）、`40400`（target 不存在）、`40206`（已是联系人）、`40207`（已有待处理申请）、`40209`（超过 `max_contacts_per_device`）

**请求体字段**

| 字段 | 类型 | 必填 | 说明 |
|---|---|---|---|
| `target_device_id` | string | 是 | 对端设备 ID，不可为本机 |

---

<a id="post-v1calldevicecontactsrespond"></a>

#### 审批联系人申请

**接口**：`POST /v1/call/device/contacts/respond`

**调用方**：设备。

审批联系人申请（仅接收方可调用）。

**鉴权**： ✅ 设备 JWT

**请求体**：

```jsonc
{
  "peer_device_id": "TIRZ00000001", // 必填，申请方设备 ID
  "action": "accept" // 必填，accept 同意或 reject 拒绝
}
```

（`action`: `accept` | `reject`）

**成功响应**:

```jsonc
{
  "code": 200, // 业务码：本接口成功为 200
  "msg": "ok", // 结果说明，业务判断使用 code
  "data": { // 业务数据
    "status": "accepted" // 状态，枚举与含义见本接口字段表
  }
}
```

`data.status` 为审批后的状态：`accepted` 或 `rejected`。成功后向申请发起设备推送
`callers_update`。

**错误码**： `40000`、`40205`（申请不存在或非法响应）、`40209`（申请方或接收方联系人数量已达上限）

**请求体字段**

| 字段 | 类型 | 必填 | 说明 |
|---|---|---|---|
| `peer_device_id` | string | 是 | 申请方设备 ID |
| `action` | string | 是 | accept 同意或 reject 拒绝 |

---

<a id="put-v1calldevicecontactsremark"></a>

#### 修改本机联系人备注

**接口**：`PUT /v1/call/device/contacts/remark`

**调用方**：设备。

修改联系人备注，设备联系人和 VoIP 联系人统一走这一个接口，服务端按 `peer_id` 自动判断类型。
当 `peer_id` 是 VoIP 联系人的 `wx_open_id` 时，只修改本设备的独立备注，并通知本设备刷新。请求字段及成功响应保持兼容；同一 OpenID 跨 AppID 时沿用最近有效授权的选择规则。空字符串可清空备注。通知失败保留持久事件并重试，不回滚已保存的备注。

**鉴权**： ✅ 设备 JWT

**请求体**

| 字段 | 类型 | 必填 | 说明 |
|------|------|:--:|------|
| peer_id | string | ✅ | 设备联系人传对方 `device_id`；VoIP 联系人传 `wx_open_id` |
| remark | string | | 备注内容，空字符串清空备注，最多 64 个 Unicode 字符 |

**请求示例**

```jsonc
{
  "peer_id": "TIRZ00000002", // 必填，设备联系人传对方 device_id；VoIP 联系人传 wx_open_id
  "remark": "门铃" // 可选，备注内容，空字符串清空备注，最多 64 个 Unicode 字符
}
```

**成功响应**:

```jsonc
{
  "code": 200, // 业务码：本接口成功为 200
  "msg": "ok" // 结果说明，业务判断使用 code
}
```

响应不包含 `data` 字段。

**错误码**： `40000`（缺 peer_id 或 remark 超过 64 个字符）、`40205`（peer_id 既不是已接受的设备联系人，也不是本设备的 VoIP 授权用户）

---

<a id="delete-v1calldevicecontacts"></a>

#### 删除本机联系人

**接口**：`DELETE /v1/call/device/contacts`

**调用方**：设备。

删除已接受的跨账号手动联系人（`source:"manual"`，软删除为 status=3，**双向生效**：自己和对方都失去该联系人），成功后向对端推送 `channel:"device"` 的 `callers_update`，对端应重新拉取联系人。同账号 `source:"auto"` 联系人属于账号内设备拓扑，不允许删除；VoIP 联系人的移除走小程序取消授权，不在此接口。

**鉴权**： ✅ 设备 JWT

**查询参数**

| 字段 | 类型 | 必填 | 说明 |
|------|------|:--:|------|
| peer_id | string | ✅ | 对方 `device_id` |

**请求示例**

```
DELETE /v1/call/device/contacts?peer_id=TIRZ00000002
```

**成功响应**:

```jsonc
{
  "code": 200, // 业务码：本接口成功为 200
  "msg": "ok" // 结果说明，业务判断使用 code
}
```

响应不包含 `data` 字段。

**错误码**： `40000`（缺 peer_id）、`40205`（联系人不存在、不是 accepted 状态或已删除）、`40211`（同账号 auto 联系人受保护，不允许删除）

**查询参数明细**

| 参数 | 类型 | 必填 | 说明 |
|---|---|---|---|
| `peer_id` | string | 是 | 要删除的对端设备 ID |

**请求体**：无。

---

### Web 端联系人管理

由 `call-server` 提供，路径前缀为 `/v1/call/user/contacts`。用户可查询和管理自己绑定设备的联系人。

**鉴权**：请求头使用 `Authorization: Bearer <user_jwt>`。`user_jwt` 为注册或登录接口返回的 `token`，不能使用设备的 `mqtt_token`。凭证缺失、无效或过期时返回 HTTP 401、`code=401`；无权操作目标设备或联系人时返回 HTTP 200、`code=40300`。

**接口列表**

| 接口名称 | 调用方 | 方法 | 路径 | 鉴权要求与方式 |
|---|---|---|---|---|
| [查询设备联系人](#get-v1callusercontactsdevice_idxxx) | Web、小程序 | GET | `/v1/call/user/contacts` | 必需：用户 JWT（user_jwt） |
| [查询账号待审批申请](#get-v1callusercontactspending) | Web、小程序 | GET | `/v1/call/user/contacts/pending` | 必需：用户 JWT（user_jwt） |
| [为设备申请联系人](#post-v1callusercontactsrequest) | Web、小程序 | POST | `/v1/call/user/contacts/request` | 必需：用户 JWT（user_jwt） |
| [审批设备联系人申请](#post-v1callusercontactsrespond) | Web、小程序 | POST | `/v1/call/user/contacts/respond` | 必需：用户 JWT（user_jwt） |
| [修改设备联系人备注](#put-v1callusercontactsremark) | Web、小程序 | PUT | `/v1/call/user/contacts/remark` | 必需：用户 JWT（user_jwt） |
| [删除设备联系人](#delete-v1callusercontactsid) | Web、小程序 | DELETE | `/v1/call/user/contacts/:id` | 必需：用户 JWT（user_jwt） |

<a id="get-v1callusercontactsdevice_idxxx"></a>

#### 查询设备联系人

**接口**：`GET /v1/call/user/contacts?device_id=xxx`

**调用方**：Web、小程序。

查询当前账号有权访问的单台设备的联系人。共享访客可查看微信联系人的备注和不透明的设备联系人标识，微信 OpenID、AppID 和型号 ID 仅向所有者返回。

**查询参数**

| 参数 | 类型 | 必填 | 说明 |
|---|---|---|---|
| `device_id` | string | 是 | 当前账号绑定或获分享的设备 ID |

**请求体**：无。

**成功响应**：

```jsonc
{
  "code": 200, // 业务码：本接口成功为 200
  "msg": "ok", // 结果说明，业务判断使用 code
  "data": { // 业务数据
    "contacts": [ // 指定设备的联系人对象数组；没有联系人时为 []
      {
        "id": 12, // 对应数据表的数字主键：device 来自 call_contact，voip 来自 voip_device_auth
        "device_id": "TIRZ00000002",
        "device_name": "门口设备", // 可见设备名称，可为空
        "type": "device", // device 或 voip
        "remark": "门铃", // device 为指定设备对该联系人的备注；voip 为当前设备对该 wx_open_id + wx_app_id 的独立备注
        "source": "manual", // manual、auto 或 voip
        "online": true // 对方设备当前是否在线
      },
      {
        "id": 3, // 对应数据表的数字主键：device 来自 call_contact，voip 来自 voip_device_auth
        "device_id": "<实际返回的 device_id>", // device 联系人为对方设备 ID；voip 联系人为 wx_open_id
        "type": "voip", // device 或 voip
        "source": "voip", // manual、auto 或 voip
        "remark": "妈妈", // device 为指定设备对该联系人的备注；voip 为当前设备对该 wx_open_id + wx_app_id 的独立备注
        "wx_open_id": "<实际返回的 wx_open_id>", // 微信用户 OpenID；与该项的 device_id 相同
        "wx_app_id": "<实际返回的 wx_app_id>", // 授权所属的微信小程序 AppID
        "wx_model_id": "<实际返回的 wx_model_id>" // 授权对应的微信设备型号 ID
      }
    ]
  }
}
```

| 字段 | 适用 type | 说明 |
|------|:--:|------|
| data.contacts | — | 指定设备的联系人对象数组；没有联系人时为 `[]` |
| data.contacts[].id | 全部 | 对应数据表的数字主键：device 来自 `call_contact`，voip 来自 `voip_device_auth` |
| data.contacts[].device_id | 全部 | device 联系人为对方设备 ID；voip 联系人对所有者返回 `wx_open_id`，对访客返回不透明的联系人标识 |
| data.contacts[].type | 全部 | `device` 或 `voip` |
| data.contacts[].remark | 全部 | device 为指定设备对该联系人的备注；voip 为当前设备对该 `wx_open_id + wx_app_id` 的独立备注 |
| data.contacts[].source | 全部 | `manual`、`auto` 或 `voip` |
| data.contacts[].online | 仅 device | 对方设备当前是否在线 |
| data.contacts[].wx_open_id | voip 的所有者 | 微信用户 OpenID；与该项的 `device_id` 相同 |
| data.contacts[].wx_app_id | voip 的所有者 | 授权所属的微信小程序 AppID |
| data.contacts[].wx_model_id | voip 的所有者 | 授权对应的微信设备型号 ID |

**错误码**：`40000`（缺少 `device_id`）、`40300`（设备不属于当前用户）。

用户端设备联系人条目还包含 `device_name`（string，可为空）。名称只来自当前用户所拥有设备的有效联系人关系；界面按备注、设备名称、设备 ID 回退。设备端沿用 `remark` 显示自定义备注或对方当前设备名称，两者均为空时由设备显示 ID。用户端 `remark` 仍为独立备注，可清空以恢复跟随设备名称。

<a id="get-v1callusercontactspending"></a>

#### 查询账号待审批申请

**接口**：`GET /v1/call/user/contacts/pending`

**调用方**：Web、小程序。

查询当前用户名下所有设备可以审批的联系人申请。

**成功响应**：

```jsonc
{
  "code": 200, // 业务码：本接口成功为 200
  "msg": "ok", // 结果说明，业务判断使用 code
  "data": { // 业务数据
    "pending": [ // 当前用户可审批的申请；没有待审批申请时为 []
      {
        "id": 12, // call_contact 表主键；审批时作为 POST /v1/call/user/contacts/respond 的 id
        "type": "device", // 联系人类型；申请流程只适用于设备联系人，因此固定为 device
        "initiator_device": "TIRZ00000001", // 发起申请的设备 ID
        "target_device": "TIRZ00000002", // 当前用户负责审批的接收设备 ID
        "created_at": "2026-07-22T14:00:00+08:00" // 申请创建时间，RFC 3339 格式
      }
    ]
  }
}
```

| 字段 | 类型 | 说明 |
|------|------|------|
| data.pending | object[] | 当前用户可审批的申请；没有待审批申请时为 `[]` |
| data.pending[].id | integer | `call_contact` 表主键；审批时作为 `POST /v1/call/user/contacts/respond` 的 `id` |
| data.pending[].type | string | 联系人类型；申请流程只适用于设备联系人，因此固定为 `device` |
| data.pending[].initiator_device | string | 发起申请的设备 ID |
| data.pending[].target_device | string | 当前用户负责审批的接收设备 ID |
| data.pending[].created_at | string | 申请创建时间，RFC 3339 格式 |

**请求参数**：无。

<a id="post-v1callusercontactsrequest"></a>

#### 为设备申请联系人

**接口**：`POST /v1/call/user/contacts/request`

**调用方**：Web、小程序。

**鉴权**：用户 JWT。

**请求体**

| 参数 | 类型 | 必填 | 说明 |
|---|---|---|---|
| `device_id` | string | 是 | 本账号的发起设备 ID |
| `target_device_id` | string | 是 | 对端设备 ID，不可与本方相同 |

**请求示例**

```jsonc
{
  "device_id": "TIRZ00000001", // 必填，本账号的发起设备 ID
  "target_device_id": "TIRZ00000002" // 必填，对端设备 ID，不可与本方相同
}
```

**成功响应示例**（HTTP 200）

```jsonc
{
  "code": 200, // 业务码：本接口成功为 200
  "msg": "ok", // 结果说明，业务判断使用 code
  "data": { // 业务数据
    "status": "pending", // 状态，枚举与含义见本接口字段表
    "source": "manual" // 联系人来源：manual 跨账号申请，auto 同账号自动关联
  }
}
```

**成功响应**：HTTP 200，`code=200`、`msg=ok`。`data.status`（string）为 pending 或 accepted；`data.source`（string）为 manual 或 auto。同账号设备直接 accepted/auto。

**错误码**：JWT 失败为 HTTP 401 + `401`；业务错误为 HTTP 200。`40000` 参数错误、`40300` 无权操作、`40400` 联系人或设备不存在、`50000` 内部错误。已存在联系人或申请分别返回 `40206`、`40207`，数量达到上限返回 `40209`。

---

<a id="post-v1callusercontactsrespond"></a>

#### 审批设备联系人申请

**接口**：`POST /v1/call/user/contacts/respond`

**调用方**：Web、小程序。

**鉴权**：用户 JWT。

**请求体**

| 参数 | 类型 | 必填 | 说明 |
|---|---|---|---|
| `id` | integer | 是 | 待审批联系人记录 ID |
| `action` | string | 是 | accept 或 reject |

**请求示例**

```jsonc
{
  "id": 12, // 必填，待审批联系人记录 ID
  "action": "accept" // 必填，accept 或 reject
}
```

**成功响应示例**（HTTP 200）

```jsonc
{
  "code": 200, // 业务码：本接口成功为 200
  "msg": "ok", // 结果说明，业务判断使用 code
  "data": { // 业务数据
    "status": "accepted" // 状态，枚举与含义见本接口字段表
  }
}
```

**成功响应**：HTTP 200，`code=200`、`msg=ok`。`data.status`（string）为 accepted 或 rejected。只能由申请接收方所属账号审批。

**错误码**：JWT 失败为 HTTP 401 + `401`；业务错误为 HTTP 200。`40000` 参数错误、`40300` 无权操作、`40205` 申请不存在或非法响应、`40209` 申请方或接收方联系人数量已达上限、`50000` 内部错误。

---

<a id="put-v1callusercontactsremark"></a>

#### 修改设备联系人备注

**接口**：`PUT /v1/call/user/contacts/remark`

**调用方**：Web、小程序。

**鉴权**：用户 JWT。共享访客仅可修改共享设备现有设备联系人的备注。微信联系人备注仅设备所有者可修改。

**请求体**

| 参数 | 类型 | 必填 | 说明 |
|---|---|---|---|
| `device_id` | string | 是 | 当前账号绑定或获分享的设备 ID |
| `peer_id` | string | 是 | 对端设备 ID 或微信 OpenID |
| `remark` | string | 否 | 最多 64 个 Unicode 字符；空字符串清除备注 |

**请求示例**

```jsonc
{
  "device_id": "TIRZ00000001", // 必填，当前账号绑定或获分享的设备 ID
  "peer_id": "TIRZ00000002", // 必填，对端设备 ID 或微信 OpenID
  "remark": "门铃" // 可选，最多 64 个 Unicode 字符；空字符串清除备注
}
```

**成功响应示例**（HTTP 200）

```jsonc
{
  "code": 200, // 业务码：本接口成功为 200
  "msg": "ok" // 结果说明，业务判断使用 code
}
```

**成功响应**：HTTP 200，`code=200`、`msg=ok`。无 `data` 字段。VoIP 备注只更新请求中 `device_id` 对应设备的授权联系人，并仅通知该设备刷新；其他设备的备注保持不变。

**错误码**：JWT 失败为 HTTP 401 + `401`；业务错误为 HTTP 200。`40000` 参数错误、`40300` 无权操作、`40205` 申请不存在或非法响应、`40209` 申请方或接收方联系人数量已达上限、`50000` 内部错误。

---

<a id="delete-v1callusercontactsid"></a>

#### 删除设备联系人

**接口**：`DELETE /v1/call/user/contacts/:id`

**调用方**：Web、小程序。

**鉴权**：用户 JWT。

**路径参数**

| 参数 | 类型 | 必填 | 说明 |
|---|---|---|---|
| `id` | integer | 是 | 路径参数，manual 联系人的正整数记录 ID |

**请求体**：无。

**成功响应示例**（HTTP 200）

```jsonc
{
  "code": 200, // 业务码：本接口成功为 200
  "msg": "ok" // 结果说明，业务判断使用 code
}
```

**成功响应**：HTTP 200，`code=200`、`msg=ok`。无 `data` 字段。删除双向生效：双方互相从联系人列表移除，恢复需要重新申请并同意。auto 联系人不能删除，VoIP 联系人通过取消授权移除。

**错误码**：JWT 失败为 HTTP 401 + `401`；业务错误为 HTTP 200。`40000` 参数错误、`40300` 无权操作、`40205` 申请不存在或非法响应、`40209` 申请方或接收方联系人数量已达上限、`50000` 内部错误。受保护联系人返回 `40211`。

---

### 内部服务接口

仅供服务间调用，使用 `X-Internal-Key`，不对公网开放。

**接口列表**

| 接口名称 | 调用方 | 方法 | 路径 | 鉴权要求与方式 |
|---|---|---|---|---|
| [清理设备业务关联（内部）](#post-v1callinternalunbind) | 内部服务 | POST | `/v1/call/internal/unbind` | 必需：内部密钥（X-Internal-Key） |

<a id="post-v1callinternalunbind"></a>

#### 清理设备业务关联（内部）

**接口**：`POST /v1/call/internal/unbind`

**调用方**：内部服务。

服务间调用：设备解绑时永久删除所有涉及该设备的 `call_contact` 记录（包括待审批、已拒绝和已软删除记录），释放房间，并向原有未删除联系人的对端发送 `callers_update`。设备重新绑定后，迟到的清理保留当前房间和联系人。

**鉴权**： `X-Internal-Key` 请求头，值需匹配配置 `internal.key`

**请求体**：

```jsonc
{
  "device_id": "TIRZ00000001" // 必填，需要清理业务关联的设备 ID
}
```



**成功响应**:

```jsonc
{
  "code": 200, // 业务码：本接口成功为 200
  "msg": "ok" // 结果说明，业务判断使用 code
}
```



**错误码**： `40301`（key 不匹配或未配置）、`40000`（缺 device_id）；错误仍使用 HTTP 200。

**请求体字段**

| 字段 | 类型 | 必填 | 说明 |
|---|---|---|---|
| `device_id` | string | 是 | 需要清理业务关联的设备 ID |

---

## 多人对讲（call-server）

操作流程和设备信令见[设备多人对讲](device-room.md)。下列 JSON 接口均禁止缓存，请求体上限为 4096 字节。

每台设备同一时间只能加入一个多人对讲房间。设备已有房间关系时，创建新房间或加入其他房间会被拒绝；客户端须先调用退出接口，再创建或加入。

**公共请求头**

| 请求头 | 类型 | 必填条件与说明 |
|---|---|---|
| `Authorization` | string | JSON 接口必填，`Bearer <JWT>`；Web 接口用用户 JWT，设备接口用正式设备 JWT |
| `Content-Type` | string | POST 必填，`application/json` |

### Web 端接口

用于用户在 Web 页面查询和管理自己绑定设备的房间。JSON 接口使用 `Authorization: Bearer <user_jwt>`；对讲页面本身无需鉴权。

**接口列表**

| 接口名称 | 调用方 | 方法 | 路径 | 鉴权要求与方式 |
|---|---|---|---|---|
| [打开多人对讲页面](#get-v1callroompage) | Web | GET | `/v1/call/group/page` | 页面无需鉴权；页面操作需用户 JWT |
| [查询设备的多人对讲房间](#get-v1callroomwebdevicedevice_id) | Web、小程序 | GET | `/v1/call/group/web/device/:device_id` | 必需：用户 JWT（user_jwt） |
| [为设备创建多人对讲房间](#post-v1callroomwebdevicedevice_idcreate) | Web、小程序 | POST | `/v1/call/group/web/device/:device_id/create` | 必需：用户 JWT（user_jwt） |
| [安排设备加入多人对讲](#post-v1callroomwebdevicedevice_idjoin) | Web、小程序 | POST | `/v1/call/group/web/device/:device_id/join` | 必需：用户 JWT（user_jwt） |
| [安排设备退出多人对讲](#post-v1callroomwebdevicedevice_idleave) | Web、小程序 | POST | `/v1/call/group/web/device/:device_id/leave` | 必需：用户 JWT（user_jwt） |

<a id="get-v1callroompage"></a>

#### 打开多人对讲页面

**接口**：`GET /v1/call/group/page`

**调用方**：Web。

多人对讲 H5 页面由 user-server 的 `/room` 提供。此兼容入口返回 HTTP 302，跳转到同源 `/room` 并保留查询参数。页面本身无需鉴权，页面查询和操作仍需用户 JWT。

| 查询参数 | 类型 | 必填 | 说明 |
|---|---|---|---|
| `device_id` | string | 页面操作需要 | 当前账号绑定的设备 ID |

**返回**：HTTP 302，`Location: /room?device_id=xxx`（查询参数随请求保留），无 JSON 返回字段。

<a id="get-v1callroomwebdevicedevice_id"></a>

#### 查询设备的多人对讲房间

**接口**：`GET /v1/call/group/web/device/:device_id`

**调用方**：Web、小程序。

**鉴权**：用户 JWT，可操作自己绑定或已获共享访问的设备。

| 路径参数 | 类型 | 必填 | 说明 |
|---|---|---|---|
| `device_id` | string | 是 | 当前账号绑定或已获共享访问的设备 ID |

**查询参数**：无。

**请求体**：无。

**成功响应**：HTTP 200，`code=200`、`msg=ok`，`data` 的全部字段见[房间关系返回字段](#房间关系返回字段)。

**失败响应**：见[多人对讲错误处理](#多人对讲错误处理)，客户端按数值 `code` 判断。

<a id="post-v1callroomwebdevicedevice_idcreate"></a>

#### 为设备创建多人对讲房间

**接口**：`POST /v1/call/group/web/device/:device_id/create`

**调用方**：Web、小程序。

**鉴权**：用户 JWT，可操作自己绑定或已获共享访问的设备。

| 路径参数 | 类型 | 必填 | 说明 |
|---|---|---|---|
| `device_id` | string | 是 | 当前账号绑定或已获共享访问的设备 ID |

**查询参数**：无。

**请求体**

| 字段 | 类型 | 必填 | 说明 |
|---|---|---|---|
| `password` | string | 否 | 空字符串或省略表示无密码；设置时为四位 ASCII 数字 |

没有密码时也需发送 `{}`。创建成功后保存设备的加入关系。

设备已有房间关系时返回 `40923`，须先退出当前房间。

**请求示例**

```jsonc
{
  "password": "1234" // 可选，空字符串或省略表示无密码；设置时为四位 ASCII 数字
}
```

**成功响应**：HTTP 200，`code=200`、`msg=ok`，`data` 的全部字段见[房间关系返回字段](#房间关系返回字段)。变更接口成功表示关系已保存，设备连接结果需再次查询。

**失败响应**：见[多人对讲错误处理](#多人对讲错误处理)，客户端按数值 `code` 判断。

<a id="post-v1callroomwebdevicedevice_idjoin"></a>

#### 安排设备加入多人对讲

**接口**：`POST /v1/call/group/web/device/:device_id/join`

**调用方**：Web、小程序。

**鉴权**：用户 JWT，可操作自己绑定或已获共享访问的设备。

| 路径参数 | 类型 | 必填 | 说明 |
|---|---|---|---|
| `device_id` | string | 是 | 当前账号绑定或已获共享访问的设备 ID |

**查询参数**：无。

**请求体**

| 字段 | 类型 | 必填 | 说明 |
|---|---|---|---|
| `room_code` | string | 是 | 六位 ASCII 数字房间号，保留前导零 |
| `password` | string | 有密码时 | 四位数字密码，无密码房间可省略 |

重复加入当前房间直接返回已有关系；设备已在其他房间时返回 `40923`，须先退出当前房间。

**请求示例**

```jsonc
{
  "room_code": "001234", // 必填，六位 ASCII 数字房间号，保留前导零
  "password": "1234" // 有密码时时提供，四位数字密码，无密码房间可省略
}
```

**成功响应**：HTTP 200，`code=200`、`msg=ok`，`data` 的全部字段见[房间关系返回字段](#房间关系返回字段)。变更接口成功表示关系已保存，设备连接结果需再次查询。

**失败响应**：见[多人对讲错误处理](#多人对讲错误处理)，客户端按数值 `code` 判断。

<a id="post-v1callroomwebdevicedevice_idleave"></a>

#### 安排设备退出多人对讲

**接口**：`POST /v1/call/group/web/device/:device_id/leave`

**调用方**：Web、小程序。

**鉴权**：用户 JWT，可操作自己绑定或已获共享访问的设备。

| 路径参数 | 类型 | 必填 | 说明 |
|---|---|---|---|
| `device_id` | string | 是 | 当前账号绑定或已获共享访问的设备 ID |

**查询参数**：无。

**请求体**

| 字段 | 类型 | 必填 | 说明 |
|---|---|---|---|
| `room_id` | string | 否 | 原始房间 ID；省略或空字符串时不校验 |
| `assignment_version` | integer | 否 | 当前关系版本；省略或 0 时不校验，非零须与当前版本一致 |

发送 `{}` 表示退出当前房间；携带校验字段可避免误退出已切换的房间。

设备当前没有房间关系时直接返回成功，关系版本保持不变。

**请求示例**

```jsonc
{
  "room_id": "group_room_78c2cdf66ee1283cb84fcb15444fdf68", // 可选，原始房间 ID；省略或空字符串时不校验
  "assignment_version": 3 // 可选，当前关系版本；省略或 0 时不校验，非零须与当前版本一致
}
```

**成功响应**：HTTP 200，`code=200`、`msg=ok`，`data` 的全部字段见[房间关系返回字段](#房间关系返回字段)。变更接口成功表示关系已保存，设备连接结果需再次查询。

**失败响应**：见[多人对讲错误处理](#多人对讲错误处理)，客户端按数值 `code` 判断。

### 设备端接口

用于设备查询本机房间、加入或退出房间、领取连接凭证和上报状态。使用 `Authorization: Bearer <mqtt_token>`（正式设备 JWT），设备身份由 token 确定，不能使用用户 JWT 或临时设备 token。

**接口列表**

| 接口名称 | 调用方 | 方法 | 路径 | 鉴权要求与方式 |
|---|---|---|---|---|
| [查询本机多人对讲房间](#get-v1callroomdeviceassignment) | 设备 | GET | `/v1/call/group/device/assignment` | 必需：正式设备 JWT（mqtt_token） |
| [本机创建多人对讲房间](#post-v1callroomdevicecreate) | 设备 | POST | `/v1/call/group/device/create` | 必需：正式设备 JWT（mqtt_token） |
| [本机加入多人对讲房间](#post-v1callroomdevicejoin) | 设备 | POST | `/v1/call/group/device/join` | 必需：正式设备 JWT（mqtt_token） |
| [本机退出多人对讲房间](#post-v1callroomdeviceleave) | 设备 | POST | `/v1/call/group/device/leave` | 必需：正式设备 JWT（mqtt_token） |
| [领取多人对讲连接凭证](#post-v1callroomdeviceconnect-token) | 设备 | POST | `/v1/call/group/device/connect-token` | 必需：正式设备 JWT（mqtt_token） |
| [上报多人对讲状态和续租](#post-v1callroomdevicepresence) | 设备 | POST | `/v1/call/group/device/presence` | 必需：正式设备 JWT（mqtt_token） |

<a id="get-v1callroomdeviceassignment"></a>

#### 查询本机多人对讲房间

**接口**：`GET /v1/call/group/device/assignment`

**调用方**：设备。

**鉴权**：正式设备 JWT，设备身份取自 token。

**查询参数**：无。

**请求体**：无。

**成功响应**：HTTP 200，`code=200`、`msg=ok`，`data` 的全部字段见[房间关系返回字段](#房间关系返回字段)。

**失败响应**：见[多人对讲错误处理](#多人对讲错误处理)，客户端按数值 `code` 判断。

<a id="post-v1callroomdevicecreate"></a>

#### 本机创建多人对讲房间

**接口**：`POST /v1/call/group/device/create`

**调用方**：设备。

**鉴权**：正式设备 JWT，设备身份取自 token。

**查询参数**：无。

**请求体**

| 字段 | 类型 | 必填 | 说明 |
|---|---|---|---|
| `password` | string | 否 | 空字符串或省略表示无密码；设置时为四位 ASCII 数字 |

没有密码时也需发送 `{}`。创建成功后保存设备的加入关系。

设备已有房间关系时返回 `40923`，须先退出当前房间。

**请求示例**

```jsonc
{
  "password": "1234" // 可选，空字符串或省略表示无密码；设置时为四位 ASCII 数字
}
```

**成功响应**：HTTP 200，`code=200`、`msg=ok`，`data` 的全部字段见[房间关系返回字段](#房间关系返回字段)。变更接口成功表示关系已保存，设备连接结果需再次查询。

**失败响应**：见[多人对讲错误处理](#多人对讲错误处理)，客户端按数值 `code` 判断。

<a id="post-v1callroomdevicejoin"></a>

#### 本机加入多人对讲房间

**接口**：`POST /v1/call/group/device/join`

**调用方**：设备。

**鉴权**：正式设备 JWT，设备身份取自 token。

**查询参数**：无。

**请求体**

| 字段 | 类型 | 必填 | 说明 |
|---|---|---|---|
| `room_code` | string | 是 | 六位 ASCII 数字房间号，保留前导零 |
| `password` | string | 有密码时 | 四位数字密码，无密码房间可省略 |

重复加入当前房间直接返回已有关系；设备已在其他房间时返回 `40923`，须先退出当前房间。

**请求示例**

```jsonc
{
  "room_code": "001234", // 必填，六位 ASCII 数字房间号，保留前导零
  "password": "1234" // 有密码时时提供，四位数字密码，无密码房间可省略
}
```

**成功响应**：HTTP 200，`code=200`、`msg=ok`，`data` 的全部字段见[房间关系返回字段](#房间关系返回字段)。变更接口成功表示关系已保存，设备连接结果需再次查询。

**失败响应**：见[多人对讲错误处理](#多人对讲错误处理)，客户端按数值 `code` 判断。

<a id="post-v1callroomdeviceleave"></a>

#### 本机退出多人对讲房间

**接口**：`POST /v1/call/group/device/leave`

**调用方**：设备。

**鉴权**：正式设备 JWT，设备身份取自 token。

**查询参数**：无。

**请求体**

| 字段 | 类型 | 必填 | 说明 |
|---|---|---|---|
| `room_id` | string | 否 | 原始房间 ID；省略或空字符串时不校验 |
| `assignment_version` | integer | 否 | 当前关系版本；省略或 0 时不校验，非零须与当前版本一致 |

发送 `{}` 表示退出当前房间；携带校验字段可避免误退出已切换的房间。

设备当前没有房间关系时直接返回成功，关系版本保持不变。

**请求示例**

```jsonc
{
  "room_id": "group_room_78c2cdf66ee1283cb84fcb15444fdf68", // 可选，原始房间 ID；省略或空字符串时不校验
  "assignment_version": 3 // 可选，当前关系版本；省略或 0 时不校验，非零须与当前版本一致
}
```

**成功响应**：HTTP 200，`code=200`、`msg=ok`，`data` 的全部字段见[房间关系返回字段](#房间关系返回字段)。变更接口成功表示关系已保存，设备连接结果需再次查询。

**失败响应**：见[多人对讲错误处理](#多人对讲错误处理)，客户端按数值 `code` 判断。

<a id="post-v1callroomdeviceconnect-token"></a>

#### 领取多人对讲连接凭证

**接口**：`POST /v1/call/group/device/connect-token`

**调用方**：设备。

**鉴权**：正式设备 JWT，设备身份取自 token。

**查询参数**：无。

**请求体**（以下字段全部必填）

| 字段 | 类型 | 说明 |
|---|---|---|
| `room_id` | string | 原始业务房间 ID，长度 1–64 字节 |
| `assignment_version` | integer | 当前关系版本，大于 0 |
| `session_id` | string | 设备生成的会话 ID，长度 8–64 字节；每次重建连接使用新 ID |

**请求示例**

```jsonc
{
  "room_id": "group_room_78c2cdf66ee1283cb84fcb15444fdf68", // 原始业务房间 ID，长度 1–64 字节
  "assignment_version": 3, // 当前关系版本，大于 0
  "session_id": "<本次新生成的会话ID>" // 必填，本次新生成的会话 ID；保存并供 presence 复用
}
```

**成功响应示例**（HTTP 200）

```jsonc
{
  "code": 200, // 业务码：本接口成功为 200
  "msg": "ok", // 结果说明，业务判断使用 code
  "data": { // 业务数据
    "peer_id": "<TiRTC返回的完整连接目标>", // TiRTC 连接目标
    "token": "<本设备的TiRTC连接凭证>", // 连接凭证，只供当前设备使用
    "heartbeat_seconds": 15, // 状态上报间隔，单位秒
    "lease_seconds": 45, // 连接租约时长，单位秒
    "expires_at": 1900000000 // 上游提供时返回的凭证到期时间
  }
}
```

**成功响应**：HTTP 200，`code=200`、`msg=ok`，`data` 为以下对象。

| 返回字段 | 类型 | 返回条件与说明 |
|---|---|---|
| `data.peer_id` | string | TiRTC 连接目标 |
| `data.token` | string | 连接凭证，只供当前设备使用 |
| `data.heartbeat_seconds` | integer | 状态上报间隔，单位秒 |
| `data.lease_seconds` | integer | 连接租约时长，单位秒 |
| `data.expires_at` | integer | 上游提供时返回的凭证到期时间 |

领取凭证会预占容量，尚不计入在线人数。使用凭证连接 TiRTC 并完成 `join_room` 后，再上报 `joined`。

**失败响应**：见[多人对讲错误处理](#多人对讲错误处理)，客户端按数值 `code` 判断。

<a id="post-v1callroomdevicepresence"></a>

#### 上报多人对讲状态和续租

**接口**：`POST /v1/call/group/device/presence`

**调用方**：设备。

**鉴权**：正式设备 JWT，设备身份取自 token。

**查询参数**：无。

**请求体**（以下字段全部必填）

| 字段 | 类型 | 说明 |
|---|---|---|
| `room_id` | string | 原始业务房间 ID，长度 1–64 字节 |
| `assignment_version` | integer | 当前关系版本，大于 0 |
| `session_id` | string | 设备生成的会话 ID，长度 8–64 字节；每次重建连接使用新 ID |
| `state` | string | connecting、joined、suspended、left 或 connect_failed |

**请求示例**

```jsonc
{
  "room_id": "group_room_78c2cdf66ee1283cb84fcb15444fdf68", // 多人对讲房间 ID，后续连接和上报时原样传递；不是六位 room_code 或一对一通话 ID
  "assignment_version": 3, // 房间关系版本，连接和上报时携带查询到的版本
  "session_id": "<领取凭证时使用的会话ID>", // 必填，当前 connect-token 使用的同一 session_id
  "state": "joined" // 必填，connecting/joined/suspended/left/connect_failed；加入成功后才报 joined
}
```

**成功响应**：HTTP 200，

```jsonc
{
  "code": 200, // 业务码：本接口成功为 200
  "msg": "ok", // 结果说明，业务判断使用 code
  "data": null // 此接口成功时固定为 null
}
```

按凭证返回的 `heartbeat_seconds` 周期上报。`joined` 确认加入并续租；`connecting` 报告连接中状态但不延长租约；`suspended`、`left`、`connect_failed` 释放当前连接。上报 `left` 不删除房间关系，持久退出须调用 `leave`。

**失败响应**：见[多人对讲错误处理](#多人对讲错误处理)，客户端按数值 `code` 判断。

### 房间关系返回字段

查询和变更成功返回 HTTP 200：

```jsonc
{
  "code": 200, // 业务码：本接口成功为 200
  "msg": "ok", // 结果说明，业务判断使用 code
  "data": { // 业务数据
    "device_id": "device-1", // 当前设备 ID
    "room_id": "group_room_78c2cdf66ee1283cb84fcb15444fdf68", // 多人对讲房间 ID，后续连接和上报时原样传递；不是六位 room_code 或一对一通话 ID
    "room_code": "001234", // 六位数字房间号，按字符串处理并保留前导零
    "desired_state": "joined", // 设备应保持的房间关系
    "assignment_version": 3, // 房间关系版本，连接和上报时携带查询到的版本
    "state": "assigned", // 设备在房间中的执行状态
    "password_set": true, // 房间是否设置密码，不返回密码本身
    "online_count": 0, // 房间中租约有效且已报告加入成功的设备数
    "online": false // 当前设备是否在线，不等同于已加入房间
  }
}
```

| 字段 | 类型 | 含义 |
|---|---|---|
| `device_id` | string | 当前设备 ID |
| `room_id` | string | 多人对讲房间 ID，后续连接和上报时原样传递；不是六位 `room_code` 或一对一通话 ID |
| `room_code` | string | 六位数字房间号，按字符串处理并保留前导零 |
| `desired_state` | string | 设备应保持的房间关系 |
| `assignment_version` | integer | 房间关系版本，连接和上报时携带查询到的版本 |
| `state` | string | 设备在房间中的执行状态 |
| `password_set` | boolean | 房间是否设置密码，不返回密码本身 |
| `online_count` | integer | 房间中租约有效且已报告加入成功的设备数 |
| `online` | boolean | 当前设备是否在线，不等同于已加入房间 |

尚无房间关系时，`room_id`、`room_code`、`desired_state` 和 `state` 可为空字符串，`assignment_version` 为 0。`desired_state` 有关系时为 `joined` 或 `left`。变更成功表示关系已保存，设备实际执行结果以之后的查询为准。

| `state` | 含义 |
|---|---|
| `assigned` | 已保存加入关系，等待设备处理 |
| `waiting_device` | 设备离线，等待上线 |
| `connecting` | 设备正在连接房间 |
| `joined` | 设备已加入房间 |
| `suspended` | 对讲暂停 |
| `connect_failed` | 连接失败或租约失效 |
| `left` | 已退出 |
| `room_closed` | 房间已关闭 |

连接预占计入房间容量，但不计入 `online_count`。

`online` 和 `online_count` 的实时值来自查询接口。create、join、leave 返回保存的关系快照，不能用其中的在线字段判断当前连接；需要时再调用查询接口。

### 多人对讲错误处理

| 业务码 | 含义与处理 |
|---|---|
| 40000 | 参数不合法，检查六位数字房间号、可选四位数字密码及会话标识 |
| 40300 | 当前账号无设备权限或设备未绑定，刷新绑定状态 |
| 40320 | 房间密码错误，重新输入 |
| 40400 | 房间不存在或已关闭，重新同步 |
| 40920 | 房间容量已满，稍后重试 |
| 40921 | 关系版本或连接代次过期，读取最新关系 |
| 40923 | 设备已在其他多人对讲房间，先退出当前房间再创建或加入 |
| 42900 | 请求过频，退避重试 |
| 42920 | 同一设备连续五次密码错误，十分钟后重试 |
| 50200 | 连接凭证服务不可用，退避重试 |
| 50000 | 服务端内部错误，稍后重试 |

业务错误使用 HTTP 200 和数值 `code`；鉴权失败遵循 call-server 现有 JWT 中间件约定。客户端按 `code` 判断，不按 `msg` 文本分支。接口不会向 H5 返回密码、密码校验值或设备连接凭证。

## 错误码汇总

同一个业务码在不同服务中可能具有不同 HTTP 状态或语义，客户端应先按服务和接口判断，
不要只建立一张跨服务的全局映射。下表列出各服务实际使用的返回码；
单个接口只会返回其接口章节列出的子集。

### AI 识别与提醒专用错误

| code | HTTP | 含义 |
|---|---|---|
| 41000 | 410 | [订阅会话、提醒或来源事件](#小程序设备提醒)已过期 |
| 41500 | 415 | 识别服务不支持该媒体格式 |
| 42200 | 422 | 媒体损坏或无法解码 |
| 42921 | 429 | [登记来源事件](#push-post-internal-events)时通知队列已满，跳过投递 |
| 50300 | 503 | [识别服务](#识别接口错误与恢复)未就绪、模型未配置、媒体处理暂不可用、所需私有对象存储未启用或历史媒体签名时存储范围不匹配。[小程序设备提醒](#小程序设备提醒)登记来源事件时初始策略尚未加载，或创建订阅会话时渠道未就绪、微信登录换取身份失败 |

### device-server / user-server / ai-server（HTTP 状态型响应）

| code | HTTP | 说明 |
|------|------|------|
| 200 | 200 | 成功 |
| 4002 | 400 | 验证码无效或已过期（含输错验证码、码不存在） |
| 4003 | 422 | 设备配额已用完 |
| 4040 | 404 | 设备不存在或不属于当前用户 |
| 4090 | 409 | 账号已注册 |
| 4091 | 401 | 帐号不存在或密码错误 |
| 4092 | 404 | 找回验证码有效，但帐号尚未注册 |
| 4093 | 403 | 密码正确，但帐号已停用 |
| 40000 | 400 | 请求参数错误（JSON 解析失败、必填字段缺失，或 AI 云服务拒绝提交的参数等） |
| 40012 | 400 | 人机验证失败 |
| 40013 | 400/404 | 用户注册验证码无效时为 HTTP 400；设备 TTS 验证码无效时为 HTTP 404 |
| 40014 | 400 | 手机号格式不符合大陆移动号码要求，其他地区使用邮箱 |
| 40015 | 400 | 英语注册须使用邮箱 |
| 401 | 401 | 未登录或 token 无效（缺少 Authorization 头 / JWT 无效 / 过期） |
| 40300 | 403 | 无权操作资源（rtc-token 的设备归属校验，以及 AI 角色、设备和资源归属校验） |
| 40301 | 403 | AI 内部服务凭证无效 |
| 40400 | 404 | 资源未找到（agent default role 未配置/未找到） |
| 40901 | 409 | 验证已在进行中 |
| 429 | 429 | 请求过频繁（device-server：L2 单 IP 新 MAC 过多 / L3 同 MAC 频率 / L4 全局上限；user-server：设备绑定失败次数过多，处于冷却期；ai-server：[获取 AI 对话凭证](#get-v1aitoken)时设备调用上游过于频繁） |
| 42900 | 429 | AI MCP、设备插件或知识库创建额度已用尽 |
| 50000 | 500 | 服务器内部错误 |
| 5001 | 504 | MQTT 下发 auth_grant 超时 |
| 50200 | 502 | AI 服务暂不可用（探鸽云 API 调用失败） |
| 503 | 503 | 当前接口依赖暂不可用，例如图形验证码服务或设备在线状态。具体原因见 `msg`。 |
| 6002 | 409 | [通知设备检查固件](#post-v1internalotanotifycheck)时设备离线 |
| 6002 | 503 | 设备离线（bind-by-id 无主设备无临时 MQTT 连接） |
| 6004 | 409 | 设备已被其他用户绑定 |
| 6006 | 410 | 设备已解绑，获取 AI 对话凭证时无绑定记录也返回此码 |
| 6008 | 401 | HMAC 签名校验失败、签名 Header 不完整、时间戳无效/偏差过大或 Nonce 重放；具体原因见 `msg` |
| 6010 | 400 | mac 为空 |
| 6011 | 403 | MAC 不符，疑似克隆 |
| 6012 | 503 | 设备池已耗尽 |
| 6013 | 403 | 签名 Report、Token 或绑定请求中的 MAC 与 device_id 已记录的 MAC 不一致 |
| 6014 | 400 | 未签名 Report 请求体包含非空 device_id |
| 6015 | 409 | 同 MAC 已绑定至本账号其它设备 |
| 6016 | 409 | 设备解绑清理中，等待清理完成后重试绑定 |

### voip-server

| code | HTTP | 说明 |
|------|------|------|
| 0 | 200 | 成功 |
| 401 | 401 | JWT 鉴权失败（中间件直接返回，不经 apiresp） |
| 40000 | 200 | 请求参数错误 |
| 40203 | 200 | 微信登录状态不存在、已过期或 OpenID 不匹配 |
| 40205 | 200 | 微信 VoIP 联系人或授权不存在/已失效 |
| 40300 | 200 | 无权访问指定设备或资源 |
| 40301 | 200 | 内部服务凭证无效 |
| 40400 | 200 | 资源未找到 |
| 40900 | 200 | 资源冲突 |
| 50000 | 200 | 内部服务器错误 |
| 50001 | 200 | 微信 App 配置错误 |
| 50002 | 200 | 微信 API 调用失败 |
| 6006 | 200 | 设备已解绑，需要重新绑定 |

### call-server

| code | HTTP | 说明 |
|------|------|------|
| 200 | 200 | 成功 |
| 401 | 401 | JWT 鉴权失败（中间件直接返回） |
| 40000 | 200 | 请求参数错误 |
| 40201 | 200 | 被叫全部离线 |
| 40202 | 200 | 主叫忙（已在其他房间中） |
| 40205 | 200 | 联系人不存在（或非已接受状态） |
| 40206 | 200 | 联系人已存在 |
| 40207 | 200 | 已有待处理的联系人申请 |
| 40209 | 200 | 联系人数量达上限 |
| 40210 | 200 | 房间已被抢接 |
| 40211 | 200 | 同账号自动联系人受保护，不允许删除 |
| 40300 | 200 | 无权操作指定房间、设备或联系人 |
| 40301 | 200 | 内部服务凭证无效 |
| 40400 | 200 | 房间/资源未找到 |
| 50000 | 200 | 内部服务器错误 |

### 微信通知回调 errcode

| errcode | 含义 |
|---------|------|
| 0 | 成功 |
| 2 | 意外的信令消息 |
| 3 | wx_app_id 未配置 |
| 4 | 意外的 action |
| 5 | 查询参数 signature 校验失败 |
| 9 | 请求体无效 |
| 10 | TiRTC/MQTT 处理失败，或同一房间的上一笔回调仍在处理中 |

## recognition-server：统一 AI 识别

服务发现可选字段 `recognition-srv` 提供独立识别服务根地址，HTTP 前缀 `/v1/recognition`。同一套接口承载环境声音检测（`audio_direct`）、AI 会议纪要（`audio_asr_llm`）与 AI 识图（`image_batch_llm`）。设备默认关闭识别。完整业务规则、留存策略、异步 MQTT 通知和错误约定见 [设备 AI 识别接入](device-recognition.md)。

| 接口 | 调用方 | 方法 | 路径 | 鉴权 |
|---|---|---|---|---|
| [读取识别配置](#recognition-config) | 设备 | GET | `/v1/recognition/config` | 正式设备 JWT |
| [设备能力与格式协商](#recognition-negotiate) | 设备 | POST | `/v1/recognition/device/negotiate` | 正式设备 JWT |
| [提交识别任务](#recognition-submit) | 设备 | POST | `/v1/recognition/requests` | 正式设备 JWT |
| [查询任务结果](#recognition-task) | 设备 | GET | `/v1/recognition/requests/:request_id` | 正式设备 JWT |
| [补查识别任务](#recognition-tasks) | 设备 | GET | `/v1/recognition/requests` | 正式设备 JWT |
| [设备分页拉取逐字稿](#recognition-device-segments) | 设备 | GET | `/v1/recognition/requests/:request_id/segments` | 正式设备 JWT |
| [下载合成语音](#recognition-audio) | 设备 | GET | `/v1/recognition/requests/:request_id/audio/:item_id` | 正式设备 JWT |
| [查询识别目录](#recognition-types) | 用户端 | GET | `/v1/recognition/types` | 用户 JWT |
| [批量读取识别开关](#recognition-cards) | Web、小程序 | POST | `/v1/recognition/devices/summaries` | 用户 JWT |
| [读取设备识别设置](#recognition-device-config) | 用户端 | GET | `/v1/recognition/devices/:device_id/config` | 用户 JWT |
| [保存设备识别设置](#recognition-device-save) | 用户端 | PUT | `/v1/recognition/devices/:device_id/config` | 用户 JWT |
| [查询统一识别记录列表](#recognition-records) | 用户端 | GET | `/v1/recognition/records` | 用户 JWT |
| [查询统一识别记录详情](#recognition-record-detail) | 用户端 | GET | `/v1/recognition/records/:public_id` | 用户 JWT |
| [用户分页拉取逐字稿](#recognition-record-segments) | 用户端 | GET | `/v1/recognition/records/:public_id/segments` | 用户 JWT |
| [获取私有媒体短期签名链接](#recognition-record-media-url) | 用户端 | GET | `/v1/recognition/records/:public_id/media/:media_id/url` | 用户 JWT |
| [导出会议纪要文档](#recognition-record-export) | 用户端 | GET | `/v1/recognition/records/:public_id/export` | 用户 JWT |


本节描述统一 AI 识别接口的请求、响应与 MQTT 通知协议。示例中的设备、类型和任务标识均为占位值。

### 接入约定

- 执行流水线为 `audio_direct`（环境声音检测）、`audio_asr_llm`（AI 会议纪要）与 `image_batch_llm`（单请求多图识图），均不接受实时流式输入。
- HTTP 根地址取服务发现的 `recognition-srv`，统一代理可使用站点根地址；不是 AI 通话服务地址。
- 设备使用 `Authorization: Bearer <mqtt_token>`，用户页面使用用户 JWT；设备身份从令牌读取，上传不传 `device_id`。临时设备（`tmp_`）不能使用。
- JSON 成功响应统一为 `code/msg/data`。`code=200` 表示请求或通知正常，**不表示任务完成，也不表示没有异常**；报警判断看子项 `result.alarm`（音频流水线为布尔值；图片流水线为对象 `{level, type, reason, confidence}`）。
- 上传受理、单个任务查询和 MQTT 结果通知复用相同的任务对象：HTTP 放在 `data`，MQTT 放在 `payload.data`。任务内的多类型结果为 `results[]`，文字分析为 `results[].result`，语音状态及下载地址为 `results[].speech`，会议纪要阶段状态为 `results[].asr` 与 `results[].summary_stage`，AI 识图阶段状态为 `results[].vision_stage`。
- 客户端按数值 `code`、状态枚举处理业务，不比较 `msg`。忽略未知扩展字段。字段顺序无意义。
- 用户可以选择最多 8 个识别类型。`audio_direct` 一次选 N 个类型占用 N 次额度；`audio_asr_llm` 每次提交占用 1 次额度及对应实测录音秒数（受 `monthly_audio_seconds` 约束）；`image_batch_llm` 每次提交占用 1 次额度及实际图片张数（受 `monthly_image_limit` 约束）。分析/总结/识图 Token、TTS 字符、ASR 音频秒数与图片张数分别统计。
- HTTP 获取数据、签名链接与媒体均需鉴权；接口响应设置 `Cache-Control: no-store`。模型 Key、OSS 凭证和提示词不下发设备或用户接口。

<a id="recognition-config"></a>

### 读取识别配置

**接口**：`GET /v1/recognition/config`

**调用方**：设备。

无请求体。响应示例：

```json
{
  "code": 200,
  "msg": "ok",
  "data": {
    "policy": {
      "enabled": true,
      "allowed": true,
      "monthly_limit": 100,
      "revision": 3,
      "schemes": [
        {
          "scheme_id": "cry_detection",
          "scheme_version": 1
        }
      ]
    },
    "schemes": [
      {
        "scheme_id": "cry_detection",
        "scheme_version": 1,
        "revision": 1,
        "name": "哭声检测",
        "description": "检测录音中是否有婴儿哭声",
        "media_type": "audio",
        "model": "qwen3-omni-flash",
        "output_mode": "text_audio",
        "voice": "Cherry",
        "limits": {
          "max_file_bytes": 1048576,
          "max_audio_seconds": 15
        },
        "enabled": true
      }
    ],
    "usage": {
      "month": "2026-10",
      "used": 1,
      "input_tokens": 125,
      "output_tokens": 80,
      "unknown_calls": 0,
      "tts_characters": 24
    },
    "effective_enabled": true,
    "upload_limits": {
      "max_file_bytes": 1048576,
      "max_audio_seconds": 15
    }
  }
}
```

| 字段 | 含义及设备处理 |
|---|---|
| policy.enabled | 用户保存的开关，默认 false |
| policy.allowed | 后台是否允许该设备使用 |
| policy.monthly_limit | UTC 自然月次数上限，默认100，0禁止新任务 |
| policy.revision | 设备配置版本；上传使用此值作为 config_revision |
| policy.schemes | 设备接口仅返回选中的 `audio_direct` 类型标识和发布版本，数组顺序为执行顺序；`audio_asr_llm` 与 `image_batch_llm` 不进入此字段 |
| schemes | 设备接口仅返回选中的 `audio_direct` 类型公开详情（不含提示词，也不包含会议纪要与识图方案），确保响应体兼容老固件 2048 字节上限；model、voice 等字段当前也会返回，设备无需据此选模型 |
| effective_enabled | 综合开关、类型可用性、模型配置与剩余额度后的 `audio_direct` 有效状态；仅聚合声音检测类型，防止会议纪要与识图方案影响既有声音检测固件 |
| upload_limits | 所选 `audio_direct` 类型共同允许的最小大小和时长上限，仍受平台 5 MiB / 60 秒上限约束 |
| pipelines | 设备接口仅在选中 `audio_asr_llm` 或 `image_batch_llm` 时返回对应流水线的精简摘要（`effective_enabled` 与 `schemes`），不返回 `preferred`/`accepted`/`accepted_images`；完整格式与上限通过 `POST /v1/recognition/device/negotiate` 协商获取 |
| capabilities | 设备接口省略；用户端与管理后台接口返回设备最近一次通过 `/device/negotiate` 上报的识别流水线与音频/图片格式能力 |
| policy.monthly_audio_seconds | UTC 自然月会议录音时长上限（秒），默认 36000 |
| policy.monthly_image_limit | UTC 自然月识图张数上限，默认 300 |
| usage.used / usage.audio_seconds / usage.image_count | 已占用次数、会议录音累计秒数与识图累计张数，受理后的失败和结果未知任务仍计入 |
| usage.input_tokens / output_tokens | 已知分析/总结/识图 Token 累计，不包含未上报的用量 |
| usage.tts_characters / asr_calls / summary_calls / vision_calls | 已知语音合成字符累计、ASR 调用次数、总结调用次数与识图主调用次数 |
| usage.unknown_calls | 用量未获得或不完整的调用数；不应把未知用量视为0 |

`policy.revision`、类型的 `scheme_version` 和任务的 `status_revision` 是三个独立版本，不能互相替代。每次新上传前获取有效配置；超时重试原任务时保留原 request_id 和原 config_revision。

<a id="recognition-negotiate"></a>

### 设备能力与格式协商

**接口**：`POST /v1/recognition/device/negotiate`

**调用方**：设备。

请求体（`application/json`，拒绝未知字段）：

```json
{
  "pipelines": ["audio_asr_llm", "image_batch_llm"],
  "audio_formats": [
    { "codec": "opus", "container": "ogg", "sample_rate_hz": 16000, "channels": 1 },
    { "codec": "pcm_s16le", "container": "wav", "sample_rate_hz": 16000, "channels": 1 }
  ],
  "image_formats": [
    { "container": "jpeg" },
    { "container": "png" },
    { "container": "webp" }
  ]
}
```

服务端持久化设备能力至 `recognition_device.capabilities`，返回当前 `config_revision` 与各流水线的启用状态、已启用类型清单及协商后的首选/可接受格式与对应字节/张数上限：

```json
{
  "code": 200,
  "msg": "ok",
  "data": {
    "config_revision": 5,
    "pipelines": {
      "audio_asr_llm": {
        "effective_enabled": true,
        "schemes": [{ "scheme_id": "meeting_01", "scheme_version": 1, "name": "AI 会议纪要" }],
        "preferred": { "codec": "opus", "container": "ogg", "sample_rate_hz": 16000, "channels": 1, "max_file_bytes": 8388608 },
        "accepted": [
          { "codec": "opus", "container": "ogg", "sample_rate_hz": 16000, "channels": 1, "max_file_bytes": 8388608 },
          { "codec": "pcm_s16le", "container": "wav", "sample_rate_hz": 16000, "channels": 1, "max_file_bytes": 25165824 }
        ]
      },
      "image_batch_llm": {
        "effective_enabled": true,
        "schemes": [{ "scheme_id": "image-general", "scheme_version": 1, "name": "通用看图（默认）" }],
        "accepted_images": [
          { "container": "jpeg", "max_file_bytes": 4194304, "max_batch_files": 9, "max_batch_bytes": 25165824 },
          { "container": "png", "max_file_bytes": 4194304, "max_batch_files": 9, "max_batch_bytes": 25165824 },
          { "container": "webp", "max_file_bytes": 4194304, "max_batch_files": 9, "max_batch_bytes": 25165824 }
        ]
      }
    }
  }
}
```

<a id="recognition-submit"></a>

### 提交识别任务

**接口**：`POST /v1/recognition/requests`

**调用方**：设备。

Content-Type 为 `multipart/form-data`，不是 JSON，也不是把裸音频/图片直接作为整个 HTTP body。`media_type=image` 时走 `image_batch_llm`（多图批次识图）；`media_type=audio` 时省略 `scheme_id` 走 `audio_direct`（执行设备已选全部声音检测类型），显式传 `scheme_id` 走 `audio_asr_llm`（执行指定会议纪要类型）。

| 表单字段 | 类型 | 必填 | 说明 |
|---|---|---|---|
| request_id | string | 是 | 设备范围内唯一，1–64位字母、数字、下划线或连字符；超时后使用原编号查询/重试 |
| config_revision | integer | 是 | 最近读取的 `policy.revision`；不一致时拒绝新任务 |
| scheme_id | string | 会议纪要必填，识图可选 | 音频省略时路由至 `audio_direct`，传入 `audio_asr_llm` 类型 ID 时走 AI 会议纪要；图片传入目标 `image_batch_llm` 类型 ID，省略时选择设备绑定的首个启用识图方案 |
| media_type | string | 是 | `audio` 或 `image` |
| question | string | 否（仅图片） | 用户原话（最多 500 字符），用于 AI 识图自由问答；留空时按方案提示词分析 |
| trigger | string | 否（仅图片） | 触发方式：`manual`（默认）、`voice`、`scheduled`、`motion` |
| audio_format | string | 音频条件必填 | `audio_direct`：`pcm_s16le` 或 `wav`；`audio_asr_llm`：`opus` 或 `pcm_s16le` |
| container | string | 会议纪要必填 | `audio_asr_llm` 填 `ogg` 或 `wav` |
| sample_rate | integer | 音频条件必填 | `audio_direct` PCM 必填 8000–48000 Hz；`audio_asr_llm` 填 `16000` |
| channels | integer | 音频条件必填 | `audio_direct` PCM 必填 `1` 或 `2`；`audio_asr_llm` 填 `1` |
| files | binary file | 是 | 音频须为恰好一个文件（`audio_direct` ≤ 5 MiB 且 1–60 秒；`audio_asr_llm` ≤ 24 MiB）；图片允许 1–16 个同名 `files` 分段（受方案 `max_batch_files`、单图 ≤ 10 MiB、整批 ≤ 24 MiB、完整请求体 ≤ 25 MiB 约束，按出现顺序编号 `seq=1..N`） |

约束：
- 音频（`audio_direct`）：1–60 秒，平台大小上限 5 MiB，完整 multipart 请求体上限 6 MiB；实际必须同时满足 `upload_limits`。PCM 字节数须为 `channels × 2` 的整数倍，时长按 `字节数 / (sample_rate × channels × 2)` 校验。服务端只为 PCM 加 44 字节 WAV 头，采样数据不改变；拒绝 MP3、A-law。
- 图片（`image_batch_llm`）：仅接受 JPEG/PNG/WebP（按文件魔数识别，忽略文件名与客户端 `Content-Type`），像素边界 `16×16` 至单边 `8192 px` 且总像素 ≤ 36MP，截断/损坏图返回 `422/42200` 且不扣额度；受理时强制剥离 EXIF（含 GPS），保留原分辨率（仅在非正常方向标记或长边 > `4096 px` 时旋正/缩放）。幂等指纹按原始上传字节顺序摘要计算，重传相同批次返回原任务（HTTP 200），增删改序或变更 `question`/`trigger`/`scheme_id`/`config_revision` 返回 `409/40901`。

```bash
curl "$RECOGNITION_SERVER/v1/recognition/requests" \
  -H "Authorization: Bearer $DEVICE_TOKEN" \
  -F 'request_id=audio_000001' \
  -F 'config_revision=3' \
  -F 'media_type=audio' \
  -F 'audio_format=pcm_s16le' \
  -F 'sample_rate=16000' \
  -F 'channels=1' \
  -F 'files=@recording.pcm;type=application/octet-stream'
```

首次受理返回 **HTTP 202、code=200**，仅表示已进入持久化任务队列，不等待模型完成：

```json
{
  "code": 200,
  "msg": "ok",
  "data": {
    "request_id": "audio_000001",
    "device_id": "DEVICE001",
    "status": "queued",
    "status_revision": 1,
    "results": [
      {
        "item_id": "item_1",
        "order": 1,
        "scheme_id": "cry_detection",
        "scheme_version": 1,
        "name": "哭声检测",
        "output_mode": "text_audio",
        "overall_status": "queued",
        "status": "queued",
        "result": null,
        "error": null,
        "speech": {
          "status": "pending",
          "error": null
        }
      }
    ],
    "error": null,
    "created_at": "2026-10-28T07:30:07Z"
  }
}
```

相同 request_id、配置版本及规范化音频内容重试返回原任务（HTTP200），不重复占用额度；PCM 的采样率和声道影响规范化内容，因此也参与去重。相同编号不同内容或版本返回 HTTP409/code40901。解绑后的新绑定不能访问旧绑定任务。网络超时不代表服务端未受理，先查询原任务，不要立即换编号重传。

<a id="recognition-task"></a>

### 查询分析结果

**接口**：`GET /v1/recognition/requests/:request_id`

**调用方**：设备。

| 路径参数 | 说明 |
|---|---|
| request_id | 设备提交时的请求标识 |

查询返回当前快照，结构与 MQTT 结果通知的 payload 相同。文字完成、语音尚待合成时返回如下快照：

```json
{
  "code": 200,
  "msg": "ok",
  "data": {
    "request_id": "audio_000001",
    "device_id": "DEVICE001",
    "status": "processing",
    "status_revision": 3,
    "results": [
      {
        "item_id": "item_1",
        "order": 1,
        "scheme_id": "cry_detection",
        "scheme_version": 1,
        "name": "哭声检测",
        "output_mode": "text_audio",
        "overall_status": "processing",
        "status": "succeeded",
        "result": {
          "summary": "检测到持续的婴儿哭声，建议查看宝宝情况。",
          "alarm": true,
          "labels": [
            "婴儿哭声"
          ],
          "details": {
            "uncertainty": "仅凭哭声无法可靠判断具体原因。"
          }
        },
        "error": null,
        "speech": {
          "status": "pending",
          "error": null
        }
      }
    ],
    "error": null,
    "created_at": "2026-10-28T07:30:07Z"
  }
}
```

最终文字和语音均完成时：

```json
{
  "code": 200,
  "msg": "ok",
  "data": {
    "request_id": "audio_000001",
    "device_id": "DEVICE001",
    "status": "succeeded",
    "status_revision": 5,
    "results": [
      {
        "item_id": "item_1",
        "order": 1,
        "scheme_id": "cry_detection",
        "scheme_version": 1,
        "name": "哭声检测",
        "output_mode": "text_audio",
        "overall_status": "succeeded",
        "status": "succeeded",
        "result": {
          "summary": "检测到持续的婴儿哭声，建议查看宝宝情况。",
          "alarm": true,
          "labels": [
            "婴儿哭声"
          ],
          "details": {
            "uncertainty": "仅凭哭声无法可靠判断具体原因。"
          }
        },
        "error": null,
        "speech": {
          "status": "ready",
          "url": "/v1/recognition/requests/audio_000001/audio/item_1",
          "format": "wav",
          "error": null
        }
      }
    ],
    "error": null,
    "created_at": "2026-10-28T07:30:07Z"
  }
}
```

#### 任务对象的层级

| 层级 | HTTP 路径 | MQTT 结果通知路径 |
|---|---|---|
| 响应信封 | code、msg、data | payload.code、payload.msg、payload.data |
| 任务编号、状态和快照版本 | data.request_id、data.status、data.status_revision | payload.data 中的同名字段 |
| 多类型结果数组 | data.results | payload.data.results |
| 单个类型的文字分析结果 | data.results[].result | payload.data.results[].result |
| 单个类型的语音状态与下载信息 | data.results[].speech | payload.data.results[].speech |

`result` 只表示某个识别类型的文字分析对象，响应顶层使用 `data`。文字结果包含在通知快照中；语音就绪后按 `speech.url` 携带设备凭证下载，不在 MQTT 中传输音频 Base64。

任务列表接口使用 `data.items` 承载多个任务，每个任务内部仍为 `results[]`。列表的 `items` 与单个任务的多类型结果数组是不同层级。配置变更通知只携带设备标识和配置版本，不包含任务结果。

#### 任务及结果字段

| 字段 | 含义 |
|---|---|
| data.request_id / device_id | 任务及所属设备 |
| data.status | 整个任务的聚合状态；不能用子项状态代替 |
| data.status_revision | 同一任务的递增快照版本；不是配置版本。版本可跳号，不保证每个版本都发通知 |
| data.results | 按配置顺序排列的结果数组，不保证各项同时完成 |
| results[].item_id / order | 任务内子项标识及从1开始的执行顺序 |
| results[].scheme_id / scheme_version | 分析使用的类型和发布版本 |
| results[].name | 任务受理时的发布版本名称快照；类型改名不改变历史记录。历史快照缺失时为空字符串，可回退显示 scheme_id |
| results[].overall_status | 该类型的整体状态，包含分析及所需语音处理；不能用分析 status 代替 |
| results[].output_mode | text、audio、text_audio，分别表示文字、语音、两者 |
| results[].status | **仅分析阶段状态**，succeeded 不代表语音也已完成 |
| results[].result | 文字分析对象；未完成、失败或纯语音类型时为 null |
| result.summary | 中文一句话摘要，用于列表预览 |
| result.speech_text | 仅 `image_batch_llm` 返回；面向设备本地语音播报的简短口语文本（服务端剥离链接、电话号码样式数字串与 Markdown；图片任务 `speech.status=skipped`，服务端不合成 TTS，设备收到结果后自行播报） |
| result.alarm | 音频流水线为布尔值；`image_batch_llm` 为对象 `{level, type, reason, confidence}`（`level` 取值 `none`、`info`、`warning`、`critical`，低于方案置信度门槛的 `critical` 自动降级为 `warning`；降级保留文本时为 `level=info, type=unverified` 以提示警告未判定；`alarm` 与 `speech_text` 为不可信模型输出，仅作提示用途） |
| result.labels | 类别/标签数组；由模型生成，不是固定枚举 |
| result.details | 扩展说明对象；`image_batch_llm` 严格按冻结的 `vision_stage.output_schema`（`FormatSpec` / `rich_doc`）校验并归一化 |
| results[].schema_version / vision_stage | 仅 `image_batch_llm` 返回；记录冻结的 `schema_version`、`output_schema`、`batch_mode`、`repaired`（是否经 1 次纯文本纠错）、`alarm_downgraded` 与可选 `fallback_text`。服务端上下文注入收到时间、设备名称与设备型号（当前不含位置来源，模型禁止编造地点） |
| data.question / data.trigger | 仅 `image_batch_llm` 返回；记录用户提问原话与触发方式 |
| results[].speech | 语音处理状态；url/format 仅在就绪时返回，不应在 pending 时读取 |
| data.error / results[].error / speech.error | 对应层级的错误，正常为 null；错误对象为 code/msg |
| data.created_at | 任务创建时间，带时区的 RFC3339 字符串，可能有小数秒 |

| 状态所属层 | 当前枚举及处理 |
|---|---|
| 任务 status | queued、processing：未结束；succeeded：全部成功；partial_failed：部分成功；failed：失败；unknown：结果不确定；cancelled：取消 |
| 类型整体 results[].overall_status | queued、processing、succeeded、partial_failed、failed、unknown、cancelled；含义见下表 |
| 分析 results[].status | queued、processing、succeeded、failed、unknown、cancelled |
| 语音 speech.status | pending、synthesizing、ready、failed、unknown、skipped |

**状态处理**：queued 表示任务尚未开始；任一分析或语音阶段开始后，等待语音或下一个类型时保持 processing，直到进入终态。results[].status 仍只表示分析阶段；播放必须等待 speech.status=ready。任务终态及 unknown 不应触发客户端自动新建任务；unknown 只允许补查原任务，避免重复付费调用。

`name` 与 `overall_status` 不改变原有 `status`、`result`、`speech` 字段含义。判断单个类型是否完成使用 `overall_status`；播放仍只在 `speech.status=ready` 时进行。成功表示服务端结果可下载或读取，不表示设备已播放或确认收到。

| 场景 | overall_status |
|---|---|
| 类型尚未开始 | queued |
| 正在分析，或分析成功但语音仍为 pending/synthesizing | processing |
| 仅文字分析成功，或所需语音已 ready | succeeded |
| 文字＋语音的语音失败，或取消后仍有可交付文字 | partial_failed |
| 纯语音合成失败，或分析明确失败且无可交付内容 | failed |
| 分析或合成结果无法确认 | unknown |
| 处理取消且无可交付内容 | cancelled |

父任务按顺序聚合：整体取消时，有可交付内容为 partial_failed，否则 cancelled；其他情况下任一类型 unknown 则暂停后续处理；仍有待处理类型时保持 queued（从未开始）或 processing（已经开始）；全部结束后，全部成功为 succeeded，存在失败或取消但仍有可交付内容为 partial_failed，无可交付内容且有明确失败为 failed，其余全部取消为 cancelled。纯语音的内部分析文字不算可交付内容。明确失败允许继续下一个类型，unknown 不自动重试模型调用。

历史任务查询从任务保存的发布快照补出名称，并按已有阶段结果计算整体状态，不重新执行模型或扣费。待投递的 MQTT 快照和其他服务实例发出的消息可能不含扩展字段；客户端必须允许字段缺失，回退组合分析和语音状态。按 request_id/status_revision 过滤旧快照，不因字段缺失新建付费任务。

返回方式按每个已选类型的发布版本独立执行，不由上传参数覆盖：

| output_mode | 是否分析声音 | 是否调用 TTS | 设备可见结果 |
|---|---|---|---|
| text | 是，产生分析次数和实际 Token 用量 | 否；无该任务的合成用量或音频文件 | result 有文字，speech.status 从受理起就是 skipped |
| audio | 是，分析文字用于合成 | 分析成功后调用 | result=null，speech.ready 时提供下载地址 |
| text_audio | 是 | 分析成功后调用 | 先返回文字，再通知语音就绪；TTS 失败保留文字 |

草稿修改不改变任务的发布版本快照。未开启语音时不会将结果文字转成音频；仅文字不等于无需调用分析模型。验收是否调用 TTS 应查看该任务的调用记录，不能用设备所有历史任务的累计字符数是否为0判断。

text 类型成功时 speech.status=skipped；audio 类型的 result=null，内部分析文字只用于 TTS；text_audio 的语音失败不会删除已成功的文字。模型或合成失败时，查询 HTTP 仍可成功返回 HTTP200/code200，具体失败位于子项中，例如：

```json
{
  "status": "failed",
  "error": {
    "code": 50200,
    "msg": "模型调用未完成，请查询任务状态"
  }
}
```

<a id="recognition-tasks"></a>

### 补查分析任务

**接口**：`GET /v1/recognition/requests`

**调用方**：设备。

| 查询参数 | 类型 | 默认值 | 说明 |
|---|---|---|---|
| cursor | integer | 0 | 非负整数，按任务创建编号递增分页，每页最多50条 |

响应 data 为 `{ "items": [], "next_cursor": null }`；items 中每项为上述任务对象，另带 cursor。满50条时 next_cursor 为最后一项的 cursor；不满50条时为 null。满页不保证确有下一页，继续请求可能为空。

**这不是状态更新游标**：旧任务完成时不会获得新 cursor。不能只保留最后一个 cursor 来补齐所有结果变化。需要在设备端获取识别结果的客户端应持久化未完成 request_id，MQTT 重连后逐个 GET 原任务；不知道任务号时才通过列表寻找。没有固定定时轮询要求。

<a id="recognition-device-segments"></a>

### 设备分页拉取逐字稿

**接口**：`GET /v1/recognition/requests/:request_id/segments`

**调用方**：设备。

| 路径参数 | 说明 |
|---|---|
| request_id | 任务标识 |

查询参数 `cursor`（非负整数，默认 `0`，按句序 `seq > cursor ORDER BY seq` 分页，每页最多 100 句）。仅 `audio_asr_llm` 且 ASR 完成后可读；响应 `data` 为 `{ "items": [{ "seq": 1, "speaker_id": 0, "start_ms": 0, "end_ms": 4200, "content": "..." }], "next_cursor": 100 | null }`。

<a id="recognition-audio"></a>

### 下载合成语音

**接口**：`GET /v1/recognition/requests/:request_id/audio/:item_id`

**调用方**：设备。

| 路径参数 | 说明 |
|---|---|
| request_id | 任务标识 |
| item_id | results 中的子项标识 |

仅在 speech.status=ready 后请求。成功返回 HTTP200、Content-Type: audio/wav 和完整 WAV 二进制，**没有 JSON 信封**。失败返回 JSON 错误；设备必须先检查 HTTP 状态和 Content-Type 再保存或播放。

speech.url 为识别服务相对路径，相对 recognition-srv 解析，并携带同一设备 Bearer 凭证；不含 Token，不是公开地址。设备根据 WAV 文件头适配播放，不假定下载语音也是上传时的16kHz格式。按 request_id/item_id 去重下载、播放，多类型按 order 排队，不因通知重投重复播报或打断现有通话。

<a id="recognition-types"></a>

### 查询识别目录

**接口**：`GET /v1/recognition/types`

**调用方**：用户端。

无请求体，返回启用且已发布的类型列表；data 为数组，每项结构同配置响应的 schemes 条目。不含提示词和模型 Key，停用及未发布草稿不可选。类型名称由管理员定义，不在设备端写死“哭声检测”等名称。

<a id="recognition-cards"></a>

### 批量读取识别开关 / Recognition switches

**接口**：`POST /v1/recognition/devices/summaries`

**调用方**：Web、小程序。

使用[设备摘要的用户 JWT、请求体、50 台上限及缺项规则](#device-role-cards)。设备凭证无权读取（HTTP 403 / 40300）。仅返回设备 ID 和当前绑定的 `policy.enabled`，无当前策略时使用默认策略。该值与配额、运行时可用性及 `effective_enabled` 无关。缺项不能按关闭处理。

```json
{"code":200,"msg":"ok","data":[{"device_id":"a","enabled":true},{"device_id":"b","enabled":false}]}
```

Use the [same user JWT, request format, 50-device limit and omission rules](#device-role-cards). Device tokens receive 403/40300. Each result contains only `device_id` and the current binding’s `policy.enabled`, using policy defaults if absent. Quotas and runtime availability do not affect this switch. A missing entry means unknown.

<a id="recognition-device-config"></a>

### 读取设备识别设置

**接口**：`GET /v1/recognition/devices/:device_id/config`

**调用方**：用户端。

| 路径参数 | 说明 |
|---|---|
| device_id | 本人绑定或已获共享访问的正式设备 ID |

响应结构与「读取识别配置」相同，但用户端接口的 `policy.schemes` 与 `schemes` 返回全部可见类型（`audio_direct`、`audio_asr_llm`、`image_batch_llm`，有效分享用户可以管理三种流水线，隐藏仅主人可用的声音方案），并完整返回各流水线的 `pipelines`（含 `upload_limits`、`preferred`、`accepted`、`accepted_images`）及设备已上报的 `capabilities`。本人绑定设备及已获共享访问的设备可读取。

<a id="recognition-device-save"></a>

### 保存设备识别设置

**接口**：`PUT /v1/recognition/devices/:device_id/config`

**调用方**：用户端。

| 路径参数 | 说明 |
|---|---|
| device_id | 本人绑定或已获共享访问的正式设备 ID |

请求 Content-Type 为 application/json：

```json
{
  "enabled": true,
  "schemes": [
    {
      "scheme_id": "cry_detection",
      "scheme_version": 1
    }
  ],
  "expected_revision": 3
}
```

开启时至少选一个类型，最多8个、不能重复；数组顺序即执行顺序。主人和有效分享用户均可配置 AI 会议纪要、AI 识图和环境声音检测，修改对这台设备共同生效。分享用户不能管理仅主人可用的声音方案，提交此类方案返回 `403/40300`。`expected_revision` 来自读取结果的 `policy.revision`，冲突返回 409。关闭可保留已选类型。成功返回更新后的完整配置，`policy.revision` 递增，并发送配置变更通知。此接口不修改后台额度或 `allowed`。

<a id="recognition-records"></a>

### 查询统一识别记录列表

**接口**：`GET /v1/recognition/records`

**调用方**：用户端。

| 查询参数 | 类型 | 说明 |
|---|---|---|
| `device_id` | string | 可选；筛选单台设备，省略查询当前用户有权的全部设备 |
| `pipeline` | string | 可选；`audio_direct` / `audio_asr_llm` / `image_batch_llm` |
| `scheme_id` | string | 可选；按识别类型 ID 筛选 |
| `status` | string | 可选；`queued` / `processing` / `succeeded` / `partial_failed` / `failed` / `unknown` / `cancelled` |
| `min_duration_ms` / `max_duration_ms` | integer | 可选；非负整数，按实测录音时长毫秒筛选 |
| `start_time` / `end_time` | string | 可选；带时区的 RFC3339 时间字符串 |
| `cursor` | integer | 可选；非负整数游标，按任务主键倒序分页（`id < cursor ORDER BY id DESC`），每页 50 条 |

服务端按当前绑定、有效分享与留存期过滤。启用隐私保护的会议和识图记录仅向在任务创建时已领取且仍持有该次分享的访客开放，老分享以升级时间为起点。退出或撤销后重新领取会重算起点；响应 `data` 为 `{ "items": [Task...], "next_cursor": 123 | null }`。

<a id="recognition-record-detail"></a>

### 查询统一识别记录详情

**接口**：`GET /v1/recognition/records/:public_id`

**调用方**：用户端。

| 路径参数 | 说明 |
|---|---|
| public_id | 识别记录公开标识 |

返回单条记录的完整任务对象、关联媒体元数据及当前有效的回放/下载能力标志：

```json
{
  "code": 200,
  "msg": "ok",
  "data": {
    "task": {
      "public_id": "a1b2c3d4e5f60718293a4b5c6d7e8f90",
      "request_id": "meeting_000001",
      "device_id": "DEVICE001",
      "pipeline": "audio_asr_llm",
      "duration_ms": 912000,
      "status": "succeeded",
      "results": [
        {
          "item_id": "item_1",
          "scheme_id": "meeting_01",
          "name": "AI 会议纪要",
          "pipeline": "audio_asr_llm",
          "overall_status": "succeeded",
          "result": { "summary": "讨论统一 AI 识别方案并确定验收节点。", "alarm": false, "labels": [], "details": {} },
          "asr": { "status": "succeeded", "segment_count": 148, "diarization": true, "error": null },
          "summary_stage": {
            "status": "succeeded",
            "output_schema": { "title": "会议纪要", "fields": [] },
            "structured_result": { "brief": "...", "decisions": [], "todos": [] },
            "error": null
          }
        }
      ]
    },
    "media": [
      {
        "media_id": 101,
        "role": "source",
        "seq": 1,
        "media_type": "audio",
        "container": "ogg",
        "codec": "opus",
        "mime_type": "audio/ogg",
        "file_bytes": 2457600,
        "duration_ms": 912000,
        "expires_at": "2026-11-28T07:30:07Z",
        "available": true
      }
    ],
    "capabilities": {
      "playback_enabled": true,
      "download_audio_enabled": true,
      "export_pdf_enabled": true,
      "export_text_enabled": true
    }
  }
}
```

对于 `image_batch_llm` 记录，`media[]` 按 `seq=1..N` 返回每张图片的 `media_id`、`container`、`mime_type`、`file_bytes`、`width`、`height`、`expires_at` 与 `available`；`capabilities` 包含 `view_media_enabled` 与 `download_media_enabled`；`task.results[0]` 包含结果外壳 `result`（`summary`/`speech_text`/`alarm`/`labels`/`details`）与 `vision_stage`（含冻结的 `schema_version` 与 `output_schema`）。

<a id="recognition-record-segments"></a>

### 用户分页拉取逐字稿

**接口**：`GET /v1/recognition/records/:public_id/segments`

**调用方**：用户端。

| 路径参数 | 说明 |
|---|---|
| public_id | 识别记录公开标识 |

查询参数 `cursor`（非负整数，默认 `0`），按 `seq > cursor ORDER BY seq` 分页，每页 100 句。仅 `audio_asr_llm` 且 ASR 完成后可读；响应 `data` 为 `{ "items": [TranscriptSegment...], "next_cursor": 100 | null }`。

<a id="recognition-record-media-url"></a>

### 获取私有媒体短期签名链接

**接口**：`GET /v1/recognition/records/:public_id/media/:media_id/url`

**调用方**：用户端。

| 路径参数 | 说明 |
|---|---|
| public_id | 识别记录公开标识 |
| media_id | 关联媒体记录 ID |

查询参数 `disposition`：`inline`（默认，用于在线播放原声、试听 TTS 或查看原图）或 `attachment`（用于直接下载原始录音或原图文件，在签名 URL 中注入 `response-content-disposition=attachment`；多图文件名按 `image-<UTC时间戳>-<public_id前8位>-NN.<ext>` 编号）。服务端校验账号归属、绑定代次、类型开关（音频校验 `playback_enabled`/`download_audio_enabled`，图片校验 `view_media_enabled`/`download_media_enabled`）及媒体留存期，返回 `{ "url": "https://...", "expires_at": "...", "filename": "...", "mime_type": "..." }`，响应头 `Cache-Control: no-store`。原声或原图已到期或按 0 天策略清理后返回 `404/40400`。

<a id="recognition-record-export"></a>

### 导出会议纪要文档

**接口**：`GET /v1/recognition/records/:public_id/export`

**调用方**：用户端。

| 路径参数 | 说明 |
|---|---|
| public_id | 识别记录公开标识 |

查询参数 `format`：`pdf`（中文字体排版 PDF，含结构化会议总结与带时间戳/说话人的完整逐字稿）、`md`（UTF-8 Markdown）或 `txt`（UTF-8 纯文本）。服务端核验对应 `export_pdf_enabled` / `export_text_enabled` 开关与转写就绪状态，成功直接返回文档二进制与 `Content-Disposition: attachment`（无 JSON 信封）；失败返回标准 JSON 错误。

<a id="recognition-mqtt"></a>

### MQTT 异步通知（当前协议）

复用设备已有订阅 `device/sn_{device_id}/notify`，无需新 topic。服务端发布 QoS1、retain=false。结果通知的 payload 是与 HTTP 查询相同的 code/msg/data 信封，**包含完整任务快照，不是只含任务号的拉取提示**：

```json
{
  "type": "recognition_result",
  "channel": "recognition",
  "event_id": "event_000005",
  "payload": {
    "code": 200,
    "msg": "ok",
    "data": {
      "request_id": "audio_000001",
      "device_id": "DEVICE001",
      "status": "succeeded",
      "status_revision": 5,
      "results": [
        {
          "item_id": "item_1",
          "order": 1,
          "scheme_id": "cry_detection",
          "scheme_version": 1,
          "name": "哭声检测",
          "output_mode": "text_audio",
          "overall_status": "succeeded",
          "status": "succeeded",
          "result": {
            "summary": "检测到持续的婴儿哭声，建议查看宝宝情况。",
            "alarm": true,
            "labels": [
              "婴儿哭声"
            ],
            "details": {
              "uncertainty": "仅凭哭声无法可靠判断具体原因。"
            }
          },
          "error": null,
          "speech": {
            "status": "ready",
            "url": "/v1/recognition/requests/audio_000001/audio/item_1",
            "format": "wav",
            "error": null
          }
        }
      ],
      "error": null,
      "created_at": "2026-10-28T07:30:07Z"
    }
  }
}
```

| MQTT 字段 | 处理规则 |
|---|---|
| type | recognition_result 表示结果快照；recognition_config_changed 表示设备配置变更 |
| channel | 固定 recognition，用于与通话等消息分流 |
| event_id | 同一 outbox 事件重试保持不变，可用于短期重复过滤 |
| payload | HTTP 风格响应信封；code=200 不代表任务全部成功 |
| payload.data.status_revision | 结果通知按 request_id 分组，仅接受高于本地版本的快照；重复或旧版本忽略 |

保存用户设备识别设置时的配置通知如下，版本是 **policy.revision**，与结果通知的 status_revision 不同：

```json
{
  "type": "recognition_config_changed",
  "channel": "recognition",
  "event_id": "event_config_000004",
  "payload": {
    "code": 200,
    "msg": "ok",
    "data": {
      "device_id": "DEVICE001",
      "revision": 4
    }
  }
}
```

收到配置通知后重新 GET /config，不能把通知中的 revision 当成完整配置。此通知不承诺覆盖管理员所有全局配置变化；每次新上传前仍须读取有效配置。

设备处理顺序：校验 topic/设备归属 → 按 type/channel 分流 → 检查信封 → 按任务版本去重 → 展示文字或阶段状态 → speech.ready 时鉴权下载语音。文字不需要再 GET 一遍；不想处理完整快照的设备也可拿 request_id 查询当前结果，但会增加一次请求。MQTT 回调内不要阻塞执行下载或播放，应交给设备工作队列。

通知可能重复、乱序或在设备离线时丢失，不保证与上传 HTTP 响应的到达顺序。上传前就应建立 notify 订阅；不能因尚未收到 POST 响应而丢弃同一任务的通知。原始 HTTP queued 响应也不能覆盖已经收到的更高版本结果。

服务端最多尝试投递8次并有退避；Broker 协议确认不是设备收到或播放完成的业务 ACK，当前没有设备结果 ACK 接口。订阅恢复后按未完成任务号补查。EMQX 账号认证和 topic 授权必须分别验证，ACL 片段见 [识别服务权限](deploy/emqx/recognition-acl.conf)，发布确认不能代替实际订阅收包验收。

### 识别接口错误与恢复

| HTTP / code | 含义 | 客户端处理 |
|---|---|---|
| 400 / 40000 | 参数、PCM元信息、音频格式、时长或大小不合法 | 修正输入；不要原样重试 |
| 413 / 40000 | multipart 请求体过大 | 缩小音频 |
| 401 / 401 | 凭证无效 | 重新获取正式设备凭证 |
| 403 / 40300 | 无权访问设备或绑定不符 | 检查账号、设备和绑定 |
| 410 / 6006 | 设备已解绑或重置 | 停止识别请求，重新完成设备绑定 |
| 404 / 40400 | 任务不存在，或语音尚不可下载 | 检查编号及 speech.status |
| 409 / 40901 | 未开启、类型不可用、配置或幂等内容冲突 | 先查询原任务和当前配置，不盲目更换编号 |
| 429 / 429 | 月额度不足 | 等待额度恢复或由管理员调整 |
| 503 / 50300 | 识别服务未就绪、模型未配置、媒体处理暂不可用、所需私有对象存储未启用或历史媒体签名时存储范围不匹配 | 请管理员检查服务就绪状态和对应模型的密钥。会议纪要、多图识别等依赖存储的请求还需确认私有对象存储已启用并测试读写。若上传中断，先查询原任务再重试 |
| 500 / 50000 | 服务内部错误 | 已上传时优先查询原任务 |

[获取历史媒体签名链接](#recognition-record-media-url)时，即使用户有权限、媒体未过期且当前存储探测成功，原存储范围与当前范围不匹配仍会返回 503/50300。请管理员核对媒体写入时和当前的 `Bucket`、`Endpoint`、`KeyPrefix`，确认差异及影响范围后再决定是否调整生产配置。

错误响应示例（data 可能省略，不应强制读取）：

```json
{
  "code": 40000,
  "msg": "请检查音频格式、大小、时长和识别配置"
}
```

## 小程序设备提醒

仅使用小程序提醒的设备通过现有识别接口提交音频即可。识别服务在分析完成事务中直接读取内部结果并登记异常事件，随后异步投递。设备查询任务或接收 MQTT 结果均为独立流程。用户从微信通知打开小程序时，页面凭 ref 请求提醒详情。

小程序通过同源 `/v1/push/user` 调用通知服务。用户接口使用当前用户 JWT，成功响应沿用 code=200 的标准信封。识别服务使用共享的 `X-Internal-Key` 访问内网接口。小程序在用户点击时对当前模板请求微信授权，使用订阅会话确认接收身份后登记微信决定。结果对应的模板必须与会话返回的模板一致。

同一接收身份和模板以较新会话提交的同意或拒绝为准。取消只登记本次会话，保留当前长期授权及其决定序号。较旧会话首次回报取消时，若较新会话已有同意或拒绝决定，返回 409/40901。在会话有效期内重报已经保存的相同决定返回成功。回报遇到 409/40901（身份或决定已变化）或 410/41000（会话已过期）时，重新发起订阅。临时网络错误可重试原会话回报。其他错误包括 400/40000 参数无效、401/401 登录无效、403/40300 无权访问设备。

以下操作可能返回 HTTP 503、业务码 50300。

- [登记来源事件](#push-post-internal-events)时，Push 尚未加载初始通知策略。
- [创建订阅会话](#push-post-user-subscriptions)或[创建设备订阅会话](#push-post-user-device-subscriptions)时，订阅渠道未就绪，或使用微信登录码换取接收身份失败。

| 接口 | 调用方 | 方法 | 路径 | 鉴权 |
|---|---|---|---|---|
| [查询提醒能力](#push-get-user-capabilities) | 小程序 | GET | `/v1/push/user/capabilities` | 用户 JWT |
| [读取提醒间隔](#push-get-user-preferences-device-kind) | Web、小程序 | GET | `/v1/push/user/preferences/:device/:kind` | 用户 JWT |
| [保存提醒间隔](#push-put-user-preferences-device-kind) | Web、小程序 | PUT | `/v1/push/user/preferences/:device/:kind` | 用户 JWT |
| [重置提醒间隔](#push-delete-user-preferences-device-kind) | Web、小程序 | DELETE | `/v1/push/user/preferences/:device/:kind` | 用户 JWT |
| [创建设备订阅会话](#push-post-user-device-subscriptions) | 小程序 | POST | `/v1/push/user/device-subscriptions` | 用户 JWT |
| [创建订阅会话](#push-post-user-subscriptions) | 小程序 | POST | `/v1/push/user/subscriptions` | 用户 JWT |
| [确认接收身份](#push-post-user-subscriptions-id-confirm) | 小程序 | POST | `/v1/push/user/subscriptions/:id/confirm` | 用户 JWT |
| [登记订阅决定](#push-post-user-subscriptions-id-result) | 小程序 | POST | `/v1/push/user/subscriptions/:id/result` | 用户 JWT |
| [打开提醒详情](#push-get-user-references-id) | 小程序 | GET | `/v1/push/user/references/:id` | 用户 JWT |
| [登记来源事件](#push-post-internal-events) | 内部服务 | POST | `/v1/push/internal/events` | X-Internal-Key |
| [核对来源事件](#push-get-internal-events) | 内部服务 | GET | `/v1/push/internal/events` | X-Internal-Key |
| [探测内部鉴权](#push-get-internal-auth) | 内部服务 | GET | `/v1/push/internal/auth` | X-Internal-Key |

**设备提醒示例**（路径相对 `/v1/push/user`，响应展示 `data` 的关键字段）

| 请求 | 请求体 | 成功结果 |
|---|---|---|
| `GET /capabilities?device_id=TIRZ00000001` | 无 | `{"device_id":"TIRZ00000001","alarm":true,"alarm_subscribed":false,"alarm_template_id":"<模板 ID>","crying":false,"quarrel":false}` |
| `PUT /preferences/TIRZ00000001/alarm` | `{"interval_seconds":300}` | `{"interval_seconds":300,"enabled":true,"suggested_seconds":60,"template_id":"<模板 ID>"}` |
| `POST /device-subscriptions` | `{"device_id":"TIRZ00000001","model_id":"<型号>","app_id":"<AppID>","code":"<登录码>","event_type":"alarm"}` | `{"session_id":"<会话 ID>","replace":false,"template_id":"<模板 ID>"}` |
| `POST /subscriptions/:id/confirm` | `{"replace":false}` | `code=200` |
| `POST /subscriptions/:id/result` | `{"decision":"accept"}` | `code=200` |

<a id="push-get-user-capabilities"></a>

### 查询提醒能力

**接口**：`GET /v1/push/user/capabilities`

**调用方**：小程序。

`alarm` 为布尔值，表示当前渠道配置支持 AI 异常提醒。`alarm_template_id` 是当前报警模板 ID。`alarm_subscribed` 在传入查询参数 device_id 时表示当前用户、设备绑定代次、AppID 和模板的授权状态，`device_id` 回显设备编号。未指定设备时 `device_id` 为空字符串，`alarm_subscribed` 表示历史账号授权状态。`crying`、`quarrel` 是供旧客户端使用的布尔能力标志。

<a id="push-get-user-preferences-device-kind"></a>

### 读取提醒间隔

**接口**：`GET /v1/push/user/preferences/:device/:kind`

**调用方**：Web、小程序。

| 路径参数 | 说明 |
|---|---|
| `device` | 设备编号 |
| `kind` | 提醒类型，AI 异常提醒使用 alarm |

设备主人和有效分享用户各自设置间隔、各自授权，互不覆盖。新领取的分享不继承先前授权。读取 AI 异常提醒时，`kind` 取 `alarm`。响应中的 `interval_seconds` 是这台设备已保存的提醒间隔，未设置时为 `null`。`suggested_seconds` 是编辑间隔时的建议值，`enabled` 和 `template_id` 分别给出渠道的可用状态和模板 ID。设备的订阅状态见[查询提醒能力](#push-get-user-capabilities)。

<a id="push-put-user-preferences-device-kind"></a>

### 保存提醒间隔

**接口**：`PUT /v1/push/user/preferences/:device/:kind`

**调用方**：Web、小程序。

| 路径参数 | 说明 |
|---|---|
| `device` | 设备编号 |
| `kind` | 提醒类型，AI 异常提醒使用 alarm |

提交整数 `interval_seconds`，允许 60 至 86400 秒，包含两端。未设置或历史设置低于 60 秒时按 60 秒限频。发送仍需有效订阅、剩余时效和队列容量。成功返回保存后的 `interval_seconds` 和渠道的 `enabled`、`suggested_seconds`、`template_id`，含义见[读取提醒间隔](#push-get-user-preferences-device-kind)。

<a id="push-delete-user-preferences-device-kind"></a>

### 重置提醒间隔

**接口**：`DELETE /v1/push/user/preferences/:device/:kind`

**调用方**：Web、小程序。

| 路径参数 | 说明 |
|---|---|
| `device` | 设备编号 |
| `kind` | 提醒类型，AI 异常提醒使用 alarm |

删除成功后 `interval_seconds` 为 null，后续同类事件按默认 60 秒间隔判断。

<a id="push-post-user-subscriptions"></a>

### 创建订阅会话

**接口**：`POST /v1/push/user/subscriptions`

**调用方**：小程序。

适用于旧版 crying 和 quarrel 提醒。提交 app_id、登录 code 和 event_type 获取订阅会话。

<a id="push-post-user-device-subscriptions"></a>

### 创建设备订阅会话

**接口**：`POST /v1/push/user/device-subscriptions`

**调用方**：小程序。

提交 device_id、票据接口返回的 model_id、app_id、wx.login 取得的 code 和 event_type（alarm）。服务端按当前绑定和访问身份（包括本次分享编号）创建有效期 5 分钟的会话，返回 session_id、replace 和 template_id。在用户点击时，向 wx.requestSubscribeDeviceMessage 传入相同的设备 SN、型号、SN 票据和模板。确认身份及回报结果沿用下方接口。

<a id="push-post-user-subscriptions-id-confirm"></a>

### 确认接收身份

**接口**：`POST /v1/push/user/subscriptions/:id/confirm`

**调用方**：小程序。

| 路径参数 | 说明 |
|---|---|
| `id` | 创建订阅会话时返回的 session_id |

提交布尔字段 `replace`。创建会话返回 `replace=true` 时，须取得用户对替换接收微信的确认。用户取消替换时保留原关联并结束操作。接收身份确认成功后，通过同一会话的 `/result` 登记微信返回的订阅决定。

<a id="push-post-user-subscriptions-id-result"></a>

### 登记订阅决定

**接口**：`POST /v1/push/user/subscriptions/:id/result`

**调用方**：小程序。

| 路径参数 | 说明 |
|---|---|
| `id` | 创建订阅会话时返回的 session_id |

提交 `decision`（`accept`、`reject` 或 `cancel`）。同一会话重复回报同一决定时返回成功。展示当前设备的授权状态时，带上设备编号读取[查询提醒能力](#push-get-user-capabilities)返回的 `alarm_subscribed`，以便反映其他会话或接收微信变更后的结果。

<a id="push-get-user-references-id"></a>

### 打开提醒详情

**接口**：`GET /v1/push/user/references/:id`

**调用方**：小程序。

| 路径参数 | 说明 |
|---|---|
| `id` | 通知跳转参数 ref |

登录用户是该条提醒的接收人、仍持有原绑定或原分享且提醒未满 72 小时时返回 device_id、label_text（模型标签展示文本，可能为空）；否则返回 410/41000。

<a id="push-post-internal-events"></a>

### 登记来源事件

**接口**：`POST /v1/push/internal/events`

**调用方**：内部服务。

识别服务经内网 POST /v1/push/internal/events，使用 X-Internal-Key。请求字段为 source_event_id（request_id:事件类型）、device_id、bind_id、event_type、registered_at、occurred_at 和可选 label_text（最多 256 字）。新事件类型为 alarm，编号为 request_id:alarm。一次请求仅登记首个成功且 alarm=true 的分析子项，标签只用于展示。时间采用 RFC 3339。响应 data.outcome 为 queued、interval、unsubscribed 或 unconfigured。来源传递 expires_at（RFC 3339）；旧请求从 occurred_at 和回退有效期计算截止。同一报警按主人和各有效分享账号分别判断授权、间隔和队列容量，各接收人至多获得一条投递。至少一条入队时返回 queued。重报复用首次结果。来源代次失效为 410/6006，按音频受理时刻计算已过发送截止的未受理事件为 410/41000，幂等内容冲突为 409/40901。投递队列容量不足时，push 登记 `skipped_overload`，返回 HTTP 429、业务码 42921。公网代理拒绝内部入口。

<a id="push-get-internal-events"></a>

### 核对来源事件

**接口**：`GET /v1/push/internal/events`

**调用方**：内部服务。

来源处于只读核对状态时，使用查询参数 device_id、bind_id、source_event_id 核对已登记处置。成功返回 data.outcome（含 skipped_overload），未登记返回 404/40400。查询不创建任务。

<a id="push-get-internal-auth"></a>

### 探测内部鉴权

**接口**：`GET /v1/push/internal/auth`

**调用方**：内部服务。

识别服务在内部鉴权暂停期间使用此接口探测。凭证有效返回 HTTP 204，鉴权失败返回 403/40301。

## 设备固件升级（OTA）

设备通过正式 MQTT Token 调用两个 JSON 接口，传入 `Authorization: Bearer <mqtt_token>`。服务端以 Token 确定设备身份。无效凭证返回 HTTP 401、业务码 401，已解绑返回 HTTP 410、业务码 6006。请求只接受下列字段，参数错误返回 HTTP 400、业务码 40000。

<a id="ota-device-flow"></a>

1. 收到 `device/sn_{device_id}/cmd` 上的 `ota_check` 命令时，先向对应的 `ack` topic 确认收到通知。
2. 设备空闲时调用检查接口。若 `has_update` 为 `false`，本次检查结束。
3. 有更新时，从返回的 HTTP 或 HTTPS 地址下载固件。写入前核对文件字节数和 SHA-256；配置了签名的版本还须按产品约定验签。
4. 在下载、校验和重启各阶段分别上报 `downloading`、`verifying` 和 `rebooting`。重启并确认新版本运行后，以新版本号作为 `current_version` 上报 `succeeded`。失败或回滚时分别上报 `failed` 或 `rolled_back`。

设备切换固件来源时，先取消旧来源的检查重试，再以新来源检查更新并上报状态。每次检查以请求中的来源为准；切换来源会重置升级进度。旧来源的迟到状态会被忽略，但重放旧检查会将来源切回并重置进度。

<a id="post-v1deviceotacheck"></a>

### 检查固件版本

**接口**：`POST /v1/device/ota/check`

**调用方**：设备。

设备上报正在运行的固件版本，查询是否有适用于本机的升级包。先检查响应的 `data.has_update`，为 `true` 时再读取目标版本和下载地址。

**鉴权**：正式设备 JWT，在请求头中发送 `Authorization: Bearer <mqtt_token>`。服务端从 Token 确定设备身份。

**请求体**

使用 `Content-Type: application/json`，正文最多 8 KiB。所有字段均位于请求体顶层。

| 字段 | 类型 | 必填 | 说明 |
|---|---|:---:|---|
| `board_model` | string | 是 | 开发板型号，最多 120 个字符 |
| `chip_model` | string | 是 | 芯片型号，最多 80 个字符 |
| `firmware_version` | string | 是 | 当前运行的固件版本，最多 64 字节。小钛设备填写三段式版本号，例如 `1.4.2` |
| `build_number` | integer | 否 | 当前构建号，范围 0–4294967295。省略时只能匹配更高的固件版本 |
| `firmware_family` | string | 否 | 固件来源标识，最多 128 个字符。去除首尾空白后区分大小写；省略或留空只匹配默认来源 |
| `hw_rev` | string | 否 | 硬件修订，例如 `"1.3"`，最多 32 个字符。省略时只能匹配适用全部修订的包 |

**请求示例**

```jsonc
{
  "board_model": "lckfb-esp32s3",
  "chip_model": "ESP32-S3",
  "firmware_version": "1.4.2",
  "build_number": 112,
  "firmware_family": "xiaotai",
  "hw_rev": "1.3"
}
```

**成功响应**（HTTP 200）

没有适用的更新时，本次检查结束：

```jsonc
{
  "code": 200,
  "msg": "ok",
  "data": {
    "has_update": false
  }
}
```

有更新时，下面的示例表示设备可以从 `1.4.2` 构建 `112` 升到同版本的构建 `113`：

```jsonc
{
  "code": 200,
  "msg": "ok",
  "data": {
    "has_update": true,
    "release_id": "0de87b52-b793-42d0-a03b-807b340a9b07",
    "firmware_version": "1.4.2",
    "build_number": 113,
    "url": "https://cdn.example.com/firmware/1.4.2/113/upgrade.bin",
    "size": 1048576,
    "sha256": "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef",
    "signature": "",
    "force": false,
    "changelog": "修复设备重连问题"
  }
}
```

**返回字段**

| 字段 | 类型 | 说明 |
|---|---|---|
| `data.has_update` | boolean | 是否有适用的升级包。为 `false` 时，`data` 只包含此字段 |
| `data.release_id` | string | 发布记录的 UUID。从下载到重启确认，各阶段均使用此 ID [上报升级状态](#post-v1deviceotastatus) |
| `data.firmware_version` | string | 目标固件版本 |
| `data.build_number` | integer | 目标构建号，范围 1–4294967295 |
| `data.url` | string | 固件文件的 HTTP 或 HTTPS 下载地址 |
| `data.size` | integer | 文件字节数。写入固件前核对实际下载大小 |
| `data.sha256` | string | 文件的 SHA-256 摘要，64 位十六进制字符串。写入前与下载文件的摘要核对 |
| `data.signature` | string | 空字符串表示未配置签名；非空时为 64 字节 Ed25519 签名的十六进制或标准 Base64 编码。服务端校验编码与长度，设备按产品约定的签名内容及公钥验签 |
| `data.force` | boolean | Admin 发布记录的 `force_upgrade` 标志，表示是否要求强制升级。设备决定何时安装、是否打断当前操作 |
| `data.changelog` | string | 此次发布的更新说明 |

**选包规则**

1. 匹配开发板、芯片和固件来源。板型、芯片和硬件修订忽略大小写。指定硬件修订的包只适用于该修订；灰度包只对名单内的设备可见。发布记录设置了最低当前版本时，设备版本须达到该门槛。
2. 按 SemVer 比较版本，版本更高即可升级。版本优先级相同时，设备须上报 `build_number`，且目标构建号须更大。
3. 若仍有多个候选包，依次优先选取硬件修订精确匹配的包、命中灰度的包、版本更高的包、构建号更大的包。

**常见错误**

| HTTP 状态 | 业务码 | 设备如何处理 |
|---|---|---|
| 400 | 40000 | 检查必填字段、字段类型及正文大小，移除未知字段后重试 |
| 401 | 401 | 使用有效的正式设备 Token 重新请求 |
| 410 | 6006 | 设备已解绑，完成绑定后再检查更新 |

---

<a id="post-v1deviceotastatus"></a>

### 上报升级状态

**接口**：`POST /v1/device/ota/status`

**调用方**：设备。

使用正式设备 JWT。请求体为单个 JSON 对象，最多 4 KiB，拒绝未知字段。以下是最小合法请求体。

```json
{"board_model":"demo","chip_model":"esp32s3","current_version":"1.0.0","status":"idle"}
```

| 字段 | 必填条件 | 类型与限制 |
|---|---|---|
| `board_model`、`chip_model` | 必填 | 非空字符串，分别最多 120、80 个字符 |
| `hw_rev`、`firmware_family` | 可选 | 字符串，分别最多 32、128 个字符。来源区分大小写，与检查请求保持一致 |
| `current_version` | 必填 | 当前版本，最多 64 字节，使用不带 v 前缀的三段式 SemVer |
| `status` | 必填 | 空闲 `idle`、下载 `downloading`、校验 `verifying`、重启 `rebooting`、成功 `succeeded`、失败 `failed`、回滚 `rolled_back` |
| `release_id` | 非 `idle` 时必填 | 发布记录的 36 字符 UUID |
| `target_version` | 非 `idle` 时必填 | 目标版本，格式和长度同 `current_version` |
| `build_number`、`target_build_number` | 可选 | 当前和目标构建号，整数 0–4294967295 |
| `progress` | 可选 | 进度百分比，整数 0–100，省略为 0，成功时记录 100 |
| `error_code`、`error_message` | 可选 | 字符串，分别最多 64、255 个字符 |

硬件字段和错误文本不得含控制字符。成功返回 HTTP 200、业务码 200。

| HTTP | 业务码 | 设备如何处理 |
|---|---|---|
| 400 | 40000 | 检查正文大小、字段类型、状态及对应的发布和版本信息 |
| 401 | 401 | 使用有效的正式设备令牌 |
| 410 | 6006 | 设备已解绑，停止上报并重新绑定 |
| 500 | 50000 | 服务暂不可用，退避后重试 |

一次升级失败或回滚后，设备重新检查并下载其他发布包时，应上报新包的 `release_id`、`target_version` 和 `downloading` 状态。即使新目标与失败包版本相同且构建号更小，也可以开始新的下载记录。检查时间和上报时间采用服务端接收时间。

<a id="post-v1internalotanotifycheck"></a>

### 通知设备检查固件

**接口**：`POST /v1/internal/ota/notify-check`

**调用方**：内部服务。

使用 `X-Internal-Key`，向 device-server 提交 `{"device_id":"100001"}`。设备确认收到检查通知后返回 HTTP 200。解绑、离线、确认超时分别返回 410/6006、409/6002、504/5001。此接口仅通过内网访问。

## 公开入口与前端资源

以下入口无需登录。两个二维码入口和 `/device-share` 的 GET、HEAD 均带 `Cache-Control: no-store`、`Referrer-Policy: no-referrer`、`X-Robots-Tag: noindex, nofollow`。

两个 `/qr/open` 路径由默认 Nginx 直接响应，也可直连 user-server。除 GET、HEAD 外的方法返回 404。直连时仅 HEAD 带对应探测头，Nginx 模板的 GET 和上述 404 也带该头。探测必须同时检查 HEAD 的 204 状态和对应头值。

| 接口 | 调用方 | 方法 | 路径 | 鉴权 |
|---|---|---|---|---|
| [打开绑定引导码](#get-bind-qr-open) | Web | GET | `/bind/qr/open` | 无需登录鉴权 |
| [探测绑定入口](#head-bind-qr-open) | Web | HEAD | `/bind/qr/open` | 无需登录鉴权 |
| [打开分享二维码](#get-device-share-qr-open) | Web | GET | `/device-share/qr/open` | 无需登录鉴权 |
| [探测分享入口](#head-device-share-qr-open) | Web、小程序 | HEAD | `/device-share/qr/open` | 无需登录鉴权 |
| [打开分享领取页](#get-device-share) | Web | GET | `/device-share` | 无需登录鉴权 |
| [检查分享领取页](#head-device-share) | Web | HEAD | `/device-share` | 无需登录鉴权 |
| [打开 AI 页面兼容入口](#get-v1aiagent) | Web | GET | `/v1/ai/agent` | 无需登录鉴权 |
| [加载站点语言脚本](#get-v1configlanguagejs) | Web | GET | `/v1/config/language.js` | 无需登录鉴权 |
| [加载 AI 语言脚本](#get-v1aiconfiglanguagejs) | Web | GET | `/v1/ai/config/language.js` | 无需登录鉴权 |
| [加载对讲语言脚本](#get-v1callconfiglanguagejs) | Web | GET | `/v1/call/config/language.js` | 无需登录鉴权 |

<a id="get-bind-qr-open"></a>

### 打开绑定引导码

**接口**：`GET /bind/qr/open`

**调用方**：Web。

返回 HTTP 302。按 `&` 分隔原始查询串，只识别字面 ASCII 字段，不做百分号解码。按以下顺序确定相对 `Location`，不透传其他参数。

1. 查询串超过 2048 字节时跳转至 `/bind`。
2. 只要出现 `code`，就忽略 `device_id`。单个 6 位数字跳转至 `/bind?code=123456`。
3. 没有 `code` 时，单个 `device_id` 须为 12 位英文字母或数字，不带 `sn_`，转大写后跳转至 `/bind?device_id=TIRZ00000001`。
4. 所选字段为裸键、空值、非法值或重复键，或两者均缺失时，跳转至 `/bind`，不预填。

微信校验见[部署指南](deployment.md#绑定引导码)，联调见[客户端说明](../thing-connect-client/README.md#绑定引导码)。

<a id="head-bind-qr-open"></a>

### 探测绑定入口

**接口**：`HEAD /bind/qr/open`

**调用方**：Web。

无需查询参数。返回 HTTP 204 和 `X-ThingConnect-Bind-QR: 1`，无响应体。

<a id="get-device-share-qr-open"></a>

### 打开分享二维码

**接口**：`GET /device-share/qr/open`

**调用方**：Web。

[探测分享入口](#head-device-share-qr-open)成功时生成 `/device-share/qr/open#<token>`，否则使用 `/device-share#<token>`。43 位邀请凭证只放在 URL 片段中，不进入 HTTP 请求目标。

入口返回 HTTP 302 和 `Location: /device-share`，丢弃查询串。浏览器继承原片段，由[领取页](#get-device-share)读取凭证。

<a id="head-device-share-qr-open"></a>

### 探测分享入口

**接口**：`HEAD /device-share/qr/open`

**调用方**：Web、小程序。

无需查询参数或凭证。返回 HTTP 204 和 `X-ThingConnect-Share-QR: 1`，无响应体。

<a id="get-device-share"></a>

### 打开分享领取页

**接口**：`GET /device-share`

**调用方**：Web。

无需查询参数。user-server 返回 HTTP 200 和 H5 控制台 HTML，领取流程见[设备二维码分享](#设备二维码分享)。

<a id="head-device-share"></a>

### 检查分享领取页

**接口**：`HEAD /device-share`

**调用方**：Web。

无需查询参数。页面可用时返回 HTTP 200，无响应体。

<a id="get-v1aiagent"></a>

### 打开 AI 页面兼容入口

**接口**：`GET /v1/ai/agent`

**调用方**：Web。

ai-server 返回 HTTP 302 和 `Cache-Control: no-store`，`Location` 为同源 `/agent`，原样保留可选查询串。

<a id="get-v1configlanguagejs"></a>

### 加载站点语言脚本

**接口**：`GET /v1/config/language.js`

**调用方**：Web。

供官网、登录注册、设备、联系人、播放及识别设置页面使用，服务归属见[官网公开配置](#官网公开配置)。

三个语言脚本均无需参数，成功返回 HTTP 200、`Content-Type: text/javascript; charset=utf-8`、`Cache-Control: no-store` 和 `X-Content-Type-Options: nosniff`。脚本设置 `window.WebLanguageConfig`（`default`、`allow_switch`、`revision`），加载共享运行时和对应字典，不含服务凭证。`revision=0` 表示使用回退配置。

<a id="get-v1aiconfiglanguagejs"></a>

### 加载 AI 语言脚本

**接口**：`GET /v1/ai/config/language.js`

**调用方**：Web。

ai-server 提供 AI 角色与资源配置页面的语言配置和字典，响应约定见[站点语言脚本](#get-v1configlanguagejs)。

<a id="get-v1callconfiglanguagejs"></a>

### 加载对讲语言脚本

**接口**：`GET /v1/call/config/language.js`

**调用方**：Web。

call-server 提供多人对讲页面的语言配置和字典，响应约定见[站点语言脚本](#get-v1configlanguagejs)。

## 健康检查

七个业务服务均返回裸 JSON，无 `code/msg/data` 信封，无需参数。探针直接访问内网服务端口。默认 Nginx 的 `location /` 使 user-server 的探针也可从公网访问，生产环境按需限制。管理服务的响应见 [Admin 健康检查](admin/admin-server/API.md#健康检查)。

| 接口 | 调用方 | 方法 | 路径 | 鉴权 |
|---|---|---|---|---|
| [探测进程存活](#get-health-live) | 运维探针 | GET | `/health/live` | 无需登录鉴权 |
| [探测服务就绪](#get-health-ready) | 运维探针 | GET | `/health/ready` | 无需登录鉴权 |

<a id="get-health-live"></a>

### 探测进程存活

**接口**：`GET /health/live`

**调用方**：运维探针。

进程存活时返回 HTTP 200 和 `{"status":"live"}`，不检查依赖。

<a id="get-health-ready"></a>

### 探测服务就绪

**接口**：`GET /health/ready`

**调用方**：运维探针。

必需依赖共用 2 秒超时。全部通过时返回 HTTP 200 和 `{"status":"ready"}`。失败时返回 HTTP 503，例如 `{"status":"not_ready","failed_dependencies":["database","mqtt","redis"]}`，失败项按名称升序排列。

| 服务 | 默认端口 | 必需依赖（MySQL 对应 `database`） |
|---|---|---|
| device-server | 9001 | MySQL、Redis、MQTT、在线状态投影（`presence`）、上线 IP 补写（`presence_connections`） |
| user-server | 9002 | MySQL、Redis、MQTT |
| voip-server | 9003 | MySQL、Redis、MQTT |
| ai-server | 9004 | MySQL、Redis |
| call-server | 9005 | MySQL、Redis、MQTT |
| recognition-server | 9006 | MySQL、Redis、MQTT |
| push-server | 9007 | MySQL、Redis |

队列积压通过 Redis 心跳上报给 Admin。除 [Device 上线 IP 补写](deployment.md#写入缓冲与-readiness)外，队列积压不参与就绪判断。

## 废弃兼容接口

新接入设备统一使用 [`POST /v1/device/profile`](#post-v1deviceprofile)。

| 接口 | 调用方 | 方法 | 路径 | 鉴权 |
|---|---|---|---|---|
| [上报旧版 VoIP 能力](#post-v1voipdeviceprofile) | 设备 | POST | `/v1/voip/device/profile` | 必需：正式设备 JWT（mqtt_token） |

<a id="post-v1voipdeviceprofile"></a>

### 上报旧版 VoIP 能力

**接口**：`POST /v1/voip/device/profile`

**调用方**：设备。

仅供旧固件上报 VoIP 场景能力。使用正式设备 JWT，请求体为不超过 512 字节的 JSON 对象。成功响应带 `Deprecation: true` 和 `Link: </v1/device/profile>; rel="successor-version"`。
