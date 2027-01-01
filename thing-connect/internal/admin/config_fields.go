package admin

import (
	"strings"

	"thing-connect/internal/config"
	alisms "thing-connect/internal/sms/aliyun"
)

func defaultConfigFields(namespace, key string) []ConfigFieldDefinition {
	if key == "web.language" && (namespace == "user-server" || namespace == "ai-server" || namespace == "call-server") {
		return []ConfigFieldDefinition{
			selectConfigField("default", "默认语言", []ConfigFieldOption{{Label: "跟随浏览器", Value: "auto"}, {Label: "简体中文", Value: "zh-CN"}, {Label: "English", Value: "en"}}),
			booleanConfigField("allow_switch", "允许用户切换语言", "开启时优先使用用户手动选择；关闭时使用本服务默认语言。发布后在下次打开页面时生效。"),
		}
	}
	if namespace == "push-server" && key == "wechat.notifications" {
		return notificationFields()
	}
	fields := map[string][]ConfigFieldDefinition{
		definitionID("push-server", "event.delivery_policy"): {
			booleanConfigField("enabled", "启用异常事件", "关闭后旧事件不会补发。"), numberConfigField("event_ttl_seconds", "报警有效期（30–600 秒）"), numberConfigField("source_capacity", "来源待发容量（32–1000000）"), numberConfigField("delivery_capacity", "微信待发容量（32–1000000）"), numberConfigField("wechat_requests_per_second", "每个 AppID 每秒发送预算（1–10000）"), numberConfigField("source_max_attempts", "来源投递次数（1–10，含首次）"),
		},
		definitionID("user-server", "web.site"): {
			textConfigField("name", "站点名称", "最多 40 个字符，用于首页与开发板页面的品牌名称。"),
			optionalConfigField(textConfigField("name_en", "英文站点名称", "留空时沿用站点名称；发布后在下次打开页面时生效。")),
			optionalConfigField(textConfigField("public_url", "站点网址", "HTTPS 根地址，用于规范链接、分享信息与站点地图；留空时不生成绝对链接。")),
		},
		definitionID("user-server", "web.navigation"): {{Path: []string{"links"}, Label: "顶部导航链接", Description: "最多 3 个；按列表顺序展示，统一在新标签页打开。未配置或全部停用时隐藏。", Kind: "navigation_links"}},
		definitionID("device-server", "device.code_policy"): {
			textConfigField("code_ttl", "设备验证码有效期", "例如 190s 表示 190 秒"),
			textConfigField("rate_limit_window", "单设备限频周期", "例如 190s"),
			numberConfigField("rate_limit_max_hits", "单设备周期内最多申请次数"),
			textConfigField("ip_rate_limit_window", "单 IP 限频周期", "例如 60s"),
			numberConfigField("ip_rate_limit_max_fingerprints", "单 IP 周期内最多设备数"),
			numberConfigField("global_max_pending_codes", "全局待验证数量上限"),
		},
		definitionID("device-server", "device.token_policy"): {
			textConfigField("token_expiry", "设备登录有效期", "例如 168h 表示 7 天"),
		},
		definitionID("device-server", "mqtt.broker_api"): {
			optionalConfigField(textConfigField("url", "EMQX 管理接口地址", "例如 http://127.0.0.1:18083；留空时不自动核对在线状态，丢失连接事件后需人工处理")),
			optionalConfigField(textConfigField("api_key", "API Key", "EMQX 控制台“系统设置 - API 密钥”中创建，只需查看客户端的权限")),
			optionalConfigField(secretConfigField("api_secret", "API Secret", "默认隐藏，点击眼睛查看原值")),
		},
		definitionID("device-server", "mqtt.ack_policy"): mqttACKFields(),
		definitionID("user-server", "mqtt.ack_policy"):   mqttACKFields(),
		definitionID("device-server", "mqtt.connection"): mqttConnectionFields(),
		definitionID("user-server", "mqtt.connection"):   mqttConnectionFields(),
		definitionID("voip-server", "mqtt.connection"):   mqttConnectionFields(),
		definitionID("voip-server", config.VoipCancelConfigKey): {
			booleanConfigField("enabled", "启用有界撤销调度", "所有 VoIP 实例完成升级和迁移后启用。发布后需重启 VoIP 服务。"),
			{Path: []string{"command_devices"}, Label: "切换到命令通道的设备版本", Description: "仅登记实验室已验证的板型和固件版本组合。空列表时全部使用原通知通道。", Kind: "voip_command_devices"},
		},

		definitionID("call-server", "mqtt.connection"): mqttConnectionFields(),
		definitionID("user-server", "smtp"): {
			booleanConfigField("enabled", "启用邮件服务", ""),
			requiredWhenEnabled(textConfigField("host", "SMTP 服务器地址", "")),
			requiredWhenEnabled(numberConfigField("port", "端口")),
			requiredWhenEnabled(selectConfigField("tls_mode", "加密方式", []ConfigFieldOption{
				{Label: "自动选择", Value: "auto"},
				{Label: "直接使用 TLS", Value: "implicit_tls"},
				{Label: "连接后升级为 TLS（STARTTLS）", Value: "starttls"},
			})),
			optionalConfigField(textConfigField("username", "登录账号", "")),
			requiredWhenEnabled(textConfigField("from", "发件人地址", "例如 ThingConnect <noreply@example.com>")),
			requiredWhenEnabled(secretConfigField("password", "登录密码或授权码", "默认隐藏，点击眼睛查看原值")),
		},
		definitionID("user-server", "captcha"): captchaConfigFields(),
		definitionID("user-server", alisms.ConfigKey): {
			booleanConfigField("enabled", "启用短信验证码", "用户服务必须启用网易易盾人机验证。"),
			requiredWhenEnabled(textConfigField("sign_name", "已审核的短信签名", "")),
			requiredWhenEnabled(textConfigField("registration_template", "注册模板编号", "SMS_ 开头的模板编号")),
			requiredWhenEnabled(textConfigField("reset_template", "找回密码模板编号", "两个用途可以配置同一已审核模板")),
			requiredWhenEnabled(textConfigField("code_parameter", "验证码变量名", "例如 code")),
			requiredWhenEnabled(secretConfigField("access_key_id", "AccessKey ID", "保存后仅可替换。轮换时请一并填写 AccessKey Secret。")),
			requiredWhenEnabled(secretConfigField("access_key_secret", "AccessKey Secret", "保存后仅可替换。轮换时请一并填写 AccessKey ID。")),
		},
		definitionID("user-server", "email.code_ttl"): {
			textConfigField("duration", "验证码有效期", "默认 5m，即 5 分钟"),
		},
		definitionID("user-server", "email.send_rate_limit"): sendLimitFields("max_per_email", "单邮箱"),
		definitionID("user-server", "sms.send_rate_limit"):   sendLimitFields("max_per_phone", "单手机号"),
		definitionID("user-server", "user.default_bind_quota"): {
			numberConfigField("quota", "每位新用户可绑定设备数"),
		},
		definitionID("user-server", "user.bind_attempt_policy"): {
			textConfigField("window", "失败统计周期", "例如 10m；验证码绑定和设备 ID 绑定的失败次数合并统计"),
			numberConfigField("max_failures", "周期内最多失败次数"),
			textConfigField("cooldown", "冷却时间", "例如 1h；达到上限后该用户在冷却期内不能绑定设备"),
		},
		definitionID("user-server", "user.device_share_policy"): {
			deviceShareTTLField(),
		},
		definitionID("user-server", "user.token_policy"): {
			textConfigField("token_expiry", "用户登录有效期", "例如 168h 表示 7 天"),
		},
		definitionID("recognition-server", "mqtt.connection"): mqttConnectionFields(),
		definitionID("recognition-server", "recognition.models"): {
			textConfigField("base_url", "百炼对话/总结接口（OpenAI 兼容）", "默认 https://dashscope.aliyuncs.com/compatible-mode/v1；供声音检测（qwen3-omni-flash）与会议纪要总结（qwen-plus / qwen-max）共用，具体模型在「识别类型」中配置"),
			textConfigField("asr_base_url", "百炼文件转写接口（ASR）", "默认 https://dashscope.aliyuncs.com；供长录音异步转写使用，转写模型（如 qwen-audio-3.1-asr-flash-filetrans）在「识别类型」中配置"),
			textConfigField("tts_url", "百炼语音合成接口（TTS）", "默认 https://dashscope.aliyuncs.com/api/v1/services/aigc/multimodal-generation/generation；供声音检测语音播报使用"),
			textConfigField("tts_model", "语音合成模型（TTS）", "默认 qwen3-tts-flash，仅用于声音检测语音播报"),
			secretConfigField("api_key", "百炼主 API Key", "上述接口默认共用此密钥，仅保存在服务端"),
			optionalConfigField(secretConfigField("asr_api_key", "文件转写独立 API Key（可选）", "仅当文件转写使用独立百炼工作空间密钥时填写，留空自动复用主 API Key")),
			optionalConfigField(textConfigField("vision_base_url", "AI 识图多模态接口（可选）", "OpenAI 兼容接口地址，留空自动复用上方对话/总结接口；识图模型在「识别类型」中配置")),
			optionalConfigField(secretConfigField("vision_api_key", "AI 识图独立 API Key（可选）", "仅当识图使用独立密钥或独立服务商时填写，留空自动复用主 API Key")),
		},
		definitionID("recognition-server", "recognition.storage"): {
			booleanConfigField("enabled", "启用私有对象存储", "启用后支持 AI 会议纪要与声音检测原声留存，请务必使用私有读 Bucket"),
			requiredWhenEnabled(textConfigField("endpoint", "OSS Endpoint", "HTTPS 地址，例如 https://oss-cn-shenzhen.aliyuncs.com")),
			requiredWhenEnabled(textConfigField("region", "区域", "例如 cn-shenzhen（阿里云 OSS 填 cn-shenzhen 或 oss-cn-shenzhen 均可）")),
			requiredWhenEnabled(textConfigField("bucket", "Bucket", "私有读对象存储桶名称，禁止开启公网读权限")),
			requiredWhenEnabled(secretConfigField("access_key_id", "AccessKey ID", "建议使用最小权限 RAM 子账号，保存后仅可替换")),
			requiredWhenEnabled(secretConfigField("access_key_secret", "AccessKey Secret", "保存后仅可替换，更换存储地址或 Bucket 时需重新填写")),
			optionalConfigField(textConfigField("key_prefix", "对象前缀", "默认 recognition")),
			booleanConfigField("force_path_style", "使用路径形式地址", "阿里云 OSS 保持关闭（自动 Virtual-Host）；自建 MinIO 可开启"),
			numberConfigField("signed_url_ttl_seconds", "用户签名链接有效期（60–900 秒）"),
			numberConfigField("asr_url_ttl_seconds", "转写签名链接有效期（600–14400 秒）"),
		},
		definitionID("ai-server", "ai.role_policy"): {
			textConfigField("default_role_id", "默认 AI 角色 ID", ""),
			textConfigField("base_url", "AI 服务地址", ""),
			textConfigField("base_role_url", "AI 角色服务地址", ""),
		},
		definitionID("ai-server", "ai.resource_policy"): {
			numberConfigField("resource_quota.mcp", "每台设备 MCP 资源上限"),
			numberConfigField("resource_quota.device_plugin", "每台设备插件上限"),
			numberConfigField("resource_quota.kb", "每台设备知识库上限"),
			resourceRefsConfigField("default_resources.mcp", "默认 MCP 资源", "每项同时填写云端资源 ID 和后台展示名称"),
			resourceRefsConfigField("default_resources.device_plugin", "默认设备插件", "每项同时填写云端资源 ID 和后台展示名称"),
			resourceRefsConfigField("default_resources.kb", "默认知识库", "每项同时填写云端资源 ID 和后台展示名称"),
		},
		definitionID("call-server", "call.contact_policy"): {
			numberConfigField("max_contacts_per_device", "每台设备最多联系人数量"),
		},
		definitionID("call-server", "room.policy"): {
			numberConfigField("participant_limit", "房间人数上限（最多 100）"),
			textConfigField("empty_ttl", "空房保留时间", "例如 15s、5m、24h"),
			textConfigField("presence_heartbeat", "设备续租周期", "例如 15s、5m、24h"),
			textConfigField("presence_lease", "在线租约时间", "例如 15s、5m、24h"),
			textConfigField("code_cooldown", "房间号冷却时间", "例如 15s、5m、24h"),
			textConfigField("command_ttl", "通知有效期", "例如 15s、5m、24h"),
			textConfigField("token_timeout", "获取连接凭证超时", "例如 15s、5m、24h"),
		},
		definitionID("call-server", "call.room_policy"): {
			numberConfigField("room_ttl_hours", "接听后保留时间（小时）"),
			numberConfigField("ring_ttl_seconds", "振铃时间（15–600 秒）"),
			offlineGraceField(),
		},
		definitionID("common", "tirtc"): {
			optionalConfigField(textConfigField("endpoint", "服务地址", "使用默认地址时可留空")),
			blockingConfigField(textConfigField("app_id", "应用 ID", "")),
			blockingConfigField(requiredSecretConfigField("access_key_id", "Access Key ID", "默认隐藏，点击眼睛查看原值")),
			blockingConfigField(requiredSecretConfigField("secret_key_id", "Secret Key ID", "默认隐藏，点击眼睛查看原值")),
		},
		definitionID("system", "ota.storage"): {
			booleanConfigField("enabled", "启用固件直传", "关闭后仍可填写外部 HTTP 或 HTTPS 下载地址"),
			requiredWhenEnabled(textConfigField("endpoint", "OSS Endpoint", "HTTP 或 HTTPS 服务地址，例如 https://oss-cn-shenzhen.aliyuncs.com")),
			textConfigField("region", "区域", "例如 cn-shenzhen 或 auto（阿里云 OSS 填 cn-shenzhen 或 oss-cn-shenzhen 均可）"),
			requiredWhenEnabled(textConfigField("bucket", "Bucket", "对象存储桶名称")),
			requiredWhenEnabled(textConfigField("access_key_id", "AccessKey ID", "")),
			secretConfigField("access_key_secret", "AccessKey Secret", ""),
			optionalConfigField(textConfigField("key_prefix", "对象前缀", "")),
			booleanConfigField("force_path_style", "使用路径形式地址", "阿里云 OSS 保持关闭（自动 Virtual-Host）；自建 MinIO 可开启"),
			requiredWhenEnabled(textConfigField("public_base_url", "下载地址前缀", "完整 HTTP 或 HTTPS 地址")),
			numberConfigField("max_file_bytes", "最大固件字节数"),
		},
		definitionID("system", "mfa.policy"): {
			booleanConfigField("enabled", "启用管理员双重验证", "启用后，未绑定的管理员下次登录时需要绑定身份验证器"),
		},
		definitionID("system", "admin.session_policy"): {
			textConfigField("access_ttl", "访问凭证有效期", "例如 15m"),
			textConfigField("refresh_ttl", "免登录续期有效期", "例如 168h 表示 7 天"),
			numberConfigField("max_sessions", "每位管理员最多同时登录设备数"),
			textConfigField("login_window", "密码失败统计周期", "例如 15m"),
			numberConfigField("login_max_attempts", "周期内最多密码失败次数"),
			textConfigField("mfa_window", "双重验证失败统计周期", "例如 5m"),
			numberConfigField("mfa_max_attempts", "周期内最多验证失败次数"),
		},
	}
	return append([]ConfigFieldDefinition(nil), fields[definitionID(namespace, key)]...)
}

