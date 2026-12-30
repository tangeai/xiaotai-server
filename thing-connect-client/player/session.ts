import { createTalkInput, type TalkFactory, type TalkInput } from './talk-input.ts';
import {Holds,type ControlsView,type Action} from './controls.ts';
import { selectVideoOutput } from './mjpeg422.ts';

export class WatchFatalError extends Error {
  constructor(message = '未找到设备，请返回设备列表重新打开') { super(message); }
}
export class WatchPermissionError extends WatchFatalError {
  constructor() { super('当前账号无权查看该设备'); }
}

export interface StreamProfile {
  controls?: { center?: { label?: string } };
  [key: string]: unknown;
}
export interface Credential { player_controls?:ControlsView; in_call?:boolean; token: string; app_id: string; device_name?: string; profiles?: { stream?: StreamProfile } }
type ConnectionState = { state: string };
type MediaEvent = 'audioChannelMessage' | `videoChannelMessage-${number}`;

interface RequestInfo { action: Action; seq: number; holdSeq?: number }
interface PendingControl {
  holdSeq?: number;
  lastAppliedSeq: number;
  requests: Map<string, RequestInfo>;
}
// Firmware may omit receipts altogether. Reserve the start until it settles.
const maxPendingRequests = 32;
const channelBusy = '控制通道繁忙，请稍后重试';
const stopped = '操作已自动停止，请松手后重按';

export interface Connection {
  cmdChannel?: { readyState?: string; bufferedAmount?: number } | null;
  connect(options: { deviceId: string; token: string }): Promise<void>;
  disconnect(): unknown;
  sendCommand?(options: { commandId: number; data: Uint8Array }): Promise<unknown>;
  onCommand?: (command: { commandId: number; data: ArrayBuffer | null }) => void;
  on(event: 'connectionStateChange', callback: (event: ConnectionState) => void): unknown;
  on(event: MediaEvent, callback: (event: MessageEvent<ArrayBuffer>) => void): unknown;
  off(event: 'connectionStateChange', callback: (event: ConnectionState) => void): unknown;
  off(event: MediaEvent, callback: (event: MessageEvent<ArrayBuffer>) => void): unknown;
  subscribeAudio(options: { streamId: number }): unknown;
  unsubscribeAudio(options: { streamId: number }): unknown;
  subscribeVideo(options: { streamId: number }): unknown;
  unsubscribeVideo(options: { streamId: number }): unknown;
}
export interface Output {
  attach(): unknown;
  detach(): unknown;
  takeSnapshot?(): Promise<{ blob: Blob; native?: boolean } | null> | undefined;
}
interface Input extends Output { setOptions(options: { sampleRate: number }): void; start(): Promise<void>; stop(): unknown }
export interface MediaSDK {
  TiRtc: { initialize(options: unknown): void; videoOutputReady(): Promise<void> };
  TiRtcInitOptions(options: { appId: string }): unknown;
  TiRtcConn: new () => Connection;
  TiRtcAudioOutput(options: { connection: Connection; streamId: number }): Output;
  TiRtcVideoOutput(options: { connection: Connection; streamId: number }): Output;
  TiRtcAudioInput: new (options: { connection: Connection; streamId: number }) => Input;
}
export function streamIds(profile?: StreamProfile) {
  const read = (key: string, fallback: number) => { const value = profile?.[key]; return typeof value === 'number' && Number.isInteger(value) && value >= 0 && value <= 15 ? value : fallback; };
  return { upAudio: read('up_audio_streamid', 10), upVideo: read('up_video_streamid', 11), downAudio: read('down_audio_streamid', 14) };
}
function hasUplinkVideo(profile?: StreamProfile) {
  const codecs = profile?.up_video_mt;
  if (Array.isArray(codecs)) return codecs.some(codec => codec !== 'none');
  return codecs !== 'none';
}
const permissionDenied = '麦克风权限被拒绝，请在系统和微信或浏览器设置中允许后重试';

