import Taro, { useDidShow, useLoad, useUnload } from '@tarojs/taro';
import { Text, View } from '@tarojs/components';
import { useEffect, useRef, useState } from 'react';
import { Action, Notice } from '../../components/ui';
import { shareApi, sharePath, tokenFromWeChatShare, validShareToken } from '../../domain/device-sharing';
import { forgetDeviceDashboard } from '../../platform/device-dashboard';
import { requireBrowserLogin } from '../../platform/console-session';
import { clearScannedShare, scannedShareToken, setScannedShare } from '../../platform/share-scan';
import { tr, usePageLanguage } from '../../platform/translate';
import { ApiError, errorText, request, token } from '../../services/api';
import { devicesChanged } from '../../services/device-events';

export default function DeviceShare() {
  usePageLanguage();
  const invitation = useRef('');
  const started = useRef(false);
  const inFlight = useRef(false);
  const waitingForLogin = useRef(false);
  const rescan = useRef(false);
  const active = useRef(true);
  const [error, setError] = useState('');
  const [retry, setRetry] = useState(false);
  const [claiming, setClaiming] = useState(false);

  function forgetInvitation() {
    if (process.env.TARO_ENV === 'h5') history.replaceState(history.state, '', sharePath);
    else clearScannedShare(invitation.current);
    invitation.current = '';
  }

  async function claim() {
    if (inFlight.current || !active.current) return;
    if (!validShareToken(invitation.current)) {
      setError(tr(rescan.current ? '请重新扫描分享二维码领取设备。' : '分享二维码无效，请重新扫码'));
      return;
    }
    inFlight.current = true;
    const account = token();
    setError('');
    setRetry(false);
    try {
      if (!account) {
        if (process.env.TARO_ENV === 'h5') requireBrowserLogin();
        else {
          waitingForLogin.current = true;
          await Taro.navigateTo({ url: '/pages/login/index?device_share=1' });
        }
        return;
      }
      setClaiming(true);
      await request(shareApi + '/claim', 'POST', { token: invitation.current });
      devicesChanged();
      forgetDeviceDashboard();
      if (!active.current) return;
      forgetInvitation();
      if (process.env.TARO_ENV === 'h5') location.replace('/devices');
      else await Taro.switchTab({ url: '/pages/devices/index' });
    } catch (failure) {
      if (!active.current) return;
      let code = failure instanceof ApiError ? failure.code : 0;
      if (account !== token() && !(code === 401 && !token())) code = -2;
      if (code === 401) {
        waitingForLogin.current = true;
        return;
      }
      const terminal = [-2, 40300, 40401, 409].includes(code);
      setError(code === 40401 ? tr('二维码已过期、被领取或取消，请向设备主人索取新码。') :
        code === 409 ? tr('你已收到这台设备的分享，可在设备列表查看。') :
        code === -2 ? tr('账号已切换，请重新打开页面') :
        code === 40300 ? tr('不能领取自己分享的设备。') : errorText(failure));
      setRetry(!terminal && Boolean(invitation.current));
      if (terminal) forgetInvitation();
    } finally {
      inFlight.current = false;
      if (active.current) setClaiming(false);
    }
  }

  function start() {
    if (started.current && !waitingForLogin.current) return;
    if (waitingForLogin.current && !token()) {
      setError(tr('请先登录'));
      setRetry(true);
      return;
    }
    started.current = true;
    waitingForLogin.current = false;
    void claim();
  }

  useLoad(options => {
    rescan.current = process.env.TARO_ENV === 'h5' && options.rescan === '1';
    invitation.current = process.env.TARO_ENV === 'h5' ? location.hash.slice(1) :
      typeof options.q === 'string' ? tokenFromWeChatShare(options.q, SHARE_WEB_ORIGIN) : scannedShareToken();
    if (process.env.TARO_ENV === 'weapp' && typeof options.q === 'string') setScannedShare(invitation.current);
  });

  useDidShow(() => {
    if (process.env.TARO_ENV === 'h5' && 'prerendering' in document && document.prerendering) return;
    start();
  });

  useEffect(() => {
    if (process.env.TARO_ENV !== 'h5' || !('prerendering' in document) || !document.prerendering) return;
    document.addEventListener('prerenderingchange', start, { once: true });
    return () => document.removeEventListener('prerenderingchange', start);
  }, []);

  useUnload(() => {
    active.current = false;
    clearScannedShare(invitation.current);
  });

  return <View className='page content-page device-sharing-page'><View className='card share-claim-card'>
    {process.env.TARO_ENV === 'h5' && <Text className='title'>{tr('领取设备')}</Text>}
    {claiming && <Notice>{tr('正在领取…')}</Notice>}
    <Notice error>{error}</Notice>
    {retry && <Action disabled={claiming} onClick={() => void claim()}>{tr('重试')}</Action>}
    {error && <Action onClick={() => {
      forgetInvitation();
      if (process.env.TARO_ENV === 'h5') location.replace('/devices');
      else void Taro.switchTab({ url: '/pages/devices/index' });
    }}>{tr('返回设备列表')}</Action>}
  </View></View>;
}
