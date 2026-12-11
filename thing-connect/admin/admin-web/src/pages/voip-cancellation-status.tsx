import { Alert, Typography } from 'antd';
import type { AnyRow } from '../shared/admin-ui';

export function VoIPCancellationStatus({ instance }: { instance: AnyRow }) {
  const metrics = instance.metrics || {};
  const prefix = 'voip_share_cancel_';
  const count = metrics[prefix + 'pending'] ?? '—';
  const sampled = metrics[prefix + 'backlog_measured_at_ms'];
  const heartbeat = Date.parse(instance.last_heartbeat || '');
  if (metrics[prefix + 'v2'] !== 1) {
    return (
      <Typography.Text type="secondary">
        共享通话撤销使用原调度，等待设备回执的房间 {count} 条。
      </Typography.Text>
    );
  }
  if (!sampled || heartbeat - sampled > 60000) {
    return (
      <Alert
        type="warning"
        message="共享通话撤销监控数据过期"
        description="最近一分钟没有有效采样，当前状态未知。"
      />
    );
  }
  if (instance.dependencies?.share_call_cancel !== 'healthy') {
    const reason =
      !metrics[prefix + 'maintained_at_ms'] ||
      heartbeat - metrics[prefix + 'maintained_at_ms'] > 60000
        ? '后台调度维护未及时更新'
        : metrics[prefix + 'failure_presence']
          ? '在线状态服务不可用'
          : metrics[prefix + 'failure_mqtt']
            ? 'MQTT 发布或订阅连续失败'
            : metrics[prefix + 'failure_database']
              ? '数据库调度操作失败'
              : '已到期任务积压超过两分钟';
    return (
      <Alert
        type="error"
        message="共享通话撤销调度异常"
        description={`${reason}。撤销的权限继续生效，新访客通话仍会被拒绝。`}
      />
    );
  }
  const oldest = Math.floor((metrics[prefix + 'oldest_pending_age_ms'] || 0) / 1000);
  const riskSampled = metrics[prefix + 'risk_measured_at_ms'];
  const riskVisible = riskSampled && heartbeat - riskSampled <= 60000;
  const unverified = metrics[prefix + 'unverified_revoked'] ?? 0;
  return (
    <div>
      <Typography.Text>
        共享通话撤销调度正常。到期 {count} 条，最早已到期 {oldest} 秒。
      </Typography.Text>
      <br />
      <Typography.Text type="secondary">
        {riskVisible
          ? `撤权后当前显示待核实 ${unverified} 条。详情见「共享通话撤权」。`
          : '撤权风险统计暂不可用。'}
      </Typography.Text>
    </div>
  );
}