// TiRTC wraps DOMExceptions in Recorder strings, sometimes dropping the name.
function microphoneError(error: unknown) {
  const reason = String(error);
  if (/NotAllowedError|PermissionDenied|拒绝了录音权限|无权录音/i.test(reason))
    return permissionDenied;
  if (/NotSupportedError|不支持|不安全页面|安全环境/i.test(reason))
    return '当前环境不支持录音，请使用新版微信或支持麦克风的 HTTPS 浏览器';
  if (/NotFoundError|NotReadableError|OverconstrainedError|TrackStartError|无可用麦克风|无音频流/i.test(reason))
    return '麦克风不可用，请检查设备是否连接或被占用后重试';
  return '无法开启对讲，请检查麦克风后重试';
}

export interface PlayerState {
  fatal?: boolean;
  reconnecting?: boolean;
  frozen?: { url: string; native?: boolean; profile?: StreamProfile };
  microphoneRecovery?: 'timeout' | 'cancelled' | 'pending' | 'failed';
  microphoneNotice?: string;
  microphone: 'off' | 'starting' | 'releasing' | 'sending';
  offlineLayout?: { config: ControlsView['effective']; showEdit: boolean; deviceCenterLabel?: string };
  controls?:ControlsView; inCall?:boolean; epoch?:number; active?:Record<string,boolean>; toast?:{message:string;warning:boolean}; connected: boolean; connecting: boolean; muted: boolean; message: string; deviceName?: string; profile?: StreamProfile }
interface TalkAttempt {
  connection: Connection;
  input: TalkInput;
  cancelled: boolean;
  interruption?: string;
  timer: ReturnType<typeof setTimeout>;
  release?: Promise<void>;
}
interface Resources { connection: Connection; audio: Output; video?: Output; createInput: () => TalkInput; ids: ReturnType<typeof streamIds>; audioPrepared: boolean; audioSubscribed: boolean; videoSubscribed: boolean; removeListeners?: () => void }
const safely = (action: () => unknown) => { try { Promise.resolve(action()).catch(() => {}); } catch { /* Release the remaining resources even if one SDK operation fails. */ } };

export function isAppleTouchDevice() {
  if (typeof navigator === 'undefined') return false;
  return ['iPad Simulator', 'iPhone Simulator', 'iPod Simulator', 'iPad', 'iPhone', 'iPod'].includes(navigator.platform)
    || (navigator.userAgent.includes('Mac') && typeof document !== 'undefined' && 'ontouchend' in document);
}

// Owns the complete SDK session and its asynchronous lifetime. React owns UI
// state; the SDK owns only media resources and the canvas renderer.
export class MediaSession {
  private generation = 0;
  private resources?: Resources;
  private controller?: AbortController;
  private timeout?: ReturnType<typeof setTimeout>;
  // Keep the page-wide lock through cancellation, late grants and cleanup.
  private talk?: TalkAttempt;
  private denialWatch?: AbortController;

  private state: PlayerState = {
    connected: false,
    connecting: false,
    microphone: 'off',
    muted: true,
    message: '',
  };
  private readonly makeInput: TalkFactory;
  private readonly device: string;
  private readonly loadSDK: () => Promise<MediaSDK>;
  private readonly credentials: (signal: AbortSignal) => Promise<Credential>;
  private readonly changed: (state: PlayerState) => void;
  private readonly shouldPrepareAudio: () => boolean;
  constructor(
    device: string,
    loadSDK: () => Promise<MediaSDK>,
    credentials: (signal: AbortSignal) => Promise<Credential>,
    changed: (state: PlayerState) => void,
    shouldPrepareAudio = isAppleTouchDevice,
    makeInput: TalkFactory = createTalkInput,
    retryDelays: readonly number[] = [1000, 2000, 4000],
  ) {
    this.retryDelays = retryDelays;
    this.makeInput = makeInput;
    this.device = device;
    this.loadSDK = loadSDK;
    this.credentials = credentials;
    this.changed = changed;
    this.shouldPrepareAudio = shouldPrepareAudio;
  }
  readonly holds = new Holds(
    (...args) => this.sendControl(...args),
    (control) => {
      this.emit(this.holds.isHeld(control) ? {} : { active: { ...this.state.active, [control]: false } });
    },
  );
  private sequence = 0;
  private pending = new Map<string, PendingControl>();
  private audioErrorTimer?: ReturnType<typeof setTimeout>;
  private toastTimer?: ReturnType<typeof setTimeout>;
  private readingReceipt = false;

