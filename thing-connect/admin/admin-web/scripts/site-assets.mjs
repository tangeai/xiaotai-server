// Include the shared brand images in the independently served public site.
import {
  existsSync,
  rmSync,
  cpSync,
  mkdirSync,
  copyFileSync,
  readFileSync,
  writeFileSync,
} from 'node:fs';
import { fileURLToPath } from 'node:url';
import path from 'node:path';

const output = fileURLToPath(new URL('../dist/website/assets/', import.meta.url));
const source = fileURLToPath(new URL('../../../www/', import.meta.url));
rmSync(path.dirname(path.resolve(output)), { recursive: true, force: true });
if (existsSync(source)) {
  cpSync(path.join(source, 'templates'), path.join(output, '../templates'), { recursive: true });
  cpSync(path.join(source, 'assets'), output, { recursive: true });
  const shared = fileURLToPath(
    new URL('../../../../thing-connect-client/src/assets/web/', import.meta.url),
  );
  for (const name of [
    'favicon.png',
    'favicon.svg',
    'xiaotai-icon.jpg',
    'xiaotai-logo-transparent.png',
    'images/wecom-support.png',
    'images/wx-xiaotai.png',
  ]) {
    const target = path.join(output, name);
    mkdirSync(path.dirname(target), { recursive: true });
    copyFileSync(path.join(shared, name), target);
  }
  writeFileSync(
    path.join(output, 'css/brand.css'),
    readFileSync(path.join(shared, 'css/brand.css'), 'utf8').replaceAll(
      '/static/',
      '/site-assets/',
    ),
  );
}
