# XiaoTai Server (`xiaotai-server`)

[简体中文](README.md) · **English**

XiaoTai is an end-to-end open-source example built on the [TiRTC real-time audio and video platform](https://docs.tange.ai/products/tirtc/). Reuse the example or integrate the TiRTC SDK into your own audio and video hardware.

`xiaotai-server` (ThingConnect) is the backend and client suite for XiaoTai. It connects smart devices, the web console, the WeChat Mini Program, and the Admin panel, providing device binding, live audio and video, AI voice chat, WeChat calling, device-to-device calls, group intercom, idle sound recognition, and OTA firmware updates.

[Try XiaoTai](https://xiaotai.chat/) · [Open the console](https://xiaotai.chat/devices) · [Self-hosting guide](thing-connect/deployment.md) · [Developer guide (Chinese)](thing-connect/README.md) · [HTTP API (Chinese)](thing-connect/api-reference.md) · [Latest release](https://github.com/tangeai/xiaotai-server/releases/latest)

## Core capabilities

The server consists of seven Go services, an Admin backend/web UI, and the user-facing H5/WeChat Mini Program clients. Services can be enabled on demand; they coordinate over MQTT and internal HTTP and issue TiRTC connection tokens for devices and clients.

| Module | Responsibility |
|---|---|
| `device-server` | Device reporting, binding codes, HMAC signature verification, MQTT tokens, online presence, OTA checks, and status reports |
| `user-server` | Email sign-up/sign-in, device binding and reset, TiRTC token issuance, and the user web console |
| `call-server` | Device contacts, device-to-device call signaling, and group intercom rooms |
| `voip-server` | WeChat IoT VoIP authorization, WeChat callbacks, and incoming call notifications |
| `ai-server` | Issues TiRTC connection tokens for AI voice chat |
| `recognition-server` | Sound recognition types, asynchronous analysis, notifications, and voice synthesis |
| `push-server` | Sends recognition alerts to device owners via WeChat subscription messages |
| `admin-server` / `admin-web` | Initial web installer, user/device management, RBAC, dynamic configuration, OTA release publishing, and service status |
| `thing-connect-client` | User H5 console and WeChat Mini Program |

## Quick experience

You can try the full flow with the hosted console without deploying your own server.

- **No development board?** Choose **Download simulator** on the [homepage](https://xiaotai.chat/). The Windows and macOS packages bundle Python. Launch the simulator and enter its six-digit binding code to get started.
- **Have a development board?** Visit the [boards section](https://xiaotai.chat/#boards) to find your model, watch a demo, or flash the firmware in your browser. Then follow the binding steps below.

### 1. Run the desktop simulator (without hardware)

The homepage selects a download for your operating system. On Windows or macOS, extract the entire ZIP before launching.

- **Windows x64**: [Download Windows ZIP](https://github.com/tangeai/xiaotai-sim/releases/latest/download/XiaoTai-Sim-Windows-x64.zip), extract all files together, and double-click `XiaoTai-Sim.exe`.
- **macOS (Apple Silicon)**: [Download macOS ZIP](https://github.com/tangeai/xiaotai-sim/releases/latest/download/XiaoTai-Sim-macOS-arm64.zip), extract it, and open `XiaoTai-Sim.app`.
- **Linux / WSL**: Follow the [xiaotai-sim source setup guide](https://github.com/tangeai/xiaotai-sim/blob/main/README.en.md).

If GitHub downloads are slow, choose **Slow download? Run from source** on the homepage to copy the clone and Python virtual environment commands for your OS. See the [xiaotai-sim quick start](https://github.com/tangeai/xiaotai-sim/blob/main/README.en.md) for prerequisites.

<details>
<summary>Download and launch from the command line</summary>

**Windows PowerShell** (run in an empty folder):

```powershell
Invoke-WebRequest -Uri "https://github.com/tangeai/xiaotai-sim/releases/latest/download/XiaoTai-Sim-Windows-x64.zip" -OutFile XiaoTai-Sim.zip
Expand-Archive -Path XiaoTai-Sim.zip -DestinationPath .
.\XiaoTai-Sim\XiaoTai-Sim.exe
```

**macOS Terminal** (run in an empty folder):

```bash
curl -fL "https://github.com/tangeai/xiaotai-sim/releases/latest/download/XiaoTai-Sim-macOS-arm64.zip" -o XiaoTai-Sim.zip && \
  ditto -x -k XiaoTai-Sim.zip . && open ./XiaoTai-Sim.app
```

</details>

<details>
<summary>Troubleshoot simulator startup</summary>

Download the ZIP from the official release and verify its SHA-256 checksum against the matching `.sha256` file.

- **Windows**. Extract the entire ZIP, then run `XiaoTai-Sim.exe` from the extracted folder. If you see “Windows protected your PC,” choose **More info**, then **Run anyway**. If you confirm an antivirus false positive, trust only the extracted folder and try again.
- **macOS**. The package requires Apple silicon. If macOS can’t verify the developer, select **Open Anyway** in **System Settings → Privacy & Security**. If the app still won’t open, run `xattr -dr com.apple.quarantine XiaoTai-Sim.app` from its folder in Terminal and try again.
- **Camera or microphone unavailable?** Grant access when prompted on first launch. If you previously denied access, enable it in your system privacy settings and restart the simulator.

</details>

### 2. Bind and view the live stream

1. Start the simulator and allow camera and microphone access. Find the **six-digit binding code** in the window and leave it open.
2. Open the [XiaoTai Devices page](https://xiaotai.chat/devices), register or sign in with your email, select **Add device**, and enter the code.
3. Once the device shows **Online**, open its live view to see the camera feed and unmute the player to hear microphone audio.

Scan the QR code in WeChat to open the Mini Program and try WeChat calling. For self-hosted deployments, enable WeChat IoT VoIP and configure the `wmpf-voip` plugin; see [Mini Program setup (Chinese)](thing-connect-client/README.md).

![QR code for the XiaoTai WeChat Mini Program](images/voip/tangexiaotai-wx.png)

## Self-hosting

Use the [latest stable release](https://github.com/tangeai/xiaotai-server/releases/latest) for production (Ubuntu 22.04/24.04). Prepare **MySQL 8** and **Redis 7+** before installation; MQTT Broker, TiRTC, AI, WeChat, OTA object storage, and HTTPS are configured in Admin after setup.

1. Prepare MySQL 8, Redis 7+, and database accounts, then run `install.sh` on the server to start Admin.
2. Open `http://<server-ip>:9000/admin/` in a browser and complete the web installer with the one-time token.
3. Sign in to Admin, publish required settings (`common/tirtc` and MQTT settings for Device/User), and enable optional services as needed.
4. Run `service-local.sh start-all` on the server, verify `/health/ready` on enabled services, and set up process management and HTTPS.

- Full installation, upgrades, recovery, and OTA release setup: [Deployment guide (Chinese)](thing-connect/deployment.md).
- Local development stack on Linux or WSL: [Local deployment guide (Chinese)](thing-connect/deployment-local.md).

## Secondary development

### Repository layout

```text
xiaotai-server/
├── thing-connect/          # 7 Go services, Admin server/web, public site, and protocol docs
└── thing-connect-client/   # User H5 console and WeChat Mini Program
```

### Local setup and checks

Check `thing-connect/go.mod` for the Go version. Frontend builds require **Node.js 22.12+** and **npm 10+**.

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

See [Contributing (Chinese)](CONTRIBUTING.md) for MySQL/Redis integration tests, service builds, and browser checks.

### Documentation by task

| Task | Guide |
|---|---|
| Device onboarding, MQTT signaling, and TiRTC call flow | [Developer guide (Chinese)](thing-connect/README.md) · [Device integration (Chinese)](thing-connect/device-integration.md) |
| HTTP APIs, auth, error codes, and OTA protocol | [HTTP API reference (Chinese)](thing-connect/api-reference.md) · [Error response policy (Chinese)](thing-connect/error-response-policy.md) |
| Porting to real hardware products | [Device porting guide (Chinese)](thing-connect/device-porting.md) · [Session model (Chinese)](thing-connect/device-session-model.md) |
| Customizing the user H5 or WeChat Mini Program | [Client guide (Chinese)](thing-connect-client/README.md) · [Web architecture (Chinese)](thing-connect/client-web-architecture.md) |
| Extending Admin APIs and dynamic configuration | [Admin API (Chinese)](thing-connect/admin/admin-server/API.md) · [Admin guide (Chinese)](thing-connect/admin/admin-server/README.md) |

## Related projects

| Project | What you can do |
|---|---|
| [xiaotai](https://github.com/tangeai/xiaotai) | Multi-board XiaoTai firmware with browser-based flashing for WeChat calls, live web streaming, AI chat, and OTA. |
| [xiaotai-sim](https://github.com/tangeai/xiaotai-sim) | Desktop device simulator and Linux C reference client for hardware-free testing and protocol debugging. |
| [xiaotai-esp32](https://github.com/tangeai/xiaotai-esp32) | Build ESP32 devices with voice chat, intercom calls, and device controls. |
| [xiaotai-lierda](https://github.com/tangeai/xiaotai-lierda) | Implement intercom and group calls on 4G devices. |

---

[Contributing](CONTRIBUTING.md) · [Security policy](SECURITY.md) · [MIT license](LICENSE) · [Third-party notices](THIRD_PARTY_NOTICES.md)
