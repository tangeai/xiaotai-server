import { requireBrowserLogin } from '../platform/console-session';
import { browserToken } from '../platform/browser-token';
import Taro from '@tarojs/taro';
import { activeScannedShare } from '../platform/share-scan';
import { shareApi } from '../domain/device-sharing';
import { ApiError, decodeResponse } from '../domain/http';
export { ApiError, errorText } from '../domain/http';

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
  if (process.env.TARO_ENV === 'h5') localStorage.removeItem('token');
  else {
    if (token()) saveLoginHistory();
    Taro.removeStorageSync('token');
  }
}
export async function request<T>(path: string, method: 'GET' | 'POST' | 'PUT' | 'DELETE' = 'GET', data?: object, headers?: Record<string, string>, timeout = 15000): Promise<T> {
  const requestToken = token();
  const isPublic = publicPaths.has(path.split('?')[0]);
  try {
    const response = await Taro.request({
      url: API_ORIGIN.replace(/\/$/, '') + path, method, data, timeout,
      header: { ...headers, 'content-type': 'application/json', ...(!isPublic && requestToken ? { Authorization: `Bearer ${requestToken}` } : {}) },
    });
    const result = decodeResponse<T>(response.statusCode, response.data, path.startsWith('/v1/voip/') ? 0 : 200);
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