  setReadingReceipt(reading: boolean) {
    this.readingReceipt = reading;
    this.scheduleReceiptDismissal();
    if (reading) this.holds.clear();
  }

  private scheduleReceiptDismissal() {
    clearTimeout(this.toastTimer);
    this.toastTimer = undefined;
    const toast = this.state.toast;
    if (!toast || this.readingReceipt) return;
    const timer = setTimeout(() => {
      if (this.toastTimer !== timer || this.state.toast !== toast) return;
      this.toastTimer = undefined;
      this.emit({ toast: undefined });
    }, toast.message.length > 40 ? 12000 : 2500);
    this.toastTimer = timer;
  }

  private feedback(message: string, warning = true) {
    this.emit({ toast: { message: message.slice(0, 160), warning } });
    this.scheduleReceiptDismissal();
  }

  private sendControl(control: string, action: Action, field: string, value: string, stopPrevious?: () => void) {
    const { connected, connecting, inCall } = this.state;
    const connection = this.resources?.connection;
    const channel = connection?.cmdChannel;
    if (!connected || connecting || inCall || !connection?.sendCommand || (channel && channel.readyState !== 'open')) {
      this.pending.clear();
      this.holds.clear(false);
      if (stopPrevious) this.feedback(channelBusy);
      return;
    }
    if (action === 'hold_start' && control.startsWith('dpad_')) {
      for (const id of this.pending.keys()) if (id.startsWith('dpad_')) this.pending.delete(id);
    }
    const buffered = channel?.bufferedAmount;
    if (typeof buffered === 'number') {
      if (action === 'hold_ping' && buffered > 16 * 1024) return;
      if ((action === 'click' || action === 'hold_start') && buffered > 64 * 1024) {
        this.pending.delete(control);
        stopPrevious?.();
        this.holds.stopControl(control);
        this.feedback(channelBusy);
        return;
      }
    }
    const seq = ++this.sequence, ts = Date.now(), req_id = 'ctl-' + seq + '-' + ts;
    let pending = this.pending.get(control);
    if (action === 'hold_ping') {
      if (pending?.holdSeq === undefined) return;
      if (pending.requests.size >= maxPendingRequests) {
        for (const [id, request] of pending.requests) {
          if (request.action === 'hold_ping') {
            pending.requests.delete(id);
            break;
          }
        }
      }
    } else {
      pending = {
        holdSeq: action === 'hold_start' ? seq : undefined,
        lastAppliedSeq: 0,
        requests: new Map(),
      };
      this.pending.set(control, pending);
    }
    pending.requests.set(req_id, { action, seq, holdSeq: pending.holdSeq });
    const data = new TextEncoder().encode(JSON.stringify({ req_id, control, action, field, value, seq, ts }));
    const failed = () => {
      if (this.resources?.connection !== connection || !this.pending.get(control)?.requests.has(req_id)) return;
      this.pending.delete(control);
      if (action === 'hold_stop') return;
      stopPrevious?.();
      if (action !== 'click') this.holds.stopControl(control);
      this.feedback(stopPrevious ? channelBusy : action === 'click' ? '操作失败' : stopped);
    };
    try {
      // The SDK promise may remain pending on success.
      void connection.sendCommand({ commandId: 0x18004, data }).catch(failed);
    } catch {
      failed();
    }
  }

