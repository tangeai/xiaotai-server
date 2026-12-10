import { tr, usePageLanguage } from '../../platform/translate';
import { copyAttemptKey, copyWasRejected, readCopyAttempt, writeCopyAttempt } from './copy-attempt';
import { CopyProgress } from './copy-progress';
import { RoleLibrary, type RoleEntry as Entry } from './role-library';
import { RoleEditor } from './editor';
import Taro from '@tarojs/taro';
import { Button } from '../../platform/button';
import { Checkbox, CheckboxGroup, ScrollView, Text, Textarea, View } from '@tarojs/components';
import { useEffect, useRef, useState } from 'react';
import { Action, DevicePageHeading, Field, Sheet, Notice } from '../../components/ui';
import { useDeviceWorkspace } from '../../hooks/device-workspace';
import { ApiError, errorText, request } from '../../services/api';
import { devicesChanged } from '../../services/device-events';
import type { Device } from '../../domain/devices';
import { draftOf, rolePayload, type Role, type RoleDraft, type Voice } from '../../domain/roles';
import { chooseChatRoleFile, importedRoleName, previewRoleFile, roleFileCredentialLabel, roleFileEdits, roleFileLimit, roleFileResources, roleFileScope, saveRoleFile, type RoleFile, type RoleFileDraft, type RoleResourceRef, type RoleResourceIssue } from './role-file';
interface Binding { role_id: string; default_role_id: string }
interface Choices { assigned_name?: string; default_name?: string; using_default: boolean }
interface Workspace { roles: Entry[]; binding: Binding; voices: Voice[]; voiceError?: string; choices?: Choices }
const resourceKey = (item: RoleResourceRef) => item.kind + '/' + item.id;
export default function Roles() {
  usePageLanguage();
  const [selected, setSelected] = useState<Entry>(), [draft, setDraft] = useState<RoleDraft>(), [search, setSearch] = useState('');
  const [importing, setImporting] = useState(false), [roleFile, setRoleFile] = useState<RoleFile>();
  const [submitting, setSubmitting] = useState(false);
  const [fileDraft, setFileDraft] = useState<RoleFileDraft>();
  const [issuesOpen, setIssuesOpen] = useState(false);
  const [checkedIssues, setCheckedIssues] = useState<string[]>([]);
  const [credentials, setCredentials] = useState<Record<string, string>>({});
  const fileInput = useRef<HTMLInputElement>(null);
  const w = useDeviceWorkspace<Workspace>(readWorkspace, true);
  async function readWorkspace(id: string, device: Device): Promise<Workspace> {
    if (device.share_id) {
      return {roles:[],binding:{role_id:'',default_role_id:''},voices:[],choices:await request<Choices>(url(id)+'/choices')};
    }
    const [owned, binding, catalog] = await Promise.all([
      request<{ items: Entry[] }>('/v1/ai/roles'),
      request<Binding>(url(id)),
      request<{ items: Voice[] }>('/v1/ai/voices').then(
        result => ({ voices: result.items || [] }),
        error => ({ voices: [], voiceError: errorText(error) }),
      ),
    ]);
    let roles = owned.items || [];
    if (binding.default_role_id) {
      let preset: Entry = { id: binding.default_role_id, name: '默认角色', preset: true, unavailable: true };
      try {
        const details = await request<Role>('/v1/ai/roles/default');
        if (details?.id === binding.default_role_id) preset = { ...details, id: binding.default_role_id, preset: true };
      } catch { /* Other owned roles remain available. */ }
      roles = [preset, ...roles.filter(r => r.id !== preset.id)];
    }
    const active = binding.role_id || binding.default_role_id;
    if (active && !roles.some(r => r.id === active)) {
      try { roles.push({ ...await request<Role>('/v1/ai/roles/' + encodeURIComponent(active)), id: active }); }
      catch { roles.push({ id: active, name: '当前角色暂不可用', unavailable: true }); }
    }
    return { roles, binding, ...catalog };
  }
  function url(id: string) { return '/v1/ai/device/' + encodeURIComponent(id) + '/role'; }
  const active = w.value?.binding.role_id || w.value?.binding.default_role_id;
  const [copying, setCopying] = useState('');
  const [copyFields, setCopyFields] = useState<{ source: Entry; file: RoleFile }>();
  const [recentID, setRecentID] = useState('');
  const [attemptKey] = useState(copyAttemptKey);
  const [unconfirmedCopy, setUnconfirmedCopy] = useState(() => readCopyAttempt(attemptKey));
  const [copyCheck, setCopyCheck] = useState<'found' | 'missing'>();
  const copyPending = !!copying || (!!copyFields && w.busy);
  const recent = w.value?.roles.find(role => role.id === recentID);

  async function createCopy(source: Entry, file: RoleFile, keys: Record<string, string>) {
    if (!w.value) return;
    const name = importedRoleName(file.name, new Set(w.value.roles.map(role => role.name || '')));
    writeCopyAttempt(attemptKey, name);
    let result: { id: string; name: string } | undefined;
    try {
      result = await request<{ id: string; name: string }>('/v1/ai/roles/import', 'POST', {
        document: file.document, credentials: keys, edits: [{ path: ['name'], value: name }],
      }, undefined, 40000);
    } catch (error) {
      if (copyWasRejected(error)) {
        writeCopyAttempt(attemptKey, '');
        throw error;
      }
    }
    if (typeof result?.id !== 'string' || !result.id.trim() || w.value.roles.some(role => role.id === result.id)) {
      if (w.alive.current) {
        setUnconfirmedCopy(name);
        setCopyCheck(undefined);
        setCopyFields(undefined);
        setCredentials({});
      }
      return;
    }
    writeCopyAttempt(attemptKey, '');
    if (!w.alive.current) return;
    setCopyFields(undefined);
    setCredentials({});
    const savedName = typeof result.name === 'string' && result.name ? result.name : name;
    const copy: Entry = { id: result.id, name: savedName, region: source.region, avatar: source.avatar };
    const roles = [...w.value.roles];
    roles.splice(roles.findIndex(role => role.id === source.id) + 1, 0, copy);
    w.commit({ ...w.value, roles });
    if (!savedName.toLowerCase().includes(search.trim().toLowerCase())) setSearch('');
    setRecentID(copy.id);
    devicesChanged();
  }

  async function duplicate(role: Entry) {
    if (role.unavailable || unconfirmedCopy) return;
    const previous = readCopyAttempt(attemptKey);
    if (previous) { setUnconfirmedCopy(previous); return; }
    await w.run(async () => {
      setCopying(role.id);
      setRecentID('');
      try {
        const result = await request<{ document: string }>('/v1/ai/roles/' + encodeURIComponent(role.id) + '/export', 'GET', undefined, undefined, 40000);
        if (!w.alive.current) return;
        const file = previewRoleFile(result.document);
        if (file.credentialFields.length) {
          setCredentials({});
          setCopyFields({ source: role, file });
        } else {
          await createCopy(role, file, {});
        }
      } finally {
        if (w.alive.current) setCopying('');
      }
    });
  }
  async function checkCopy() {
    const device = w.device;
    if (!device) return;
    setCopyCheck(undefined);
    await w.run(async () => {
      const workspace = await readWorkspace(device.device_id, device);
      if (!w.alive.current) return;
      w.commit(workspace);
      setSearch('');
      setCopyCheck(workspace.roles.some(role => !role.preset && role.name === unconfirmedCopy) ? 'found' : 'missing');
    });
  }

  async function resolveCopy() {
    await w.run(async () => {
      const answer = await Taro.showModal({ title: tr('确认已核对副本'), content: tr('请先确认此前的创建结果。若云端仍在处理，继续创建可能生成另一份副本。'), confirmText: tr('已核对') });
      if (!answer.confirm || !w.alive.current) return;
      writeCopyAttempt(attemptKey, '');
      setUnconfirmedCopy('');
      setCopyCheck(undefined);
    });
  }
  async function showRole(role: Entry = { id: '', name: '' }) {
    let full = role;
    if (role.id && !role.preset) {
      setSelected(role);
      setDraft(undefined);
      const details = await request<Role>('/v1/ai/roles/' + encodeURIComponent(role.id));
      if (!details) throw new ApiError(-1, '角色详情暂不可用，请重新加载');
      full = { ...role, ...details, id: role.id };
    }
    if (w.alive.current) {
      setSelected(full);
      setDraft(draftOf(full));
      void Taro.pageScrollTo({ scrollTop: 0, duration: 0 });
    }
  }
  async function edit(role?: Entry) {
    setFileDraft(undefined);
    await w.run(() => showRole(role));
  }
  const dirty = !!selected && !!draft && !selected.preset && (!!fileDraft || JSON.stringify(draft) !== JSON.stringify(draftOf(selected)));
  const blockedDraft = !!fileDraft?.resourceIssues?.length;
  const issueKeys = fileDraft?.resourceIssues?.map(resourceKey) || [];
  const canSave = dirty && !w.busy && !blockedDraft;
  async function closeEditor() {
    if (w.busy) return;
    if (dirty) {
      const answer = await Taro.showModal({ title: tr("修改尚未保存"), content: tr("放弃当前修改并返回角色列表？"), confirmText: tr("放弃修改") });
      if (!answer.confirm || !w.alive.current) return;
    }
    setSelected(undefined); setDraft(undefined); setFileDraft(undefined); w.setError('');
  }
  async function save() {
    if (!canSave || !selected || !draft || !w.value) return;
    let payload: object;
    try {
      payload = fileDraft
        ? { document: fileDraft.file.document, credentials: fileDraft.credentials, edits: roleFileEdits(fileDraft, draft, w.value.voices), remove_resources: fileDraft.removeResources }
        : rolePayload(selected, draft, w.value.voices);
    }
    catch (e) { w.setError(e instanceof Error ? e.message : '请检查角色设置'); return; }
    const workspace = w.value;
    await w.run(async () => {
      if (selected.id && fileDraft?.removeResources?.length) {
        const answer = await Taro.showModal({ title: tr('保存角色'), content: tr('保存会替换现有角色的配置及关联资源，并影响正在使用它的设备。'), confirmText: tr('保存') });
        if (!answer.confirm || !w.alive.current) return;
      }
      if (fileDraft) {
        const result = await request<Role | null>(roleFilePath(selected.id), selected.id ? 'PUT' : 'POST', payload, undefined, 40000);
        if (!w.alive.current) return;
        const id = result?.id || selected.id;
        if (!id) throw new ApiError(-1, '未能确认导入结果，请返回角色列表核对');
        const saved: Entry = { name: draft.name, ...result, id };
        w.commit({ ...workspace, roles: [...workspace.roles.filter(role => role.id !== id), saved] });
        setFileDraft(undefined);
        devicesChanged();
        void Taro.showToast({ title: tr('角色已保存'), icon: 'success' });
        if (selected.id && result) {
          const details = { device_plugin_refs: fileDraft.source.device_plugin_refs, ...saved };
          setSelected(details); setDraft(draftOf(details));
        }
        else await showRole(saved);
        return;
      }
      const result = await request<Role>('/v1/ai/roles' + (selected.id ? '/' + encodeURIComponent(selected.id) : ''), selected.id ? 'PUT' : 'POST', payload);
      const id = result.id || selected.id;
      if (!id) throw new Error('保存结果暂不可用，请重新加载角色列表');
      const saved: Entry = { ...selected, ...payload, ...result, id };
      w.commit({ ...w.value!, roles: selected.id ? w.value!.roles.map(r => r.id === id ? saved : r) : [...w.value!.roles, saved] }); devicesChanged();
      if (w.alive.current) { setSelected(saved); setDraft(draftOf(saved)); void Taro.showToast({ title: tr("角色已保存"), icon: 'success' }); }
    });
  }
  function roleFilePath(id: string) {
    return '/v1/ai/roles' + (id ? '/' + encodeURIComponent(id) : '') + '/import';
  }
  async function useRole(role: Entry) {
    if (!w.device || !w.value || role.unavailable) return;
    await w.run(async () => {
      const answer = await Taro.showModal({ title: tr("切换 AI 角色"), content: `为此设备使用“${role.name || '未命名角色'}”？`, confirmText: tr("切换") });
      if (!answer.confirm || !w.alive.current) return;
      await request(url(w.device!.device_id), role.preset ? 'DELETE' : 'PUT', role.preset ? undefined : { role_id: role.id });
      w.commit({ ...w.value!, binding: { ...w.value!.binding, role_id: role.preset ? '' : role.id } }); setRecentID(''); devicesChanged();
    });
  }
  async function exportRole(role: Entry) {
    await w.run(async () => {
      const answer = await Taro.showModal({
        title: tr('导出角色配置'),
        content: tr(roleFileScope),
        confirmText: tr('导出'),
      });
      if (!answer.confirm || !w.alive.current) return;
      const { document } = await request<{ document: string }>('/v1/ai/roles/' + encodeURIComponent(role.id) + '/export', 'GET', undefined, undefined, 30000);
      if (!w.alive.current) return;
      const result = await saveRoleFile(document, role.id);
      if (w.alive.current && result !== 'cancelled') {
        void Taro.showToast({ title: tr(result === 'downloaded' ? '已导出' : '已分享'), icon: 'success' });
      }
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
      try {
        const document = await chooseChatRoleFile();
        if (document && w.alive.current) {
          setRoleFile(previewRoleFile(document));
          setCredentials({});
        }
      } catch (error) {
        if (w.alive.current) {
          setRoleFile(undefined);
          setCredentials({});
        }
        throw error;
      }
    });
  }
  async function importRole() {
    if (!roleFile || !selected || !w.value) return;
    const roleNames = new Set(w.value.roles.map(role => role.name || ''));
    await w.run(async () => {
      setSubmitting(true);
      try {
        const result = await request<Role & { resource_issues?: RoleResourceIssue[] }>(roleFilePath(selected.id) + '/preview', 'POST', { document: roleFile.document, credentials }, undefined, 40000);
        if (!w.alive.current) return;
        if (!result) throw new ApiError(-1, '角色详情暂不可用，请重新加载');
        const { resource_issues, ...settings } = result;
        const source = { ...settings, id: selected.id };
        const initial = draftOf(source);
        setFileDraft({ file: roleFile, credentials, source, initial, resourceIssues: resource_issues });
        setCheckedIssues([]);
        setIssuesOpen(false);
        setDraft({ ...initial, name: importedRoleName(initial.name, roleNames) });
        closeImport();
      } finally {
        if (w.alive.current) setSubmitting(false);
      }
    });
  }
  async function recheckDraft(removeSelected: boolean) {
    if (!selected || !fileDraft) return;
    const chosen = removeSelected
      ? (fileDraft.resourceIssues || []).filter(item => checkedIssues.includes(resourceKey(item))).map(({ kind, id }) => ({ kind, id }))
      : [];
    if (removeSelected && !chosen.length) return;
    await w.run(async () => {
      if (chosen.length) {
        const answer = await Taro.showModal({ title: tr('从草稿移除关联'), content: tr('仅移除已选的草稿关联。保存前，已有角色和设备配置保持原样。'), confirmText: tr('移除') });
        if (!answer.confirm || !w.alive.current) return;
      }
      const removeResources = [...(fileDraft.removeResources || []), ...chosen];
      const result = await request<Role & { resource_issues?: RoleResourceIssue[] }>(
        roleFilePath(selected.id) + '/preview', 'POST', {
          document: fileDraft.file.document, credentials: fileDraft.credentials, remove_resources: removeResources,
        }, undefined, 40000);
      if (!w.alive.current) return;
      const { resource_issues, ...settings } = result;
      const source = { ...settings, id: selected.id };
      setFileDraft({ ...fileDraft, source, initial: draftOf(source), removeResources, resourceIssues: resource_issues });
      setDraft(current => current && {
        ...current,
        knowledge: chosen.some(item => item.kind === 'kb' && item.id === current.knowledge) ? '' : current.knowledge,
        mcp: current.mcp.filter(id => !chosen.some(item => (item.kind === 'mcp' || item.kind === 'global_mcp') && item.id === id)),
        plugins: current.plugins.filter(id => !chosen.some(item => item.kind === 'device_plugin' && item.id === id)),
      });
      setCheckedIssues([]);
      if (!resource_issues?.length) setIssuesOpen(false);
    });
  }
  async function remove(role: Entry) {
    if (!w.value || role.preset || role.id === active) return;
    const previousError = w.error;
    await w.run(async () => {
      const warning = tr('确定删除“{name}”？删除后不能恢复。').replace('{name}', () => role.name || tr('未命名角色'));
      const answer = await Taro.showModal({ title: tr("删除角色"), content: dirty ? warning + '\n' + tr('未保存的修改也会丢弃。') : warning, confirmText: tr("删除"), confirmColor: '#fa5151' });
      if (!w.alive.current) return;
      if (!answer.confirm) { w.setError(previousError); return; }
      await request('/v1/ai/roles/' + encodeURIComponent(role.id), 'DELETE');
      w.commit({ ...w.value!, roles: w.value!.roles.filter(r => r.id !== role.id) }); devicesChanged();
      if (w.alive.current) { setSelected(undefined); setDraft(undefined); setFileDraft(undefined); void Taro.showToast({ title: tr("角色已删除"), icon: 'success' }); }
    });
  }
  useEffect(() => {
    if (process.env.TARO_ENV === 'h5') {
      if (!dirty && !copyPending) return;
      const warn = (event: BeforeUnloadEvent) => { event.preventDefault(); event.returnValue = ''; };
      window.addEventListener('beforeunload', warn);
      return () => window.removeEventListener('beforeunload', warn);
    }
    if (copyPending || dirty) void Taro.enableAlertBeforeUnload({ message: tr(copyPending ? '正在创建副本，确定离开？' : '角色修改尚未保存，确定离开？') });
    else void Taro.disableAlertBeforeUnload();
    return () => { void Taro.disableAlertBeforeUnload(); };
  }, [dirty, copyPending]);
  useEffect(() => {
    if (process.env.TARO_ENV !== 'h5' || !importing) return;
    const handleEscape = (event: KeyboardEvent) => {
      if (event.key === 'Escape' && !w.busy) closeImport();
    };
    window.addEventListener('keydown', handleEscape);
    return () => window.removeEventListener('keydown', handleEscape);
  }, [importing, w.busy]);
  const draftPlugins = fileDraft?.file.plugins.filter(plugin =>
    !fileDraft.resourceIssues?.some(issue => issue.kind === 'device_plugin' && issue.id === plugin.id) &&
    !fileDraft.removeResources?.some(ref => ref.kind === 'device_plugin' && ref.id === plugin.id));
  const credentialsMissing = roleFile?.credentialFields.some(path => !credentials[path]?.trim());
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
      const answer = await Taro.showModal({ title: tr("切换 AI 角色"), content: `为此设备使用“${name}”？`, confirmText: tr("切换") });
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
        {choices.using_default ? <Action disabled={w.busy} onClick={() => void choose('assigned')}>{tr('切换')}</Action> :
          <Text className='settings-current'>{tr('✓ 使用中')}</Text>}
      </View>}
      {choices.default_name && <View className='settings-row'>
        <Text className='role-name'>{choices.default_name}</Text>
        {choices.using_default ? <Text className='settings-current'>{tr('✓ 使用中')}</Text> :
          <Action disabled={w.busy} onClick={() => void choose('default')}>{tr('切换')}</Action>}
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
    {!importing && <><Notice error>{w.error}</Notice><Notice error>{w.value?.voiceError}</Notice></>}
    {!importing && fileDraft && (blockedDraft ? <View className='card role-resource-issues'>
      <View className='row between'>
        <Text className='error'>{tr('有 {count} 项关联资源不可用').replace('{count}', String(fileDraft.resourceIssues?.length))}</Text>
        <Action secondary ariaLabel={tr(issuesOpen ? '收起资源详情' : '查看并处理资源')} disabled={w.busy}
          onClick={() => setIssuesOpen(!issuesOpen)}>{tr(issuesOpen ? '收起资源详情' : '查看并处理资源')}</Action>
      </View>
      {issuesOpen && <>
        <ScrollView scrollY className='role-resource-issue-list'>
          <CheckboxGroup onChange={event => setCheckedIssues(event.detail.value)}>
            {fileDraft.resourceIssues?.map(issue => <View key={resourceKey(issue)} className='role-resource-issue'>
              <Checkbox disabled={w.busy} value={resourceKey(issue)} checked={checkedIssues.includes(resourceKey(issue))}>
                <Text>{issue.name || issue.id}</Text>
              </Checkbox>
              <Text className='muted'>{issue.message}</Text>
            </View>)}
          </CheckboxGroup>
        </ScrollView>
        <View className='row role-resource-issue-actions'>
          <Action disabled={w.busy} onClick={() => setCheckedIssues(checkedIssues.length === issueKeys.length ? [] : issueKeys)}>
            {tr(checkedIssues.length === issueKeys.length ? '取消全选' : '全选')}
          </Action>
          <Action disabled={w.busy} onClick={() => void recheckDraft(false)}>{tr('重新校验资源')}</Action>
          <Action disabled={w.busy || !checkedIssues.length} onClick={() => void recheckDraft(true)}>{tr('从草稿移除关联')}</Action>
        </View>
      </>}
    </View> : <Notice>{tr('已导入到草稿，点击「保存」后生效。')}</Notice>)}
    {!importing && !!fileDraft?.removeResources?.length &&
      <Notice>{tr('已从草稿移除 {count} 项关联，保存前已有角色保持原样。').replace('{count}', String(fileDraft.removeResources.length))}</Notice>}
    {!selected.preset && <View className={'card role-file-tools ' + (selected.id ? 'role-file-edit' : 'role-file-create')}>
      <Text className='label'>{tr(selected.id ? '角色配置文件' : '已有角色配置文件？')}</Text>
      <View className='role-file-actions'>
        <Action secondary disabled={w.busy} onClick={() => { w.setError(''); setImporting(true); }}>{tr(selected.id ? '导入角色配置' : '从文件导入')}</Action>
      </View>
    </View>}
    <RoleEditor filePlugins={draftPlugins} key={selected.id || 'new'} role={fileDraft ? { ...fileDraft.source, id: selected.id } : selected} draft={draft} voices={w.value?.voices || []} busy={w.busy} patch={value => { if (!w.busy && !selected.preset) { setDraft(current => current ? { ...current, ...value } : current); } }} />
    {!!selected.id && !selected.preset && (selected.id === active
      ? <Text className='settings-footnote'>{tr('当前设备正在使用这个角色，切换到其他角色后才能删除。')}</Text>
      : <View className='role-delete-section'>
        <View className='card'><Button className='role-delete-button' disabled={w.busy} onClick={() => void remove(selected)}>{tr('删除角色')}</Button></View>
        <Text className='settings-footnote'>{tr('删除后不能恢复。')}</Text>
      </View>)}
    {importing && <View className='mask' onClick={() => { if (!w.busy) closeImport(); }}>
      <View className='sheet role-file-sheet' role='dialog' ariaLabel={tr('导入角色配置')} onClick={event => event.stopPropagation()}>
        <View className='role-file-header'>
          <Text className='title'>{tr('导入角色配置')}</Text>
          <Button className='action role-file-close' ariaLabel={tr('关闭')} disabled={w.busy} onClick={closeImport}>×</Button>
        </View>
        <View className='role-file-body'>
          <Text className='muted'>{tr(selected.id ? '导入会覆盖当前编辑的角色配置，点击「保存」后生效。' : '导入会填充新角色的草稿，点击「保存」后创建角色。')}</Text>
          {roleFile ? <View className='role-file-picked'>
            <Text className='role-file-preview'>{tr('文件角色：') + roleFile.name}</Text>
            <Button className='action role-file-reselect' disabled={w.busy} onClick={chooseImportFile}>{tr('重新选择')}</Button>
          </View> : <>
            <Action secondary disabled={w.busy} onClick={chooseImportFile}>{tr('选择 JSON 文件')}</Action>
            <Text className='muted'>{tr('网页从本机选择，小程序从微信聊天文件中选择，文件不超过 256 KiB。')}</Text>
          </>}
          <Notice error>{w.error}</Notice>
          {!!roleFile?.credentialFields.length && <Text className='label'>{tr('需要重新填写的服务凭据')}</Text>}
          {roleFile && <CredentialInputs file={roleFile} values={credentials} setValues={setCredentials} disabled={w.busy}/>}
          {credentialsMissing && <Text className='muted'>{tr('填写全部服务凭据后才能导入')}</Text>}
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
          <Action primary disabled={w.busy || !roleFile || credentialsMissing} onClick={() => void importRole()}>{tr(submitting ? '校验中…' : '导入到草稿')}</Action>
        </View>
      </View>
    </View>}
  </View>;
  return <View className='page content-page settings-page library-page'>
    <View className='library-hero'><DevicePageHeading title='AI 角色' device={w.device}/>
      <Button className='action primary library-create' disabled={w.busy || !w.value || !!copyFields} onClick={() => void edit()}>{tr('＋ 创建角色')}</Button>
    </View>
    {!copyFields && <Notice error>{w.error}</Notice>}<Notice error>{w.value?.voiceError}</Notice>
    <Notice>{w.busy && !w.value ? tr('正在加载角色…') : ''}</Notice>
    {(w.error || w.value?.voiceError) && !copyFields && !unconfirmedCopy && <Action disabled={w.busy} onClick={() => void w.refresh()}>{tr('重新加载角色列表')}</Action>}
    {unconfirmedCopy && <View className='card'>
      <Notice error>{tr('未能确认是否已创建「{name}」').replace('{name}', () => unconfirmedCopy)}</Notice>
      {copyCheck && <Notice>{tr(copyCheck === 'found' ? '列表中有同名角色，请打开详情核对。' : '列表中暂未找到同名角色，请联系管理员核对创建结果。')}</Notice>}
      <Action disabled={w.busy || !w.device} onClick={() => void checkCopy()}>{tr('核对角色列表')}</Action>
      {copyCheck && <Action disabled={w.busy} onClick={() => void resolveCopy()}>{tr('已核对，继续')}</Action>}
    </View>}
    {recent && <View className='library-feedback' aria-live='polite'>
      <Text>{tr('已创建「{name}」').replace('{name}', () => recent.name || '')}</Text>
      <Button className='action library-edit-copy' disabled={w.busy} onClick={() => void edit(recent)}>{tr('编辑副本')} →</Button>
    </View>}
    {w.value && <RoleLibrary roles={w.value.roles} active={active} busy={w.busy || !!copyFields} copyBlocked={!!unconfirmedCopy} copying={copying} search={search} setSearch={setSearch}
      edit={edit} duplicate={duplicate} exportFile={exportRole} switchTo={useRole} reload={() => void w.refresh()}/>}
    <Text className='settings-footnote'>{tr('点角色名称查看设置。切换角色仅对当前设备生效。')}</Text>
    {copyPending && <CopyProgress/>}
    {copyFields && <Sheet title={tr('创建副本')} busy={w.busy} onClose={() => { setCopyFields(undefined); setCredentials({}); w.setError(''); }}>
      <Text>{tr('请填写副本使用的服务凭据。')}</Text>
      <CredentialInputs file={copyFields.file} values={credentials} setValues={setCredentials} disabled={w.busy}/>
      <Notice error>{w.error}</Notice>
      <Action primary disabled={w.busy || copyFields.file.credentialFields.some(key => !credentials[key]?.trim())}
        onClick={() => void w.run(() => createCopy(copyFields.source, copyFields.file, credentials))}>{tr('创建副本')}</Action>
    </Sheet>}
  </View>;
}

function CredentialInputs({ file, values, setValues, disabled }: {
  file: RoleFile; values: Record<string, string>; setValues: React.Dispatch<React.SetStateAction<Record<string, string>>>; disabled: boolean;
}) {
  return <>{file.credentialFields.map(path => {
    const label = tr(roleFileCredentialLabel(path));
    const value = values[path] || '';
    const onChange = (next: string) => setValues(current => ({ ...current, [path]: next }));
    return path.endsWith('/private_key')
      ? <View className='field' key={path}>
        <Text className='label'>{label}</Text>
        <Textarea className='textarea' ariaLabel={label} value={value} disabled={disabled}
          onInput={event => onChange(event.detail.value)} maxlength={-1}/>
      </View>
      : <Field key={path} label={label} value={value} disabled={disabled} password onChange={onChange}/>;
  })}</>;
}
