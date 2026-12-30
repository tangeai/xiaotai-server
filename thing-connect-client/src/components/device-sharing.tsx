import { confirmModal } from '../platform/confirm-modal';
import Taro from '@tarojs/taro';
import { Canvas, Image, Text, View } from '@tarojs/components';
import { useCallback, useEffect, useMemo, useRef, useState, type ReactNode } from 'react';
import qrcode from 'qrcode-generator';
import { Action, Notice } from './ui';
import { CornerClose } from './corner-close';
import { DialogView } from './dialog-view';
import { DialogBackdrop } from './dialog-backdrop';
import { isClaimedShare, shareApi, shareLink, type ManagedShare } from '../domain/device-sharing';
import type { Device } from '../domain/devices';
import { pageLanguage } from '../platform/auth-language';
import { supportsOrdinaryShareLink } from '../platform/share-scan';
import { tr } from '../platform/translate';
import { ApiError, errorText, request } from '../services/api';

interface Invite {
  id: string;
  expires_at: number;
  token: string;
}

export type SharePanelView = 'invite' | 'manage';
const qrSize = 248;
const canvasID = 'device-share-qr';

function paintQR(code: ReturnType<typeof qrcode>, size: number, fill: (color: string, x: number, y: number, size: number) => void) {
  const count = code.getModuleCount();
  const cell = Math.floor(size / (count + 8));
  const offset = Math.floor((size - count * cell) / 2);
  fill('#fff', 0, 0, size);
  for (let row = 0; row < count; row++) {
    for (let col = 0; col < count; col++) {
      if (code.isDark(row, col)) fill('#000', offset + col * cell, offset + row * cell, cell);
    }
  }
}

function ShareQR({ code, onReady }: { code: ReturnType<typeof qrcode>; onReady(): void }) {
  useEffect(() => {
    if (process.env.TARO_ENV !== 'weapp') return;
    let mounted = true;
    Taro.nextTick(() => {
      if (!mounted) return;
      const canvas = Taro.createCanvasContext(canvasID);
      paintQR(code, qrSize, (color, x, y, size) => {
        canvas.setFillStyle(color);
        canvas.fillRect(x, y, size, size);
      });
      canvas.draw(false, () => { if (mounted) onReady(); });
    });
    return () => { mounted = false; };
  }, [code, onReady]);

  const style = { width: qrSize + 'px', height: qrSize + 'px' };
  return process.env.TARO_ENV === 'h5'
    ? <Image mode='aspectFit' className='device-share-qr' style={style} src={code.createDataURL(6, 24)} ariaLabel={tr('设备分享二维码')} />
    : <Canvas canvasId={canvasID} className='device-share-qr' style={style} ariaLabel={tr('设备分享二维码')} />;
}

function expiryLabel(seconds: number, exact = false) {
  const date = new Date(seconds * 1000);
  const sameDay = date.toDateString() === new Date().toDateString();
  const locale = pageLanguage();
  const time = date.toLocaleTimeString(locale, { hour: '2-digit', minute: '2-digit', ...(exact ? { second: '2-digit' } : {}), hour12: false });
  return sameDay ? time : date.toLocaleDateString(locale, { month: 'numeric', day: 'numeric' }) + ' ' + time;
}

function ShareSheet({ title, device, onClose, children }: { title: string; device: Device; onClose(): void; children: ReactNode }) {
  return <DialogBackdrop className='mask device-share-mask' onClick={onClose}>
    <DialogView className='sheet device-share-sheet' role='dialog' aria-modal='true' aria-label={title} onClick={event => event.stopPropagation()}>
      <DialogView className='share-sheet-heading'>
        <DialogView className='share-sheet-title'>
          <Text className='title'>{title}</Text>
          <CornerClose onClose={onClose} />
        </DialogView>
        <Text className='share-sheet-device'>{device.device_name?.trim() || tr('未命名设备')}</Text>
      </DialogView>
      {children}
    </DialogView>
  </DialogBackdrop>;
}

