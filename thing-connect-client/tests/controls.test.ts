import test from 'node:test';
import assert from 'node:assert/strict';
import { Holds, defaults, directionButton } from '../player/controls.ts';

test('independent holds have one stop per control even across input sources', () => {
  const calls: string[][] = [];
  const h = new Holds((id, action, field, value) => calls.push([id, action, field, value]));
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

test('single direction owner, old pointer released first, sliding and independent keys', t => {
  t.mock.timers.enable({ apis: ['setInterval'] });
  const events: string[] = [];
  const h = new Holds((id, action) => events.push(id + ':' + action));
  const up = directionButton(defaults, 'up');
  const right = directionButton(defaults, 'right');
  h.press('dpad_up', up, 'p1');
  h.press('dpad_up', up, 'ArrowUp');
  h.press('k1', { ...defaults.keys[0], mode: 'hold' }, 'p3');
  h.press('dpad_right', right, 'p2');
  h.release('p1');
  assert.equal(h.isHeld('dpad_up'), false);
  t.mock.timers.tick(200);
  h.release('p2');
  assert.equal(h.isHeld('dpad_up'), false);
  h.press('dpad_right', right, 'p4');
  h.release('ArrowUp');
  h.press('dpad_up', up, 'p4');
  h.release('p4');
  assert.equal(h.hasActive(), true);
  h.clear();
  assert.deepEqual(events, [
    'dpad_up:hold_start', 'k1:hold_start', 'dpad_right:hold_start', 'k1:hold_ping', 'dpad_right:hold_ping',
    'dpad_right:hold_stop', 'dpad_right:hold_start', 'dpad_up:hold_start', 'dpad_up:hold_stop', 'k1:hold_stop',
  ]);
  assert.equal(h.hasActive(), false);
});

test('Meta never revives an old pointer and a failed direction cannot restart on release', () => {
  const events: string[] = [];
  const h = new Holds((id, action) => events.push(id + ':' + action));
  h.press('dpad_up', directionButton(defaults, 'up'), 'p1');
  h.press('dpad_left', directionButton(defaults, 'left'), 'KeyA');
  h.press('dpad_right', directionButton(defaults, 'right'), 'KeyD');
  h.releaseKeyboard();
  h.release('p1');
  assert.deepEqual(events.splice(0), ['dpad_up:hold_start', 'dpad_left:hold_start', 'dpad_right:hold_start', 'dpad_right:hold_stop']);
  h.press('dpad_up', directionButton(defaults, 'up'), 'p1');
  h.releaseKeyboard();
  assert.ok(h.isSteering('p1'));
  h.stopControl('dpad_up');
  h.release('p1');
  assert.deepEqual(events, ['dpad_up:hold_start']);
  assert.equal(h.hasActive(), false);
});

test('same heading transfers ownership without restarting or falling back', t => {
  t.mock.timers.enable({ apis: ['setInterval'] });
  const events: string[] = [];
  const h = new Holds((id, action) => events.push(id + ':' + action));
  const up = directionButton(defaults, 'up');
  h.press('dpad_up', up, 'p1');
  h.press('dpad_up', up, 'p2');
  assert.equal(h.isSteering('p1'), false);
  assert.ok(h.isSteering('p2'));
  h.release('p2');
  assert.deepEqual(events.splice(0), ['dpad_up:hold_start', 'dpad_up:hold_stop']);
  t.mock.timers.tick(400);
  h.release('p1');
  assert.deepEqual(events, []);
});
