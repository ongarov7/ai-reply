const test = require('node:test');
const assert = require('node:assert/strict');
const fs = require('node:fs');
const path = require('node:path');
const vm = require('node:vm');
const { webcrypto } = require('node:crypto');

const staticFile = file => fs.readFileSync(path.join(__dirname, 'static', file), 'utf8');
const policy = { web: true };

function adminEditor(prefix = '', initial) {
  const context = vm.createContext({ console, URLSearchParams, Intl, setTimeout() {} });
  const boot = { base_path: prefix, locale: 'ru', admin: { email: 'staff@example.test' }, csrf: 'fixture',
    locales: ['ru'], i18n: { ru: {} }, push_policy: policy };
  vm.runInContext(staticFile('vendor/vue.global.prod.js'), context);
  vm.runInContext(staticFile('push-editor.js'), context);
  const requests = [];
  const app = { config: { globalProperties: {} }, component() {}, mount() {} };
  let root;
  Object.assign(context, {
    window: { Vue: { ...context.Vue, createApp(component) { root = component; return app; } },
      addEventListener() {}, scrollTo() {}, crypto: webcrypto },
    document: { getElementById() { return { textContent: JSON.stringify(boot), classList: { remove() {} } }; } },
    location: { pathname: prefix + '/admin/notifications/new', search: '' },
    history: { pushState() {} },
    async fetch(url, options) {
      requests.push({ url, body: JSON.parse(options.body), headers: options.headers });
      return { ok: true, status: 200, json: async () => ({ id: 'new', device_count: 1 }) };
    },
  });
  vm.runInContext(staticFile('admin-app.js'), context);
  const { CampaignForm, CampaignDetail } = root.components.Notifications.components;
  const form = { initial, meta: { status: { enabled: true, fcm: true } } };
  Object.assign(form, CampaignForm.data.call(form), CampaignForm.methods);
  for (const [key, get] of Object.entries(CampaignForm.computed)) Object.defineProperty(form, key, { get });
  if (!initial) {
    form.form.name = 'Для команды';
    form.form.title.ru = 'Заголовок';
    form.form.body.ru = 'Текст';
  }
  return { form, requests, context, detail: CampaignDetail, editor: CampaignForm };
}

test('push editors: only the exact informational origin, paths, language and environment are clickable', () => {
  const { context } = adminEditor();
  for (const base of ['', '/sandbox']) {
    const valid = context.replyPushPolicy(base, policy).web;
    const prefix = 'https://ai-reply.kz' + base;
    for (const page of ['app', 'terms', 'privacy', 'offer', 'support', 'account/delete', 'giveaway']) {
      for (const query of ['', '?lang=kk', '?lang=ru', '?lang=uz', '?lang=en']) {
        assert.equal(valid(prefix + '/' + page + query), true);
      }
    }
    for (const bad of [
      null, '', 'http://ai-reply.kz/app', 'javascript:alert(1)', 'data:text/html,X', 'aireply://home',
      'https://ai-reply.kz.evil.invalid/app', 'https://ai-reply.kz@evil.invalid/app', 'https://evil.invalid@ai-reply.kz/app',
      'https://www.ai-reply.kz/app', 'https://ai-reply.kz:443/app', 'https://ai-reply.kz./app', 'https://%61i-reply.kz/app',
      prefix + '/app?', prefix + '/app#', prefix + '/app?lang=ru&lang=ru', prefix + '/app?lang=%72u', prefix + '/app?lang=fr',
      prefix + '/app?next=https://example.test', prefix + '/app?lang=ru#foo', prefix + '/app?lang=ru&next=/payment',
      prefix + '/payment', prefix + '/account', prefix + '/x/../app', prefix + '/%61pp', prefix + '/app/', prefix + '/app\n',
      base ? 'https://ai-reply.kz/app' : 'https://ai-reply.kz/sandbox/app',
    ]) assert.equal(valid(bad), false, String(bad));
    assert.equal(context.replyPushPolicy(base, { ...policy, web: false }).web(prefix + '/app'), false);
  }
});

