ALTER TABLE recognition_scheme
    ADD COLUMN pipeline VARCHAR(32) NOT NULL DEFAULT 'audio_direct' COMMENT '执行流水线: audio_direct|audio_asr_llm|image_batch_llm' AFTER enabled;
ALTER TABLE recognition_scheme
    ADD COLUMN media_type VARCHAR(16) NOT NULL DEFAULT 'audio' COMMENT '输入媒体类型: audio|image' AFTER pipeline;
ALTER TABLE recognition_scheme
    ADD KEY idx_rec_scheme_pipeline (pipeline, enabled);

ALTER TABLE recognition_device
    ADD COLUMN capabilities JSON NULL COMMENT '设备协商上报的识别能力与媒体格式声明，归 recognition-server 维护' AFTER policy;

ALTER TABLE recognition_task
    ADD COLUMN public_id CHAR(32) NULL COMMENT '对外公开记录编号（32位十六进制，用于用户侧详情与下载路由）' AFTER id;
ALTER TABLE recognition_task
    ADD COLUMN user_id BIGINT NOT NULL DEFAULT 0 COMMENT '受理时设备主绑用户 ID，用于跨设备游标分页' AFTER device_id;
ALTER TABLE recognition_task
    ADD COLUMN pipeline VARCHAR(32) NOT NULL DEFAULT 'audio_direct' COMMENT '执行流水线: audio_direct|audio_asr_llm|image_batch_llm' AFTER bind_id;
ALTER TABLE recognition_task
    ADD COLUMN primary_scheme_id VARCHAR(64) NOT NULL DEFAULT '' COMMENT '主识别类型 ID（单类型任务为其 ID，多类型任务为首项 ID）' AFTER pipeline;
ALTER TABLE recognition_task
    ADD COLUMN media_type VARCHAR(16) NOT NULL DEFAULT 'audio' COMMENT '输入媒体类型: audio|image' AFTER primary_scheme_id;
ALTER TABLE recognition_task
    ADD COLUMN media_count INT NOT NULL DEFAULT 1 COMMENT '输入媒体文件数量（音频=1，多图识图=N）' AFTER media_type;
ALTER TABLE recognition_task
    ADD COLUMN file_bytes BIGINT NOT NULL DEFAULT 0 COMMENT '输入媒体总字节数' AFTER media_count;
ALTER TABLE recognition_task
    ADD COLUMN duration_ms BIGINT NOT NULL DEFAULT 0 COMMENT '音频实测时长毫秒（图片批次为0）' AFTER file_bytes;
ALTER TABLE recognition_task
    ADD COLUMN charged BOOLEAN NOT NULL DEFAULT TRUE COMMENT '是否计入月额度（上传失败或明确未受理时置FALSE释放）' AFTER units;
ALTER TABLE recognition_task
    ADD COLUMN external_task_id VARCHAR(128) NOT NULL DEFAULT '' COMMENT '上游异步任务号（如百炼 filetrans task_id）' AFTER lease_until;
ALTER TABLE recognition_task
    ADD COLUMN attempts INT NOT NULL DEFAULT 0 COMMENT '当前异步阶段尝试或轮询次数' AFTER external_task_id;
ALTER TABLE recognition_task
    ADD COLUMN next_at DATETIME(6) NULL COMMENT '下次可调度或轮询时间 UTC，NULL 表示立即可领取' AFTER attempts;
ALTER TABLE recognition_task
    ADD COLUMN result_expires_at DATETIME(6) NULL COMMENT '识别结果与逐字稿到期时间 UTC，NULL 表示长期保留' AFTER next_at;
ALTER TABLE recognition_task
    ADD UNIQUE KEY uq_rec_task_public_id (public_id);
ALTER TABLE recognition_task
    ADD KEY idx_rec_task_user_cursor (user_id, id);
ALTER TABLE recognition_task
    ADD KEY idx_rec_task_device_cursor (device_id, bind_id, id);
ALTER TABLE recognition_task
    ADD KEY idx_rec_task_schedule (status, next_at, id);
