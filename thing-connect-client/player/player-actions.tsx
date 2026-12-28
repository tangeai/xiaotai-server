import { useEffect, useRef } from 'react';
import type { MediaSession, PlayerState } from './session';
import { t } from './i18n';

const paths = {
  sound: 'M3 9h4l5-4v14l-5-4H3z M16 8a6 6 0 0 1 0 8M19 5a10 10 0 0 1 0 14',
  mic: 'M8.5 6a3.5 3.5 0 1 1 7 0v5a3.5 3.5 0 1 1-7 0z M5 11a7 7 0 0 0 14 0 M12 18v4',
  remote: 'M7 5h10c3 0 4 4 5 11 0 4-3 4-6 0H8c-3 4-6 4-6 0C3 9 4 5 7 5Z M6 11h4M8 9v4 M15 12h.2 M18 10h.2',
  expand: 'M4 9V4h5 M15 4h5v5 M20 15v5h-5 M9 20H4v-5',
  restore: 'M9 4v5H4 M20 9h-5V4 M15 20v-5h5 M4 15h5v5',
};

export function Icon({ name, off }: { name: keyof typeof paths; off?: boolean }) {
  return <svg aria-hidden="true" viewBox="0 0 24 24" width="24" height="24" fill="none"
    stroke="currentColor" strokeWidth="1.8" strokeLinecap="round" strokeLinejoin="round">
    <path d={paths[name]}/>
    {off && <path d="M2 2L22 22" strokeWidth="2.5"/>}
  </svg>;
}

type Props = { state: PlayerState; media?: MediaSession };

const labels = { off: '开启对讲', starting: '开启中…', sending: '关闭对讲', releasing: '关闭中…' };
const hints = {
  off: '',
  starting: '请允许使用麦克风，再点对讲可取消。',
  sending: '',
  releasing: '已请求关闭，请稍候。',
};

export function Actions({ state, media, collapsed, toggle }: Props & { collapsed: boolean; toggle: () => void }) {
  const mic = state.microphone;
  const consent = useRef<HTMLDialogElement>(null);
  const accepted = useRef(false);
  useEffect(() => {
    const hide = () => { if (document.hidden) consent.current?.close(); };
    document.addEventListener('visibilitychange', hide);
    return () => document.removeEventListener('visibilitychange', hide);
  }, []);
  return <div className="player-toolbar"><div className="player-controls">
    <button type="button" disabled={!state.connected} className={state.muted ? 'sound-toggle' : 'sound-toggle listening'}
      aria-pressed={!state.muted}
      onPointerDown={event => {
        if (event.pointerType === 'touch' || event.button === 0) media?.prepareAudio();
      }}
      onTouchStart={() => media?.prepareAudio()}
      onKeyDown={event => {
        if (event.key === ' ' || event.key === 'Enter') media?.prepareAudio();
      }}
      onClick={() => media?.toggleMute()}>
      <Icon name="sound" off={state.muted}/>
      <span>{t(state.muted ? '开启声音' : '关闭声音')}</span>
    </button>
    <button type="button" className="talk" aria-pressed={mic === 'sending'}
      aria-describedby={mic === 'sending' ? 'on-air' : mic === 'off' ? undefined : 'talk-hint'} disabled={!state.connected || mic === 'releasing'}
      onKeyDown={event => { if (event.repeat) event.preventDefault(); }}
      onClick={() => {
        if (mic !== 'off') void media?.disableMicrophone();
        else if (!media?.supportsTalk || accepted.current) void media?.enableMicrophone();
        else {
          media?.holds.clear();
          consent.current?.showModal();
        }
      }}>
      <Icon name="mic"/>
      <span>{t(labels[mic])}</span>
    </button>
    <button type="button" aria-expanded={!collapsed} onClick={toggle}>
      <Icon name="remote"/>
      <span>{t(collapsed ? '展开遥控' : '收起遥控')}</span>
    </button>
  </div>
  {state.connected && media?.supportsTalk && <dialog className="consent" ref={consent} aria-labelledby="consent-title">
    <strong id="consent-title">{t('允许使用麦克风？')}</strong>
    <p>{t('开启后持续传音，点「关闭对讲」停止。')}</p>
    <div>
      <button onClick={() => consent.current?.close()}>{t('取消')}</button>
      <button className="primary" onClick={() => {
        if (!consent.current?.open || document.hidden) return;
        consent.current.close();
        accepted.current = true;
        void media?.enableMicrophone();
      }}>{t('确认开启')}</button>
    </div>
  </dialog>}
  </div>;
}

function releaseWarning(state: PlayerState) {
  if (state.microphoneRecovery === 'failed') return '麦克风释放失败，对讲已锁定。';
  if (state.microphoneRecovery === 'pending') return '尚未确认麦克风释放。';
}

export function TalkHint({state}: Props) {
  const hint = releaseWarning(state) || (state.connected && (state.microphoneNotice || hints[state.microphone]));
  if (!hint) return null;
  return <div id="talk-hint" aria-live="polite" data-phase={state.microphone}>{t(hint)}</div>;
}

export function Notices({ state, media, device }: Props & { device: string }) {
  const warning = releaseWarning(state);
  return <>
    {!state.connecting && state.message && <div className="notice" role="alert">
      <span>{t(state.message)}</span>
      {!state.connected && device && <button onClick={() => void media?.start()}>{t('重新连接')}</button>}
    </div>}
    {state.microphoneRecovery && <div className="notice mic-recovery" role="alert">
      {warning ? <span>{t(warning)} {t('请退出页面并检查系统麦克风指示灯和权限。')}</span> :
        <span>{t(state.microphoneRecovery === 'timeout' ? '麦克风申请已超时。' : '已取消对讲。')}
          {t('请处理麦克风授权弹窗。若仍在关闭中，请返回设备列表重新进入。')}</span>}
      <button onClick={() => window.MiniProgramPage.goBack()}>{t('返回设备列表')}</button>
    </div>}
  </>;
}
