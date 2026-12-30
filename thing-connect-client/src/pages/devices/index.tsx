import { confirmModal } from '../../platform/confirm-modal';
import { tr, usePageLanguage } from '../../platform/translate';
import { useDeviceDashboard } from '../../platform/device-dashboard';
import Taro, { useDidShow, usePullDownRefresh } from '@tarojs/taro';
import { Button } from '../../platform/button';
import { Text, View } from '@tarojs/components';
import { useEffect, useRef, useState } from 'react';
import { WechatCallGuide } from '../../components/wechat-call-guide';
import { CornerClose } from '../../components/corner-close';
import { DialogView } from '../../components/dialog-view';
import { DialogBackdrop } from '../../components/dialog-backdrop';
import { DeviceInfo } from '../../components/device-info';
import { DeviceSharingPanel, type SharePanelView } from '../../components/device-sharing';
import { Action, Field, Notice, RobotIcon, Sheet } from '../../components/ui';
import { ApiError, request, token, errorText } from '../../services/api';
import { shareApi, type SharedDevice } from '../../domain/device-sharing';
import { scanDeviceShare } from '../../platform/share-scan';
import { cardReader } from '../../services/device-card-states';
import { readDevices } from '../../services/device-directory';
import { deviceRevision, devicesChanged } from '../../services/device-events';
import { canCallWithVideo, type Device, type MediaIntent } from '../../domain/devices';
import { cacheDeviceMedia, mediaCapabilities, performMedia, refreshAuthorizations, type DeviceAuthorization } from '../../platform/media';

