import Taro from '@tarojs/taro';
import { ApiError } from '../../services/api';

export const roleFileLimit = 256 * 1024;
export const roleFileScope = '文件保留角色配置及关联资源设置。长期记忆只迁移配置，已保存的记忆、设备绑定、会话和密钥不包含在文件中。';
export const roleFileResources = '导入会校验并关联账号可用的父角色、MCP 工具、插件和知识库。关联资源由角色共用，知识库文档留在原索引中。';

export interface RoleFile {
  document: string;
  name: string;
  credentialFields: string[];
}

export function previewRoleFile(document: string): RoleFile {
  let data: { version?: unknown; role?: { name?: unknown }; credential_fields?: unknown };
  try { data = JSON.parse(document); }
  catch { throw new ApiError(-1, '请选择有效的角色 JSON 配置文件'); }
  if (data?.version !== 1 || typeof data.role?.name !== 'string') {
    throw new ApiError(-1, '请选择版本为 1 的角色 JSON 配置文件');
  }
  const fields = data.credential_fields ?? [];
  if (!Array.isArray(fields) || fields.some(path => typeof path !== 'string' || !/^\/service_config\/config\/(?:api_key|private_key|(?:asr|llm|tts)\/provider_params\/api_key)$/.test(path))) {
    throw new ApiError(-1, '配置文件包含无法识别的服务凭据字段');
  }
  return { document, name: data.role.name, credentialFields: [...new Set<string>(fields)] };
}

export function roleFileCredentialLabel(path: string): string {
  if (path.endsWith('/private_key')) return '服务私钥（PEM）';
  if (path.includes('/asr/')) return 'ASR 服务 API 密钥';
  if (path.includes('/llm/')) return 'LLM 服务 API 密钥';
  if (path.includes('/tts/')) return 'TTS 服务 API 密钥';
  return '服务 API 密钥';
}

function cancelled(error: unknown): boolean {
  return typeof error === 'object' && error !== null && 'errMsg' in error && String(error.errMsg).includes('cancel');
}

export async function chooseChatRoleFile(): Promise<string | undefined> {
  let result: Awaited<ReturnType<typeof Taro.chooseMessageFile>>;
  try {
    result = await Taro.chooseMessageFile({ count: 1, type: 'file', extension: ['json'] });
  } catch (e) {
    if (cancelled(e)) return undefined;
    throw new ApiError(-1, '选择文件失败，请从微信聊天文件中重新选择');
  }
  const file = result.tempFiles[0];
  if (!file) return undefined;
  if (file.size > roleFileLimit) throw new ApiError(-1, '角色配置文件超过 256 KiB');
  return Taro.getFileSystemManager().readFileSync(file.path, 'utf8') as string;
}

export async function saveRoleFile(document: string, id: string): Promise<void> {
  const name = 'ai-role-' + id + '.json';
  if (process.env.TARO_ENV === 'h5') {
    const url = URL.createObjectURL(new Blob([document], { type: 'application/json' }));
    const anchor = window.document.createElement('a');
    anchor.href = url;
    anchor.download = name;
    window.document.body.append(anchor);
    anchor.click();
    anchor.remove();
    setTimeout(() => URL.revokeObjectURL(url), 1000);
    return;
  }
  const fs = Taro.getFileSystemManager();
  const path = Taro.env.USER_DATA_PATH + '/' + name;
  fs.writeFileSync(path, document, 'utf8');
  try {
    await Taro.shareFileMessage({ filePath: path, fileName: name });
  } catch (e) {
    if (!cancelled(e)) throw new ApiError(-1, '导出分享失败，请重试或使用网页下载');
  } finally {
    fs.unlink({ filePath: path });
  }
}
