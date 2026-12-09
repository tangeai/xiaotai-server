import { useEffect, useRef, useState } from 'react';
import type { SharedDevice } from '../domain/device-sharing';
import type { Device } from '../domain/devices';
import { token } from '../services/api';
import { deviceRevision } from '../services/device-events';
import { readCardStates, type CardState } from '../services/device-card-states';
import { sha256 } from 'js-sha256';
import { restoreSnapshot, markAway, saveSnapshot } from './browser/snapshot';

type Snapshot = { devices: Device[]; shared?: SharedDevice[]; sharedSummaries?: Record<string, CardState>; summaries: Record<string, CardState> };
function dashboardKey(account: string) {
  return 'device-list-v1:react:' + sha256(account) + ':console-cards-v3';
}
export function forgetDeviceDashboard() {
  const key = dashboardKey(token());
  try { sessionStorage.removeItem(key); sessionStorage.removeItem(key + ':away'); } catch { /* Optional cache. */ }
}
export function useDeviceDashboard() {
  const [summaries, setSummaries] = useState<Record<string, CardState>>({});
  const [sharedSummaries, setSharedSummaries] = useState<Record<string, CardState>>({});
  const sharedGeneration = useRef(0);
  const snapshot = useRef<Snapshot>({ devices: [], summaries: {} });
  const key = useRef(''), generation = useRef(0), owner = useRef(''), changed = useRef(-1);
  useEffect(() => {
    const away = () => {
      if (key.current && owner.current === token() && changed.current === deviceRevision()) {
        saveSnapshot(key.current, snapshot.current); markAway(key.current);
      }
    };
    window.addEventListener('pagehide', away);
    return () => { away(); generation.current++; sharedGeneration.current++; window.removeEventListener('pagehide', away); };
  }, []);
  async function recover() {
    const account = token();
    try {
      // HTTP development origins lack SubtleCrypto. Keep the same session digest on both transports.
      const name = dashboardKey(account);
      if (account !== token()) return;
      key.current = name;
      const saved = restoreSnapshot<Snapshot>(name);
      if (saved && Array.isArray(saved.devices) && saved.summaries) {
        owner.current = account; changed.current = deviceRevision(); snapshot.current = saved;
        setSummaries(saved.summaries); setSharedSummaries(saved.sharedSummaries || {}); return saved;
      }
    } catch { /* Browser tab storage is optional. */ }
  }
  function update(rows: Device[]) {
    const revision = ++generation.current, account = token();
    owner.current = account; changed.current = deviceRevision();
    const devices = rows.map(({ device_id, device_name, status, online, profiles, hardware, mac, firmware_family, firmware_version, build_number, bind_time }) =>
      ({ device_id, device_name, status, online, profiles, hardware, mac, firmware_family, firmware_version, build_number, bind_time }));
    snapshot.current = { ...snapshot.current, devices, summaries: {} }; setSummaries({});
    void readCardStates(devices, () => revision === generation.current && account === token(), (id, value) => {
      snapshot.current.summaries = { ...snapshot.current.summaries, [id]: value };
      setSummaries(snapshot.current.summaries);
    });
  }
  function updateSharing(shared: SharedDevice[], action?: 'refresh' | 'persist') {
    snapshot.current.shared = shared;
    const ids = new Set(shared.map(device => device.device_id));
    const existing = Object.fromEntries(Object.entries(snapshot.current.sharedSummaries || {}).filter(([id]) => ids.has(id)));
    snapshot.current.sharedSummaries = existing;
    setSharedSummaries(existing);
    if (action === 'persist' && key.current && owner.current === token()) {
      changed.current = deviceRevision();
      saveSnapshot(key.current, snapshot.current);
    }
    if (action !== 'refresh') return;
    const batch = ++sharedGeneration.current, account = token();
    void readCardStates(shared, () => batch === sharedGeneration.current && account === token(), (id, value) => {
      if (!snapshot.current.shared?.some(device => device.device_id === id)) return;
      snapshot.current.sharedSummaries = { ...snapshot.current.sharedSummaries, [id]: value };
      setSharedSummaries(snapshot.current.sharedSummaries);
    });
  }
  return { recover, update, updateSharing, summary: (id: string, shared = false) => (shared ? sharedSummaries : summaries)[id] };
}
