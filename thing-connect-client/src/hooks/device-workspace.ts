import { useEffect, useRef, useState } from 'react';
import { useLoad } from '@tarojs/taro';
import { shareApi, type SharedDevice } from '../domain/device-sharing';
import { ApiError, errorText, request } from '../services/api';
import { readDevices } from '../services/device-directory';
import type { Device } from '../domain/devices';

// A page owns its requests: no onShow refresh, no overlap, no late UI writes.
export function useDeviceWorkspace<T>(read: (device: string, selection: Device) => Promise<T>, allowShared = false) {
  const [selection, setSelection] = useState<{ device: Device; isOwner: boolean }>();
  const [value, setValue] = useState<T>();
  const [busy, setBusy] = useState(false), [error, setError] = useState('');
  const id = useRef(''), alive = useRef(true), locked = useRef(false);
  useEffect(() => { alive.current = true; return () => { alive.current = false; }; }, []);
  async function run(operation: () => Promise<void>) {
    if (locked.current || !alive.current) return;
    locked.current = true; setBusy(true); setError('');
    try { await operation(); }
    catch (e) { if (alive.current) setError(errorText(e)); }
    finally { locked.current = false; if (alive.current) setBusy(false); }
  }
  function commit(result: T) { if (alive.current) setValue(result); }
  async function refresh(fresh = true) {
    await run(async () => {
      if (!id.current) throw new ApiError(-1, '请从设备列表打开此页面');
      const rows = await readDevices(fresh);
      const owned = rows.find(row => row.device_id === id.current && row.status === 1);
      let selected = owned;
      if (!selected && allowShared) {
        const shared = await request<SharedDevice[]>(shareApi);
        selected = shared.find(row => row.device_id === id.current && row.status === 1);
      }
      if (!selected) {
        if (alive.current) { setSelection(undefined); setValue(undefined); }
        throw new ApiError(40300, '设备不属于当前账号，请返回设备列表');
      }
      if (!alive.current) return;
      setSelection({ device: selected, isOwner: !!owned });
      commit(await read(id.current, selected));
    });
  }
  useLoad(options => { id.current = options.device_id || ''; void refresh(false); });
  return { device: selection?.device, isOwner: selection?.isOwner ?? false, value, busy, error, setError, refresh, run, commit, alive };
}
