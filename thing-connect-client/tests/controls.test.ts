import test from 'node:test';
import assert from 'node:assert/strict';
import { Holds, defaults, directionButton } from '../player/controls.ts';

test('independent holds have one stop per control even across input sources', () => {
  const calls: string[][] = [];
  const h = new Holds((...args) => calls.push(args));
  const up = directionButton(defaults, 'up');
  h.press('up', up, 'ArrowUp');
  h.press('up', up, 'p1');
  h.press('k2', { ...defaults.keys[1], mode: 'hold', stop_value: '0' }, 'p2');
  h.release('ArrowUp');
  assert.equal(calls.length, 2);
  h.release('p2');
  h.clear();
  h.clear();
  assert.deepEqual(
    calls.map(([id, a, , v]) => [id, a, v]),
    [
      ['up', 'hold_start', 'up'],
      ['k2', 'hold_start', '1'],
      ['k2', 'hold_stop', '0'],
      ['up', 'hold_stop', 'stop'],
    ],
  );
});
