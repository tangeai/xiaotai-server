import Taro from '@tarojs/taro';
import { sha256 } from 'js-sha256';
import { ApiError, token } from '../../services/api';

// Store only the proposed name, scoped to the current login session. Mark the
// attempt before sending the POST so a reload can still prompt for verification.
export function copyAttemptKey() {
  return 'role-copy-attempt:' + sha256(token());
}

export function readCopyAttempt(key: string): string {
  try {
    const name = process.env.TARO_ENV === 'h5' ? sessionStorage.getItem(key) : Taro.getStorageSync(key);
    return typeof name === 'string' ? name : '';
  } catch { return ''; }
}

export function writeCopyAttempt(key: string, name: string) {
  try {
    if (process.env.TARO_ENV === 'h5') {
      if (name) sessionStorage.setItem(key, name);
      else sessionStorage.removeItem(key);
    } else if (name) Taro.setStorageSync(key, name);
    else Taro.removeStorageSync(key);
  } catch { /* Page state still blocks retry if local storage is unavailable. */ }
}

export function copyWasRejected(error: unknown): boolean {
  return error instanceof ApiError && [40000, 401, 40300, 40400, 40900].includes(error.code);
}
