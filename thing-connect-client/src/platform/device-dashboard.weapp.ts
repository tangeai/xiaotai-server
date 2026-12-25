import { useState } from 'react';
import type { SharedDevice } from '../domain/device-sharing';
import type { Device } from '../domain/devices';
import type { CardState } from '../services/device-card-states';

export function forgetDeviceDashboard() {}

export function useDeviceDashboard() {
  const [states, setStates] = useState<Record<string, CardState>>({});
  const [sharedStates, setSharedStates] = useState<Record<string, CardState>>({});
  function clear() { setStates({}); setSharedStates({}); }
  function publish(device: Device, value: CardState) {
    (device.share_id ? setSharedStates : setStates)(previous => ({ ...previous, [device.device_id]: value }));
  }
  function updateSharing(shared: SharedDevice[], _action?: 'refresh' | 'persist') {
    const ids = new Set(shared.map(device => device.device_id));
    setSharedStates(previous => Object.fromEntries(Object.entries(previous).filter(([id]) => ids.has(id))));
  }
  return { recover: async (): Promise<{ devices: Device[]; shared?: SharedDevice[] } | undefined> => undefined, clear, publish, update: (_rows: Device[]) => setStates({}), updateSharing, summary: (id: string, shared = false) => (shared ? sharedStates : states)[id] };
}
