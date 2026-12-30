const fs = require('node:fs');
const path = require('node:path');

const root = path.resolve(__dirname, '..');
const app = 'https://player.test';
// Run the shipping decoder, renderer and Web Audio output. The fixture replaces
// credentials and transport only, so it can deliberately omit frames on denial.
const transportFixture = `
  import * as sdk from './shipping-tirtc.es.min.js';
  export * from './shipping-tirtc.es.min.js';
  export function TiRtcAudioInput(options) {
    if (window.packets) {
      const input = window.testAudioInput ?? new sdk.TiRtcAudioInput(options);
      return Object.fromEntries(Object.keys(input).map(key => [key, (...args) => {
        (window.inputCalls ??= []).push(key);
        if (key === 'start' && window.holdStart) return window.holdStart(() => input.start());
        if (key === 'detach' && window.failDetach) return window.failDetach();
        if (key === 'stop' && window.holdStop) return window.holdStop(() => input.stop());
        return input[key](...args);
      }]));
    }
    return { setOptions() {}, start() {}, stop() {}, attach() {}, detach() {} };
  }
  export function TiRtcAudioOutput(options) {
    const output = sdk.TiRtcAudioOutput(options);
    if (!window.observeOutput) return output;
    return {
      attach() { window.observeOutput('attach'); return output.attach(); },
      detach() { window.observeOutput('detach'); return output.detach(); },
    };
  }
  export function TiRtcConn() {
    const connection = new sdk.TiRtcConn();
    const channel = () => ({ readyState: 'open', send() {} });
    const cmdChannel = channel(), audioChannel = channel(), videoChannel = channel();
    connection.connect = async () => {
      connection.cmdChannel = cmdChannel;
      window.commandChannel = cmdChannel;
      connection.peerConnection = { connectionState: "connected" };
      window.commands = [];
      const send = connection.sendCommand.bind(connection);
      connection.sendCommand = options => {
        if (options.commandId === 0x18004) window.commands.push(JSON.parse(new TextDecoder().decode(options.data)));
        if (options.commandId === 0x18004 && window.rejectControl) return Promise.reject(Error('fixture'));
        return send(options);
      };
      window.receipt = body => connection.onCommand?.({commandId:0x18005,data:new TextEncoder().encode(JSON.stringify(body)).buffer});
      if (window.packets) {
        connection.requestedAudioStreamIds.add(14);
        connection.talkChannel = { readyState: 'open', send(data) {
          window.observeTalkPacket?.(new Uint8Array(data));
          window.packets.push([performance.now(), new Uint8Array(data)[0], data.byteLength]);
        }};
      }
      connection.audioChannel = audioChannel;
      connection.mountDataChannelsMessage({
        cmdChannel, audioChannel, videoChannel,
        cardRecordingAudioChannel: {}, cardRecordingVideoChannel: {},
      });
      connection.peerConnectionManager = { disconnect() {} };
      window.feed = (stream, codec, payload) => {
        const packet = new Uint8Array(12 + payload.length);
        packet.set([stream, codec, stream === 11 ? 1 : 0, 0]);
        const header = new DataView(packet.buffer);
        header.setUint32(4, performance.now());
        header.setUint32(8, payload.length);
        packet.set(payload, 12);
        (stream === 11 ? videoChannel : audioChannel).onmessage({ data: packet.buffer });
      };
      window.remoteClose = () => connection.emit('connectionStateChange', { state: 'disconnected' });
    };
    return connection;
  }
`;

async function routePlayer(context, stream, extra = {}, language = "zh-CN", build = "player") {
  await context.route(url => url.origin !== app, route => route.abort());
  await context.route(app + '/**', route => {
    const url = new URL(route.request().url());
    switch (url.pathname) {
      case '/v1/config/language.js': return route.fulfill({ contentType: 'text/javascript', body:
        'window.WebLanguageConfig={default:' + JSON.stringify(language) + '};' +
        fs.readFileSync(path.join(root, '../thing-connect/internal/webui/runtime.js'), 'utf8') });
      case '/v1/user/device/watch': return route.fulfill({ json: { code: 200, data: { app_id: 'app', token: "rtc", profiles: { stream }, ...extra } } });
      case '/static/js/mini-program-page.js': return route.fulfill({ path: path.join(root, 'src/assets/web/js/mini-program-page.js') });
      case '/static/js/tirtc.es.min.js': return route.fulfill({ contentType: 'text/javascript', body: transportFixture });
      case '/static/js/shipping-tirtc.es.min.js': return route.fulfill({ path: path.join(root, 'player/sdk/tirtc.es.min.js') });
      case '/static/js/librender.wasm': return route.fulfill({ path: path.join(root, 'player/sdk/librender.wasm') });
      case '/static/js/plugin.wasm': return route.fulfill({ path: path.join(root, 'player/sdk/plugin.wasm') });
      case '/player': return route.fulfill({ path: path.join(root, 'dist', build, 'index.html') });
      default:
        if (url.pathname.startsWith('/static/player/')) return route.fulfill({
          path: path.join(root, 'dist', build, url.pathname.slice('/static/player/'.length)),
        });
        return route.abort();
    }
  });
}

module.exports = { app, routePlayer };