test('admin: copied URL, banner, filters and dedicated self-test do not change the full campaign', async () => {
  const link = 'https://ai-reply.kz/sandbox/giveaway?lang=ru';
  const { form, requests } = adminEditor('/sandbox', {
    link, category: 'marketing', name: 'Кампания', audience: { platforms: ['android'], languages: ['ru'], plan_ids: ['plan'] },
    fallback_locale: 'ru', title: { ru: 'Новости' }, body: { ru: 'Текст' }, data: { marketing_image: '/static/giveaway.jpg', button: 'rules' },
  });
  assert.equal(form.form.linkType, 'url');
  assert.equal(form.checkedLink, link);
  assert.equal(form.payload.image, true);
  assert.equal(form.payload.audience.giveaway, true);
  assert.deepEqual(Object.keys(form.payload.data), []);
  form.openConfirm(true);
  assert.equal(requests.length, 0);
  await Promise.all([form.submit(true), form.submit(true)]);
  assert.equal(requests.length, 1);
  assert.equal(requests[0].url, '/sandbox/api/v1/admin/notifications/test');
  assert.deepEqual(requests[0].body.audience, { emails: ['staff@example.test'], giveaway: true });
  assert.equal(requests[0].headers['X-CSRF-Token'], 'fixture');
  assert.equal(requests[0].body.send, undefined);
  assert.equal(requests[0].body.link, link);
  assert.equal(requests[0].body.button, 'rules');
  assert.equal(form.confirming, false);
  await form.submit(true);
  assert.equal(requests.length, 1);
  form.openConfirm(false);
  await Promise.all([form.submit(true), form.submit(true)]);
  assert.equal(requests.length, 2);
  assert.equal(requests[1].body.link, link);
  assert.equal(requests[1].body.button, 'rules');
  assert.notEqual(requests[0].headers['Idempotency-Key'], requests[1].headers['Idempotency-Key']);
  assert.deepEqual(requests[1].body.audience, { giveaway: true, platforms: ['android'], languages: ['ru'], plan_ids: ['plan'] });
});

test('admin: unsafe links, missing language pairs and reserved fields never reach the network', async () => {
  const { form, requests } = adminEditor();
  form.form.linkType = 'url';
  form.form.url = 'https://ai-reply.kz/app?redirect=https://example.test';
  form.openConfirm(false);
  assert.equal(form.checkedLink, '');
  assert.equal(form.confirming, false);
  await form.submit(false);
  assert.equal(requests.length, 0);
  form.form.linkType = 'screen';
  form.form.screen = 'inbox';
  assert.equal(form.checkedLink, 'aireply://inbox');
  form.form.screen = 'unknown';
  assert.equal(form.localProblem().field, 'link');
  form.form.linkType = '';
  form.form.body.kk = 'Мәтін';
  assert.equal(form.localProblem().field, 'title.kk');
  form.form.title.kk = 'Ұ-Т-Ы-С';
  assert.equal(form.audienceJSON.giveaway, undefined);
  form.form.data = [{ key: 'conversation_id', value: '123' }];
  assert.equal(form.localProblem().field, 'data.conversation_id');
  assert.equal(form.payload.link, '');
});

test('admin: prize text and translations preserve the chosen audience when editing and copying', () => {
  const { form, detail } = adminEditor();
  form.form.name = 'Розыгрыш';
  form.form.title.ru = 'Дарим 1 000 000 ₸ 🎁';
  form.form.body.ru = 'Оформи подписку Pro и получи шанс выиграть 100 000 ₸. Первые итоги 3 января.';
  form.form.title.en = 'Giveaway';
  form.form.body.en = 'Prize draw';
  assert.equal(form.requiresGiveaway, false);
  for (const giveaway of [false, true]) {
    form.form.giveaway = giveaway;
    const data = form.payload;
    assert.equal(!!data.audience.giveaway, giveaway);
    assert.equal(detail.computed.safeDraft.call({ data, web: form.web, m: form.m }), true);
    const copy = adminEditor('', data).form;
    assert.equal(copy.requiresGiveaway, false);
    assert.equal(!!copy.payload.audience.giveaway, giveaway);
  }
});

