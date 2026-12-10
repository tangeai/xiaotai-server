import { tr } from '../../platform/translate';
import { Documents } from '../../platform/knowledge-documents';
import Taro from '@tarojs/taro';
import { Button } from '../../platform/button';
import { Switch, Text, View } from '@tarojs/components';
import { useEffect, useRef, useState } from 'react';
import { Action, Notice, Sheet } from '../../components/ui';
import { errorText, request } from '../../services/api';
import { ResourceEditor, resourcePaths, resourceTitles, type Kind } from './resource-editor';
import { previewRoleFile, type PluginConfig, type PluginSnapshot } from './role-file';
import { PluginDocumentation } from './plugin-documentation';
import { RoleEditControl } from './readonly-control';

type Reference = { id: string; name?: string; enabled?: boolean };
type Props = { kind: Kind; selected: string[]; change(ids: string[]): void; disabled: boolean; readonly: boolean; names?: Reference[]; roleId?: string; filePlugins?: PluginSnapshot[] };

export function RoleResources({ kind, selected, change, disabled, readonly, names = [], roleId, filePlugins }: Props) {
  const [expanded, setExpanded] = useState(false);
  const [owned,setOwned]=useState<Reference[]>([]), [shared,setShared]=useState<Reference[]>([]);
  const [error,setError]=useState(''), [busy,setBusy]=useState(false), [editing,setEditing]=useState<{id?:string}>();
  const [detail, setDetail] = useState<{name?: string; description?: string; id: string}>();
  const [snapshots, setSnapshots] = useState<PluginSnapshot[]>([]);
  const [snapshotError, setSnapshotError] = useState('');
  const [retry, setRetry] = useState(0);
  const [pluginDetail, setPluginDetail] = useState<PluginConfig>();
  const [catalogReady, setCatalogReady] = useState(false);
  const needsSnapshot = kind === 'plugins' && expanded && catalogReady && !filePlugins &&
    selected.some(id => !owned.some(item => item.id === id));
  useEffect(() => {
    let current = true;
    setSnapshots([]);
    setSnapshotError('');
    if (needsSnapshot && roleId) {
      // The role export contains the authorized, redacted configuration of linked
      // plugins, including ones outside the user's resource management catalog.
      request<{ document: string }>('/v1/ai/roles/' + encodeURIComponent(roleId) + '/export', 'GET', undefined, undefined, 40000)
        .then(result => { if (current) setSnapshots(previewRoleFile(result.document).plugins); })
        .catch(e => { if (current) setSnapshotError(errorText(e)); });
    }
    return () => { current = false; };
  }, [roleId, needsSnapshot, retry]);
  const alive=useRef(true), locked=useRef(false);
  const title=tr(resourceTitles[kind]), path=resourcePaths[kind];
  async function showGlobalTool(id: string) {
    if (locked.current) return;
    locked.current = true;
    setBusy(true);
    setError('');
    try {
      const item = await request<{id: string; name?: string; description?: string}>('/v1/ai/mcp/tools/' + encodeURIComponent(id));
      if (alive.current) setDetail(item);
    } catch (e) {
      if (alive.current) setError(errorText(e));
    } finally {
      locked.current = false;
      if (alive.current) setBusy(false);
    }
  }
  async function load() {
    locked.current=true; setBusy(true); setError('');
    try {
      const read=async (url:string,set:(items:Reference[])=>void) => {
        const data=await request<{items:Reference[]|null}>(url);
        if(alive.current)set(data.items || []);
      };
      const reads=[read(path,setOwned)];
      if(kind==='mcp') reads.push(read('/v1/ai/mcp/tools',setShared));
      const results=await Promise.allSettled(reads);
      for(const result of results) if(result.status==='rejected') throw result.reason;
    } catch(e) {if(alive.current)setError(errorText(e));}
    finally {locked.current=false;if(alive.current){setBusy(false);setCatalogReady(true);}}
  }
  useEffect(()=>{alive.current=true;void load();return ()=>{alive.current=false;};},[]);
  async function remove(item:Reference) {
    if(locked.current || disabled)return;
    locked.current=true;setBusy(true);setError('');
    try {
      const answer=await Taro.showModal({title:tr('删除') + ' ' + title,content:tr('确定删除“') + (item.name || item.id) + tr('”？删除前请确认其他角色的引用。'),confirmText:tr("删除"),confirmColor:'#fa5151'});
      if(!answer.confirm || !alive.current)return;
      await request(path+'/'+encodeURIComponent(item.id),'DELETE');
      if(alive.current){setOwned(rows=>rows.filter(r=>r.id!==item.id));change(selected.filter(id=>id!==item.id));}
    } catch(e){if(alive.current)setError(errorText(e));}
    finally {locked.current=false;if(alive.current)setBusy(false);}
  }
  async function showPlugin(id: string, snapshot?: PluginConfig) {
    if (snapshot) { setPluginDetail(snapshot); return; }
    if (locked.current) return;
    locked.current = true;
    setBusy(true);
    setError('');
    try {
      const config = await request<PluginConfig>(path + '/' + encodeURIComponent(id));
      if (alive.current) setPluginDetail(config);
    } catch (e) {
      if (alive.current) setError(errorText(e));
    } finally {
      locked.current = false;
      if (alive.current) setBusy(false);
    }
  }
  async function manageTool(item: Reference) {
    if (disabled || locked.current) return;
    const choice = await Taro.showActionSheet({ itemList: [tr('编辑工具'), tr('删除工具')] }).catch(() => undefined);
    if (!choice || !alive.current) return;
    if (choice.tapIndex === 0) setEditing({ id: item.id });
    else if (choice.tapIndex === 1) await remove(item);
  }
  const catalog=new Map([...names,...shared,...owned].map(r=>[r.id,r]));
  const ids=readonly ? selected : [...new Set([...catalog.keys(),...(filePlugins ?? snapshots).map(plugin => plugin.id),...selected])];
  return <View className={'card role-resource-group' + (kind === 'mcp' ? ' role-tool-list' : '')}>
    <Button className='resource-disclosure' aria-expanded={expanded} onClick={() => setExpanded(open => !open)}>
      <Text className='resource-title'>{title}</Text><Text className='resource-summary'>{tr("已选")} {selected.length}</Text>
      <View className={'settings-chevron' + (expanded ? ' disclosure-open' : '')} ariaHidden />
    </Button>
    {expanded && <>{!readonly && <View className='row role-resource-heading'><Action ariaLabel={tr("新建") + title} disabled={busy || disabled} onClick={()=>setEditing({})}>＋ {tr("新建")}</Action></View>}
    {ids.map(id=>{
      const item=catalog.get(id), on=selected.includes(id);
      const manageable=!readonly && owned.some(r=>r.id===id);
      const toolLink = kind === 'mcp' && item && (manageable || shared.some(tool => tool.id === id));
      const snapshot = (filePlugins ?? snapshots).find(plugin => plugin.id === id)?.config;
      const pluginName = snapshot?.name || item?.name || tr("设备插件名称待确认");
      const label = kind === 'plugins' ? pluginName : item?.name || id;
      return <View className='role-resource-item' key={id}>
        <View className='row between'>
          {kind === 'plugins' ? <Button className='settings-link role-tool-link' ariaLabel={tr('查看插件配置') + ' · ' + pluginName}
            disabled={busy || (!snapshot && !owned.some(plugin => plugin.id === id))}
            onClick={() => void showPlugin(id, snapshot)}>
            <Text className='role-tool-name'>{pluginName}</Text><View className='settings-chevron' ariaHidden />
          </Button> : toolLink ? <Button className='settings-link role-tool-link' disabled={busy || (disabled && !readonly)}
            ariaLabel={(manageable ? tr("管理工具 ") : tr("查看工具 ")) + (item.name || id)}
            onClick={() => manageable ? void manageTool(item) : void showGlobalTool(id)}>
            <Text className='role-tool-name'>{item.name || id}</Text><View className='settings-chevron' ariaHidden />
          </Button> : <Text className='device-page-name'>{item?.name || id}</Text>}
          <RoleEditControl readonly={readonly} label={label} value={on}>
            <Switch ariaLabel={label} color='#07c160' checked={on} disabled={disabled || busy || (!on && item?.enabled===false)}
              onChange={e=>change(e.detail.value ? kind==='knowledge' ? [id] : [...new Set([...selected,id])] : selected.filter(v=>v!==id))}/>
          </RoleEditControl>
        </View>
        {manageable && kind !== 'mcp' && <View className='row'><Action disabled={disabled || busy} onClick={()=>setEditing({id})}>{tr("编辑")}</Action>
          <Action danger disabled={disabled || busy} onClick={()=>void remove(item!)}>{tr("删除")}</Action></View>}
      </View>;
    })}
    {!ids.length && !error && <Text className='muted'>{busy?tr("正在加载…"):tr("暂无")+title}</Text>}
    {snapshotError && <><Notice error>{snapshotError}</Notice><Action onClick={() => setRetry(attempt => attempt + 1)}>{tr('重新加载插件配置')}</Action></>}
    <Notice error>{error}</Notice>{error && <Action disabled={busy} onClick={()=>void load()}>{tr("重新加载")}{title}</Action>}
    {process.env.TARO_ENV === 'h5' && kind === 'knowledge' && selected[0] && <Documents key={selected[0]} index={selected[0]} readonly={readonly || disabled} />}</>}
    {pluginDetail && <PluginDocumentation plugin={pluginDetail} close={() => setPluginDetail(undefined)} />}
    {detail && <Sheet title={detail.name || detail.id} onClose={() => setDetail(undefined)}>
      <Text>{detail.description || tr("暂无描述")}</Text><Text className='muted'>{tr("工具 ID ·")}{detail.id}</Text>
    </Sheet>}
    {editing && <ResourceEditor kind={kind} id={editing.id} close={()=>setEditing(undefined)} saved={id=>{
      if(kind==='knowledge' && id && !editing.id)change([id]);
      setEditing(undefined);void load();
    }}/>}
  </View>;
}
