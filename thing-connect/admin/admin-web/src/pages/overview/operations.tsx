import { Card, Col, Collapse, Descriptions, Row, Space, Statistic, Table } from 'antd';
import { VoIPCancellationStatus } from '../voip-cancellation-status';
import {
  formatTime,
  ServiceVersion,
  serviceStatusTag as statusTag,
  type AnyRow,
} from '../../shared/admin-ui';
import { auditActionName, resourceName, serviceName } from '../../shared/admin-metadata';
export type Status = { services: AnyRow[]; recent_audits: AnyRow[] };
export function Operations({ data }: { data: Status }) {
  const services = data.services || [];
  return (
    <Collapse
      items={[
        {
          key: 'services',
          label: (
            <strong>
              运维监控与最近操作 · {services.filter((s) => s.status === 'healthy').length}/
              {services.length} 服务健康
            </strong>
          ),
          children: (
            <>
              <Row gutter={[16, 16]}>
                {services.map((service) => (
                  <Col xs={24} md={12} xl={8} key={service.service}>
                    <Card title={serviceName(service.service)} extra={statusTag(service.status)}>
                      <Space size="large">
                        <Statistic title="实例数" value={service.instance_count} />
                        <Statistic title="健康实例" value={service.healthy_count} />
                      </Space>
                      <Collapse
                        ghost
                        items={(service.instances || []).map((x: AnyRow) => ({
                          key: x.instance_id,
                          label: x.instance_id,
                          children: (
                            <Descriptions
                              size="small"
                              column={1}
                              items={[
                                {
                                  key: 'node',
                                  label: '节点 / 区域',
                                  children: [x.node, x.zone].filter(Boolean).join(' / ') || '—',
                                },
                                {
                                  key: 'version',
                                  label: '程序版本',
                                  children: (
                                    <ServiceVersion version={x.version} commit={x.commit} />
                                  ),
                                },
                                ...(service.service === 'voip-server' &&
                                x.dependencies?.share_call_cancel
                                  ? [
                                      {
                                        key: 'share_call_cancel',
                                        label: '共享通话撤销',
                                        children: <VoIPCancellationStatus instance={x} />,
                                      },
                                    ]
                                  : []),
                                {
                                  key: 'revision',
                                  label: '各项配置版本',
                                  children:
                                    Object.entries(x.config_revision || {})
                                      .map(([key, value]) => `${key}: r${value}`)
                                      .join('；') || '未上报',
                                },
                              ]}
                            />
                          ),
                        }))}
                      />
                    </Card>
                  </Col>
                ))}
              </Row>
              <Card title="最近管理操作" className="recent-audits">
                <Table
                  scroll={{ x: 900 }}
                  rowKey="id"
                  size="small"
                  pagination={false}
                  dataSource={data.recent_audits?.slice(0, 5)}
                  columns={[
                    { title: '时间', dataIndex: 'created_at', render: formatTime },
                    { title: '管理员', render: (_, r) => r.email || `#${r.admin_user_id || '—'}` },
                    {
                      title: '操作',
                      dataIndex: 'action',
                      render: (v: string) => auditActionName(v),
                    },
                    {
                      title: '对象',
                      render: (_, r) => `${resourceName(r.resource_type)} ${r.resource_id}`,
                    },
                  ]}
                />
              </Card>
            </>
          ),
        },
      ]}
    />
  );
}
