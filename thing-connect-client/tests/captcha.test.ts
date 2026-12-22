import assert from 'node:assert/strict';
import test from 'node:test';
import fs from 'node:fs';
import vm from 'node:vm';
import { fileURLToPath } from 'node:url';
import { loadSource } from './helpers/load-source.ts';

const nativeSource = fs.readFileSync(new URL('../src/native/captcha/index.js', import.meta.url), 'utf8');

test('插件宽度采用支持的单位，不能使用百分比', () => {
  const template = fs.readFileSync(new URL('../src/native/captcha/index.wxml', import.meta.url), 'utf8');
  const width = template.match(/\bwidth="([^"]+)"/)?.[1];
  assert.match(width || '', /^(?:auto|[0-9]+(?:\.[0-9]+)?(?:px|rpx|rem)?)$/);
});

function fixture(method = 'verify', withNative = true) {
  let now = 0;
  let serial = 0;
  const timers = new Map<number, { at: number; run(): void }>();
  const clock = {
    setTimeout(run: () => void, delay: number) {
      timers.set(++serial, { at: now + delay, run });
      return serial;
    },
    clearTimeout(id: number) { timers.delete(id); },
    tick(ms: number) {
      const until = now + ms;
      for (;;) {
        const next = [...timers].sort((a, b) => a[1].at - b[1].at)[0];
        if (!next || next[1].at > until) break;
        const [id, task] = next;
        timers.delete(id);
        now = task.at;
        task.run();
      }
      now = until;
    },
  };

  let definition: any, rendered: any, cleanup: () => void, handle: any;
  const opens: string[] = [];
  const commits: boolean[] = [];
  const events: { name: string; detail: unknown }[] = [];
  const widget = method ? {
    [method]() {
      assert.equal(this, widget);
      opens.push(method);
    },
    ...(method === 'verify' ? {
      getCaptchaType: () => 'intellisense',
      popUp() { assert.fail('verify must take precedence'); },
    } : {}),
  } : undefined;

  let plugin: unknown = widget;
  vm.runInNewContext(nativeSource, { ...clock, Component(value: unknown) { definition = value; } });
  const wrapper = {
    ...definition.methods,
    data: { ...definition.data },
    selectComponent() { return plugin; },
    setData(data: { mounted: boolean }, done: () => void) {
      Object.assign(this.data, data);
      commits.push(data.mounted);
      clock.setTimeout(done, 1);
    },
    triggerEvent(name: string, detail: unknown) {
      events.push({ name, detail });
      rendered.props['on' + name[0].toUpperCase() + name.slice(1)]({ detail });
    },
  };
  const ref = { current: undefined };
  let component = withNative ? wrapper : widget;
  const { Captcha } = loadSource(fileURLToPath(new URL('../src/platform/captcha.weapp.tsx', import.meta.url)), {
    '@tarojs/taro': { __esModule: true, default: { getCurrentPages: () => [{ selectComponent: () => component }] } },
    react: {
      forwardRef: (fn: unknown) => fn,
      useLayoutEffect: (effect: () => () => void) => { cleanup = effect(); },
      useRef: () => ref,
      useImperativeHandle: (_: unknown, factory: () => unknown) => { handle = factory(); },
    },
    'react/jsx-runtime': { jsx: (type: string, props: unknown) => ({ type, props }) },
  }, clock);

  function render(id: string) {
    cleanup?.();
    rendered = Captcha({ config: { enabled: true, provider: 'yidun', public_config: { mini_program_captcha_id: id } } }, {});
  }
  definition.lifetimes.created.call(wrapper);
  definition.observers.captchaId.call(wrapper, 'fixture-id');
  render('fixture-id');
  return {
    wrapper, widget, commits, opens, events, clock, timers,
    verify: () => handle.verify(),
    setWidget(value: unknown) { plugin = value; },
    setComponent(value: any) { component = value; },
    emit(name: string, detail?: unknown, generation = wrapper.data.generation) {
      const event = { detail, currentTarget: { dataset: { generation } } };
      if (withNative) wrapper['on' + name](event);
      else rendered.props['on' + name](event);
    },
    changeId(id: string) {
      definition.observers.captchaId.call(wrapper, id);
      render(id);
    },
    detach() {
      cleanup();
      definition.lifetimes.detached.call(wrapper);
    },
  };
}

test('桥接优先使用 verify，兼容 show、popUp、popup 并保留接收者', async () => {
  for (const method of ['verify', 'show', 'popUp', 'popup']) {
    for (const withNative of [true, false]) {
      const f = fixture(method, withNative);
      const proof = f.verify();
      assert.deepEqual(f.opens, [method]);
      f.emit('Verify', [null, 'proof']);
      assert.equal((await proof).token, 'proof');
      f.detach();
    }
  }
});

