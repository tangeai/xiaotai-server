import Taro, { useDidHide } from '@tarojs/taro';
import { useEffect, useRef, useState } from 'react';
import type { MediaURLResult } from '../domain/recognition';
import { ApiError, errorText, request } from '../services/api';

const PLAYBACK_ERROR = process.env.TARO_ENV === 'h5'
  ? '播放失败，请重试或换用其他浏览器'
  : '音频播放失败，请稍后重试';

export function useRecognitionAudio(mediaUrlPath: string, expiresAtIso?: string | null) {
  const player = useRef<Taro.InnerAudioContext>(), generation = useRef(0);
  const signedUntil = useRef(0);
  const [playing, setPlaying] = useState(false), [loading, setLoading] = useState(false);
  const [position, setPosition] = useState(0), [error, setError] = useState('');
  const [expired, setExpired] = useState(false);

  function release() {
    generation.current++;
    const audio = player.current;
    player.current = undefined;
    audio?.destroy();
  }
  function stop() {
    release(); setPlaying(false); setLoading(false); setPosition(0);
  }
  useDidHide(stop);

  useEffect(() => {
    setExpired(false);
    setError('');
    stop();
    if (!mediaUrlPath || !expiresAtIso) {
      return () => { release(); };
    }
    const expiresMs = Date.parse(expiresAtIso);
    if (Number.isNaN(expiresMs)) {
      return () => { release(); };
    }
    let timer: ReturnType<typeof setTimeout>;
    function check() {
      const remaining = expiresMs - Date.now();
      if (remaining <= 0) { stop(); setExpired(true); }
      else timer = setTimeout(check, Math.min(remaining, 2147483647));
    }
    check();
    return () => { clearTimeout(timer); release(); };
  }, [mediaUrlPath, expiresAtIso]);

  async function play(ms?: number) {
    if (!mediaUrlPath || loading || expired) return;
    if (ms == null && playing) { player.current?.pause(); return; }
    if (player.current && Date.now() >= signedUntil.current - 5000) {
      ms ??= position;
      release();
      setPlaying(false);
    }
    const current = generation.current;
    setError('');
    function fail(message: string) {
      if (current === generation.current) { stop(); setError(message); }
    }
    try {
      if (!player.current) {
        setLoading(true);
        const result = await request<MediaURLResult>(mediaUrlPath);
        if (current !== generation.current) return;
        signedUntil.current = Date.parse(result.expires_at) || (Date.now() + 60000);
        const audio = Taro.createInnerAudioContext();
        player.current = audio;
        audio.onPlay(() => { if (player.current === audio) { setPlaying(true); setLoading(false); } });
        audio.onPause(() => { if (player.current === audio) setPlaying(false); });
        audio.onEnded(() => { if (player.current === audio) stop(); });
        audio.onTimeUpdate(() => { if (player.current === audio) setPosition(audio.currentTime * 1000); });
        audio.onError(() => fail(PLAYBACK_ERROR));
        if (ms != null && ms > 0) {
          audio.startTime = ms / 1000;
          setPosition(ms);
        }
        audio.src = result.url;
      } else if (ms != null) {
        player.current.seek(ms / 1000);
        setPosition(ms);
      }
      await player.current?.play();
    } catch (e) {
      if (current !== generation.current) return;
      if (e instanceof ApiError && e.code === 40400) { stop(); setExpired(true); return; }
      fail(e instanceof ApiError ? errorText(e) : PLAYBACK_ERROR);
    }
  }

  function seek(ms: number) {
    if (expired) return;
    setPosition(ms);
    if (player.current) {
      player.current.seek(ms / 1000);
    } else {
      void play(ms);
    }
  }

  return { play, seek, stop, playing, loading, expired, position, error };
}