func mqttACKFields() []ConfigFieldDefinition {
	return []ConfigFieldDefinition{textConfigField("timeout", "消息确认超时时间", "例如 5s")}
}

func mqttConnectionFields() []ConfigFieldDefinition {
	return []ConfigFieldDefinition{
		blockingConfigField(textConfigField("broker", "Broker 地址", "例如 mqtt://broker.example.com:1883 或 mqtts://broker.example.com:8883")),
		blockingConfigField(selectConfigField("auth_mode", "认证方式", []ConfigFieldOption{
			{Label: "Username（推荐）", Value: "username"},
			{Label: "固定 ClientID", Value: "clientid"},
		})),
		optionalConfigField(textConfigField("username", "MQTT 用户名", "Username 认证时填写；固定 ClientID 认证时留空")),
		optionalConfigField(textConfigField("client_id", "固定 ClientID", "固定 ClientID 认证时填写；Username 认证时留空")),
		blockingConfigField(requiredSecretConfigField("password", "MQTT 密码", "默认隐藏，点击眼睛查看原值")),
	}
}

func captchaConfigFields() []ConfigFieldDefinition {
	return []ConfigFieldDefinition{
		booleanConfigField("enabled", "启用人机验证", ""),
		requiredWhenEnabled(selectConfigField("provider", "验证服务商", captchaProviderOptions())),
		providerConfigField(requiredWhenEnabled(textConfigField("captcha_id", "CaptchaID", "网易易盾控制台中的验证码 ID")), "yidun"),
		providerConfigField(requiredWhenEnabled(secretConfigField("secret_id", "Secret ID", "默认隐藏，点击眼睛查看原值")), "yidun"),
		providerConfigField(requiredWhenEnabled(secretConfigField("secret_key", "Secret Key", "默认隐藏，点击眼睛查看原值")), "yidun"),
		providerConfigField(requiredWhenEnabled(textConfigField("captcha_id", "Web 验证码 ID（Captcha ID）", "")), "geetest"),
		providerConfigField(requiredWhenEnabled(secretConfigField("secret_key", "Web 验证码密钥（Captcha Key）", "默认隐藏，点击眼睛查看原值")), "geetest"),
		providerConfigField(optionalConfigField(textConfigField("public_config.mini_program_captcha_id", "小程序验证码 ID", "不使用极验小程序验证时留空")), "geetest"),
		providerConfigField(optionalConfigField(secretConfigField("mini_program_secret_key", "小程序验证码密钥", "填写小程序验证码 ID 时必填")), "geetest"),
		providerConfigField(requiredWhenEnabled(textConfigField("captcha_id", "场景 ID（SceneId）", "")), "aliyun"),
		providerConfigField(requiredWhenEnabled(textConfigField("public_config.prefix", "身份标（Prefix）", "")), "aliyun"),
		providerConfigField(requiredWhenEnabled(selectConfigField("public_config.region", "服务地域", []ConfigFieldOption{{Label: "中国站", Value: "cn"}, {Label: "国际站", Value: "sgp"}})), "aliyun"),
		providerConfigField(requiredWhenEnabled(secretConfigField("secret_id", "AccessKey ID", "默认隐藏，点击眼睛查看原值")), "aliyun"),
		providerConfigField(requiredWhenEnabled(secretConfigField("secret_key", "AccessKey Secret", "默认隐藏，点击眼睛查看原值")), "aliyun"),
		providerConfigField(requiredWhenEnabled(textConfigField("captcha_id", "验证码应用 ID（CaptchaAppId）", "")), "tencent"),
		providerConfigField(requiredWhenEnabled(secretConfigField("secret_id", "腾讯云 SecretId", "默认隐藏，点击眼睛查看原值")), "tencent"),
		providerConfigField(requiredWhenEnabled(secretConfigField("secret_key", "腾讯云 SecretKey", "默认隐藏，点击眼睛查看原值")), "tencent"),
		providerConfigField(requiredWhenEnabled(secretConfigField("app_secret_key", "验证码应用密钥（AppSecretKey）", "默认隐藏，点击眼睛查看原值")), "tencent"),
		providerConfigField(optionalConfigField(textConfigField("public_config.mini_program_captcha_id", "小程序验证码 AppID", "不使用腾讯云小程序验证时留空")), "tencent"),
		providerConfigField(optionalConfigField(secretConfigField("mini_program_secret_key", "小程序验证码 AppSecretKey", "填写小程序验证码 AppID 时必填")), "tencent"),
	}
}

