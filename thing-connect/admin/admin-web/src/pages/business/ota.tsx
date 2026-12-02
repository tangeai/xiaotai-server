import { useState } from 'react';
import {
  App,
  Button,
  Col,
  Collapse,
  Descriptions,
  Row as GridRow,
  Form,
  Input,
  InputNumber,
  Modal,
  Select,
  Radio,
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
  EyeOutlined,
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
  board_model: string;
  chip_model: string;
  hw_rev: string;
  firmware_family: string;
  id: string;
  device_id: string;
  revision: number;
  publish_status: keyof typeof releases;
  status: keyof typeof states;
  firmware_version: string;
  build_number: number;
  allowlist_device_ids: string[];
  board_id: string | null;
  min_from_version: string;
  download_url: string;
  file_size: number;
  sha256: string;
  signature: string;
  force_upgrade: boolean;
  changelog: string;
};
function firmwareTargetItems(row: Row) {
  return [
    { key: 'board', label: '开发板型号', children: row.board_model },
    { key: 'chip', label: '芯片型号', children: row.chip_model },
    {
      key: 'family',
      label: '固件来源标识',
      children: row.firmware_family || '默认',
    },
    { key: 'hw', label: '硬件修订', children: row.hw_rev || '全部' },
    { key: 'firmware_version', label: '固件版本', children: row.firmware_version },
    { key: 'build', label: '构建号', children: row.build_number },
  ];
}
type Action = 'create' | 'edit' | 'status' | 'delete' | 'notify';
async function uploadFirmware(file: File, reason: string) {
  if (!crypto.subtle) throw new Error('请通过 HTTPS 打开管理后台，再上传固件');
  const hash = await crypto.subtle.digest('SHA-256', await file.arrayBuffer());
  const sha256 = Array.from(new Uint8Array(hash), (byte) =>
    byte.toString(16).padStart(2, '0'),
  ).join('');
  const grant = await api<{ action: string; fields: Record<string, string>; download_url: string }>(
    '/ota/files/authorize',
    json('POST', { name: file.name, size: file.size, sha256, reason }),
  );
  const body = new FormData();
  for (const [key, value] of Object.entries(grant.fields)) body.append(key, value);
  body.append('file', file);
  const controller = new AbortController();
  const timer = window.setTimeout(() => controller.abort(), 120000);
  try {
    const response = await fetch(grant.action, {
      method: 'POST',
      body,
      credentials: 'omit',
      redirect: 'error',
      referrerPolicy: 'no-referrer',
      signal: controller.signal,
    });
    if (!response.ok)
      throw new Error('对象存储拒绝上传（HTTP ' + response.status + '），请核对存储配置和写入权限');
  } catch (error) {
    if (error instanceof TypeError || controller.signal.aborted)
      throw new Error('无法完成固件上传，请检查网络、存储桶 CORS 设置并刷新页面后重试');
    throw error;
  } finally {
    window.clearTimeout(timer);
  }
  return { download_url: grant.download_url, file_size: file.size, sha256 };
}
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
  const [detail, setDetail] = useState<Row>();
  const [selected, setSelected] = useState<Row>();
  const [busy, setBusy] = useState(false);
  const [source, setSource] = useState<'link' | 'file'>('link');
  const [file, setFile] = useState<File>();
  const [uploaded, setUploaded] = useState<Awaited<ReturnType<typeof uploadFirmware>>>();
  const [form] = Form.useForm();
  const editing = action === 'create' || action === 'edit';
  const open = (a: Action, row?: Row) => {
    setSource(a === 'create' && cap?.enabled ? 'file' : 'link');
    setFile(undefined);
    setUploaded(undefined);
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
      if (editing && source === 'file') {
        if (!file) throw new Error('请选择固件文件');
        const meta = uploaded || (await uploadFirmware(file, reason));
        setUploaded(meta);
        Object.assign(release, meta);
      }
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
          {
            title: '固件来源标识',
            dataIndex: 'firmware_family',
            render: (v: string) => v || '默认',
          },
          { title: '硬件修订', dataIndex: 'hw_rev' },
          ...(devices
            ? [
                { title: '当前版本', dataIndex: 'current_version' },
                { title: '当前构建号', dataIndex: 'build_number' },
                { title: '目标版本', dataIndex: 'target_version' },
                { title: '目标构建号', dataIndex: 'target_build_number' },
                { title: '进度 (%)', dataIndex: 'progress' },
                { title: '最近检查', dataIndex: 'last_check_at', render: formatTime },
                { title: '最近上报', dataIndex: 'last_report_at', render: formatTime },
                { title: '错误码', dataIndex: 'error_code' },
                { title: '失败原因', dataIndex: 'error_message' },
              ]
            : [
                { title: '固件版本', dataIndex: 'firmware_version' },
                { title: '构建号', dataIndex: 'build_number' },
              ]),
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
                  <Button type="link" icon={<EyeOutlined />} onClick={() => setDetail(r)}>
                    查看详情
                  </Button>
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
      {detail && (
        <Modal
          open
          title="固件详情"
          width={720}
          centered
          footer={null}
          onCancel={() => setDetail(undefined)}
          styles={{ body: { maxHeight: '70vh', overflowY: 'auto', overflowWrap: 'anywhere' } }}
        >
          <Descriptions
            size="small"
            column={{ xs: 1, sm: 2 }}
            items={[
              ...firmwareTargetItems(detail),
              { key: 'status', label: '发布状态', children: releases[detail.publish_status] },
              { key: 'min', label: '最低当前版本', children: detail.min_from_version || '不限' },
              { key: 'force', label: '强制升级', children: detail.force_upgrade ? '是' : '否' },
              { key: 'size', label: '固件字节数', children: detail.file_size },
            ]}
          />
          <Descriptions
            size="small"
            column={1}
            items={[
              { key: 'id', label: '发布 ID', children: detail.id },
              {
                key: 'board_id',
                label: '开发板目录 ID',
                children: detail.board_id || '未关联',
              },
              { key: 'url', label: '固件下载地址', children: detail.download_url },
              { key: 'digest', label: 'SHA-256', children: detail.sha256 },
              {
                key: 'signature',
                label: 'Ed25519 签名',
                children: detail.signature || '未配置',
              },
              {
                key: 'allowlist',
                label: '灰度设备 ID',
                children: detail.allowlist_device_ids?.join('、') || '无',
              },
              {
                key: 'notes',
                label: '更新说明',
                children: (
                  <span style={{ whiteSpace: 'pre-wrap' }}>{detail.changelog || '未填写'}</span>
                ),
              },
            ]}
          />
        </Modal>
      )}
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
        width={editing ? 760 : undefined}
        centered
        destroyOnHidden
        styles={{ body: { maxHeight: '65vh', overflowY: 'auto' } }}
        open={!!action}
        onCancel={() => {
          if (!busy) setAction(undefined);
        }}
        closable={!busy}
        maskClosable={false}
        onOk={() => void save().catch(() => {})}
        confirmLoading={busy}
        okText={editing ? '保存草稿' : '确认'}
        cancelText="取消"
        okButtonProps={{
          icon: <CheckOutlined />,
          disabled: busy,
          danger: action === 'delete',
        }}
        cancelButtonProps={{ icon: <CloseOutlined />, disabled: busy }}
      >
        <Form
          name={devices ? 'ota-device-action' : 'ota-release-action'}
          form={form}
          disabled={busy}
          layout="vertical"
          preserve={false}
        >
          {editing && (
            <>
              <Form.Item
                label="固件来源"
                extra={!cap?.enabled && '要上传本地文件，请在系统配置中启用并发布 OTA 对象存储。'}
              >
                <Radio.Group value={source} onChange={(e) => setSource(e.target.value)}>
                  <Radio.Button value="file" disabled={!cap?.enabled}>
                    上传文件
                  </Radio.Button>
                  <Radio.Button value="link">填写链接</Radio.Button>
                </Radio.Group>
              </Form.Item>
              {source === 'file' && cap ? (
                <Form.Item label="固件文件" required>
                  <Upload.Dragger
                    accept=".bin,.rbl,.ota,.img"
                    disabled={busy}
                    multiple={false}
                    showUploadList={false}
                    beforeUpload={(f) => {
                      if (
                        !/\.(bin|rbl|ota|img)$/i.test(f.name) ||
                        !f.size ||
                        f.size > cap.max_file_bytes
                      ) {
                        setFile(undefined);
                        setUploaded(undefined);
                        message.error(
                          '请选择支持的非空固件文件，大小不超过 ' +
                            cap.max_file_bytes / 1048576 +
                            ' MiB',
                        );
                      } else {
                        setFile(f);
                        setUploaded(undefined);
                      }
                      return false;
                    }}
                  >
                    {file
                      ? file.name + '（' + file.size + ' 字节）'
                      : '选择或拖入固件（最大 ' + cap.max_file_bytes / 1048576 + ' MiB）'}
                  </Upload.Dragger>
                </Form.Item>
              ) : (
                <>
                  <Form.Item
                    preserve
                    name="download_url"
                    label="固件下载地址"
                    rules={[
                      { required: true, pattern: /^https?:\/\// },
                      {
                        validator: (_, value) =>
                          new TextEncoder().encode(value || '').length <= 255
                            ? Promise.resolve()
                            : Promise.reject(new Error('完整下载地址最多 255 字节')),
                      },
                    ]}
                  >
                    <Input />
                  </Form.Item>
                  <Form.Item
                    preserve
                    name="file_size"
                    label="固件字节数"
                    rules={[{ required: true }]}
                  >
                    <InputNumber min={1} precision={0} />
                  </Form.Item>
                  <Form.Item
                    preserve
                    name="sha256"
                    label="SHA-256"
                    rules={[{ required: true, pattern: /^[a-f0-9]{64}$/i }]}
                  >
                    <Input />
                  </Form.Item>
                </>
              )}
              <GridRow gutter={16}>
                {(
                  [
                    ['board_model', '开发板型号'],
                    ['chip_model', '芯片型号'],
                    ['firmware_version', '固件版本'],
                  ] as const
                ).map(([key, label]) => (
                  <Col xs={24} sm={8} key={key}>
                    <Form.Item
                      name={key}
                      label={label}
                      rules={[{ required: true, whitespace: true }]}
                    >
                      <Input placeholder={key === 'firmware_version' ? '例如 1.2.0' : undefined} />
                    </Form.Item>
                  </Col>
                ))}
                <Col xs={24} sm={8}>
                  <Form.Item
                    name="build_number"
                    label="构建号"
                    extra="同版本下，设备只会收到构建号更大的固件。"
                    initialValue={1}
                    rules={[{ required: true, type: 'integer', min: 1, max: 4294967295 }]}
                  >
                    <InputNumber min={1} max={4294967295} precision={0} />
                  </Form.Item>
                </Col>
                <Col xs={24} sm={16}>
                  <Form.Item
                    name="firmware_family"
                    label="固件来源标识（可选）"
                    extra="留空表示默认来源，会匹配未声明来源的同型号设备。"
                    rules={[
                      {
                        validator: (_, value?: string) =>
                          Array.from((value || '').trim()).length <= 128
                            ? Promise.resolve()
                            : Promise.reject(new Error('固件来源标识最多 128 个字符')),
                      },
                    ]}
                  >
                    <Input placeholder="例如 team/repo，与设备上报值一致" />
                  </Form.Item>
                </Col>
              </GridRow>
            </>
          )}
          {action === 'status' && selected && (
            <Descriptions
              title="目标固件"
              size="small"
              column={{ xs: 1, sm: 2 }}
              items={firmwareTargetItems(selected)}
            />
          )}
          <Form.Item name="reason" label="操作理由" rules={[{ required: true, whitespace: true }]}>
            <Input maxLength={255} />
          </Form.Item>
          {editing && (
            <Collapse
              key={action + (selected?.id || '')}
              size="small"
              items={[
                {
                  key: 'options',
                  label: '更多选项（升级范围、签名和更新说明）',
                  forceRender: true,
                  children: (
                    <>
                      <GridRow gutter={16}>
                        <Col xs={24} sm={12}>
                          <Form.Item name="hw_rev" label="硬件修订">
                            <Input placeholder="留空适用全部硬件修订" />
                          </Form.Item>
                        </Col>
                        <Col xs={24} sm={12}>
                          <Form.Item name="min_from_version" label="最低当前版本">
                            <Input placeholder="留空允许所有较低版本" />
                          </Form.Item>
                        </Col>
                      </GridRow>
                      <Form.Item name="board_id" label="开发板目录 ID">
                        <Input placeholder="可选，填写开发板目录中的 UUID" />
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
                  ),
                },
              ]}
            />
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
