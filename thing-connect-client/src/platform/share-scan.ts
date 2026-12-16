import Taro from '@tarojs/taro';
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

type ShareState = { pendingDeviceShare?: string };

function shareState(): ShareState | undefined {
  if (process.env.TARO_ENV === 'weapp') return Taro.getApp<ShareState>();
}
export function scannedShareToken() { return shareState()?.pendingDeviceShare || ''; }
export function activeScannedShare() { return Boolean(scannedShareToken()); }
export function setScannedShare(token: string) {
  const app = shareState();
  if (app) app.pendingDeviceShare = token;
}
export function clearScannedShare(token: string) {
  const app = shareState();
  if (app?.pendingDeviceShare === token) delete app.pendingDeviceShare;
}

export async function scanDeviceShare() {
  let raw: string;
  try {
    raw = (await Taro.scanCode({ scanType: ['qrCode', 'barCode'], onlyFromCamera: false })).result;
  } catch (error) {
    if (String((error as { errMsg?: string })?.errMsg).includes('cancel')) return;
    throw new Error('无法扫码，请检查相机权限后重试');
  }
  const target = parseDeviceScan(raw, SHARE_WEB_ORIGIN);
  if (!target) throw new Error('请扫描分享二维码或设备二维码');
  if (target.kind === 'device') {
    await Taro.navigateTo({ url: '/pages/bind/index?scan_device_id=' + encodeURIComponent(target.deviceId) });
    return;
  }
  const app = shareState();
  if (!app) throw new Error('无法扫码，请检查相机权限后重试');
  setScannedShare(target.token);
  try {
    await Taro.navigateTo({ url: sharePage });
  } catch (error) {
    clearScannedShare(target.token);
    throw error;
  }
}