func textConfigField(path, label, description string) ConfigFieldDefinition {
	return ConfigFieldDefinition{Path: strings.Split(path, "."), Label: label, Description: description, Kind: "text", Required: true}
}

func booleanConfigField(path, label, description string) ConfigFieldDefinition {
	field := textConfigField(path, label, description)
	field.Kind = "boolean"
	return field
}

func offlineGraceField() ConfigFieldDefinition {
	field := numberConfigField("offline_grace_seconds", "离线宽限期（15–3600 秒，0 关闭）")
	*field.Min = 0
	return field
}

func numberConfigField(path, label string) ConfigFieldDefinition {
	field := textConfigField(path, label, "")
	field.Kind = "number"
	minimum := float64(1)
	field.Min = &minimum
	return field
}

func selectConfigField(path, label string, options []ConfigFieldOption) ConfigFieldDefinition {
	field := textConfigField(path, label, "")
	field.Kind = "select"
	field.Options = options
	return field
}

func resourceRefsConfigField(path, label, description string) ConfigFieldDefinition {
	field := textConfigField(path, label, description)
	field.Kind = "resource_refs"
	field.Required = false
	return field
}

func secretConfigField(path, label, description string) ConfigFieldDefinition {
	field := textConfigField(path, label, description)
	field.Kind = "password"
	field.Secret = true
	field.Required = false
	return field
}

