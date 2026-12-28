import { Panel } from './control-panel';
import { presentation } from './presentation';
import { useEffect, useRef, useState, useSyncExternalStore } from 'react';
import { createRoot } from 'react-dom/client';
import { MediaSession, type Credential, type MediaSDK, type PlayerState } from './session';
import { openWatch, sessionToken } from './api';
import messages from '../../thing-connect/user-server/user-i18n.json';
import './player.css';

window.WebI18n?.addMessages(messages);
const t = (text: string) => window.WebI18n?.t(text) ?? text;
const subscribeLanguage = (listener: () => void) => window.WebI18n?.onChange(listener) ?? (() => {});

function SoundIcon({ muted }: { muted: boolean }) {
  return <svg aria-hidden="true" viewBox="0 0 24 24" width="24" height="24" fill="none"
    stroke="currentColor" strokeWidth="2" strokeLinecap="round" strokeLinejoin="round">
    <path d="M3 9h4l5-4v14l-5-4H3z"/>
    <path d={muted ? 'M16 9l6 6m0-6-6 6' : 'M16 8a6 6 0 0 1 0 8M19 5a10 10 0 0 1 0 14'}/>
  </svg>;
}

function ConnectionStatus({ state }: { state: PlayerState }) {
  const talking = state.microphone === 'sending';
  const error = !state.connecting && state.message;
  const listening = state.connected && !error && !talking && !state.muted;
  const [hidden, setHidden] = useState(false);
  useEffect(() => {
    if (!listening) setHidden(false);
  }, [listening]);
  const message = state.connecting ? '正在连接设备…' : error ||
    (talking ? '对讲键已按下' : state.muted ? '已连接 · 静音' : '收听中');
  const style = error ? 'warning' : talking ? 'speaking' :
    listening ? (hidden ? 'faded' : 'fading') : '';
  return <p role="status" className={style} onAnimationEnd={() => setHidden(true)}>{t(message)}</p>;
}

function TalkButton({ state, media }: { state: PlayerState; media?: MediaSession }) {
  const talking = state.microphone === 'sending';
  const starting = state.microphone === 'starting';
  const releasing = state.microphone === 'releasing';
  const owner = useRef<number | string>();
  const release = (source: number | string) => {
    if (source !== owner.current) return;
    owner.current = undefined;
    media?.stopTalk();
  };
  const requesting = state.microphone === 'requesting';
  if (requesting || state.microphone === 'off') {
    return <button key="enable" type="button" className="primary" disabled={!state.connected || requesting || !!state.microphoneRecovery}
      onKeyDown={event => { if (event.repeat) event.preventDefault(); }}
      onClick={() => void media?.enableMicrophone()}>
      {t(requesting ? '申请麦克风中…' : '开启对讲')}
    </button>;
  }
  return <button key="hold" type="button" className={talking ? 'danger talking' : 'primary'}
    aria-pressed={talking || starting} aria-disabled={releasing} aria-describedby="talk-hint"
    onPointerDown={event => {
      if (event.button !== 0 || talking || starting || releasing) return;
      event.preventDefault();
      event.currentTarget.setPointerCapture(event.pointerId);
      owner.current = event.pointerId;
      void media?.startTalk();
    }}
    onPointerMove={event => {
      if (event.pointerId !== owner.current) return;
      // Pointer capture keeps the button as target even outside its bounds.
      const { left, right, top, bottom } = event.currentTarget.getBoundingClientRect();
      const outside = ({ clientX: x, clientY: y }: PointerEvent) =>
        x < left || x >= right || y < top || y >= bottom;
      if (outside(event.nativeEvent) || event.nativeEvent.getCoalescedEvents?.().some(outside))
        release(event.pointerId);
    }}
    onPointerUp={event => release(event.pointerId)}
    onPointerCancel={event => release(event.pointerId)}
    onLostPointerCapture={event => release(event.pointerId)}
    onKeyDown={event => {
      if (event.key !== ' ' && event.key !== 'Enter') return;
      event.preventDefault();
      if (event.repeat || talking || starting || releasing) return;
      owner.current = event.key;
      void media?.startTalk();
    }}
    onKeyUp={event => release(event.key)}
    onBlur={() => media?.stopTalk()}
    onContextMenu={event => event.preventDefault()}>
    {t(starting ? '请保持按住…' : releasing ? '请稍候，松开后重按' : talking ? '按住中' : '按住说话')}
  </button>;
}

