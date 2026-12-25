// Shared by the marketing workspace and the administrator's Vue application.
// Only the short action code goes on the wire. The app renders its own label.
const replyPushButtons = {
  ru: { open: 'Открыть', subscribe: 'Оформить Pro', pro: 'Посмотреть Pro', details: 'Подробнее', rules: 'Условия акции' },
  kk: { open: 'Ашу', subscribe: 'Pro-ға жазылу', pro: 'Pro нұсқасын көру', details: 'Толығырақ', rules: 'Акция шарттары' },
  en: { open: 'Open', subscribe: 'Subscribe to Pro', pro: 'View Pro', details: 'Learn more', rules: 'Promotion rules' },
  uz: { open: 'Ochish', subscribe: 'Pro’ga obuna bo‘lish', pro: 'Pro’ni ko‘rish', details: 'Batafsil', rules: 'Aksiya shartlari' },
};

function replyPushButtonName(code, locale) {
  if (!Object.hasOwn(replyPushButtons.ru, code)) return '';
  return (replyPushButtons[locale] || replyPushButtons.ru)[code];
}

// Match the raw route, before URL parsers can normalise backslashes, dot
// segments, encoded host names, default ports or empty fragments.
function replyPushPolicy(base, policy) {
  const enabled = !!policy?.web;
  const giveawayWords = new RegExp(policy.giveaway, 'u');
  function mentions(name, titles, bodies) {
    // See notifications.giveawayContent. A missing translation uses the
    // campaign fallback. Never let a secondary translation bypass consent.
    const text = [name, ...Object.keys(titles).map(key => (titles[key] || '') + (bodies[key] || ''))];
    return text.some(value => giveawayWords.test((value || '').replace(/[^\p{L}\p{Nd}]/gu, '').toLowerCase()));
  }
  const prefix = 'https://ai-reply.kz' + (base === '/sandbox' ? '/sandbox' : '');
  const paths = ['app', 'offer', 'terms', 'privacy', 'support', 'account/delete', 'giveaway'];
  const pages = paths.map(path => prefix + '/' + path);
  function web(link) {
    if (!enabled || typeof link !== 'string' || !link.startsWith(prefix + '/')) return false;
    const [address, ...query] = link.split('?');
    return pages.includes(address) && (!query.length ||
      (query.length === 1 && ['lang=ru', 'lang=kk', 'lang=en', 'lang=uz'].includes(query[0])));
  }
  const giveaway = link => web(link) && link.split('?')[0] === prefix + '/giveaway';
  const purchase = code => code === 'pro' || code === 'subscribe';
  function buttonTarget(code, link) {
    if (purchase(code)) return 'aireply://purchase';
    if (code === 'rules') return giveaway(link) ? link : prefix + '/giveaway';
    return link;
  }
  function buttonAllowed(code, checkedLink) {
    if (!code) return true;
    if (!Object.hasOwn(replyPushButtons.ru, code) || !checkedLink) return false;
    if (code === 'rules') return giveaway(checkedLink);
    return buttonTarget(code, checkedLink) === checkedLink;
  }
  return {
    enabled, prefix, paths, pages, mentions, web, giveaway,
    buttons: Object.keys(replyPushButtons.ru),
    buttonAllowed, buttonTarget,
    canChoose: (code, checkedLink) => !code || purchase(code) || (code === 'rules' ? enabled : !!checkedLink),
  };
}

// Both Vue apps use the same preview, with different interpolation delimiters.
// No campaign-supplied image URL is ever fetched. A failed banner leaves text.
var ReplyPushPreview = {
  props: {
    title: String, body: String, base: String, image: Boolean,
    now: String, missingImage: String, language: String, button: String,
  },
  data: () => ({ broken: false }),
  computed: {
    buttonLabel() { return replyPushButtonName(this.button, this.language); },
  },
  watch: {
    image() { this.broken = false; },
  },
  template: `
    <div class="push-samples">
      <div v-for="platform in ['iPhone', 'Android']" :key="platform" :class="['push-sample', platform]">
        <span class="sample-platform" v-text="platform"></span>
        <div class="sample-card">
          <img class="sample-icon" :src="base + '/static/reply-ai-icon.png'" width="36" height="36" alt="">
          <span class="sample-app">Reply AI</span>
          <span class="sample-age" v-text="now"></span>
          <strong :lang="language" v-text="title"></strong>
          <span :lang="language" class="sample-copy" v-text="body"></span>
          <template v-if="image && platform === 'Android'">
            <img v-if="!broken" class="sample-image" :src="base + '/static/giveaway.jpg'" alt="" @error="broken=true">
            <small v-else class="sample-fallback" role="status" v-text="missingImage"></small>
          </template>
          <span v-if="buttonLabel" class="sample-action" :lang="language" v-text="buttonLabel"></span>
        </div>
      </div>
    </div>`,
};
