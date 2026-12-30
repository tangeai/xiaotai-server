# 交互与布局

[断言及覆盖状态](../req-coverage.md) · [执行环境](../README.md)

| 用例 | 需求 | 层级 | 前置 | 步骤 | 预期 | 脚本 |
|---|---|---|---|---|---|---|
| <a id="tc-srv-ui-001"></a>TC-SRV-UI-001 | REQ-UI-01 | L0 | 320px 中文视口 | 把个人页入口和退出、解绑确认文字放大到1.6倍 | 入口与箭头不碰撞，弹窗居中，按钮等宽且至少44×44px，文本不溢出 | [`taro-console.browser.cjs`](../../../thing-connect-client/tests/taro-console.browser.cjs) |
| <a id="tc-srv-ui-002"></a>TC-SRV-UI-002 | REQ-UI-01 | L1 | Chromium、WebKit 和双语播放器 | 触摸打开对讲、按键、抽屉及重置，按 Tab 与 Escape | 初始标题无框，按钮等宽，键盘可见焦点并能退出 | [`player-control-safety.cjs`](../../../thing-connect-client/tests/player-control-safety.cjs) |
| <a id="tc-srv-ui-003"></a>TC-SRV-UI-003 | REQ-UI-01 | L1 | 320px、中英文长文、13码点设备名 | 全页放大1.6倍，逐控件量边界与热区 | 不裁剪碰撞，按钮和关闭热区至少44×44px，全站确认初始标题聚焦 | [`taro-console.browser.cjs`](../../../thing-connect-client/tests/taro-console.browser.cjs) |
