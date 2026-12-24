import { browserToken } from '../src/platform/browser-token';
import { WatchPermissionError } from './session';

declare global {
  interface Window {
    MiniProgramPage: { embedded: boolean; token: string | null; goBack(): void; requireLogin(): void };
    WebLanguageConfig?: { allow_switch: boolean };
    WebI18n?: {
      t(key: string): string;
      getLanguage(): string;
      setLanguage(language: string): void;
      onChange(listener: () => void): () => void;
      addMessages(messages: Record<string, string>): void;
    };
  }
}

export function sessionToken(): string | null {
  if (window.MiniProgramPage.embedded) return window.MiniProgramPage.token;
  return browserToken();
}

export function openWatch<T>(deviceId: string, signal: AbortSignal): Promise<T> {
  return playerRequest('watch', 'POST', { device_id: deviceId }, signal);
}

export async function playerRequest<T>(
  path: 'watch' | 'player-controls',
  method: 'POST' | 'PUT',
  body: unknown,
  signal: AbortSignal,
): Promise<T> {
  const token = sessionToken();
  if (!token) {
    window.MiniProgramPage.requireLogin();
    throw new Error('请重新登录');
  }
  const response = await fetch('/v1/user/device/' + path, {
    method,
    body: JSON.stringify(body),
    headers: { Authorization: 'Bearer ' + token, 'Content-Type': 'application/json' },
    cache: 'no-store',
    signal,
  });
  const result = response.status === 401 ? { code: 401 } : await response.json();
  if (signal.aborted || sessionToken() !== token) throw new Error('会话已结束');
  if (result.code === 401) {
    if (!window.MiniProgramPage.embedded) localStorage.removeItem('token');
    window.MiniProgramPage.requireLogin();
    throw new Error('请重新登录');
  }
  if (result.code === 40300) throw new WatchPermissionError();
  if (!response.ok || result.code !== 200) throw new Error('请求失败');
  return result.data;
}
