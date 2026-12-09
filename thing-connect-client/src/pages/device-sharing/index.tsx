import Taro, { useLoad } from '@tarojs/taro';
import { View } from '@tarojs/components';
import { useState } from 'react';
import { DeviceSharingPanel, type SharePanelView } from '../../components/device-sharing';
import { Action, Notice } from '../../components/ui';
import type { Device } from '../../domain/devices';
import { tr, usePageLanguage } from '../../platform/translate';
import { errorText } from '../../services/api';
import { readDevices } from '../../services/device-directory';

export default function DeviceSharing() {
  usePageLanguage();
  const [selection, setSelection] = useState<{ device: Device; view: SharePanelView }>();
  const [error, setError] = useState('');

  function close() {
    if (process.env.TARO_ENV === 'h5') location.replace('/devices');
    else void Taro.switchTab({ url: '/pages/devices/index' });
  }

  useLoad(options => {
    void readDevices().then(rows => {
      const device = rows.find(row => row.device_id === options.device_id);
      if (!device) { setError(tr('请从设备列表打开分享管理')); return; }
      setSelection({ device, view: options.mode === 'manage' ? 'manage' : 'invite' });
    }).catch(failure => setError(errorText(failure)));
  });

  return <View className='page content-page device-sharing-page'>
    {selection ? <DeviceSharingPanel {...selection} onClose={close} /> : <Notice error={!!error}>{error || tr('加载中…')}</Notice>}
    {error && <Action onClick={close}>{tr('返回设备列表')}</Action>}
  </View>;
}
