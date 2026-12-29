const test = require('node:test');
const assert = require('node:assert/strict');
const fs = require('node:fs');
const path = require('node:path');
const vm = require('node:vm');

function panel(api) {
  const timers = new Map(), listeners = new Map(), storage = new Map();
  const document = { hidden: false,
    addEventListener(name, fn) { listeners.set(name, fn); },
    removeEventListener(name, fn) { if (listeners.get(name) === fn) listeners.delete(name); }
  };
  const context = vm.createContext({ window: {}, document,
    sessionStorage: { getItem: storage.get.bind(storage), setItem: storage.set.bind(storage), removeItem: storage.delete.bind(storage) },
    setInterval(fn, ms) { timers.set(ms, fn); return ms; },
    clearInterval(id) { timers.delete(id); }
  });
  vm.runInContext(fs.readFileSync(path.join(__dirname, 'static/downloads.js'), 'utf8'), context);
  const component = context.window.ReplyDownloads(api, { base: '/sandbox', email: 'operator@example.test' });
  const ui = component.data();
  for (const [key, fn] of Object.entries(component.methods)) ui[key] = fn.bind(ui);
  for (const [key, get] of Object.entries(component.computed)) Object.defineProperty(ui, key, { get });
  return { ui, component, timers, listeners, document };
}

const row = (day, ios, android) => ({ date: '2026-12-' + day, ios, android });

test('downloads: zero is published, missing reports break lines and prevent misleading totals', () => {
  const { ui } = panel();
  const reports = Array.from({ length: 7 }, (_, i) => row(10 + i, 0, 2));
  reports[3].ios = null;
  reports.push(row(17, null, null));
  ui.dataSet = { reports };
  ui.switchMode(true);
  ui.selectPeriod(7);
  assert.equal(ui.rows.at(-1).date, '2026-12-16');
  assert.equal(ui.observed.ios, 6);
  assert.equal(ui.combined, null);
  assert.equal(ui.forecast.ios, undefined);
  assert.equal(ui.forecast.android, 2);
  const line = ui.chart.series.find(s => s.key === 'ios');
  assert.equal(line.dots.length, 6);
  assert.equal(line.line.match(/M/g).length, 2);
  reports[3].ios = 0;
  assert.equal(ui.forecast.ios, 0);
  assert.equal(ui.combined, 14);
  ui.selectPeriod(30);
  assert.equal(ui.combined, null);
});

test('downloads: forecast uses seven full days, excluding today and the partial yesterday comparison', () => {
  const { ui } = panel();
  const days = Array.from({ length: 7 }, (_, i) => row(11 + i, i + 1, 0));
  days.unshift(row(10, 500, 500));
  days.push(row(18, 600, 600));
  ui.dataSet = { days, first_day: days[0].date, yesterday: { ios: 1, android: 0 } };
  assert.deepEqual({ ...ui.forecast }, { ios: 4, android: 0 });
  ui.dataSet.first_day = days[1].date;
  assert.deepEqual({ ...ui.forecast }, {}, 'the first observed day may be incomplete');
});

test('downloads: campaign growth carries over midnight and can be reset', async () => {
  const { ui, component } = panel(async () => ({ days: [row(28, 4, 8)], updated_at: '2026-12-28T23:30:00+05:00' }));
  await ui.mark();
  assert.equal(ui.growth, 0);
  assert.equal(component.data().start.android, 8);
  ui.dataSet = { days: [row(28, 6, 9), row(29, 1, 3)] };
  assert.equal(ui.growth, 7);
  await ui.mark();
  assert.equal(ui.growth, null);
  assert.equal(component.data().start, null);
});

test('downloads: polling keeps data on error, resumes on visibility and stops on unmount', async () => {
  const calls = [];
  const { ui, component, timers, listeners, document } = panel(async url => {
    calls.push(url);
    if (calls.length === 2) throw new Error('offline');
    return { days: [row(29, calls.length, 0)] };
  });
  component.mounted.call(ui);
  const tick = timers.get(30000);
  tick();
  await new Promise(setImmediate);
  assert.deepEqual(calls, ['marketing/downloads'], 'overlapping polls are skipped');
  tick();
  await new Promise(setImmediate);
  assert.equal(ui.failed, true);
  assert.equal(ui.today.ios, 1);
  document.hidden = true;
  tick();
  assert.equal(calls.length, 2);
  document.hidden = false;
  listeners.get('visibilitychange')();
  await new Promise(setImmediate);
  assert.equal(ui.failed, false);
  assert.equal(ui.today.ios, 3);
  component.beforeUnmount.call(ui);
  assert.equal(timers.size, 0);
  assert.equal(listeners.size, 0);
});
