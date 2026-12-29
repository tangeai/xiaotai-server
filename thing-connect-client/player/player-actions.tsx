import { useEffect, useLayoutEffect, useRef, useState, type MutableRefObject } from 'react';
import type { MediaSession, PlayerState } from './session';
import { t } from './i18n';

const paths = {
  lock: 'M5 10h14v11H5z M8 10V7a4 4 0 0 1 8 0v3 M12 14v3',
  sound: 'M3 9h4l5-4v14l-5-4H3z M16 8a6 6 0 0 1 0 8M19 5a10 10 0 0 1 0 14',
  mic: 'M8.5 6a3.5 3.5 0 1 1 7 0v5a3.5 3.5 0 1 1-7 0z M5 11a7 7 0 0 0 14 0 M12 18v4',
  grid: 'M3 3h7v7H3z M14 3h7v7h-7z M3 14h7v7H3z M14 14h7v7h-7z',
  expand: 'M4 9V4h5 M15 4h5v5 M20 15v5h-5 M9 20H4v-5',
  restore: 'M9 4v5H4 M20 9h-5V4 M15 20v-5h5 M4 15h5v5',
};

// Keep an accessible full name even when a neighbouring stop button takes space.
export function DeviceName({ title }: { title: string }) {
  const ref = useRef<HTMLSpanElement>(null);
  useLayoutEffect(() => {
    const el = ref.current!;
    const fit = () => {
      const letters = Array.from(title);
      el.textContent = title;
      while (el.scrollWidth > el.clientWidth && letters.length) {
        letters.pop();
        el.textContent = letters.join('') + '…';
      }
    };
    fit();
    if (!window.ResizeObserver) return;
    const observer = new ResizeObserver(fit);
    observer.observe(el.parentElement!);
    const row = el.closest('.stage-top,.hardware-title');
    if (row) observer.observe(row);
    return () => observer.disconnect();
  }, [title]);
  return <span ref={ref} title={title} aria-label={title}/>;
}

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
  starting: '请允许使用麦克风，或点「取消」。',
  sending: '',
  releasing: '已请求关闭，请稍候。',
};

export function TalkStop({ state, media, drawer = false }: Props & { drawer?: boolean }) {
  const sending = state.microphone === 'sending';
  if (!sending && state.microphone !== 'starting') return null;
  return <button type="button" className="talk-stop" aria-label={t(sending ? '关闭对讲' : '取消开启对讲')}
    onClick={() => void media?.disableMicrophone()}>
    <span id={sending && !drawer ? 'on-air' : undefined} aria-live="polite">
      <Icon name="mic"/>{t(sending ? '对讲中' : '开启中…')}
    </span>
    {t(sending ? '停止' : '取消')}
  </button>;
}

export function Actions({ state, media, collapsed, toggle, large, accepted }: Props & { collapsed: boolean; toggle: () => void; large: boolean; accepted: MutableRefObject<boolean> }) {
  const mic = state.microphone;
  const consent = useRef<HTMLDialogElement>(null);
  const locked = !!releaseWarning(state);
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
    <button type="button" className={locked ? "talk locked" : "talk"} aria-pressed={mic === 'sending'}
      aria-describedby={mic === 'sending' ? 'on-air' : mic === 'off' || state.microphoneRecovery ? undefined : 'talk-hint'} disabled={!state.connected || mic === 'releasing'}
      onKeyDown={event => { if (event.repeat) event.preventDefault(); }}
      onClick={() => {
        if (mic !== 'off') void media?.disableMicrophone();
        else if (accepted.current) void media?.enableMicrophone();
        else {
          media?.holds.clear();
          consent.current?.showModal();
          document.getElementById('consent-title')?.focus({ preventScroll: true });
        }
      }}>
      <Icon name={locked ? 'lock' : 'mic'} off={!locked && mic !== 'sending'}/>
      <span>{t(locked ? '对讲已锁' : labels[mic])}</span>
    </button>
    {!large && <button type="button" aria-expanded={!collapsed} onClick={toggle}>
      <Icon name="grid"/>
      <span>{t(collapsed ? '显示按键' : '隐藏按键')}</span>
    </button>}
  </div>
  {state.connected && <dialog className="consent" ref={consent} aria-labelledby="consent-title" aria-describedby="consent-info">
    <strong id="consent-title" tabIndex={-1}>{t('开启对讲？')}</strong>
    <p id="consent-info">{t('麦克风会持续向设备传送声音。点「关闭对讲」即可停止。')}</p>
    <div>
      <button onClick={() => { consent.current?.close(); media?.cancelConsent(); }}>{t('取消')}</button>
      <button className="primary" onClick={() => {
        if (!consent.current?.open || document.hidden) return;
        consent.current.close();
        accepted.current = true;
        void media?.enableMicrophone();
      }}>{t('开启对讲')}</button>
    </div>
  </dialog>}
  </div>;
}

function releaseWarning(state: PlayerState) {
  if (state.microphoneRecovery === 'failed') return '麦克风释放失败，对讲已锁定。';
  if (state.microphoneRecovery === 'pending') return '尚未确认麦克风释放。';
}

export function InCallHint() {
  const [visible, setVisible] = useState(true);
  useEffect(() => {
    const timer = setTimeout(() => setVisible(false), 4000);
    return () => clearTimeout(timer);
  }, []);
  return visible ? <div className="busy-note" aria-live="polite">{t('设备通话中，按键暂不可用')}</div> : null;
}

export function TalkHint({ state }: Props) {
  const hint = state.connected && !state.microphoneRecovery && (state.microphoneNotice || hints[state.microphone]);
  const [expired, expire] = useState(false);
  useEffect(() => {
    expire(false);
    if (!hint || state.microphone !== 'off') return;
    const timer = setTimeout(() => expire(true), 4000);
    return () => clearTimeout(timer);
  }, [hint, state.microphone]);
  if (!hint || expired) return null;
  return <div id="talk-hint" aria-live="polite" data-phase={state.microphone}>{t(hint)}</div>;
}

export function RecoveryNotice({ state, media, compact }: Props & { compact?: boolean }) {
  if (!state.microphoneRecovery) return null;
  const warning = releaseWarning(state);
  const title = warning ?? (state.microphoneRecovery === 'timeout' ? '麦克风申请已超时。' : '已取消对讲。');
  const action = warning ? '请退出页面并检查系统麦克风指示灯和权限。'
    : compact ? '请处理授权弹窗。' : '请处理麦克风授权弹窗。若仍在关闭中，请返回设备列表重新进入。';
  return <div className="notice mic-recovery" role="alert">
    <span>{t(title).trimEnd()}{window.WebI18n?.getLanguage() === 'en' && ' '}{t(action)}</span>
    <button onClick={() => { media?.close(); window.MiniProgramPage.goBack(); }}>{t('退出')}</button>
  </div>;
}

export function ConnectionCard({ state, media }: Props) {
  if (state.connected) return null;
  return <div className="player-placeholder" role={state.connecting ? undefined : 'alert'}>
    {state.connecting ? <i className="spinner"/> : <b aria-hidden="true">!</b>}
    <span>{t(state.message)}</span>
    {state.fatal
      ? <button onClick={() => { media?.close(); window.MiniProgramPage.goBack(); }}>{t('返回设备列表')}</button>
      : (!state.connecting || state.reconnecting) && <button onClick={() => void media?.start()}>{t('重新连接')}</button>}
  </div>;
}
