const test = require('node:test');
const assert = require('node:assert/strict');
const fs = require('node:fs');
const path = require('node:path');
const vm = require('node:vm');
const { webcrypto } = require('node:crypto');

function editor(admin = false, downloads = false, hash = '#team') {
  let root, panel;
  const requests = [], location = { hash };
  const context = vm.createContext({
    location, crypto: webcrypto, AbortController, File: class {}, setTimeout() {}, clearTimeout() {},
    window: { scrollTo() {} },
    document: { getElementById() { return { textContent: JSON.stringify({ admin, downloads, base: '/sandbox', csrf: 'nonce', push_policy: { web: true } }) }; } },
    Vue: { createApp(app) { root = app; return { config: { compilerOptions: {} },
      component(name, value) { if (name === 'download-panel') panel = value; }, mount() {} }; } },
    async fetch(url, options) {
      requests.push({ url, body: options.body && JSON.parse(options.body), headers: options.headers });
      const result = url.includes('/campaigns?') ? { campaigns: [], total: 0, ready: true, worker: true } :
        url.endsWith('/preview') ? { users: 2, devices: 3 } : { id: 'draft-id' };
      return { ok: true, status: 200, json: async () => result };
    }
  });
  vm.runInContext(fs.readFileSync(path.join(__dirname, 'static/push-editor.js'), 'utf8'), context);
  if (downloads) vm.runInContext(fs.readFileSync(path.join(__dirname, 'static/downloads.js'), 'utf8'), context);
  vm.runInContext(fs.readFileSync(path.join(__dirname, 'static/marketing.js'), 'utf8'), context);
  const ui = Object.assign(root.data(), root.methods, { $refs: {}, $nextTick() {} });
  for (const [key, get] of Object.entries(root.computed)) Object.defineProperty(ui, key, { get });
  ui.form.title.ru = 'Заголовок';
  ui.form.body.ru = 'Сообщение';
  return { ui, requests, location, panel };
}

test('marketing: downloads are the landing page only with permission, and campaign navigation still loads data', async () => {
  for (const hash of ['', '#downloads']) {
    const limited = editor(false, false, hash);
    assert.equal(limited.ui.view, 'new');
    assert.equal(limited.panel, undefined);
    assert.equal(editor(false, true, hash).ui.view, 'downloads');
  }
  assert.equal(editor(true, true, '#team').ui.view, 'team');
  assert.equal(editor(false, true, '#new').ui.view, 'new');
  const { ui, requests, location, panel } = editor(false, true, '');
  assert.equal(panel.template, '#downloads-template');
  await ui.load();
  assert.equal(requests.length, 0, 'the panel loads its own data without fetching campaigns');
  for (const view of ['calendar', 'new', 'downloads', 'new']) {
    ui.go(view);
    assert.equal(location.hash, view);
    location.hash = '#' + view;
    ui.route();
    await new Promise(setImmediate);
    assert.equal(ui.view, view);
    assert.equal(ui.loading, false);
    assert.equal(ui.error, '');
  }
  assert.equal(requests.length, 5);
  assert.match(requests[0].url, /campaigns\?status=scheduled/);
  for (const i of [1, 3]) {
    assert.match(requests[i].url, /campaigns\?status=&/);
    assert.match(requests[i + 1].url, /marketing\/preview$/);
  }
  assert.equal(ui.ready, true);
  assert.equal(ui.reach.users, 2);
});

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

test('marketing: an allowed URL survives self-test, copy and Almaty schedule with the same giveaway audience', async () => {
  const { ui, requests } = editor();
  const link = 'https://ai-reply.kz/sandbox/giveaway?lang=kk';
  ui.compose('', { id: 'old', name: 'Зима', link, button: 'rules', text: { kk: { title: 'Жаңалық', body: 'Мәтін' } },
    audience: { pro: 'with', platforms: ['android'], languages: ['kk'], giveaway: true }, fallback: 'kk', image: true });
  assert.equal(ui.linkType, 'url');
  assert.equal(ui.previewLocale, 'kk');
  ui.lang = 'en';
  assert.equal(ui.previewLocale, 'kk');
  assert.equal(ui.destination(link), link);
  assert.equal(ui.linkInvalid, false);
  ui.review(true);
  await new Promise(setImmediate);
  ui.confirmAction();
  ui.confirmAction();
  await new Promise(setImmediate);
  assert.equal(requests.length, 1);
  assert.match(requests[0].url, /marketing\/test$/);
  assert.equal(requests[0].body.link, link);
  assert.equal(requests[0].body.button, 'rules');
  assert.equal(requests[0].body.image, true);
  ui.timing = 'later';
  ui.start = '2099-11-21T10:35';
  ui.review();
  await new Promise(setImmediate);
  assert.equal(requests[1].body.giveaway, true);
  assert.equal(ui.modal, 'schedule');
  ui.confirmAction();
  await new Promise(setImmediate);
  assert.equal(requests[2].body.link, link);
  assert.equal(requests[2].body.button, 'rules');
  assert.equal(requests[2].body.audience.giveaway, true);
  assert.notEqual(requests[0].headers['Idempotency-Key'], requests[2].headers['Idempotency-Key']);
  assert.deepEqual(requests[3].body, { confirm: true, at: '2099-11-21T10:35:00+05:00', daily_until: '' });
  assert.equal(ui.linkType, '');
  assert.equal(ui.payload.link, '');
});