ALTER TABLE recognition_task
    ADD KEY idx_rec_task_quota_charged (device_id, month, charged);
ALTER TABLE recognition_task
    ADD KEY idx_rec_task_result_expire (result_expires_at);

UPDATE recognition_task
SET public_id = LOWER(MD5(CONCAT('legacy:', id, ':', device_id, ':', request_id)))
WHERE public_id IS NULL;

UPDATE recognition_task t
JOIN device_bind d ON d.device_id = t.device_id
    AND CONCAT(d.id, ':', d.binding_revision) = t.bind_id
SET t.user_id = d.user_id
WHERE t.user_id = 0 AND d.user_id > 0;

UPDATE recognition_task
SET primary_scheme_id = COALESCE(JSON_UNQUOTE(JSON_EXTRACT(snapshot, '$.task.results[0].scheme_id')), '')
WHERE primary_scheme_id = '' AND JSON_EXTRACT(snapshot, '$.task.results[0].scheme_id') IS NOT NULL;

CREATE TABLE IF NOT EXISTS recognition_media (
    id BIGINT NOT NULL AUTO_INCREMENT PRIMARY KEY COMMENT '媒体记录主键',
    task_id BIGINT NOT NULL COMMENT '所属识别任务主键',
    role VARCHAR(24) NOT NULL COMMENT '媒体用途: source|tts_audio',
    item_id VARCHAR(64) NOT NULL DEFAULT '' COMMENT '关联子项标识（任务级输入媒体为空串）',
    seq INT NOT NULL DEFAULT 1 COMMENT '同用途内序号（单音频=1，多图批次=1..N）',
    media_type VARCHAR(16) NOT NULL COMMENT '媒体大类: audio|image',
    container VARCHAR(16) NOT NULL COMMENT '容器或图片格式: wav|ogg|jpeg|png|webp',
    codec VARCHAR(24) NOT NULL DEFAULT '' COMMENT '编码: pcm_s16le|opus 或空',
    mime_type VARCHAR(64) NOT NULL COMMENT 'MIME 类型',
    storage_scope CHAR(64) NOT NULL COMMENT '写入时的 OSS 桶与地址指纹，防跨桶误删',
    object_key VARCHAR(255) NOT NULL COMMENT '私有 OSS 对象键，物理删除后置空',
    file_bytes BIGINT NOT NULL COMMENT '文件字节数',
    sha256 CHAR(64) NOT NULL COMMENT '内容 SHA256 摘要',
    duration_ms BIGINT NOT NULL DEFAULT 0 COMMENT '音频实测时长毫秒',
    width INT NOT NULL DEFAULT 0 COMMENT '图片宽度像素（预留）',
    height INT NOT NULL DEFAULT 0 COMMENT '图片高度像素（预留）',
    expires_at DATETIME(6) NULL COMMENT '对象到期时间 UTC（0天即删设为created_at，等待终态清理）',
    purged_at DATETIME(6) NULL COMMENT 'OSS 物理删除完成时间 UTC',
    created_at DATETIME(6) NOT NULL COMMENT '创建时间 UTC',
    UNIQUE KEY uq_rec_media_slot (task_id, role, item_id, seq),
    KEY idx_rec_media_purge (purged_at, expires_at, id)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COMMENT='统一识别媒体对象元数据与留存生命周期';

CREATE TABLE IF NOT EXISTS recognition_transcript_segment (
    task_id BIGINT NOT NULL COMMENT '所属识别任务主键',
    item_id VARCHAR(64) NOT NULL COMMENT '任务内子项标识（如 item_1）',
    seq INT NOT NULL COMMENT '句序，从 1 递增',
    speaker_id INT NULL COMMENT '上游说话人编号，未分离时为 NULL',
    start_ms BIGINT NOT NULL COMMENT '句子起始毫秒',
    end_ms BIGINT NOT NULL COMMENT '句子结束毫秒',
    content TEXT NOT NULL COMMENT '转写原文',
    PRIMARY KEY (task_id, item_id, seq)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COMMENT='长音频识别逐字稿分段';
