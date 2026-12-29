const assert = require('node:assert/strict');
const {withMic} = require('./player-audio-marker.cjs');

async function check({page,open,sample,stopped,shot}) {
  await open();
  await sample('stable');
  await page.mouse.move(0,0);
  await page.locator('[aria-expanded]').tap();
  await sample('remote',1200,async()=>{
    await page.keyboard.down('ArrowLeft');
    await page.locator('[data-control=k1]').tap();
    await page.waitForFunction(()=>window.commands.some(c=>c.action==='hold_ping'));
    await shot('remote');
  });
  await page.keyboard.up('ArrowLeft');
  const commands = await page.evaluate(()=>window.commands.map(c=>[c.control,c.action]));
  assert.ok(commands.some(([key])=>key==='k1'));
  assert.deepEqual(commands.at(-1),['dpad_left','hold_stop']);
  await stopped();
  await open();
  await sample('reopened');
  await shot('reopened');
  await stopped();
}
Promise.all([false,true].map(mini=>withMic(mini,'positive',check))).catch(error=>{
  console.error(error);
  process.exitCode=1;
});
