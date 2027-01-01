import assert from 'node:assert/strict';
import test from 'node:test';
import { commonServiceRows, configBadges, configFormValues } from './config-status.ts';

test('published MQTT shows usable state without blocking warnings', () => {
  const badges = configBadges(
    { required: true, blocking: true, test_kind: 'mqtt', reload: 'restart' },
    true,
  );

  assert.deepEqual(badges, [
    { color: 'success', label: '已测试可用' },
    { color: 'processing', label: '配置变更后需服务器重启' },
  ]);
});

test('unpublished blocking config explains the startup impact', () => {
  assert.deepEqual(
    configBadges({ required: true, blocking: true, test_kind: 'mqtt', reload: 'restart' }, false),
    [
      { color: 'gold', label: '必填' },
      { color: 'error', label: '未配置，将阻塞业务' },
      { color: 'processing', label: '配置后需服务器重启' },
    ],
  );
});

test('published config without an online probe only claims configured state', () => {
  assert.deepEqual(configBadges({ required: true, blocking: true, reload: 'restart' }, true), [
    { color: 'success', label: '已配置' },
    { color: 'processing', label: '配置变更后需服务器重启' },
  ]);
});

test('common config stays renderable when every service is offline', () => {
  const rows = commonServiceRows([
    {
      service: 'user-server',
      status: 'offline',
      instances: null,
    },
  ]);

  assert.deepEqual(rows, [
    {
      service: 'user-server',
      status: 'offline',
      instance_id: '—',
      node: '—',
    },
  ]);
});

test('common config keeps reported instances and accepts an empty list', () => {
  assert.deepEqual(
    commonServiceRows([
      { service: 'user-server', status: 'offline', instances: [] },
      {
        service: 'voip-server',
        status: 'healthy',
        instances: [{ instance_id: 'voip-1', node: 'node-1' }],
      },
    ]),
    [
      { service: 'user-server', status: 'offline', instance_id: '—', node: '—' },
      {
        service: 'voip-server',
        status: 'healthy',
        instance_id: 'voip-1',
        node: 'node-1',
      },
    ],
  );
});

test('editing legacy limits fills only omitted settings and preserves explicit values', () => {
  const old = { window: '1h', max_per_email: 2, max_per_ip: 8 };
  const defaults = {
    window: '15m',
    max_per_email: 5,
    max_per_ip: 20,
    cooldown: '60s',
    max_per_target_day: 10,
    max_per_ip_day: 200,
    max_per_day: 2000,
    max_per_minute: 30,
  };
  const edited = configFormValues('email.send_rate_limit', defaults, old);
  assert.deepEqual(JSON.parse(JSON.stringify(edited)), { ...defaults, ...old });
  assert.deepEqual(
    configFormValues('sms.send_rate_limit', { max_per_day: 1000 }, { max_per_day: 0 }),
    { max_per_day: 0 },
  );
  const sms = { max_per_day: 1000, max_per_ip_day: 200 };
  const published = { max_per_day: 300, max_per_ip_day: 50 };
  assert.deepEqual(configFormValues('sms.send_rate_limit', sms, {}), sms);
  assert.deepEqual(configFormValues('sms.send_rate_limit', sms, published), published);
  assert.equal(configFormValues('smtp', defaults, old), old);
});

test('room policy fills old rows and preserves disabled offline recovery', () => {
  const defaults = { room_ttl_hours: 12, ring_ttl_seconds: 90, offline_grace_seconds: 60 };
  const old = { room_ttl_hours: 2 };
  assert.deepEqual(configFormValues('call.room_policy', defaults, old), { ...defaults, ...old });
  const disabled = { ...old, offline_grace_seconds: 0 };
  assert.deepEqual(configFormValues('call.room_policy', defaults, disabled), {
    ...defaults,
    ...disabled,
  });
});
