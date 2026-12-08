// 首页端口占用面板的浏览器验收：真实点击、真实请求，不查静态 HTML。
//
// 覆盖三件事：
//   1. 只有「被外部进程占着」的端口出现在面板里，空闲端口与其他行都不许出现；
//   2. 点「强制结束」必须先弹确认框，取消时一个请求都不发；
//   3. 确认后发的是 /api/port/kill，带正确的 port/pid。
const { test } = require('node:test');
const assert = require('node:assert/strict');
const path = require('node:path');
const { chromium } = require('playwright');

// panel.html 的路径优先取环境变量，便于从仓库外的临时目录跑同一份用例
// （Repository 内的常规跑法不需要设它，默认按本文件的相对位置找）。
const panelPath = process.env.RF4_PANEL_HTML ||
  path.join(__dirname, '..', '..', 'cmd', 'launcher', 'panel.html');
const origin = 'http://control.fixture.test';

async function fixture(t, status) {
  const browser = await chromium.launch({ executablePath: process.env.RF4_TEST_BROWSER });
  t.after(() => browser.close());
  const page = await browser.newPage();
  page.setDefaultTimeout(8000);
  const errors = [];
  page.on('pageerror', (e) => errors.push(e.message));
  t.after(() => assert.deepEqual(errors, [], '页面抛异常: ' + errors.join(' | ')));
  const posts = [];
  await page.route('**/*', (r) => {
    const u = new URL(r.request().url());
    if (u.origin !== origin) return r.abort();
    if (r.request().method() === 'POST') {
      posts.push({ path: u.pathname, body: r.request().postData() });
    }
    switch (u.pathname) {
      case '/': return r.fulfill({ path: panelPath });
      case '/api/status': return r.fulfill({ json: status });
      case '/api/overview': return r.fulfill({ json: { ready: false } });
      case '/api/logs': return r.fulfill({ json: { lines: [] } });
      case '/api/port/kill': return r.fulfill({ json: { freed: true, port: 7515, pid: 4242 } });
      case '/api/restart': return r.fulfill({ status: 204, body: '' });
      default: return r.fulfill({ status: 404 });
    }
  });
  return { page, posts };
}

function baseStatus(ports) {
  return {
    admin_ready: false, hosts: 'local', game_path: 'E:\\RF4\\rf4_x64.exe',
    last_error: '', ports,
    procs: [
      { name: 'gameserver', state: 'running', pid: 11, uptime_s: 90 },
      { name: 'gateway', state: 'running', pid: 12, uptime_s: 90 },
      { name: 'admin', state: 'running', pid: 13, uptime_s: 90 },
    ],
  };
}

const conflicted = {
  port: 7515, addr: '127.0.0.1:7515', role: 'login_compat', label: '登录兼容口', self: false,
  occupied: { pid: 4242, addr: '127.0.0.1:7515', name: 'notepad.exe', path: 'C:\\Windows\\notepad.exe' },
};

test('端口占用面板只列外部进程占用的端口，并显示端口/进程/PID', async (t) => {
  const { page } = await fixture(t, baseStatus([
    { port: 443, addr: ':443', role: 'login', label: 'HTTPS 登录', self: false },
    conflicted,
    { port: 9341, addr: ':9341', role: 'realtime', label: '游戏实时连接', self: true,
      occupied: { pid: 12, addr: ':9341', name: 'gateway.exe' } },
  ]));
  await page.goto(origin + '/');
  const panel = page.locator('#portPanel');
  await panel.waitFor();
  assert.equal(await panel.isVisible(), true, '有外部占用时面板必须出现');
  const text = await panel.innerText();
  assert.match(text, /7515/);
  assert.match(text, /登录兼容口/);
  assert.match(text, /notepad\.exe/);
  assert.match(text, /4242/);
  // 空闲端口与自己占的端口都不该出现
  assert.doesNotMatch(text, /443/);
  assert.doesNotMatch(text, /9341/);
});

test('没有外部占用时端口面板保持隐藏', async (t) => {
  const { page } = await fixture(t, baseStatus([
    { port: 443, addr: ':443', role: 'login', label: 'HTTPS 登录', self: false },
    { port: 7515, addr: '127.0.0.1:7515', role: 'login_compat', label: '登录兼容口', self: true,
      occupied: { pid: 12, addr: '127.0.0.1:7515', name: 'gateway.exe' } },
  ]));
  await page.goto(origin + '/');
  await page.locator('#heroTitle').waitFor();
  assert.equal(await page.locator('#portPanel').isVisible(), false, '全部正常时不该出现端口告警');
});

test('点强制结束先弹确认；取消则不发任何请求', async (t) => {
  const { page, posts } = await fixture(t, baseStatus([conflicted]));
  await page.goto(origin + '/');
  let dialogText = '';
  page.on('dialog', async (d) => { dialogText = d.message(); await d.dismiss(); });
  await page.locator('#portPanel').getByRole('button', { name: '强制结束' }).click();
  assert.match(dialogText, /7515/);
  assert.match(dialogText, /notepad\.exe/);
  assert.match(dialogText, /4242/);
  assert.match(dialogText, /取消/);
  assert.deepEqual(posts, [], '取消后不该发出任何请求');
});

test('确认后发出 /api/port/kill 并带上 port 与 pid', async (t) => {
  const { page, posts } = await fixture(t, baseStatus([conflicted]));
  await page.goto(origin + '/');
  page.on('dialog', async (d) => d.accept());
  await page.locator('#portPanel').getByRole('button', { name: '强制结束' }).click();
  await page.getByText(/已经空出来了/).waitFor();
  const kill = posts.find((p) => p.path === '/api/port/kill');
  assert.ok(kill, '没有发出 /api/port/kill：' + JSON.stringify(posts));
  assert.deepEqual(JSON.parse(kill.body), { port: 7515, pid: 4242 });
  // 腾出端口后应当自动重启服务器，而不是让用户再点一次
  assert.ok(posts.some((p) => p.path === '/api/restart'), '腾出端口后应自动重启服务器');
});
