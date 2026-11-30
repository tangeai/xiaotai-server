import { useState } from 'react';
import {
  App,
  Button,
  Form,
  Input,
  InputNumber,
  Modal,
  Select,
  Space,
  Switch,
  Table,
  Tabs,
  Upload,
} from 'antd';
import {
  CheckOutlined,
  CloseOutlined,
  DeleteOutlined,
  EditOutlined,
  PlusOutlined,
  SendOutlined,
  UploadOutlined,
} from '@ant-design/icons';
import { ProFormSelect, ProFormText, QueryFilter } from '@ant-design/pro-components';
import { api, json } from '../../api';
import { reportError } from '../../error-feedback';
import {
  formatTime,
  pageTitle,
  queryActions,
  RefreshButton,
  useCompactQueryLayout,
  useLoad,
  type PageData,
} from '../../shared/admin-ui';

const releases = { draft: '草稿', canary: '白名单灰度', published: '全量发布', offline: '已下架' };
const states = {
  idle: '空闲',
  downloading: '下载中',
  verifying: '校验中',
  rebooting: '重启中',
  succeeded: '已成功',
  failed: '失败',
  rolled_back: '已回滚',
};
const options = (names: Record<string, string>) =>
  Object.entries(names).map(([value, label]) => ({ value, label }));
