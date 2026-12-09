import Taro from '@tarojs/taro';
import { sharePage, tokenFromShareLink } from '../domain/device-sharing';

type ShareState = { pendingDeviceShare?: string };

function shareState(): ShareState | undefined {
  if (process.env.TARO_ENV === 'weapp') return Taro.getApp<ShareState>();
}
export function scannedShareToken() { return shareState()?.pendingDeviceShare || ''; }
export function activeScannedShare() { return Boolean(scannedShareToken()); }
export function clearScannedShare() {
  const app = shareState();
  if (app) delete app.pendingDeviceShare;
}

export async function scanDeviceShare() {
  let raw: string;
  try {
    raw = (await Taro.scanCode({ scanType: ['qrCode'], onlyFromCamera: false })).result;
  } catch (error) {
    if (String((error as { errMsg?: string })?.errMsg).includes('cancel')) return;
    throw new Error('无法扫码，请检查相机权限后重试');
  }
  const token = tokenFromShareLink(raw, SHARE_WEB_ORIGIN);
  if (!token) throw new Error('请扫描当前小钛站点生成的分享二维码');
  const app = shareState();
  if (!app) throw new Error('无法扫码，请检查相机权限后重试');
  app.pendingDeviceShare = token;
  try {
    await Taro.navigateTo({ url: sharePage });
  } catch (error) {
    clearScannedShare();
    throw error;
  }
}
