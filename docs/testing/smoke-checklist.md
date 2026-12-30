# L0 冒烟清单

每次 PR 和发版前在仓库根运行 `bash docs/testing/smoke.sh`。按[环境说明](README.md)安装依赖。任一失败或跳过均须排查，记录提交、命令、失败用例及脱敏日志。下表仅列可离线阻断的场景，另查[覆盖缺口](req-coverage.md)和独立 L2 结果。

| 用例 | 需求 | 操作 | 通过条件 |
|---|---|---|---|
| [TC-SRV-AUTH-001](test-cases/AUTH.md#tc-srv-auth-001) | REQ-AUTH-01 | 按邮箱、手机登录，重置后用新旧密码重试 | 英文只显示邮箱，手机号带人机凭证，旧密码被拒，新密码进入设备页 |
| [TC-SRV-AUTH-008](test-cases/AUTH.md#tc-srv-auth-008) | REQ-AUTH-03、REQ-ME-01 | 核对我的账号并进入全部识别记录，返回后取消退出再确认退出，模拟并发过期 | 取消保留会话，确认清会话并回登录，同时过期只跳转一次 |
| [TC-SRV-DEV-001](test-cases/DEV.md#tc-srv-dev-001) | REQ-DEV-01 | 首屏失败后重试，手动刷新，再进功能页后退 | 失败不误报空列表，状态点更新，后退不重复拉取，分享卡可进播放器 |
| [TC-SRV-DEV-004](test-cases/DEV.md#tc-srv-dev-004) | REQ-DEV-02 | 用两种链接恢复登录，取消再手动确认绑定 | 正确预填，取消不循环，确认才提交，错误值不预填 |
| [TC-SRV-DEV-007](test-cases/DEV.md#tc-srv-dev-007) | REQ-DEV-03 | 扫码登录，重复进入，切换账号，打开过期邀请 | 同会话仅提交一次，切号阻止误领，过期明确提示 |
| [TC-SRV-DEV-010](test-cases/DEV.md#tc-srv-dev-010) | REQ-DEV-04 | 展开更多，进入访客角色，再模拟撤权 | 主人可分享、管理和解绑，访客的分享操作仅限退出，角色页无写入口，撤权清空角色 |
| [TC-SRV-LIVE-001](test-cases/LIVE.md#tc-srv-live-001) | REQ-LIVE-01、REQ-LIVE-02 | 切静音，横屏点舞台，断线再模拟403 | 声音状态切换，HUD 显隐，断线末帧模糊，按1/2/4秒退避，403仅返回列表 |
| [TC-SRV-TALK-001](test-cases/TALK.md#tc-srv-talk-001) | REQ-TALK-01 | 单击开关对讲，注入释放超时再重连 | 停止胶囊随状态变化，释放失败锁定，重连不自行开麦 |
| [TC-SRV-CTRL-001](test-cases/CTRL.md#tc-srv-ctrl-001) | REQ-CTRL-01、REQ-CTRL-03 | 同时按下，在199和200ms采样，注入错配及匹配失败回执，再松手 | 仅200ms发送首次续期，错配不消耗请求，匹配失败仅停对应键，另一键停止一次 |
| [TC-SRV-CTRL-004](test-cases/CTRL.md#tc-srv-ctrl-004) | REQ-CTRL-02 | 同一输入滑切方向再释放 | 滑切直接切至新方向，中间不发停止，结束仅停当前方向 |
| [TC-SRV-AI-004](test-cases/AI.md#tc-srv-ai-004) | REQ-AI-03 | 进入历史，点击列表项并读取回答 | 详情带引用头，示例回答可见，两页均有 AI 提示，底 #EEF5FC、边 #CFE2F5、徽标底 #2563EB |
| [TC-SRV-REC-003](test-cases/REC.md#tc-srv-rec-003) | REQ-REC-02 | 打开全部识别记录，再进入详情 | 列表和详情均显示 AI 来源及仅供参考说明，底 #EEF5FC、边 #CFE2F5、徽标底 #2563EB |
| [TC-SRV-UI-001](test-cases/UI.md#tc-srv-ui-001) | REQ-UI-01 | 把个人页入口和退出、解绑确认文字放大到1.6倍 | 入口与箭头不碰撞，弹窗居中，按钮等宽且至少44×44px，文本不溢出 |
| [TC-SRV-ADMIN-001](test-cases/ADMIN.md#tc-srv-admin-001) | REQ-ADMIN-01 | 并发返回401、刷新失败，解析角色继承 | 仅一次刷新，失败清会话，禁用角色与循环不继续继承 |
| [TC-SRV-REL-001](test-cases/REL.md#tc-srv-rel-001) | REQ-REL-01 | 读取版本规则，输入正式版、候选版、缺段、含路径值及128和129字符版本 | 合法样例最长128字符，超长拒绝，次版本捕获正确，全程离线 |
