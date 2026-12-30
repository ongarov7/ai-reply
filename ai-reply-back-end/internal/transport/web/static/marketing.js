(() => {
  'use strict';
  const me = JSON.parse(document.getElementById('marketing-data').textContent);
  const icons = {
    chart: 'M3 3v18h18M7 15l5-6 4 3 5-7',
    flag: 'M5 21V4c5-4 9 4 15 0v10c-6 4-10-4-15 0',
    forecast: 'M3 17l6-6 4 4 8-10m-7 0h7v7',
    send: 'M21 3 3 10l8 3 3 8z M11 13 21 3',
    calendar:
      'M5 5h14a2 2 0 0 1 2 2v12a2 2 0 0 1-2 2H5a2 2 0 0 1-2-2V7a2 2 0 0 1 2-2 M7 3v4m10-4v4M3 10h18M8 15h1m5 0h1',
    users:
      'M15 21v-2a5 5 0 0 0-5-5H7a5 5 0 0 0-5 5v2M12.5 7a4 4 0 1 1-8 0 4 4 0 1 1 8 0M17 4a3 3 0 0 1 0 6m1 4a5 5 0 0 1 4 5v2',
    team: 'M12 3 4 6v6c0 4 4 8 8 10 4-2 8-6 8-10V6zM8.5 12l2.5 2.5 5-5',
    edit: 'M16 4l4 4m-17 13 5-1L21 7a2 2 0 0 0 0-3l-1-1a2 2 0 0 0-3 0L4 16z',
    gift: 'M3 9h18v4H3zM5 13v8h14v-8M12 9v12M12 9c-10 0-8-7-5-6 3 0 5 6 5 6s2-6 5-6c3-1 5 6-5 6',
    save: 'M5 3h12l4 4v13a1 1 0 0 1-1 1H4a1 1 0 0 1-1-1V5a2 2 0 0 1 2-2 M8 3v6h8V3M7 21v-8h10v8',
    clock: 'M21 12a9 9 0 1 1-18 0 9 9 0 1 1 18 0M12 7v5l3 2',
    info: 'M21 12a9 9 0 1 1-18 0 9 9 0 1 1 18 0M12 11v5m0-9v.4',
    list: 'M4 6h.1M8 6h12M4 12h.1M8 12h12M4 18h.1M8 18h12',
    menu: 'M3 5h18M3 12h18M3 19h18',
    close: 'M6 6l12 12M6 18 18 6',
    back: 'M15 5l-7 7 7 7',
    next: 'M9 5l7 7-7 7',
    plus: 'M12 4v16M4 12h16',
    exit: 'M10 4H4v16h6M10 12h11m-5-5 5 5-5 5',
    phone: 'M7 2h10a2 2 0 0 1 2 2v16a2 2 0 0 1-2 2H7a2 2 0 0 1-2-2V4a2 2 0 0 1 2-2M11 18h2',
    refresh: 'M20 9a8.5 8.5 0 1 0 0 6M20 4v5h-5',
    external: 'M9 5H4v15h15v-5M12 12l9-9M14 3h7v7',
  };
  const menu = [
    { id: 'new', label: 'Новая рассылка', icon: 'send' },
    { id: 'campaigns', label: 'Рассылки', icon: 'list' },
    { id: 'calendar', label: 'Календарь', icon: 'calendar' },
    { id: 'page', label: 'Акция на сайте', icon: 'gift' },
    { id: 'participants', label: 'Участники', icon: 'users' },
  ];
  if (me.downloads) menu.unshift({ id: 'downloads', label: 'Скачивания', icon: 'chart' });
  if (me.admin) menu.push({ id: 'team', label: 'Доступы', icon: 'team' });
  const statuses = {
    draft: 'Черновик',
    scheduled: 'Запланирована',
    queued: 'В очереди',
    processing: 'Отправляется',
    completed: 'Завершена',
    partially_failed: 'Часть не отправлена',
    failed: 'Ошибка',
    cancelled: 'Отменена',
  };
  const languages = { ru: 'Русский', kk: 'Қазақша', en: 'English', uz: 'O‘zbekcha' };
  const web = replyPushPolicy(me.base, me.push_policy);
  const links = {
    'aireply://home': 'Главный экран',
    'aireply://subscription': 'Подписка',
    'aireply://purchase': 'Покупки',
    'aireply://keyboard': 'Настройка клавиатуры',
    'aireply://compose': 'Создать ответ',
    'aireply://templates': 'Шаблоны',
    'aireply://settings': 'Настройки',
    'aireply://profile': 'Профиль',
    'aireply://onboarding': 'Знакомство с приложением',
    'aireply://permissions': 'Разрешения',
    'aireply://paste_help': 'Помощь со вставкой',
    'aireply://inbox': 'История уведомлений',
    'aireply://notifications': 'Настройки уведомлений',
    'aireply://support': 'Чат поддержки',
  };
  const modes = { now: 'Сейчас', later: 'По времени', daily: 'Ежедневно' };
  const empty = () => ({ name: '', title: {}, body: {}, link: '', button: '', fallback: 'ru', image: false });
  const dateKZ = (date) => new Date(+new Date(date) + 18000000).toISOString();
  const dayOf = (date) => dateKZ(date).slice(0, 10);
  const local = (date, options) => new Date(date).toLocaleString('ru-RU', { ...options, timeZone: 'Asia/Almaty' });
  const token = () =>
    Array.from(crypto.getRandomValues(new Uint8Array(16)), (b) => b.toString(16).padStart(2, '0')).join('');
  const current = () => menu.find((item) => item.id === location.hash.slice(1))?.id || menu[0].id;
  const len = (text) => [...(text || '')].length;
  async function api(path, body, key) {
    const headers = { 'X-CSRF-Token': me.csrf, Accept: 'application/json' };
    const options = {
      headers,
      method: body === undefined ? 'GET' : 'POST',
      credentials: 'same-origin',
      cache: 'no-store',
    };
    if (key) headers['Idempotency-Key'] = key;
    if (body instanceof File) options.body = body;
    else if (body !== undefined) {
      headers['Content-Type'] = 'application/json';
      options.body = JSON.stringify(body);
    }
    const controller = new AbortController();
    options.signal = controller.signal;
    const timeout = setTimeout(() => controller.abort(), 45000);
    try {
      const res = await fetch(me.base + '/api/v1/admin/' + path, options);
      if (res.status === 401) {
        location.replace(me.base + '/admin/login');
        throw new Error('Войдите снова');
      }
      const data = await res.json();
      if (res.ok) return data;
      const field = data.error?.details?.field;
      const message =
        {
          403: 'Недостаточно прав. Обновите страницу и войдите снова.',
          404: 'Запись не найдена. Обновите страницу.',
          409:
            path === 'marketers'
              ? 'Этот адрес уже занят.'
              : 'Данные уже изменены. Обновите список и проверьте статус.',
          429: 'Достигнут лимит запросов. Повторите попытку позже.',
          503: 'Сервис пока недоступен. Проверьте настройки отправки.',
        }[res.status] ||
        {
          button: 'Проверьте соответствие кнопки и ссылки.',
          link: 'Проверьте адрес назначения и окружение сайта.',
          giveaway: 'Проверьте тему, публикацию акции и подписку на уведомления о розыгрыше.',
          media: 'Проверьте формат и размер файла.',
          scheduled_at: 'Выберите время в будущем.',
          daily_until: 'Проверьте дату последнего повтора.',
          password: 'Укажите пароль длиной от 16 до 128 символов.',
          email: 'Проверьте адрес электронной почты.',
        }[field];
      throw new Error(
        message ||
          (res.status === 400
            ? 'Проверьте заполнение полей и длину текста.'
            : 'Не удалось выполнить действие. Проверьте список перед повтором.'),
      );
    } catch (e) {
      if (e.name === 'AbortError' || e instanceof TypeError || e instanceof SyntaxError)
        throw new Error('Нет ответа от сервера. Проверьте соединение и статус рассылки перед повтором.');
      throw e;
    } finally {
      clearTimeout(timeout);
    }
  }
  let toastTimer,
    previewTimer,
    loadSeq = 0,
    reachSeq = 0,
    clockTimer;
  const app = Vue.createApp({
    data: () => ({
      me,
      menu,
      statuses,
      languages,
      langs: Object.keys(languages),
      links,
      web,
      linkType: '',
      modes,
      view: current(),
      drawer: false,
      clock: Date.now(),
      loading: true,
      ready: false,
      worker: false,
      busy: false,
      modal: '',
      error: '',
      notice: '',
      chosen: null,
      form: empty(),
      lang: 'ru',
      giveaway: false,
      platform: '',
      pro: '',
      language: '',
      timing: 'now',
      start: '',
      until: '',
      reach: null,
      reachError: '',
      draft: null,
      requestKey: token(),
      testKey: token(),
      items: [],
      listPage: 1,
      total: 0,
      filter: '',
      day: '',
      month: 0,
      stage: 1,
      numbers: [],
      winner: 0,
      winnerAccount: '',
      candidate: '',
      canRecord: false,
      page: null,
      team: [],
      member: null,
      invite: { name: '', email: '', password: '' },
      password: '',
    }),
    computed: {
      heading() {
        return menu.find((m) => m.id === this.view).label;
      },
      previewLocale() {
        return (this.form.title[this.lang]?.trim() || this.form.body[this.lang]?.trim()) ? this.lang : this.form.fallback;
      },
      linkInvalid() {
        if (this.linkType === 'url') return !web.web(this.form.link);
        if (this.linkType === 'screen') return !Object.hasOwn(links, this.form.link);
        return !!this.form.link;
      },
      checkedLink() {
        return this.linkInvalid ? '' : this.form.link;
      },
      requiresGiveaway() {
        return this.form.button === 'rules' || web.giveaway(this.form.link);
      },
      audience() {
        return {
          giveaway: this.giveaway || this.form.image || this.requiresGiveaway,
          pro: this.pro,
          platforms: this.platform ? [this.platform] : [],
          languages: this.language ? [this.language] : [],
        };
      },
      payload() {
        return { ...this.form, image: this.form.image && this.platform !== 'ios', audience: this.audience };
      },
      fingerprint() {
        return JSON.stringify(this.payload);
      },
      today() {
        return dayOf(this.clock);
      },
      minStart() {
        return dateKZ(this.clock + 60000).slice(0, 16);
      },
      scheduledAt() {
        return this.start ? this.start + ':00+05:00' : '';
      },
      monthStart() {
        const d = new Date(this.today + 'T00:00:00Z');
        d.setUTCDate(1);
        d.setUTCMonth(d.getUTCMonth() + this.month);
        return d;
      },
      monthLabel() {
        const label = local(this.monthStart, { month: 'long', year: 'numeric' });
        return label[0].toUpperCase() + label.slice(1);
      },
      days() {
        const d = new Date(this.monthStart),
          days = Array((d.getUTCDay() + 6) % 7).fill('');
        while (d.getUTCMonth() === this.monthStart.getUTCMonth()) {
          days.push(dayOf(d));
          d.setUTCDate(d.getUTCDate() + 1);
        }
        return days;
      },
      dayCount() {
        return Object.fromEntries(
          this.days.filter(Boolean).map((d) => [d, this.items.filter((c) => this.occurs(c, d)).length]),
        );
      },
      shown() {
        return this.view === 'calendar'
          ? this.items.filter((c) => !this.day || this.occurs(c, this.day))
          : this.items;
      },
      stats() {
        const c = this.chosen,
          s = c.stats;
        return {
          Получатели: c.recipients,
          Устройства: s.total,
          'В очереди': (s.queued || 0) + (s.sending || 0) + (s.retrying || 0),
          'Принято FCM': s.provider_accepted,
          'Нажатия на push': s.opened,
          'Прочитано в приложении': s.read,
          Ошибки: s.provider_failed + s.invalid_token,
          Пропущено: s.skipped + s.cancelled,
        };
      },
      question() {
        return {
          result: this.candidate ? 'Подтвердить победителя?' : 'Снять результат?',
          send: 'Отправить рассылку?',
          schedule: 'Запланировать рассылку?',
          test: 'Отправить себе тест?',
          cancel: 'Отменить рассылку?',
          publish: 'Опубликовать страницу?',
          pause: 'Снять страницу с публикации?',
          password: 'Сменить пароль?',
          status: this.member?.is_active ? 'Закрыть доступ?' : 'Восстановить доступ?',
        }[this.modal];
      },
    },
    watch: {
      fingerprint() {
        this.requestKey = token();
        this.testKey = token();
      },
      requiresGiveaway(required) {
        if (required) this.giveaway = true;
      },
      audience() {
        this.reach = null;
        reachSeq++;
        clearTimeout(previewTimer);
        previewTimer = setTimeout(() => this.preview(), 350);
      },
      month() {
        this.day = '';
      },
      error(value) {
        if (value && !this.modal)
          this.$nextTick(() => document.querySelector('main .error')?.scrollIntoView({ block: 'nearest' }));
      },
    },
    methods: {
      len,
      changeLink(type) {
        this.linkType = type;
        this.form.link = type === 'screen' ? 'aireply://home' : '';
        this.syncButton();
      },
      buttonName: replyPushButtonName,
      chooseButton(code) {
        if (!web.canChoose(code, this.checkedLink)) return;
        this.form.button = code;
        this.form.link = web.buttonTarget(code, this.form.link);
        if (code === 'pro' || code === 'subscribe') this.linkType = 'screen';
        if (code === 'rules') {
          this.linkType = 'url';
          this.giveaway = true;
        }
      },
      syncButton() {
        if (!web.buttonAllowed(this.form.button, this.checkedLink)) this.form.button = '';
      },
      destination(link) {
        if (!link) return 'Без ссылки';
        return Object.hasOwn(links, link) ? links[link] + ' · ' + link : link;
      },
      count(n) {
        return n == null ? '—' : n.toLocaleString('ru-RU');
      },
      people(n) {
        return { one: 'пользователь', few: 'пользователя' }[new Intl.PluralRules('ru').select(n)] || 'пользователей';
      },
      format(d) {
        return local(d, { day: 'numeric', month: 'short', year: 'numeric', hour: '2-digit', minute: '2-digit' });
      },
      shortDate(d) {
        return local(d + 'T00:00:00Z', { day: 'numeric', month: 'long', year: 'numeric' });
      },
      draw(n) {
        return this.shortDate(new Date(Date.UTC(2027, 0, 3 + 7 * (n - 1))).toISOString().slice(0, 10));
      },
      occurs(c, d) {
        if (!c.schedule?.next_at) return false;
        const first = dayOf(c.schedule.next_at);
        return d >= first && d <= (c.schedule.daily_until || first);
      },
      audienceName(a) {
        return [
          a.giveaway ? 'Розыгрыш' : 'Пакеты ответов',
          { with: 'С Pro', without: 'Без Pro' }[a.pro] || 'Все подписки',
          a.platforms?.[0] || 'iOS и Android',
          languages[a.languages?.[0]] || 'Все языки',
        ].join(' · ');
      },
      go(id) {
        if (this.busy) return;
        this.drawer = false;
        if (this.view !== id) location.hash = id;
      },
      route() {
        this.close();
        this.drawer = false;
        this.error = '';
        this.view = current();
        window.scrollTo(0, 0);
        this.filter = '';
        this.listPage = 1;
        this.day = '';
        this.password = '';
        this.invite.password = '';
        this.load();
      },
      async load() {
        const seq = ++loadSeq;
        this.loading = true;
        this.error = '';
        const calendar = this.view === 'calendar';
        try {
          if (this.view === 'downloads') return;
          if (this.view === 'page') {
            this.page = null;
            this.page = await api('marketing/page');
          } else if (this.view === 'team') this.team = (await api('marketers')).marketers;
          else if (this.view === 'participants') await this.loadNumbers();
          else {
            const q = calendar ? '?status=scheduled&limit=100&page=' : '?status=' + this.filter + '&limit=20&page=';
            const data = await api('marketing/campaigns' + q + (calendar ? 1 : this.listPage));
            if (seq !== loadSeq) return;
            this.ready = data.ready;
            this.worker = data.worker;
            this.total = data.total;
            const all = data.campaigns;
            if (calendar) {
              for (let i = 2; (i - 1) * 100 < data.total && seq === loadSeq; i++)
                all.push(...(await api('marketing/campaigns' + q + i)).campaigns);
              all.sort((a, b) => Date.parse(a.schedule.next_at) - Date.parse(b.schedule.next_at));
            }
            if (seq === loadSeq) this.items = all;
            if (this.view === 'new') await this.preview();
          }
        } catch (e) {
          if (seq === loadSeq) {
            this.items = [];
            this.error = e.message;
          }
        } finally {
          if (seq === loadSeq) this.loading = false;
        }
      },
      async preview() {
        clearTimeout(previewTimer);
        const seq = ++reachSeq;
        this.reachError = '';
        try {
          const result = await api('marketing/preview', this.audience);
          if (seq !== reachSeq) return false;
          this.reach = result;
          return true;
        } catch (e) {
          if (seq === reachSeq) {
            this.reach = null;
            this.reachError = e.message;
          }
          return false;
        }
      },
      async run(fn) {
        if (this.busy) return;
        this.busy = true;
        this.error = '';
        try {
          await fn();
        } catch (e) {
          this.error = e.message;
        } finally {
          this.busy = false;
        }
      },
      toast(message) {
        clearTimeout(toastTimer);
        this.notice = message;
        toastTimer = setTimeout(() => (this.notice = ''), 5000);
      },
      show(name) {
        this.error = '';
        this.modal = name;
        this.$nextTick(() => {
          if (!this.$refs.dialog.open) this.$refs.dialog.showModal();
        });
      },
      close() {
        this.modal = '';
        this.error = '';
        this.password = '';
        this.$refs.dialog?.close();
      },
      details(c) {
        this.chosen = c;
        this.show('detail');
      },
      compose(date, c, edit = false) {
        this.close();
        this.form = empty();
        this.linkType = '';
        this.draft = null;
        this.lang = 'ru';
        this.giveaway = false;
        this.platform = '';
        this.language = '';
        this.pro = '';
        this.timing = date ? 'later' : 'now';
        this.start = date ? date + 'T12:00' : '';
        this.until = '';
        if (c) {
          const f = this.form;
          f.name = c.name;
          f.link = c.link || '';
          f.button = c.button || '';
          this.linkType = !f.link ? '' : Object.hasOwn(links, f.link) ? 'screen' : 'url';
          f.fallback = c.fallback;
          this.lang = c.fallback;
          f.image = c.image;
          for (const [l, message] of Object.entries(c.text)) {
            f.title[l] = message.title;
            f.body[l] = message.body;
          }
          this.platform = c.audience.platforms?.[0] || '';
          this.language = c.audience.languages?.[0] || '';
          this.giveaway = !!(c.audience.giveaway || c.image || this.requiresGiveaway);
          this.pro = c.audience.pro || '';
          // Recreate legacy drafts under the stricter filter. Sending an old
          // id would otherwise use its original (wider) audience snapshot.
          if (edit) this.draft = {
            id: c.id,
            text: this.audience.giveaway === !!c.audience.giveaway ? this.fingerprint : '',
          };
        }
        this.requestKey = token();
        this.testKey = token();
        this.go('new');
      },
      validate() {
        if (!web.buttonAllowed(this.form.button, this.checkedLink)) throw new Error('Проверьте соответствие кнопки и ссылки.');
        if (this.linkInvalid) throw new Error('Укажите разрешённый адрес или выберите «Без ссылки».');
        for (const l of this.langs) {
          const title = this.form.title[l]?.trim(),
            body = this.form.body[l]?.trim();
          if (!title && !body && this.form.fallback !== l) continue;
          if (len(title) > 80 || len(body) > 400) {
            this.lang = l;
            throw new Error('Сократите заголовок до 80 символов, а текст до 400.');
          }
          if (!title || !body) {
            this.lang = l;
            throw new Error('Заполните заголовок и текст на языке ' + languages[l] + '.');
          }
        }
      },
      review(test = false) {
        this.run(async () => {
          this.validate();
          if (test) {
            this.show('test');
            return;
          }
          if (this.timing !== 'now' && (!this.start || Date.parse(this.scheduledAt) <= Date.now()))
            throw new Error('Укажите время отправки в будущем по Алматы.');
          if (this.timing === 'daily' && (!this.until || this.until < this.start.slice(0, 10)))
            throw new Error('Укажите дату последнего повтора.');
          const original = this.fingerprint;
          if (!(await this.preview()) || this.view !== 'new' || original !== this.fingerprint)
            throw new Error('Не удалось подтвердить охват. Проверьте сообщение и аудиторию ещё раз.');
          if (this.timing === 'now' && !this.reach.devices)
            throw new Error(
              this.audience.giveaway
                ? 'Нет получателей. Проверьте публикацию акции, согласия на сайте и фильтры аудитории.'
                : 'Нет доступных устройств для отправки. Проверьте аудиторию.',
            );
          this.show(this.timing === 'now' ? 'send' : 'schedule');
        });
      },
      create(action) {
        this.run(async () => {
          this.validate();
          if (action === 'test') {
            const result = await api('marketing/test', this.payload, this.testKey);
            this.testKey = token();
            this.close();
            this.toast(
              result.devices ? 'Тест поставлен в очередь.' : 'Нет доступных устройств на адресе ' + me.email,
            );
            return;
          }
          const snapshot = this.fingerprint;
          let id = this.draft?.text === snapshot ? this.draft.id : '';
          if (!id) {
            const created = await api('marketing/campaigns', this.payload, this.requestKey);
            id = created.id;
            this.draft = { id, text: snapshot };
          }
          if (action !== 'draft') {
            const command = { confirm: true };
            if (action === 'schedule') {
              command.at = this.scheduledAt;
              command.daily_until = this.timing === 'daily' ? this.until : '';
            }
            await api('marketing/campaigns/' + id + '/' + action, command);
          }
          this.close();
          this.toast(
            { send: 'Рассылка в очереди', draft: 'Черновик сохранён', schedule: 'Рассылка запланирована' }[action],
          );
          this.requestKey = token();
          this.form = empty();
          this.linkType = '';
          this.draft = null;
          this.giveaway = false;
          this.pro = this.platform = this.language = this.until = this.start = '';
          this.lang = 'ru';
          this.timing = 'now';
          location.hash = action === 'schedule' ? 'calendar' : 'campaigns';
        });
      },
      confirmAction() {
        if (this.modal === 'result')
          return this.run(async () => {
            await api('marketing/winner', {
              stage: this.stage,
              number: this.candidate,
              previous: this.winner,
              confirm: true,
            });
            this.close();
            this.toast('Результат обновлён');
            await this.loadNumbers();
          });
        if (this.modal === 'pause' || this.modal === 'publish') return this.savePage(this.modal === 'publish');
        if (this.modal === 'status' || this.modal === 'password') return this.manage(this.modal);
        if (this.modal === 'cancel')
          return this.run(async () => {
            await api('marketing/campaigns/' + this.chosen.id + '/cancel', { confirm: true });
            this.close();
            this.toast('Рассылка отменена');
            await this.load();
          });
        if (['send', 'test', 'schedule'].includes(this.modal)) this.create(this.modal);
      },
      upload(event, field) {
        const file = event.target.files[0];
        if (!file) return;
        event.target.value = '';
        this.run(async () => {
          const video = field === 'video_url';
          if (
            file.size > (video ? 12 : 5) * 1048576 ||
            !(video ? file.type === 'video/mp4' : ['image/jpeg', 'image/png'].includes(file.type))
          )
            throw new Error('Проверьте формат и размер файла.');
          const data = await api('marketing/media', file);
          this.page[field] = data.url;
          this.toast('Файл загружен. Сохраните изменения.');
        });
      },
      savePage(published) {
        this.run(async () => {
          this.page = await api('marketing/page', { ...this.page, published });
          this.close();
          this.toast(published ? 'Страница опубликована' : 'Сохранено в черновиках');
        });
      },
      async loadNumbers() {
        this.numbers = [];
        this.error = '';
        this.winner = 0;
        this.winnerAccount = '';
        this.candidate = '';
        this.canRecord = false;
        const stage = this.stage;
        try {
          const data = await api('marketing/participants?stage=' + stage);
          if (this.stage === stage) {
            this.numbers = data.numbers;
            this.winner = data.winner;
            this.winnerAccount = data.winner_account;
            this.canRecord = data.can_record;
          }
        } catch (e) {
          this.error = e.message;
        }
      },
      async copyURL() {
        const url = location.origin + me.base + '/giveaway';
        try {
          await navigator.clipboard.writeText(url);
          this.toast('Ссылка скопирована');
        } catch {
          this.toast(url);
        }
      },
      download() {
        const url = URL.createObjectURL(
          new Blob(['\uFEFFНомер участника\r\n' + this.numbers.join('\r\n')], { type: 'text/csv;charset=utf-8' }),
        );
        const a = document.createElement('a');
        a.href = url;
        a.download = 'reply-stage-' + this.stage + '.csv';
        a.click();
        setTimeout(() => URL.revokeObjectURL(url), 1000);
      },
      manage(action) {
        this.run(async () => {
          if (action === 'create') {
            await api('marketers', this.invite);
            this.invite = { name: '', email: '', password: '' };
          } else
            await api(
              'marketers/' + this.member.id + '/' + action,
              action === 'status' ? { is_active: !this.member.is_active } : { password: this.password },
            );
          this.close();
          this.toast(action === 'create' ? 'Аккаунт создан' : 'Доступ обновлён');
          await this.load();
        });
      },
    },
    mounted() {
      addEventListener('hashchange', this.route);
      addEventListener('resize', () => {
        if (innerWidth > 1080) this.drawer = false;
      });
      clockTimer = setInterval(() => {
        this.clock = Date.now();
      }, 15000);
      this.load();
    },
    unmounted() {
      clearInterval(clockTimer);
      clearTimeout(previewTimer);
      clearTimeout(toastTimer);
      removeEventListener('hashchange', this.route);
    },
  });
  app.config.compilerOptions.delimiters = ['[[', ']]'];
  if (me.downloads && window.ReplyDownloads) app.component('download-panel', window.ReplyDownloads(api, me));
  app.component('push-preview', ReplyPushPreview);
  app.component('ico', {
    props: ['name'],
    render() {
      return Vue.h('svg', { viewBox: '0 0 24 24', 'aria-hidden': 'true' }, [Vue.h('path', { d: icons[this.name] })]);
    },
  });
  app.mount('#studio');
})();
