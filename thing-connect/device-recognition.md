# 设备 AI 识别接入

AI 识别由独立的 `recognition-server` 提供，与 AI 通话、VoIP、设备通话服务分别部署。同一套 `/v1/recognition/*` 协议承载多条执行流水线：

| 流水线（`pipeline`） | 场景 | 输入与执行流程 | 典型用途 |
|---|---|---|---|
| `audio_direct` | 环境声音检测 | 1–60 秒短音频 → 千问声音理解模型分析 → 可选 TTS 语音合成与微信异常提醒 | 婴儿哭声检测、吵闹检测等实时告警 |
| `audio_asr_llm` | AI 会议纪要 | 完整长录音（Ogg Opus / WAV，按文件大小限制、不限时长）→ 私有 OSS → 异步文件转写（ASR）→ 分段逐字稿落库 → 结构化会议总结（LLM） | 会议录音转写、纪要总结、PDF/文本/原声导出 |
| `image_batch_llm` | AI 识图（预留） | 单请求多图批次上传 → 私有 OSS → 多模态 VL 汇总分析 | 预留扩展点 |

仅用于小程序异常提醒时，声音检测设备按 `audio_direct` 协议提交音频，收到 HTTP 202 后即可结束本次上报。识别服务在分析成功且 `alarm=true` 时登记提醒；设备需要展示识别结果或播放语音时，继续使用下文的任务查询、MQTT 和音频下载流程。[小程序设备提醒接口](api-reference.md#小程序设备提醒)

## 管理与用户配置

管理后台「服务配置 → AI 识别」分为两个页签：

1. **识别类型**：统一创建与维护 `audio_direct`（声音检测）与 `audio_asr_llm`（AI 会议纪要）类型。
   - **声音检测**：配置名称、公开说明、模型、提示词、返回内容（文字/语音/文字＋语音）、音色、文件上限（1–5 MiB）、时长上限（1–60 秒）及留存策略（`retention.media_days` 默认 `0` 天即删，设为 `>0` 前须先启用私有 OSS）。
   - **AI 会议纪要**：配置名称、说明、仅主绑可见（`owner_only`，默认 `true`）、按格式文件大小上限（总上限 ≤ 24 MiB，`ogg` 默认 8 MiB、`wav` 默认 24 MiB，不设时长上限）、ASR 模型与说话人分离、LLM 总结开关/模型/提示词/结构化输出模板（`FormatSpec`）/输入字节上限、用户端回放与下载开关（原声回放、原声下载、PDF 导出、文本稿导出），以及原声与结果留存天数（`media_days` 支持 `0` 天即删；`result_days` 为 `0` 表示长期保留，非 `0` 时须 ≥ `media_days`）。
   - 所有类型均走草稿保存 → 不可变版本发布 → 启停开关流程；编辑草稿不影响在途与历史任务，停用类型阻止新任务与尚未领取的子阶段。
2. **服务配置**：配置 `recognition.models`（千问兼容接口地址、异步文件转写根地址 `asr_base_url`、TTS 地址与模型、主 `api_key` 及可选独立 `asr_api_key`）、`recognition.storage`（AI 识别私有读 OSS 桶，带「测试连接」一键校验 Put/PresignGet/Delete 权限）以及 `mqtt.connection`。模型密钥与 OSS 凭证不下发设备，不进入用户接口。参考[千问 Omni](https://help.aliyun.com/en/model-studio/qwen-omni)及[千问 TTS](https://help.aliyun.com/en/model-studio/qwen-tts-api)。

用户设备卡片中的「AI 识别」默认关闭。用户可在同一页面进入「查看识别记录」，并按场景分组开启环境声音检测（多选 + 排序）与 AI 会议纪要（`owner_only` 分组仅设备主绑账号可见，分享访客自动隐藏）。后台可以禁止设备使用或分别调整月识别次数上限（`monthly_limit`）与月会议录音秒数上限（`monthly_audio_seconds`），不覆盖用户开关和选择。

## 设备接口

服务根地址使用服务发现的可选 `recognition-srv`；未提供时不能推断 AI 通话服务支持识别。统一代理部署可以使用站点根地址。所有设备请求使用 `Authorization: Bearer <mqtt_token>`，临时设备凭证（`tmp_`）不能使用。

| 方法与路径 | 内容 |
|---|---|
| `GET /v1/recognition/config` | 读取 `policy`、公开 `schemes`、`upload_limits`、`usage`、`effective_enabled` 与按流水线汇总的 `pipelines` |
| `POST /v1/recognition/device/negotiate` | 上报设备支持的流水线与音视频格式能力，返回匹配类型及首选/可接受格式与字节上限 |
| `POST /v1/recognition/requests` | multipart 上传并受理异步任务（省略 `scheme_id` 走 `audio_direct`；显式传 `scheme_id` 走 `audio_asr_llm`） |
| `GET /v1/recognition/requests/:request_id` | 查询任务当前快照（含 `public_id`、`duration_ms`、`results[]` 及阶段状态） |
| `GET /v1/recognition/requests?cursor=0` | 按创建序号递增补查任务，每页最多 50 条，返回 `items`/`next_cursor` |
| `GET /v1/recognition/requests/:request_id/segments?cursor=0` | 按句序分段拉取长音频逐字稿，每页最多 100 句 |
| `GET /v1/recognition/requests/:request_id/audio/:item_id` | 鉴权下载完整 WAV 合成语音，响应不缓存 |

> [!IMPORTANT]
> `GET /v1/recognition/config` 顶层的 `effective_enabled` 与 `upload_limits` 仅聚合设备已选中的 `audio_direct` 类型，确保声音检测固件继续按原有 5 MiB / 60 秒契约工作；AI 会议纪要等新流水线的生效状态与格式上限在 `pipelines.audio_asr_llm` 及 `POST /v1/recognition/device/negotiate` 响应中返回。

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

服务端对上传连接施加 30 秒读空闲超时与 300 秒总超时，执行 OggS 页级 CRC-32 / `OpusHead` 或 WAV 头校验并通过 `ffprobe`/`ffmpeg` 精确计量音频时长，随后写入私有 OSS 并返回 HTTP 202。未启用私有 OSS（`recognition.storage.enabled=false`）时，会议纪要协商返回 `effective_enabled=false`，上传返回 `503/50300`。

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

MQTT topic 沿用 `device/sn_{device_id}/notify`，QoS1、`retain=false`，`channel=recognition`，`type=recognition_result`（含 `pipeline`、`public_id`、`request_id`、`status`、`status_revision`）或 `type=recognition_config_changed`。服务端重试或多个实例投递时，同一版本可能重复到达，不同版本也可能乱序到达；设备按任务记录已处理的最大 `status_revision`，忽略不大于它的通知。通知最多尝试投递 8 次，失败后由查询补偿。

`speech.url` 是识别服务相对路径，必须相对 `recognition-srv` 请求并附设备凭证；服务端从私有 OSS（或兼容的历史数据库记录）流式读取并返回 `audio/wav`。按任务编号和 `item_id` 去重播放，按 `order` 排队，不打断设备现有通话。

解绑递增绑定生命周期版本，历史任务、逐字稿、媒体签名链接、下载和通知立即对新绑定不可见，识别开关及选择重新默认为关闭/空。

## 用量、留存与限额

- **月额度**：每设备默认每 UTC 自然月 100 次识别（`monthly_limit`，范围 `0–1000000`）与 36000 秒会议录音时长（`monthly_audio_seconds`，范围 `0–10000000`，仅约束 `audio_asr_llm` 累计实测时长）。一次 `audio_direct` 上传选 N 个类型占用 N 次；一次 `audio_asr_llm` 上传占用 1 次与对应音频秒数。OSS 写入失败或上传超时废弃时自动释放额度，受理后的推理失败/未知仍占额度。
- **逐阶段账本**：`recognition_call` 按 `analysis`、`tts`、`asr`、`summary` 分别记录每次模型调用状态与提供商上报用量（Token、字符、音频秒数），不同单位不混加。
- **媒体留存与 0 天即删**：原始音频与 TTS 语音存放在私有 OSS。`retention.media_days=0` 时，任务进入终态（`succeeded`/`partial_failed`/`failed`/`cancelled`/`discarded`；`unknown` 保留 24 小时宽限）后由后台清理任务物理删除 OSS 对象，不影响逐字稿与会议纪要查阅；`retention.result_days>0` 到期后自动清理结果与逐字稿分段。

## 错误及恢复

| HTTP / 业务码 | 含义与处理 |
|---|---|
| `400 / 40000` | 参数、音频格式或配置不合规 |
| `413 / 40000` | 上传文件或 multipart 请求体超过上限 |
| `415 / 41500` | 不支持的音频容器或编码格式 |
| `422 / 42200` | 音频文件损坏、CRC 校验失败或无法解码 |
| `401 / 401` | 凭证无效或使用了临时设备凭证 |
| `403 / 40300` | 设备归属不符或分享访客尝试访问 `owner_only` 资源 |
| `404 / 40400` | 任务、逐字稿或媒体资源不存在（含已到期清理） |
| `409 / 40901` | 开关关闭、配置版本冲突、类型不可用或同 `request_id` 载荷冲突 |
| `410 / 6006` | 设备已解绑或重置，停止识别请求并重新绑定 |
| `429 / 429` | 设备本月识别次数或会议录音时长额度已用完 |
| `503 / 50300` | 私有对象存储未启用或模型 Key 未配置 |
| `500 / 50000` | 服务内部错误或并发过载（过载时附 `Retry-After: 1`） |

模型调用失败在子项 `error`/`asr.error`/`summary_stage.error`/`speech.error` 中返回 `50200`，查询任务本身仍返回 HTTP 200、`code=200`。结果未知（`unknown`）时继续查询原 `request_id`，不更换编号盲目重试。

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
