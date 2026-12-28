import {Holds,type ControlsView,type Action} from './controls.ts';
import { selectVideoOutput } from './mjpeg422.ts';

export class WatchPermissionError extends Error {}

export interface StreamProfile { [key: string]: unknown }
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
async function checkPermission() {
  if (!navigator.mediaDevices?.getUserMedia) throw new Error('NotSupportedError');
  const stream = await navigator.mediaDevices.getUserMedia({ audio: true });
  const tracks = stream.getTracks();
  const available = tracks.some(track => track.kind === 'audio' && track.readyState === 'live');
  for (const track of tracks) safely(() => track.stop());
  if (!available || tracks.some(track => track.readyState !== 'ended')) throw new Error('NotReadableError');
}

// TiRTC wraps DOMExceptions in Recorder strings, sometimes dropping the name.
function microphoneError(error: unknown) {
  const reason = String(error);
  if (/NotAllowedError|PermissionDenied|拒绝了录音权限|无权录音/i.test(reason))
    return '麦克风权限被拒绝，请在系统和微信或浏览器设置中允许后重试';
  if (/NotSupportedError|不支持|不安全页面|安全环境/i.test(reason))
    return '当前环境不支持录音，请使用新版微信或支持麦克风的 HTTPS 浏览器';
  if (/NotFoundError|NotReadableError|OverconstrainedError|TrackStartError|无可用麦克风|无音频流/i.test(reason))
    return '麦克风不可用，请检查设备是否连接或被占用后重试';
  return '无法开启对讲，请检查麦克风后重试';
}

export interface PlayerState {
  microphoneRecovery?: 'timeout' | 'cancelled';
  microphone: 'off' | 'requesting' | 'ready' | 'starting' | 'releasing' | 'sending'; controls?:ControlsView; inCall?:boolean; epoch?:number; active?:Record<string,boolean>; toast?:{message:string;warning:boolean}; connected: boolean; connecting: boolean; muted: boolean; message: string; deviceName?: string; profile?: StreamProfile }
interface Resources { connection: Connection; audio: Output; video?: Output; createInput: () => Input; ids: ReturnType<typeof streamIds>; audioPrepared: boolean; audioSubscribed: boolean; videoSubscribed: boolean; removeListeners?: () => void }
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
  private input?: Input;
  // Recorder shares one stream per page. Never overlap opens, even on reconnect.
  private finishWait?: () => void;

  private state: PlayerState = {
    connected: false,
    connecting: false,
    microphone: 'off',
    muted: true,
    message: '',
  };
  private readonly probe: () => Promise<void>;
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
    probe = checkPermission,
  ) {
    this.probe = probe;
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
  private sendControl(control: string, action: Action, field: string, value: string) {
    const { connected, connecting, microphone, inCall } = this.state;
    const connection = this.resources?.connection;
    if (!connected || connecting || microphone === 'starting' || microphone === 'sending' || inCall || !connection?.sendCommand) {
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
        clearTimeout(this.toastTimer);
        this.emit({
          toast: {
            message:
              typeof message === 'string' && message ? message.slice(0, 160) : ok ? '操作成功' : '操作失败',
            warning: ok === false,
          },
        });
        this.toastTimer = setTimeout(() => this.emit({ toast: undefined }), 2500);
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
      const resources: Resources = {
        connection,
        audio,
        video,
        createInput: () => new sdk.TiRtcAudioInput({ connection: deviceConnection, streamId: ids.downAudio }),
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
        this.emit({ connected: true, connecting: false, message: '' });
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
  enableMicrophone() {
    if (!this.resources || !this.state.connected || this.state.microphone !== 'off' ||
        this.finishWait || globalThis.document?.hidden) return;
    return this.openMicrophone('requesting');
  }
  startTalk() {
    if (!this.resources || !this.state.connected || this.state.microphone !== 'ready' ||
        this.finishWait || globalThis.document?.hidden) return;
    return this.openMicrophone('starting');
  }
  private openMicrophone(phase: 'requesting' | 'starting') {
    this.holds.clear();
    this.emit({ microphone: phase, message: '' });
    // The deadline ends the UI wait only. A pending browser prompt cannot
    // be revoked by stop(), and Recorder shares its stream across inputs.
    const wait = new Promise<void>(resolve => {
      const timer = setTimeout(() => this.disableMicrophone('timeout'), 30_000);
      this.finishWait = () => {
        clearTimeout(timer);
        resolve();
      };
    });
    void this.acquire(phase);
    return wait;
  }
  private async acquire(phase: 'requesting' | 'starting') {
    let input: Input | undefined;
    try {
      if (phase === 'requesting') {
        await this.probe();
      } else {
        input = this.input = this.resources!.createInput();
        input.setOptions({ sampleRate: 8000 });
        await input.start();
      }
      // No other attempt may start until finally. Any transition away
      // from this phase (including a reconnect) invalidates this gesture.
      if (this.state.microphone !== phase || globalThis.document?.hidden) {
        safely(() => input?.stop());
        if (this.state.microphone === phase) this.disableMicrophone();
        return;
      }
      if (input) {
        this.emit({ microphone: 'sending' });
        void this.send(input);
      } else {
        this.emit({ microphone: 'ready' });
      }
    } catch (error) {
      if (this.state.microphone === phase) {
        this.releaseInput();
        this.emit({ microphone: 'off', message: microphoneError(error) });
      } else safely(() => input?.stop());
    } finally {
      this.finishWait?.();
      this.finishWait = undefined;
      if (this.state.microphone === 'releasing') this.emit({ microphone: 'ready' });
      if (this.state.microphoneRecovery) this.emit({ microphoneRecovery: undefined });
    }
  }
  private async send(input: Input) {
    try {
      await input.attach();
      if (this.input !== input) safely(() => input.detach());
    } catch (error) {
      if (this.input === input) {
        this.disableMicrophone();
        this.emit({ message: microphoneError(error) });
      }
    }
  }
  private releaseInput() {
    const input = this.input;
    this.input = undefined;
    if (input) {
      safely(() => input.detach());
      safely(() => input.stop());
    }
  }
  stopTalk() {
    const phase = this.state.microphone;
    if (phase !== 'sending' && phase !== 'starting') return;
    this.releaseInput();
    this.emit({ microphone: phase === 'starting' ? 'releasing' : 'ready' });
  }
  disableMicrophone(reason: 'timeout' | 'cancelled' = 'cancelled') {
    this.releaseInput();
    if (this.state.microphone !== 'off') {
      this.finishWait?.();
      this.emit({ microphone: 'off', microphoneRecovery: this.finishWait ? reason : undefined });
    }
  }
  close() {
    this.holds.clear();
    this.latest.clear();
    clearTimeout(this.toastTimer);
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
      controls: undefined,
      active: {},
      toast: undefined,
      connected: false,
      connecting: false,
      microphone: 'off',
      message: '连接已结束，请重新连接',
    });
  }
}
