# 探鸽小钛 · xiaotai-server

**简体中文** · [English](README.en.md)

探鸽小钛是基于 [TiRTC 实时音视频平台](https://docs.tange.ai/products/tirtc/) 的全链路开源示例。你可以直接复用小钛，也可以集成 TiRTC SDK 开发自己的音视频硬件产品。

`xiaotai-server`（ThingConnect）包含小钛的服务端与客户端，连接智能硬件、Web 控制台、微信小程序与管理后台。它提供设备绑定、二维码分享、实时音视频与播放页硬件控制、AI 语音对话、微信通话、设备互呼、多人对讲、空闲声音识别、AI 会议纪要、多图识别（AI 识图）和 OTA 固件升级。

[官网快速体验](https://xiaotai.chat/) · [打开控制台](https://xiaotai.chat/devices) · [自建部署](#自建部署) · [开发者文档](thing-connect/README.md) · [HTTP API](thing-connect/api-reference.md) · [最新发布](https://github.com/tangeai/xiaotai-server/releases/latest)

## 核心功能

服务端由 7 个 Go 业务服务、Admin 管理后台以及用户端 H5/微信小程序组成。各业务按需启用，服务间通过 MQTT 和内部 HTTP 协作，为设备和客户端签发 TiRTC 连接凭证。

| 模块 | 职责 |
|---|---|
| `device-server` | 设备上报、绑定码与 HMAC 签名校验、MQTT Token 签发、在线状态维护、OTA 检查与状态上报 |
| `user-server` | 邮箱注册登录、设备绑定与重置、TiRTC Token 签发、用户 Web 控制台入口 |
| `call-server` | 设备联系人、设备互呼信令与多人对讲房间 |
| `voip-server` | 微信 IoT VoIP 授权管理、微信回调处理与来电下发 |
| `ai-server` | 为设备签发 TiRTC AI 语音对话连接凭证 |
| `recognition-server` | 设备声音检测、AI 会议纪要与多图识别（AI 识图）管理、异步分析与结果通知 |
| `push-server` | 通过微信订阅消息推送异常识别通知 |
| `admin-server` / `admin-web` | 首次安装向导、用户与设备管理、权限、动态配置、OTA 固件发布与服务状态观测 |
| `thing-connect-client` | 用户端 H5 控制台与微信小程序 |

## 快速体验

无需自建服务即可使用官方在线控制台体验完整流程。

- **没有开发板**：在[官网首页](https://xiaotai.chat/)选择「下载桌面模拟器」。Windows 和 macOS 桌面包免装 Python，下载后 3 分钟即可体验全部功能。
- **已有开发板**：在[开发板目录](https://xiaotai.chat/boards)选型号、看实机演示，再按对应指南烧录和绑定。

### 1. 启动桌面模拟器（无开发板）

首页按电脑系统选择下载入口。Windows 和 macOS 下载 ZIP 后，完整解压再启动。

- **Windows x64**：[下载 Windows ZIP](https://github.com/tangeai/xiaotai-sim/releases/latest/download/XiaoTai-Sim-Windows-x64.zip)，完整解压并保留同目录配套文件，双击 `XiaoTai-Sim.exe`。
- **macOS（Apple 芯片）**：[下载 macOS ZIP](https://github.com/tangeai/xiaotai-sim/releases/latest/download/XiaoTai-Sim-macOS-arm64.zip)，解压后打开 `XiaoTai-Sim.app`。
- **Linux / WSL**：参考 [xiaotai-sim 源码启动说明](https://github.com/tangeai/xiaotai-sim#快速开始)。

在首页展开「命令行运行」，可按系统复制源码启动命令，或在 Windows 和 macOS 上复制 ZIP 下载与启动命令。运行源码前，请按 [xiaotai-sim 快速开始](https://github.com/tangeai/xiaotai-sim#快速开始)安装对应依赖。

<details>
<summary>使用命令行一键下载并启动模拟器</summary>

**Windows PowerShell**（在空文件夹中执行）：

```powershell
Invoke-WebRequest -Uri "https://github.com/tangeai/xiaotai-sim/releases/latest/download/XiaoTai-Sim-Windows-x64.zip" -OutFile XiaoTai-Sim.zip
Expand-Archive -Path XiaoTai-Sim.zip -DestinationPath .
.\XiaoTai-Sim\XiaoTai-Sim.exe
```

**macOS 终端**（在空文件夹中执行）：

```bash
curl -fL "https://github.com/tangeai/xiaotai-sim/releases/latest/download/XiaoTai-Sim-macOS-arm64.zip" -o XiaoTai-Sim.zip && \
  ditto -x -k XiaoTai-Sim.zip . && open ./XiaoTai-Sim.app
```

</details>

<details>
<summary>模拟器打不开怎么办</summary>

- **Windows**：完整解压后，从解压目录打开 `XiaoTai-Sim.exe`。若出现「Windows 已保护你的电脑」，点击「更多信息 → 仍要运行」。确认杀毒软件误报后，仅将解压目录加入信任，再重新运行。
- **macOS**：桌面包仅支持 Apple 芯片。若提示「无法验证开发者」，在「系统设置 → 隐私与安全性」点击「仍要打开」。若仍无法打开，在 App 所在目录执行 `xattr -dr com.apple.quarantine XiaoTai-Sim.app`，然后重试。
- **相机或麦克风不可用**：首次启动时允许访问。已拒绝权限时，在系统隐私设置中授权后重启模拟器。

</details>

### 2. 绑定并体验实时音视频

1. 启动模拟器并允许访问摄像头和麦克风，在窗口中找到**六位绑定码**并保持窗口打开。
2. 打开[小钛设备页](https://xiaotai.chat/devices)，用邮箱注册或登录，点击「添加设备」并输入绑定码。
3. 设备显示「在线」后，点击「实时」查看摄像头画面，点击「开启声音」收听设备麦克风音频，点击「关闭声音」恢复静音。

设备主人与有效分享访客均可主动打开在线设备的实时画面。未上报 `stream` 时使用默认流参数。未收到媒体时可退出或手动重试。点击「显示按键」操作设备。点击「开启对讲」并确认后按提示授权，开启后持续传音，再点「关闭对讲」停止。详见[对讲限制](thing-connect/device-h5-live.md#h5-对讲)。

用微信扫描下方二维码可打开小程序体验微信通话。自建部署时，需在微信公众平台开通 IoT VoIP 并配置 `wmpf-voip` 插件，详见[小程序接入说明](thing-connect-client/README.md)。

![小钛微信小程序体验二维码](images/voip/tangexiaotai-wx.png)

扫码添加设备可使用[绑定引导码](thing-connect-client/README.md#绑定引导码)。例如 `https://xiaotai.chat/bind/qr/open?device_id=TIRZ00000001` 预填 12 位无 `sn_` 前缀的设备 ID。登录或注册后，请核对并手动确认绑定。

## 自建部署

- **[Docker Compose 部署指南](deploy/docker/README.md)**：推荐用于快速体验和容器自建，包含 MySQL、Redis 和 EMQX。
- [宿主机部署](thing-connect/deployment.md)：适用于 Ubuntu 22.04/24.04，首次安装只监听 `127.0.0.1:9000`。远程访问请先运行 `ssh -N -L 9000:127.0.0.1:9000 用户@服务器`，再打开 `http://127.0.0.1:9000/admin/`。显式远程监听与 Supervisor 账号准备见部署指南。
- [本地开发联调](thing-connect/deployment-local.md)：适用于 Linux 和 WSL。

首次容器部署请先取得与镜像版本匹配的完整仓库，准备 Docker Engine、Compose v2 和 Python 3。从仓库根目录开始，在同一终端依次执行以下四步。镜像支持 `linux/amd64` 和 `linux/arm64`，生产环境请固定已验证的版本，例如 `v1.10.1`。

```sh
export APP_IMAGE=ghcr.io/tangeai/xiaotai-server:v1.10.1
docker pull "$APP_IMAGE"

cd deploy/docker && ./init-configs.sh
```

第 2 步后在 `.env` 中设置首个管理员的 `ADMIN_INIT_EMAIL`，保管好 `ADMIN_INIT_PASSWORD`。为后续终端会话在 `.env` 中保存相同的 `APP_IMAGE`，Shell 环境变量优先。

```sh
docker compose run --rm migrate && docker compose --profile init run --rm init-admin

docker compose up -d --wait
```

启动后登录[管理后台](http://127.0.0.1:8080/admin/)，检查[用户登录页](http://127.0.0.1:8080/login)。

全量部署时，第 2 步用 `./init-configs.sh --full` 生成配置，第 4 步用 `docker compose --profile full up -d --wait` 启动。上公网前请按 Docker 指南完成配置和验收。

## 二次开发

### 目录结构

```text
xiaotai-server/
├── thing-connect/          # 7 个 Go 业务服务、Admin Server/Web、官网与协议文档
├── deploy/                 # Docker 部署
├── tools/                  # 探鸽云 OpenAPI 签名工具
└── thing-connect-client/   # 用户端 H5 控制台与微信小程序
```

### 本地环境与验证

Go 版本以 `thing-connect/go.mod` 为准，前端需要 **Node.js 22.12+** 与 **npm 10+**。

```bash
cd thing-connect
go mod download
npm --prefix ../thing-connect-client ci
npm --prefix admin/admin-web ci

go vet ./...
go test ./... -p 1 -count=1
npm --prefix ../thing-connect-client run build:h5
npm --prefix admin/admin-web run check
```

连接真实 MySQL 8 与 Redis 运行完整集成测试，以及按改动范围执行的构建和浏览器验收命令见[贡献指南](CONTRIBUTING.md#验证)。

### 按开发任务查找文档

| 开发任务 | 入口文档 |
|---|---|
| 了解设备上线、MQTT 信令与 TiRTC 调用骨架 | [开发者文档](thing-connect/README.md) · [设备接入总览](thing-connect/device-integration.md) |
| 查询业务 HTTP 接口、鉴权、错误码与 OTA 协议 | [HTTP API 参考](thing-connect/api-reference.md) · [错误响应规范](thing-connect/error-response-policy.md) |
| 将协议移植到真实硬件产品 | [设备移植指南](thing-connect/device-porting.md) · [会话模型](thing-connect/device-session-model.md) |
| 二次开发用户 H5 或微信小程序 | [客户端说明](thing-connect-client/README.md) · [Web 架构](thing-connect/client-web-architecture.md) |
| 扩展 Admin 后台接口与动态配置 | [Admin API](thing-connect/admin/admin-server/API.md) · [Admin 说明](thing-connect/admin/admin-server/README.md) |
| 配置与运维 AI 识别与多图识别（AI 识图） | [AI 识图运维与方案配置](thing-connect/image-recognition.md) · [设备 AI 识别接入](thing-connect/device-recognition.md) |
| 接入探鸽云 OpenAPI | [签名工具与调用示例](tools/README.md) |

## 相关项目

| 项目 | 用途 |
|---|---|
| [xiaotai](https://github.com/tangeai/xiaotai) | 多板卡通用小钛固件，支持浏览器网页烧录，体验微信通话、网页实时画面、AI 对话与 OTA。 |
| [xiaotai-sim](https://github.com/tangeai/xiaotai-sim) | 电脑端设备模拟器与 Linux C 参考实现，用于无硬件体验和协议联调。 |
| [xiaotai-esp32](https://github.com/tangeai/xiaotai-esp32) | 基于 ESP32 开发支持语音对话、呼叫对讲和设备控制的终端。 |
| [xiaotai-lierda](https://github.com/tangeai/xiaotai-lierda) | 在 4G 设备上实现对讲和多人通话。 |

---

[贡献指南](CONTRIBUTING.md) · [安全问题反馈](SECURITY.md) · [MIT 许可证](LICENSE) · [第三方组件声明](THIRD_PARTY_NOTICES.md)
