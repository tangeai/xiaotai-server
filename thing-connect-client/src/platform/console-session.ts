import { browserToken } from './browser-token';
import { sharePath, validShareToken } from '../domain/device-sharing';

const protectedPages = new Set(['/devices', '/bind', '/contacts', '/agent', '/room', '/account', '/history', '/recognition', '/notifications', '/device-share', '/device-sharing']);
const returnKey = 'console.return-page';

export function requireBrowserLogin(expired = false) {
  if (protectedPages.has(location.pathname)) {
    try { sessionStorage.setItem(returnKey, location.pathname + location.search + shareFragment(location.pathname, location.hash)); } catch { /* Storage is optional. */ }
  }
  location.replace(expired ? '/login?expired=1' : '/login');
}
export function afterBrowserLogin() {
  let target = '';
  try { target = sessionStorage.getItem(returnKey) || ''; sessionStorage.removeItem(returnKey); } catch { /* Default to devices. */ }
  if (!target.startsWith('/') || target.startsWith('//')) return '/devices';
  const url = new URL(target || '/devices', location.origin);
  return url.origin === location.origin && protectedPages.has(url.pathname) ? url.pathname + url.search + shareFragment(url.pathname, url.hash) : '/devices';
}
export function guardBrowserPage() {
  if (location.pathname !== sharePath && protectedPages.has(location.pathname) && !browserToken()) requireBrowserLogin();
}

function shareFragment(path: string, hash: string) {
  return path === sharePath && validShareToken(hash.slice(1)) ? hash : '';
}
