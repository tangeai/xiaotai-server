// Standalone smoke test. The generated rectangles are never part of the release build.
const fs = require('node:fs'),
  path = require('node:path'),
  os = require('node:os');
const { execFileSync } = require('node:child_process');
const root = path.resolve(__dirname, '..');
const tmp = fs.mkdtempSync(path.join(os.tmpdir(), 'overview-'));
try {
  for (const name of ['src', 'vite.config.ts', 'index.html', 'package.json', 'public'])
    fs.cpSync(path.join(root, name), path.join(tmp, name), { recursive: true });
  fs.symlinkSync(path.join(root, 'node_modules'), path.join(tmp, 'node_modules'), 'dir');
  const dir = path.join(tmp, 'src/pages/overview/maps');
  fs.mkdirSync(dir);
  const names = Object.keys(require('../src/pages/overview/cities.json'));
  const features = names.map((name, i) => {
    const x = 96 + 6 * (i % 6),
      y = 15 + 4 * Math.floor(i / 6);
    return {
      type: 'Feature',
      properties: { name },
      geometry: {
        type: 'Polygon',
        coordinates: [
          [
            [x, y],
            [x + 5, y],
            [x + 5, y + 3],
            [x, y + 3],
            [x, y],
          ],
        ],
      },
    };
  });
  fs.writeFileSync(
    path.join(dir, 'abstract.json'),
    JSON.stringify({
      source: '合成矩形，仅测试',
      approval: '非地图',
      geoJSON: { type: 'FeatureCollection', features },
    }),
  );
  execFileSync(process.execPath, [path.join(root, 'node_modules/vite/bin/vite.js'), 'build'], {
    cwd: tmp,
    stdio: 'inherit',
  });
  execFileSync(process.execPath, [path.join(__dirname, 'overview.browser.cjs')], {
    stdio: 'inherit',
    env: { ...process.env, OVERVIEW_TEST_DIST: path.join(tmp, 'dist') },
  });
} finally {
  fs.rmSync(tmp, { recursive: true, force: true });
}
