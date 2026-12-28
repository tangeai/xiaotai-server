import Taro from '@tarojs/taro';
import { bindPage, bindQuery, type BindPrefill } from '../domain/device-bind';
import { ApiError } from '../domain/http';
import { parseDeviceScan } from '../domain/device-scan';
import { sharePage, shareQRPath } from '../domain/device-sharing';

export async function supportsOrdinaryShareLink(origin: string) {
  try {
    const response = await Taro.request({
      url: origin.replace(/\/$/, '') + shareQRPath, method: 'HEAD', timeout: 2000,
    });
    return response.statusCode === 204 && Object.entries(response.header || {})
      .some(([name, value]) => name.toLowerCase() === 'x-thingconnect-share-qr' && value === '1');
  } catch {
    return false;
  }
}

type ScanState = {
  pendingDeviceShare?: string;
  pendingDeviceBind?: { prefill: BindPrefill; createdAt: number };
};

export function setPendingBind(prefill: BindPrefill) {
  const app = scanState();
  if (!app) return;
  delete app.pendingDeviceShare;
  app.pendingDeviceBind = { prefill, createdAt: Date.now() };
}

export function peekPendingBind() {
  const app = scanState();
  if (!app?.pendingDeviceBind) return null;
  const age = Date.now() - app.pendingDeviceBind.createdAt;
  if (age >= -60_000 && age <= 10 * 60_000) return app.pendingDeviceBind.prefill;
  delete app.pendingDeviceBind;
  return null;
}

export function consumePendingBind() {
  const prefill = peekPendingBind();
  const app = scanState();
  if (app) delete app.pendingDeviceBind;
  return prefill;
}

function scanState(): ScanState | undefined {
  if (process.env.TARO_ENV === 'weapp') return Taro.getApp<ScanState>();
}
export function scannedShareToken() { return scanState()?.pendingDeviceShare || ''; }
export function activeScannedShare() { return Boolean(scannedShareToken()); }
export function setScannedShare(token: string) {
  const app = scanState();
  if (app) {
    delete app.pendingDeviceBind;
    app.pendingDeviceShare = token;
  }
}
export function clearScannedShare(token: string) {
  const app = scanState();
  if (app?.pendingDeviceShare === token) delete app.pendingDeviceShare;
}

export async function scanDeviceShare() {
  let raw: string;
  try {
    raw = (await Taro.scanCode({ scanType: ['qrCode', 'barCode'], onlyFromCamera: false })).result;
  } catch (error) {
    if (String((error as { errMsg?: string })?.errMsg).includes('cancel')) return;
    throw new ApiError(-1, '无法扫码，请检查相机权限后重试');
  }
  const target = parseDeviceScan(raw, SHARE_WEB_ORIGIN);
  if (!target) throw new ApiError(-1, '请扫描分享二维码、绑定二维码或设备二维码');
  if (target.kind === 'bind') {
    await Taro.navigateTo({ url: bindPage + bindQuery(target.prefill) });
    return;
  }
  if (target.kind === 'device') {
    await Taro.navigateTo({ url: '/pages/bind/index?scan_device_id=' + encodeURIComponent(target.deviceId) });
    return;
  }
  const app = scanState();
  if (!app) throw new ApiError(-1, '无法扫码，请检查相机权限后重试');
  setScannedShare(target.token);
  try {
    await Taro.navigateTo({ url: sharePage });
  } catch (error) {
    clearScannedShare(target.token);
    throw error;
  }
}
