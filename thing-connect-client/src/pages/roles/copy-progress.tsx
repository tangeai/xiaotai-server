import Taro from '@tarojs/taro';
import { useEffect } from 'react';
import { tr } from '../../platform/translate';

export function CopyProgress() {
  useEffect(() => {
    void Taro.showLoading({ title: tr('正在创建副本…'), mask: true });
    return () => { void Taro.hideLoading(); };
  }, []);
  return null;
}
