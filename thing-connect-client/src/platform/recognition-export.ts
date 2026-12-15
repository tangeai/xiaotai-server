import Taro from '@tarojs/taro';

function decodeUTF8(data: ArrayBuffer): string {
  const bytes = new Uint8Array(data);
  try {
    return decodeURIComponent(Array.from(bytes, b => '%' + b.toString(16).padStart(2, '0')).join(''));
  } catch {
    return String.fromCharCode(...bytes);
  }
}

export async function saveExportFile(data: ArrayBuffer, filename: string, _mimeType: string, format: 'pdf' | 'md' | 'txt') {
  if (format === 'pdf') {
    const fs = Taro.getFileSystemManager();
    const safeName = filename.replace(/[^a-zA-Z0-9._-]/g, '_') || `meeting-${Date.now()}.pdf`;
    const filePath = `${Taro.env.USER_DATA_PATH}/${safeName}`;
    fs.writeFileSync(filePath, data);
    try {
      await Taro.openDocument({ filePath, fileType: 'pdf', showMenu: true });
    } finally {
      fs.unlink({ filePath });
    }
    return;
  }
  const text = decodeUTF8(data);
  await Taro.setClipboardData({ data: text });
  await Taro.showToast({ title: '文本稿已复制，可粘贴保存', icon: 'none' });
}

export async function downloadRemoteAudio(url: string, filename: string) {
  const res = await Taro.downloadFile({ url });
  if (res.statusCode !== 200 || !res.tempFilePath) {
    throw new Error('下载原始录音失败，请检查小程序 downloadFile 合法域名配置');
  }
  const wxApi = Taro as unknown as { shareFileMessage?: (opts: { filePath: string; fileName: string }) => Promise<unknown> };
  if (typeof wxApi.shareFileMessage === 'function') {
    await wxApi.shareFileMessage({ filePath: res.tempFilePath, fileName: filename });
    return;
  }
  await Taro.showToast({ title: '录音已下载到临时目录', icon: 'none' });
}
