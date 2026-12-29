import { createTalkInput, type TalkFactory, type TalkInput } from './talk-input.ts';
import {Holds,type ControlsView,type Action} from './controls.ts';
import { selectVideoOutput } from './mjpeg422.ts';

export class WatchPermissionError extends Error {}

export interface StreamProfile {
  controls?: { center?: { label?: string } };
  [key: string]: unknown;
}
export interface Credential { player_controls?:ControlsView; in_call?:boolean; token: string; app_id: string; device_name?: string; profiles?: { stream?: StreamProfile } }
type ConnectionState = { state: string };
type MediaEvent = 'audioChannelMessage' | `videoChannelMessage-${number}`;

export interface Connection {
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
export interface Output { attach(): unknown; detach(): unknown }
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
  ) {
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
      if (control.startsWith('dpad_')) this.emit({});
    },
  );
  private sequence = 0;
  private latest = new Map<string, string>();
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

  private sendControl(control: string, action: Action, field: string, value: string) {
    const { connected, connecting, inCall } = this.state;
    const connection = this.resources?.connection;
    if (!connected || connecting || inCall || !connection?.sendCommand) {
      this.holds.clear(false);
      return;
    }
    const seq = ++this.sequence,
      ts = Date.now(),
      req_id = 'ctl-' + seq + '-' + ts;
    this.latest.set(control, req_id);
    const data = new TextEncoder().encode(JSON.stringify({ req_id, control, action, field, value, seq, ts }));
    const failed = () => {
      if (this.resources?.connection === connection) this.holds.clear();
    };
    try {
      void connection.sendCommand({ commandId: 0x18004, data }).catch(failed);
    } catch {
      failed();
    }
  }
  private receipt(data: ArrayBuffer) {
    try {
      const { control, req_id, active, message, ok } = JSON.parse(new TextDecoder().decode(data));
      if (typeof req_id !== 'string' || this.latest.get(control) !== req_id) return;
      this.latest.delete(control);
      if (typeof active === 'boolean') this.emit({ active: { ...this.state.active, [control]: active } });
      if ((typeof message === 'string' && message) || typeof ok === 'boolean') {
        this.emit({
          toast: {
            message:
              typeof message === 'string' && message ? message.slice(0, 160) : ok ? '操作成功' : '操作失败',
            warning: ok === false,
          },
        });
        this.scheduleReceiptDismissal();
      }
    } catch {
      /* Ignore malformed optional device feedback. */
    }
  }
  updateControls(epoch: number, controls: ControlsView) {
    if (this.generation !== epoch || !this.state.controls?.can_edit) return;
    this.holds.clear();
    this.latest.clear();
    this.emit({ controls, active: {} });
  }
  private emit(patch: Partial<PlayerState>) {
    this.state = { ...this.state, ...patch };
    this.changed(this.state);
  }
  async start() {
    if (this.state.connecting) return;
    this.close();
    const generation = this.generation;
    const controller = (this.controller = new AbortController());
    this.emit({ connecting: true, message: '正在连接设备…' });
    this.timeout = setTimeout(() => {
      if (generation !== this.generation) return;
      const subscribed = this.resources?.videoSubscribed || this.resources?.audioSubscribed;
      const message = subscribed
        ? '未收到实时媒体，请检查设备是否允许网页查看后重试'
        : '连接超时，请检查设备和手机网络后重试';
      this.close();
      this.emit({ message });
    }, 20000);
    let connection: Connection | undefined;
    const allocated: Output[] = [];
    let owned = false;
    try {
      const [sdk, credential] = await Promise.all([this.loadSDK(), this.credentials(controller.signal)]);
      if (generation !== this.generation) return;
      const profile = credential.profiles?.stream;
      const hasVideo = hasUplinkVideo(profile);
      this.emit({
        epoch: generation,
        offlineLayout: undefined,
        controls: credential.player_controls,
        inCall: credential.in_call,
        profile,
        deviceName: credential.device_name,
      });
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
        this.emit({ connected: true, connecting: false, message: '', microphoneNotice: undefined });
      };
      const onState = ({ state }: ConnectionState) => {
        if (generation === this.generation && ['disconnected', 'failed', 'closed'].includes(state))
          this.close();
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
      this.close();
      this.emit({
        message:
          error instanceof WatchPermissionError
            ? '当前账号无权查看该设备'
            : '暂时无法连接，请确认设备在线后重试',
      });
    }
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
      if (this.resources === r) this.emit({ message: '声音暂不可用，请重试' });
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
  close() {
    this.denialWatch?.abort();
    this.holds.clear();
    this.latest.clear();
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
      safely(() => r.connection.disconnect());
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
      connecting: false,
      message: '连接已结束，请重新连接',
    });
  }
}
