// Never imported by the shipping build. Exercise cleanup with the bundled
// recorder, or inject a successful observation solely to test the UI.
const path = require('node:path');
const recorder = `
  export function createTalkInput(sdk, connection, streamId) {
    const input = new sdk.TiRtcAudioInput({ connection, streamId });
    return {
      async start() {
        input.setOptions({sampleRate:8000});
        await input.start();
        throw new UnverifiedTalk();
      },
      async release() {
        await Promise.all([Promise.resolve(input.detach()), Promise.resolve(input.stop())]);
      }
    };
  }`;
const simulated = `
  export function createTalkInput() {
    return {
      async start(loss) {
        window.lose = loss;
        return { capturedSamples: 320, sentAudioBytes: 160 };
      },
      async release() { window.stops = (window.stops || 0) + 1; }
    };
  }`;

async function fixture(name, mockSuccess = false) {
  const { build } = await import('vite');
  await build({
    configFile: path.resolve(__dirname, '../player/vite.config.mjs'),
    build: { outDir: path.resolve(__dirname, '../dist', name) },
    plugins: [{
      name: 'test-only-talk-input',
      enforce: 'pre',
      resolveId(id) { if (id === './talk-input.ts') return '\0test-talk'; },
      load(id) {
        if (id === '\0test-talk') return 'export class UnverifiedTalk extends Error {}\n' + (mockSuccess ? simulated : recorder);
      },
      transformIndexHtml(html) {
        // Native fullscreen promotes only the stage. Keep one non-interactive
        // mark inside it for both the top layer and the viewport fallback.
        const mark = `<style>
          .player-stage::after {
            content:"测试模拟 · SIMULATION";
            position:absolute; left:50%; top:max(42px,20%); transform:translateX(-50%);
            width:196px; text-align:center; white-space:nowrap;
            background:#9f2424; color:white; font:bold 14px/24px system-ui;
            pointer-events:none; z-index:10;
          }
        </style>`;
        return html.replace('</head>', mark + '</head>');
      },
    }],
  });
}
module.exports = { fixture };
