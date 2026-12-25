import assert from 'node:assert/strict';
import { test } from 'node:test';
import { decideMedia, type Device, type PlatformCapabilities } from '../src/domain/devices.ts';
const weapp: PlatformCapabilities = { platform: 'weapp', playback: true, authorization: true, wechatCall: true };
const device: Device = { device_id: 'fixture-device', device_name: '测试设备', status: 1, online: true, profiles: { stream: { up_video_mt: ['h264'] }, voip: { up_video_mt: 'none', down_video_mt: 'none' } } };
test('播放不依赖微信通话授权，不借用 voip profile', () => {
  for (const state of ['unknown', 'missing', 'disabled', 'authorized'] as const) {
    assert.deepEqual(decideMedia('playback', device, state, weapp), { action: 'playback', profile: device.profiles!.stream });
  }
  assert.deepEqual(decideMedia('playback', { ...device, profiles: { voip: { up_video_mt: 'h264' }, call: { up_video_mt: 'none' } } }, 'authorized', weapp), { action: 'playback', profile: {} });
});
test('实时流有视频不代表微信通话有视频', () => {
  const result = decideMedia('wechat-voice', device, 'authorized', weapp);
  assert.equal(result.action, 'wechat-call');
  if (result.action === 'wechat-call') { assert.equal(result.roomType, 'voice'); assert.equal(result.callerCamera, false); assert.equal(result.listenerCamera, false); }
});
test('上行视频决定能否视频呼叫，下行视频决定是否开启手机摄像头', () => {
  for (const [profile, callerCamera] of [
    [{ up_video_mt: 'h264', no_video: true }, false],
    [{ up_video_mt: 'h264', down_video_mt: 'mjpeg' }, true],
  ] as const) {
    const target = { ...device, profiles: { voip: profile } };
    assert.deepEqual(decideMedia('wechat-video', target, 'authorized', weapp), {
      action: 'wechat-call', roomType: 'video', callerCamera, listenerCamera: true, profile,
    });
    assert.deepEqual(decideMedia('wechat-voice', target, 'authorized', weapp), {
      action: 'wechat-call', roomType: 'voice', callerCamera: false, listenerCamera: false, profile,
    });
  }
  for (const profile of [
    { down_video_mt: 'mjpeg' },
    { up_video_mt: 'none' },
    { up_video_mt: [] },
    { up_video_mt: 'invalid', has_camera: true },
  ]) {
    const target = { ...device, profiles: { voip: profile } };
    assert.equal(decideMedia('wechat-video', target, 'authorized', weapp).action, 'blocked');
    assert.equal(decideMedia('wechat-voice', target, 'authorized', weapp).action, 'wechat-call');
  }
});
test('未授权、授权关闭、读取失败不能混为一谈', () => {
  assert.equal(decideMedia('wechat-voice', device, 'unknown', weapp).action, 'refresh-authorization');
  assert.equal(decideMedia('wechat-voice', device, 'missing', weapp).action, 'authorize');
  assert.equal(decideMedia('wechat-voice', device, 'disabled', weapp).action, 'open-settings');
  assert.equal(decideMedia('authorize', { ...device, online: false }, 'missing', weapp).action, 'authorize');
  assert.equal(decideMedia('wechat-voice', { ...device, online: false }, 'authorized', weapp).action, 'blocked');
});
test('浏览器不调用微信授权或通话，能力缺失不静默降级为另一种业务', () => {
  const web: PlatformCapabilities = { platform: 'h5', playback: true, authorization: false, wechatCall: false };
  assert.equal(decideMedia('wechat-voice', device, 'authorized', web).action, 'blocked');
  assert.equal(decideMedia('authorize', device, 'missing', web).action, 'blocked');
  assert.equal(decideMedia('playback', device, 'missing', web).action, 'playback');
  assert.equal(decideMedia('playback', device, 'authorized', { ...weapp, playback: false }).action, 'blocked');
});

test('主人和访客无需上报播放能力，存在 stream 时沿用设备参数', () => {
  const web: PlatformCapabilities = { platform: 'h5', playback: true, authorization: false, wechatCall: false };
  for (const platform of [weapp, web]) {
    for (const share_id of [undefined, '17']) for (const profiles of [undefined, { stream: {} }, { stream: { up_video_mt: 'none' } }, { voip: device.profiles!.voip }, device.profiles]) {
      const shared: Device = { ...device, share_id, profiles };
      assert.deepEqual(decideMedia('playback', shared, 'unknown', platform), { action: 'playback', profile: shared.profiles?.stream ?? {} });
      assert.equal(decideMedia('playback', { ...shared, online: false }, 'authorized', platform).action, 'blocked');
    }
  }
});
