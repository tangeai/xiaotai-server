CREATE TABLE IF NOT EXISTS admin_stats_daily_overview (
    stat_date DATE NOT NULL COMMENT '统计自然日（北京时间 YYYY-MM-DD）',
    user_total BIGINT UNSIGNED NOT NULL DEFAULT 0 COMMENT '截至当日结束的累计注册用户总数',
    bound_users BIGINT UNSIGNED NOT NULL DEFAULT 0 COMMENT '截至当日结束的持设备用户数（在绑设备去重用户）',
    new_users INT UNSIGNED NOT NULL DEFAULT 0 COMMENT '当日新增注册用户数',
    dau_users INT UNSIGNED NULL COMMENT '当日活跃用户数（来自 Redis HLL，历史无法回填时为 NULL）',
    wau_users INT UNSIGNED NULL COMMENT '截至当日的近 7 日活跃用户数（Redis HLL 合并，历史无法回填时为 NULL）',
    login_users_1d INT UNSIGNED NULL COMMENT '当日至少登录一次的去重用户数（Redis HLL，历史无法回填时为 NULL）',
    login_users_7d INT UNSIGNED NULL COMMENT '截至当日的近 7 日登录去重用户数（Redis HLL 合并，历史无法回填时为 NULL）',
    eod_bound_devices INT UNSIGNED NOT NULL DEFAULT 0 COMMENT '当日结束（北京时间 24:00）在绑设备存量',
    available_pool INT UNSIGNED NULL COMMENT '当日结束可分配设备池余量（历史无法回填时为 NULL）',
    binds_count INT UNSIGNED NOT NULL DEFAULT 0 COMMENT '当日设备绑定操作次数',
    unbinds_count INT UNSIGNED NOT NULL DEFAULT 0 COMMENT '当日设备解绑操作次数',
    dau_devices INT UNSIGNED NULL COMMENT '当日活跃正式设备数（MQTT 上线与心跳 Redis HLL，历史无法回填时为 NULL）',
    wau_devices INT UNSIGNED NULL COMMENT '截至当日的近 7 日活跃正式设备数（Redis HLL 合并，历史无法回填时为 NULL）',
    voip_authorized_devices INT UNSIGNED NULL COMMENT '当日结束具有有效微信 VoIP 授权的在绑设备数（历史无法回填时为 NULL）',
    active_shares_count INT UNSIGNED NULL COMMENT '当日结束已领取的有效设备共享关系数（历史无法回填时为 NULL）',
    new_shares_claimed INT UNSIGNED NULL COMMENT '当日新领取的设备共享次数（来自统一采集器，历史无法回填时为 NULL）',
    push_accepted INT UNSIGNED NULL COMMENT '当日微信订阅提醒已受理次数（超 7 天清理期历史为 NULL）',
    push_terminal_total INT UNSIGNED NULL COMMENT '当日微信订阅提醒终态总次数（超 7 天清理期历史为 NULL）',
    sms_accepted INT UNSIGNED NOT NULL DEFAULT 0 COMMENT '当日短信验证码已受理次数',
    sms_submitted_total INT UNSIGNED NOT NULL DEFAULT 0 COMMENT '当日短信验证码已提交总次数（accepted/rejected/unconfirmed）',
    ota_latest_devices INT UNSIGNED NULL COMMENT '当日结束已运行最新公开发布固件的在绑设备数（历史无法回填时为 NULL）',
    ota_in_progress_devices INT UNSIGNED NULL COMMENT '当日结束处于升级中的在绑设备数（历史无法回填时为 NULL）',
    ota_failed_devices INT UNSIGNED NULL COMMENT '当日结束 OTA 失败或回滚的在绑设备数（历史无法回填时为 NULL）',
    geo_ipdb_available TINYINT NOT NULL DEFAULT 0 COMMENT '该日地域归档执行时离线 IP 库是否可用：1=可用，0=不可用或未归档',
    is_finalized TINYINT NOT NULL DEFAULT 0 COMMENT '是否已完成 T-1 终态归档：0=当日滚动刷新，1=终态锁定',
    rollup_version INT UNSIGNED NOT NULL DEFAULT 1 COMMENT '归档口径版本号，用于后续重算识别',
    computed_at DATETIME(6) NOT NULL DEFAULT CURRENT_TIMESTAMP(6) COMMENT '最近一次归档计算时间 UTC',
    updated_at DATETIME(6) NOT NULL DEFAULT CURRENT_TIMESTAMP(6) ON UPDATE CURRENT_TIMESTAMP(6) COMMENT '记录最后更新时间 UTC',
    PRIMARY KEY (stat_date),
    KEY idx_admin_stats_overview_finalized (is_finalized, stat_date)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COMMENT='平台按日（北京时间）经营、活跃与稳定性预聚合快照';

CREATE TABLE IF NOT EXISTS admin_stats_daily_feature_usage (
    stat_date DATE NOT NULL COMMENT '统计自然日（北京时间 YYYY-MM-DD）',
    feature_key VARCHAR(48) CHARACTER SET ascii COLLATE ascii_bin NOT NULL COMMENT '功能唯一标识，定义见后端 Feature 元数据注册表',
    dim_key VARCHAR(32) CHARACTER SET ascii COLLATE ascii_bin NOT NULL DEFAULT '' COMMENT '细分维度名，空串表示该功能当日总计',
    dim_val VARCHAR(64) CHARACTER SET utf8mb4 COLLATE utf8mb4_bin NOT NULL DEFAULT '' COMMENT '细分维度取值，dim_key 为空时必须为空串',
    usage_count BIGINT UNSIGNED NOT NULL DEFAULT 0 COMMENT '当日累计使用次数',
    unique_subjects INT UNSIGNED NULL COMMENT '当日去重活跃设备数（来自明细表聚合或 SQL 精确去重；无数据时为 NULL）',
    updated_at DATETIME(6) NOT NULL DEFAULT CURRENT_TIMESTAMP(6) ON UPDATE CURRENT_TIMESTAMP(6) COMMENT '最后刷盘或归档更新时间 UTC',
    PRIMARY KEY (stat_date, feature_key, dim_key, dim_val),
    KEY idx_admin_stats_feature_key_date (feature_key, dim_key, stat_date)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COMMENT='全业务功能按日（北京时间）使用次数与去重活跃主体聚合';

CREATE TABLE IF NOT EXISTS admin_stats_daily_device_feature (
    stat_date DATE NOT NULL COMMENT '统计自然日（北京时间 YYYY-MM-DD）',
    feature_key VARCHAR(48) CHARACTER SET ascii COLLATE ascii_bin NOT NULL COMMENT '功能唯一标识，定义见后端 Feature 元数据注册表',
    device_id VARCHAR(64) CHARACTER SET utf8mb4 COLLATE utf8mb4_bin NOT NULL COMMENT '使用该功能的正式设备 ID',
    usage_count BIGINT UNSIGNED NOT NULL DEFAULT 0 COMMENT '该设备当日使用该功能的累计次数',
    updated_at DATETIME(6) NOT NULL DEFAULT CURRENT_TIMESTAMP(6) ON UPDATE CURRENT_TIMESTAMP(6) COMMENT '最后刷盘或归档更新时间 UTC',
    PRIMARY KEY (stat_date, feature_key, device_id),
    KEY idx_admin_stats_df_feature_date (feature_key, stat_date),
    KEY idx_admin_stats_df_device_date (device_id, stat_date)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COMMENT='按日（北京时间）单设备各功能使用次数明细，支撑跨天精确去重';

CREATE TABLE IF NOT EXISTS admin_stats_daily_hardware (
    stat_date DATE NOT NULL COMMENT '统计自然日（北京时间 YYYY-MM-DD）',
    dim_type VARCHAR(16) CHARACTER SET ascii COLLATE ascii_bin NOT NULL COMMENT '硬件维度类型：board|chip|firmware|ota_status',
    dim_value VARCHAR(128) CHARACTER SET utf8mb4 COLLATE utf8mb4_bin NOT NULL COMMENT '归一化维度取值，缺失资料记为未上报',
    device_count INT UNSIGNED NOT NULL DEFAULT 0 COMMENT '当日结束该维度取值下的在绑设备数量',
    source VARCHAR(16) CHARACTER SET ascii COLLATE ascii_bin NOT NULL DEFAULT 'rollup' COMMENT '数据来源：rollup=当日终态快照，backfill=历史绑定日志近似回填',
    updated_at DATETIME(6) NOT NULL DEFAULT CURRENT_TIMESTAMP(6) ON UPDATE CURRENT_TIMESTAMP(6) COMMENT '最后更新时间 UTC',
    PRIMARY KEY (stat_date, dim_type, dim_value),
    KEY idx_admin_stats_hw_dim_date (dim_type, stat_date)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COMMENT='在绑设备按日（北京时间）板型、芯片、固件与 OTA 状态分布快照';

CREATE TABLE IF NOT EXISTS admin_stats_daily_geo (
    stat_date DATE NOT NULL COMMENT '统计自然日（北京时间 YYYY-MM-DD）',
    scope VARCHAR(8) CHARACTER SET ascii COLLATE ascii_bin NOT NULL COMMENT '统计口径：eod=当日结束全量存量，new=当日新增注册用户或当日新绑设备',
    subject_type VARCHAR(8) CHARACTER SET ascii COLLATE ascii_bin NOT NULL COMMENT '统计主体：user|device',
    region_kind VARCHAR(12) CHARACTER SET ascii COLLATE ascii_bin NOT NULL COMMENT '区域分类：domestic|hmt|overseas|unknown',
    country VARCHAR(64) CHARACTER SET utf8mb4 COLLATE utf8mb4_bin NOT NULL DEFAULT '' COMMENT '国家或地区名（overseas 时非空，国内与港澳台为空串）',
    province VARCHAR(64) CHARACTER SET utf8mb4 COLLATE utf8mb4_bin NOT NULL DEFAULT '' COMMENT '省级行政区标准名（domestic/hmt 时非空）',
    city VARCHAR(64) CHARACTER SET utf8mb4 COLLATE utf8mb4_bin NOT NULL DEFAULT '' COMMENT '地级市标准名（直辖市与港澳同名，仅定位到省时为空串）',
    item_count INT UNSIGNED NOT NULL DEFAULT 0 COMMENT '该叶级地域桶下的用户或设备数',
    updated_at DATETIME(6) NOT NULL DEFAULT CURRENT_TIMESTAMP(6) ON UPDATE CURRENT_TIMESTAMP(6) COMMENT '最后更新时间 UTC',
    PRIMARY KEY (stat_date, scope, subject_type, region_kind, country, province, city),
    KEY idx_admin_stats_geo_scope_date (scope, subject_type, stat_date)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COMMENT='用户与在绑设备按日（北京时间）省市及海外地域叶级分布快照';

CREATE TABLE IF NOT EXISTS admin_stats_rollup_run (
    stat_date DATE NOT NULL COMMENT '归档目标自然日（北京时间 YYYY-MM-DD）',
    run_mode VARCHAR(16) CHARACTER SET ascii COLLATE ascii_bin NOT NULL DEFAULT 'daily_t1' COMMENT '运行模式：daily_t1|today_refresh|backfill',
    status VARCHAR(16) CHARACTER SET ascii COLLATE ascii_bin NOT NULL DEFAULT 'pending' COMMENT '任务状态：pending|running|refreshed|finalized|failed',
    worker_id VARCHAR(64) CHARACTER SET ascii COLLATE ascii_bin NOT NULL DEFAULT '' COMMENT '当前持有租约的 admin-server 实例标识',
    lease_until DATETIME(6) NULL COMMENT '执行租约截止时间 UTC，过期可被其他实例接管',
    attempts INT UNSIGNED NOT NULL DEFAULT 0 COMMENT '累计执行尝试次数',
    rollup_version INT UNSIGNED NOT NULL DEFAULT 1 COMMENT '最近成功执行的归档口径版本号',
    duration_ms INT UNSIGNED NOT NULL DEFAULT 0 COMMENT '最近一次执行耗时（毫秒）',
    last_error VARCHAR(512) NOT NULL DEFAULT '' COMMENT '最近一次失败脱敏错误摘要',
    started_at DATETIME(6) NULL COMMENT '最近一次开始执行时间 UTC',
    finished_at DATETIME(6) NULL COMMENT '最近一次完成执行时间 UTC',
    updated_at DATETIME(6) NOT NULL DEFAULT CURRENT_TIMESTAMP(6) ON UPDATE CURRENT_TIMESTAMP(6) COMMENT '记录最后更新时间 UTC',
    PRIMARY KEY (stat_date),
    KEY idx_admin_stats_rollup_status (status, stat_date),
    KEY idx_admin_stats_rollup_lease (status, lease_until)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COMMENT='按日预聚合归档的多实例租约锁与执行检查点';

CREATE TABLE IF NOT EXISTS admin_stats_flush_batch (
    batch_id CHAR(32) CHARACTER SET ascii COLLATE ascii_bin NOT NULL COMMENT '单次刷盘批次的 128 位随机十六进制幂等标识',
    service_name VARCHAR(32) CHARACTER SET ascii COLLATE ascii_bin NOT NULL COMMENT '写入来源服务名',
    flushed_at DATETIME(6) NOT NULL DEFAULT CURRENT_TIMESTAMP(6) COMMENT '批次成功提交时间 UTC，供 7 天后定期清理',
    PRIMARY KEY (batch_id),
    KEY idx_admin_stats_flush_cleanup (flushed_at, batch_id)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COMMENT='业务采集器按批落库的不确定提交幂等去重账本';
