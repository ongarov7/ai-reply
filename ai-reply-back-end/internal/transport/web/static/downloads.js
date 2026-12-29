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
  const range = rows => rows.length ? date(rows[0].date) + ' – ' + date(rows.at(-1).date) : '';
  const sum = (rows, key) => {
    const values = rows.map(row => row[key]).filter(Number.isFinite);
    return values.length ? values.reduce((a, b) => a + b, 0) : null;
  };
  // The snapshot belongs to this browser tab and dashboard role. No account details
  // or client identifiers are persisted in the measurement.
  const storageKey = 'marketing-start:' + me.base + ':' + (me.admin ? 'admin' : 'marketer');
  function readStart() {
    try {
      const saved = JSON.parse(sessionStorage.getItem(storageKey));
      if (saved && Number.isFinite(saved.ios) && Number.isFinite(saved.android) && typeof saved.at === 'string') return saved;
    } catch { /* Optional when browser storage is disabled. */ }
    return null;
  }
  return {
    template: '#downloads-template',
    data: () => ({
      platforms, names, stores, dataSet: null, storeMode: false, livePeriod: 14, reportPeriod: 30,
      disposed: false, loading: false, failed: false, cursor: null, start: readStart(), timer: 0,
    }),
    computed: {
      today() { return this.dataSet.days.at(-1); },
      time() { return this.dataSet.updated_at.slice(11, 16); },
      period() { return this.storeMode ? this.reportPeriod : this.livePeriod; },
      rows() {
        if (!this.storeMode) return this.period === 1 ? this.dataSet.hours : this.dataSet.days.slice(-this.period);
        // End on the newest published date, leaving gaps visible for the slower store.
        const reports = this.dataSet.reports;
        const end = reports.findLastIndex(r => r.ios != null || r.android != null);
        return reports.slice(Math.max(0, end + 1 - this.period), end + 1);
      },
      observed() {
        return Object.fromEntries(platforms.map(key => [key, this.rows.filter(r => r[key] != null).length]));
      },
      periodCounts() { return { ios: sum(this.rows, 'ios'), android: sum(this.rows, 'android') }; },
      counts() { return this.storeMode ? this.periodCounts : this.dataSet.total; },
      combined() {
        if (this.storeMode && platforms.some(p => this.observed[p] !== this.period)) return null;
        return total(this.counts);
      },
      growth() {
        if (!this.start) return null;
        const days = this.dataSet.days;
        const index = days.findIndex(d => d.date === this.start.at.slice(0, 10));
        if (index < 0) return null;
        return total(this.today) + days.slice(index, -1).reduce((n, row) => n + total(row), 0) - total(this.start);
      },
      forecast() {
        // Tomorrow's baseline is the mean of seven consecutive completed days.
        // Never bridge a missing report, extrapolate a stale week or use today.
        const series = this.storeMode ? this.dataSet.reports : this.dataSet.days.slice(0, -1);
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
      plus(n) { return (n > 0 ? '+' : '') + number(n); },
      x(i) { return this.rows.length === 1 ? 50 : i * 100 / (this.rows.length - 1); },
      label(row) { return this.period === 1 ? row.date : date(row.date); },
      status(key) {
        const { state, latest } = this.dataSet.stores[key];
        if (state === 'off') return 'Не подключён';
        if (state === 'error') return latest ? 'Сбой обновления · по ' + date(latest) : 'Ошибка подключения';
        return latest ? 'Данные по ' + date(latest) : 'Ожидаем отчёт';
      },
      selectPeriod(value) {
        this.cursor = null;
        if (this.storeMode) this.reportPeriod = value;
        else this.livePeriod = value;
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
      poll() { if (!document.hidden) this.refresh(); },
    },
    mounted() {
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
