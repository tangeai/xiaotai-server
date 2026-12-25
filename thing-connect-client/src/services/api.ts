import { devicesChanged } from './device-events';
import { requireBrowserLogin } from '../platform/console-session';
import { browserToken } from '../platform/browser-token';
import Taro from '@tarojs/taro';
import { activeScannedShare } from '../platform/share-scan';
import { shareApi } from '../domain/device-sharing';
import { ApiError, decodeResponse } from '../domain/http';
export { ApiError, errorText } from '../domain/http';

// Gin returns a plain 404 for an unregistered route. JSON business errors
// (including 40400), gateway failures and timeouts never select a fallback.
export class MissingRoute extends ApiError {}

function isPlainText(header?: Record<string, unknown>) {
  const types = Object.entries(header ?? {}).filter(([name]) => name.toLowerCase() === 'content-type');
  if (types.length !== 1) return false;
  const value = types[0][1];
  return typeof value === 'string' && value.split(';', 1)[0].trim().toLowerCase() === 'text/plain';
}

const publicPaths = new Set(['/v1/config/captcha', '/v1/config/navigation', ...['/v1/user', '/v1/user/phone'].flatMap(base =>
  ['/login', '/register', '/register/verify-code', '/send-code', '/password-reset', '/password-reset/send-code'].map(path => base + path))]);
let redirecting = false;
export function token(): string { return (process.env.TARO_ENV === 'h5' ? browserToken() : Taro.getStorageSync('token')) || ''; }
const rememberedEmailKey = 'last-successful-login-email';
const rememberedAccountKey = 'last-successful-login-account';
const loginHistoryKey = 'has-successful-login';
function storedAccount(key: string): string {
  try {
    const value = Taro.getStorageSync(key);
    return typeof value === 'string' && value.length <= 254 ? value : '';
  } catch { return ''; }
}
export function rememberedAccount(): string {
  return (process.env.TARO_ENV === 'h5' ? '' : storedAccount(rememberedAccountKey)) || storedAccount(rememberedEmailKey);
}
export function hasSuccessfulLogin(): boolean {
  if (rememberedAccount()) return true;
  try { return Taro.getStorageSync(loginHistoryKey) === true; }
  catch { return false; }
}
function saveLoginHistory(account?: string) {
  try {
    Taro.setStorageSync(loginHistoryKey, true);
    if (account) Taro.setStorageSync(rememberedAccountKey, account.trim());
  } catch { /* Remembering login history must not prevent authentication. */ }
}
export function signIn(value: string, account?: string) {
  devicesChanged();
  if (process.env.TARO_ENV !== 'h5') {
    Taro.setStorageSync('token', value);
    saveLoginHistory(account);
    return;
  }
  localStorage.setItem('token', value);
  if (account?.includes('@')) {
    try { Taro.setStorageSync(rememberedEmailKey, account.trim()); } catch { /* Remembering an email must not prevent login. */ }
  }
}
export function signOut() {
  devicesChanged();
  if (process.env.TARO_ENV === 'h5') localStorage.removeItem('token');
  else {
    if (token()) saveLoginHistory();
    Taro.removeStorageSync('token');
  }
}
function binaryResponse(status: number, data: ArrayBuffer, expect: 'pdf' | 'text' | 'audio') {
  const bytes = new Uint8Array(data);
  if (status === 200) {
    if (expect !== 'pdf' || String.fromCharCode(...bytes.subarray(0, 5)) === '%PDF-') return data;
  }
  let body: unknown;
  try {
    // API failures use the normal UTF-8 JSON envelope, also on WeChat.
    if (bytes.length < 65536) body = JSON.parse(decodeURIComponent(Array.from(bytes, b => '%' + b.toString(16).padStart(2, '0')).join('')));
  } catch { /* decodeResponse handles invalid envelopes. */ }
  decodeResponse(status, body);
  throw new ApiError(-1, '服务返回异常，请稍后重试');
}
export function requestBinary(path: string, expect: 'pdf' | 'text' | 'audio' = 'pdf', timeout = 30000) {
  return send<ArrayBuffer>(path, 'GET', undefined, undefined, timeout, expect);
}
export function request<T>(path: string, method: 'GET' | 'POST' | 'PUT' | 'DELETE' = 'GET', data?: object, headers?: Record<string, string>, timeout = 15000): Promise<T> {
  return send<T>(path, method, data, headers, timeout);
}
async function send<T>(path: string, method: 'GET' | 'POST' | 'PUT' | 'DELETE' = 'GET', data?: object, headers?: Record<string, string>, timeout = 15000, binary?: 'pdf' | 'text' | 'audio'): Promise<T> {
  const requestToken = token();
  const probe = path === '/v1/ai/device-roles/summaries' || path === '/v1/recognition/devices/summaries';
  const isPublic = publicPaths.has(path.split('?')[0]);
  try {
    const response = await Taro.request({
      url: API_ORIGIN.replace(/\/$/, '') + path, method, data, timeout,
      // Taro H5's JSON decoder turns Gin's plain route miss into null.
      ...(probe ? { dataType: 'text' } : {}),
      ...(binary ? { responseType: 'arraybuffer' as const, dataType: 'other' } : {}),
      header: { ...headers, 'content-type': 'application/json', ...(!isPublic && requestToken ? { Authorization: `Bearer ${requestToken}` } : {}) },
    });
    if (probe && response.statusCode === 404 && isPlainText(response.header) && response.data === '404 page not found') {
      throw new MissingRoute(-1, '服务返回异常，请稍后重试');
    }
    let body = response.data;
    if (probe && typeof body === 'string') {
      try { body = JSON.parse(body); } catch { body = null; }
    }
    const result = binary ? binaryResponse(response.statusCode, response.data, binary) as T : decodeResponse<T>(response.statusCode, body, path.startsWith('/v1/voip/') ? 0 : 200);
    if (!isPublic && requestToken !== token()) throw new ApiError(-2, '账号已切换，请重新打开页面');
    return result;
  } catch (error) {
    if (!isPublic && error instanceof ApiError && error.code === 401 && token() === requestToken && !redirecting) {
      redirecting = true; signOut();
      if (process.env.TARO_ENV === 'h5') { requireBrowserLogin(true); throw error; }
      const notification = /^\/v1\/push\/user\/references\/([0-9a-f-]{36})$/.exec(path)?.[1];
      const openLogin = path === shareApi + '/claim' && activeScannedShare()
        ? Taro.navigateTo({ url: '/pages/login/index?expired=1&device_share=1' })
        : Taro.reLaunch({ url: '/pages/login/index?expired=1' + (notification ? '&notification=' + notification : '') });
      void openLogin.finally(() => { redirecting = false; });
    }
    throw error;
  }
}
