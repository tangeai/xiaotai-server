import Taro from '@tarojs/taro';
import { withDeadline } from '../domain/deadline';
import { decideMedia, type Device, type MediaIntent, type PlatformCapabilities } from '../domain/devices';
import { request, token, ApiError } from '../services/api';
import type { DeviceAuthorization } from './media';
import { buildVideoUIConfig, cachedProfile, incomingDeviceID, updateDeviceVideoProfileCache, downVideoRotationOption } from './voip/voip-video-profile';
import { buildVoipUIConfig, CALL_DIRECTION, phoneDisplaySnapshot } from './voip/voip-ui-config';
import { parseIncomingQuery } from './voip/voip-incoming-query';
export type { DeviceAuthorization } from './media';

type CallDirection = 'incoming' | 'outgoing';
type Call = { deviceId: string; roomId: string; session: string; direction: CallDirection };
type VoipEvent = { eventName: string; roomId?: string; groupId?: string; deviceId?: string; sn?: string; callerId?: string; isCaller?: unknown };
type IncomingUpdate = { call: Call; config: object };

interface VoipPlugin {
  CALL_PAGE_PATH: string;
  callDevice(options: object): Promise<{ roomId: string }>;
  setUIConfig(config: object): void;
  forceHangUpVoip(roomId: string): void;
  getPluginEnterOptions?(): object;
  getPluginOnloadOptions?(): object;
  onVoipEvent(callback: (event: VoipEvent) => void): void;
}
declare function requirePlugin(name: string): { default: VoipPlugin };
declare const wx: {
  getDeviceVoIPList(options: { success(value: { list: { sn: string; status: number }[] }): void; fail(error: unknown): void }): void;
  requestDeviceVoIP(options: { sn: string; snTicket: string; modelId: string; deviceName: string; success(): void; fail(error: { errCode?: number }): void }): void;
};
let plugin: VoipPlugin | undefined;
let currentCall: Call | undefined;
let incomingTimer: ReturnType<typeof setTimeout> | undefined;
let calling = false;
const endedRooms = new Set<string>();
const appId = () => Taro.getAccountInfoSync().miniProgram.appId;

function direction(isCaller: unknown): CallDirection | undefined {
  if (isCaller === true || isCaller === 1 || isCaller === 'true' || isCaller === '1') return 'outgoing';
  if (isCaller === false || isCaller === 0 || isCaller === 'false' || isCaller === '0') return 'incoming';
}

function optionRoomIDs(options?: Record<string, unknown>) {
  return [options?.roomId, options?.groupId, options?.room_id, options?.wx_room_id]
    .map(value => typeof value === 'string' ? value.trim() : '')
    .filter(Boolean);
}

function readIncomingUpdate(options?: object, event?: VoipEvent): IncomingUpdate | undefined {
  if (!options || calling || currentCall?.direction === 'outgoing') return;
  const query = parseIncomingQuery(options, 'taro', () => {}) as Record<string, unknown>;
  const envelope = options as Record<string, unknown>;
  const directions = [query.isCaller, envelope.isCaller, event?.isCaller].map(direction);
  if (directions.includes('outgoing')) return;
  const roomIDs = [...optionRoomIDs(query), ...optionRoomIDs(envelope)];
  const [roomId] = roomIDs;
  const deviceId = incomingDeviceID(query) || incomingDeviceID(envelope);
  // The plugin getters expose shared options. A page event may only corroborate
  // their identity, never supply the missing identity of those options.
  if (!roomId || !deviceId || endedRooms.has(roomId)) return;
  const deviceIsCaller = [query.callerId, query.caller_id, envelope.callerId, envelope.caller_id, event?.callerId].includes(deviceId);
  if (!directions.includes('incoming') && !deviceIsCaller) return;
  if ([...roomIDs, ...optionRoomIDs(event)].some(id => id !== roomId)) return;
  if ([incomingDeviceID(query), incomingDeviceID(envelope), event?.deviceId, event?.sn, event?.callerId].some(id => id && id !== deviceId)) return;
  const session = token();
  if (currentCall && (currentCall.roomId !== roomId || currentCall.deviceId !== deviceId || currentCall.session !== session)) return;
  const call = currentCall ??= { roomId, deviceId, session, direction: 'incoming' };
  const ui = buildVideoUIConfig(query, cachedProfile(deviceId));
  const config = buildVoipUIConfig(CALL_DIRECTION.DEVICE_TO_MINI_PROGRAM, ui, phoneDisplaySnapshot(undefined).recommendedContainAspectRatio);
  return { call, config };
}