const initializedPopup = { smart: false };
const cases = [
  { name: 'intellisense 优先于 smart=false', type: ' Intellisense ', data: { isInit: true, smart: false }, open: 'verify' },
  { name: 'bind 使用无感入口', type: 'bind', open: 'verify' },
  { name: 'invisible 使用无感入口', type: 'invisible', open: 'verify' },
  { name: 'jigsaw 优先于 smart=true', type: 'JIGSAW', data: { isInit: true, smart: true }, open: 'popup' },
  { name: '未知非空类型使用弹窗', type: 'future-challenge', open: 'popup' },
  { name: '空类型和 ready 使用 smart=false', type: ' ', ready: true, data: initializedPopup, open: 'popup' },
  { name: '空类型和 isInit 使用 configSmart=false', type: '', data: { isInit: true, configSmart: false }, open: 'popup' },
  { name: '空类型和 serverConfig 优先使用其 smart=false', type: '', data: { smart: true, config: { __serverConfig__: initializedPopup } }, open: 'popup' },
  { name: 'serverConfig 的 smart=true 优先于组件的 false', data: { smart: false, config: { __serverConfig__: { smart: true } } }, open: 'verify' },
  { name: '未初始化时忽略默认 false', data: { isInit: false, smart: false, configSmart: false }, open: 'verify' },
  { name: '初始化后不将字符串 false 当成布尔值', data: { isInit: true, smart: 'false' }, open: 'verify' },
  { name: '类型探测抛错后使用初始化状态', probeThrows: true, data: { isInit: true, smart: false }, open: 'popup' },
  { name: '类型探测抛错且状态未知时使用 verify', probeThrows: true, open: 'verify' },
  { name: '缺少弹窗方法时回退到 show', type: 'slider', noPopup: true, open: 'show' },
  { name: '缺少 verify 时回退到 popup', type: 'intellisense', noVerify: true, open: 'popup' },
];

for (const { name, type, ready, data, open, probeThrows, noPopup, noVerify } of cases) {
  test(name, async () => {
    const f = fixture();
    Object.assign(f.widget!, {
      data,
      getCaptchaType: type === undefined && !probeThrows ? undefined : function (this: unknown) {
        assert.equal(this, f.widget);
        if (probeThrows) throw new Error('type unavailable');
        return type;
      },
      verify: noVerify ? null : function (this: unknown) {
        assert.equal(this, f.widget);
        f.opens.push('verify');
      },
      popUp: 'not a method',
      popup: noPopup ? undefined : function (this: unknown) {
        assert.equal(this, f.widget);
        f.opens.push('popup');
      },
      show() {
        assert.equal(this, f.widget);
        f.opens.push('show');
      },
    });
    if (ready) f.emit('Ready');
    const proof = f.verify();
    assert.deepEqual(f.opens, [open]);
    f.emit('Verify', [null, 'proof']);
    assert.equal((await proof).token, 'proof');
    f.detach();
  });
}

test('弹窗调用抛错时释放等待且同一次触发不会回退到 verify', async () => {
  const f = fixture();
  Object.assign(f.widget!, {
    getCaptchaType: () => 'jigsaw',
    popUp() {
      f.opens.push('popUp');
      throw new Error('popup failed');
    },
  });
  await assert.rejects(f.verify(), /无法打开验证控件/);
  assert.deepEqual(f.opens, ['popUp']);
  assert.equal(f.timers.size, 0);
  f.detach();
});

test('排队时 init 的空类型不触发，ready 后无感才用 verify', async () => {
  const f = fixture();
  let type = '';
  f.setWidget({
    popup() { f.opens.push('popup'); },
    reset() {},
    getCaptchaType: () => type,
    verify() { f.opens.push('verify'); },
  });
  f.wrapper.cancel();
  const proof = f.verify();
  f.clock.tick(3);
  f.emit('Init');
  f.clock.tick(998);
  assert.deepEqual(f.opens, []);
  assert.deepEqual(f.events, []);
  type = 'intellisense';
  f.emit('Ready');
  assert.deepEqual(f.opens, ['verify']);
  f.emit('Verify', [null, 'ready-proof']);
  assert.equal((await proof).token, 'ready-proof');
  f.detach();
});

