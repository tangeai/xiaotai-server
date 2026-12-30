# ThingConnect 测试指南

从[冒烟清单](smoke-checklist.md)选主链路，从[需求追踪表](req-coverage.md)查断言、缺口和变更重测范围。按[模块](test-cases/)维护用例，新增编号顺延，废弃编号不复用。自动化状态表示脚本有相关断言，执行结论以目标提交的日志为准。

## L0 · 每次 PR 和发版前

从仓库根运行。使用 Bash、Node 22.12+、npm 10+、Playwright Chromium 和中文字体。Linux 可用 fonts-noto-cjk。首次安装或锁文件变化时执行以下命令。

```bash
npm --prefix thing-connect-client ci
(cd thing-connect-client && npx playwright install --with-deps chromium)
```

一键冒烟会重新构建播放器和 H5，运行后台会话与角色树单测、客户端 Node 全集、控制台与播放器布局浏览器测试及离线版本校验。只使用模拟接口、合成媒体和本地服务。脚本遇错退出，检查 Node 摘要中的 skipped 和 todo，缺项单独记录。

```bash
bash docs/testing/smoke.sh
```

L0 使用真实前端构建和模拟响应。后端鉴权、事务、设备所有权与审计须另跑 L1。版本检查只读取发布工作流的长度限制和 Bash 正则，不推送镜像。冒烟脚本与版本检查由提交者本地执行，CI 分项执行其余测试。

## L1 · 受影响模块全量回归

先完成 L0 依赖安装。微信端使用 Taro 页面模拟和构建校验，浏览器中的 mini 场景是嵌入页模拟。完整客户端回归加装 WebKit；Admin 浏览器套件复用客户端 Playwright。以下各组命令从仓库根开始，前一步失败时先处理失败。

```bash
(cd thing-connect-client && npx playwright install --with-deps webkit)
npm --prefix thing-connect-client run check
npm --prefix thing-connect-client run build:player
npm --prefix thing-connect-client run build:h5
npm --prefix thing-connect-client run test:browser
npm --prefix thing-connect/admin/admin-web ci
npm --prefix thing-connect/admin/admin-web run check
npm --prefix thing-connect/admin/admin-web run test:browser
```

客户端默认浏览器套件在 320px 跑完整模拟认证。单独检查五档宽度时运行 `(cd thing-connect-client && AUTH_ONLY=1 node tests/taro-console.browser.cjs)`。使用干净环境，勿设置外部认证 fixture 地址、账号、云服务或真机凭据。

文档检查只需 Python 3 标准库和 Git。在仓库根目录执行以下命令，检查业务与 Admin 路由、权限码、受版本控制的 Markdown 相对链接、锚点和 JSON/JSONC 示例。

```bash
cd thing-connect
python3 scripts/check-api-docs.py
python3 scripts/check-admin-api-docs.py
python3 scripts/check-repo-docs.py
python3 -m unittest discover -s scripts -p 'test_check_*.py' -v
```

Go 回归需 Go 1.23.x、C 编译器、Python 3、FFmpeg、测试字体、MySQL 8、Redis 7 和 Mosquitto 2。按 [CI backend](../../.github/workflows/ci.yaml) 准备隔离服务，核对[测试配置](../../thing-connect/tests/testdata/config.yaml)。仅使用本机可丢弃的 `_test` 库、独占 Redis 测试实例和回环 MQTT。测试会迁移和写入数据。

```bash
cd thing-connect
go vet ./...
THING_CONNECT_TEST_CONFIG=tests/testdata/config.yaml \
THING_CONNECT_VOIP_TEST_MQTT=tcp://127.0.0.1:1883 \
go test -race ./... -p 1 -count=1 -v
```

| CI 作业 | 实际范围 |
|---|---|
| docs-check | API 与仓库文档检查、`test_check_*.py` 单元测试 |
| backend | Go lint、压测脚本单元测试、构建、串行 race、部署脚本。额外要求 TestUnifiedAIRecognitionEndToEndIntegration、TestMeasureAudioCrossCheckRealFFmpegSamples、TestVoipCancellationBrokerChannels 明确 PASS。PDF 分支还需可用字体 |
| mini-program | typecheck、tests 目录顶层 *.test.ts 和 *.test.mjs、微信构建与产物校验 |
| web-build | Web UI 和官网 Node 测试、播放器和 H5 构建、Admin check |
| browser | website、admin、client 三组。Admin 发现所有 *.browser.cjs，客户端仅跑 [package.json](../../thing-connect-client/package.json) 显式链和被调用的辅助脚本。device-load、player-cross、player-revoke、player-permission-late 不在直接命令清单 |
| changes、docker-smoke、test | 路径决定镜像冒烟和网关测试，纯文档可跳过镜像。test 汇总所需作业。正式发布另查 REQ-REL-01 |

## L2 · 独立人工验收

按模块表中 L2 行的前置、步骤、预期逐项复测。账号冷启动与人机验证见 [AUTH](test-cases/AUTH.md)，扫码见 [DEV](test-cases/DEV.md)，切网见 [LIVE](test-cases/LIVE.md)，真麦克风及无输入见 [TALK](test-cases/TALK.md)，安全台架见 [CTRL](test-cases/CTRL.md)，微信通话与订阅见 [CALL](test-cases/CALL.md) 和 [REMIND](test-cases/REMIND.md)。

记录提交、环境、TC、预期与实际、脱敏证据位置。未验项单列缺失条件和复测步骤。Blocker 和 Major 清零后才可放行。日志、截图及音视频留在受控测试环境，不提交真实身份、凭据、设备标识、对话或大图。