function applyIncomingUpdate(update: IncomingUpdate) {
  if (calling || currentCall !== update.call || token() !== update.call.session) return;
  plugin?.setUIConfig(update.config);
}

function retireRoom(roomId: string) {
  endedRooms.add(roomId);
  if (endedRooms.size > 64) {
    const oldest = endedRooms.values().next().value;
    if (oldest !== undefined) endedRooms.delete(oldest);
  }
}

export function refreshIncomingMedia() {
  try {
    const update = readIncomingUpdate(plugin?.getPluginEnterOptions?.());
    if (update) applyIncomingUpdate(update);
  } catch { /* Keep plugin defaults if no incoming profile is available. */ }
}
export function initializeMedia() {
  if (plugin || Taro.getDeviceInfo().platform === 'devtools') return;
  try {
    plugin = requirePlugin('wmpf-voip').default;
    refreshIncomingMedia();
    plugin.onVoipEvent(event => {
      if (event.eventName === 'callPageOnShow') {
        try {
          const update = readIncomingUpdate(plugin?.getPluginOnloadOptions?.(), event);
          if (!update) return;
          clearTimeout(incomingTimer);
          const timer = setTimeout(() => {
            if (incomingTimer !== timer) return;
            incomingTimer = undefined;
            try { applyIncomingUpdate(update); } catch { /* Keep defaults. */ }
          }, 0);
          incomingTimer = timer;
          applyIncomingUpdate(update);
        } catch { /* Keep defaults. */ }
        return;
      }
      const localEnd = ['cancelVoip', 'abortVoip', 'hangUpVoip', 'joinFailCaller'].includes(event.eventName);
      if (!localEnd && !['rejectVoip', 'busy', 'timeout', 'endVoip', 'finishVoip'].includes(event.eventName)) return;
      const roomIDs = optionRoomIDs(event);
      const [roomId] = roomIDs;
      if (!roomId || roomIDs.some(id => id !== roomId)) return;
      if (!currentCall || roomId !== currentCall.roomId) {
        retireRoom(roomId);
        return;
      }
      const call = currentCall;
      const eventDirection = direction(event.isCaller);
      if (eventDirection && eventDirection !== call.direction) return;
      if ([event.deviceId, event.sn, call.direction === 'incoming' ? event.callerId : undefined].some(id => id && id !== call.deviceId)) return;
      clearTimeout(incomingTimer);
      incomingTimer = undefined;
      currentCall = undefined;
      retireRoom(call.roomId);
      if (call.direction === 'incoming') return;
      if (call.session === token() && ['busy', 'timeout'].includes(event.eventName)) {
        void Taro.showToast({ title: event.eventName === 'busy' ? '设备正在通话，请稍后重试' : '设备无人接听，请稍后重试', icon: 'none' });
      }
      if (localEnd && call.session === token()) {
        void request('/v1/voip/user/cancel', 'POST', { device_id: call.deviceId, wx_room_id: call.roomId, wx_app_id: appId() })
          .catch(() => Taro.showToast({ title: '结束通话通知未送达，请检查设备状态', icon: 'none' }));
      }
    });
  } catch { plugin = undefined; }
}
export function cacheDeviceMedia(devices: Device[]) { updateDeviceVideoProfileCache(devices); }
export function mediaCapabilities(): PlatformCapabilities {
  return { platform: 'weapp', playback: true, authorization: typeof wx.getDeviceVoIPList === 'function' && typeof wx.requestDeviceVoIP === 'function', wechatCall: !!plugin?.callDevice && !!plugin.CALL_PAGE_PATH };
}
function requireSession(session: string) {
  if (session !== token()) throw new ApiError(-1, '登录状态已变更，请重试');
}

