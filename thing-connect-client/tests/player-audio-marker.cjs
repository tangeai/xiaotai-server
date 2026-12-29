// Test-only Chromium file microphone. No getUserMedia replacement or SDK changes.
const assert = require('node:assert/strict');
const fs = require('node:fs');
const path = require('node:path');
const { chromium } = require('playwright');
const { app, routePlayer } = require('./player-transport.cjs');

function writeTone(file, hz) {
  const rate = 48000;
  const wav = Buffer.alloc(44 + rate * 2);
  wav.write('RIFF');
  wav.writeUInt32LE(wav.length - 8, 4);
  wav.write('WAVEfmt ', 8);
  wav.writeUInt32LE(16, 16);
  wav.writeUInt16LE(1, 20);
  wav.writeUInt16LE(1, 22);
  wav.writeUInt32LE(rate, 24);
  wav.writeUInt32LE(rate * 2, 28);
  wav.writeUInt16LE(2, 32);
  wav.writeUInt16LE(16, 34);
  wav.write('data', 36);
  wav.writeUInt32LE(rate * 2, 40);
  for (let i = 0; i < rate; i++)
    wav.writeInt16LE(Math.round(12000 * Math.sin(2 * Math.PI * hz * i / rate)), 44 + 2 * i);
  fs.writeFileSync(file, wav);
}

function observe() {
  localStorage.setItem('token','fixture');
  window.packets = {push() {}};
  window.total = 0;
  window.eventsSeen = 0;
  window.invalidPackets = 0;
  window.stale = 0;
  const decode = byte => {
    const a = byte ^ 0x55;
    const segment = (a >> 4) & 7;
    const mantissa = ((a & 15) << 4) + 8;
    const sample = segment ? (mantissa + 256) << (segment - 1) : mantissa;
    return a & 128 ? sample : -sample;
  };
  const bins = [500,1000].map(hz=>Array.from({length:16},(_,i)=>{
    const phase = 2*Math.PI*hz*i/8000;
    return [Math.cos(phase),Math.sin(phase)];
  }));
  function measure(payload, stats) {
    let energy = 0;
    const re = [0,0], im = [0,0];
    for (let i=0; i<payload.length; i++) {
      const value = decode(payload[i]);
      energy += value*value;
      for (let k=0; k<2; k++) {
        re[k] += value*bins[k][i%16][0];
        im[k] += value*bins[k][i%16][1];
      }
    }
    stats.samples += payload.length;
    stats.energy += energy;
    for (let k=0; k<2; k++) {
      const power = 2*(re[k]**2+im[k]**2)/payload.length;
      stats.power[k] += power;
      if (power >= energy*0.5 && energy >= payload.length*200**2) stats.hits[k]++;
    }
  }
  let windowData, firstTone;
  window.begin = () => {
    const stats = () => ({samples:0,energy:0,power:[0,0],hits:[0,0]});
    windowData = {start:performance.now(),packets:0,invalid:0,maxGap:0,real:stats(),silent:stats(),replay:stats()};
  };
  window.finish = () => {
    const w = windowData;
    windowData = null;
    w.end = performance.now();
    for (const s of [w.real,w.silent,w.replay]) {
      s.rms = Math.sqrt(s.energy/s.samples);
      s.ratios = s.power.map(p=>p/s.energy);
    }
    return w;
  };
  window.observeTalkPacket = bytes => {
    window.total++;
    window.sendTimes?.push(performance.now());
    const w = windowData;
    const view = new DataView(bytes.buffer,bytes.byteOffset,bytes.byteLength);
    if (bytes.length<=12 || bytes[0]!==14 || bytes[1]!==2 || bytes[2]!==0 || bytes[3]!==0 ||
        view.getUint32(8,false)!==bytes.length-12) {
      window.invalidPackets++;
      if (w) w.invalid++;
      return;
    }
    if (!w) {
      if (window.secondRound) {
        const stats = {samples:0,energy:0,power:[0,0],hits:[0,0]};
        measure(bytes.subarray(12),stats);
        window.stale += stats.hits[0];
      }
      return;
    }
    const now = performance.now();
    w.maxGap = Math.max(w.maxGap, now-(w.last ?? w.start));
    w.first ??= now;
    w.last = now;
    w.packets++;
    // TiRTC stream, media (G.711 A-law), flags (8 kHz mono), reserved,
    // timestamp and payload byte length, both uint32 big endian.
    w.header ??= Array.from(bytes.slice(0,12));
    w.lastTimestamp = view.getUint32(4,false);
    const payload = bytes.subarray(12);
    measure(payload,w.real);
    measure(new Uint8Array(payload.length).fill(0xd5),w.silent);
    if (!firstTone && w.real.hits[0]) firstTone = payload.slice();
    if (firstTone) {
      const old = new Uint8Array(payload.length);
      for (let i=0; i<old.length; i++) old[i] = firstTone[i%firstTone.length];
      measure(old,w.replay);
    }
  };
}

function audible(stats, round, packets) {
  assert.ok(stats.rms >= 200, 'silent payload');
  assert.ok(stats.ratios[round] >= 0.65 && stats.hits[round] >= packets*0.8, 'missing current tone');
  assert.ok(stats.ratios[1-round] < 0.03 && stats.hits[1-round]===0, 'foreign tone');
}

