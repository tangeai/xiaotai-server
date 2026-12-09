import Taro, { useDidShow } from '@tarojs/taro';
import { Text, View } from '@tarojs/components';
import { useRef, useState } from 'react';
import { Action, Notice } from '../../components/ui';
import { shareApi, validShareToken } from '../../domain/device-sharing';
import { forgetDeviceDashboard } from '../../platform/device-dashboard';
import { requireBrowserLogin } from '../../platform/console-session';
import { clearScannedShare, scannedShareToken } from '../../platform/share-scan';
import { tr, usePageLanguage } from '../../platform/translate';
import { ApiError, errorText, request, token } from '../../services/api';
import { devicesChanged } from '../../services/device-events';

export default function DeviceShare() {
  usePageLanguage();
  const started = useRef(false);
  const waitingForLogin = useRef(false);
  const [error, setError] = useState('');
  const [retry, setRetry] = useState(false);
  const [claiming, setClaiming] = useState(false);

  async function claim() {
    const invitation = process.env.TARO_ENV === 'h5' ? location.hash.slice(1) : scannedShareToken();
    if (!validShareToken(invitation)) {
      setError(tr('分享二维码无效，请重新扫码'));
      return;
    }
    if (!token()) {
      if (process.env.TARO_ENV === 'h5') requireBrowserLogin();
      else {
        waitingForLogin.current = true;
        await Taro.navigateTo({ url: '/pages/login/index?device_share=1' });
      }
      return;
    }
    setClaiming(true);
    setError('');
    setRetry(false);
    try {
      await request(shareApi + '/claim', 'POST', { token: invitation });
      devicesChanged();
      forgetDeviceDashboard();
      clearScannedShare();
      if (process.env.TARO_ENV === 'h5') location.replace('/devices');
      else await Taro.switchTab({ url: '/pages/devices/index' });
    } catch (failure) {
      if (failure instanceof ApiError && failure.code === 401) { waitingForLogin.current = true; return; }
      const code = failure instanceof ApiError ? failure.code : 0;
      const terminal = [40300, 40401, 409].includes(code);
      setError(code === 40401 ? tr('二维码已过期、被领取或取消，请向设备主人索取新码。') :
        code === 409 ? tr('你已收到这台设备的分享，可在设备列表查看。') :
        code === 40300 ? tr('不能领取自己分享的设备。') : errorText(failure));
      setRetry(!terminal);
      if (terminal) clearScannedShare();
    } finally {
      setClaiming(false);
    }
  }

  useDidShow(() => {
    if (started.current && !waitingForLogin.current) return;
    if (waitingForLogin.current && !token()) {
      setError(tr('请先登录'));
      setRetry(true);
      return;
    }
    started.current = true;
    waitingForLogin.current = false;
    void claim();
  });

  return <View className='page content-page device-sharing-page'><View className='card share-claim-card'>
    {process.env.TARO_ENV === 'h5' && <Text className='title'>{tr('领取设备')}</Text>}
    {claiming && <Notice>{tr('正在领取…')}</Notice>}
    <Notice error>{error}</Notice>
    {retry && <Action disabled={claiming} onClick={() => void claim()}>{tr('重试')}</Action>}
    {error && <Action onClick={() => {
      clearScannedShare();
      if (process.env.TARO_ENV === 'h5') location.replace('/devices');
      else void Taro.switchTab({ url: '/pages/devices/index' });
    }}>{tr('返回设备列表')}</Action>}
  </View></View>;
}
