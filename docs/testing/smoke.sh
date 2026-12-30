#!/usr/bin/env bash
set -euo pipefail
unset CDPATH
cd "$(dirname "$0")/../.."
unset AUTH_ONLY SHARE_ONLY PHONE_AUTH_FIXTURE_ORIGIN PHONE_AUTH_FIXTURE_NUMBER WEAPP_PHONE_FIXTURE_NUMBER
bash docs/testing/release-version.sh
bash docs/testing/release-gate.sh
(cd thing-connect/admin/admin-web && node --experimental-strip-types --test src/api-client.test.ts src/pages/access/hierarchy.test.ts)
cd thing-connect-client
npm run build:player
npm run build:h5
npm test
node tests/taro-console.browser.cjs
node tests/player-redesign.browser.cjs
echo 'L0 自动化通过。仍需核对 CI、需求缺口和 L2。'
