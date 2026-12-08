// Public-site UI copy only. Board catalog fields are displayed exactly as returned by the API.
(function (root) {
  "use strict";

  const storageKey = "xiaotai.site.language";
  const english = {
    "site.gettingStarted": "Getting started",
    "site.faq": "FAQ",
    "site.integrationHelp": "Integration help",
    "site.icp": "Guangdong ICP No. 19005025-19",
    "site.brand": "Tange · Xiaotai",
    "site.homeLabel": "Xiaotai home",
    "site.mainNav": "Main navigation",
    "site.menuOpen": "Open navigation",
    "site.menuClose": "Close navigation",
    "site.quickStart": "Try it now",
    "site.demos": "Demo video",
    "site.boards": "Boards",
    "site.community": "Open Community",
    "site.login": "Log in",
    "site.register": "Sign up",
    "site.console": "Console",
    "home.title": "TiRTC real-time audio and video · Open source | Xiaotai",
    "home.description": "Download the Xiaotai desktop simulator or flash a supported development board to try AI conversations, WeChat calls, intercom, and live audio and video.",
    "home.eyebrow":
      "Device audio and video · Open source from board to application",
    "home.heroTitle": "Build real-time audio and video for devices",
    "home.heroEmphasis": "Open source, ready to build on",
    "home.featuresLabel": "Core features",
    "home.featureLive": "Live audio and video",
    "home.featureWeChat": "WeChat VoIP calls",
    "home.featureIntercom": "Device intercom",
    "home.featureGroup": "Group intercom",
    "home.featureChat": "AI chat",
    "home.featureRecognition": "AI recognition",
    "home.heroCopy":
      "Flash the firmware, connect and bind your device to try WeChat VoIP, intercom and AI chat. Reuse the open-source device, server, mini-program, Web and app components to build your product faster.",
    "home.chooseRoute": "Choose how to start",
    "home.getSource": "Get the source code",
    "home.heroNote":
      "Compatible development boards and a desktop simulator for testing without hardware",
    "home.githubSlow": "GitHub download too slow?",
    "home.gitee": "Use the Gitee mirror",
    "home.mirrorDelay": "(May be slightly behind)",
    "home.terminalLabel": "Simulator preview",
    "home.platformLabel": "Choose an operating environment",
    "home.afterCommands": "After the commands succeed, open the demo platform:",
    "home.simulatorConnected": "TiRTC device simulator connected",
    "home.simulatorReady": "Ready to try the audio and video features",
    "home.routesKicker": "Choose your starting point",
    "home.routesTitleFirst": "Try a development board,",
    "home.routesTitleSecond": "deploy the app when ready",
    "home.routesIntro":
      "Flash a supported board to get started, use a desktop simulator, or deploy the complete source yourself.",
    "home.recommended": "Recommended",
    "home.boardRouteTitle": "Flash a board and start exploring",
    "home.boardRouteCopy":
      "Choose a supported board and flash its firmware. Once connected and bound, try it in the Web app or WeChat mini-program.",
    "home.boardFirmware": "Browse boards and firmware",
    "home.simRouteTitle": "No board? Try it on a computer",
    "home.simRouteCopy":
      "Run a device simulator to try device connection, binding, and audio and video without hardware.",
    "home.simGuide": "View simulator guide",
    "home.deployTitle": "Deploy the complete application",
    "home.deployCopy":
      "Download the source, host your own platform, and build on it for your product.",
    "home.deployParts": "Server, Web and WeChat mini-program",
    "home.deviceSource": "Device source code",
    "home.deployGuide": "View deployment guide",
    "home.demoTitle": "Feature demos",
    "home.demoIntro": "See what a connected device can do.",
    "home.videoUnsupported": "Your browser does not support video playback.",
    "home.playDemo": "Play demo",
    "home.liveLabel": "Remote live view",
    "home.liveTitle": "View live audio and video remotely",
    "home.liveCopy":
      "The device streams through TiRTC for real-time viewing in the Web demo.",
    "home.aiLabel": "AI intercom and device calls",
    "home.aiTitle": "AI intercom and device calls",
    "home.aiCopy":
      "Talk to AI, ask it to call another device, or call a WeChat mini-program from the device.",
    "home.videoLiveAria": "Play the remote live audio and video demo",
    "home.videoAiAria": "Play the AI intercom and device call demo",
    "home.contact": "Business and technical enquiries",
    "home.supportConnect": "Scan with WeChat to contact our team",
    "home.tryMiniProgram": "Try Xiaotai on WeChat",
    "home.supportQrAlt": "Customer support QR code. Scan with WeChat to connect.",
    "home.qrAlt": "Scan with WeChat or search for the Xiaotai mini-program",
    "home.company": "Tange AI",
    "home.sdkDocs": "TiRTC SDK docs",
    "home.copy": "Copy",
    "home.copied": "Copied",
    "home.copyCommand": "Copy {platform} command",
    "home.commandCopied": "Command copied",
    "boards.title": "Development boards — Xiaotai",
    "boards.description":
      "Explore supported Xiaotai development boards, flashing links and source code.",
    "boards.intro": "Boards",
    "boards.introCopy": "Explore supported boards and related resources.",
    "boards.error": "Could not load the catalog",
    "boards.errorCopy": "Check your connection and try again.",
    "boards.retry": "Reload",
    "boards.empty": "Board information is coming soon",
    "boards.emptyCopy":
      "Use the link below to suggest a board and describe how you would use it.",
    "boards.more": "More boards",
    "boards.vendorBoard": "Vendor / board",
    "boards.model": "Full model",
    "boards.chipPlatform": "Chip platform",
    "boards.capabilities": "Capabilities",
    "boards.status": "Status",
    "boards.requestTitle": "Can’t find your board?",
    "boards.requestCopy":
      "Submit the full model, official documentation, and intended use. We’ll review it for adaptation.",
    "boards.requestLink": "Suggest a board on GitHub",
    "boards.detailPage": "View full details →",
    "boards.close": "Close details",
    "boards.playVideo": "Watch demo video",
    "boards.chip": "Chip",
    "boards.vendor": "Vendor",
    "boards.buy": "Buy board ↗",
    "boards.repository": "View source code ↗",
    "boards.firmware": "Download firmware ↗",
    "boards.flashingGuide": "Flashing guide ↗",
    "boards.merchantNote":
      "Purchases are handled by third-party sellers. Contact the seller about products, orders, or after-sales service. Xiaotai provides information only and does not partner with, represent, or guarantee the seller.",
    "boards.ready": "Supported",
    "boards.adapting": "In progress",
    "boards.planned": "Planned",
    "boards.details": "Details →",
    "boards.productImage": "{name} product image",
    "boards.count": "{count} boards",
    "boards.countOne": "1 board",
  };
  const chineseDynamic = {
    "site.brand": "探鸽 · 小钛",
    "site.menuOpen": "打开导航",
    "site.menuClose": "关闭导航",
    "home.copy": "复制",
    "home.copied": "已复制",
    "home.copyCommand": "复制 {platform} 运行命令",
    "home.commandCopied": "运行命令已复制",
    "boards.ready": "已适配",
    "boards.adapting": "适配中",
    "boards.planned": "计划中",
    "boards.details": "详情 →",
    "boards.productImage": "{name} 产品图",
    "boards.count": "{count} 款",
    "boards.countOne": "1 款",
  };
  Object.assign(english, {
    "landing.connectionPending": "Connecting",
    "landing.connectionDuplex": "Two-way audio & video",
    "landing.connectionAI": "Voice input ⇄ AI reply",
    "landing.connectionCall": "Device A ⇄ Device B",
    "landing.connectionLive": "Video uplink · Voice downlink",
    "landing.previewTabs": "Preview content",
    "landing.simTab": "Desktop simulator",
    "landing.boardsTab": "Development boards",
    "landing.bindAfterStart": "After launching the simulator or flashing a board, ",
    "landing.bindConsole": "open the console",
    "landing.bindCode": " and enter the 6-digit binding code.",
    "landing.heroKicker": "TiRTC real-time audio and video · Open source",
    "landing.heroTitle": "Add AI conversations",
    "landing.heroAccent": "and live AV to your hardware",
    "landing.heroCopy": "Built on TiRTC, Xiaotai is an open-source hardware example with reusable device firmware, server, and client code.",
    "landing.heroSteps": "Flash and go. Fully open source.",
    "landing.readyFirmware": "Ready-to-flash firmware",
    "landing.fullStack": "Device-to-app examples",
    "landing.openSource": "Open source, extensible",
    "landing.chooseBoard": "Choose a board · Get started",
    "landing.explore": "Explore the features ↓",
    "landing.noBoard": "No board? Try the desktop simulator →",
    "landing.calling": "Calling WeChat",
    "landing.outgoing": "Device → WeChat",
    "landing.illustration": "Feature illustration",
    "landing.notLive": "/ not a live feed",
    "landing.platforms": "TiRTC SDK platforms",
    "landing.espressif": "Espressif ESP32-S3 / P4 / C3",
    "landing.beken": "Beken BK7258",
    "landing.eigencomm": "Eigencomm EC71X",
    "landing.rockchip": "Rockchip RV / RK",
    "landing.ingenic": "Ingenic T series",
    "landing.allwinner": "Allwinner V series",
    "landing.hisilicon": "HiSilicon HI3516",
    "landing.sigmastar": "SigmaStar SSC / SSD",
    "landing.allPlatforms": "Major chip platforms · View all →",
    "landing.boardsKicker": "Choose a board · Get started",
    "landing.moreBoards": "See all development boards →",
    "landing.fourSteps": "Get started in four steps",
    "landing.step1Hint": "Check the model and revision",
    "landing.step2Hint": "Connect via USB and follow the guide",
    "landing.step3Hint": "Connect, then enter the binding code",
    "landing.step4": "Try the features",
    "landing.step4Hint": "Try AI, calls and live view",
    "landing.featuresKicker": "Core capabilities",
    "landing.featuresTitle": "Four capabilities for your product.",
    "landing.featuresHint":
      "Example uses; features depend on hardware, firmware and services.",
    "landing.aiUses":
      "AI toys · Companion robots · Desktop assistants · Smart panels · Audio guides",
    "landing.wechatUses":
      "Video doorbells · Entry panels · Kids’ watches · Senior call terminals · Companion robots",
    "landing.intercomUses":
      "Entry and indoor panels · Building intercom · Home calls · Site staff · Team intercom",
    "landing.liveUses":
      "Pet cameras · Home care · Inspection robots · Remote maintenance · Unattended terminals",
    "landing.developKicker": "From demo to development",
    "landing.developTitle": "Try it. Then build on it.",
    "landing.simTitle": "Desktop simulator",
    "landing.simCopy": "Test the connection flow without hardware.",
    "landing.simExpand": "Open quick start ↓",
    "landing.sourceTitle": "Build your server and clients",
    "landing.sourceCopy":
      "Host your services and customize Web and WeChat clients.",
    "landing.sourceLink": "Get server & client source ↗",
    "landing.simQuick": "Desktop quick start",
    "landing.simQuickCopy": "Run a simulator to get started without a board.",
    "landing.windowsPrereq":
      "Windows 10/11 x64 · PowerShell. Install Git and Python 3.14, then reopen the terminal.",
    "landing.prepare": "1. Prepare the environment",
    "landing.run": "2. Download and start",
    "landing.copy": "Copy commands",
    "landing.guide": "Full guide & troubleshooting ↗",
    "landing.cPrereq": "Ubuntu x64 · Linux C file-media example",
    "landing.macPrereq":
      "Apple silicon · Install Git and CPython 3.10–3.14 first.",
    "landing.bindTitle": "3. Bind and view the stream",
    "landing.bindCopy":
      "Keep the terminal running → Log in → Enter the six-digit binding code → Open the device to view its stream.",
    "landing.openDemo": "Open demo platform ↗",
    "landing.fileMedia":
      "The default mode uses bundled media files, not your camera or microphone. See the full guide for live capture on Windows.",
    "landing.loading": "Loading boards…",
    "landing.empty": "No boards published yet",
    "landing.failed": "Could not load the board preview.",
    "landing.firmware": "Get firmware ↓",
    "landing.latestFirmware": "Get latest firmware ↗",
    "landing.flashNow": "Flash now ↗",
    "landing.repository": "GitHub source ↗",
    "landing.flashGuide": "Flashing guide ↗",
    "landing.copied": "Commands copied.",
    "landing.copyFallback":
      "Press Ctrl+C or Command+C to copy the selected commands.",
    "landing.aiAnswer": "AI is answering",
    "landing.aiReply": "Speak and hear AI reply",
    "landing.connected": "WeChat call connected",
    "landing.twoWay": "Device ⇄ WeChat",
    "landing.intercomStatus": "Two-way device intercom",
    "landing.endpoints": "Device A ⇄ Device B",
    "landing.preview": "Remote live view",
    "landing.previewCopy": "Watch · Listen · Talk",
    "landing.question": "Say hello, please.",
    "landing.answer": "Hello! Nice to meet you.",
    "landing.wechatUser": "WeChat user",
    "landing.deviceA": "Device A",
    "landing.deviceB": "Device B",
    "landing.group": "Two-way voice · Group intercom",
    "landing.channel": "CAM 01 · Entrance",
    "landing.liveBadge": "● LIVE",
    "landing.sampleTime": "14:32:08 · DEMO",
    "landing.envAria": "Runtime environment",
    "landing.kickerSource": "Open-source Xiaotai",
    "landing.kickerGitHub": "Source on GitHub",
    "landing.platformNav": "TiRTC platform",
    "landing.downloadWin": "Download desktop simulator (Windows)",
    "landing.downloadMac": "Download desktop simulator (macOS)",
    "landing.downloadLinux": "Run the simulator from source (Linux)",
    "landing.hintDesktop": "The desktop simulator needs no Python installation. Try all features about 3 minutes after downloading.",
    "landing.chooseOS": "Choose your OS",
    "landing.hintLinux": "Ubuntu / WSL · Launch from source and enter the 6-digit binding code to get started",
    "landing.boardCTA": "Have a board? Find and flash it →",
    "landing.browseBoards": "Browse boards",
    "landing.simImage": "Xiaotai desktop simulator window",
    "landing.enlargeSim": "Enlarge screenshot",
    "landing.simCaption": "Try real-time AI audio and video on your computer without a development board.",
    "landing.stageBoards": "The ESP32 family and other major chips are supported. Select a board for details. · ",
    "landing.prevBoards": "Previous boards",
    "landing.nextBoards": "Next boards",
    "landing.videoTitle": "Xiaotai feature demo",
    "landing.watchDemo": "Demo video",
    "landing.playVideo": "Play demo video",
    "landing.openBilibili": "Open on Bilibili ↗",
    "landing.closeVideo": "Close video ×",
    "landing.openSourceDrawer": "Run from the command line ▾",
    "landing.closeSourceDrawer": "Hide commands ▴",
    "landing.runMode": "How to run the simulator",
    "landing.sourceRun": "Run from source",
    "landing.zipRun": "Download ZIP from the command line",
    "landing.linuxCRun": "Linux C reference implementation",
    "landing.repo": "xiaotai-sim repository ↗",
    "landing.commands": "Commands",
    "landing.sourceWinNote": "Run in PowerShell. Install Git and Python 3.14 first.",
    "landing.sourceMacNote": "Run in Terminal on macOS. First install python@3.14, git, ffmpeg and opus with Homebrew.",
    "landing.sourceLinuxNote": "For Ubuntu x64 / WSL. See the repository quick start for Git, Python venv and desktop dependencies.",
    "landing.sourceCNote": "For Ubuntu x64. See the Linux C guide in the repository for build dependencies.",
    "landing.zipNote": "Run these commands in your terminal to download and launch the desktop simulator.",
    "landing.platformTitle": "TiRTC real-time audio and video · Multi-chip support",
    "landing.platformCopy": "Xiaotai is built on TiRTC. You can also integrate the TiRTC SDK to build other audio and video products.",
    "landing.sdkDownload": "Download SDK ↗",
    "landing.sdkDocs": "TiRTC docs ↗",
    "landing.sdkDocsFooter": "TiRTC docs",
    "landing.boardFirmware": "Board firmware ↗",
    "landing.serverSource": "Server source ↗",
    "landing.chips": "TiRTC-supported chips",
    "landing.systems": "Supported systems: Linux · RTOS · LiteOS · Android · Windows · macOS",
    "landing.miniProgram": "WeChat mini-program",
    "landing.wechatSupport": "WeChat support",
    "landing.miniProgramQr": "WeChat mini-program QR code",
    "landing.close": "Close",
    "landing.chip.espressif": "Espressif ESP32 family",
    "landing.chip.beken": "Beken BK7258",
    "landing.chip.eigencomm": "Eigencomm EC71X",
    "landing.chip.ingenic": "Ingenic T23 / T30 / T31 / T40 / T41 / X2000",
    "landing.chip.sigmastar": "SigmaStar SS375 / SSD202D / MS336D",
    "landing.chip.allwinner": "Allwinner V821 / V853 / X7",
    "landing.chip.hisilicon": "HiSilicon HI3516CV608 / CV610",
    "landing.chip.rockchip": "Rockchip RV / RK",
    "landing.chip.cvitek": "CVITEK CV181X / CV182X / CV1835",
    "landing.chip.anyka": "Anyka",
    "landing.chip.axera": "Axera",
    "landing.chip.fullhan": "Fullhan",
    "landing.chip.goke": "Goke",
    "landing.chip.novatek": "Novatek",
    "landing.chip.augentix": "Augentix",
    "landing.chip.eeasy": "Eeasy Tech",
    "landing.hintMobile": "On a phone? Open this page on a computer to download the simulator.",
    "landing.openHelp": "Simulator won’t open?",
    "landing.helpTitle": "Troubleshoot simulator startup",
    "landing.helpPlatform": "Choose your operating system",
    "landing.helpWinExtract": "Extract the entire ZIP, then open XiaoTai-Sim.exe from the extracted folder.",
    "landing.helpWinOpen": "If you see “Windows protected your PC,” choose “More info,” then “Run anyway.”",
    "landing.helpWinTrust": "If you confirm a false positive, trust only the extracted folder in your antivirus software and try again.",
    "landing.helpPermissions": "Allow camera and microphone access on first launch.",
    "landing.helpMacChip": "Requires a Mac with Apple silicon (M series).",
    "landing.helpMacOpen": "If macOS can’t verify the developer, open System Settings → Privacy & Security and choose Open Anyway.",
    "landing.helpMacTerminal": "If the app still won’t open, run the following command from its folder in Terminal and try again.",
    "landing.helpMore": "Full troubleshooting guide ↗",
  });
  Object.assign(chineseDynamic, {
    "landing.connectionPending": "正在建立连接",
    "landing.connectionDuplex": "双向音视频",
    "landing.connectionAI": "语音提问 ⇄ AI 回复",
    "landing.connectionCall": "设备 A ⇄ 设备 B",
    "landing.connectionLive": "视频上行 · 语音下行",
    "landing.previewTabs": "预览内容",
    "landing.simTab": "桌面模拟器",
    "landing.boardsTab": "开发板",
    "landing.bindAfterStart": "启动模拟器或烧录开发板后，",
    "landing.bindConsole": "进入控制台",
    "landing.bindCode": "输入 6 位绑定码。",
    "site.community": "开放社区",
    "landing.heroKicker": "TiRTC 实时音视频平台 · 全链路开源",
    "landing.heroTitle": "给你的硬件接入",
    "landing.heroAccent": "AI 对话与实时音视频",
    "landing.heroCopy": "小钛是基于 TiRTC 的开源硬件示例，提供可复用的设备固件、服务端和客户端。",
    "landing.heroSteps": "烧录即用，代码全开源。",
    "landing.readyFirmware": "固件即用",
    "landing.fullStack": "多端配套",
    "landing.openSource": "开源可扩展",
    "landing.chooseBoard": "选择开发板 · 开始体验",
    "landing.explore": "看看能做什么 ↓",
    "landing.noBoard": "没有开发板？试试电脑模拟器 →",
    "landing.calling": "正在呼叫微信",
    "landing.outgoing": "设备 → 微信用户",
    "landing.illustration": "功能动画示意",
    "landing.notLive": "/ 非实际运行画面",
    "landing.platforms": "TiRTC SDK 平台",
    "landing.espressif": "乐鑫 ESP32-S3 / P4 / C3",
    "landing.beken": "博通集成 BK7258",
    "landing.eigencomm": "移芯 EC71X",
    "landing.rockchip": "瑞芯微 RV / RK",
    "landing.ingenic": "君正 T 系列",
    "landing.allwinner": "全志 V 系列",
    "landing.hisilicon": "海思 HI3516",
    "landing.sigmastar": "星宸 SSC / SSD",
    "landing.allPlatforms": "覆盖主流芯片平台 · 查看全部 →",
    "landing.boardsKicker": "选择开发板 · 开始体验",
    "landing.moreBoards": "查看全部开发板 →",
    "landing.fourSteps": "四步完成首次体验",
    "landing.step1Hint": "核对型号与版本",
    "landing.step2Hint": "USB 连接，按指南烧录",
    "landing.step3Hint": "联网后输入绑定码",
    "landing.step4": "开始体验",
    "landing.step4Hint": "体验 AI、通话与实时预览",
    "landing.featuresKicker": "核心能力",
    "landing.featuresTitle": "四大能力，接入你的产品。",
    "landing.featuresHint": "以下为参考场景，功能以硬件、固件与服务配置为准。",
    "landing.aiUses": "AI 玩具 · 陪伴机器人 · 桌面助手 · 智能中控 · 语音导览",
    "landing.wechatUses":
      "可视门铃 · 门禁机 · 儿童手表 · 老人通话终端 · 陪伴机器人",
    "landing.intercomUses":
      "门禁机与室内屏 · 楼宇对讲 · 家庭互呼 · 园区值守 · 团队对讲",
    "landing.liveUses":
      "宠物摄像头 · 家庭看护 · 巡检机器人 · 远程运维 · 无人值守终端",
    "landing.developKicker": "从体验到开发",
    "landing.developTitle": "体验之后，开始开发。",
    "landing.simTitle": "电脑模拟器",
    "landing.simCopy": "无需硬件，先跑通接入流程。",
    "landing.simExpand": "展开快速开始 ↓",
    "landing.sourceTitle": "服务端与客户端二次开发",
    "landing.sourceCopy": "自建服务，定制 Web 与微信小程序。",
    "landing.sourceLink": "获取服务端与客户端源码 ↗",
    "landing.simQuick": "电脑快速体验",
    "landing.simQuickCopy": "无需开发板，运行模拟器即可开始。",
    "landing.windowsPrereq":
      "Windows 10/11 x64 · PowerShell；先安装 Git 与 Python 3.14，安装后重新打开终端。",
    "landing.prepare": "1. 准备环境",
    "landing.run": "2. 下载并启动",
    "landing.copy": "复制命令",
    "landing.guide": "完整指南与故障排查 ↗",
    "landing.cPrereq": "Ubuntu x64 · Linux C 文件媒体示例",
    "landing.macPrereq": "Apple 芯片 · 请先安装 Git 与 CPython 3.10–3.14。",
    "landing.bindTitle": "3. 绑定并查看画面",
    "landing.bindCopy":
      "保持终端运行 → 登录体验平台 → 输入六位绑定码 → 打开设备查看音视频。",
    "landing.openDemo": "打开体验平台 ↗",
    "landing.fileMedia":
      "默认播放仓库自带素材，不使用电脑摄像头或麦克风。Windows 实时采集方式见完整指南。",
    "landing.loading": "正在加载开发板…",
    "landing.empty": "暂无已上架开发板",
    "landing.failed": "开发板预览加载失败。",
    "landing.firmware": "下载固件 ↓",
    "landing.latestFirmware": "获取最新固件 ↗",
    "landing.flashNow": "立即烧录 ↗",
    "landing.repository": "GitHub 源码 ↗",
    "landing.flashGuide": "烧录指南 ↗",
    "landing.copied": "命令已复制。",
    "landing.copyFallback": "请按 Ctrl+C 或 Command+C 复制已选中的命令。",
    "landing.aiAnswer": "AI 正在回答",
    "landing.aiReply": "你说一句，AI 回一句",
    "landing.connected": "微信通话已接通",
    "landing.twoWay": "设备 ⇄ 微信用户",
    "landing.intercomStatus": "设备双向对讲",
    "landing.endpoints": "设备 A ⇄ 设备 B",
    "landing.preview": "远程实时预览",
    "landing.previewCopy": "看画面 · 听声音 · 语音对讲",
    "landing.question": "小钛，打个招呼吧。",
    "landing.answer": "你好，很高兴认识你！",
    "landing.wechatUser": "微信用户",
    "landing.deviceA": "设备 A",
    "landing.deviceB": "设备 B",
    "landing.group": "双向语音 · 多人对讲",
    "landing.channel": "CAM 01 · 门口",
    "landing.liveBadge": "● 实时",
    "landing.sampleTime": "14:32:08 · 示例",
    "landing.envAria": "运行环境",
    "home.title": "TiRTC 实时音视频平台 · 全链路开源 | 探鸽 · 小钛",
    "home.description": "下载小钛桌面模拟器或烧录已适配的开发板，体验 AI 对话、微信通话、设备对讲与实时音视频。",
    "landing.kickerSource": "小钛开源项目",
    "landing.kickerGitHub": "GitHub 源码",
    "landing.platformNav": "TiRTC 平台",
    "landing.downloadWin": "下载桌面模拟器（Windows）",
    "landing.downloadMac": "下载桌面模拟器（macOS）",
    "landing.downloadLinux": "拉代码运行模拟器（Linux）",
    "landing.hintDesktop": "桌面模拟器免装 Python，下载后约 3 分钟即可体验全部功能。",
    "landing.chooseOS": "选择系统",
    "landing.hintLinux": "Ubuntu / WSL · 从源码启动后，输入 6 位绑定码即可开始体验",
    "landing.boardCTA": "已有开发板 · 选型烧录 →",
    "landing.browseBoards": "查看开发板",
    "landing.simImage": "小钛桌面模拟器界面",
    "landing.enlargeSim": "放大截图",
    "landing.simCaption": "不用开发板，在电脑上体验AI实时音视频。",
    "landing.stageBoards": "ESP32 全系及多款主流芯片已适配，点击板卡查看详情 · ",
    "landing.prevBoards": "上一批开发板",
    "landing.nextBoards": "下一批开发板",
    "landing.videoTitle": "探鸽 · 小钛功能演示",
    "landing.watchDemo": "演示视频",
    "landing.playVideo": "播放演示视频",
    "landing.openBilibili": "在 B 站打开 ↗",
    "landing.closeVideo": "收起视频 ×",
    "landing.openSourceDrawer": "命令行运行 ▾",
    "landing.closeSourceDrawer": "收起命令 ▴",
    "landing.runMode": "模拟器运行方式",
    "landing.sourceRun": "拉代码本地运行",
    "landing.zipRun": "命令行下载 ZIP",
    "landing.linuxCRun": "Linux C 参考实现",
    "landing.repo": "xiaotai-sim 仓库 ↗",
    "landing.commands": "运行命令",
    "landing.sourceWinNote": "在 PowerShell 中运行。请先安装 Git 与 Python 3.14。",
    "landing.sourceMacNote": "在 macOS 终端运行。请先通过 Homebrew 安装 python@3.14、git、ffmpeg 和 opus。",
    "landing.sourceLinuxNote": "适用 Ubuntu x64 / WSL。Git、Python venv 与桌面运行依赖见仓库快速开始。",
    "landing.sourceCNote": "适用 Ubuntu x64。编译依赖见仓库 Linux C 指南。",
    "landing.zipNote": "在终端执行以下命令，下载并启动桌面模拟器。",
    "landing.platformTitle": "TiRTC 实时音视频平台 · 多芯片支持",
    "landing.platformCopy": "小钛基于 TiRTC 打造。你也可以直接集成 TiRTC SDK，开发其他音视频业务。",
    "landing.sdkDownload": "下载 SDK ↗",
    "landing.sdkDocs": "TiRTC 文档 ↗",
    "landing.sdkDocsFooter": "TiRTC 文档",
    "landing.boardFirmware": "开发板固件 ↗",
    "landing.serverSource": "服务端源码 ↗",
    "landing.chips": "TiRTC 支持芯片",
    "landing.systems": "支持系统：Linux · RTOS · LiteOS · Android · Windows · macOS",
    "landing.miniProgram": "微信小程序",
    "landing.wechatSupport": "微信客服",
    "landing.miniProgramQr": "微信小程序二维码",
    "landing.close": "关闭",
    "home.contact": "商务合作与技术咨询",
    "home.supportConnect": "微信扫码添加企业客服",
    "home.tryMiniProgram": "在微信里体验小钛",
    "home.supportQrAlt": "企业客服二维码，使用微信扫码添加",
    "home.qrAlt": "微信扫码或搜一搜「探鸽小钛」小程序",
    "landing.chip.espressif": "乐鑫 ESP32 全系",
    "landing.chip.beken": "博通集成 BK7258",
    "landing.chip.eigencomm": "移芯 EC71X",
    "landing.chip.ingenic": "君正 T23 / T30 / T31 / T40 / T41 / X2000",
    "landing.chip.sigmastar": "星宸 SS375 / SSD202D / MS336D",
    "landing.chip.allwinner": "全志 V821 / V853 / X7",
    "landing.chip.hisilicon": "海思 HI3516CV608 / CV610",
    "landing.chip.rockchip": "瑞芯微 RV / RK",
    "landing.chip.cvitek": "晶视 CV181X / CV182X / CV1835",
    "landing.chip.anyka": "安凯微 Anyka",
    "landing.chip.axera": "爱芯元智 Axera",
    "landing.chip.fullhan": "富瀚微 Fullhan",
    "landing.chip.goke": "国科微 Goke",
    "landing.chip.novatek": "联咏 Novatek",
    "landing.chip.augentix": "多方 Augentix",
    "landing.chip.eeasy": "亿智 Eeasy Tech",
    "landing.hintMobile": "手机访问？请在电脑上打开本页下载模拟器",
    "landing.openHelp": "模拟器打不开？",
    "landing.helpTitle": "模拟器打不开怎么办",
    "landing.helpPlatform": "选择操作系统",
    "landing.helpWinExtract": "先完整解压 ZIP，再打开解压目录中的 XiaoTai-Sim.exe。",
    "landing.helpWinOpen": "出现「Windows 已保护你的电脑」时，点击「更多信息 → 仍要运行」。",
    "landing.helpWinTrust": "确认杀毒软件误报后，仅将解压目录加入信任，再重新运行。",
    "landing.helpPermissions": "首次运行时允许访问摄像头和麦克风。",
    "landing.helpMacChip": "仅支持搭载 Apple 芯片（M 系列）的 Mac。",
    "landing.helpMacOpen": "提示「无法验证开发者」时，打开「系统设置 → 隐私与安全性」，点击「仍要打开」。",
    "landing.helpMacTerminal": "仍无法打开时，在 App 所在目录打开终端，执行以下命令后重试。",
    "landing.helpMore": "完整故障排查 ↗",
  });
  const dictionaries = { "zh-CN": chineseDynamic, en: english };
  const listeners = new Set();
  let language = "zh-CN";
  let brand = null;

  function savedLanguage() {
    try {
      return root.localStorage.getItem(storageKey);
    } catch (_) {
      return null;
    }
  }

  function t(key, values = {}) {
    if (key === "site.brand" && brand)
      return language === "en" ? brand.name_en || brand.name : brand.name;
    const template =
      dictionaries[language][key] || dictionaries["zh-CN"][key] || key;
    return template.replace(/\{(\w+)\}/g, (_, name) =>
      String(values[name] ?? ""),
    );
  }

  function apply() {
    const doc = root.document;
    if (!doc) return;
    doc.documentElement.lang = language;
    doc.querySelectorAll("[data-i18n]").forEach((element) => {
      if (element.dataset.i18nOriginal === undefined)
        element.dataset.i18nOriginal = element.textContent;
      element.textContent =
        element.dataset.i18n === "site.brand" && brand
          ? t("site.brand")
          : language === "zh-CN"
            ? element.dataset.i18nOriginal
            : t(element.dataset.i18n);
    });
    for (const [attribute, selector, keyName, originalName] of [
      [
        "aria-label",
        "[data-i18n-aria-label]",
        "i18nAriaLabel",
        "i18nOriginalAriaLabel",
      ],
      ["content", "[data-i18n-content]", "i18nContent", "i18nOriginalContent"],
      ["alt", "[data-i18n-alt]", "i18nAlt", "i18nOriginalAlt"],
    ]) {
      doc.querySelectorAll(selector).forEach((element) => {
        if (element.dataset[originalName] === undefined)
          element.dataset[originalName] = element.getAttribute(attribute) || "";
        element.setAttribute(
          attribute,
          language === "zh-CN"
            ? element.dataset[originalName]
            : t(element.dataset[keyName]),
        );
      });
    }
    doc.querySelectorAll("[data-site-language-toggle]").forEach((button) => {
      button.textContent = language === "zh-CN" ? "English" : "中文";
      button.setAttribute(
        "aria-label",
        language === "zh-CN" ? "Switch to English" : "Switch to Chinese",
      );
    });
    listeners.forEach((listener) => listener(language));
  }

  let preference = savedLanguage();
  function fallbackLanguage() {
    if (preference === "zh-CN" || preference === "en") return preference;
    return /^zh(?:[-_]|$)/i.test(root.navigator?.language || root.navigator?.languages?.[0] || "") ? "zh-CN" : "en";
  }
  function updateFallback() {
    const next = fallbackLanguage();
    if (language === next) return;
    language = next;
    apply();
  }
  function setLanguage(nextLanguage) {
    if (nextLanguage !== "zh-CN" && nextLanguage !== "en") return;
    if (root.WebI18n) {
      root.WebI18n.setLanguage(nextLanguage);
      return;
    }
    preference = nextLanguage;
    try {
      root.localStorage.setItem(storageKey, preference);
    } catch (_) {
      /* Storage may be disabled. */
    }
    updateFallback();
  }

  language = root.WebI18n?.getLanguage() || fallbackLanguage();
  if (!root.WebI18n) {
    root.addEventListener?.("languagechange", updateFallback);
    root.addEventListener?.("storage", event => {
      if (event.key !== storageKey && event.key !== null) return;
      preference = event.newValue;
      updateFallback();
    });
  }
  root.SiteI18n = {
    setBrand(value) {
      brand = value;
      apply();
    },
    t,
    getLanguage: () => language,
    setLanguage,
    onChange(listener) {
      listeners.add(listener);
      return () => listeners.delete(listener);
    },
  };
  if (root.WebI18n)
    root.WebI18n.onChange((next) => {
      language = next;
      apply();
    });
  if (root.document) {
    root.document
      .querySelectorAll("[data-site-language-toggle]")
      .forEach((button) => {
        if (!root.WebI18n)
          button.addEventListener("click", () =>
            setLanguage(language === "zh-CN" ? "en" : "zh-CN"),
          );
      });
    apply();
  }
})(typeof window === "undefined" ? globalThis : window);