test('marketing: editing prize text preserves the selected audience in preview and draft', async () => {
  const { ui, requests } = editor();
  ui.form.name = ui.form.title.ru = 'Дарим 1 000 000 ₸ 🎁';
  ui.form.body.ru = 'Оформи подписку Pro и получи шанс выиграть 100 000 ₸. Первые итоги 3 января.';
  ui.form.title.kk = 'ЖЕҢІМПАЗ';
  ui.form.body.kk = '№ 1';
  ui.review();
  await new Promise(setImmediate);
  assert.equal(ui.requiresGiveaway, false);
  assert.equal(ui.modal, 'send');
  assert.deepEqual(requests[0].body, { giveaway: false, pro: '', platforms: [], languages: [] });
  for (const giveaway of [false, true]) {
    ui.compose('', { name: 'Розыгрыш', text: { en: { title: 'Giveaway', body: 'Prize draw' } },
      id: 'old', fallback: 'en', image: false, audience: { giveaway } }, true);
    assert.equal(ui.requiresGiveaway, false);
    assert.equal(ui.payload.audience.giveaway, giveaway);
    assert.equal(ui.draft.text, ui.fingerprint);
  }
});

test('marketing: a legacy draft with a giveaway link or banner cannot use its original, wider audience', async () => {
  for (const sample of [
    { link: 'https://ai-reply.kz/sandbox/giveaway' },
    { image: true },
  ]) {
    const { ui, requests } = editor();
    const text = { ru: { title: 'Новости', body: 'Подробнее' } };
    ui.compose('', { name: '', link: '', image: false, ...sample, text, id: 'old', fallback: 'ru',
      audience: { giveaway: false } }, true);
    assert.equal(ui.payload.audience.giveaway, true);
    assert.notEqual(ui.fingerprint, ui.draft.text);
    ui.review();
    await new Promise(setImmediate);
    assert.equal(requests[0].body.giveaway, true);
    ui.confirmAction();
    await new Promise(setImmediate);
    assert.equal(requests[1].body.audience.giveaway, true);
    assert.match(requests[2].url, /campaigns\/draft-id\/send$/);
  }
});

test('marketing: bad URL blocks review, draft and test. Clearing the destination removes the stale URL', async () => {
  const { ui, requests } = editor();
  ui.changeLink('url');
  ui.form.link = 'https://ai-reply.kz/app?lang=kk';
  assert.equal(ui.linkInvalid, true);
  ui.review();
  await new Promise(setImmediate);
  ui.create('draft');
  await new Promise(setImmediate);
  ui.review(true);
  await new Promise(setImmediate);
  assert.equal(requests.length, 0);
  assert.ok(ui.error);
  assert.equal(ui.modal, '');
  ui.changeLink('screen');
  ui.form.link = 'aireply://inbox';
  assert.match(ui.destination(ui.form.link), /История/);
  assert.equal(ui.linkInvalid, false);
  ui.changeLink('');
  assert.equal(ui.payload.link, '');
  assert.equal(ui.linkInvalid, false);
});

test('marketing: cancelled schedules require confirmation, reports separate queue, provider, tap and read', async () => {
  const { ui, requests } = editor();
  ui.details({ id: 'winter', status: 'scheduled', recipients: 3, stats: { total: 4, queued: 1, retrying: 1,
    provider_accepted: 2, opened: 1, read: 2, provider_failed: 0, invalid_token: 0, cancelled: 0, skipped: 0 } });
  assert.equal(ui.stats['В очереди'], 2);
  assert.equal(ui.stats['Принято FCM'], 2);
  assert.equal(ui.stats['Нажатия на push'], 1);
  assert.equal(ui.stats['Прочитано в приложении'], 2);
  ui.show('cancel');
  assert.equal(requests.length, 0);
  ui.load = async () => {};
  ui.confirmAction();
  ui.confirmAction();
  await new Promise(setImmediate);
  assert.equal(requests.length, 1);
  assert.match(requests[0].url, /winter\/cancel$/);
  assert.deepEqual(requests[0].body, { confirm: true });
});

test('marketing: optional actions follow the URL and mismatched Pro links never enter the queue', async () => {
  const { ui, requests } = editor();
  ui.chooseButton('open');
  assert.equal(ui.form.button, '');
  ui.changeLink('screen');
  ui.form.link = 'aireply://inbox';
  for (const code of ['open', 'details']) {
    ui.chooseButton(code);
    assert.equal(ui.payload.button, code);
    assert.equal(ui.payload.link, 'aireply://inbox');
  }
  ui.chooseButton('rules');
  assert.equal(ui.payload.link, 'https://ai-reply.kz/sandbox/giveaway');
  assert.equal(ui.payload.audience.giveaway, true);
  ui.form.link += '?lang=kk';
  ui.chooseButton('rules');
  assert.equal(ui.payload.link, 'https://ai-reply.kz/sandbox/giveaway?lang=kk');
  for (const code of ['pro', 'subscribe']) {
    ui.chooseButton(code);
    assert.equal(ui.payload.button, code);
    assert.equal(ui.payload.link, 'aireply://purchase');
    ui.form.link = 'aireply://subscription';
    ui.review();
    await new Promise(setImmediate);
    assert.match(ui.error, /кнопки/);
    assert.equal(requests.length, 0);
  }
  ui.changeLink('');
  assert.equal(ui.payload.button, '');
  assert.equal(ui.payload.link, '');
});