  private receipt(data: ArrayBuffer) {
    try {
      const { control, req_id, active, message, ok, code } = JSON.parse(new TextDecoder().decode(data));
      const pending = this.pending.get(control);
      if (!pending || typeof req_id !== 'string') return;
      const request = pending.requests.get(req_id);
      if (!request || request.holdSeq !== pending.holdSeq) return;
      pending.requests.delete(req_id);
      // Keep the generation even if all heartbeats have been acknowledged.
      if (pending.holdSeq === undefined) this.pending.delete(control);

      const { action } = request;
      const text = typeof message === 'string' ? message.trim() : '';
      const terminal = code === 4001 || (code == null && /\bhold\s+not\s+active\b/i.test(text));
      if (ok === false && (action === 'hold_start' || action === 'hold_ping')) {
        this.pending.delete(control);
        this.holds.stopControl(control);
        this.feedback(terminal || !text || (action === 'hold_ping' && /[a-z]/i.test(text) && !/\p{Script=Han}/u.test(text))
          ? stopped : text);
        return;
      }
      // A live hold failure is terminal even after a newer successful receipt.
      if (request.seq < pending.lastAppliedSeq) return;
      pending.lastAppliedSeq = request.seq;
      if (action === 'hold_stop' && ok === false && (terminal || !text)) return;
      if (typeof active === 'boolean') this.emit({ active: { ...this.state.active, [control]: active } });
      if (text || typeof ok === 'boolean') this.feedback(text || (ok ? '操作成功' : '操作失败'), ok === false);
    } catch {
      /* Ignore malformed optional device feedback. */
    }
  }
  updateControls(epoch: number, controls: ControlsView) {
    if (this.generation !== epoch || !this.state.controls?.can_edit) return;
    this.holds.clear();
    this.pending.clear();
    this.emit({ controls, active: {} });
  }
  private emit(patch: Partial<PlayerState>) {
    this.state = { ...this.state, ...patch };
    if (patch.microphoneRecovery && this.state.reconnecting) {
      this.close();
      return;
    }
    this.changed(this.state);
  }
  private readonly retryDelays: readonly number[];
  private retryTimer?: ReturnType<typeof setTimeout>;
  private retries = 0;
  // A freeze spans multiple transport generations, but never a manual restart.
  private freezeGeneration = 0;

  private clearFrame() {
    this.freezeGeneration++;
    if (this.state.frozen) URL.revokeObjectURL(this.state.frozen.url);
  }

  private async freeze(video: Output) {
    const generation = ++this.freezeGeneration;
    const profile = this.state.profile;
    try {
      const frame = await video.takeSnapshot?.();
      if (!frame?.blob.size || generation !== this.freezeGeneration || !this.state.reconnecting) return;
      this.emit({ frozen: { url: URL.createObjectURL(frame.blob), native: frame.native, profile } });
    } catch { /* A dark stage is safe when the renderer has no readable frame. */ }
  }

  background() {
    if (this.state.reconnecting) this.close();
    else {
      this.holds.clear();
      this.disableMicrophone();
    }
  }

  private interrupted(message = '连接已结束，请重新连接', fatal = false) {
    const { connected, reconnecting, microphoneRecovery } = this.state;
    const delay = this.retryDelays[this.retries];
    if ((!connected && !reconnecting) || fatal || globalThis.document?.hidden ||
        microphoneRecovery || delay === undefined || this.retries >= 3) {
      this.close();
      this.emit({ message, fatal });
      return;
    }
    this.disableMicrophone();
    if (this.state.microphoneRecovery) return this.close();
    if (connected && this.resources?.video) void this.freeze(this.resources.video);
    this.teardown(true);
    const generation = this.generation;
    this.retryTimer = setTimeout(() => {
      if (generation !== this.generation) return;
      if (globalThis.document?.hidden || this.state.microphoneRecovery) return this.close();
      this.retries++;
      void this.connect();
    }, delay);
  }

  async start() {
    if (this.state.connecting && !this.state.reconnecting) return;
    this.close(true);
    if (!this.device) return this.emit({ fatal: true, message: new WatchFatalError().message });
    this.emit({ connecting: true, fatal: false, message: '正在连接设备…' });
    await this.connect();
  }

