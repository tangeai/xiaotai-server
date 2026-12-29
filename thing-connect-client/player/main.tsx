import { Actions, Icon, Notices, TalkHint, TalkStop } from './player-actions';
import { Panel } from './control-panel';
import { presentation } from './presentation';
import { useEffect, useLayoutEffect, useRef, useState, useSyncExternalStore } from 'react';
import { createRoot } from 'react-dom/client';
import { MediaSession, type Credential, type MediaSDK, type PlayerState } from './session';
import { openWatch, sessionToken } from './api';
import { t } from './i18n';
import './player.css';

const subscribeLanguage = (listener: () => void) => window.WebI18n?.onChange(listener) ?? (() => {});

function Player() {
  const language = useSyncExternalStore(subscribeLanguage, () => window.WebI18n?.getLanguage() || 'zh-CN');
  const device = new URLSearchParams(location.search).get('device_id') ?? '';

  const [state, setState] = useState<PlayerState>({ connected: false, connecting: false, microphone: 'off', muted: true, message: '正在连接设备…' });
  const [large, enlarge] = useState(false);
  const stage = useRef<HTMLDivElement>(null);
  const receipt = useRef<HTMLDivElement>(null);
  useLayoutEffect(() => {
    if (receipt.current) receipt.current.scrollTop = 0;
  }, [state.toast]);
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
    const blur = () => { media.holds.clear(); };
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
    window.addEventListener('beforeunload', close);
    window.addEventListener('blur', blur);
    document.addEventListener('visibilitychange', visibility);
    void media.start();
    return () => {
      alive = false;
      media.close();
      window.removeEventListener('storage', accountChanged);
      window.removeEventListener('pagehide', close);
      window.removeEventListener('beforeunload', close);
      window.removeEventListener('blur', blur);
      document.removeEventListener('visibilitychange', visibility);
    };
  }, [device]);
  function restore() {
    enlarge(false);
    if (stage.current && document.fullscreenElement === stage.current)
      void document.exitFullscreen().catch(() => {});
  }
  function toggleFullscreen() {
    session.current?.holds.clear();
    if (large) return restore();
    // Keep the viewport fallback active if an embedded browser denies the API.
    enlarge(true);
    const video = stage.current;
    if (video && document.fullscreenEnabled && video.requestFullscreen) {
      try { void video.requestFullscreen().catch(() => {}); } catch { /* Page fullscreen. */ }
    }
  }
  useEffect(() => {
    const changed = () => {
      if (!document.fullscreenElement) enlarge(false);
      else if (!large && document.fullscreenElement === stage.current) restore();
    };
    const escape = (event: KeyboardEvent) => { if (large && event.key === 'Escape') restore(); };
    document.addEventListener('fullscreenchange', changed);
    document.addEventListener('keydown', escape);
    return () => {
      document.removeEventListener('fullscreenchange', changed);
      document.removeEventListener('keydown', escape);
    };
  }, [large]);
  useEffect(() => {
    if (large && (!state.connected || state.microphoneRecovery)) restore();
  }, [large, state.connected, state.microphoneRecovery]);
  const title = state.deviceName?.trim() || t('实时查看');
  useEffect(() => { document.title = title; }, [title]);
  const style = presentation(state.profile);
  const embedded = window.MiniProgramPage.embedded;
  const connection = state.connecting ? '正在连接设备…' : state.connected ? '已连接' : '未连接';
  const media = session.current;
  const notices = <Notices state={state} media={media} device={device}/>;
  const showBeforePanel = !!state.microphoneRecovery;
  return <main className={large ? 'player-layout large' : 'player-layout'}>
    {!embedded && <header>
      <button aria-label={t('返回设备列表')} onClick={() => window.MiniProgramPage.goBack()}>{t('返回')}</button>
      <h1 className="header-title" title={title}>{title}</h1>
    </header>}
    <section className="player-body" aria-label={t('实时查看')}>
      <div ref={stage} className="player-stage" style={{ aspectRatio: style.box.aspectRatio }}>
        {!state.connected && <div className="player-placeholder">{t('暂无实时画面')}</div>}
        <div className="canvas-box" data-fit={style.fit} style={style.box}>
          <canvas id="canvas" style={style.wasmCanvas}/>
          <canvas id="jpeg422" style={style.nativeCanvas} hidden/>
        </div>
        <span role="status" className="connection" data-connected={state.connected}>{t(connection)}</span>
        <TalkStop state={state} media={media}/>
        {!embedded && window.WebLanguageConfig?.allow_switch &&
          <button className="language" onClick={() => window.WebI18n?.setLanguage(language === 'en' ? 'zh-CN' : 'en')}>
            <Icon name="globe"/>{language === 'en' ? '简体中文' : 'English'}
          </button>}
        <div className="player-feedback">
          {state.toast && <div ref={receipt} role="status" tabIndex={0}
            onKeyDown={event => {
              if (event.key === 'Escape' && event.target instanceof HTMLElement) event.target.blur();
            }}
            onClick={event => { if (event.detail) event.currentTarget.blur(); }}
            onFocusCapture={() => media?.setReadingReceipt(true)}
            onBlurCapture={event => {
              if (!event.currentTarget.contains(event.relatedTarget)) media?.setReadingReceipt(false);
            }}
            className={'control-toast'+(state.toast.warning?' warning':'')}>
            <span>{t(state.toast.message)}</span>
          </div>}
          <TalkHint state={state}/>
        </div>
        <button className="resize" aria-label={t(large ? '还原画面' : '放大画面')}
          onClick={toggleFullscreen}>
          <Icon name={large ? 'restore' : 'expand'}/>
        </button>
      </div>
      <Actions key={state.epoch} state={state} media={media} collapsed={collapsed} toggle={() => {
        media?.holds.clear();
        collapse(!collapsed);
      }}/>
      {showBeforePanel && notices}
      {!large && !collapsed && <Panel key={device+'-'+state.epoch} device={device} media={media} state={state}/>}
      {!showBeforePanel && notices}
    </section>
  </main>;
}

if (sessionToken()) createRoot(document.getElementById('root')!).render(<Player/>);
else window.MiniProgramPage.requireLogin();
