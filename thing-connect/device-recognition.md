# 设备 AI 识别接入

**文档导航** [总览](README.md) | [设备上线](device-integration.md) | [H5 实时](device-h5-live.md) | [微信 VoIP](device-voip.md) | [AI 对讲](device-ai.md) | [设备呼设备](device-call.md) | [多人对讲](device-room.md) | [统一状态机](device-session-model.md) | [二次开发](device-porting.md) | [API Reference](api-reference.md)

AI 识别由独立的 `recognition-server` 提供，与 AI 通话、VoIP、设备通话服务分别部署。同一套 `/v1/recognition/*` 协议承载多条执行流水线：

| 流水线（`pipeline`） | 场景 | 输入与执行流程 | 典型用途 |
|---|---|---|---|
| `audio_direct` | 环境声音检测 | 1–60 秒短音频 → 千问声音理解模型分析 → 可选 TTS 语音合成与微信异常提醒 | 婴儿哭声检测、吵闹检测等实时告警 |
| `audio_asr_llm` | AI 会议纪要 | 完整长录音（Ogg Opus / WAV，按文件大小限制、不限时长）→ 私有 OSS → 异步文件转写（ASR）→ 分段逐字稿落库 → 结构化会议总结（LLM） | 会议录音转写、纪要总结、PDF/文本/原声导出 |
| `image_batch_llm` | AI 识图 | 单请求多图批次上传（1–16 张 JPEG/PNG/WebP）→ 魔数/尺寸校验与 EXIF 剥离 → 私有 OSS → 多模态 VL 整批分析（含 1 次纯文本格式纠错） | 通用看图问答、识物百科、场景描述与安全告警 |

