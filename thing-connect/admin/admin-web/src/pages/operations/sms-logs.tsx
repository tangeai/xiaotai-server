import { ProFormDatePicker, QueryFilter } from '@ant-design/pro-components';
import { Card, Table, Tag } from 'antd';
import { useState } from 'react';
import { api } from '../../api';
import {
  formatTime,
  pageTitle,
  queryActions,
  RefreshButton,
  type PageData,
  useCompactQueryLayout,
  useLoad,
} from '../../shared/admin-ui';

type SMSLog = {
  id: number;
  requested_at_ms: number;
  phone_mask: string;
  purpose: 'registration' | 'password_reset';
  status: 'not_sent' | 'rejected' | 'accepted' | 'unconfirmed';
  reason: string;
};

const shanghaiDate = new Intl.DateTimeFormat('sv-SE', {
  timeZone: 'Asia/Shanghai',
  dateStyle: 'short',
});
const shanghaiTime = new Intl.DateTimeFormat('sv-SE', {
  timeZone: 'Asia/Shanghai',
  dateStyle: 'short',
  timeStyle: 'medium',
});

const results = {
  not_sent: { label: '未发送', color: 'default' },
  rejected: { label: '提交失败', color: 'error' },
  accepted: { label: '已受理', color: 'processing' },
  unconfirmed: { label: '提交结果未确认', color: 'warning' },
};

const reasons: Record<string, string> = {
  processing: '流程进行中或结果未能记录',
  queue_expired: '处理超时或服务停止',
  provider_unavailable: '验证码服务不可用',
  account_lookup_failed: '账号查询失败',
  account_ineligible: '号码不符合所选用途的账号条件',
  code_preparation_failed: '验证码生成或存储准备失败',
  already_processing: '同一用途已有发送任务',
  provider_rejected: '阿里云拒绝提交',
  queue_stopped: '服务停机时尚未提交',
  processing_expired: '处理超时，无法确认提交结果',
  provider_auth_invalid: '阿里云凭据或请求签名无效',
  provider_permission_denied: '阿里云无发送权限',
  provider_frequency_limit: '阿里云发送频率超限',
  provider_template_invalid: '阿里云短信模板或变量无效',
  provider_signature_invalid: '阿里云短信签名无效',
  provider_account_unavailable: '阿里云短信账号不可用或余额不足',
  provider_number_invalid: '阿里云拒绝收件号码',
  submission_unconfirmed: '阿里云提交结果未返回或无法确认',
  code_unavailable: '阿里云已受理，验证码未能保存',
};

const columns = [
  {
    title: '时间',
    dataIndex: 'requested_at_ms',
    render: (value: number) => formatTime(shanghaiTime.format(new Date(value)).replace(' ', 'T')),
  },
  { title: '手机号', dataIndex: 'phone_mask' },
  {
    title: '用途',
    dataIndex: 'purpose',
    render: (value: SMSLog['purpose']) => (value === 'registration' ? '注册' : '找回密码'),
  },
  {
    title: '结果',
    dataIndex: 'status',
    render: (value: SMSLog['status']) => (
      <Tag color={results[value].color}>{results[value].label}</Tag>
    ),
  },
  { title: '失败原因', dataIndex: 'reason', render: (value: string) => reasons[value] || '—' },
];

export function SMSLogsPage() {
  const [today] = useState(() => shanghaiDate.format(new Date()));
  const [date, setDate] = useState(today);
  const [page, setPage] = useState(1);
  const [queryVersion, setQueryVersion] = useState(0);
  const pageSize = 20;
  const layout = useCompactQueryLayout(['date']);
  const [data, loading, reload] = useLoad(
    () =>
      api<PageData<SMSLog>>(
        `/sms-logs?date=${encodeURIComponent(date)}&page=${page}&page_size=${pageSize}`,
      ),
    [date, page, queryVersion],
  );

  const search = (day: string) => {
    setDate(day);
    setPage(1);
    setQueryVersion((value) => value + 1);
  };

  return (
    <>
      {pageTitle(
        '短信发送清单',
        '按北京时间查看每日提交结果。已受理的短信仍待运营商回执。',
        <RefreshButton onClick={reload} loading={loading} />,
      )}
      <Card>
        <QueryFilter
          {...layout}
          initialValues={{ date: today }}
          submitter={queryActions(loading)}
          onFinish={async (values) => {
            search(values.date || today);
          }}
          onReset={() => search(today)}
        >
          <ProFormDatePicker name="date" label="日期" />
        </QueryFilter>
        <Table<SMSLog>
          rowKey="id"
          loading={loading}
          dataSource={data?.items}
          columns={columns}
          locale={{ emptyText: data ? '所选日期没有短信发送记录' : '暂无可显示的记录' }}
          scroll={{ x: 680 }}
          pagination={{
            current: page,
            pageSize,
            total: data?.total || 0,
            showSizeChanger: false,
            showTotal: (total) => `共 ${total} 条`,
            onChange: setPage,
          }}
        />
      </Card>
    </>
  );
}
