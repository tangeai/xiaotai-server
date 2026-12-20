export async function saveExportFile(data: ArrayBuffer, filename: string, mimeType: string, _format: 'pdf' | 'md' | 'txt') {
  const link = document.createElement('a');
  const blobUrl = URL.createObjectURL(new Blob([data], { type: mimeType }));
  link.href = blobUrl;
  link.download = filename;
  document.body.appendChild(link);
  link.click();
  document.body.removeChild(link);
  setTimeout(() => URL.revokeObjectURL(blobUrl), 30000);
}

export async function downloadRemoteAudio(url: string, filename: string) {
  const link = document.createElement('a');
  link.href = url;
  link.download = filename;
  link.rel = 'noopener noreferrer';
  document.body.appendChild(link);
  link.click();
  document.body.removeChild(link);
}

export async function downloadRemoteImage(url: string, filename: string) {
  await downloadRemoteAudio(url, filename);
}
