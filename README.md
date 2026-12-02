# 探鸽小钛 · xiaotai-server

**简体中文** · [English](README.en.md)

xiaotai-server 是探鸽小钛的 Go 服务端。它负责用户鉴权、设备绑定和在线状态管理，通过 MQTT 向设备下发来电信令，并为设备和客户端签发 TiRTC 连接凭证。开发者可以用它为硬件接入实时音视频、AI 语音对话、微信通话、设备互呼和多人对讲。本仓库包含 Web 控制台和微信小程序。Python 设备模拟器和 Linux C 参考实现见 [xiaotai-sim](https://github.com/tangeai/xiaotai-sim)。

[体验 Web 控制台](https://xiaotai.chat) · [HTTP API](thing-connect/api-reference.md) · [自建部署](thing-connect/deployment.md) · [最新稳定版](https://github.com/tangeai/xiaotai-server/releases/latest)

![运行小钛固件的开发板连接 AI 语音对话、微信通话、设备对讲和远程实时音视频](images/xiaotai.gif)

## 首次体验：跑通实时音视频

用电脑模拟一台设备，绑定到官方 Web 控制台，就能在浏览器里看到测试画面并听到声音。这个流程无需开发板或自建服务。准备一个可接收邮件的邮箱，以及一台安装 **CPython 3.10–3.14** 的 Ubuntu/Debian x86_64 电脑。Apple Silicon Mac 和 Windows x86_64 用户请按[各平台启动说明](https://github.com/tangeai/xiaotai-sim/blob/main/device-sim-py/README.md#详细说明环境搭建)准备环境。

**1. 下载代码，启动模拟器。** 模拟器自带测试音频和视频，首次运行可以直接使用。

```bash
sudo apt update
sudo apt install -y git python3 python3-venv
git clone https://github.com/tangeai/xiaotai-sim.git
cd xiaotai-sim/device-sim-py
python3 -m venv .venv
source .venv/bin/activate
python -m pip install --upgrade pip
python -m pip install -r requirements.txt
python device_sim_main.py --mac AA:BB:CC:DD:EE:FF
```

已有绑定设备时，可在上面的启动命令末尾加上 `--creds-file /绝对路径/device_creds.json`，沿用原工作目录里该设备的凭证，然后直接验证音视频。

**2. 绑定设备。** 保持模拟器运行，找到终端输出的六位绑定码（`验证码=xxxxxx`）。用邮箱注册或登录[小钛控制台](https://xiaotai.chat)，在设备页输入绑定码。绑定成功后，模拟器会保存设备凭证并连接服务。绑定码过期时，重启模拟器获取新码。

**3. 验证音视频。** 在设备列表中打开刚绑定的设备，确认能看到测试视频、听到测试音频。若启动失败，先核对 Python 版本、SDK 架构和媒体文件路径。其他平台需要匹配的 TiRTC SDK。[模拟器指南与故障排查](https://github.com/tangeai/xiaotai-sim/blob/main/device-sim-py/README.md) · [操作演示视频](https://github.com/user-attachments/assets/80ee6d4c-35dc-4425-813f-476e63ab1b40)

## 从模拟器接入真实设备

| 开发目标 | 验证方法 | 入口 |
|---|---|---|
| 验证业务流程 | 在模拟器上验证设备上线与绑定，再按需体验 AI 对讲、微信 VoIP 和设备互呼。具体能力取决于固件和服务配置。 | [模拟器验证场景](https://github.com/tangeai/xiaotai-sim/blob/main/device-sim-py/README.md#按验证场景使用) |
| 验证目标 Linux 平台 | 使用匹配 CPU 架构的 TiRTC C SDK 编译参考实现。先发送本地编码文件，确认浏览器能收到音视频，设备端能收到下行回调。 | [Linux C 参考实现](https://github.com/tangeai/xiaotai-sim/blob/main/device-sim-c/README.md) |
| 适配产品硬件 | 接入摄像头、麦克风、扬声器和屏幕，在真机上验证采集、播放、设备身份持久化、会话释放及异常恢复。 | [设备移植指南](thing-connect/device-porting.md) |
| 部署自己的服务 | 选择稳定版标签，配置 MySQL、Redis、MQTT Broker、TiRTC 凭证，以及所需的 AI 或微信服务。 | [部署与运维](thing-connect/deployment.md) |

## 服务端职责

设备通过 MQTT 接收微信及设备来电通知。发起 AI 对话时，设备向 AI 服务获取 token，再主动连接 TiRTC。各服务的接口与协议见[开发者文档](thing-connect/README.md)。

| 服务 | 职责 |
|---|---|
| `device-server` | 处理设备上报与绑定码，验证设备签名，签发 MQTT token，维护设备在线状态。 |
| `user-server` | 提供邮箱注册登录、设备绑定与重置、TiRTC token 签发和用户 Web 控制台。 |
| `call-server` | 管理设备联系人、呼叫信令和通话房间。 |
| `voip-server` | 管理微信 VoIP 授权、处理微信回调并下发设备呼叫通知。 |
| `ai-server` | 为设备签发 TiRTC AI 连接 token。 |
| `recognition-server` | 管理音频识别类型、异步分析、结果通知与语音合成。 |
| `push-server` | 通过微信订阅消息将识别到的异常通知设备主人。 |
| `admin-server` / `admin-web` | 管理用户、设备、权限和动态配置，提供服务状态与审计记录。 |

微信通话需要在微信公众平台开通 IoT VoIP，并在[微信小程序](thing-connect-client/README.md)中接入 `wmpf-voip` 插件。用微信扫描下方二维码可进入体验。

![微信 VoIP 体验二维码](images/voip/tangexiaotai-wx.png)

## 版本与贡献

生产部署使用[最新稳定版](https://github.com/tangeai/xiaotai-server/releases/latest)。开发与验收可使用 `main` 或带 `-beta`、`-rc` 后缀的预发布版。参与开发时，从最新 `main` 创建分支，提交 Pull Request 并通过 CI 检查。

[贡献指南](CONTRIBUTING.md) · [安全问题反馈](SECURITY.md) · [MIT 许可证](LICENSE) · [第三方组件声明](THIRD_PARTY_NOTICES.md)
