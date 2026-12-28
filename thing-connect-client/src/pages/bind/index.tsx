import { tr, usePageLanguage } from '../../platform/translate';
import { CodeInput } from '../../components/code-input';
import Taro, { useDidShow, useLoad, useUnload } from '@tarojs/taro';
import { Text, View } from '@tarojs/components';
import { useEffect, useRef, useState } from 'react';
import { Action, Field, Notice } from '../../components/ui';
import { parseBindQueryString, parseWeChatBindQR, type BindPrefill } from '../../domain/device-bind';
import { consumePendingBind, peekPendingBind, setPendingBind } from '../../platform/share-scan';
import { browserBindEntry, deviceIdFromScan, parseDeviceScan } from '../../domain/device-scan';
import { request, errorText, token } from '../../services/api';
import { devicesChanged } from '../../services/device-events';
export default function Bind() {
  usePageLanguage();
  const [mode, setMode] = useState('code'), [value, setValue] = useState(''), [busy, setBusy] = useState(false), [error, setError] = useState('');
  const [helpOpen, setHelpOpen] = useState(false);
  const lock = useRef(false), alive = useRef(true);
  useEffect(() => () => { alive.current = false; }, []);
  const waitingForLogin = useRef(false);
  const [needsLogin, setNeedsLogin] = useState(false);

  function applyPrefill(prefill: BindPrefill) {
    setMode(prefill.kind === 'device' ? 'id' : 'code');
    setValue(prefill.kind === 'device' ? prefill.deviceId : prefill.kind === 'code' ? prefill.code : '');
    setError('');
  }

  function login() {
    if (!peekPendingBind()) setPendingBind({ kind: 'blank' });
    waitingForLogin.current = true;
    setNeedsLogin(true);
    void Taro.navigateTo({ url: '/pages/login/index?device_bind=1' }).catch(() => { waitingForLogin.current = false; });
  }

  useLoad(options => {
    if (process.env.TARO_ENV === 'h5') {
      applyPrefill(browserBindEntry(location.search).prefill);
      history.replaceState(history.state, '', '/bind');
      return;
    }
    let prefill: BindPrefill = { kind: 'blank' };
    if (typeof options.q === 'string') {
      prefill = parseWeChatBindQR(options.q, SHARE_WEB_ORIGIN) ?? prefill;
    } else if (options.code !== undefined || options.device_id !== undefined) {
      const key = options.code !== undefined ? 'code' : 'device_id';
      prefill = parseBindQueryString(key + '=' + encodeURIComponent(options[key] || ''));
    } else if (options.scan_device_id) {
      let raw = options.scan_device_id;
      try { raw = decodeURIComponent(raw); } catch { /* Already decoded. */ }
      const deviceId = deviceIdFromScan(raw);
      if (deviceId) prefill = { kind: 'device', deviceId };
    } else if (token() && peekPendingBind()) {
      // A multi-page login reLaunch has no query of its own.
      applyPrefill(consumePendingBind() ?? prefill);
      return;
    }
    setPendingBind(prefill);
    if (token()) applyPrefill(consumePendingBind() ?? { kind: 'blank' });
    else login();
  });

  useDidShow(() => {
    if (!waitingForLogin.current || !token()) return;
    waitingForLogin.current = false;
    setNeedsLogin(false);
    applyPrefill(consumePendingBind() ?? { kind: 'blank' });
  });

  useUnload(() => {
    if (!waitingForLogin.current) consumePendingBind();
  });

  if (needsLogin) return <View className='page content-page bind-page'>
    <Notice>{tr('请先登录')}</Notice>
    <Action primary onClick={login}>{tr('去登录')}</Action>
    <Action onClick={() => {
      waitingForLogin.current = false;
      consumePendingBind();
      void Taro.switchTab({ url: '/pages/devices/index' });
    }}>{tr('返回设备列表')}</Action>
  </View>;

  async function submit() {
    if (lock.current) return;
    const input = value.trim().toUpperCase();
    if (mode === 'code' ? !/^\d{6}$/.test(input) : !input) { setError(mode === 'code' ? '请输入 6 位设备绑定码' : '请输入设备 ID'); return; }
    lock.current = true; setBusy(true); setError('');
    try {
      await request(mode === 'code' ? '/v1/user/device/bind' : '/v1/user/device/bind-by-id', 'POST', mode === 'code' ? { code: input } : { device_id: input });
      devicesChanged();
      if (!alive.current) return;
      await Taro.showToast({ title: tr("绑定成功"), icon: 'success' });
      if (process.env.TARO_ENV === 'h5') location.replace('/devices');
      else if (Taro.getCurrentPages().length > 1) await Taro.navigateBack();
      else await Taro.switchTab({ url: '/pages/devices/index' });
    } catch (e) { if (alive.current) setError(errorText(e)); }
    finally { lock.current = false; if (alive.current) setBusy(false); }
  }
  async function scan() {
    try {
      const result = await Taro.scanCode({ scanType: ['qrCode', 'barCode'] });
      if (!alive.current) return;
      const target = parseDeviceScan(result.result, SHARE_WEB_ORIGIN);
      if (!target) setError(tr('未识别到设备 ID，请手动输入'));
      else if (target.kind === 'share') setError(tr('这是设备分享二维码，请在设备列表页扫码领取'));
      else if (target.kind === 'bind' && target.prefill.kind === 'blank') setError(tr('未识别到绑定参数，请手动输入'));
      else applyPrefill(target.kind === 'bind' ? target.prefill : target);
    } catch { /* User cancellation leaves the input unchanged. */ }
  }
  return <View className='page content-page bind-page'><View className='tabs'>{[['code', '使用绑定码'], ['id', '设备 ID 绑定']].map(([key, label]) => <Action key={key} primary={mode === key} disabled={busy} onClick={() => { setMode(key); setValue(''); setError(''); }}>{tr(label)}</Action>)}</View>
    <View className='card'><Text className='title'>{tr("绑定设备")}</Text><Text className='muted'>{mode === 'code' ? tr("设备联网后，输入屏幕显示或语音播报的绑定码。") : process.env.TARO_ENV === 'weapp' ? tr("输入设备 ID，或扫描设备二维码。") : tr("输入设备 ID。")}</Text>{mode === 'code' ? <View className='field bind-code-field'><Text className='label'>{tr("设备绑定码（6 位数字）")}</Text><CodeInput focus value={value} disabled={busy} onChange={setValue} label={tr("6 位设备绑定码")} /><Text className='muted'>{tr("绑定码默认 3 分钟内有效，过期后请获取新码。")}</Text></View> : <Field focus label={tr("设备 ID")} value={value} disabled={busy} onChange={v => setValue(v.toUpperCase())} />}
    {mode === 'id' && process.env.TARO_ENV === 'weapp' && <Action disabled={busy} onClick={() => void scan()}>{tr("扫码识别")}</Action>}<Notice error>{error}</Notice><View className='wide'><Action primary disabled={busy || (mode === 'code' ? value.length !== 6 : !value.trim())} onClick={() => void submit()}>{busy ? tr("绑定中…") : tr("绑定设备")}</Action></View>
      {mode === 'code' && <View className='bind-help'>
        <Action onClick={() => setHelpOpen(open => !open)}>{(helpOpen ? '▾ ' : '▸ ') + tr("如何获取绑定码？")}</Action>
        {helpOpen && <View className='bind-help-copy'><Text className='muted'>{tr("给已安装小钛固件的设备通电。")}</Text>
          <Text className='muted'>{tr("Wi-Fi 设备先配网，4G 设备插入可用的 SIM 卡，等待联网。")}</Text></View>}
      </View>}
    </View></View>;
}