type Row = {
  id: string;
  device_id: string;
  revision: number;
  publish_status: keyof typeof releases;
  status: keyof typeof states;
  version: string;
  allowlist_device_ids: string[];
};
type Action = 'create' | 'edit' | 'status' | 'delete' | 'notify';
function Panel({ devices }: { devices: boolean }) {
  const { message } = App.useApp();
  const [page, setPage] = useState(1);
  const [filter, setFilter] = useState<Record<string, string>>({});
  const queryLayout = useCompactQueryLayout(['text', 'text', 'status']);
  const [data, loading, reload] = useLoad(
    () =>
      api<PageData<Row>>(
        '/ota/' +
          (devices ? 'devices' : 'releases') +
          '?' +
          new URLSearchParams({ ...filter, page: String(page) }),
      ),
    [filter, page, devices],
  );
  const [cap, capLoading, reloadCap] = useLoad(
    () =>
      api<{ enabled: boolean; can_write: boolean; can_publish: boolean; max_file_bytes: number }>(
        '/ota/upload-capability',
      ),
    [],
  );
  const [action, setAction] = useState<Action>();
  const [selected, setSelected] = useState<Row>();
  const [busy, setBusy] = useState(false);
  const [uploading, setUploading] = useState(false);
  const [form] = Form.useForm();
  const editing = action === 'create' || action === 'edit';
  const open = (a: Action, row?: Row) => {
    form.resetFields();
    form.setFieldsValue({
      ...row,
      allowlist_device_ids: row?.allowlist_device_ids || [],
      next_status: row?.publish_status,
      reason: '',
    });
    setSelected(row);
    setAction(a);
  };
  const save = async () => {
    const fields = await form.validateFields();
    setBusy(true);
    try {
      const { reason, next_status, ...release } = fields;
      if (editing) release.board_id = release.board_id?.trim() || null;
      const base = '/ota/releases' + (selected ? '/' + encodeURIComponent(selected.id) : '');
      const revision = { reason, expected_revision: selected?.revision };
      if (editing) await api(base, json(selected ? 'PUT' : 'POST', { ...revision, release }));
      else if (action === 'status')
        await api(base + '/status', json('POST', { ...revision, status: next_status }));
      else if (action === 'delete') await api(base, json('DELETE', revision));
      else if (action === 'notify')
        await api(
          '/ota/devices/' + encodeURIComponent(selected!.device_id) + '/notify-check',
          json('POST', { reason }),
        );
      setAction(undefined);
      message.success(action === 'notify' ? '设备已确认通知' : '已保存');
      reload();
    } catch (error) {
      reportError(error, '固件操作失败');
    } finally {
      setBusy(false);
    }
  };
  const filterSubmit = (v: Record<string, string>) => {
    setPage(1);
    setFilter(
      Object.fromEntries(
        Object.entries(v)
          .filter(([, v]) => v?.trim())
          .map(([k, v]) => [k, v.trim()]),
      ),
    );
  };
  return (
    <>
      <div className="panel-actions">
        <Space>{devices ? '设备升级状态' : '固件版本'}</Space>
        <Space>
          {!devices && cap?.can_write && (
            <Button icon={<PlusOutlined />} type="primary" onClick={() => open('create')}>
              新建固件
            </Button>
          )}
          <RefreshButton
            loading={loading || capLoading}
            onClick={() => {
              reload();
              reloadCap();
            }}
          />
        </Space>
      </div>
      <QueryFilter
        {...queryLayout}
        name={devices ? 'ota-devices' : 'ota-releases'}
        submitter={queryActions(loading)}
        onFinish={async (values) => filterSubmit(values)}
        onReset={() => filterSubmit({})}
      >
        <ProFormText name="board_model" label="开发板" placeholder="开发板型号" />
        <ProFormText name="chip_model" label="芯片" placeholder="芯片型号" />
        <ProFormSelect
          name={devices ? 'status' : 'publish_status'}
          label="状态"
          options={options(devices ? states : releases)}
          placeholder="选择状态"
        />
      </QueryFilter>
      <Table<Row>
        rowKey={devices ? 'device_id' : 'id'}
        loading={loading}
        dataSource={data?.items}
        scroll={{ x: 1000 }}
        pagination={{
          current: page,
          pageSize: 20,
          total: data?.total,
          showSizeChanger: false,
          onChange: setPage,
          showTotal: (n) => '共 ' + n + ' 条',
        }}
        columns={[
          ...(devices ? [{ title: '设备 ID', dataIndex: 'device_id' }] : []),
          { title: '开发板', dataIndex: 'board_model' },
          { title: '芯片', dataIndex: 'chip_model' },
          { title: '硬件修订', dataIndex: 'hw_rev' },
          ...(devices
            ? [
                { title: '当前版本', dataIndex: 'current_version' },
                { title: '目标版本', dataIndex: 'target_version' },
                { title: '进度 (%)', dataIndex: 'progress' },
                { title: '最近检查', dataIndex: 'last_check_at', render: formatTime },
                { title: '最近上报', dataIndex: 'last_report_at', render: formatTime },
                { title: '错误码', dataIndex: 'error_code' },
                { title: '失败原因', dataIndex: 'error_message' },
              ]
            : [{ title: '固件版本', dataIndex: 'version' }]),
          {
            title: '状态',
            render: (_, r) => (devices ? states[r.status] : releases[r.publish_status]),
          },
          {
            title: '操作',
            render: (_, r) =>
              devices ? (
                <Button
                  type="link"
                  disabled={!cap?.can_publish}
                  icon={<SendOutlined />}
                  onClick={() => open('notify', r)}
                >
                  通知检查更新
                </Button>
              ) : (
                <Space wrap>
                  <Button
                    type="link"
                    disabled={!cap?.can_write || r.publish_status !== 'draft'}
                    icon={<EditOutlined />}
                    onClick={() => open('edit', r)}
                  >
                    编辑
                  </Button>
                  <Button
                    type="link"
                    disabled={!cap?.can_publish}
                    icon={<UploadOutlined />}
                    onClick={() => open('status', r)}
                  >
                    发布状态
                  </Button>
                  <Button
                    type="link"
                    danger
                    disabled={!cap?.can_write || !['draft', 'offline'].includes(r.publish_status)}
                    icon={<DeleteOutlined />}
                    onClick={() => open('delete', r)}
                  >
                    删除
                  </Button>
                </Space>
              ),
          },
        ]}
      />
      <Modal
        title={
          action
            ? {
                create: '新建固件',
                edit: '编辑固件',
                status: '调整发布状态',
                delete: '删除固件',
                notify: '通知设备检查更新',
              }[action]
            : ''
        }
        destroyOnHidden
        styles={{ body: { maxHeight: '65vh', overflowY: 'auto' } }}
        open={!!action}
        onCancel={() => setAction(undefined)}
        closable={!busy && !uploading}
        maskClosable={false}
        onOk={() => void save().catch(() => {})}
        confirmLoading={busy}
        okText="确认"
        cancelText="取消"
        okButtonProps={{
          icon: <CheckOutlined />,
          disabled: uploading,
          danger: action === 'delete',
        }}
        cancelButtonProps={{ icon: <CloseOutlined />, disabled: busy || uploading }}
      >
        <Form
          name={devices ? 'ota-device-action' : 'ota-release-action'}
          form={form}
          layout="vertical"
          preserve={false}
        >
          <Form.Item name="reason" label="操作理由" rules={[{ required: true, whitespace: true }]}>
            <Input maxLength={255} />
          </Form.Item>
          {editing && (
            <>
              {(
                ['board_model', 'chip_model', 'hw_rev', 'version', 'min_from_version'] as const
              ).map((key, i) => (
                <Form.Item
                  key={key}
                  name={key}
                  label={
                    [
                      '开发板型号',
                      '芯片型号',
                      '硬件修订（留空适用全部）',
                      '固件版本',
                      '最低当前版本',
                    ][i]
                  }
                  rules={[{ required: [0, 1, 3].includes(i) }]}
                >
                  <Input />
                </Form.Item>
              ))}
              <Form.Item name="board_id" label="开发板目录 ID（可选）">
                <Input placeholder="开发板目录中的 UUID" />
              </Form.Item>
              {cap?.enabled ? (
                <Upload.Dragger
                  accept=".bin,.rbl,.ota,.img"
                  disabled={busy || uploading}
                  showUploadList={false}
                  beforeUpload={async (file) => {
                    if (file.size > cap.max_file_bytes) {
                      message.error('文件超过大小上限');
                      return false;
                    }
                    try {
                      const { reason } = await form.validateFields(['reason']);
                      setUploading(true);
                      const body = new FormData();
                      body.append('file', file);
                      body.append('reason', reason);
                      const r = await api<{ url: string; size: number; sha256: string }>(
                        '/ota/files',
                        { method: 'POST', body },
                      );
                      form.setFieldsValue({
                        download_url: r.url,
                        file_size: r.size,
                        sha256: r.sha256,
                      });
                    } catch (error) {
                      reportError(error, '请核对操作理由和固件文件');
                    } finally {
                      setUploading(false);
                    }
                    return false;
                  }}
                >
                  {uploading
                    ? '正在上传…'
                    : '选择或拖入固件（最大 ' + cap.max_file_bytes / 1048576 + ' MiB）'}
                </Upload.Dragger>
              ) : (
                <p>请填写已上传固件的 HTTPS 下载地址、字节数及 SHA-256。</p>
              )}
              <Form.Item
                name="download_url"
                label="HTTPS 下载地址"
                rules={[{ required: true, pattern: /^https:\/\// }]}
              >
                <Input />
              </Form.Item>
              <Form.Item name="file_size" label="固件字节数" rules={[{ required: true }]}>
                <InputNumber min={1} precision={0} />
              </Form.Item>
              <Form.Item
                name="sha256"
                label="SHA-256"
                rules={[{ required: true, pattern: /^[a-f0-9]{64}$/i }]}
              >
                <Input />
              </Form.Item>
              <Form.Item name="signature" label="Ed25519 签名">
                <Input />
              </Form.Item>
              <Form.Item name="allowlist_device_ids" label="灰度设备 ID">
                <Select mode="tags" tokenSeparators={[',', ' ']} />
              </Form.Item>
              <Form.Item name="force_upgrade" label="强制升级" valuePropName="checked">
                <Switch />
              </Form.Item>
              <Form.Item name="changelog" label="更新说明">
                <Input.TextArea />
              </Form.Item>
            </>
          )}
          {action === 'status' && (
            <Form.Item name="next_status" label="发布状态" rules={[{ required: true }]}>
              <Select options={options(releases)} />
            </Form.Item>
          )}
        </Form>
      </Modal>
    </>
  );
}
export function OTAPage() {
  return (
    <>
      {pageTitle('固件升级', '按开发板发布固件，查看设备升级进度。')}
      <Tabs
        items={[
          { key: 'releases', label: '固件管理', children: <Panel devices={false} /> },
          { key: 'devices', label: '设备状态', children: <Panel devices /> },
        ]}
      />
    </>
  );
}