function ShareInvitation({ device, onClose }: { device: Device; onClose(): void }) {
  const started = useRef(false), working = useRef(false);
  const [busy, setBusy] = useState(false);
  const [invite, setInvite] = useState<Invite & { ordinaryLink: boolean }>();
  const [expired, setExpired] = useState(false);
  const [ready, setReady] = useState(false);
  const [error, setError] = useState('');
  const markReady = useCallback(() => setReady(true), []);
  const origin = process.env.TARO_ENV === 'h5' ? location.origin : SHARE_WEB_ORIGIN;
  const link = invite && !expired ? shareLink(origin, invite.token, invite.ordinaryLink) : '';
  const code = useMemo(() => {
    if (!link) return;
    const qr = qrcode(0, 'M');
    qr.addData(link);
    qr.make();
    return qr;
  }, [link]);

  const generate = useCallback(async () => {
    if (working.current) return;
    working.current = true;
    setBusy(true);
    setError('');
    try {
      const [created, ordinaryLink] = await Promise.all([
        request<Invite>(shareApi + '/invites', 'POST', { device_id: device.device_id }),
        supportsOrdinaryShareLink(origin),
      ]);
      setReady(false);
      setExpired(false);
      setInvite({ ...created, ordinaryLink });
    } catch (failure) { setError(errorText(failure)); }
    finally { working.current = false; setBusy(false); }
  }, [device.device_id, origin]);

  useEffect(() => {
    if (started.current) return;
    started.current = true;
    void generate();
  }, [generate]);
  useEffect(() => {
    if (!invite) return;
    const timer = setTimeout(() => setExpired(true), Math.max(0, invite.expires_at * 1000 - Date.now()));
    return () => clearTimeout(timer);
  }, [invite]);

  async function saveQR() {
    if (working.current || !code || !invite) return;
    if (Date.now() >= invite.expires_at * 1000) { setExpired(true); return; }
    working.current = true;
    setBusy(true);
    setError('');
    try {
      if (process.env.TARO_ENV === 'h5') {
        const canvas = document.createElement('canvas');
        canvas.width = canvas.height = qrSize * 2;
        const context = canvas.getContext('2d');
        if (!context) throw new Error(tr('无法保存二维码，请重试'));
        paintQR(code, canvas.width, (color, x, y, size) => {
          context.fillStyle = color;
          context.fillRect(x, y, size, size);
        });
        const download = document.createElement('a');
        download.href = canvas.toDataURL('image/png');
        download.download = 'xiaotai-device-qr.png';
        download.click();
      } else {
        const { tempFilePath } = await Taro.canvasToTempFilePath({ canvasId: canvasID, destWidth: qrSize * 2, destHeight: qrSize * 2, fileType: 'png' });
        await Taro.saveImageToPhotosAlbum({ filePath: tempFilePath });
        void Taro.showToast({ title: tr('二维码已保存到相册'), icon: 'success' });
      }
    } catch (failure) {
      if (String((failure as { errMsg?: string })?.errMsg).includes('cancel')) return;
      setError(tr(process.env.TARO_ENV === 'h5' ? '无法保存二维码，请重试' : '无法保存二维码，请检查相册权限后重试'));
    } finally { working.current = false; setBusy(false); }
  }

  return <ShareSheet title={tr('分享设备')} device={device} onClose={onClose}>
    {invite && code ? <View className='share-code-content'>
      <ShareQR code={code} onReady={markReady} />
      <View className='share-code-details'>
        <Text className='share-code-expiry'>{tr('有效至 {time}').replace('{time}', () => expiryLabel(invite.expires_at))}</Text>
        <Text className='muted'>{tr('扫码并登录领取，仅一次有效')}</Text>
        <Text className='muted'>{tr('对方可使用 AI 识别、查看新的会议纪要和识图记录，并订阅异常提醒。请只分享给信任的人。')}</Text>
      </View>
      <Notice error>{error}</Notice>
      <Action primary disabled={busy || process.env.TARO_ENV === 'weapp' && !ready} onClick={() => void saveQR()}>
        {tr(process.env.TARO_ENV === 'h5' ? '下载二维码' : '保存二维码')}
      </Action>
    </View> : <View className='share-code-content'>
      {busy ? <Notice>{tr('正在准备二维码…')}</Notice> : <>
        <Notice error>{error || (expired ? tr('二维码已过期') : '')}</Notice>
        <Action primary onClick={() => void generate()}>{tr(expired ? '换一张二维码' : '重试')}</Action>
      </>}
    </View>}
  </ShareSheet>;
}

