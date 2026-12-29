import type { Connection, Output } from './session.ts';

const headerSize = 12;
const isJpeg = (codec: number) => codec === 0x41 || codec === 0x4f;

// Parse the declared TiRTC payload, skipping JPEG segments such as EXIF thumbnails.
// Ignore incomplete frames. Only a known change of format sends us back to the SDK.
function jpeg422(data: ArrayBuffer, streamId: number) {
  const b = new Uint8Array(data);
  if (b.length <= headerSize || b[0] !== streamId) return;
  if (!isJpeg(b[1])) return null;
  const view = new DataView(data);
  const end = headerSize + view.getUint32(8);
  if (end > b.length || b[headerSize] !== 0xff || b[headerSize + 1] !== 0xd8) return;
  let p = headerSize + 2;
  while (p + 4 <= end && b[p] === 0xff) {
    while (p < end && b[p] === 0xff) p++;
    const marker = b[p++];
    if (p + 2 > end || marker === 0xda || marker === 0xd9) return;
    const size = view.getUint16(p);
    if (size < 2 || p + size > end) return;
    if (marker === 0xc0 || marker === 0xc1 || marker === 0xc2) {
      if (size !== 17 || b[p + 7] !== 3) return null;
      const y = b[p + 9], u = b[p + 12], v = b[p + 15];
      // 21/11/11 and 22/12/12 both mean half-width, full-height chroma.
      return u === v && (u === 0x11 || u === 0x12) && y === u + 0x10 ? b.subarray(headerSize, end) : null;
    }
    p += size;
  }
}

// The bundled renderer converts only part of the 4:2:2 chroma planes.
// Keep its WebGL output attached until the first native decode succeeds.
export function selectVideoOutput(video: Output, connection: Connection, streamId: number, first: ArrayBuffer): Output {
  if (!isJpeg(new Uint8Array(first)[1]) || typeof createImageBitmap !== 'function' || typeof document === 'undefined') return video;
  const canvas = document.querySelector<HTMLCanvasElement>('#jpeg422');
  const original = document.getElementById('canvas');
  if (!canvas || !original) return video;

  const event = `videoChannelMessage-${streamId}` as const;
  let generation = 0, decoding = false, native = false;
  let pending: Uint8Array<ArrayBuffer> | undefined;

  const reset = () => {
    generation++;
    pending = undefined;
    original.hidden = false;
    canvas.hidden = true;
    canvas.width = 0;
  };
  const resumeSDK = () => {
    reset();
    if (!native) return;
    native = false;
    video.attach();
  };
  // Bound the queue to one decode and the most recent waiting frame.
  const draw = async (bytes: Uint8Array<ArrayBuffer>) => {
    if (decoding) { pending = bytes; return; }
    const current = generation;
    decoding = true;
    let frame: ImageBitmap | undefined;
    try {
      const ctx = canvas.getContext('2d');
      if (!ctx) { if (native) resumeSDK(); return; }
      frame = await createImageBitmap(new Blob([bytes], { type: 'image/jpeg' }));
      if (current !== generation) return;
      if (canvas.width !== frame.width) canvas.width = frame.width;
      if (canvas.height !== frame.height) canvas.height = frame.height;
      ctx.drawImage(frame, 0, 0);
      if (!native) {
        video.detach();
        native = true;
        original.hidden = true;
        canvas.hidden = false;
      }
    } catch {
      if (current === generation && !pending) resumeSDK();
    } finally {
      frame?.close();
      decoding = false;
      const next = pending;
      pending = undefined;
      if (next) void draw(next);
    }
  };
  const onFrame = ({ data }: { data: ArrayBuffer }) => {
    const frame = jpeg422(data, streamId);
    if (frame) void draw(frame);
    else if (frame === null && (native || decoding)) resumeSDK();
  };
  connection.on(event, onFrame);
  onFrame({ data: first });
  return {
    attach: () => video.attach(),
    takeSnapshot() {
      if (!native) return video.takeSnapshot?.();
      // detach resets the native canvas synchronously.
      const copy = document.createElement('canvas');
      copy.width = canvas.width;
      copy.height = canvas.height;
      const context = copy.getContext('2d');
      if (!context) return;
      context.drawImage(canvas, 0, 0);
      return new Promise<{ blob: Blob; native: true } | null>(resolve =>
        copy.toBlob(blob => resolve(blob && { blob, native: true })));
    },
    detach() {
      reset();
      connection.off(event, onFrame);
      if (!native) return video.detach();
    },
  };
}
