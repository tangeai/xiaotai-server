import { useState } from 'react';
import { Card, Segmented, Space, Table, Tag, Typography } from 'antd';
import { api } from '../../api';
import {
  formatTime,
  pageTitle,
  RefreshButton,
  useLoad,
  type PageData,
} from '../../shared/admin-ui';

type Cancellation = {
  wx_app_id: string;
  room_id: string;
  device_id: string;
  state: string;
  dispatches: number;
  pending_since: string;
  last_online_at: string | null;
  unlinked_ack_at: string | null;
  unverified_at: string | null;
  tracking_closed_at: string | null;
  ended_at: string | null;
  past_receipt: boolean;
};

const states: Record<string, [string, string]> = {
  waiting_online: ['等待设备上线', '最近一次检查显示设备离线，重新上线后将按计划补发。'],
  presence_unknown: ['在线状态未知', '暂时无法读取在线状态，稍后自动重查。'],
  guarded: ['等待当前外呼', '本机正在发起外呼，稍后重新检查。'],
  publish_failed: ['通知投递异常', '请查看 VoIP 服务状态及投递日志。'],
  dispatching: ['正在通知设备', '常规投递最多三次，等待设备结束确认。'],
  unverified: ['通话待核实', '系统无法确认通话结束。检测到新的连接后将补发通知。'],
  confirmed: ['设备已确认', '设备已确认对应房间结束。'],
  closed: ['已结束跟踪', '到达 24 小时跟踪期限，通话实际结束时间未知。'],
};

export function VoIPCancellationsPage() {
  const [cause, setCause] = useState('revoked');
  const [page, setPage] = useState(1);
  const [data, loading, reload] = useLoad<PageData<Cancellation>>(
    () => api(`/voip/shared-cancellations?cause=${cause}&page=${page}`),
    [cause, page],
  );
  return (
    <>
      {pageTitle(
        '共享通话撤权',
        '权限撤销后立即拒绝新访客通话。这里可以查看已有房间的挂断通知和结束确认进度。',
        <RefreshButton loading={loading} onClick={reload} />,
      )}
      <Card>
        <Segmented
          value={cause}
          onChange={(value) => {
            setCause(value);
            setPage(1);
          }}
          options={[
            { value: 'revoked', label: '权限撤销' },
            { value: 'guest_hangup', label: '访客挂断' },
          ]}
          className="form-alert"
        />
        <Table<Cancellation>
          rowKey={(room) => JSON.stringify([room.wx_app_id, room.room_id])}
          loading={loading}
          dataSource={data?.items}
          locale={{ emptyText: data ? '暂无相关记录' : '数据暂不可用，请刷新重试' }}
          pagination={{
            current: page,
            pageSize: 20,
            total: data?.total ?? 0,
            showSizeChanger: false,
            showTotal: (total) => `共 ${total} 条`,
            onChange: setPage,
          }}
          scroll={{ x: 940 }}
          columns={[
            {
              title: '设备 / 微信房间',
              render: (_, r) => (
                <Space direction="vertical" size={0}>
                  <Typography.Text strong>{r.device_id}</Typography.Text>
                  <Typography.Text type="secondary" copyable>
                    {r.room_id}
                  </Typography.Text>
                  <Typography.Text type="secondary">{r.wx_app_id}</Typography.Text>
                </Space>
              ),
            },
            {
              title: '状态',
              render: (_, r) => {
                const [label, detail] = states[r.state] || ['状态未知', '请刷新查看。'];
                const time = r.ended_at || r.tracking_closed_at;
                const late = r.ended_at && (r.unverified_at || r.tracking_closed_at);
                return (
                  <Space direction="vertical" size={2}>
                    <Tag
                      color={
                        r.state === 'confirmed'
                          ? 'success'
                          : r.unverified_at && !time
                            ? 'warning'
                            : 'default'
                      }
                    >
                      {label}
                      {late ? '（迟到）' : ''}
                    </Tag>
                    <Typography.Text>{detail}</Typography.Text>
                    {time && <Typography.Text type="secondary">{formatTime(time)}</Typography.Text>}
                    {r.unverified_at && !time && r.past_receipt && (
                      <Typography.Text type="warning">
                        该设备以往有结束回执，请核对本次设备日志。
                      </Typography.Text>
                    )}
                  </Space>
                );
              },
            },
            {
              title: '通知进度',
              render: (_, r) => (
                <Space direction="vertical" size={0}>
                  <Typography.Text>常规投递 {r.dispatches}/3 次</Typography.Text>
                  <Typography.Text type="secondary">
                    {r.unlinked_ack_at
                      ? '观察到设备 MQTT 应答，无法关联到本条通知'
                      : r.dispatches
                        ? '消息服务器已接收'
                        : '暂无投递确认'}
                  </Typography.Text>
                </Space>
              ),
            },
            { title: '开始等待', dataIndex: 'pending_since', render: formatTime },
            { title: '最后观测到上线', dataIndex: 'last_online_at', render: formatTime },
          ]}
        />
      </Card>
    </>
  );
}
