import { tr, usePageLanguage } from '../../platform/translate';
import { RoleEditor } from './editor';
import Taro from '@tarojs/taro';
import { Button } from '../../platform/button';
import { Text, Textarea, View } from '@tarojs/components';
import { useEffect, useRef, useState } from 'react';
import { Action, DevicePageHeading, Field, SearchField, Notice } from '../../components/ui';
import { useDeviceWorkspace } from '../../hooks/device-workspace';
import { ApiError, request } from '../../services/api';
import { devicesChanged } from '../../services/device-events';
import { draftOf, rolePayload, roleRegionLabel, type Role, type RoleDraft, type Voice } from '../../domain/roles';
import { chooseChatRoleFile, previewRoleFile, roleFileCredentialLabel, roleFileLimit, roleFileResources, roleFileScope, saveRoleFile, type RoleFile } from './role-file';
interface Entry extends Role { id: string; preset?: boolean; unavailable?: boolean }
interface Binding { role_id: string; default_role_id: string }
interface Choices { assigned_name?: string; default_name?: string; using_default: boolean }
interface Workspace { roles: Entry[]; binding: Binding; voices: Voice[]; choices?: Choices }
export default function Roles() {
  usePageLanguage();
  const [selected, setSelected] = useState<Entry>(), [draft, setDraft] = useState<RoleDraft>(), [search, setSearch] = useState('');
  const [menu, setMenu] = useState<Entry>();
  const [importing, setImporting] = useState(false), [roleFile, setRoleFile] = useState<RoleFile>();
  const [credentials, setCredentials] = useState<Record<string, string>>({});
  const fileInput = useRef<HTMLInputElement>(null);
  const w = useDeviceWorkspace<Workspace>(async (id, device) => {
    if (device.share_id) {
      return {roles:[],binding:{role_id:'',default_role_id:''},voices:[],choices:await request<Choices>(url(id)+'/choices')};
    }
    const [owned, binding, voices] = await Promise.all([request<{ items: Entry[] }>('/v1/ai/roles'), request<Binding>(url(id)), request<{ items: Voice[] }>('/v1/ai/voices')]);
    let roles = owned.items || [];
    if (binding.default_role_id) {
      let preset: Entry = { id: binding.default_role_id, name: '默认角色', preset: true, unavailable: true };
      try { preset = { ...await request<Role>('/v1/ai/roles/default'), id: binding.default_role_id, preset: true }; } catch { /* Other owned roles remain available. */ }
      roles = [preset, ...roles.filter(r => r.id !== preset.id)];
    }
    const active = binding.role_id || binding.default_role_id;
    if (active && !roles.some(r => r.id === active)) {
      try { roles.push({ ...await request<Role>('/v1/ai/roles/' + encodeURIComponent(active)), id: active }); }
      catch { roles.push({ id: active, name: '当前角色暂不可用', unavailable: true }); }
    }
    return { roles, binding, voices: voices.items || [] };
  }, true);
  function url(id: string) { return '/v1/ai/device/' + encodeURIComponent(id) + '/role'; }
  const active = w.value?.binding.role_id || w.value?.binding.default_role_id;
  const filteredRoles = (w.value?.roles || [])
    .filter(role => (role.name || '').toLowerCase().includes(search.trim().toLowerCase()))
    .sort((first, second) => Number(second.id === active) - Number(first.id === active));
  async function edit(role?: Entry) {
    await w.run(async () => {
      if (role) {
        setSelected(role);
        setDraft(undefined);
      }
      const full: Entry = role ? role.preset ? role : { ...role, ...await request<Role>('/v1/ai/roles/' + encodeURIComponent(role.id)) } : { id: '', name: '' };
      if (w.alive.current) {
        setSelected(full);
        setDraft(draftOf(full));
        void Taro.pageScrollTo({ scrollTop: 0, duration: 0 });
      }
    });
  }
  const dirty = !!selected && !!draft && !selected.preset && JSON.stringify(draft) !== JSON.stringify(draftOf(selected));
  const canSave = dirty && !w.busy;
  async function closeEditor() {
    if (w.busy) return;
    if (dirty) {
      const answer = await Taro.showModal({ title: tr("修改尚未保存"), content: tr("放弃当前修改并返回角色列表？"), confirmText: tr("放弃修改") });
      if (!answer.confirm || !w.alive.current) return;
    }
    setSelected(undefined); setDraft(undefined); w.setError('');
  }
  async function save() {
    if (!canSave || !selected || !draft || !w.value) return;
    let payload: Role;
    try { payload = rolePayload(selected, draft, w.value.voices); }
    catch (e) { w.setError(e instanceof Error ? e.message : '请检查角色设置'); return; }
    await w.run(async () => {
      const result = await request<Role>('/v1/ai/roles' + (selected.id ? '/' + encodeURIComponent(selected.id) : ''), selected.id ? 'PUT' : 'POST', payload);
      const id = result.id || selected.id;
      if (!id) throw new Error('保存结果暂不可用，请重新加载角色列表');
      const saved: Entry = { ...selected, ...payload, ...result, id };
      w.commit({ ...w.value!, roles: [...w.value!.roles.filter(r => r.id !== id), saved] }); devicesChanged();
      if (w.alive.current) { setSelected(saved); setDraft(draftOf(saved)); void Taro.showToast({ title: tr("角色已保存"), icon: 'success' }); }
    });
  }
  async function useRole(role: Entry) {
    if (!w.device || !w.value || role.unavailable) return;
    await w.run(async () => {
      const answer = await Taro.showModal({ title: tr("切换 AI 角色"), content: `为此设备使用“${role.name || '未命名角色'}”？`, confirmText: tr("使用角色") });
      if (!answer.confirm || !w.alive.current) return;
      await request(url(w.device!.device_id), role.preset ? 'DELETE' : 'PUT', role.preset ? undefined : { role_id: role.id });
      w.commit({ ...w.value!, binding: { ...w.value!.binding, role_id: role.preset ? '' : role.id } }); devicesChanged();
    });
  }
  async function exportRole(role: Entry) {
    await w.run(async () => {
      const answer = await Taro.showModal({ title: tr('导出角色配置'), content: tr(roleFileScope), confirmText: tr('导出') });
      if (!answer.confirm || !w.alive.current) return;
      const { document } = await request<{ document: string }>('/v1/ai/roles/' + encodeURIComponent(role.id) + '/export', 'GET', undefined, undefined, 30000);
      if (w.alive.current) await saveRoleFile(document, role.id);
    });
  }
  function closeImport() {
    setImporting(false);
    setRoleFile(undefined);
    setCredentials({});
    w.setError('');
  }
  function chooseImportFile() {
    if (process.env.TARO_ENV === 'h5') { fileInput.current?.click(); return; }
    void w.run(async () => {
      setRoleFile(undefined);
      setCredentials({});
      const document = await chooseChatRoleFile();
      if (document && w.alive.current) setRoleFile(previewRoleFile(document));
    });
  }
  async function importRole() {
    if (!roleFile || !w.value) return;
    await w.run(async () => {
      const copy = await request<Entry>('/v1/ai/roles/import', 'POST', { document: roleFile.document, credentials }, undefined, 40000);
      w.commit({ ...w.value!, roles: [...w.value!.roles, copy] });
      if (w.alive.current) {
        closeImport();
        setSearch('');
        void Taro.showToast({ title: tr('已导入为新角色'), icon: 'success' });
      }
    });
  }
  async function remove(role: Entry) {
    if (!w.value || role.preset || role.id === active) return;
    await w.run(async () => {
      const answer = await Taro.showModal({ title: tr("删除角色"), content: tr('确定删除“{name}”？').replace('{name}', () => role.name || tr('未命名角色')), confirmText: tr("删除"), confirmColor: '#fa5151' });
      if (!answer.confirm || !w.alive.current) return;
      await request('/v1/ai/roles/' + encodeURIComponent(role.id), 'DELETE');
      w.commit({ ...w.value!, roles: w.value!.roles.filter(r => r.id !== role.id) }); devicesChanged();
      if (w.alive.current) { setSelected(undefined); setDraft(undefined); void Taro.showToast({ title: tr("角色已删除"), icon: 'success' }); }
    });
  }
  useEffect(() => {
    if (process.env.TARO_ENV === 'h5') {
      if (!dirty) return;
      const warn = (event: BeforeUnloadEvent) => { event.preventDefault(); event.returnValue = ''; };
      window.addEventListener('beforeunload', warn);
      return () => window.removeEventListener('beforeunload', warn);
    }
    if (dirty) void Taro.enableAlertBeforeUnload({ message: tr('角色修改尚未保存，确定离开？') });
    else void Taro.disableAlertBeforeUnload();
    return () => { void Taro.disableAlertBeforeUnload(); };
  }, [dirty]);
  if (selected && !draft) return <View className='page content-page settings-page'>
    <View className='row between settings-header'>
      <Text className='title device-page-name'>{selected.name || tr("未命名角色")}</Text>
      <Action disabled={w.busy} onClick={() => void closeEditor()}>{tr("返回角色列表")}</Action>
    </View>
    <Notice error>{w.error}</Notice>
    {w.busy && <Notice>{tr("正在处理…")}</Notice>}
    <Action disabled={w.busy} onClick={() => void edit(selected)}>{tr("重新加载角色详情")}</Action>
  </View>;
  const choices = w.value?.choices;
  async function choose(mode: 'default' | 'assigned') {
    if (!w.device || !w.value || !choices) return;
    const name = mode === 'default' ? choices.default_name : choices.assigned_name;
    if (!name) return;
    const snapshot = w.value, device = w.device;
    await w.run(async () => {
      const answer = await Taro.showModal({ title: tr("切换 AI 角色"), content: `为此设备使用“${name}”？`, confirmText: tr("使用角色") });
      if (!answer.confirm || !w.alive.current) return;
      await request(url(device.device_id) + '/choices', 'PUT', { mode });
      w.commit({ ...snapshot, choices: { ...choices, using_default: mode === 'default' } });
      devicesChanged();
    });
  }
  if (w.device?.share_id) return <View className='page content-page settings-page'>
    <DevicePageHeading title='AI 角色' device={w.device} />
    <Notice error>{w.error}</Notice>
    {w.error && <Action disabled={w.busy} onClick={() => void w.refresh()}>{tr('重试加载')}</Action>}
    {choices && <View className='card settings-list role-list'>
      {choices.assigned_name && <View className='settings-row'>
        <Text className='role-name'>{choices.assigned_name}</Text>
        {choices.using_default ? <Action disabled={w.busy} onClick={() => void choose('assigned')}>{tr('使用角色')}</Action> :
          <Text className='settings-current'>{tr('✓ 当前使用')}</Text>}
      </View>}
      {choices.default_name && <View className='settings-row'>
        <Text className='role-name'>{choices.default_name}</Text>
        {choices.using_default ? <Text className='settings-current'>{tr('✓ 当前使用')}</Text> :
          <Action disabled={w.busy} onClick={() => void choose('default')}>{tr('使用角色')}</Action>}
      </View>}
      {!choices.assigned_name && !choices.default_name && <Notice>{tr('当前角色暂不可用')}</Notice>}
    </View>}
  </View>;
  if (selected && draft) return <View className={'page content-page settings-page role-editor-page' + (selected.preset ? ' role-readonly' : '')}>
    <View className='role-editor-toolbar'>
      <View className='role-toolbar-leading'><Button className='role-nav-button role-nav-back' ariaLabel={tr("返回角色列表")} disabled={w.busy} onClick={() => void closeEditor()}>
        <View className='role-back-chevron' ariaHidden /><Text>{tr("返回")}</Text>
      </Button></View>
      <Text className='role-toolbar-title'>{selected.preset ? tr("默认角色") : selected.id ? tr("编辑角色") : tr("创建角色")}</Text>
      <View className='role-toolbar-buttons'>{!selected.preset &&
        <Button className='role-nav-button role-nav-save' ariaLabel={tr("保存角色")} disabled={!canSave} hoverClass={canSave ? 'button-hover' : 'none'} onClick={canSave ? save : undefined}>{w.busy ? tr("保存中…") : tr("保存")}</Button>
      }</View>
    </View>
    <View className='role-device-context'><Text className='device-context-label'>{tr("当前设备")}</Text><Text className='device-context-name'>{w.device?.device_name || w.device?.device_id || tr("设备信息待加载")}</Text></View>
    {!selected.preset && <Text className='muted'>{tr("保存影响共用设备；切换角色请返回列表。")}</Text>}
    <Notice error>{w.error}</Notice>
    <RoleEditor key={selected.id || 'new'} role={selected} draft={draft} voices={w.value?.voices || []} busy={w.busy} patch={value => { if (!w.busy && !selected.preset) { setDraft(current => current ? { ...current, ...value } : current); } }} />
  </View>;
  return <View className='page content-page settings-page'>
    <View className='row'><DevicePageHeading title='AI 角色' device={w.device} /></View>
    {!importing && <Notice error>{w.error}</Notice>}<Notice>{w.busy && !w.value ? tr("正在加载角色…") : ''}</Notice>
    {!importing && w.error && <Action disabled={w.busy} onClick={() => void w.refresh()}>{tr("重新加载角色列表")}</Action>}
    <SearchField value={search} onChange={setSearch} placeholder={tr("搜索角色名称")} />
    <View className='settings-section'>
      <View className='row between settings-section-title role-section-title'>
        <Text>{tr("我的角色")}{w.value ? ' · ' + filteredRoles.length : ''}</Text>
        <View className='row'>
          <Action secondary disabled={w.busy || !w.value} onClick={() => { w.setError(''); setImporting(true); }}>{tr('导入角色')}</Action>
          <Action primary disabled={w.busy || !w.value} onClick={() => void edit()}>{tr("＋ 创建角色")}</Action>
        </View>
      </View>
      {importing && <View className='mask' onClick={() => { if (!w.busy) closeImport(); }}>
        <View className='sheet role-file-sheet' role='dialog' ariaLabel={tr('导入角色')} onClick={event => event.stopPropagation()}>
          <View className='role-file-header'>
            <Text className='title'>{tr('导入角色')}</Text>
            <Button className='role-more-button' ariaLabel={tr('关闭')} disabled={w.busy} onClick={closeImport}>×</Button>
          </View>
          <View className='role-file-body'>
            <Action secondary disabled={w.busy} onClick={chooseImportFile}>{tr('选择 JSON 文件')}</Action>
            {roleFile && <Text className='role-file-preview'>{tr('将创建新角色：') + roleFile.name}</Text>}
            <Notice error>{w.error}</Notice>
            {roleFile?.credentialFields.map(path => path.endsWith('/private_key')
              ? <View className='field' key={path}><Text className='label'>{tr(roleFileCredentialLabel(path))}</Text><Textarea className='textarea' ariaLabel={tr(roleFileCredentialLabel(path))} value={credentials[path] || ''} disabled={w.busy}
                onInput={event => setCredentials(current => ({ ...current, [path]: event.detail.value }))} maxlength={-1} /></View>
              : <Field key={path} label={tr(roleFileCredentialLabel(path))} value={credentials[path] || ''} disabled={w.busy} password
                onChange={value => setCredentials(current => ({ ...current, [path]: value }))} />)}
            {process.env.TARO_ENV === 'h5' && <input ref={fileInput} type='file' accept='.json,application/json' hidden onChange={event => {
              const file = event.currentTarget.files?.[0];
              event.currentTarget.value = '';
              if (!file) return;
              void w.run(async () => {
                setRoleFile(undefined);
                setCredentials({});
                if (file.size > roleFileLimit) throw new ApiError(-1, '角色配置文件超过 256 KiB');
                const preview = previewRoleFile(await file.text());
                if (w.alive.current) setRoleFile(preview);
              });
            }} />}
            <Text className='muted'>{tr(roleFileScope)}</Text>
            <Text className='muted'>{tr(roleFileResources)}</Text>
          </View>
          <View className='role-file-footer'>
            <Action secondary disabled={w.busy} onClick={closeImport}>{tr('取消')}</Action>
            <Action primary disabled={w.busy || !roleFile || roleFile.credentialFields.some(path => !credentials[path]?.trim())} onClick={() => void importRole()}>{tr('导入为新角色')}</Action>
          </View>
        </View>
      </View>}
      <View className='card settings-list role-list'>
        {w.value && !filteredRoles.length && <View className='empty'>{search.trim() ? tr("没有匹配的角色") : tr("暂无角色")}</View>}
        {filteredRoles.map(role => <View className={role.id === active ? 'settings-row role-current' : 'settings-row'} key={role.id}>
          <Button className='settings-link' disabled={w.busy || role.unavailable} onClick={() => void edit(role)}>
            <View className='settings-copy'><Text className='role-name'>{role.name || tr("未命名角色")}</Text><Text className='settings-detail'>{role.preset ? tr("默认角色 · ") : ''}{tr(roleRegionLabel(role.region))}{role.unavailable ? tr(" · 暂不可用") : ''}</Text></View>
          </Button>
          {role.unavailable && <Action disabled={w.busy} onClick={() => void w.refresh()}>{tr("重试加载")}</Action>}
          {role.id === active ? <Text className='settings-current'>{tr("✓ 当前使用")}</Text> : !role.unavailable && <Action disabled={w.busy} onClick={() => void useRole(role)}>{tr("使用角色")}</Action>}
          {!role.preset && (!role.unavailable || role.id !== active) && <Button className='role-more-button' disabled={w.busy}
            ariaLabel={tr('更多操作') + ' · ' + (role.name || tr('未命名角色'))} onClick={() => setMenu(role)}>⋯</Button>}
        </View>)}
      </View>
      <Text className='settings-footnote'>{tr("点角色名称查看设置。切换角色仅对当前设备生效。")}</Text>
    </View>
    {menu && <View className='mask' onClick={() => setMenu(undefined)}>
      <View className='device-more-sheet' role='dialog' ariaLabel={tr('更多操作')} onClick={event => event.stopPropagation()}>
        <View className='device-more-header'><Text className='device-more-title'>{tr('更多操作')}</Text>
          <Text className='device-more-subtitle'>{menu.name || tr('未命名角色')}</Text>
        </View>
        <View className='device-more-scroll'>
          {!menu.unavailable && <View className='device-menu-list'><Button className='device-menu-item' onClick={() => { setMenu(undefined); void exportRole(menu); }}>
            <Text className='device-menu-title'>{tr('导出角色配置')}</Text>
          </Button></View>}
          {menu.id !== active && <View className='device-menu-danger'><Button className='device-menu-item is-danger' onClick={() => { setMenu(undefined); void remove(menu); }}>
            <Text className='device-menu-title'>{tr('删除角色')}</Text>
          </Button></View>}
        </View>
        <View className='device-more-footer'><Button className='device-more-cancel' onClick={() => setMenu(undefined)}>{tr('取消')}</Button></View>
      </View>
    </View>}
  </View>;
}
