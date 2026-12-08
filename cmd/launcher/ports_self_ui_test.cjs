// 复现截图里的场景：服务端由「别人」启动（不在当前 launcher 的
// supervisor 记录里），但仍属本发布包。修复后这些端口不该出现在冲突列表。
const { test } = require('node:test');
const assert = require('node:assert/strict');
const fs = require('node:fs');
const path = require('node:path');
const { chromium } = require('playwright');

const panelPath = process.env.RF4_PANEL_HTML ||
  path.join(__dirname, '..', '..', 'cmd', 'launcher', 'panel.html');
const rawHtml = fs.readFileSync(panelPath, 'utf8');

const TITLES = { zh: 'RF4 本地服务器' };

function render(lang) {
  let s = rawHtml;
  s = s.replace('<title>RF4 本地服务器</title>', '<title>' + TITLES[lang] + '</title>');
  return s;
}

async function openPage(t, ports) {
  const browser = await chromium.launch({ executablePath: process.env.RF4_TEST_BROWSER });
  t.after(() => browser.close());
  const page = await browser.newPage();
  page.setDefaultTimeout(8000);
  const origin = 'http://control.fixture.test';
  const status = {
    admin_ready: false, hosts: 'local', game_path: '', last_error: '',
    // 截图里的真实状态：面板显示「服务器已停止」，因为 launcher 没接管这些进程；
    // 但它们在跑、在服务，属于本发布包。
    procs: [],
    ports,
  };
  await page.route('**/*', (r) => {
    const u = new URL(r.request().url());
    if (u.origin !== origin) return r.abort();
    switch (u.pathname) {
      case '/': return r.fulfill({ contentType: 'text/html; charset=utf-8', body: render('zh') });
      case '/api/status': return r.fulfill({ json: status });
      case '/api/overview': return r.fulfill({ json: { ready: false } });
      case '/api/logs': return r.fulfill({ json: { lines: [] } });
      default: return r.fulfill({ status: 404 });
    }
  });
  await page.goto(origin + '/');
  await page.locator('#heroTitle').waitFor();
  return page;
}

// 本发布包的服务端占着自己的端口：后端已标记 self=true，面板必须完全不出现告警。
test('自家服务端占用端口时，面板不报任何冲突', async (t) => {
  const ports = [
    { port: 443, addr: ':443', role: 'login', label: 'HTTPS 登录', self: true,
      occupied: { pid: 10172, name: 'gateway.exe', path: 'D:\\pkg\\bin\\gateway.exe' } },
    { port: 7515, addr: '127.0.0.1:7515', role: 'login_compat', label: '登录兼容口', self: true,
      occupied: { pid: 10172, name: 'gateway.exe', path: 'D:\\pkg\\bin\\gateway.exe' } },
    { port: 9341, addr: ':9341', role: 'realtime', label: '游戏实时连接', self: true,
      occupied: { pid: 10172, name: 'gateway.exe', path: 'D:\\pkg\\bin\\gateway.exe' } },
    { port: 9401, addr: '127.0.0.1:9401', role: 'tunnel', label: '内部隧道', self: true,
      occupied: { pid: 29256, name: 'gameserver.exe', path: 'D:\\pkg\\bin\\gameserver.exe' } },
    { port: 9502, addr: ':9502', role: 'game_obs', label: '游戏逻辑诊断', self: true,
      occupied: { pid: 29256, name: 'gameserver.exe', path: 'D:\\pkg\\bin\\gameserver.exe' } },
    { port: 9503, addr: ':9503', role: 'admin_obs', label: '管理后台诊断', self: true,
      occupied: { pid: 15336, name: 'admin.exe', path: 'D:\\pkg\\bin\\admin.exe' } },
    { port: 8080, addr: '127.0.0.1:8080', role: 'admin_http', label: '管理后台', self: true,
      occupied: { pid: 15336, name: 'admin.exe', path: 'D:\\pkg\\bin\\admin.exe' } },
  ];
  const page = await openPage(t, ports);
  assert.equal(await page.locator('#portPanel').isVisible(), false,
    '自家服务端占端口是正常工作，不该出现端口告警');
  await page.waitForTimeout(300);
  assert.equal(await page.locator('#portPanel').isVisible(), false,
    '轮询刷新后也不该突然冒出来');
});

