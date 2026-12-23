import type { StreamProfile } from './session';

export function presentation(profile?: StreamProfile) {
  const value = profile?.aspect_ratio;
  let ratio = 16 / 9;
  if (typeof value === 'number' && Number.isFinite(value) && value > 0) ratio = value;
  if (typeof value === 'string') {
    const match = /^(\d+):(\d+)$/.exec(value.trim());
    if (match && +match[1] >= 1 && +match[1] <= 9999 && +match[2] >= 1 && +match[2] <= 9999) ratio = +match[1] / +match[2];
    else if (Number.isFinite(Number(value)) && Number(value) > 0) ratio = Number(value);
  }
  const rotation = typeof profile?.camera_rotation === 'number' && [0, 90, 180, 270].includes(profile.camera_rotation) ? profile.camera_rotation : 0;
  const swap = rotation === 90 || rotation === 270, displayRatio = swap ? 1 / ratio : ratio;
  const fit = profile?.object_fit === 'fill' || profile?.object_fit === 'cover' ? profile.object_fit : 'contain';
  const canvas = {
    width: swap ? `${100 / displayRatio}%` : '100%',
    height: swap ? `${100 * displayRatio}%` : '100%',
    transform: `translate(-50%, -50%) rotate(${rotation}deg) scaleX(${profile?.hor_mirror === true ? -1 : 1}) scaleY(${profile?.vert_mirror === true ? -1 : 1})`,
  };
  return {
    fit,
    box: { aspectRatio: displayRatio, '--display-ratio': displayRatio },
    // The WASM buffer dimensions need not match the stream. Fit the box once.
    wasmCanvas: { ...canvas, objectFit: 'fill' },
    nativeCanvas: { ...canvas, objectFit: fit },
  } as const;
}