func requiredSecretConfigField(path, label, description string) ConfigFieldDefinition {
	field := secretConfigField(path, label, description)
	field.Required = true
	return field
}

func optionalConfigField(field ConfigFieldDefinition) ConfigFieldDefinition {
	field.Required = false
	return field
}

func requiredWhenEnabled(field ConfigFieldDefinition) ConfigFieldDefinition {
	field.Required = false
	field.RequiredWhenEnabled = true
	return field
}

func blockingConfigField(field ConfigFieldDefinition) ConfigFieldDefinition {
	field.Blocking = true
	return field
}

func providerConfigField(field ConfigFieldDefinition, providers ...string) ConfigFieldDefinition {
	field.Providers = providers
	return field
}

func notificationFields() []ConfigFieldDefinition {
	suggested := numberConfigField("suggested_seconds", "设置页建议间隔（秒）")
	zero := float64(0)
	suggested.Min = &zero
	fields := []ConfigFieldDefinition{
		optionalConfigField(textConfigField("app_id", "小程序 AppID", "填写接收提醒的小程序 AppID")),
		secretConfigField("app_secret", "小程序 AppSecret", "仅在服务端使用，更换 AppID 时同步更换密钥"),
		optionalConfigField(textConfigField("page", "通知跳转页", "填写已发布的小程序页面路径，服务端追加 ref 参数；留空则省略跳转页")),
		suggested, numberConfigField("max_attempts", "明确可重试时最多尝试次数（1–10）"), numberConfigField("backlog_seconds", "投递积压告警阈值（秒）"),
	}
	prefix := "alarm."
	fields = append(fields, booleanConfigField(prefix+"enabled", "启用 AI 异常提醒", "开启前请配置模板及字段"))
	for _, f := range []struct{ id, label, help string }{
		{"template_id", "长期模板 ID", "异常事件共用一个长期模板"},
		{"label_key", "模型标签字段", "仅填写获批的自由文本字段（如 thing5）；模板 27919 留空，标签在提醒详情展示"},
		{"time_key", "报警时间字段", "例如 time1，留空省略"},
		{"device_key", "设备编号字段", "例如 character_string4，留空省略"},
		{"hint_key", "提示说明字段", "例如 enum_string3，留空省略"},
		{"hint", "提示说明值", "使用模板允许的值"},
		{"location_key", "所在位置字段", "例如 enum_string2，留空省略"},
		{"location", "所在位置值", "使用模板允许的值"},
	} {
		fields = append(fields, optionalConfigField(textConfigField(prefix+f.id, f.label, f.help)))
	}
	return fields
}

func deviceShareTTLField() ConfigFieldDefinition {
	field := numberConfigField("invite_ttl_minutes", "邀请有效期（分钟）")
	field.Description = "1–1440 分钟，仅影响发布后生成的邀请"
	return field
}

func sendLimitFields(target, label string) []ConfigFieldDefinition {
	return []ConfigFieldDefinition{
		textConfigField("window", "统计周期", "例如 15m，注册与找回密码共用"),
		numberConfigField(target, label+"周期上限"),
		numberConfigField("max_per_ip", "单 IP 周期上限"),
		textConfigField("cooldown", label+"冷却时间", "例如 60s"),
		numberConfigField("max_per_target_day", label+" 24 小时上限"),
		numberConfigField("max_per_ip_day", "单 IP 24 小时上限"),
		numberConfigField("max_per_minute", "渠道每分钟上限"),
		numberConfigField("max_per_day", "渠道 24 小时上限"),
	}
}
