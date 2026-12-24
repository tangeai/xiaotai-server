import {Holds,type ControlsView,type Action} from './controls.ts';
import { selectVideoOutput } from './mjpeg422.ts';

export class WatchPermissionError extends Error {}

export interface StreamProfile { [key: string]: unknown }
export interface Credential { player_controls?:ControlsView; in_call?:boolean; token: string; app_id: string; device_name?: string; watch_grant?: string; profiles?: { stream?: StreamProfile } }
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
export interface PlayerState { controls?:ControlsView; inCall?:boolean; epoch?:number; active?:Record<string,boolean>; toast?:{message:string;warning:boolean}; connected: boolean; connecting: boolean; talking: boolean; muted: boolean; message: string; deviceName?: string; profile?: StreamProfile }
interface Resources { connection: Connection; audio: Output; video?: Output; input: Input; ids: ReturnType<typeof streamIds>; audioSubscribed: boolean; videoSubscribed: boolean; removeListeners?: () => void }
const safely = (action: () => unknown) => { try { Promise.resolve(action()).catch(() => {}); } catch { /* Release the remaining resources even if one SDK operation fails. */ } };

function waitForWatchAdmission(connection: Connection, grant: string, signal: AbortSignal) {
  const send = connection.sendCommand?.bind(connection);
  if (!send) throw new Error('当前播放器无法建立受保护的连接');
  return new Promise<void>((resolve, reject) => {
    const previous = connection.onCommand;
    let waiting = true;
    const clear = () => {
      if (!waiting) return;
      waiting = false;
      signal.removeEventListener('abort', cancel);
      connection.onCommand = previous;
    };
    const cancel = () => { clear(); reject(new Error('连接已取消')); };
    connection.onCommand = command => {
      if (command.commandId !== 0x18001) {
        previous?.call(connection, command);
        return;
      }
      clear();
      try {
        const response = command.data && JSON.parse(new TextDecoder().decode(command.data));
        if (response?.ok === true) resolve();
        else reject(new WatchPermissionError('设备拒绝了观看权限'));
      } catch (error) { reject(error); }
    };
    signal.addEventListener('abort', cancel, { once: true });
    if (signal.aborted) { cancel(); return; }
    void send({ commandId: 0x18000, data: new TextEncoder().encode(JSON.stringify({ watch_grant: grant })) })
      .catch(error => { clear(); reject(error); });
  });
}

// Owns the complete SDK session and its asynchronous lifetime. React owns UI
// state; the SDK owns only media resources and the canvas renderer.
export class MediaSession {
  private generation = 0;
  private resources?: Resources;
  private controller?: AbortController;
  private timeout?: ReturnType<typeof setTimeout>;
  private talkPending = false;
  private state: PlayerState = {
    connected: false,
    connecting: false,
    talking: false,
    muted: true,
    message: '',
  };
  private readonly device: string;
  private readonly loadSDK: () => Promise<MediaSDK>;
  private readonly credentials: (signal: AbortSignal) => Promise<Credential>;
  private readonly changed: (state: PlayerState) => void;
  constructor(
    device: string,
    loadSDK: () => Promise<MediaSDK>,
    credentials: (signal: AbortSignal) => Promise<Credential>,
    changed: (state: PlayerState) => void,
  ) {
    this.device = device;
    this.loadSDK = loadSDK;
    this.credentials = credentials;
    this.changed = changed;
  }
  readonly holds = new Holds((...args) => this.sendControl(...args));
  private sequence = 0;
  private latest = new Map<string, string>();
  private toastTimer?: ReturnType<typeof setTimeout>;
  private sendControl(control: string, action: Action, field: string, value: string) {
    const { connected, connecting, talking, inCall } = this.state;
    const connection = this.resources?.connection;
    if (!connected || connecting || talking || inCall || !connection?.sendCommand) {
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
      const input = new sdk.TiRtcAudioInput({ connection, streamId: ids.downAudio });
      allocated.push(input);
      const resources: Resources = {
        connection,
        audio,
        video,
        input,
        ids,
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
        this.emit({ connected: true, connecting: false, message: '已连接 · 点击声音按钮开启或关闭声音' });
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
      input.setOptions({ sampleRate: 8000 });
      await connection.connect({ deviceId: this.device, token: credential.token });
      if (generation !== this.generation) {
        safely(() => connection?.disconnect());
        return;
      }
      if (credential.watch_grant) {
        await waitForWatchAdmission(connection, credential.watch_grant, controller.signal);
        if (generation !== this.generation) return;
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
      if (!this.state.muted) audio.attach();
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
            ? '当前账号或设备暂不支持实时查看'
            : '暂时无法连接，请确认设备在线后重试',
      });
    }
  }
  toggleMute() {
    const muted = !this.state.muted,
      r = this.resources;
    if (r && this.state.connected) {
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
            r.audioSubscribed = true;
            r.connection.subscribeAudio({ streamId: r.ids.upAudio });
          }
        }
      } catch {
        this.emit({ message: '声音暂不可用，请重试' });
        return;
      }
    }
    this.emit({ muted });
  }
  async startTalk() {
    const r = this.resources,
      generation = this.generation;
    if (!r || !this.state.connected || this.state.talking || this.talkPending) return;
    this.holds.clear();
    this.talkPending = true;
    this.emit({ talking: true });
    try {
      await r.input.start();
      if (generation !== this.generation || !this.state.talking) {
        safely(() => r.input.stop());
        return;
      }
      await r.input.attach();
      if (generation !== this.generation || !this.state.talking) safely(() => r.input.stop());
    } catch {
      if (generation === this.generation) {
        this.stopTalk();
        this.emit({ message: '麦克风失败' });
      }
    } finally {
      if (generation === this.generation) this.talkPending = false;
    }
  }
  stopTalk() {
    if (!this.state.talking) return;
    this.emit({ talking: false });
    if (this.resources) safely(() => this.resources?.input.stop());
  }
  close() {
    this.holds.clear();
    this.latest.clear();
    clearTimeout(this.toastTimer);
    this.generation++;
    clearTimeout(this.timeout);
    this.controller?.abort();
    this.controller = undefined;
    this.stopTalk();
    this.talkPending = false;
    const r = this.resources;
    this.resources = undefined;
    if (r) {
      r.connection.onCommand = undefined;
      r.removeListeners?.();
      if (r.videoSubscribed) safely(() => r.connection.unsubscribeVideo({ streamId: r.ids.upVideo }));
      if (r.audioSubscribed) safely(() => r.connection.unsubscribeAudio({ streamId: r.ids.upAudio }));
      safely(() => r.audio.detach());
      safely(() => r.video?.detach());
      safely(() => r.input.detach());
      safely(() => r.connection.disconnect());
    }
    this.emit({
      epoch: undefined,
      controls: undefined,
      active: {},
      toast: undefined,
      connected: false,
      connecting: false,
      talking: false,
      message: '连接已结束，请重新连接',
    });
  }
}