function Player() {
  const language = useSyncExternalStore(subscribeLanguage, () => window.WebI18n?.getLanguage() || 'zh-CN');
  const device = new URLSearchParams(location.search).get('device_id') ?? '';

  const [state, setState] = useState<PlayerState>({ connected: false, connecting: false, microphone: 'off', muted: true, message: '正在连接设备…' });
  const [collapsed, collapse] = useState(true);
  const session = useRef<MediaSession | undefined>(undefined);
  useEffect(() => {
    let alive = true, initialized = false;
    if (!device) { setState(value => ({ ...value, message: '未找到设备，请返回设备列表重新打开' })); return; }
    const owner = sessionToken();
    const loadSDK = async () => { const url = '/static/js/tirtc.es.min.js?v=2.5.0-20'; return await import(/* @vite-ignore */ url) as MediaSDK; };
    const media = new MediaSession(
      device,
      loadSDK,
      (signal) => openWatch<Credential>(device, signal),
      (value) => {
        if (!alive) return;
        if (!initialized && value.epoch !== undefined) {
          initialized = true;
          collapse(value.controls?.effective.default_collapsed ?? true);
        }
        setState(value);
      },
    );
    session.current = media;
    const close = () => media.close();
    const blur = () => { media.holds.clear(); media.stopTalk(); };
    const visibility = () => { if (document.hidden) { media.holds.clear(); media.disableMicrophone(); } };
    const accountChanged = (event: StorageEvent) => {
      if (window.MiniProgramPage.embedded || (event.key !== 'token' && event.key !== null)) return;
      const next = sessionToken();
      if (owner === next) return;
      media.close();
      location.replace(next ? '/devices' : '/login');
    };
    window.addEventListener('storage', accountChanged);
    window.addEventListener('pagehide', close);
    window.addEventListener('blur', blur);
    document.addEventListener('visibilitychange', visibility);
    void media.start();
    return () => {
      alive = false;
      media.close();
      window.removeEventListener('storage', accountChanged);
      window.removeEventListener('pagehide', close);
      window.removeEventListener('blur', blur);
      document.removeEventListener('visibilitychange', visibility);
    };
  }, [device]);
  const title = state.deviceName?.trim() || t('实时查看');
  useEffect(() => { document.title = title; }, [title]);
  const style = presentation(state.profile);
  const embedded = window.MiniProgramPage.embedded;
  const languageControl = window.WebLanguageConfig?.allow_switch && <button onClick={() => window.WebI18n?.setLanguage(language === 'en' ? 'zh-CN' : 'en')}>{language === 'en' ? '简体中文' : 'English'}</button>;
  const content = <main className="player-layout">
    {embedded && languageControl && <div className="player-heading">{languageControl}</div>}
    <div className="player-body"><section className="player-card" aria-label={t('实时查看')}><div className="player-stage">{!state.connected && <div className="player-placeholder" aria-hidden="true">{t(state.connecting ? '正在连接设备…' : '暂无实时画面')}</div>}
    <div className="canvas-box" data-fit={style.fit} style={style.box}>
      <canvas id="canvas" style={style.wasmCanvas}/>
      <canvas id="jpeg422" style={style.nativeCanvas} hidden/>
    </div></div>
    <div className="player-toolbar"><div className="player-connection"><ConnectionStatus state={state}/>{!state.connected && !state.connecting && device && <button onClick={() => void session.current?.start()}>{t('重新连接')}</button>}</div>
    {state.microphoneRecovery && <div className="mic-recovery" role="alert">
      {t(state.microphoneRecovery === 'timeout' ? '麦克风申请已超时。' : '已取消对讲。')}
      {t('请处理麦克风授权弹窗。若开启按钮仍不可用，请返回设备列表重新进入，再点击开启对讲。')}
      <button type="button" onClick={() => window.MiniProgramPage.goBack()}>{t('返回设备列表')}</button>
    </div>}
    {state.microphone !== 'off' && <button className="mic-close" onClick={() => session.current?.disableMicrophone()}>
      {t(state.microphone === 'requesting' ? '取消申请' : '关闭对讲')}
    </button>}
    <div className="player-controls"><TalkButton state={state} media={session.current}/>
    <button type="button" disabled={!state.connected} className={state.muted ? 'sound-toggle' : 'sound-toggle listening'}
      aria-pressed={!state.muted} aria-label={t(state.muted ? '静音中，点击开启声音' : '收听中，点击静音')}
      onPointerDown={event => {
        if (event.pointerType === 'touch' || event.button === 0) session.current?.prepareAudio();
      }}
      onTouchStart={() => session.current?.prepareAudio()}
      onKeyDown={event => {
        if (event.key === ' ' || event.key === 'Enter') session.current?.prepareAudio();
      }}
      onClick={() => session.current?.toggleMute()}>
      <SoundIcon muted={state.muted}/>
      <span>{t(state.muted ? '静音中' : '收听中')}</span>
    </button>
    <button aria-expanded={!collapsed} onClick={()=>{session.current?.holds.clear();collapse(!collapsed)}}>{t(collapsed?'显示按键':'隐藏按键')}</button></div>
    {state.microphone !== 'off' && state.microphone !== 'requesting' &&
      <small id="talk-hint">{t('授权检查已通过。移出即取消。无法确认麦克风是否正常或对方是否听到。')}</small>}
    </div></section>
    {!collapsed && <Panel key={device+'-'+state.epoch} device={device} media={session.current} state={state}/>}
    </div>
    {state.toast && <div role="status" className={'control-toast'+(state.toast.warning?' warning':'')}>{t(state.toast.message)}</div>}
  </main>;
  if (embedded) return content;
  return <><header><button onClick={() => window.MiniProgramPage.goBack()}>‹ {t('返回设备列表')}</button>
    <h1 className="header-title" title={title}>{title}</h1>
    {languageControl}
  </header>{content}</>;
}

if (sessionToken()) createRoot(document.getElementById('root')!).render(<Player/>);
else window.MiniProgramPage.requireLogin();
