# XiaoTai Server

[简体中文](README.md) · **English**

xiaotai-server is the Go backend for XiaoTai devices. It authenticates users, binds devices to accounts, tracks which devices are online, delivers incoming call signals over MQTT, and issues TiRTC connection tokens. Use it to add live audio and video, AI voice chat, WeChat calls, device-to-device calls, or group intercom to your hardware. This repository includes the web console and WeChat Mini Program. The Python device simulator and Linux C reference implementation are in [xiaotai-sim](https://github.com/tangeai/xiaotai-sim).

[Try the web console](https://xiaotai.chat) · [HTTP API](thing-connect/api-reference.md) · [Self-hosting guide](thing-connect/deployment.md) · [Latest stable release](https://github.com/tangeai/xiaotai-server/releases/latest)

![A development board running XiaoTai firmware connects to AI voice chat, WeChat calls, device intercom, and live audio and video](images/xiaotai-en.gif)

## Quick start: stream from the simulator

Run a simulated device on your computer, bind it to the hosted console, and open its audio and video stream in your browser. You can try this without a development board or a server of your own. The commands below assume **CPython 3.10–3.14 on Ubuntu or Debian x86_64**. You also need an email address for the console. For Apple Silicon Macs and Windows x86_64, follow the [platform setup instructions (Chinese)](https://github.com/tangeai/xiaotai-sim/blob/main/device-sim-py/README.md#详细说明环境搭建).

**1. Download the code and start the simulator.** The simulator includes a sample audio track and video clip.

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

If the simulator is already bound to your account, append `--creds-file /absolute/path/to/device_creds.json` to the launch command. Use that device’s credentials from your previous checkout, then go directly to the stream check.

**2. Bind the device to your account.** Leave the simulator running. In the terminal, look for the six-digit code after `验证码=`. Sign up or sign in to the [XiaoTai console](https://xiaotai.chat) with your email address, then enter the code on the Devices page. The simulator saves its credentials and connects. If the code expires, restart the simulator to request another one.

**3. Check the stream.** Open the device in the console. You should see the sample video and hear the audio track. If the simulator fails to start, check the Python version, SDK architecture, and media file paths. Other platforms require a matching TiRTC SDK. [Simulator troubleshooting (Chinese)](https://github.com/tangeai/xiaotai-sim/blob/main/device-sim-py/README.md) · [Video walkthrough](https://github.com/user-attachments/assets/80ee6d4c-35dc-4425-813f-476e63ab1b40)

## Bring up your own hardware

The linked integration guides are in Chinese.

| Goal | What to verify | Guide |
|---|---|---|
| Try the device workflows | Bring the simulator online and bind it, then try AI voice chat, WeChat VoIP, or device calls. Availability depends on the firmware and service configuration. | [Simulator scenarios](https://github.com/tangeai/xiaotai-sim/blob/main/device-sim-py/README.md#按验证场景使用) |
| Validate a Linux target | Build the C reference implementation with the TiRTC SDK for your CPU architecture. Send encoded media files, check playback in the browser, and confirm the device receives callbacks for incoming media. | [Linux C reference](https://github.com/tangeai/xiaotai-sim/blob/main/device-sim-c/README.md) |
| Integrate real hardware | Connect the camera, microphone, speaker, and display. Test capture, playback, credential persistence, session cleanup, and failure recovery on the device. | [Device porting guide](thing-connect/device-porting.md) |
| Self-host the backend | Start from a stable release tag. Configure MySQL, Redis, an MQTT broker, TiRTC credentials, and the AI or WeChat services your product uses. | [Deployment and operations](thing-connect/deployment.md) |

## Backend responsibilities

Devices receive incoming WeChat and device call notifications over MQTT. For AI voice chat, a device requests a token from the AI service, then opens a TiRTC connection. The [developer guide (Chinese)](thing-connect/README.md) describes the service interfaces and device protocols.

| Service | Responsibility |
|---|---|
| `device-server` | Handles device registration and binding codes, verifies device signatures, issues MQTT tokens, and tracks device presence. |
| `user-server` | Handles email registration and sign-in, device binding and reset, and TiRTC token issuance. Serves the web console. |
| `call-server` | Manages device contacts, call signaling, and rooms. |
| `voip-server` | Manages WeChat VoIP authorization, handles WeChat callbacks, and sends call notifications to devices. |
| `ai-server` | Issues TiRTC AI connection tokens for devices. |
| `recognition-server` | Manages audio recognition types, asynchronous analysis, result notifications, and speech synthesis. |
| `push-server` | Notifies device owners of detected anomalies through WeChat subscription messages. |
| `admin-server` / `admin-web` | Manage users, devices, permissions, and runtime configuration. Expose service status and audit records. |

WeChat calling requires IoT VoIP access on the WeChat Official Accounts Platform and the `wmpf-voip` plugin in the [Mini Program](thing-connect-client/README.md). Scan the QR code in WeChat to try it.

![Scan in WeChat to try the VoIP demo](images/voip/tangexiaotai-wx.png)

## Releases and contributions

For production, use the [latest stable release](https://github.com/tangeai/xiaotai-server/releases/latest). Use `main` and prereleases tagged `-beta` or `-rc` for development and testing. To contribute, branch from the latest `main` and open a pull request for CI checks.

[Contributing](CONTRIBUTING.md) · [Security policy](SECURITY.md) · [MIT license](LICENSE) · [Third-party notices](THIRD_PARTY_NOTICES.md)