async function withMic(mini, name, test, {manualPermission=false, language='zh-CN'}={}) {
  const output = path.resolve(__dirname,'../../output/late239');
  fs.mkdirSync(output,{recursive:true});
  const folder = fs.mkdtempSync(path.join(output,'mic-'));
  const file = path.join(folder,'source.wav');
  writeTone(file,500);
  const browser = await chromium.launch({headless:!manualPermission,args:['--use-fake-device-for-media-stream',
    ...(manualPermission?['--disable-gpu','--disable-dev-shm-usage']:['--use-fake-ui-for-media-stream']),'--use-file-for-fake-audio-capture='+file]});
  try {
    const page = await browser.newPage({viewport:{width:390,height:844},hasTouch:true});
    page.setDefaultTimeout(8000);
    const cdp = await page.context().newCDPSession(page);
    const log = (phase,data) => console.log(JSON.stringify({mini,name,phase,...data}));
    const talk = page.locator('.talk:enabled');
    if (manualPermission) await page.context().grantPermissions(['microphone'],{origin:app});
    await routePlayer(page.context(),{up_video_mt:[]},{},language);
    await page.addInitScript(observe);
    await page.goto(app+'/player?device_id=one'+(mini?'&source=miniprogram#mini_token=fixture':''));
    await page.waitForFunction(()=>!!window.feed);
    await page.evaluate(()=>window.feed(10,2,new Uint8Array(320)));
    let round = -1;
    let priorCalls = [];
    async function open(confirmed=false) {
      if (confirmed && round===-1) priorCalls = await page.evaluate(()=>window.inputCalls.slice());
      if (++round) {
        writeTone(file,1000);
        await page.evaluate(()=>{window.secondRound=true;});
      }
      const base = await page.evaluate(()=>window.total);
      await talk.tap();
      if (!round && !confirmed) await page.locator('.consent .primary').tap();
      await page.waitForFunction(n=>window.total>=n+6,base);
      // Retain only the observed browser track. No interception of user media.
      const {result} = await cdp.send('Runtime.evaluate',{expression:'MediaStream.prototype'});
      const {objects} = await cdp.send('Runtime.queryObjects',{prototypeObjectId:result.objectId});
      const tracks = await cdp.send('Runtime.callFunctionOn',{objectId:objects.objectId,
        functionDeclaration:`function(){
          const live=[...new Set(this.flatMap(s=>s.getAudioTracks()))].filter(t=>t.readyState==='live');
          window.observed = live[0];
          window.observed?.addEventListener('ended',()=>window.eventsSeen++);
          return live.map(t=>t.getSettings().sampleRate);
        }`,returnByValue:true});
      await cdp.send('Runtime.releaseObject',{objectId:objects.objectId});
      await cdp.send('Runtime.releaseObject',{objectId:result.objectId});
      log('open',{round,rates:tracks.result.value});
      assert.equal(tracks.result.value.length,1);
    }
    async function sample(phase, duration=1200, action) {
      await page.evaluate(()=>window.begin());
      if (action) await action();
      await page.waitForTimeout(duration);
      const w = await page.evaluate(()=>window.finish());
      log(phase,{round,...w});
      assert.equal(w.invalid,0);
      assert.ok(w.packets>=duration/100 && w.last-w.first>=duration*0.7);
      assert.ok(w.maxGap<500 && w.end-w.last<500);
      assert.ok(w.real.samples>=duration*6 && w.real.samples<=(w.end-w.start)*10);
      audible(w.real,round,w.packets);
      assert.equal(w.silent.samples,w.real.samples);
      assert.throws(()=>audible(w.silent,round,w.packets),/silent payload/);
      if (round) {
        assert.equal(w.replay.samples,w.real.samples);
        audible(w.replay,0,w.packets);
        assert.throws(()=>audible(w.replay,1,w.packets),/missing current tone/);
      }
      log(phase+'-controls',{silenceRejected:true,replayRejected:round===1});
    }
    const state = async phase=>{
      const data = await page.evaluate(()=>({time:performance.now(),count:window.total,invalid:window.invalidPackets,stale:window.stale,
        track:window.observed.readyState,events:window.eventsSeen,calls:window.inputCalls,
        badge:!!document.querySelector('#on-air'),hint:document.querySelector('#talk-hint,.mic-recovery')?.innerText||''}));
      log(phase,data);
      assert.equal(data.invalid,0);
      assert.equal(data.stale,0);
      return data;
    };
    async function stopped(action=()=>talk.tap()) {
      await action();
      const at = await state('stop');
      await page.waitForTimeout(1500);
      const after = await state('stop+1500ms');
      assert.ok(at.count>0 && at.count===after.count);
      assert.equal(after.track,'ended');
      assert.equal(after.badge,false);
      assert.deepEqual(after.calls,priorCalls.concat(Array(round+1).fill(['setOptions','start','attach','detach','stop']).flat()));
    }
    const shot = phase=>page.screenshot({path:path.join(output,(mini?'mini':'h5')+'-'+name+'-'+phase+'.png')});
    await test({page,open,sample,state,stopped,shot,cdp,log,talk});
  } finally {
    await browser.close();
    fs.unlinkSync(file);
    fs.rmdirSync(folder);
  }
}
module.exports = {withMic};