test('滑块 ready 后类型仍为空，仅用 popup，关闭后可再次验证', async () => {
  const f = fixture();
  let type = '';
  f.setWidget({
    popup() { f.opens.push('popup'); type = 'jigsaw'; },
    reset() { type = ''; },
    getCaptchaType: () => type,
    verify() { f.opens.push('verify'); },
  });
  f.emit('Ready');
  const closed = f.verify();
  assert.deepEqual(f.opens, ['popup']);
  f.emit('Close');
  await assert.rejects(closed, /验证已取消/);
  type = '';
  const proof = f.verify();
  f.clock.tick(3);
  f.emit('Ready');
  assert.deepEqual(f.opens, ['popup', 'popup']);
  f.emit('Verify', [null, 'slider-proof']);
  assert.equal((await proof).token, 'slider-proof');
  f.detach();
});

const mismatch = 'verify can only be invoked in intellisense mode';

test('未 ready 抢先点击和 1 秒兜底的错配只回退一次且保留票据等待', async () => {
  for (const queued of [false, true]) {
    const f = fixture();
    f.setWidget({
      popup() { f.opens.push('popup'); },
      reset() {},
      getCaptchaType: () => '',
      verify() {
        f.opens.push('verify');
        if (!queued) f.emit('Error', new Error(mismatch));
      },
    });
    if (queued) f.wrapper.cancel();
    const proof = f.verify();
    if (queued) {
      f.clock.tick(3);
      f.emit('Init');
      f.clock.tick(998);
      assert.deepEqual(f.opens, []);
      f.clock.tick(1);
      assert.deepEqual(f.opens, ['verify']);
      f.emit('Error', { errMsg: mismatch.toUpperCase() });
    }
    assert.deepEqual(f.opens, ['verify', 'popup']);
    assert.deepEqual(f.events, []);
    assert.equal(f.wrapper.data.generation, queued ? 1 : 0);
    await assert.rejects(f.verify(), /正在进行/);
    f.emit('Verify', [null, 'fallback-proof']);
    assert.equal((await proof).token, 'fallback-proof');
    f.detach();
  }
});

test('重复错配、缺少弹窗、调用抛错及一般错误立即释放等待', async () => {
  for (const failure of ['repeated', 'missing', 'throw', 'generic']) {
    const f = fixture();
    const detail = { message: failure === 'generic' ? 'network error' : mismatch };
    f.setWidget({
      getCaptchaType: () => '',
      verify() { f.opens.push('verify'); f.emit('Error', detail); },
      popup: failure === 'missing' ? undefined : () => {
        f.opens.push('popup');
        if (failure === 'throw') throw new Error('popup failed');
        f.emit('Error', mismatch);
      },
    });
    await assert.rejects(f.verify(), /人机验证加载或校验失败，请重试/);
    assert.deepEqual(f.opens, failure === 'missing' || failure === 'generic' ? ['verify'] : ['verify', 'popup']);
    assert.equal(f.events.filter(event => event.name === 'error').length, 1);
    f.detach();
  }
});

test('初始和重建期间的加载错误等待显式重试，过期事件不会影响新请求', async () => {
  const f = fixture();
  f.emit('Error');
  f.clock.tick(3000);
  assert.deepEqual(f.commits, []);
  assert.equal(f.timers.size, 0);

  const first = f.verify();
  f.clock.tick(1);
  f.emit('Error');
  await assert.rejects(first, /人机验证加载或校验失败，请重试/);
  f.clock.tick(3000);
  assert.deepEqual(f.commits, [false, true]);
  assert.deepEqual(f.opens, []);
  assert.equal(f.timers.size, 0);

  const retry = f.verify();
  f.clock.tick(3);
  f.emit('Error', undefined, 1);
  f.emit('Init');
  f.emit('Ready');
  f.clock.tick(3000);
  assert.deepEqual(f.commits, [false, true, false, true]);
  assert.deepEqual(f.opens, ['verify']);
  f.emit('Verify', [null, 'retry-proof']);
  assert.equal((await retry).token, 'retry-proof');
  f.detach();
});

test('同代插件在初始错误后就绪时可直接完成验证', async () => {
  const f = fixture();
  f.emit('Error');
  f.emit('Ready');
  const proof = f.verify();
  assert.deepEqual(f.opens, ['verify']);
  assert.deepEqual(f.commits, []);
  f.emit('Verify', [null, 'recovered-proof']);
  assert.equal((await proof).token, 'recovered-proof');
  f.detach();
});