async function wechatLogin(session: string) {
  requireSession(session);
  const login = await Taro.login({ timeout: 10000 });
  requireSession(session);
  if (!login.code) throw new ApiError(-1, '微信登录失败，请重试');
  const result = await request<{ wx_user_openid: string }>('/v1/voip/user/wechat-mini-login', 'POST', { code: login.code, wx_app_id: appId() });
  if (!result?.wx_user_openid) throw new ApiError(-1, '微信身份获取失败，请重试');
  return result.wx_user_openid;
}
export async function refreshAuthorizations(devices: Device[], session = token()): Promise<Record<string, DeviceAuthorization>> {
  requireSession(session);
  const result: Record<string, DeviceAuthorization> = Object.fromEntries(devices.map(d => [d.device_id, { state: 'unknown', serverSynced: false }]));
  if (!mediaCapabilities().authorization) return result;
  try {
    const native = await withDeadline<{ list: { sn: string; status: number }[] }>((resolve, reject) => wx.getDeviceVoIPList({ success: resolve, fail: reject }), 10000, '微信授权状态读取超时，请重试');
    const list = new Map((native.list || []).map(item => [item.sn, item.status]));
    for (const device of devices) result[device.device_id].state = list.has(device.device_id) ? list.get(device.device_id) === 1 ? 'authorized' : 'disabled' : 'missing';
  } catch { requireSession(session); return result; }
  try {
    await wechatLogin(session);
    requireSession(session);
    const server = await request<{ list: { device_id: string; authorized_device_name?: string }[] }>('/v1/voip/user/auth-list', 'GET', { wx_app_id: appId() });
    for (const item of server.list || []) if (result[item.device_id]) { result[item.device_id].serverSynced = true; result[item.device_id].authorizedName = item.authorized_device_name; }
  } catch { /* Read failure must never be interpreted as revocation. */ }
  requireSession(session);
  return result;
}
async function authorize(device: Device, session: string) {
  requireSession(session);
  if (!device.device_name.trim()) throw new ApiError(-1, '请先在更多菜单中设置设备名称');
  const ticket = await request<{ sn_ticket: string; device_name: string }>('/v1/voip/user/sn-ticket', 'POST', { device_id: device.device_id, wx_app_id: appId() });
  requireSession(session);
  if (!ticket.sn_ticket || !ticket.device_name?.trim()) throw new ApiError(-1, '授权票据不可用，请刷新设备后重试');
  let created = true;
  await withDeadline<void>((resolve, reject) => wx.requestDeviceVoIP({
    sn: device.device_id, snTicket: ticket.sn_ticket, modelId: WX_MODEL_ID, deviceName: ticket.device_name,
    success: resolve, fail: error => { if (error.errCode === 10001) { created = false; resolve(); } else reject(new ApiError(-1, '微信授权未完成，请重试')); },
  }), 120000, '微信授权等待超时，请重新操作');
  const openId = await wechatLogin(session);
  requireSession(session);
  await request('/v1/voip/user/report-auth', 'POST', { device_id: device.device_id, wx_app_id: appId(), wx_model_id: WX_MODEL_ID, wx_open_id: openId, device_name: ticket.device_name, authorization_created: created });
}

function dialError(error: unknown): ApiError {
  const code = typeof error === 'object' && error !== null && 'errCode' in error ? error.errCode : undefined;
  // Only documented wmpf-voip codes are eligible for display. Plugin messages
  // and nested causes can contain device and account identifiers.
  let message: string;
  switch (code) {
    case 2: case 4: case 13: case 14: case 17: case 22: case 1000: case 1001: case 1004:
      message = '微信通话配置有误，请联系管理员'; break;
    case 7: case 8: case 9: case 19: case 20:
      message = '微信身份或通话授权有误，请重新打开小程序并检查授权'; break;
    case 12: case 15: case 23: case 24: case 2103:
      message = '微信通话能力暂不可用，请联系管理员'; break;
    case 1005: case 2001: case 2100:
      message = '已有通话正在进行，请结束后重试'; break;
    case 1006: case 1007: case 1011:
      message = '当前环境不支持微信通话，请使用最新版手机微信'; break;
    case 2007: case 2102:
      message = '微信无法使用麦克风或摄像头，请检查权限后重试'; break;
    case 1: case 3: case 5: case 1002: case 1003: case 1008:
    case 2000: case 2002: case 2003: case 2004: case 2005: case 2006: case 2008: case 2009: case 2010: case 2104:
      message = '微信通话发起失败，请稍后重试'; break;
    default:
      return new ApiError(-1, '微信通话发起失败，请重试');
  }
  return new ApiError(code, `${message}（微信错误码 ${code}）`);
}

