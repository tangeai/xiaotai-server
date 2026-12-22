import Taro from '@tarojs/taro';
import { forwardRef, useLayoutEffect, useImperativeHandle, useRef } from 'react';
import { ApiError } from '../domain/http';
import type { CaptchaConfig, CaptchaHandle, CaptchaProof } from './captcha';
export type { CaptchaConfig, CaptchaHandle, CaptchaProof } from './captcha';

interface NativeCaptcha { verify?(): void; show?(): void; popUp?(): void; popup?(): void; cancel?(): void }
type VerifyEvent = { detail?: [unknown, string | { validate?: string } | null] };
type Pending = {
  id: string;
  resolve(value: CaptchaProof): void;
  reject(error: Error): void;
  timer: ReturnType<typeof setTimeout>;
};

declare global {
  namespace JSX {
    interface IntrinsicElements {
      'auth-captcha': {
        key?: string;
        id: string;
        captchaId: string;
        onVerify(event: VerifyEvent): void;
        onClose(): void;
        onReady(event: { detail: unknown }): void;
        onError(event: { detail: unknown }): void;
      };
    }
  }
}

export const Captcha = forwardRef<CaptchaHandle, { config: CaptchaConfig }>(function Captcha({ config }, ref) {
  const pending = useRef<Pending>();
  const id = config.public_config?.mini_program_captcha_id || config.public_config?.captcha_id || config.captcha_id || '';
  const enabled = config.enabled && config.provider === 'yidun' && Boolean(id);

  function release(current: Pending) {
    pending.current = undefined;
    clearTimeout(current.timer);
  }
  function reject(current: Pending | undefined, message: string) {
    if (!current || pending.current !== current) return;
    release(current);
    current.reject(new ApiError(-1, message));
  }

  useLayoutEffect(() => () => reject(pending.current, '验证已取消'), [enabled, id]);
  useImperativeHandle(ref, () => ({ async verify() {
    if (!config.enabled) return undefined;
    if (!enabled) throw new ApiError(-1, '当前人机验证服务尚未配置微信小程序入口');
    if (pending.current) throw new ApiError(-1, '人机验证正在进行，请完成验证');
    const page = Taro.getCurrentPages().slice(-1)[0];
    const component = page?.selectComponent?.('#auth-captcha') as NativeCaptcha | undefined;
    const open = component && [component.verify, component.show, component.popUp, component.popup]
      .find(method => typeof method === 'function');
    if (!open) throw new ApiError(-1, '验证控件尚未就绪，请稍后重试');

    return new Promise<CaptchaProof>((resolve, rejectPromise) => {
      const current: Pending = { id, resolve, reject: rejectPromise, timer: setTimeout(() => {
        if (pending.current !== current) return;
        reject(current, '验证超时，请重新提交');
        component?.cancel?.();
      }, 120000) };
      pending.current = current;
      try {
        open.call(component);
      } catch {
        reject(current, '无法打开验证控件，请重新进入页面');
      }
    });
  } }), [config, enabled, id]);

  return enabled ? <auth-captcha
    key={id} id='auth-captcha' captchaId={id}
    onVerify={(event: VerifyEvent) => {
      const [error, value] = Array.isArray(event.detail) ? event.detail : [];
      const token = typeof value === 'string' ? value : value?.validate;
      const current = pending.current;
      if (current?.id !== id || error || typeof token !== 'string' || !token.trim()) return;
      release(current);
      current.resolve({ provider: 'yidun', token, metadata: { captcha_id: current.id } });
    }}
    onReady={() => { /* The native component starts any queued verification. */ }}
    onError={() => {
      const current = pending.current;
      if (current?.id === id) reject(current, '人机验证加载或校验失败，请重试');
    }}
    onClose={() => {
      const current = pending.current;
      if (current?.id === id) reject(current, '验证已取消');
    }}
  /> : null;
});
