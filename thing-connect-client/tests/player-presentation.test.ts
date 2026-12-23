import assert from 'node:assert/strict';
import test from 'node:test';
import { presentation } from '../player/presentation.ts';

test('stream aspect ratio accepts positive values and bounded W:H pairs', () => {
  const fallback = 16 / 9;
  assert.equal(presentation().box.aspectRatio, fallback);
  for (const [aspect_ratio, expected] of [
    ['16:9', fallback], [' 4:3 ', 4 / 3], ['9:16', 9 / 16], [1.5, 1.5], ['0.25', 0.25],
    ['1:9999', 1 / 9999], ['9999:1', 9999],
  ] as const) {
    assert.deepEqual(presentation({ aspect_ratio }).box, { aspectRatio: expected, '--display-ratio': expected });
  }
  for (const aspect_ratio of [0, -1, NaN, Infinity, null, true, '', 'abc', '-1', 'Infinity',
    '0:1', '1:0', '10000:1', '1:10000', '3.5:2', '1:2:3']) {
    assert.equal(presentation({ aspect_ratio }).box.aspectRatio, fallback);
  }
});

test('only native frames use object-fit inside the fitted box', () => {
  for (const object_fit of [undefined, 'contain', 'fill', 'cover', 'none', 42]) {
    const style = presentation({ object_fit });
    const fit = object_fit === 'cover' || object_fit === 'fill' ? object_fit : 'contain';
    assert.equal(style.fit, fit);
    assert.equal(style.wasmCanvas.objectFit, 'fill');
    assert.equal(style.nativeCanvas.objectFit, fit);
  }
});

test('rotation swaps display axes and preserves each mirror combination', () => {
  for (const camera_rotation of [0, 90, 180, 270, 45, '90']) {
    for (const hor_mirror of [true, false]) {
      for (const vert_mirror of [true, false]) {
        const style = presentation({ aspect_ratio: '4:3', camera_rotation, hor_mirror, vert_mirror });
        const angle = typeof camera_rotation === 'number' && camera_rotation !== 45 ? camera_rotation : 0;
        const swap = angle === 90 || angle === 270;
        const ratio = swap ? 3 / 4 : 4 / 3;
        assert.deepEqual(style.box, { aspectRatio: ratio, '--display-ratio': ratio });
        for (const canvas of [style.nativeCanvas, style.wasmCanvas]) {
          assert.equal(canvas.width, swap ? `${100 / ratio}%` : '100%');
          assert.equal(canvas.height, swap ? '75%' : '100%');
          assert.equal(canvas.transform, `translate(-50%, -50%) rotate(${angle}deg) scaleX(${hor_mirror ? -1 : 1}) scaleY(${vert_mirror ? -1 : 1})`);
        }
      }
    }
  }
});