  private async connect() {
    const generation = this.generation;
    const controller = (this.controller = new AbortController());
    this.timeout = setTimeout(() => {
      if (generation !== this.generation) return;
      const subscribed = this.resources?.videoSubscribed || this.resources?.audioSubscribed;
      const message = subscribed
        ? '未收到实时媒体，请检查设备是否允许网页查看后重试'
        : '连接超时，请检查设备和手机网络后重试';
      this.interrupted(message);
    }, 20000);
    let connection: Connection | undefined;
    const allocated: Output[] = [];
    let owned = false;
    try {
      const [sdk, credential] = await Promise.all([this.loadSDK(), this.credentials(controller.signal)]);
      if (generation !== this.generation) return;
      const profile = credential.profiles?.stream;
      const hasVideo = hasUplinkVideo(profile);
      const layout = {
        epoch: generation,
        offlineLayout: undefined,
        controls: credential.player_controls,
        inCall: credential.in_call,
        profile,
        deviceName: credential.device_name,
      };
      // Preserve the disabled layout and frozen frame geometry until new media arrives.
      if (!this.state.reconnecting) this.emit(layout);
      sdk.TiRtc.initialize(sdk.TiRtcInitOptions({ appId: credential.app_id }));
      if (hasVideo) await sdk.TiRtc.videoOutputReady();
      else safely(() => sdk.TiRtc.videoOutputReady());
      if (generation !== this.generation) return;
      const ids = streamIds(profile);
      connection = new sdk.TiRtcConn();
      const audio = sdk.TiRtcAudioOutput({ connection, streamId: ids.upAudio });
      allocated.push(audio);
      const video = hasVideo ? sdk.TiRtcVideoOutput({ connection, streamId: ids.upVideo }) : undefined;
      if (video) allocated.push(video);
      const deviceConnection = connection;
      const makeInput = this.makeInput;
      const resources: Resources = {
        connection,
        audio,
        video,
        createInput: () => makeInput(sdk, deviceConnection, ids.downAudio),
        ids,
        audioPrepared: false,
        audioSubscribed: false,
        videoSubscribed: false,
      };
      this.resources = resources;
      owned = true;
      // A TiRTC transport can open even when the device refuses viewing.
      const mediaEvent: MediaEvent = video ? `videoChannelMessage-${ids.upVideo}` : 'audioChannelMessage';
      const onMedia = ({ data }: MessageEvent<ArrayBuffer>) => {
        if (generation !== this.generation || data.byteLength <= 12) return;
        if (
          video
            ? !resources.videoSubscribed
            : !resources.audioSubscribed || new Uint8Array(data)[0] !== ids.upAudio
        )
          return;
        resources.connection.off(mediaEvent, onMedia);
        if (video) resources.video = selectVideoOutput(video, resources.connection, ids.upVideo, data);
        clearTimeout(this.timeout);
        this.retries = 0;
        this.clearFrame();
        this.emit({
          ...layout, frozen: undefined, reconnecting: false,
          connected: true, connecting: false, message: '', microphoneNotice: undefined,
        });
      };
      const onState = ({ state }: ConnectionState) => {
        if (generation === this.generation && ['disconnected', 'failed', 'closed'].includes(state))
          this.interrupted();
      };
      resources.removeListeners = () => {
        resources.connection.off(mediaEvent, onMedia);
        resources.connection.off('connectionStateChange', onState);
      };
      connection.on(mediaEvent, onMedia);
      connection.on('connectionStateChange', onState);
      await connection.connect({ deviceId: this.device, token: credential.token });
      if (generation !== this.generation) {
        safely(() => connection?.disconnect());
        return;
      }
      connection.onCommand = ({ commandId, data }) => {
        if (generation === this.generation && commandId === 0x18005 && data) this.receipt(data);
      };
      if (video) {
        await video.attach();
        if (generation !== this.generation) {
          safely(() => video.detach());
          return;
        }
        resources.videoSubscribed = true;
        connection.subscribeVideo({ streamId: ids.upVideo });
        if (generation !== this.generation) return;
      }
      if (!this.state.muted) {
        audio.attach();
        resources.audioPrepared = true;
      }
      if (!video || !this.state.muted) {
        resources.audioSubscribed = true;
        connection.subscribeAudio({ streamId: ids.upAudio });
      }
    } catch (error) {
      if (!owned) {
        for (const output of allocated) safely(() => output.detach());
        if (connection) safely(() => connection?.disconnect());
      }
      if (generation !== this.generation) {
        if (connection) safely(() => connection?.disconnect());
        return;
      }
      if (error instanceof WatchFatalError) this.interrupted(error.message, true);
      else this.interrupted('暂时无法连接，请确认设备在线后重试');
    }
  }
  cancelConsent() {
    this.emit({ microphoneNotice: '已取消对讲。' });
  }
  prepareAudio() {
    const r = this.resources;
    if (!r || !this.state.connected || !this.state.muted || r.audioPrepared || !this.shouldPrepareAudio()) return;
    // Install the SDK's capture listeners before touchend. Detach in this
    // same turn because audio-only devices already have a subscription.
    try {
      r.audio.attach();
      r.audioPrepared = true;
    } catch {
      // The normal click can retry and report a persistent failure.
    } finally {
      safely(() => r.audio.detach());
    }
  }
  toggleMute() {
    const muted = !this.state.muted,
      r = this.resources;
    if (!r || !this.state.connected) return;
    try {
      if (muted) {
        if (r.audioSubscribed && r.video) {
          r.connection.unsubscribeAudio({ streamId: r.ids.upAudio });
          r.audioSubscribed = false;
        }
        r.audio.detach();
      } else {
        r.audio.attach();
        if (!r.audioSubscribed) {
          r.connection.subscribeAudio({ streamId: r.ids.upAudio });
          r.audioSubscribed = true;
        }
        r.audioPrepared = true;
      }
    } catch {
      if (!muted) safely(() => r.audio.detach());
      if (this.resources === r) {
        clearTimeout(this.audioErrorTimer);
        this.emit({ message: '声音暂不可用，请重试' });
        this.audioErrorTimer = setTimeout(() => {
          if (this.resources === r) this.emit({ message: '' });
        }, 4000);
      }
      return;
    }
    if (this.resources === r) this.emit({ muted, message: '' });
  }
  // Observe only a settled denial. Permission changes never settle a release.
  private async watchDenial() {
    if (this.state.microphoneNotice !== permissionDenied || !this.state.connected) return;
    const owner = this.resources;
    const watch = this.denialWatch = new AbortController();
    const current = () => !watch.signal.aborted && this.denialWatch === watch && this.resources === owner;
    try {
      const status = await navigator.permissions.query({ name: 'microphone' as PermissionName });
      if (!current()) return;
      const check = () => {
        if (!current() || status.state !== 'granted') return;
        watch.abort();
        if (!this.talk && this.state.microphoneNotice === permissionDenied)
          this.emit({ microphoneNotice: undefined });
      };
      status.addEventListener('change', check, { signal: watch.signal });
      check();
    } catch {
      // Without an observable grant, keep the actionable permission notice.
    }
  }
  async enableMicrophone() {
    if (!this.resources || !this.state.connected || this.talk || globalThis.document?.hidden) return;
    this.denialWatch?.abort();
    let input: TalkInput;
    try {
      input = this.resources.createInput();
    } catch (error) {
      this.emit({ microphoneNotice: microphoneError(error) });
      void this.watchDenial();
      return;
    }
    const attempt: TalkAttempt = {
      connection: this.resources.connection, input, cancelled: false, timer: setTimeout(() => this.disableMicrophone('timeout'), 30_000),
    };
    this.talk = attempt;
    this.emit({ microphone: 'starting', microphoneNotice: undefined });
    let failure: string | undefined;
    try {
      await input.start(reason => {
        if (this.talk === attempt && !attempt.cancelled) this.disableMicrophone(reason ?? 'lost');
      });
      const current = () => this.talk === attempt && !attempt.cancelled &&
        this.state.connected && !globalThis.document?.hidden;
      if (current()) await input.attach();
      // Local enablement only. Neither completion is a delivery receipt.
      if (current()) {
        clearTimeout(attempt.timer);
        this.emit({ microphone: 'sending' });
        return;
      }
    } catch (error) {
      if (!attempt.cancelled) failure = microphoneError(error);
    }
    // A late open can allocate a new track after the first release request.
    await this.finishTalk(attempt, failure);
  }
  private async releaseInput(attempt: TalkAttempt, retryStop: boolean) {
    const watchdog = setTimeout(() => {
      if (this.talk === attempt && this.state.microphoneRecovery !== 'failed')
        this.emit({ microphoneRecovery: 'pending' });
    }, 5000);
    try {
      await attempt.input.release(() => {
        // A late release belongs only to the connection that opened the input.
        if (this.talk === attempt) this.emit({ microphoneRecovery: 'failed' });
        if (this.resources?.connection === attempt.connection) this.close();
      }, retryStop, () => {
        if (this.talk === attempt) this.emit({ microphoneRecovery: 'failed' });
      });
    } catch (error) {
      if (this.talk === attempt) this.emit({ microphoneRecovery: 'failed' });
      throw error;
    } finally {
      clearTimeout(watchdog);
    }
  }
  private async finishTalk(attempt: TalkAttempt, failure?: string) {
    clearTimeout(attempt.timer);
    attempt.cancelled = true;
    this.emit({ microphone: 'releasing' });
    try {
      if (attempt.release) {
        // Startup cancellation owns two serial passes. The first may have
        // closed before acquisition. The second also serves as its only retry.
        let failed = false;
        try { await attempt.release; } catch { failed = true; }
        await this.releaseInput(attempt, false);
        if (failed) return;
      } else {
        await this.releaseInput(attempt, true);
      }
    } catch {
      // Retain the attempt and interlock even across disconnect and retry.
      return;
    }
    if (this.talk !== attempt) return;
    this.talk = undefined;
    // Cleanup owns the page-wide interlock, but only the originating
    // connection can publish or clear its microphone notice.
    const current = this.resources?.connection === attempt.connection;
    this.emit({
      microphone: 'off', microphoneRecovery: undefined,
      ...(current ? { microphoneNotice: attempt.interruption ?? failure } : {}),
    });
    if (current) void this.watchDenial();
  }
  disableMicrophone(reason: 'timeout' | 'cancelled' | 'lost' | 'permission' = 'cancelled') {
    const attempt = this.talk;
    if (!attempt || attempt.cancelled) return;
    const failure = reason === 'permission' ? permissionDenied :
      reason === 'lost' ? '对讲中断，请检查麦克风后重试' : undefined;
    attempt.interruption = failure;
    if (this.state.microphone === 'starting') {
      clearTimeout(attempt.timer);
      attempt.cancelled = true;
      this.emit({ microphone: 'releasing', microphoneRecovery: reason === 'timeout' ? reason : 'cancelled', microphoneNotice: failure });
      attempt.release = this.releaseInput(attempt, false);
      void attempt.release.catch(() => {});
      return;
    }
    return this.finishTalk(attempt, failure);
  }
  private pendingDisconnects = new Map<Connection, ReturnType<typeof setTimeout>>();