const unknownAuth: DeviceAuthorization = { state: 'unknown', serverSynced: false };
function DeviceMenuItem({ title, description, icon, badge, danger, onClick }: { title: string; description?: string; icon: string; badge?: string; danger?: boolean; onClick(): void }) {
  return <Button className={'device-menu-item' + (danger ? ' is-danger' : '')} onClick={onClick}><View className={'device-menu-icon menu-icon-' + icon} ariaHidden><View className='menu-icon-shape' /><Text className='menu-icon-mark'>{icon === 'auth' ? '✓' : icon === 'info' ? 'i' : ''}</Text></View><View className='device-menu-copy'><View className='device-menu-heading'><Text className='device-menu-title'>{title}</Text>{badge && <Text className='device-menu-badge'>{badge}</Text>}</View>{description && <Text className='device-menu-description'>{description}</Text>}</View>{!danger && <Text className='device-menu-chevron'>›</Text>}</Button>;
}
export default function Devices() {
  usePageLanguage();
  const [devices, setDevices] = useState<Device[]>([]), [loading, setLoading] = useState(false), [initialized, setInitialized] = useState(false), [error, setError] = useState('');
  const [shared, setShared] = useState<SharedDevice[]>([]), [shareError, setShareError] = useState('');
  const [shareNotice, setShareNotice] = useState('');
  const received = useRef(shared);
  const [authorizations, setAuthorizations] = useState<Record<string, DeviceAuthorization>>({});
  const [menu, setMenu] = useState<Device>(), [editing, setEditing] = useState<Device>(), [name, setName] = useState(''), [info, setInfo] = useState<Device>();
  const [sharePanel, setSharePanel] = useState<{ device: Device; view: SharePanelView }>();
  const [busy, setBusy] = useState(false), [editError, setEditError] = useState('');
  const [showCallGuide, setShowCallGuide] = useState(false);
  const authRevision = useRef(0), authActions = useRef<Record<string, number>>({});
  const alive = useRef(true), reading = useRef(false), writing = useRef(false), revision = useRef(0), loadedRevision = useRef(-1);
  const dashboard = useDeviceDashboard();
  const capabilities = mediaCapabilities();
  const overlayOpen = !!(menu || editing || info || sharePanel);
  useEffect(() => {
    if (!overlayOpen || capabilities.platform !== 'weapp') return;
    let closed = false;
    void Taro.hideTabBar({ animation: false }).then(() => {
      if (closed) void Taro.showTabBar({ animation: false }).catch(() => {});
    }).catch(() => {});
    return () => { closed = true; void Taro.showTabBar({ animation: false }).catch(() => {}); };
  }, [overlayOpen]);
  useEffect(() => { alive.current = true; return () => { alive.current = false; revision.current++; authRevision.current++; }; }, []);
  useDidShow(() => {
    if (!token()) { void Taro.reLaunch({ url: '/pages/login/index' }); return; }
    if (loadedRevision.current !== deviceRevision()) void load(loadedRevision.current < 0);
  });
  usePullDownRefresh(() => {
    if (writing.current || overlayOpen) { Taro.stopPullDownRefresh(); return; }
    void load();
  });
  async function load(first = false) {
    if (reading.current) return;
    reading.current = true; const rev = ++revision.current; const changed = deviceRevision();
    const account = token();
    const current = () => alive.current && rev === revision.current && changed === deviceRevision() && account === token();
    authRevision.current++;
    loadedRevision.current = changed;
    setLoading(true); setError(''); setShareError(''); setShareNotice('');
    try {
      if (first && capabilities.platform === 'h5') {
        const saved = await dashboard.recover();
        if (!current()) return;
        if (saved) {
          setDevices(saved.devices);
          received.current = saved.shared || [];
          setShared(received.current);
          return;
        }
      }
      dashboard.clear();
      const sharing = loadShares(current);
      const readCards = cardReader(current);
      const rows = [...await readDevices(true).catch(error => {
        if (current()) setError(errorText(error));
        return [];
      })].sort((a, b) => (b.bind_time || '').localeCompare(a.bind_time || ''));
      if (!current()) return;
      setDevices(rows); dashboard.update(rows);
      void sharing.then(received => {
        if (current()) {
          const accessible = [...rows, ...received];
          void readCards(accessible, dashboard.publish);
          cacheDeviceMedia(accessible);
          void loadAuthorizations(accessible);
        }
      });
    } catch (e) {
      if (current()) setError(errorText(e));
    }
    finally { reading.current = false; if (alive.current) { Taro.stopPullDownRefresh(); if (rev === revision.current) { setLoading(false); setInitialized(true); } } }
  }
  function setReceived(rows: SharedDevice[], action?: 'refresh' | 'persist') {
    received.current = rows;
    setShared(rows);
    dashboard.updateSharing(rows, action);
  }
  async function loadShares(current: () => boolean) {
    try {
      const rows = await request<SharedDevice[]>(shareApi);
      if (!Array.isArray(rows)) throw new Error(tr('无法读取共享设备，请刷新列表'));
      if (current()) setReceived(rows, 'refresh');
      return rows;
    } catch (e) {
      if (current()) { setReceived([]); setShareError(errorText(e)); }
      return [];
    }
  }
  async function loadAuthorizations(rows: Device[]) {
    const rev = ++authRevision.current, session = token(), actions = { ...authActions.current };
    // Unknown stays unknown on read failure; never infer revocation from a timeout.
    setAuthorizations({});
    try {
      const auth = await refreshAuthorizations(rows);
      if (alive.current && rev === authRevision.current && session === token()) {
        setAuthorizations(current => Object.fromEntries(rows.map(device => {
          const id = device.device_id;
          return [id, actions[id] === authActions.current[id] ? auth[id] || unknownAuth : current[id] || unknownAuth];
        })));
      }
    } catch { /* Individual actions can retry authorization checks. */ }
  }
  async function mutate(operation: () => Promise<void>, inEditor = false) {
    if (writing.current) return;
    writing.current = true; setBusy(true); (inEditor ? setEditError : setError)('');
    try { await operation(); }
    catch (e) { if (alive.current) (inEditor ? setEditError : setError)(errorText(e)); }
    finally { writing.current = false; if (alive.current) setBusy(false); }
  }
  async function media(intent: MediaIntent, device: Device) {
    if (writing.current) return;
    if (intent !== 'authorize' && !device.online) {
      void Taro.showToast({ title: tr("设备已离线，请检查电源和网络"), icon: 'none', duration: 2500 });
      return;
    }
    const authRev = authRevision.current, session = token(), id = device.device_id;
    const action = intent === 'playback' ? authActions.current[id] : (authActions.current[id] = (authActions.current[id] || 0) + 1);
    const updateAuthorization = (auth: DeviceAuthorization) => {
      if (alive.current && authRev === authRevision.current && action === authActions.current[id] && session === token()) {
        setAuthorizations(current => ({ ...current, [id]: auth }));
      }
    };
    await mutate(async () => {
      await performMedia(intent, device, authorizations[id] || unknownAuth, updateAuthorization);
      if (intent === 'authorize' && alive.current && session === token()) {
        const auth = await refreshAuthorizations([device]);
        updateAuthorization(auth[id]);
      }
    });
  }
  async function addDevice() {
    if (capabilities.platform === 'h5') {
      await mutate(async () => {
        const { quota } = await request<{ quota: number }>('/v1/user/quota');
        if (quota <= 0) { setError(tr("设备额度已用尽，请联系管理员申请扩容")); return; }
        await Taro.navigateTo({ url: '/pages/bind/index' });
      });
    } else await Taro.navigateTo({ url: '/pages/bind/index' });
  }
  function openRename(device: Device) {
    if (writing.current) return;
    setMenu(undefined); setEditing(device); setName(device.device_name || ''); setEditError('');
  }
  async function rename() {
    if (!editing) return;
    const value = name.trim();
    if (!value || Array.from(value).length > 13) { setEditError(tr("请输入 1–13 个字符的设备名称")); return; }
    const device = editing;
    await mutate(async () => {
      await request('/v1/user/device/name', 'PUT', { device_id: device.device_id, device_name: value });
      devicesChanged();
      if (!alive.current) return;
      revision.current++; authRevision.current++; loadedRevision.current = deviceRevision(); setLoading(false);
      if (editing.share_id) setReceived(received.current.map(row => row.device_id === device.device_id ? { ...row, device_name: value } : row));
      else setDevices(rows => rows.map(row => row.device_id === device.device_id ? { ...row, device_name: value } : row));
      setEditing(undefined);
      const snapshot = authorizations[device.device_id]?.authorizedName;
      if (snapshot && snapshot !== value) await confirmModal({ title: tr("名称已保存"), content: tr("微信来电名称仍使用上次授权时的名称。请在微信中清理本小程序的授权记录后重新授权，更新来电名称。"), showCancel: false });
    }, true);
  }
  async function unbind(device: Device) {
    const result = await confirmModal({ title: tr("解绑设备"), content: `解绑后无法查看或呼叫“${device.device_name || device.device_id}”，微信通话和异常提醒授权也会清除。是否继续？`, confirmText: tr("解绑"), danger: true });
    if (!result.confirm || !alive.current) return;
    await mutate(async () => { await request('/v1/user/device/reset', 'DELETE', { device_id: device.device_id }); devicesChanged(); if (alive.current) { revision.current++; authRevision.current++; loadedRevision.current = deviceRevision(); setLoading(false); setDevices(rows => rows.filter(row => row.device_id !== device.device_id)); } });
  }
  async function leaveShare(shareID: string) {
    const result = await confirmModal({ title: tr('退出分享'), danger: true, content: tr('退出后需要新的分享二维码才能重新访问设备。') });
    if (!result.confirm || !alive.current) return;
    await mutate(async () => {
      setShareNotice('');
      const account = token();
      let unavailable = false;
      try {
        await request(shareApi + '/received/' + shareID, 'DELETE');
      } catch (failure) {
        if (!(failure instanceof ApiError) || failure.code !== 40401) throw failure;
        unavailable = true;
      }
      if (account !== token()) return;
      devicesChanged();
      if (alive.current) {
        revision.current++;
        authRevision.current++;
        loadedRevision.current = deviceRevision();
        setLoading(false);
        const remaining = received.current.filter(row => row.share_id !== shareID);
        setReceived(remaining, 'persist');
        cacheDeviceMedia([...devices, ...remaining]);
        setShareNotice(tr(unavailable ? '该分享已失效' : '已退出分享'));
      }
    });
  }
  const authLabel = (device: Device) => {
    const auth = authorizations[device.device_id] || unknownAuth;
    return auth.state === 'authorized' ? '已授权' : auth.state === 'disabled' ? '提醒已关闭' : auth.state === 'missing' ? '待授权' : '待确认';
  };
  const cards = [...devices, ...shared];
  return <View className='page devices-page'>
      <View className='row between device-list-header'>
        <View className='device-list-heading'><Text className='title'>{tr("我的设备")}</Text>{(cards.length > 0 || initialized && !loading && !error) && <Text className='device-count'>{tr('（')}{cards.length}{tr(' 台）')}</Text>}</View>
        <View className='row device-list-tools'>
          {capabilities.platform === 'h5' && <Action disabled={busy || loading} onClick={() => void load()}>{tr("刷新")}</Action>}
          {capabilities.platform === 'weapp' && <Action className='device-scan-button' disabled={busy} ariaLabel={tr('扫一扫')} onClick={() => void scanDeviceShare().catch(e => setShareError(errorText(e)))}>
            <View className='device-scan-icon' ariaHidden />
          </Action>}
          <Action primary disabled={busy} ariaLabel={tr("添加设备")} onClick={() => void addDevice()}>
            <View className='device-add-icon' ariaHidden /><Text>{tr("添加设备")}</Text>
          </Action>
        </View>
      </View>
      <Notice error>{error || shareError}</Notice><Notice>{shareNotice}</Notice>{loading && <Notice>{tr("正在更新设备…")}</Notice>}
      {initialized && !loading && !cards.length && (error || shareError
        ? <View className='card empty'><Action onClick={() => void load()}>{tr('重新加载设备')}</Action></View>
        : <View className='card empty'>{tr("添加第一台设备，开始使用小钛")}</View>)}
      <View className='device-list-grid'>{cards.map(device => {
        const isShared = Boolean(device.share_id);
        const online = Boolean(device.online);
        const authState = authorizations[device.device_id]?.state || 'unknown';
        const needsAuthorization = authState === 'missing' || authState === 'disabled';
        const callLabel = authState === 'missing' ? '授权微信通话' : authState === 'disabled' ? '开启通话提醒' : authState === 'authorized' ? '语音通话' : '确认通话授权';
        const summary = dashboard.summary(device.device_id, isShared);
        const unknown = summary ? tr('待更新') : '…';
        const links: { page: string; title: string; status?: string; active?: boolean }[] = [
          { page: 'roles', title: 'AI 角色', active: summary?.hasRole, status: summary?.hasRole == null ? unknown : tr(summary.hasRole ? '使用中' : '未设置') },
          { page: 'recognition', title: 'AI 识别', active: summary?.recognition, status: summary?.recognition == null ? unknown : tr(summary.recognition ? '已开启' : '已关闭') },
          { page: 'contacts', title: '联系人', active: true, status: tr('可用') },
        ];
        const watch = <Action muted={!device.online} disabled={busy || !capabilities.playback} onClick={() => void media('playback', device)}>
          <View className='device-primary-label'><View className='device-action-icon device-action-play' ariaHidden />{tr("实时查看")}</View>
        </Action>;
        return <View className={'card' + (isShared ? ' device-share-card' : '') + (online ? ' device-card-online' : '')} key={device.device_id}>
          {isShared && <Text className='device-share-label'>{tr('分享')}</Text>}
          <View className='device-head'><View className={'device-symbol ' + (online ? 'device-symbol-online' : 'device-symbol-offline')}><RobotIcon /><Text className='device-symbol-status'>{online ? tr("在线") : tr("离线")}</Text></View><View className='grow device-summary'><View className='device-title-row'>{device.device_name?.trim() ? <Text className='device-name'>{device.device_name}</Text> : <Button className='device-name-setup' disabled={busy} ariaLabel={tr("设置设备名称：") + device.device_id} onClick={() => openRename(device)}><Text className="device-placeholder-name">{tr("未命名设备")}</Text><View className='device-name-edit-icon' ariaHidden /></Button>}
          {summary?.roleName && <Text className='dashboard-role-name' ariaLabel={tr('当前 AI 角色：') + summary.roleName}>{tr('角色：')}{summary.roleName}</Text>}
        </View><Text className='device-id'>ID: {device.device_id}</Text></View><Action disabled={busy} onClick={() => setMenu(device)}>⋯</Action></View>
        <View className='device-actions device-primary-actions'>{capabilities.platform === 'h5' ? <Action secondary onClick={() => setShowCallGuide(true)}>
          <View className='device-primary-label'><View className='device-action-icon device-action-phone' ariaHidden />{tr('微信通话')}</View>
        </Action> : <>
          <Action secondary muted={!device.online && !needsAuthorization} disabled={busy || loading} onClick={() => void media(needsAuthorization ? 'authorize' : 'wechat-voice', device)}>
            <View className='device-primary-label'><View className={'device-action-icon ' + (needsAuthorization ? 'device-action-shield' : 'device-action-phone')} ariaHidden />{tr(callLabel)}</View>
          </Action>
          {authState === 'authorized' && canCallWithVideo(device) && <Action secondary muted={!device.online} disabled={busy || loading} onClick={() => void media('wechat-video', device)}>
            <View className='device-primary-label'><View className='device-action-icon device-action-video' ariaHidden />{tr('视频通话')}</View>
          </Action>}
        </>}{watch}</View>
        <View className={'device-feature-links' + (isShared ? ' device-shared-links' : '')}>
          {links.map(({ page, title, status, active }) => <Action key={page} ariaLabel={tr(title) + (status ? ' ' + status : '')}
            onClick={() => void Taro.navigateTo({ url: '/pages/' + page + '/index?device_id=' + encodeURIComponent(device.device_id) })}>
            <Text ariaHidden className={'device-status-dot ' + (active == null ? 'unknown' : active ? 'on' : 'off')} />
            {tr(title)}
            <Text ariaHidden className='device-link-arrow'>›</Text>
          </Action>)}</View>
      </View>; })}</View>
    {showCallGuide && <WechatCallGuide onClose={() => setShowCallGuide(false)} />}
    {menu && <DialogBackdrop className='mask device-more-mask' onClick={() => setMenu(undefined)}><DialogView className='device-more-sheet' role='dialog' ariaLabel={tr("更多操作")} onClick={e => e.stopPropagation()}><DialogView className='device-more-header'><DialogView className='sheet-heading'><Text className='device-more-title'>{tr("更多操作")}</Text><CornerClose onClose={() => setMenu(undefined)} /></DialogView><Text className='device-more-subtitle'>{menu.device_name || tr("未命名设备")}</Text></DialogView><View className='device-more-scroll'>
      <View className='device-menu-list'>
        {capabilities.platform === 'weapp' && <DeviceMenuItem icon='auth' title={tr("微信通话授权")} badge={authLabel(menu)} description={tr("管理微信与设备的音视频通话授权")} onClick={() => { const device = menu; setMenu(undefined); void media('authorize', device); }} />}
        <DeviceMenuItem icon='group' title={tr("多人对讲")} description={tr("创建或加入房间，与多台设备语音对讲")} onClick={() => { const device = menu; setMenu(undefined); void Taro.navigateTo({ url: '/pages/room/index?device_id=' + encodeURIComponent(device.device_id) }); }} />
        <DeviceMenuItem icon='history' title={tr("AI 对话记录")} description={tr("查看设备与 AI 的历史文字对话")} onClick={() => { const device = menu; setMenu(undefined); void Taro.navigateTo({ url: '/pages/history/index?device_id=' + encodeURIComponent(device.device_id) }); }} />
        <DeviceMenuItem icon='edit' title={tr(menu.device_name?.trim() ? "修改设备名称" : "设置设备名称")} description={tr("为设备设置方便辨认的名称")} onClick={() => openRename(menu)} />
        <DeviceMenuItem icon='info' title={tr("设备信息")} description={tr("查看设备 ID 及播放、通话能力")} onClick={() => { setInfo(menu); setMenu(undefined); }} />
      </View>
        {!menu.share_id && <View className='device-menu-list device-menu-sharing'>
          <DeviceMenuItem icon='share' title={tr('分享设备')} description={tr('用二维码邀请他人使用这台设备')} onClick={() => {
            setSharePanel({ device: menu, view: 'invite' }); setMenu(undefined);
          }} />
          <DeviceMenuItem icon='people' title={tr('管理分享')} description={tr('查看邀请和已分享的账号，可撤回分享')} onClick={() => {
            setSharePanel({ device: menu, view: 'manage' }); setMenu(undefined);
          }} />
        </View>}
      <View className='device-menu-danger'>{menu.share_id ?
        <DeviceMenuItem icon='exit' danger title={tr('退出分享')} description={tr('退出后，此设备将从你的列表移除')} onClick={() => { const id = menu.share_id!; setMenu(undefined); void leaveShare(id); }} /> :
        <DeviceMenuItem icon='remove' danger title={tr("解绑设备")} description={tr("移除设备，同时清除微信通话和异常提醒授权")} onClick={() => { const device = menu; setMenu(undefined); void unbind(device); }} />}</View>
    </View></DialogView></DialogBackdrop>}
    {editing && <Sheet title={tr(editing.device_name?.trim() ? "修改设备名称" : "设置设备名称")} busy={busy} dirty={name !== (editing.device_name || '')} onClose={() => setEditing(undefined)}><Field label={tr("设备名称")} value={name} onChange={setName} disabled={busy} /><Text className='muted'>{tr("最多 13 个字符，用于设备列表与微信通话授权。")}</Text><Notice error>{editError}</Notice><View className='wide'><Action primary disabled={busy} onClick={() => void rename()}>{tr("保存名称")}</Action></View></Sheet>}
    {sharePanel && <DeviceSharingPanel {...sharePanel} onClose={() => setSharePanel(undefined)} />}
    {info && <DeviceInfo key={info.device_id} device={info} onClose={() => setInfo(undefined)} />}
  </View>;
}