仅用于小程序异常提醒时，声音检测设备按 `audio_direct` 协议提交音频，收到 HTTP 202 后即可结束本次上报。识别服务在分析成功且 `alarm=true` 时登记提醒；设备需要展示识别结果或播放语音时，继续使用下文的任务查询、MQTT 和音频下载流程。[小程序设备提醒接口](api-reference.md#小程序设备提醒)

## 管理与用户配置

管理后台「服务配置 → AI 识别」分为两个页签：

1. **识别类型**：统一创建与维护 `audio_direct`（声音检测）、`audio_asr_llm`（AI 会议纪要）与 `image_batch_llm`（AI 识图）类型。
   - **声音检测**：配置名称、公开说明、模型、提示词、返回内容（文字/语音/文字＋语音）、音色、文件上限（1–5 MiB）、时长上限（1–60 秒）及留存策略（`retention.media_days` 默认 `0` 天即删，设为 `>0` 前须先启用私有 OSS）。
   - **AI 会议纪要**：配置名称、说明、隐私保护（`owner_only`，固定 `true`）、按格式文件大小上限（总上限 ≤ 24 MiB，`ogg` 默认 8 MiB、`wav` 默认 24 MiB，不设时长上限）、ASR 模型与说话人分离、LLM 总结开关/模型/提示词/结构化输出模板（`FormatSpec` / `rich_doc`）/输入字节上限、用户端回放与下载开关（原声回放、原声下载、PDF 导出、文本稿导出），以及原声与结果留存天数（`media_days` 支持 `0` 天即删；`result_days` 为 `0` 表示长期保留，非 `0` 时须 ≥ `media_days`）。
   - **AI 识图**：配置名称、说明、隐私保护（`owner_only`，默认 `true`，管理员可按方案关闭）、单批张数上限（默认 9、硬上限 16）、单图上限（默认 4 MiB、硬上限 10 MiB）、批次总上限（默认 24 MiB）、允许图片格式（`jpeg`/`png`/`webp`）、视觉模型（默认 `qwen3-vl-plus`）、提示词、`details` 输出模板（`FormatSpec` / `rich_doc`，修改结构自动递增 `schema_version`）、`critical` 警告置信度门槛（默认 `0.8`）、格式纠错失败降级开关（默认 `failed`，开启后降级为 `partial_failed` 保留纯文本）、模型拉图签名 TTL（默认 300 秒，范围 60–600 秒）、用户端原图查看/下载开关及原图/结果留存天数（默认 30 / 90 天）。预置「通用看图（默认）」「识物百科」「场景描述」三个默认停用模板，管理员启用后对用户可见。
   - 所有类型均走保存并生成不可变版本快照 → 启停开关流程；编辑不影响在途与历史任务，停用类型阻止新任务与尚未领取的子阶段。
2. **服务配置**：配置 `recognition.models`（千问兼容接口地址、异步文件转写根地址 `asr_base_url`、TTS 地址与模型、主 `api_key`、可选独立 `asr_api_key` 及可选 AI 识图独立 `vision_base_url`/`vision_api_key`，留空自动复用主配置）、`recognition.storage`（AI 识别私有读 OSS 桶，带「测试连接」一键校验 Put/PresignGet/Delete 权限）以及 `mqtt.connection`。模型密钥与 OSS 凭证不下发设备，不进入用户接口。参考[千问 Omni](https://help.aliyun.com/en/model-studio/qwen-omni)及[千问 TTS](https://help.aliyun.com/en/model-studio/qwen-tts-api)。

用户设备卡片中的「AI 识别」默认关闭。用户可在同一页面进入「查看识别记录」，并按场景分组开启环境声音检测（多选 + 排序）、AI 会议纪要与 AI 识图（主人和有效分享用户可共同配置，异常提醒由每个账号单独授权。开启隐私保护的会议和识图只向访客开放本次领取后产生的记录）。后台可以禁止设备使用或分别调整月识别次数上限（`monthly_limit`）、月会议录音秒数上限（`monthly_audio_seconds`）与月识图张数上限（`monthly_image_limit`），不覆盖用户开关和选择。

## 设备接口

服务根地址使用服务发现的可选 `recognition-srv`；未提供时不能推断 AI 通话服务支持识别。统一代理部署可以使用站点根地址。所有设备请求使用 `Authorization: Bearer <mqtt_token>`，临时设备凭证（`tmp_`）不能使用。

| 方法与路径 | 内容 |
|---|---|
| `GET /v1/recognition/config` | 读取设备声音检测配置（顶层 `policy.schemes`、`schemes`、`upload_limits`、`effective_enabled` 仅含 `audio_direct`）以及已选会议纪要/识图流水线的精简 `pipelines` 摘要 |
| `POST /v1/recognition/device/negotiate` | 上报设备支持的流水线与音频/图片格式能力，返回匹配类型及首选/可接受格式与字节/张数上限 |
| `POST /v1/recognition/requests` | multipart 上传并受理异步任务（`media_type=image` 走 `image_batch_llm`；音频省略 `scheme_id` 走 `audio_direct`，显式传 `scheme_id` 走 `audio_asr_llm`） |
| `GET /v1/recognition/requests/:request_id` | 查询任务当前快照（含 `public_id`、`duration_ms`、`results[]` 及阶段状态） |
| `GET /v1/recognition/requests?cursor=0` | 按创建序号递增补查任务，每页最多 50 条，返回 `items`/`next_cursor` |
| `GET /v1/recognition/requests/:request_id/segments?cursor=0` | 按句序分段拉取长音频逐字稿，每页最多 100 句 |
| `GET /v1/recognition/requests/:request_id/audio/:item_id` | 鉴权下载完整 WAV 合成语音，响应不缓存 |

> [!IMPORTANT]
> 为兼容老固件的 2048 字节配置响应上限与按 `policy.schemes` 条数计额度的逻辑，设备调用 `GET /v1/recognition/config` 时，顶层 `policy.schemes`、`schemes`、`effective_enabled` 与 `upload_limits` 仅返回并聚合已选中的 `audio_direct`（声音检测）方案，且不回传 `capabilities`；已选中的 `audio_asr_llm`（AI 会议纪要）与 `image_batch_llm`（AI 识图）仅在 `pipelines.<pipeline>` 中返回精简的 `effective_enabled` 与 `schemes` 摘要，完整格式与上传上限统一通过 `POST /v1/recognition/device/negotiate` 协商获取。用户端 `GET /v1/recognition/devices/:device_id/config` 仍返回全部可见方案、完整 `pipelines` 与 `capabilities`。

### 场景一：环境声音检测（`audio_direct`）

设备依据 `effective_enabled` 决定是否上传，不能只检查用户开关。上传省略 `scheme_id`，接受一个 PCM S16LE 原始音频文件或 16 位 PCM WAV，1–60 秒、8–48 kHz、1–2 声道。原始 PCM 不带文件头、不压缩、不重采样，双声道按采样帧交错排列；服务端只为原始 PCM 补 44 字节 WAV 文件头再交给模型。平台单文件上限 5 MiB（原始 PCM 按文件字节数加 44 字节计算），实际还受所选各类型更小的文件和时长上限限制。

| multipart 字段 | 说明 |
|---|---|
| `request_id` | 设备范围内唯一，1–64 位字母、数字、下划线或连字符 |
| `config_revision` | 配置响应中的 `policy.revision` |
| `media_type` | 固定 `audio` |
| `audio_format` | 原始 PCM 必填 `pcm_s16le`；WAV 可填 `wav`，省略时按 WAV 校验 |
| `sample_rate` | 原始 PCM 必填整数采样率（Hz），8000–48000；WAV 不填写 |
| `channels` | 原始 PCM 必填 `1` 或 `2`；WAV 不填写 |
| `files` | 单个音频文件；PCM 使用 `application/octet-stream`，WAV 使用 `audio/wav` |

```bash
curl "$RECOGNITION_SERVER/v1/recognition/requests" \
  -H "Authorization: Bearer $DEVICE_TOKEN" \
  -F 'request_id=audio_000001' \
  -F 'config_revision=1' \
  -F 'media_type=audio' \
  -F 'audio_format=pcm_s16le' \
  -F 'sample_rate=16000' \
  -F 'channels=1' \
  -F 'files=@recording.pcm;type=application/octet-stream'
```

### 场景二：AI 会议纪要（`audio_asr_llm`）

1. **能力协商**：设备上线或收到配置变更通知后调用 `POST /v1/recognition/device/negotiate`，声明支持的流水线与音频封装格式（推荐 16 kHz 单声道 Ogg Opus，其次 16 kHz 单声道 WAV PCM16），获取 `config_revision`、已启用会议纪要类型清单与各格式最大字节上限。
2. **文件上传**：调用同一 `POST /v1/recognition/requests` 并显式传递 `scheme_id`：

| multipart 字段 | 说明 |
|---|---|
| `request_id` | 设备范围内唯一，1–64 位字母、数字、下划线或连字符 |
| `config_revision` | 协商或配置响应中的 `config_revision` / `policy.revision` |
| `scheme_id` | 目标会议纪要类型 ID（须已在设备策略中启用且属于 `audio_asr_llm`） |
| `media_type` | 固定 `audio` |
| `audio_format` | `opus` 或 `pcm_s16le` |
| `container` | `ogg` 或 `wav` |
| `sample_rate` | 采样率（Hz），例如 `16000` |
| `channels` | 声道数，例如 `1` |
| `files` | 单个音频文件；网关请求体上限 25 MiB，单文件硬上限 24 MiB（不限制录音时长） |

```bash
curl "$RECOGNITION_SERVER/v1/recognition/requests" \
  -H "Authorization: Bearer $DEVICE_TOKEN" \
  -F 'request_id=meeting_000001' \
  -F 'config_revision=5' \
  -F 'scheme_id=meeting_01' \
  -F 'media_type=audio' \
  -F 'audio_format=opus' \
  -F 'container=ogg' \
  -F 'sample_rate=16000' \
  -F 'channels=1' \
  -F 'files=@meeting.ogg;type=audio/ogg'
```

服务端对上传连接施加 30 秒读空闲超时与 300 秒总超时，在进程内执行 OggS 页级 CRC-32 / `OpusHead` / Opus 帧时长或 RIFF/WAVE 头校验并精确计量音频时长，随后写入私有 OSS 并返回 HTTP 202。未启用私有 OSS（`recognition.storage.enabled=false`）时，会议纪要协商返回 `effective_enabled=false`，上传返回 `503/50300`。

### 场景三：AI 识图（`image_batch_llm`）

> [!WARNING]
> AI 识图与安全警告结果仅供参考，**该功能不能替代烟雾报警器等专业安防设备**。运维发布、私有 OSS/CORS、方案防误报提示词与灰度配置见 [AI 识图运维与方案配置指南](image-recognition.md)。

1. **能力协商**：设备上线或收到配置变更通知后调用 `POST /v1/recognition/device/negotiate`，声明 `pipelines: ["image_batch_llm"]` 与 `image_formats`（`jpeg`/`png`/`webp`），获取 `config_revision`、已启用识图方案清单及 `accepted_images`（各格式的单图上限、批次最大张数与批次总字节上限）。未启用私有 OSS 或未配置可用视觉模型 Key 时，协商返回 `effective_enabled=false`（或在未启用存储时直接返回 `503/50300`）。
2. **多图上传**：调用同一 `POST /v1/recognition/requests`（仅接受设备 JWT），传入 `media_type=image` 与多个同名 `files` 分段（按 multipart 出现顺序编号 `seq=1..N`）：

| multipart 字段 | 必填 | 说明 |
|---|---|---|
| `request_id` | 是 | 设备范围内唯一，1–64 位字母、数字、下划线或连字符 |
| `config_revision` | 是 | 协商或配置响应中的 `config_revision` / `policy.revision` |
| `media_type` | 是 | 固定 `image` |
| `scheme_id` | 否 | 目标 `image_batch_llm` 方案 ID；省略时选择设备已绑定的首个启用识图方案 |
| `question` | 否 | 用户原话（最多 500 字符），用于自由问答；留空时按方案提示词分析画面 |
| `trigger` | 否 | 触发方式：`manual`（默认）、`voice`、`scheduled`、`motion` |
| `files` | 是 | 1–16 个同名文件分段（受方案 `max_batch_files` 约束，默认 9）；单图默认 ≤ 4 MiB（硬上限 10 MiB），整批 ≤ 24 MiB，完整请求体 ≤ 25 MiB |

```bash
curl "$RECOGNITION_SERVER/v1/recognition/requests" \
  -H "Authorization: Bearer $DEVICE_TOKEN" \
  -F 'request_id=img_000001' \
  -F 'config_revision=8' \
  -F 'scheme_id=image-general' \
  -F 'media_type=image' \
  -F 'trigger=voice' \
  -F 'question=帮我看看桌上有什么？' \
  -F 'files=@photo1.jpg;type=image/jpeg' \
  -F 'files=@photo2.png;type=image/png'
```

服务端在受理阶段执行纯 Go 魔数识别（忽略扩展名与客户端 MIME）、像素尺寸与解码炸弹限制（最小 `16×16`、单边 ≤ `8192 px`、总像素 ≤ 36MP）及截断完整性校验，并强制剥离 EXIF/GPS/XMP/注释元数据（默认保留原分辨率，仅在存在非正常方向标记或长边超过 `4096 px` 时旋正/缩放）。坏图在受理阶段直接返回 `415/41500` 或 `422/42200`，不入队、不扣额度。对象写入私有 OSS 路径 `<key_prefix>/image_batch_llm/<UTC YYYYMMDD>/<device_id>/<public_id>/source/NN.<ext>`；中途写入失败时自动撤销预占并清理已上传对象。

服务端在调用多模态模型时自动注入可信上下文（服务端收到时间、设备绑定名称、设备型号与触发方式），并约束模型对画面内的时间/地点线索仅作标明“推测”的描述。分析任务在独立 `PoolVision` 工作池执行，不阻塞声音检测与音频转写池。

### 幂等与配置版本

首次受理返回 HTTP 202、`code=200` 和 `queued` 任务，不等待推理完成。重试相同 `request_id`、规范化媒体内容及 `config_revision` 返回原任务（HTTP 200），不重复扣量；同编号不同内容或版本返回 `409/40901`。旧配置的新请求同样返回 `409/40901`，设备须刷新配置后再提交。

## 结果、逐字稿与播放

HTTP 与 MQTT 结果均使用 `code/msg/data` 信封。`data` 包含 `public_id`、`request_id`、`device_id`、`pipeline`、`duration_ms`、`status_revision`、`status`、`results[]`、`error`。

- **`audio_direct` 子项**：按用户顺序包含 `item_id`、`order`、`scheme_id`、`scheme_version`、`name`、`pipeline`、`output_mode`、`overall_status`、`status`、`result`、`error`、`speech`。

| 返回方式 | `output_mode` | 设备文字结果 | 语音处理与用量 |
|---|---|---|---|
| 文字 | `text` | 分析成功后返回 `summary`/`alarm`/`labels`/`details` | 从任务受理起 `speech.status=skipped`；不调用 TTS |
| 语音 | `audio` | `result=null`；内部生成分析文字用于合成 | 分析成功后调用 TTS；`ready` 时提供完整 WAV 下载 |
| 文字＋语音 | `text_audio` | 分析完成即返回文字 | 随后调用 TTS，完成后再通知 `ready`；语音失败保留文字 |

- **`audio_asr_llm` 子项**：额外包含 `asr`（`status`、`segment_count`、`diarization`、`error`）与 `summary_stage`（`status`、`output_schema`、`structured_result`、`reason`、`error`）。逐字稿分段独立存储在 `recognition_transcript_segment`，设备可通过 `GET /v1/recognition/requests/:request_id/segments?cursor=0` 分页读取；总结完成后自动提取一句话摘要写入 `results[0].result.summary`。
  - ASR 失败 → `overall_status=failed`；
  - ASR 成功且总结排队/生成中 → `overall_status=processing`（用户已可查看原声与逐字稿）；
  - ASR 成功但总结失败（如超输入上限 `input_limit`）→ `overall_status=partial_failed`（保留已交付的逐字稿与原声）；
  - 任一阶段进入 `unknown` → `overall_status=unknown`（暂停自动重试，防重复扣费）。

- **`image_batch_llm` 子项**：额外包含 `schema_version` 与 `vision_stage`（`status`、`batch_mode`、`schema_version`、`output_schema`、`reason`、`repaired`、`alarm_downgraded`、`fallback_text`、`error`），并冻结受理时的 `scheme_id`、`scheme_version`、`schema_version` 与 `output_schema` 快照。服务端向视觉模型注入的可信上下文包含服务端收到时间、设备名称与设备型号（当前阶段不提供设备位置来源，模型禁止编造地点并须对画面地点推断标明「推测」；位置来源留待后续阶段规划）。所有图片方案共用统一结果外壳 `results[0].result`：
  - `summary`：一句话摘要（列表预览）；
  - `speech_text`：面向设备本地语音播报的简短口语文本（服务端会剥离链接、电话号码样式数字串、控制字符与 Markdown 符号）。图片任务 `speech.status` 固定为 `skipped`、服务端不合成 TTS 音频，任务完成后通过现有 MQTT 完成通知（`channel=recognition`、`type=recognition_result`）与 HTTP 查询下发结果，由设备自行播报 `speech_text`；
  - `alarm`：对象 `{ "level": "none|info|warning|critical", "type": "fire|smoke|fall|water|intrusion|other|...", "reason": "...", "confidence": 0.0-1.0 }`；当 `critical` 置信度低于方案门槛（默认 `0.8`）时自动降级为 `warning` 并置 `vision_stage.alarm_downgraded=true`。`alarm` 与 `speech_text` 均为不可信模型输出，仅用于界面强调与语音提示，不触发自动控制动作，也不触发微信推送；
  - `labels`：标签字符串数组；
  - `details`：方案专属结构化字段（由方案的 `FormatSpec` / `rich_doc` 定义）。
  - 模型输出不合格式时，服务端自动执行 1 次纯文本格式纠错（不重传图片，记入 `recognition_call.stage='vision_repair'`）；仍不合格时默认标为 `failed`，开启降级开关的方案标为 `partial_failed`，在 `vision_stage.fallback_text` 保留模型文本，并将 `result.alarm` 标为 `{"level":"info","type":"unverified","reason":"模型输出未通过格式校验，安全警告未判定，请查看保留原文"}`（不以 `none` 吞掉潜在安全线索）。

MQTT topic 沿用 `device/sn_{device_id}/notify`，QoS1、`retain=false`，`channel=recognition`，`type=recognition_result`（含 `pipeline`、`public_id`、`request_id`、`status`、`status_revision`）或 `type=recognition_config_changed`。服务端重试或多个实例投递时，同一版本可能重复到达，不同版本也可能乱序到达；设备按任务记录已处理的最大 `status_revision`，忽略不大于它的通知。通知最多尝试投递 8 次，失败后由查询补偿。

`speech.url` 是识别服务相对路径，必须相对 `recognition-srv` 请求并附设备凭证；服务端从私有 OSS（或兼容的历史数据库记录）流式读取并返回 `audio/wav`。按任务编号和 `item_id` 去重播放，按 `order` 排队，不打断设备现有通话。

解绑递增绑定生命周期版本，历史任务、逐字稿、媒体签名链接、下载和通知立即对新绑定不可见，识别开关及选择重新默认为关闭/空。

## 用量、留存与限额

- **月额度**：每设备默认每 UTC 自然月 100 次识别（`monthly_limit`，范围 `0–1000000`）、36000 秒会议录音时长（`monthly_audio_seconds`，范围 `0–10000000`，仅约束 `audio_asr_llm`）与 300 张识图张数（`monthly_image_limit`，范围 `0–10000000`，按 `image_batch_llm` 实际上传张数累加）。一次 `audio_direct` 上传选 N 个类型占用 N 次；一次 `audio_asr_llm` 上传占用 1 次与对应音频秒数；一次 `image_batch_llm` 上传占用 1 次与对应图片张数。OSS 写入失败或上传超时废弃时自动释放额度并立即过期残留媒体以便清理，受理后的推理失败/未知仍占额度。
- **逐阶段账本**：`recognition_call` 按 `analysis`、`tts`、`asr`、`summary`、`vision`、`vision_repair` 分别记录每次模型调用状态与提供商上报用量（Token、字符、音频秒数），不同单位不混加。
- **媒体留存与 0 天即删**：原始音频、原图与 TTS 语音存放在私有 OSS。`retention.media_days=0` 时，任务进入终态（`succeeded`/`partial_failed`/`failed`/`cancelled`/`discarded`；`unknown` 保留 24 小时宽限）后由后台清理任务物理删除全部 OSS 对象，不影响逐字稿与分析结果查阅；`retention.result_days>0` 到期后自动清理结果与逐字稿分段。

## 错误及恢复

| HTTP / 业务码 | 含义与处理 |
|---|---|
| `400 / 40000` | 参数、音视频/图片数量或配置不合规 |
| `413 / 40000` | 单张图片、整批媒体或 multipart 请求体超过上限 |
| `415 / 41500` | 不支持的音频编码或图片格式（图片仅支持 JPEG/PNG/WebP 及方案白名单） |
| `422 / 42200` | 音频或图片文件损坏、被截断、CRC 校验失败或像素尺寸超限 |
| `401 / 401` | 凭证无效或使用了临时设备凭证 |
| `403 / 40300` | 绑定或分享已失效，或分享账号尝试配置主人专属声音类型 |
| `404 / 40400` | 任务、逐字稿或媒体资源不存在（含已到期清理） |
| `409 / 40901` | 开关关闭、配置版本冲突、类型不可用或同 `request_id` 载荷冲突 |
| `410 / 6006` | 设备已解绑或重置，停止识别请求并重新绑定 |
| `429 / 429` | 设备本月识别次数、会议录音时长或识图张数额度已用完 |
| `503 / 50300` | 私有对象存储未启用或模型 Key 未配置 |
| `500 / 50000` | 服务内部错误或并发过载（过载时附 `Retry-After: 1`） |

模型调用失败在子项 `error`/`asr.error`/`summary_stage.error`/`vision_stage.error`/`speech.error` 中返回 `50200`，查询任务本身仍返回 HTTP 200、`code=200`。结果未知（`unknown`）时继续查询原 `request_id`，不更换编号盲目重试。

## 故障排查

**设备提示「声音识别服务暂不可用」，用户已开启 AI 识别**

- 触发条件：设备取得服务发现响应后，响应中没有 `recognition-srv`。
- 症状：设备不向识别服务发任何请求，识别服务和反向代理日志里没有该设备的 `/v1/recognition/config`；用户侧读取配置和策略状态均正常。
- 排查：用设备日志里打印的服务发现地址执行 `curl -s <服务发现地址>`，检查响应是否含 `recognition-srv`；再用 `curl -s -o /dev/null -w '%{http_code}' <recognition-srv>/v1/recognition/config` 确认代理已转发，未带凭证时应返回 401。
- 处理：在该环境的服务发现响应中补充 `recognition-srv`，设备重启后重新做服务发现并读取配置。

**AI 会议纪要上传返回 `503 / 50300`（请先配置 AI 识别私有对象存储）**

- 触发条件：管理后台「服务配置 → AI 识别 → 服务配置」中 `recognition.storage` 未启用或凭证无效。
- 症状：`POST /v1/recognition/device/negotiate` 返回 `pipelines.audio_asr_llm.effective_enabled=false`，上传返回 `503 / 50300`。
- 排查：进入管理后台配置 `recognition.storage`（私有读 Bucket + 最小权限 RAM 子账号），点击「测试连接」验证 Put / PresignGet / Delete 通过后发布。
- 处理：发布后无需重启 `recognition-server`，配置版本自动热生效。

## 接口版本与验收边界

完整请求字段、响应字段、用户记录/媒体/导出接口与 MQTT 通知示例见 [API Reference](api-reference.md#recognition-config)。测试结果须区分模拟单元测试、真实 MySQL/Redis/OSS 集成、真实百炼模型调用、MQTT 实际转发以及 H5/微信小程序端到端验收；跳过的场景不视为验收通过。
