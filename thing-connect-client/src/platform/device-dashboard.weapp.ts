import { useEffect, useRef, useState } from 'react';
import type { SharedDevice } from '../domain/device-sharing';
import type { Device } from '../domain/devices';
import { token } from '../services/api';
import { readCardStates, type CardState } from '../services/device-card-states';

export function forgetDeviceDashboard() {}

export function useDeviceDashboard() {
  const [states, setStates] = useState<Record<string, CardState>>({});
  const [sharedStates, setSharedStates] = useState<Record<string, CardState>>({});
  const sharedIDs = useRef(new Set<string>());
  const generation = useRef(0), sharedGeneration = useRef(0);
  useEffect(() => () => { generation.current++; sharedGeneration.current++; }, []);
  function update(rows: Device[]) {
    const batch = ++generation.current, account = token();
    setStates({});
    void readCardStates(rows, () => generation.current === batch && account === token(), (id, value) => {
      setStates(previous => ({ ...previous, [id]: value }));
    });
  }
  function updateSharing(shared: SharedDevice[], action?: 'refresh' | 'persist') {
    sharedIDs.current = new Set(shared.map(device => device.device_id));
    setSharedStates(previous => Object.fromEntries(Object.entries(previous).filter(([id]) => sharedIDs.current.has(id))));
    if (action !== 'refresh') return;
    const batch = ++sharedGeneration.current, account = token();
    void readCardStates(shared, () => batch === sharedGeneration.current && account === token(), (id, value) => {
      if (sharedIDs.current.has(id)) setSharedStates(previous => ({ ...previous, [id]: value }));
    });
  }
  return { recover: async (): Promise<{ devices: Device[]; shared?: SharedDevice[] } | undefined> => undefined, update, updateSharing, summary: (id: string, shared = false) => (shared ? sharedStates : states)[id] };
}
