import { bindPath } from '../domain/device-bind';
import { browserBindEntry } from '../domain/device-scan';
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

export function sanitizeBrowserReturnTarget(raw: string) {
  if (typeof raw !== 'string' || raw.length > 256 || !raw.startsWith('/') || raw.startsWith('//') || /[\\\x00-\x1f\x7f]/.test(raw)) return '';
  try {
    const url = new URL(raw, location.origin);
    if (url.origin !== location.origin || !protectedPages.has(url.pathname)) return '';
    if (url.pathname === bindPath) return browserBindEntry(url.search).target;
    if (url.pathname === sharePath) return sharePath + shareFragment(sharePath, url.hash);
    return url.pathname + url.search;
  } catch {
    return '';
  }
}

function bindNext() {
  const targets = new URLSearchParams(location.search).getAll('next');
  const next = targets.length === 1 ? sanitizeBrowserReturnTarget(targets[0]) : '';
  return next === bindPath || next.startsWith(bindPath + '?') ? next : '';
}

export function browserAuthQuery(query = '') {
  const shareMode = browserShareLoginMode();
  const params = new URLSearchParams(query);
  const next = bindNext();
  if (shareMode) params.set(shareReturnParam, shareMode);
  else if (next) params.set('next', next);
  return params.toString() ? '?' + params.toString() : '';
}

export function requireBrowserLogin(expired = false) {
  const params = new URLSearchParams();
  if (expired) params.set('expired', '1');
  const fragment = shareFragment(location.pathname, location.hash);
  if (protectedPages.has(location.pathname)) {
    if (fragment) params.set(shareReturnParam, 'rescan');
    const target = location.pathname === bindPath ? browserBindEntry(location.search).target :
      fragment ? sharePath + fragment : location.pathname + location.search;
    let stored = false;
    try {
      sessionStorage.removeItem(returnKey);
      sessionStorage.setItem(returnKey, target);
      stored = sessionStorage.getItem(returnKey) === target;
      if (fragment && stored) params.set(shareReturnParam, 'resume');
    } catch { /* The login page can ask the user to rescan without tab storage. */ }
    if (!stored && location.pathname === bindPath) params.set('next', target);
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
  return (target ? sanitizeBrowserReturnTarget(target) : bindNext()) || '/devices';
}
export function guardBrowserPage() {
  if (location.pathname !== sharePath && protectedPages.has(location.pathname) && !browserToken()) requireBrowserLogin();
}

function shareFragment(path: string, hash: string) {
  return path === sharePath && validShareToken(hash.slice(1)) ? hash : '';
}
