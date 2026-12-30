import { useEffect, useRef, useState } from 'react';
import { ControlConfirm } from './control-confirm';
import { directions, type ButtonConfig, type Config, type ControlsView } from './controls';
import { playerRequest } from './api';
import { centerLabel, t } from './i18n';
import { TalkStop, RecoveryNotice, DeviceName } from './player-actions';
import type { MediaSession, PlayerState } from './session';

function changed(obj: object, base: object) {
  return Object.fromEntries(Object.entries(obj).filter(([key, value]) => Reflect.get(base, key) !== value));
}
function patch(c: Config, base: Config) {
  const { values, ...dpad } = c.dpad;
  const keys = c.keys.flatMap((key, i) => {
    const diff = changed(key, base.keys[i]);
    return Object.keys(diff).length ? [{ ...diff, slot: key.slot }] : [];
  });
  return {
    default_collapsed: c.default_collapsed === base.default_collapsed ? undefined : c.default_collapsed,
    dpad: { ...changed(dpad, base.dpad), values: changed(values, base.dpad.values) },
    center: changed(c.center, base.center),
    keys,
  };
}

export function Drawer({
  state,
  media,
  device,
  view,
  close,
  saved,
}: {
  state: PlayerState;
  media?: MediaSession;
  device: string;
  view: ControlsView;
  close: () => void;
  saved: (v: ControlsView) => void;
}) {
  const [config, set] = useState(view.effective);
  const [error, setError] = useState('');
  const [resetting, setResetting] = useState(false);
  const [busy, setBusy] = useState(false);
  const dialog = useRef<HTMLDialogElement>(null);
  const request = useRef<AbortController>();
  useEffect(() => {
    dialog.current?.showModal();
    dialog.current?.querySelector('strong')?.focus({ preventScroll: true });
    return () => request.current?.abort();
  }, []);
  function update(fn: (draft: Config) => void) {
    const draft = structuredClone(config);
    fn(draft);
    set(draft);
  }
  const save = async (reset: boolean) => {
    if (busy || !view.can_edit) return;
    const controls = patch(config, view.device_default ?? view.effective);
    if (!reset) {
      const text = (s: string, min: number, max: number) =>
        !/[\p{Cc}]/u.test(s) && [...s.trim()].length >= min && [...s.trim()].length <= max;
      if ([config.dpad, config.center, ...config.keys].some((k) => !/^[a-zA-Z0-9_.-]{1,32}$/.test(k.field)))
        return setError(t('命令字段限 1～32 位字母、数字、点、下划线或连字符'));
      if (
        !text(config.center.label, 1, 4) ||
        config.keys.some((k) => !text(k.label, 1, 6)) ||
        Object.values(config.dpad.values).some((s) => !text(s, 1, 64)) ||
        [config.center, ...config.keys].some(
          (k) =>
            !text(k.value, 1, 64) ||
            !text(k.stop_value, 0, 64) ||
            !text(k.confirm_text, 0, 80),
        )
      )
        return setError(t('中心键名称限 1～4 字，K 键名称限 1～6 字，命令值限 1～64 字，停止值最多 64 字，确认文案最多 80 字'));
      if (new TextEncoder().encode(JSON.stringify(controls)).length > 4096)
        return setError(t('配置超过 4096 字节，请精简内容'));
    }
    setBusy(true);
    setError('');
    const controller = (request.current = new AbortController());
    try {
      const result = await playerRequest<ControlsView>(
        'player-controls',
        'PUT',
        { device_id: device, ...(reset ? { reset: true } : { controls }) },
        controller.signal,
      );
      if (!controller.signal.aborted) {
        saved(result);
        close();
      }
    } catch {
      if (!controller.signal.aborted) {
        setBusy(false);
        setError(t('保存失败，请检查权限和配置后重试'));
      }
    }
  };
  const section = (name: string, get: (c: Config) => ButtonConfig | Config['dpad']) => {
    const b = get(config);
    const labels = {
      label: '名称',
      field: '命令字段',
      value: '命令值',
      stop_value: '停止值',
      confirm_text: '确认文案',
    };
    return (
      <details key={name}>
        <summary>
          {!('label' in b) ? name : b === config.center ? name + ' · ' + centerLabel(state, b.label)
            : name === b.label ? t('按键 {p0}').replace('{p0}', name) : name + ' · ' + b.label}
        </summary>
        <label>
          <input
            type="checkbox"
            checked={b.visible}
            onChange={(e) => update((c) => (get(c).visible = e.target.checked))}
          />
          {t('显示')}
        </label>
        <label>
          {t('触发方式')}
          <select
            value={b.mode}
            onChange={(e) => update((c) => (get(c).mode = e.target.value as ButtonConfig['mode']))}
          >
            <option value="click">{t('单击')}</option>
            <option value="hold">{t('按住')}</option>
            {'label' in b && <option value="confirm">{t('二次确认')}</option>}
          </select>
        </label>
        {Object.entries(labels).map(
          ([key, label]) =>
            key in b && (
              <label key={key}>
                {key === 'label' ? (b === config.center ? t('名称（1～4 字）') : t('名称（1～6 字）')) : t(label)}
                <input
                  maxLength={key === 'label' ? (b === config.center ? 4 : 6) : undefined}
                  value={Reflect.get(b, key)}
                  onChange={(e) => update((c) => Reflect.set(get(c), key, e.target.value))}
                />
              </label>
            ),
        )}
        {'values' in b &&
          ([...directions, 'stop'] as const).map((d) => (
            <label key={d}>
              {d}
              <input
                value={b.values[d]}
                onChange={(e) => update((c) => (c.dpad.values[d] = e.target.value))}
              />
            </label>
          ))}
      </details>
    );
  };
  return (
    <>
    <dialog aria-label={t('自定义')} ref={dialog} className="drawer" onCancel={close}>
      <div className="hardware-title">
        <strong tabIndex={-1}>{t('自定义')}<small><DeviceName title={state.deviceName?.trim() || t('实时查看')}/></small></strong>
        <TalkStop state={state} media={media} drawer/>
        <button onClick={close}>{t('关闭')}</button>
      </div>
      {state.microphoneRecovery ? <RecoveryNotice state={state} media={media}/> :
        state.microphone === 'releasing' && <div role="alert">{t('已请求关闭，请稍候。')}</div>}
      <div className="fields">
        <label>
          <input
            type="checkbox"
            checked={config.default_collapsed}
            onChange={(e) => update((c) => (c.default_collapsed = e.target.checked))}
          />
          {t('默认收起')}
        </label>
        {section(t('方向盘'), (c) => c.dpad)}
        {section(t('中心键'), (c) => c.center)}
        {config.keys.map((k, i) => section(k.slot.toUpperCase(), (c) => c.keys[i]))}
      </div>
      {error && <p role="alert">{error}</p>}
      <div className="hardware-title">
        <button disabled={busy} onClick={() => setResetting(true)}>
          {t('恢复设备默认')}
        </button>
        <button className="primary" disabled={busy} onClick={() => void save(false)}>
          {t('保存')}
        </button>
      </div>
    </dialog>
    {resetting && <ControlConfirm id="reset-question" blocked={busy}
      question={t('确定恢复设备默认配置吗？')}
      answerChoice={(accept) => {
        setResetting(false);
        if (accept) void save(true);
      }}
    />}
    </>
  );
}