function ShareManagement({ device, onClose }: { device: Device; onClose(): void }) {
  const requesting = useRef(false);
  const [rows, setRows] = useState<ManagedShare[]>();
  const [busy, setBusy] = useState(true);
  const [error, setError] = useState('');
  const [feedback, setFeedback] = useState('');
  const url = shareApi + '/manage?device_id=' + encodeURIComponent(device.device_id);
  const refresh = useCallback(async () => {
    setBusy(true);
    setError('');
    try { setRows(await request<ManagedShare[]>(url)); }
    catch (failure) { setError(errorText(failure)); }
    finally { setBusy(false); }
  }, [url]);
  useEffect(() => { void refresh(); }, [refresh]);

  async function remove(row: ManagedShare) {
    if (requesting.current) return;
    requesting.current = true;
    setBusy(true);
    setError('');
    setFeedback('');
    const claimed = isClaimedShare(row);
    const title = tr(claimed ? '撤销访问' : '取消邀请');
    const content = claimed ? tr('撤销后，该访客将无法继续使用这台设备。')
      : tr('取消后，这张二维码将失效。');
    try {
      if (!(await confirmModal({ title, content, confirmText: title, danger: true })).confirm) return;
      await request(shareApi + (claimed ? '/grants/' : '/invites/') + row.id, 'DELETE');
      setRows(current => current?.filter(item => item.id !== row.id));
      setFeedback(tr(claimed ? '已撤销访问' : '已取消邀请'));
    } catch (failure) {
      if (failure instanceof ApiError && failure.code === 40401) await refresh();
      setError(errorText(failure));
    } finally {
      requesting.current = false;
      setBusy(false);
    }
  }

  const granted = rows?.filter(isClaimedShare) || [];
  const pending = rows?.filter(row => !isClaimedShare(row)) || [];
  function renderRows(items: ManagedShare[], claimed: boolean) {
    if (!items.length) return null;
    return <View className='share-management-group'>
      <Text className='share-management-label'>{tr(claimed ? '已分享给' : '待领取的邀请')}</Text>
      <View className='share-management-list'>
        {items.map(row => <View key={row.id} className='device-share-row'>
          <Text className='share-record-title'>{claimed ? row.recipient_email?.replace(/^(.).*(@.*)$/, '$1***$2') || tr('已领取的访客') :
            tr('有效至 {time}').replace('{time}', () => expiryLabel(row.expires_at, true))}</Text>
          <Action danger={claimed} disabled={busy} onClick={() => void remove(row)}>{tr(claimed ? '撤销访问' : '取消邀请')}</Action>
        </View>)}
      </View>
    </View>;
  }

  return <ShareSheet title={tr('管理分享')} device={device} onClose={onClose}>
    <Notice error>{error}</Notice>
    <Notice>{feedback}</Notice>
    {rows ? rows.length ? <>
      {renderRows(granted, true)}
      {renderRows(pending, false)}
    </> : <Text className='muted share-management-empty'>{tr('暂无分享记录')}</Text>
      : busy ? <Notice>{tr('加载中…')}</Notice> : <Action onClick={() => void refresh()}>{tr('重试')}</Action>}
  </ShareSheet>;
}

export function DeviceSharingPanel({ view, device, onClose }: { view: SharePanelView; device: Device; onClose(): void }) {
  return view === 'invite' ? <ShareInvitation device={device} onClose={onClose} /> : <ShareManagement device={device} onClose={onClose} />;
}
