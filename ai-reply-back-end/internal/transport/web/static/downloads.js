window.ReplyDownloads = (api, me) => {
  'use strict';
  const platforms = ['ios', 'android'];
  const names = { ios: 'iOS', android: 'Android' };
  const stores = { ios: 'App Store', android: 'Google Play' };
  const fmt = new Intl.NumberFormat('ru-RU');
  const number = value => value == null ? '—' : fmt.format(value);
  const date = value => new Date(value + 'T00:00:00Z').toLocaleDateString('ru-RU', {
    day: 'numeric', month: 'short', timeZone: 'UTC',
  });
  const total = row => row.ios == null || row.android == null ? null : row.ios + row.android;
  const range = rows => rows.length < 2 ? (rows.length ? date(rows[0].date) : '') :
    date(rows[0].date) + ' – ' + date(rows.at(-1).date);
  const presets = [
    [1, 'Сегодня'], [-1, 'Вчера'], [7, '7 дней'], [14, '14 дней'], [30, '30 дней'], [0, 'Даты'],
  ];
  const withoutTests = (row, tests) => ({
    ...row, ios: row.ios - (tests?.ios || 0), android: row.android - (tests?.android || 0),
  });
  const sum = (rows, key) => {
    const values = rows.map(row => row[key]).filter(Number.isFinite);
    return values.length ? values.reduce((a, b) => a + b, 0) : null;
  };
  const counts = rows => ({ ios: sum(rows, 'ios'), android: sum(rows, 'android') });
  // Carry the selected dates from the admin overview to the full panel in this SPA only.
  let selection;
  // The snapshot belongs to this browser tab and dashboard role. No account details
  // or client identifiers are persisted in the measurement.
  const storageKey = 'marketing-start:filtered:' + me.base + ':' + (me.admin ? 'admin' : 'marketer');
  function readStart() {
    try {
      const saved = JSON.parse(sessionStorage.getItem(storageKey));
      if (saved && Number.isFinite(saved.ios) && Number.isFinite(saved.android) && typeof saved.at === 'string') return saved;
    } catch { /* Optional when browser storage is disabled. */ }
    return null;
  }
  return {
    template: '#downloads-template',
    props: { compact: Boolean, autoRefresh: { type: Boolean, default: true }, refreshKey: Number },
    emits: ['open'],
    watch: {
      refreshKey() { this.refresh(); },
      autoRefresh(on) { if (on) this.poll(); },
    },
    data: () => ({
      platforms, names, stores, presets, dataSet: null, storeMode: false, period: 1,
      from: '', to: '', draftFrom: '', draftTo: '', picking: false, dateError: '',
      disposed: false, loading: false, failed: false, cursor: null, start: readStart(), timer: 0,
    }),
    computed: {
      // Only installation data has a test subset. Store figures are never adjusted.
      days() {
        return this.dataSet.days.map((r, i) => withoutTests(r, this.dataSet.tests?.days[i]));
      },
      today() { return this.days.at(-1); },
      yesterday() { return this.days.at(-2); },
      yesterdaySoFar() { return withoutTests(this.dataSet.yesterday, this.dataSet.tests?.yesterday); },
      time() { return this.dataSet.updated_at.slice(11, 16); },
      selected() {
        if (this.period === 0) return this.days.filter(r => r.date >= this.from && r.date <= this.to);
        if (this.period === -1) return this.days.slice(-2, -1);
        return this.days.slice(-this.period);
      },
      first() { return this.selected[0].date; },
      last() { return this.selected.at(-1).date; },
      liveCounts() { return counts(this.selected); },
      testCount() {
        return this.dataSet.tests?.days.filter(r => r.date >= this.first && r.date <= this.last)
          .reduce((n, row) => n + total(row), 0) || 0;
      },
      hourly() { return !this.storeMode && this.first === this.today.date; },
      // Match calendar labels, not instants. Today in Almaty can be ahead of PT.
      // Retain missing days even after the last available report from either store.
      reports() {
        const byDay = new Map(this.dataSet.reports.map(row => [row.date, row]));
        return this.selected.map(({ date }) => byDay.get(date) || { date, ios: null, android: null });
      },
      latest() {
        return Object.fromEntries(platforms.map(p => [p, this.dataSet.reports.findLast(r => r[p] != null)]));
      },
      completeWeek() {
        let run = 0;
        for (let i = this.dataSet.reports.length - 1; i >= 0; i--) {
          const r = this.dataSet.reports[i];
          if (r.date < this.days[0].date) break;
          run = total(r) == null ? 0 : run + 1;
          if (run === 7) return this.dataSet.reports.slice(i, i + 7);
        }
        return [];
      },
      observed() {
        return Object.fromEntries(platforms.map(p => [p, this.reports.filter(r => r[p] != null).length]));
      },
      storeCounts() { return counts(this.reports); },
      combined() {
        return platforms.every(p => this.observed[p] === this.selected.length) ? total(this.storeCounts) : null;
      },
      hasReports() { return this.observed.ios + this.observed.android > 0; },
      rows() {
        if (this.storeMode) return this.reports;
        if (this.hourly) return this.dataSet.hours.map((r, i) => withoutTests(r, this.dataSet.tests?.hours[i]));
        return this.selected;
      },
      periodCounts() { return this.storeMode ? this.storeCounts : this.liveCounts; },
      growth() {
        if (!this.start) return null;
        const days = this.days;
        const index = days.findIndex(d => d.date === this.start.at.slice(0, 10));
        if (index < 0) return null;
        return total(this.today) + days.slice(index, -1).reduce((n, row) => n + total(row), 0) - total(this.start);
      },
      forecast() {
        // Tomorrow's baseline is the mean of seven consecutive completed days.
        // Never bridge a missing report, extrapolate a stale week or use today.
        const series = this.storeMode ? this.dataSet.reports : this.days.slice(0, -1);
        const values = {};
        for (const p of platforms) {
          const end = series.findLastIndex(r => r[p] != null);
          if (end < 6 || series.length - end > 8) continue;
          const week = series.slice(end - 6, end + 1);
          if (!this.storeMode && (!this.dataSet.first_day || this.dataSet.first_day >= week[0].date)) continue;
          if (week.every(day => Number.isFinite(day[p]))) values[p] = Math.round(sum(week, p) / 7);
        }
        return values;
      },
      chart() {
        const peak = Math.max(1, ...this.rows.flatMap(row => [row.ios, row.android]));
        const magnitude = 10 ** Math.floor(Math.log10(peak / 4));
        const step = Math.max(1, Math.ceil(peak / 4 / magnitude) * magnitude);
        const ticks = [4, 3, 2, 1, 0].map(i => i * step);
        const series = platforms.map(key => {
          const dots = [];
          let line = '', area = '', run = '', firstX;
          this.rows.forEach((row, i) => {
            if (row[key] == null) return;
            const x = this.x(i), y = 100 - row[key] * 100 / ticks[0];
            if (!run) firstX = x;
            const point = x + ',' + y;
            dots.push({ x, y });
            run += (run ? ' L' : 'M') + point;
            if (this.rows[i + 1]?.[key] == null) {
              line += run;
              area += run + ' L' + x + ',100 L' + firstX + ',100 Z';
              run = '';
            }
          });
          return { key, dots, line, area };
        });
        return { ticks, series };
      },
      labels() {
        const last = this.rows.length - 1;
        return Array.from({ length: Math.min(7, last + 1) }, (_, i) => Math.round(last * i / Math.max(1, Math.min(6, last))));
      },
      hovered() { return this.rows[this.cursor]; },
    },
    methods: {
      number, date, range, total,
      coverage(p) {
        const n = this.observed[p];
        if (n === this.selected.length) return p === 'ios' ? 'Первые загрузки' : 'Установки по пользователям';
        if (!n) {
          const state = this.dataSet.stores[p].state;
          if (state === 'off') return 'Не подключён';
          if (state === 'error') return 'Сбой обновления';
          return this.last > this.dataSet.last_report_day || !this.latest[p] || this.first > this.latest[p].date
            ? 'Ждём отчёт' : 'Нет данных';
        }
        return 'за ' + n + ' из ' + this.selected.length + ' дн.';
      },
      plus(n) { return (n > 0 ? '+' : '') + number(n); },
      x(i) { return this.rows.length === 1 ? 50 : i * 100 / (this.rows.length - 1); },
      label(row) { return this.hourly ? row.date : date(row.date); },
      status(key) {
        const { state, latest } = this.dataSet.stores[key];
        if (state === 'off') return 'Не подключён';
        if (state === 'error') return latest ? 'Сбой обновления · по ' + date(latest) : 'Ошибка подключения';
        return latest ? 'Данные по ' + date(latest) : 'Ожидаем отчёт';
      },
      selectPeriod(value) {
        this.cursor = null;
        this.dateError = '';
        this.picking = value === 0;
        if (this.picking) {
          this.draftFrom = this.first;
          this.draftTo = this.last;
        } else {
          this.period = value;
        }
      },
      applyDates(from, to) {
        const valid = d => this.days.some(row => row.date === d);
        if (!valid(from) || !valid(to) || from > to) {
          this.dateError = from > to ? 'Дата начала не может быть позже даты окончания.' : 'Выберите даты в пределах последних 30 дней.';
          return;
        }
        this.from = from;
        this.to = to;
        this.period = 0;
        this.dateError = '';
        this.picking = false;
        this.cursor = null;
      },
      showWeek() {
        this.applyDates(this.completeWeek[0].date, this.completeWeek.at(-1).date);
        this.switchMode(true);
      },
      openDetails() {
        selection = { period: this.period, from: this.from, to: this.to, storeMode: this.storeMode };
        this.$emit('open');
      },
      switchMode(store) {
        this.cursor = null;
        this.storeMode = store;
      },
      inspect(event) {
        const rect = event.currentTarget.getBoundingClientRect();
        const pct = Math.min(1, Math.max(0, (event.clientX - rect.left) / rect.width));
        this.cursor = Math.round(pct * (this.rows.length - 1));
      },
      move(by) {
        this.cursor = Math.max(0, Math.min(this.rows.length - 1, (this.cursor ?? this.rows.length - 1) + by));
      },
      async refresh() {
        if (this.loading) return false;
        this.loading = true;
        try {
          const result = await api('marketing/downloads');
          if (this.disposed) return false;
          if (this.dataSet?.days.at(-1).date !== result.days.at(-1).date) this.cursor = null;
          this.dataSet = result;
          if (this.period === 0 && (this.from < result.days[0].date || this.to > result.days.at(-1).date)) {
            this.selectPeriod(1);
            this.dateError = 'Период вышел за пределы последних 30 дней. Показаны данные за сегодня.';
          }
          this.failed = false;
          return true;
        } catch {
          if (!this.disposed) this.failed = true;
          return false;
        } finally { this.loading = false; }
      },
      async mark() {
        if (this.start) this.start = null;
        else if (await this.refresh()) this.start = { ...this.today, at: this.dataSet.updated_at };
        try {
          if (this.start) sessionStorage.setItem(storageKey, JSON.stringify(this.start));
          else sessionStorage.removeItem(storageKey);
        } catch { /* The in-memory snapshot is still useful. */ }
      },
      poll() { if (this.autoRefresh !== false && !document.hidden) this.refresh(); },
    },
    mounted() {
      if (!this.compact && selection) Object.assign(this, selection);
      selection = null;
      this.refresh();
      this.timer = setInterval(this.poll, 30000);
      document.addEventListener('visibilitychange', this.poll);
    },
    beforeUnmount() {
      this.disposed = true;
      clearInterval(this.timer);
      document.removeEventListener('visibilitychange', this.poll);
    },
  };
};
