import { browserToken } from './browser-token';
import { sharePath, validShareToken } from '../domain/device-sharing';

const protectedPages = new Set(['/devices', '/bind', '/contacts', '/agent', '/room', '/account', '/history', '/recognition', '/recognition-records', '/recognition-record', '/notifications', '/device-share', '/device-sharing']);
const returnKey = 'console.return-page';
const shareReturnParam = 'share_return';
const rescanSharePath = sharePath + '?rescan=1';

function browserShareLoginMode() {
  const mode = new URLSearchParams(location.search).get(shareReturnParam);
  return mode === 'resume' || mode === 'rescan' ? mode : '';
}

export function browserAuthQuery(query = '') {
  const shareMode = browserShareLoginMode();
  if (!shareMode) return query;
  const params = new URLSearchParams(query);
  params.set(shareReturnParam, shareMode);
  return '?' + params.toString();
}

export function requireBrowserLogin(expired = false) {
  const params = new URLSearchParams();
  if (expired) params.set('expired', '1');
  const fragment = shareFragment(location.pathname, location.hash);
  if (protectedPages.has(location.pathname)) {
    if (fragment) params.set(shareReturnParam, 'rescan');
    try {
      const target = fragment ? sharePath + fragment : location.pathname + location.search;
      sessionStorage.setItem(returnKey, target);
      if (fragment && sessionStorage.getItem(returnKey) === target) params.set(shareReturnParam, 'resume');
    } catch { /* The login page can ask the user to rescan without tab storage. */ }
  }
  const query = params.toString();
  location.replace(query ? '/login?' + query : '/login');
}
export function afterBrowserLogin() {
  let target = '';
  const shareMode = browserShareLoginMode();
  try {
    target = sessionStorage.getItem(returnKey) || '';
    sessionStorage.removeItem(returnKey);
  } catch { target = ''; }
  if (shareMode) {
    const fragment = target.startsWith(sharePath + '#') ? shareFragment(sharePath, target.slice(sharePath.length)) : '';
    return shareMode === 'resume' && fragment ? sharePath + fragment : rescanSharePath;
  }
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