test('滑块先错、空载荷和带错误的票据保持原验证，对象载荷才完成当前请求', async () => {
  const f = fixture();
  const first = f.verify();
  assert.deepEqual(f.opens, ['verify'], '没有 ready 的首次提交也立即触发');
  const failures = [[new Error('slider'), 'stale'], [null, ''], [null, { validate: '  ' }]];
  for (const detail of failures) f.emit('Verify', detail);
  assert.equal(f.timers.size, 1);
  await assert.rejects(f.verify(), /正在进行/);
  const success = [null, { validate: 'new-proof' }];
  f.emit('Verify', success);
  const proof = await first;
  assert.equal(proof.token, 'new-proof');
  assert.equal(proof.metadata.captcha_id, 'fixture-id');
  assert.deepEqual(f.events.map(event => event.detail), [...failures, success]);
  assert.deepEqual(f.commits, [], '成功事件先于异步重建');
  f.detach();
});

test('重建期间重复触发合并为一次，init/ready 和旧事件不会重复打开', async () => {
  const f = fixture();
  f.emit('Init', { initialized: true });
  const first = f.verify();
  f.emit('Verify', [null, 'first']);
  await first;
  const second = f.verify();
  f.wrapper.show();
  f.clock.tick(1);
  f.emit('Ready');
  f.emit('Verify', [null, 'stale'], 0);
  f.emit('Close', undefined, 0);
  f.clock.tick(2);
  f.emit('Ready');
  f.clock.tick(1200);
  assert.deepEqual(f.commits, [false, true]);
  assert.deepEqual(f.opens, ['verify', 'verify']);
  f.emit('Verify', [null, 'second']);
  assert.equal((await second).token, 'second');
  f.detach();
});

test('重建后缺少 ready 时短兜底，延迟 ready 不重复触发', async () => {
  const f = fixture();
  const first = f.verify();
  f.emit('Verify', [null, 'first']);
  await first;
  const second = f.verify();
  f.clock.tick(800);
  f.wrapper.verify();
  assert.equal(f.opens.length, 1);
  f.clock.tick(700);
  assert.equal(f.opens.length, 2);
  f.emit('Ready');
  assert.equal(f.opens.length, 2);
  f.emit('Verify', [null, 'second']);
  assert.equal((await second).token, 'second');
  f.detach();
});

test('插件 error 原样转发并立即释放，关闭后可重新触发', async () => {
  const f = fixture();
  const first = f.verify();
  const error = { code: 123, message: 'fixture' };
  f.emit('Error', error);
  await assert.rejects(first, /人机验证加载或校验失败，请重试/);
  assert.equal(f.events.at(-1)?.detail, error);
  const second = f.verify();
  f.clock.tick(3);
  f.emit('Ready');
  f.emit('Close');
  await assert.rejects(second, /验证已取消/);
  const third = f.verify();
  f.clock.tick(3);
  f.emit('Ready');
  f.emit('Verify', [null, 'third']);
  assert.equal((await third).token, 'third');
  assert.equal(f.opens.length, 3);
  f.detach();
});

test('验证码 ID 变更及卸载使旧等待、计时器和重建回调失效', async () => {
  const f = fixture();
  const old = f.verify();
  f.changeId('new-id');
  await assert.rejects(old, /验证已取消/);
  const current = f.verify();
  f.clock.tick(3);
  f.emit('Ready');
  f.emit('Verify', [null, 'old-proof'], 0);
  f.emit('Verify', [null, 'new-proof']);
  const proof = await current;
  assert.equal(proof.token, 'new-proof');
  assert.equal(proof.metadata.captcha_id, 'new-id');
  const last = f.verify();
  f.clock.tick(0);
  f.detach();
  await assert.rejects(last, /验证已取消/);
  f.clock.tick(120000);
  assert.equal(f.timers.size, 0);
  assert.deepEqual(f.commits, [false, true, false]);
});

test('缺失组件、方法抛错与超时均结束等待，超时后的旧票据无效', async () => {
  const absent = fixture('', false);
  await assert.rejects(absent.verify(), /验证控件尚未就绪/);
  const missingWidget = fixture('');
  await assert.rejects(missingWidget.verify(), /无法打开验证控件/);
  assert.equal(missingWidget.timers.size, 0);
  absent.setComponent({ verify() { throw new Error('fixture'); }, show() { assert.fail('verify threw'); } });
  await assert.rejects(absent.verify(), /无法打开验证控件/);
  assert.equal(absent.timers.size, 0);
  const f = fixture();
  const expired = f.verify();
  f.clock.tick(120000);
  await assert.rejects(expired, /验证超时/);
  const next = f.verify();
  f.emit('Verify', [null, 'expired'], 0);
  f.clock.tick(3);
  f.emit('Ready');
  f.emit('Verify', [null, 'fresh']);
  assert.equal((await next).token, 'fresh');
  f.detach();
});