export async function performMedia(intent: MediaIntent, device: Device, authorization: DeviceAuthorization, onAuthorization?: (auth: DeviceAuthorization) => void): Promise<void> {
  const isCall = intent === 'wechat-voice' || intent === 'wechat-video';
  if (isCall && Taro.getDeviceInfo().platform === 'devtools') throw new ApiError(-1, '开发者工具不支持微信通话，请在手机微信中测试');
  const session = token();
  async function refreshAuthorization() {
    const next = (await refreshAuthorizations([device], session))[device.device_id];
    requireSession(session);
    onAuthorization?.(next);
    return next;
  }
  let auth = authorization;
  let decision = decideMedia(intent, device, auth.state, mediaCapabilities());
  if (decision.action === 'refresh-authorization') {
    auth = await refreshAuthorization();
    decision = decideMedia(intent, device, auth.state, mediaCapabilities());
  }
  if (decision.action === 'refresh-authorization') throw new ApiError(-1, '无法确认微信授权状态，请稍后重试');
  if (decision.action === 'blocked') throw new ApiError(-1, decision.message);
  if (decision.action === 'playback') { await Taro.navigateTo({ url: '/pages/playback/index?device_id=' + encodeURIComponent(device.device_id) }); return; }
  if (decision.action === 'open-settings') {
    if (intent === 'authorize' && auth.state === 'authorized' && !auth.serverSynced) await authorize(device, session);
    else await Taro.openSetting();
    return;
  }
  if (decision.action === 'authorize') {
    await authorize(device, session);
    if (!isCall) return;
    auth = await refreshAuthorization();
    decision = decideMedia(intent, device, auth.state, mediaCapabilities());
  }
  if (decision.action !== 'wechat-call') throw new ApiError(-1, '请完成微信授权后重试');
  if (calling || currentCall) throw new ApiError(-1, '已有通话正在进行');
  calling = true;
  try {
    await wechatLogin(session);
    requireSession(session);
    if (!auth.serverSynced) {
      await authorize(device, session);
      auth = await refreshAuthorization();
      if (!auth.serverSynced || auth.state !== 'authorized') throw new ApiError(-1, '微信授权尚未同步，请刷新后重试');
    }
    requireSession(session);
    if (!plugin) throw new ApiError(-1, '微信通话插件尚未就绪');
    if (decision.roomType === 'video') {
      const ui = buildVideoUIConfig(decision.profile, undefined);
      plugin.setUIConfig(buildVoipUIConfig(CALL_DIRECTION.MINI_PROGRAM_TO_DEVICE, ui, phoneDisplaySnapshot(undefined).recommendedContainAspectRatio));
    }
    const wxAppID = appId();
    const sharedCall = device.share_id ? await request<{ call_id: string; wx_open_id: string }>('/v1/voip/user/shared-call-ticket', 'POST', { device_id: device.device_id, wx_app_id: wxAppID }) : undefined;
    requireSession(session);
    if (device.share_id && (!sharedCall?.call_id || !sharedCall.wx_open_id)) throw new ApiError(-1, '微信通话票据不可用，请重试');
    const callOptions = { sn: device.device_id, modelId: WX_MODEL_ID, roomType: decision.roomType,
      enableCallerCamera: decision.callerCamera, enableListenerCamera: decision.listenerCamera, nickName: '微信用户',
      deviceName: auth.authorizedName || device.device_name, isCloud: true,
      payload: JSON.stringify({
        room_type: decision.roomType,
        nonce: `${Date.now()}-${Math.random().toString(16).slice(2)}`,
        ...(sharedCall && { id: sharedCall.call_id, from: sharedCall.wx_open_id, to: device.device_id, device_share_call: true }),
      }),
      ...downVideoRotationOption(decision.profile.down_video_rotation),
    };
    let roomId: string;
    try {
      ({ roomId } = await plugin.callDevice(callOptions));
    } catch (error) {
      throw dialError(error);
    }
    if (!roomId) throw new ApiError(-1, '创建通话失败，请重试');
    if (endedRooms.has(roomId)) throw new ApiError(-1, '通话已结束，请重试');
    if (session !== token()) {
      retireRoom(roomId);
      try { plugin.forceHangUpVoip(roomId); }
      catch { throw new ApiError(-1, '登录状态已变更，结束旧通话未完全确认，请检查设备状态'); }
      throw new ApiError(-1, '登录状态已变更，请重试');
    }
    const call: Call = { deviceId: device.device_id, roomId, session, direction: 'outgoing' };
    currentCall = call;
    try { await Taro.navigateTo({ url: plugin.CALL_PAGE_PATH }); }
    catch {
      // Clear first: forceHangUpVoip may synchronously emit a terminal event.
      if (currentCall !== call) throw new ApiError(-1, '通话页面打开失败，请重试');
      currentCall = undefined;
      retireRoom(roomId);
      let cleanupFailed = false;
      try { plugin.forceHangUpVoip(roomId); } catch { cleanupFailed = true; }
      try { if (session === token()) await request('/v1/voip/user/cancel', 'POST', { device_id: device.device_id, wx_room_id: roomId, wx_app_id: wxAppID }); }
      catch { cleanupFailed = true; }
      throw new ApiError(-1, cleanupFailed ? '通话页面打开失败，结束通话未完全确认，请检查设备状态' : '通话页面打开失败，请重试');
    }
  } finally { calling = false; }
}
