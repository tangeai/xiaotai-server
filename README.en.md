# XiaoTai Server (`xiaotai-server`)

[简体中文](README.md) · **English**

XiaoTai is an end-to-end open-source example built on the [TiRTC real-time audio and video platform](https://docs.tange.ai/products/tirtc/). Reuse the example or integrate the TiRTC SDK into your own audio and video hardware.

`xiaotai-server` (ThingConnect) is the backend and client suite for XiaoTai. It connects smart devices, the web console, the WeChat Mini Program, and the Admin panel, providing device binding, QR code sharing, live audio and video with hardware controls, AI voice chat, WeChat calling, device-to-device calls, group intercom, idle sound recognition, AI meeting minutes, multi-image recognition, and OTA firmware updates.

[Try XiaoTai](https://xiaotai.chat/) · [Open the console](https://xiaotai.chat/devices) · [Self-hosting](#self-hosting) · [Developer guide (Chinese)](thing-connect/README.md) · [HTTP API (Chinese)](thing-connect/api-reference.md) · [Latest release](https://github.com/tangeai/xiaotai-server/releases/latest)

## Core capabilities

The server consists of seven Go services, an Admin backend/web UI, and the user-facing H5/WeChat Mini Program clients. Services can be enabled on demand; they coordinate over MQTT and internal HTTP and issue TiRTC connection tokens for devices and clients.

| Module | Responsibility |
|---|---|
| `device-server` | Device reporting, binding codes, HMAC signature verification, MQTT tokens, online presence, OTA checks, and status reports |
| `user-server` | Email sign-up/sign-in, device binding and reset, TiRTC token issuance, and the user web console |
| `call-server` | Device contacts, device-to-device call signaling, and group intercom rooms |
| `voip-server` | WeChat IoT VoIP authorization, WeChat callbacks, and incoming call notifications |
| `ai-server` | Issues TiRTC connection tokens for AI voice chat |
| `recognition-server` | Manages device sound detection, AI meeting minutes and multi-image recognition, analyzes submissions asynchronously and sends result notifications |
| `push-server` | Sends recognition alerts to device owners via WeChat subscription messages |
| `admin-server` / `admin-web` | Initial web installer, user/device management, RBAC, dynamic configuration, OTA release publishing, and service status |
| `thing-connect-client` | User H5 console and WeChat Mini Program |

## Quick experience

You can try the full flow with the hosted console without deploying your own server.

- **No development board?** Choose **Download simulator** on the [homepage](https://xiaotai.chat/). The Windows and macOS packages require no Python setup. Download the simulator and try all features in 3 minutes.
- **Have a development board?** Visit the [board catalog](https://xiaotai.chat/boards) to find your model, watch a demo, and follow its flashing instructions. Then follow the binding steps below.

### 1. Run the desktop simulator (without hardware)

The homepage selects a download for your operating system. On Windows or macOS, extract the entire ZIP before launching.

- **Windows x64**: [Download Windows ZIP](https://github.com/tangeai/xiaotai-sim/releases/latest/download/XiaoTai-Sim-Windows-x64.zip), extract all files together, and double-click `XiaoTai-Sim.exe`.
- **macOS (Apple Silicon)**: [Download macOS ZIP](https://github.com/tangeai/xiaotai-sim/releases/latest/download/XiaoTai-Sim-macOS-arm64.zip), extract it, and open `XiaoTai-Sim.app`.
- **Linux / WSL**: Follow the [xiaotai-sim source setup guide](https://github.com/tangeai/xiaotai-sim/blob/main/README.en.md).

Choose **Run from the command line** on the homepage to copy the source setup commands for your OS. On Windows and macOS, you can also copy commands to download and launch the ZIP package. To run from source, install the prerequisites in the [xiaotai-sim quick start](https://github.com/tangeai/xiaotai-sim/blob/main/README.en.md).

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

- **Windows**. Extract the entire ZIP, then run `XiaoTai-Sim.exe` from the extracted folder. If you see “Windows protected your PC,” choose **More info**, then **Run anyway**. If you confirm an antivirus false positive, trust only the extracted folder and try again.
- **macOS**. The package requires Apple silicon. If macOS can’t verify the developer, select **Open Anyway** in **System Settings → Privacy & Security**. If the app still won’t open, run `xattr -dr com.apple.quarantine XiaoTai-Sim.app` from its folder in Terminal and try again.
- **Camera or microphone unavailable?** Grant access when prompted on first launch. If you previously denied access, enable it in your system privacy settings and restart the simulator.

</details>

### 2. Bind and view the live stream

1. Start the simulator and allow camera and microphone access. Find the **six-digit binding code** in the window and leave it open.
2. Open the [XiaoTai Devices page](https://xiaotai.chat/devices), register or sign in with your email, select **Add device**, and enter the code.
3. Once the device shows **Online**, open its live view to see the camera feed and tap **Unmute** to hear the device microphone. Tap **Mute** to mute it again.

Owners and guests with an active share can open live view for an online device. If the device omits `stream`, the player uses the default stream settings. If no media arrives, exit or retry manually. Tap **Show buttons** to control the device. Tap **Start talk**, confirm and allow microphone access. Talkback stays on until you tap **End talk** or leave the session. **Talk on** indicates local activation only. It cannot confirm ongoing capture or delivery.

Scan the QR code in WeChat to open the Mini Program and try WeChat calling. For self-hosted deployments, enable WeChat IoT VoIP and configure the `wmpf-voip` plugin; see [Mini Program setup (Chinese)](thing-connect-client/README.md).

![QR code for the XiaoTai WeChat Mini Program](images/voip/tangexiaotai-wx.png)

To add a device, scan a [binding QR code](thing-connect-client/README.md#绑定引导码). For example, `https://xiaotai.chat/bind/qr/open?device_id=TIRZ00000001` fills in a 12-character device ID without the `sn_` prefix. Sign in or register, review the ID and confirm binding.

## Self-hosting

- **[Docker Compose (Chinese)](deploy/docker/README.md)** is recommended for a quick trial or container-based hosting. It includes MySQL, Redis and EMQX.
- [Host installation (Chinese)](thing-connect/deployment.md) covers Ubuntu 22.04/24.04, upgrades, recovery and OTA setup. The first-time installer listens only on `127.0.0.1:9000` by default. For remote access, run `ssh -N -L 9000:127.0.0.1:9000 user@server` locally and open `http://127.0.0.1:9000/admin/` while the tunnel is active. See the guide for remote binding and Supervisor account setup.
- [Local development (Chinese)](thing-connect/deployment-local.md) covers Linux and WSL.

For a fresh install, get the complete repository at the matching release tag and run these four steps from its root in the same shell with Docker Engine, Compose v2 and Python 3. The image supports `linux/amd64` and `linux/arm64`. Pin a tested version in production, such as `v1.10.1`.

```sh
export APP_IMAGE=ghcr.io/tangeai/xiaotai-server:v1.10.1
docker pull "$APP_IMAGE"

cd deploy/docker && ./init-configs.sh
```

For the first admin, set `ADMIN_INIT_EMAIL` in `.env` after step 2 and keep `ADMIN_INIT_PASSWORD` safe. Save the same `APP_IMAGE` in `.env` for future sessions. Shell variables take precedence.

```sh
docker compose run --rm migrate && docker compose --profile init run --rm init-admin

docker compose up -d --wait
```

Sign in at [Admin](http://127.0.0.1:8080/admin/) and check the [user login page](http://127.0.0.1:8080/login).

For the full stack, use `./init-configs.sh --full` in step 2 and `docker compose --profile full up -d --wait` in step 4. Follow the Docker guide before exposing services publicly.

### Rolling upgrades for unsigned device reports

Device instances share one Redis set per IP. With a consistent policy, each fixed window admits up to 50 distinct MACs in 60 seconds by default, starting at the first admission. Later admissions, repeats and denials leave the deadline unchanged. Traffic can cluster on both sides of a window boundary, so cumulative admissions can exceed those under the legacy policy.

Roll Device instances forward or back in any order while reports continue. Keep the same Redis data and policy. Legacy writers can extend deadlines, record rejected members and allow repeats above the limit. Fixed-window instances reject all unsigned reports for an IP while its set exceeds the current limit. Mixed versions provide no fleet-wide cap. The fixed-window guarantee applies across the fleet after the last legacy write completes and all inherited windows expire. Rollback restores legacy behavior and keeps any unexpired sets. See the [rollout guide (Chinese)](thing-connect/deployment.md#device-ip-window).

## Secondary development

### Repository layout

```text
xiaotai-server/
├── thing-connect/          # 7 Go services, Admin server/web, public site, and protocol docs
├── deploy/                 # Docker deployment
├── tools/                  # Tange Cloud OpenAPI signing tools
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

See [Contributing (Chinese)](CONTRIBUTING.md#验证) for MySQL/Redis integration tests, service builds, and browser checks.

### Documentation by task

| Task | Guide |
|---|---|
| Device onboarding, MQTT signaling, and TiRTC call flow | [Developer guide (Chinese)](thing-connect/README.md) · [Device integration (Chinese)](thing-connect/device-integration.md) |
| HTTP APIs, auth, error codes, and OTA protocol | [HTTP API reference (Chinese)](thing-connect/api-reference.md) · [Error response policy (Chinese)](thing-connect/error-response-policy.md) |
| Porting to real hardware products | [Device porting guide (Chinese)](thing-connect/device-porting.md) · [Session model (Chinese)](thing-connect/device-session-model.md) |
| Customizing the user H5 or WeChat Mini Program | [Client guide (Chinese)](thing-connect-client/README.md) · [Web architecture (Chinese)](thing-connect/client-web-architecture.md) |
| Extending Admin APIs and dynamic configuration | [Admin API (Chinese)](thing-connect/admin/admin-server/API.md) · [Admin guide (Chinese)](thing-connect/admin/admin-server/README.md) |
| Configuring AI recognition and multi-image recognition | [Image recognition operations (Chinese)](thing-connect/image-recognition.md) · [Device integration (Chinese)](thing-connect/device-recognition.md) |
| Integrating Tange Cloud OpenAPI | [Signing tools and examples (Chinese)](tools/README.md) |

## Related projects

| Project | What you can do |
|---|---|
| [xiaotai](https://github.com/tangeai/xiaotai) | Multi-board XiaoTai firmware with browser-based flashing for WeChat calls, live web streaming, AI chat, and OTA. |
| [xiaotai-sim](https://github.com/tangeai/xiaotai-sim) | Desktop device simulator and Linux C reference client for hardware-free testing and protocol debugging. |
| [xiaotai-esp32](https://github.com/tangeai/xiaotai-esp32) | Build ESP32 devices with voice chat, intercom calls, and device controls. |
| [xiaotai-lierda](https://github.com/tangeai/xiaotai-lierda) | Implement intercom and group calls on 4G devices. |

---

[Contributing](CONTRIBUTING.md) · [Security policy](SECURITY.md) · [MIT license](LICENSE) · [Third-party notices](THIRD_PARTY_NOTICES.md)