test('admin: a legacy draft cannot skip the fresh consent check or lose recipient constraints when copied', () => {
  const { form, detail } = adminEditor();
  const state = { web: form.web, m: form.m, data: { ...form.payload, link: 'https://ai-reply.kz/giveaway' } };
  const safe = () => detail.computed.safeDraft.call(state);
  assert.equal(safe(), false);
  state.data.audience.giveaway = true;
  assert.equal(safe(), true);
  state.data.link = 'https://ai-reply.kz/checkout';
  assert.equal(safe(), false);
  state.data.link = 'aireply://notifications';
  state.data.category = 'system';
  assert.equal(safe(), false);
  state.data.category = 'marketing';
  assert.equal(detail.computed.canCopy.call(state), true);
  state.data.audience.redacted_people = 1;
  assert.equal(detail.computed.canCopy.call(state), false);
});

test('shared previews compile for both Vue delimiters, contain text only on iPhone and hide broken Android images', () => {
  const { context } = adminEditor();
  const component = context.ReplyPushPreview;
  for (const delimiters of [['{{', '}}'], ['[[', ']]']]) {
    const render = context.Vue.compile(component.template, { delimiters, decodeEntities: text => text });
    const props = { title: '<b>Title</b>', body: 'Body', image: true, base: '/sandbox', broken: false,
      now: 'now', language: 'ru', missingImage: 'missing' };
    Object.defineProperty(props, 'buttonLabel', { get: component.computed.buttonLabel });
    const cards = () => Array.from(render(props, []).children[0].children, node => node.children[1]);
    function find(node, cls) {
      if (node.props?.class === cls) return node;
      if (Array.isArray(node.children)) return node.children.map(child => find(child, cls)).find(Boolean);
    }
    const [ios, android] = cards();
    assert.equal(ios.children.find(item => item.type === 'strong').props.textContent, props.title);
    assert.equal(find(android, 'sample-copy').props.textContent, props.body);
    assert.equal(find(ios, 'sample-image'), undefined);
    assert.equal(find(ios, 'sample-action'), undefined);
    props.button = 'subscribe';
    for (const sample of cards()) assert.equal(find(sample, 'sample-action').props.textContent, 'Оформить Pro');
    props.language = 'en';
    assert.equal(find(cards()[0], 'sample-action').props.textContent, 'Subscribe to Pro');
    const image = find(android, 'sample-image');
    assert.equal(image.props.src, '/sandbox/static/giveaway.jpg');
    image.props.onError();
    const fallback = cards()[1];
    assert.equal(find(fallback, 'sample-fallback').props.textContent, 'missing');
    assert.equal(find(fallback, 'sample-copy').props.textContent, props.body);
  }
});

test('admin: both Pro actions select native purchase, rules respect the environment, custom data cannot override them', () => {
  for (const prefix of ['', '/sandbox']) {
    const { form } = adminEditor(prefix);
    form.chooseButton('details');
    assert.equal(form.payload.button, '');
    for (const code of ['pro', 'subscribe']) {
      form.chooseButton(code);
      assert.equal(form.payload.button, code);
      assert.equal(form.payload.link, 'aireply://purchase');
      form.form.screen = 'subscription';
      assert.equal(form.localProblem().field, 'button');
      form.syncButton();
      assert.equal(form.payload.button, '');
    }
    form.chooseButton('rules');
    assert.equal(form.payload.link, 'https://ai-reply.kz' + prefix + '/giveaway');
    assert.equal(form.payload.audience.giveaway, true);
    assert.equal(form.payload.button, 'rules');
    form.form.data = [{ key: 'button', value: 'pro' }];
    assert.equal(form.localProblem().field, 'data.button');
    form.form.linkType = '';
    form.syncButton();
    assert.equal(form.payload.button, '');
  }
});