  close(immediate = false) {
    if (immediate) {
      for (const [connection, timer] of this.pendingDisconnects) {
        clearTimeout(timer);
        safely(() => connection.disconnect());
      }
      this.pendingDisconnects.clear();
    }
    this.retries = 0;
    this.clearFrame();
    this.teardown(false, immediate);
  }
  private teardown(reconnecting: boolean, immediate = false) {
    clearTimeout(this.retryTimer);
    clearTimeout(this.audioErrorTimer);
    this.denialWatch?.abort();
    const hadActiveHolds = this.holds.hasActive();
    this.holds.clear();
    this.pending.clear();
    clearTimeout(this.toastTimer);
    this.toastTimer = undefined;
    this.readingReceipt = false;
    this.generation++;
    clearTimeout(this.timeout);
    this.controller?.abort();
    this.controller = undefined;
    this.disableMicrophone();
    const r = this.resources;
    this.resources = undefined;
    if (r) {
      r.connection.onCommand = undefined;
      r.removeListeners?.();
      if (r.videoSubscribed) safely(() => r.connection.unsubscribeVideo({ streamId: r.ids.upVideo }));
      if (r.audioSubscribed) safely(() => r.connection.unsubscribeAudio({ streamId: r.ids.upAudio }));
      safely(() => r.audio.detach());
      safely(() => r.video?.detach());
      const disconnect = () => safely(() => r.connection.disconnect());
      if (hadActiveHolds && !reconnecting && !immediate) {
        this.pendingDisconnects.set(r.connection, setTimeout(() => {
          this.pendingDisconnects.delete(r.connection);
          disconnect();
        }, 40));
      } else disconnect();
    }
    this.emit({
      epoch: undefined,
      offlineLayout: this.state.controls ? {
        config: this.state.controls.effective,
        showEdit: this.state.controls.can_edit,
        deviceCenterLabel: this.state.controls.device_default?.center.label,
      } : this.state.offlineLayout,
      controls: undefined,
      active: {},
      toast: undefined,
      connected: false,
      muted: true,
      inCall: false,
      connecting: reconnecting,
      reconnecting,
      frozen: reconnecting ? this.state.frozen : undefined,
      message: reconnecting ? '网络波动，正在重连…' : '连接已结束，请重新连接',
    });
  }
}
