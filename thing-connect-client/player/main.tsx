import { Actions, Icon, ConnectionCard, InCallHint, RecoveryNotice, TalkHint, TalkStop, DeviceName } from './player-actions';
import { Panel } from './control-panel';
import { presentation } from './presentation';
import { useEffect, useLayoutEffect, useRef, useState, useSyncExternalStore } from 'react';
import { createRoot } from 'react-dom/client';
import { MediaSession, WatchFatalError, type Credential, type MediaSDK, type PlayerState } from './session';
import { openWatch, sessionToken } from './api';
import { t } from './i18n';
import './player.css';

const subscribeLanguage = (listener: () => void) => window.WebI18n?.onChange(listener) ?? (() => {});

function Player() {
  const language = useSyncExternalStore(subscribeLanguage, () => window.WebI18n?.getLanguage() || 'zh-CN');
  const device = new URLSearchParams(location.search).get('device_id') ?? '';

  const [state, setState] = useState<PlayerState>({ connected: false, connecting: true, microphone: 'off', muted: true, message: '正在连接设备…' });
  const [large, enlarge] = useState(false);
  const stage = useRef<HTMLDivElement>(null);
  const receipt = useRef<HTMLDivElement>(null);
  useLayoutEffect(() => {
    if (receipt.current) receipt.current.scrollTop = 0;
  }, [state.toast]);
  const [drawerEpoch, setDrawerEpoch] = useState<number>();
  const editing = drawerEpoch !== undefined && state.epoch === drawerEpoch;
  const [collapsed, collapse] = useState(true);
  const session = useRef<MediaSession | undefined>(undefined);
  useEffect(() => {
    let alive = true, initialized = false;

    const owner = sessionToken();
    const loadSDK = async () => { const url = '/static/js/tirtc.es.min.js?v=2.5.0-20'; return await import(/* @vite-ignore */ url) as MediaSDK; };
    const media = new MediaSession(
      device,
      loadSDK,
      (signal) => {
        if (owner !== sessionToken()) throw new WatchFatalError('会话已结束');
        return openWatch<Credential>(device, signal);
      },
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
    const close = () => media.close(true);
    const blur = () => { media.holds.clear(); };
    const visibility = () => { if (document.hidden) media.background(); };
    const accountChanged = (event: StorageEvent) => {
      if (window.MiniProgramPage.embedded || (event.key !== 'token' && event.key !== null)) return;
      const next = sessionToken();
      if (owner === next) return;
      media.close(true);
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
      media.close(true);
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
    setFocus(false);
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
    const escape = (event: KeyboardEvent) => {
      if (large && event.key === 'Escape' && !(event.target as Element)?.closest?.('dialog,.control-toast')) restore();
    };
    document.addEventListener('fullscreenchange', changed);
    document.addEventListener('keydown', escape);
    return () => {
      document.removeEventListener('fullscreenchange', changed);
      document.removeEventListener('keydown', escape);
    };
  }, [large]);
  useLayoutEffect(() => {
    if (large && ((!state.connected && !state.connecting) || state.microphoneRecovery)) restore();
  }, [large, state.connected, state.connecting, state.microphoneRecovery]);
  useEffect(() => { session.current?.holds.clear(); }, [language]);
  const title = state.deviceName?.trim() || t('实时查看');
  useEffect(() => { document.title = title; }, [title]);
  const style = presentation(state.profile);
  const embedded = window.MiniProgramPage.embedded;
  const connection = state.reconnecting ? '重连中…' : state.connecting ? '正在连接设备…' : state.connected ? '已连接' : state.fatal ? '连接失败' : '未连接';
  const media = session.current;
  const accepted = useRef(false);
  useEffect(() => { accepted.current = false; }, [state.epoch]);
  const [hud, show] = useState(true);
  const [focus, setFocus] = useState(false);
  const pinned = focus || !state.connected || state.microphone !== 'off';
  useEffect(() => {
    if (!large || pinned) { show(true); return; }
    const timer = setTimeout(() => show(false), 3500);
    return () => clearTimeout(timer);
  }, [large, pinned, hud]);
  const toggle = () => {
    media?.holds.clear();
    collapse(!collapsed);
  };
  const actions = <Actions key={state.epoch} state={state} media={media} large={large}
    accepted={accepted} collapsed={collapsed} toggle={toggle}/>;
  const waiting = state.microphoneRecovery === 'cancelled' || state.microphoneRecovery === 'timeout';
  const floating = waiting && state.connected;
  const recovery = !editing && <RecoveryNotice state={state} media={media} compact={floating}/>;
  const frozen = presentation(state.frozen?.profile);
  const phase = state.connecting ? 'busy' : state.fatal ? 'fatal' : state.connected ? 'live' : 'off';
  return <main className={large ? 'player-layout large' : 'player-layout'} data-phase={phase}>
    {!embedded && !large && <header>
      <button className="back" aria-label={t('返回设备列表')} onClick={() => { media?.close(); window.MiniProgramPage.goBack(); }}>‹</button>
      <div>
        <h1 className="header-title" title={title}>{title}</h1>
        <div className="status" role="status">{t(connection)}</div>
      </div>
      {window.WebLanguageConfig?.allow_switch &&
        <button className="language" onClick={() => window.WebI18n?.setLanguage(language === 'en' ? 'zh-CN' : 'en')}>
          {language === 'en' ? '中' : 'EN'}
        </button>}
    </header>}
    {!floating && recovery}
    <section className="player-body" aria-label={t('实时查看')}>
      <div ref={stage} className="player-stage" style={{ aspectRatio: style.box.aspectRatio }}
        data-hud={!large || hud || pinned}
        onFocusCapture={() => setFocus(true)} onBlurCapture={() => setFocus(false)}
        onClick={e => {
          if (large && !pinned && !(e.target as Element).closest('button,dialog,.control-toast')) show(!hud);
        }}>
        <div className="canvas-box" data-fit={style.fit} style={style.box} data-live={state.connected}>
          <canvas id="canvas" style={style.wasmCanvas}/>
          <canvas id="jpeg422" style={style.nativeCanvas} hidden/>
        </div>
        {state.frozen && <div className="canvas-box frozen" style={frozen.box}>
          <img src={state.frozen.url} alt="" style={state.frozen.native ? frozen.nativeCanvas : frozen.wasmCanvas}/>
        </div>}
        <ConnectionCard state={state} media={media}/>
        <div className="stage-top">
          <span role={large || embedded ? 'status' : undefined} className="connection" data-connected={state.connected}>
            {large && <DeviceName title={title}/>}{large && ' · '}{t(embedded || large ? connection : '实时')}
          </span>
          <TalkStop state={state} media={media}/>
        </div>
        <div className="player-feedback">
          {floating && recovery}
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
          {!state.toast && !floating && <>
            {!state.message && <TalkHint state={state}/>}
            {state.connected && state.message && <div className="audio-error" role="alert">{t(state.message)}</div>}
            {state.connected && state.inCall && !large && <InCallHint key={String(collapsed)}/>}
          </>}
        </div>
        {large && actions}
        <button className="resize" disabled={!state.connected || !!state.microphoneRecovery} aria-label={t(large ? '还原画面' : '放大画面')}
          onClick={toggleFullscreen}>
          <Icon name={large ? 'restore' : 'expand'}/>
        </button>
      </div>
      {!large && <div className="side">
        {actions}
        {collapsed ? <button className="fold" onClick={toggle}>
          <Icon name="grid"/>{t('设备控制')}<span aria-hidden="true">⌄</span>
        </button> : <Panel key={device+'-'+state.epoch} device={device} media={media} state={state}
          editing={editing} edit={open => setDrawerEpoch(open ? state.epoch : undefined)}/>}
      </div>}
    </section>
  </main>;
}

if (sessionToken()) createRoot(document.getElementById('root')!).render(<Player/>);
else window.MiniProgramPage.requireLogin();