// 真冲突必须照旧报出来，不能因为放宽自家判据把外部占用一起放过。
test('外部程序占端口仍然告警，并给出强制结束', async (t) => {
  const ports = [
    { port: 443, addr: ':443', role: 'login', label: 'HTTPS 登录', self: true,
      occupied: { pid: 10172, name: 'gateway.exe', path: 'D:\\pkg\\bin\\gateway.exe' } },
    { port: 7515, addr: '127.0.0.1:7515', role: 'login_compat', label: '登录兼容口', self: false,
      occupied: { pid: 4242, name: 'notepad.exe', path: 'C:\\Windows\\notepad.exe' } },
  ];
  const page = await openPage(t, ports);
  const panel = page.locator('#portPanel');
  await panel.waitFor();
  assert.equal(await panel.isVisible(), true);
  const text = await panel.innerText();
  assert.match(text, /7515/);
  assert.match(text, /notepad\.exe/);
  assert.doesNotMatch(text, /443/, '自家 gateway 的 443 不该被列出来');
  assert.equal(await panel.getByRole('button', { name: '强制结束' }).count(), 1);
});

// 同一张截图暴露的第二个矛盾：服务端在跑，顶栏说「运行中」，
// 工作台却把三个组件全写成「已停止」、并给出「启动」按钮。
// 两个视图必须对同一事实给出同一结论。
test('外部托管的服务端在跑时，工作台不能显示已停止', async (t) => {
  const ports = [
    { port: 443, addr: ':443', role: 'login', label: 'HTTPS 登录', self: true,
      occupied: { pid: 10172, name: 'gateway.exe', path: 'D:\\pkg\\bin\\gateway.exe' } },
    { port: 9401, addr: '127.0.0.1:9401', role: 'tunnel', label: '内部隧道', self: true,
      occupied: { pid: 29256, name: 'gameserver.exe', path: 'D:\\pkg\\bin\\gameserver.exe' } },
    { port: 9503, addr: ':9503', role: 'admin_obs', label: '管理后台诊断', self: true,
      occupied: { pid: 15336, name: 'admin.exe', path: 'D:\\pkg\\bin\\admin.exe' } },
  ];
  const browser = await chromium.launch({ executablePath: process.env.RF4_TEST_BROWSER });
  t.after(() => browser.close());
  const page = await browser.newPage();
  page.setDefaultTimeout(8000);
  const origin = 'http://control.fixture.test';
  const status = {
    admin_ready: false, hosts: 'local', game_path: '', last_error: '',
    // supervisor 没接管：三个都 stopped、pid=0，但端口上确有本包服务端
    procs: [
      { name: 'gameserver', state: 'stopped', pid: 0 },
      { name: 'gateway', state: 'stopped', pid: 0 },
      { name: 'admin', state: 'stopped', pid: 0 },
    ],
    ports,
  };
  await page.route('**/*', (r) => {
    const u = new URL(r.request().url());
    if (u.origin !== origin) return r.abort();
    switch (u.pathname) {
      case '/': return r.fulfill({ contentType: 'text/html; charset=utf-8', body: render('zh') });
      case '/api/status': return r.fulfill({ json: status });
      case '/api/overview': return r.fulfill({ json: { ready: false } });
      case '/api/logs': return r.fulfill({ json: { lines: [] } });
      default: return r.fulfill({ status: 404 });
    }
  });
  await page.goto(origin + '/');
  await page.locator('#wkSummary').waitFor();

  assert.equal(await page.locator('#portPanel').isVisible(), false, '自家服务端不该报端口冲突');

  const summary = await page.locator('#wkSummary').innerText();
  assert.match(summary, /全部运行中/, '工作台汇总结论与顶栏矛盾：' + summary);

  const body = await page.locator('#wkBody').innerText();
  assert.doesNotMatch(body, /游戏逻辑[\s\S]{0,80}已停止/, '游戏逻辑被写成已停止：' + body);
  assert.doesNotMatch(body, /登录与连接[\s\S]{0,80}已停止/, '登录与连接被写成已停止：' + body);
  assert.match(body, /外部启动/, '应标明这些组件是外部启动的，让用户知道点「重启」会接管');

  // 顶栏同样必须是「运行中」，不能自相矛盾
  const health = await page.locator('#healthText').innerText();
  assert.match(health, /运行中/, '顶栏状态与工作台矛盾：' + health);
});
