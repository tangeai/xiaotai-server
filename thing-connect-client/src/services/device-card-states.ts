import type { Device } from '../domain/devices';
import { MissingRoute, request } from './api';

export interface CardState {
  roleName?: string;
  hasRole?: boolean;
  recognition?: boolean;
}

type Names = Map<string, Promise<{ name: string }>>;
type Publish = (device: Device, state: CardState) => void;
type Domain = 'ai' | 'recognition';
type Summary = { device_id: string; role_name?: string; enabled?: boolean };
const paths = { ai: '/v1/ai/device-roles/summaries', recognition: '/v1/recognition/devices/summaries' };

// Each reader belongs to one page load. The caller fences it with the account,
// device revision and refresh generation. No authorization survives this load.
export function cardReader(current: () => boolean) {
  const pending = new Map<string, Promise<Summary[]>>();
  const legacy = new Set<Domain>();

  async function single(domain: Domain, device: Device, names: Names): Promise<CardState> {
    const id = encodeURIComponent(device.device_id);
    if (domain === 'recognition') {
      const config = await request<{ policy: { enabled: boolean } }>('/v1/recognition/devices/' + id + '/config');
      return typeof config.policy.enabled === 'boolean' ? { recognition: config.policy.enabled } : {};
    }
    if (device.share_id) {
      const summary = await request<{ role_name: string }>('/v1/ai/device/' + id + '/role/summary');
      return typeof summary.role_name === 'string' ? { roleName: summary.role_name || undefined, hasRole: !!summary.role_name } : {};
    }
    const binding = await request<{ role_id?: string; default_role_id?: string }>('/v1/ai/device/' + id + '/role');
    if (!current()) return {};
    if (!binding.role_id && !binding.default_role_id) return { hasRole: false };
    const path = binding.role_id ? '/v1/ai/roles/' + encodeURIComponent(binding.role_id) : '/v1/ai/roles/default';
    if (!names.has(path)) names.set(path, request<{ name: string }>(path));
    const role = await names.get(path);
    return role?.name ? { roleName: role.name, hasRole: true } : {};
  }

  async function chunk(domain: Domain, rows: Device[], publish: Publish, names: Names) {
    if (!legacy.has(domain)) {
      const devices = rows.map(({ device_id, share_id }) => ({ device_id, share_id }));
      const key = domain + JSON.stringify(devices);
      let operation = pending.get(key);
      if (!operation) {
        operation = request<Summary[]>(paths[domain], 'POST', { devices });
        pending.set(key, operation);
      }
      try {
        const result = await operation;
        if (!current()) return;
        const byID = new Map(result.map(item => [item.device_id, item]));
        for (const row of rows) {
          const item = byID.get(row.device_id);
          const value = domain === 'recognition'
            ? typeof item?.enabled === 'boolean' ? { recognition: item.enabled } : {}
            : typeof item?.role_name === 'string' ? { hasRole: !!item.role_name, roleName: item.role_name || undefined } : {};
          publish(row, value);
        }
        return;
      } catch (error) {
        if (!current()) return;
        if (!(error instanceof MissingRoute)) {
          for (const row of rows) publish(row, {});
          return;
        }
        legacy.add(domain);
      } finally {
        if (pending.get(key) === operation) pending.delete(key);
      }
    }
    let next = 0;
    async function worker() {
      while (current() && next < rows.length) {
        const row = rows[next++];
        const value = await single(domain, row, names).catch(() => ({}));
        if (current()) publish(row, value);
      }
    }
    await Promise.all(Array.from({ length: Math.min(rows.length, 3) }, worker));
  }

  return async (devices: Device[], publish: Publish) => {
    const names: Names = new Map();
    const states = new Map<Device, CardState>();
    const merge: Publish = (row, value) => {
      const state = { ...states.get(row), ...value };
      states.set(row, state);
      publish(row, state);
    };
    await Promise.all((['ai', 'recognition'] as const).map(async domain => {
      for (let i = 0; i < devices.length && current(); i += 50) {
        await chunk(domain, devices.slice(i, i + 50), merge, names);
      }
    }));
  };
}
