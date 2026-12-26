'use strict';
// Run the installed application in an empty profile. Do not contact a model,
// select a deployment target, or include any private workspace in screenshots.
const { _electron: electron } = require('playwright-core');
const assert = require('node:assert/strict');
const fs = require('node:fs');
const path = require('node:path');
const os = require('node:os');
const { version } = require('./package.json');

async function checkPackage(executable, archive, output, expectedArch) {
  const userData = fs.mkdtempSync(path.join(os.tmpdir(), 'drydock-preview-'));
  fs.mkdirSync(output, { recursive: true });
  let app, page;
  try {
    app = await electron.launch({
      executablePath: path.resolve(executable),
      args: ['--user-data-dir=' + userData, '--disable-gpu'],
      timeout: 45000
    });
    const info = await app.evaluate(({ app }) => ({
      packaged: app.isPackaged, version: app.getVersion(), profile: app.getPath('userData'), arch: process.arch
    }));
    assert.ok(info.packaged, 'Expected an installed application');
    assert.equal(info.version, version);
    if (expectedArch) assert.equal(info.arch, expectedArch === 'amd64' ? 'x64' : expectedArch);
    assert.equal(fs.realpathSync(info.profile), fs.realpathSync(userData));
    page = await app.firstWindow({ timeout: 30000 });
    page.setDefaultTimeout(20000);
    const errors = [];
    page.on('pageerror', err => errors.push(err.message));
    await page.locator('.fw-welcome').waitFor();
    await page.locator('#running-build').waitFor();
    assert.equal((await page.locator('#running-build').textContent()).trim(), '· v' + version);
    const capture = async name => {
      await page.screenshot({ path: path.join(output, name + '.png'), animations: 'disabled' });
      const clipped = await page.locator('.fw-rail, .fw-controls, .fw-chat, .fw-files, .fw-projects, .fw-compose, .composer-actions').evaluateAll(
        nodes => nodes.filter(n => n.clientWidth && n.scrollWidth > n.clientWidth + 2).map(n => n.className)
      );
      assert.deepEqual(clipped, [], name + ' has overflowing controls: ' + clipped.join(', '));
      console.log('Checked ' + name);
    };
    const toggle = page.locator('.fw-theme');
    if (await page.locator('html').getAttribute('data-theme') !== 'light') await toggle.click();
    await capture('01-welcome');
    await page.locator('.fw-starter').filter({ hasText: 'Folder or ZIP' }).click();
    await page.locator('dialog[open] .fw-choice').filter({ hasText: 'ZIP file' }).click();
    await page.locator('dialog[open] input[type=file]').setInputFiles(archive);
    await page.getByRole('button', { name: 'Import ZIP', exact: true }).click();
    await page.locator('.fw-summary').first().waitFor();
    await page.locator('.fw-rail .fw-plan-files').waitFor();
    const bounds = await page.locator('.fw-rail').evaluate(rail => ({
      bottom: rail.querySelector('.fw-map-scroll').getBoundingClientRect().bottom,
      top: rail.querySelector('.fw-controls').getBoundingClientRect().top
    }));
    assert.ok(bounds.bottom <= bounds.top, 'Workflow actions cover the timeline');
    await capture('02-workflow');
    await page.locator('[data-panel-toggle=project]').click();
    await page.locator('.fw-project[aria-current=true]').waitFor();
    await capture('03-projects');
    await page.locator('[data-panel-toggle=files]').click();
    const files = page.locator('.fw-files');
    await files.locator('input[type=search]').fill('Program.cs');
    const file = files.locator('button.fw-tree-file').first();
    await file.waitFor();
    assert.match(await file.getAttribute('title'), /\/Program\.cs$/);
    await toggle.click();
    await page.locator('html[data-theme=dark]').waitFor();
    await capture('04-explorer-dark');
    await file.click();
    await page.locator('dialog[open] .fw-source code').waitFor();
    await capture('05-preview-dark');
    await page.keyboard.press('Escape');
    await page.locator('.fw-shortcut-progress').click();
    await page.locator('.fw-inspector .fw-map-wide').waitFor();
    await capture('06-roadmap-dark');
    await app.evaluate(({ BrowserWindow }) => BrowserWindow.getAllWindows()[0].setSize(940, 680));
    await page.locator('[data-panel-toggle=map]').click();
    await page.locator('.fw-rail .fw-controls').waitFor();
    await capture('07-compact-dark');
    await page.locator('#tool-tab').click();
    await page.locator('#tool-workspace').getByText('Connect a project',{exact:true}).waitFor();
    await capture('08-tool-view');
    await page.locator('#status-tab').click();
    await page.locator('#status-workspace').waitFor();
    await capture('09-status');
    await page.locator('#chat-tab').click();
    assert.ok(await page.locator('#tool-workspace').isHidden());
    assert.deepEqual(errors, []);
  } catch (error) {
    if (page && !page.isClosed()) {
      console.error(await page.locator('body').innerText({timeout:3000}).then(s=>s.slice(0,600)).catch(()=> 'No window content'));
    }
    throw error;
  } finally {
    if (app) await app.close();
    fs.rmSync(userData, { recursive: true, force: true, maxRetries: 6, retryDelay: 250 });
  }
}
checkPackage(...process.argv.slice(2)).catch(error => { console.error(error); process.exitCode = 1; });
