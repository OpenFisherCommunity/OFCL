// 用真实的语言渲染路径（internal/panelui.RenderPanel）出页面，
// 而不是直接读 panel.html 源文件——源文件里 window.RF4_LANG 恒为 "zh"，
// 直接读会得到"英语页面显示中文"的假阳性。
const { test } = require('node:test');
const assert = require('node:assert/strict');
const fs = require('node:fs');
const path = require('node:path');
const { chromium } = require('playwright');

const panelPath = process.env.RF4_PANEL_HTML ||
  path.join(__dirname, '..', '..', 'cmd', 'launcher', 'panel.html');
const rawHtml = fs.readFileSync(panelPath, 'utf8');
const CJK = /[\u3000-\u303f\u3400-\u4dbf\u4e00-\u9fff\uf900-\ufaff\uff00-\uffef]/;
const SIMPLIFIED = /[占检测续确认为错误终让释]/;

// 复刻 panelui.RenderPanel 的两处关键替换：<title> 与 window.RF4_LANG。
// 语言切换控件（国旗下拉）与本用例无关，略过即可。
const TITLES = {
  zh: 'RF4 本地服务器',
  en: 'RF4 Local Server',
  ru: 'RF4 · Локальный сервер',
  ja: 'RF4 ローカルサーバー',
  fr: 'RF4 Serveur local',
};
const HTML_LANG = { zh: 'zh-CN', en: 'en', ru: 'ru', ja: 'ja', fr: 'fr' };

function render(lang) {
  let s = rawHtml;
  s = s.replace('<title>RF4 本地服务器</title>', '<title>' + TITLES[lang] + '</title>');
  s = s.replace('<html lang="zh-CN">', '<html lang="' + HTML_LANG[lang] + '">');
  if (lang !== 'zh') {
    s = s.replace('window.RF4_LANG="zh";', 'window.RF4_LANG="' + lang + '";');
  }
  return s;
}

const conflicted = {
  port: 7515, addr: '127.0.0.1:7515', role: 'login_compat', label: '登录兼容口', self: false,
  occupied: { pid: 4242, addr: '127.0.0.1:7515', name: 'notepad.exe', path: 'C:\\Windows\\notepad.exe' },
};

function status() {
  return {
    admin_ready: false, hosts: 'local', game_path: 'E:\\RF4\\rf4_x64.exe', last_error: '',
    // detail 是操作系统原文，任何语言下都必须逐字保留
    last_failure: { kind: 'timeout', process: 'gateway', port: 7515, detail: 'dial tcp: refused' },
    ports: [conflicted],
    procs: [{ name: 'gateway', state: 'failed' }, { name: 'gameserver', state: 'running', pid: 1, uptime_s: 5 }],
  };
}

async function openPage(t, lang) {
  const browser = await chromium.launch({ executablePath: process.env.RF4_TEST_BROWSER });
  t.after(() => browser.close());
  const page = await browser.newPage();
  page.setDefaultTimeout(8000);
  const origin = 'http://control.fixture.test';
  const st = status();
  await page.route('**/*', (r) => {
    const u = new URL(r.request().url());
    if (u.origin !== origin) return r.abort();
    switch (u.pathname) {
      case '/': return r.fulfill({ contentType: 'text/html; charset=utf-8', body: render(lang) });
      case '/api/status': return r.fulfill({ json: st });
      case '/api/overview': return r.fulfill({ json: { ready: false } });
      case '/api/logs': return r.fulfill({ json: { lines: [] } });
      default: return r.fulfill({ status: 404 });
    }
  });
  await page.goto(origin + '/');
  await page.locator('#portPanel').waitFor();
  return page;
}

async function waitForPanelWithout(page, pattern) {
  await page.waitForFunction((source) => {
    const text = document.querySelector('#portPanel')?.innerText || '';
    return text.length > 0 && !new RegExp(source).test(text);
  }, pattern);
}

for (const lang of ['en', 'ru', 'fr']) {
  test(lang + ' 页面端口面板与错误条零 CJK', async (t) => {
    const page = await openPage(t, lang);
    await waitForPanelWithout(page, CJK.source);
    const panelText = await page.locator('#portPanel').innerText();
    assert.match(panelText, /notepad\.exe/, '进程名必须照原样显示');
    assert.match(panelText, /4242/, 'PID 必须照原样显示');
    assert.equal(CJK.test(panelText), false, lang + ' 端口面板仍有中文：' + panelText);
    const errText = await page.locator('#lastError').innerText();
    assert.equal(CJK.test(errText), false, lang + ' 错误条仍有中文：' + errText);
    assert.match(errText, /dial tcp: refused/, '操作系统原文必须逐字保留');
  });
}

test('ja 页面端口面板不残留简体字形', async (t) => {
  const page = await openPage(t, 'ja');
  await waitForPanelWithout(page, SIMPLIFIED.source);
  const panelText = await page.locator('#portPanel').innerText();
  assert.equal(SIMPLIFIED.test(panelText), false, 'ja 端口面板残留简体字形：' + panelText);
  assert.match(panelText, /notepad\.exe/);
});

test('zh 页面仍然是中文（不能因为加了翻译把中文页翻了）', async (t) => {
  const page = await openPage(t, 'zh');
  const panelText = await page.locator('#portPanel').innerText();
  assert.match(panelText, /这些端口被别的程序占着/);
  assert.match(panelText, /强制结束/);
  assert.match(panelText, /登录兼容口/);
  const errText = await page.locator('#lastError').innerText();
  assert.match(errText, /最近一次出错：/);
});
