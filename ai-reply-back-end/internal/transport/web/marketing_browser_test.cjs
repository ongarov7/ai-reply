const test = require('node:test');
const assert = require('node:assert/strict');
const fs = require('node:fs');
const path = require('node:path');
const vm = require('node:vm');
const { webcrypto } = require('node:crypto');

function editor(admin = false) {
  let root;
  const requests = [], location = { hash: '#team' };
  const context = vm.createContext({
    location, crypto: webcrypto, AbortController, File: class {}, setTimeout() {}, clearTimeout() {},
    document: { getElementById() { return { textContent: JSON.stringify({ admin, base: '/sandbox', csrf: 'nonce' }) }; } },
    Vue: { createApp(app) { root = app; return { config: { compilerOptions: {} }, component() {}, mount() {} }; } },
    async fetch(url, options) {
      requests.push({ url, body: JSON.parse(options.body), headers: options.headers });
      const result = url.endsWith('/preview') ? { users: 2, devices: 3 } : { id: 'draft-id' };
      return { ok: true, status: 200, json: async () => result };
    }
  });
  vm.runInContext(fs.readFileSync(path.join(__dirname, 'static/marketing.js'), 'utf8'), context);
  const ui = Object.assign(root.data(), root.methods, { $refs: {}, $nextTick() {} });
  for (const [key, get] of Object.entries(root.computed)) Object.defineProperty(ui, key, { get });
  ui.form.title.ru = 'Заголовок';
  ui.form.body.ru = 'Сообщение';
  return { ui, requests, location };
}

test('marketing: access tab is for admins, editing a giveaway preserves audience and platform', () => {
  const { ui } = editor();
  assert.equal(ui.view, 'new');
  assert.equal(editor(true).ui.view, 'team');
  ui.compose('', { text: { ru: { title: 'Тест', body: 'Описание' } }, audience: {
    giveaway: true, platforms: ['ios'], pro: 'with', languages: ['ru']
  }, id: 'one', fallback: 'ru', image: true }, true);
  assert.equal(ui.payload.audience.giveaway, true);
  assert.equal(ui.payload.image, false);
  assert.equal(ui.payload.audience.pro, 'with');
  assert.equal(ui.draft.text, ui.fingerprint);
});

test('marketing: preview is read-only until confirmation, schedule uses Kazakhstan time and inclusive date', async () => {
  const { ui, requests, location } = editor();
  ui.timing = 'daily';
  ui.start = '2099-03-24T11:00';
  ui.until = '2099-03-27';
  ui.giveaway = true;
  ui.review();
  await new Promise(setImmediate);
  assert.equal(ui.modal, 'schedule');
  assert.equal(requests.length, 1);
  assert.equal(requests[0].url, '/sandbox/api/v1/admin/marketing/preview');
  assert.equal(requests[0].body.giveaway, true);
  ui.confirmAction();
  ui.confirmAction();
  await new Promise(setImmediate);
  assert.equal(requests.length, 3);
  assert.equal(requests[1].body.audience.giveaway, true);
  assert.equal(requests[1].headers['X-CSRF-Token'], 'nonce');
  assert.ok(requests[1].headers['Idempotency-Key']);
  assert.match(requests[2].url, /campaigns\/draft-id\/schedule$/);
  assert.deepEqual(requests[2].body, { confirm: true, at: '2099-03-24T11:00:00+05:00', daily_until: '2099-03-27' });
  assert.equal(location.hash, 'calendar');
  assert.equal(ui.giveaway, false);
});

test('marketing: test uses only the self-test endpoint and incomplete translations cannot be sent', async () => {
  const { ui, requests } = editor();
  ui.form.title.kk = 'Тақырып';
  ui.review(true);
  await new Promise(setImmediate);
  assert.ok(ui.error);
  assert.equal(ui.lang, 'kk');
  assert.equal(requests.length, 0);
  ui.form.body.kk = 'Хабарлама';
  ui.review(true);
  await new Promise(setImmediate);
  assert.equal(ui.modal, 'test');
  ui.confirmAction();
  await new Promise(setImmediate);
  assert.equal(requests.length, 1);
  assert.equal(requests[0].url, '/sandbox/api/v1/admin/marketing/test');
});
