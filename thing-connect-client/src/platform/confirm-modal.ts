import Taro from '@tarojs/taro';
import { tr } from './translate';

export interface ConfirmModalOptions {
  title: string;
  content: string;
  confirmText?: string;
  cancelText?: string;
  showCancel?: boolean;
  danger?: boolean;
}

export function confirmModal({ danger, ...options }: ConfirmModalOptions) {
  return Taro.showModal({
    ...options,
    cancelText: options.cancelText ?? tr('取消'),
    confirmText: options.confirmText ?? tr('确定'),
    confirmColor: danger ? '#C8332B' : '#07C160',
  });
}
