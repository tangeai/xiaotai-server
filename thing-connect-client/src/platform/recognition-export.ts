import Taro from '@tarojs/taro';

function decodeUTF8(data: ArrayBuffer): string {
  const bytes = new Uint8Array(data);
  try {
    return decodeURIComponent(Array.from(bytes, b => '%' + b.toString(16).padStart(2, '0')).join(''));
  } catch {
    return String.fromCharCode(...bytes);
  }
}

const EXPORT_PDF_PATTERN = /^meeting-[a-zA-Z0-9._-]+\.pdf$/;

function isUserCancel(error: unknown): boolean {
  const msg = typeof error === 'object' && error !== null
    ? String((error as { errMsg?: unknown; message?: unknown }).errMsg || (error as { message?: unknown }).message || '')
    : String(error || '');
  return /\bcancel\b/i.test(msg);
}

function cleanupOldExportPDFs(fs: Taro.FileSystemManager, dir: string, keepName: string) {
  try {
    const entries = fs.readdirSync(dir);
    for (const name of entries) {
      if (name !== keepName && EXPORT_PDF_PATTERN.test(name)) {
        try { fs.unlinkSync(`${dir}/${name}`); } catch { /* Best-effort cleanup of stale exports. */ }
      }
    }
  } catch {
    /* Ignore directory read failures when cleaning up stale exports. */
  }
}

export async function saveExportFile(data: ArrayBuffer, filename: string, _mimeType: string, format: 'pdf' | 'md' | 'txt') {
  if (format === 'pdf') {
    const dir = Taro.env.USER_DATA_PATH;
    if (!dir) throw new Error('当前环境不支持导出 PDF 文件');
    const fs = Taro.getFileSystemManager();
    const safeName = filename.replace(/[^a-zA-Z0-9._-]/g, '_') || `meeting-${Date.now()}.pdf`;
    cleanupOldExportPDFs(fs, dir, safeName);
    const filePath = `${dir}/${safeName}`;
    fs.writeFileSync(filePath, data);
    try {
      await Taro.openDocument({ filePath, fileType: 'pdf', showMenu: true });
    } catch (error) {
      try { fs.unlinkSync(filePath); } catch { /* Ignore cleanup failure on openDocument error. */ }
      throw error;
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
    try {
      await wxApi.shareFileMessage({ filePath: res.tempFilePath, fileName: filename });
    } catch (error) {
      if (isUserCancel(error)) return;
      throw error;
    }
    return;
  }
  await Taro.showToast({ title: '录音已下载到临时目录', icon: 'none' });
}

export async function downloadRemoteImage(url: string, _filename: string) {
  const res = await Taro.downloadFile({ url });
  if (res.statusCode !== 200 || !res.tempFilePath) {
    throw new Error('下载原图失败，请检查小程序 downloadFile 合法域名配置');
  }
  try {
    await Taro.saveImageToPhotosAlbum({ filePath: res.tempFilePath });
    await Taro.showToast({ title: '已保存到相册', icon: 'none' });
  } catch (error) {
    if (isUserCancel(error)) return;
    throw new Error('保存图片失败，请在小程序设置中允许访问相册');
  }
}
