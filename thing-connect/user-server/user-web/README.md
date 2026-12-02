# 用户控制台回退入口

此目录用于显式选择 `legacy` 的控制台或播放器。默认入口与小程序由[多端客户端](../../../thing-connect-client/README.md)维护。

React + TypeScript + Vite 用户前端。Go user-server 提供构建后的页面；AI、通话、VoIP 和识别请求由同源网关分发到各业务服务。Admin Web 使用独立入口。

设备列表中的添加设备、联系人、多人对讲和 AI 识别使用 Ant Design 弹窗；AI 角色和实时查看进入独立页面。添加设备支持验证码和设备 ID 绑定，成功后关闭弹窗并更新列表。多人对讲通过“创建房间／加入房间”切换操作，联系人弹窗固定管理打开它的设备；少量同来源联系人直接显示列表，较多或多来源联系人提供搜索与分类，有申请或加载失败时显示待审批区域。长列表在弹窗内部滚动。离开实时查看会释放音视频连接，松手、取消触摸或焦点离开说话按钮时停止发言。设备和房间状态通过“刷新”手动更新，回到列表或切回前台不会自动刷新。

弹窗、按钮、输入框、下拉选择、勾选、开关、滑块、折叠面板、菜单及上传控件使用 Ant Design 5，主题在 `UIProvider` 中统一设置。业务页面只补充布局、密度和手机适配；新功能优先复用组件库，避免自行实现弹窗遮罩、焦点限制和按钮状态。登录输入兼容密码管理器自动填充，验证期间保持提交账号一致。

AI 角色创建时可选择国内或海外，角色列表支持按地域筛选。已有角色显示云端地域且不可直接修改，其他地域须新建角色；上游未提供地域时显示“地域未标注”。

开发和测试需要 Node.js 22.12+、npm 10+。在 `thing-connect/` 执行：

```sh
npm --prefix user-server/user-web ci
npm --prefix user-server/user-web run dev
```

打开 `http://localhost:5174/login`。本地业务服务使用默认端口；代理配置见 `vite.config.ts`。生产构建使用 `./build.sh user-server`，输出到 `user-server/static/app`。只部署源 HTML 无法运行控制台。

```sh
npm --prefix user-server/user-web run check
```

浏览器验收使用 Chromium 和模拟业务响应，覆盖用户控制台、公开页面、H5 和独立播放器。全新检出时，在 `thing-connect/` 构建测试要读取的产物，然后执行验收。公开页面语言测试使用项目 Go 工具链渲染页面。

```sh
npm ci
npm run build:css
npm --prefix user-server/user-web ci
npm --prefix user-server/user-web run build
npm --prefix ../thing-connect-client ci
npm --prefix ../thing-connect-client run build:player
npm --prefix ../thing-connect-client run build:h5
cd user-server/user-web
npx playwright install chromium
npm run test:browser
```

在 `user-server/user-web/` 可用 `npm run test:browser -- layout` 单独复现布局验收，用 `npm run test:browser -- interactions` 执行其余用户端套件。不带参数会执行全部套件。Linux 缺少浏览器系统库时，使用 `npx playwright install --with-deps chromium`。

需要可解析的 `playwright` 包及 Chromium；已有独立安装时可通过 `PLAYWRIGHT_MODULE` 指定模块路径、`PLAYWRIGHT_CHROMIUM` 指定浏览器可执行文件。截图与各测试组日志存入仓库的 `output/playwright/`；汇总报告为 `acceptance-report.html`，结构化结果为 `acceptance-browser-results.json`。

媒体单元测试使用 SDK 替身，验证流 ID、权限延迟回调和资源释放。真实音视频、微信小程序宿主、人机验证供应商与邮件投递需要对应环境单独验收。
