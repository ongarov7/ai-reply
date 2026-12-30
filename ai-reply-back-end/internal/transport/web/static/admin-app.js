/*
 * AI Reply — әкімші панелі (Vue 3, құрастырусыз: браузерде тікелей жұмыс істейді).
 * Деректер тек /api/v1/admin/* арқылы келеді; хабарлама мазмұны API-де жоқ.
 */
(function () {
  "use strict";

  var Vue = window.Vue;
  var boot = JSON.parse(document.getElementById("boot").textContent);
  var basePath = boot.base_path === "/sandbox" ? "/sandbox" : "";
  function appPath(path) { return basePath && path !== basePath && path.indexOf(basePath + "/") !== 0 ? basePath + path : path; }

  /* ------------------------------------------------------------------ state */
  var state = Vue.reactive({
    locale: boot.locale,
    admin: boot.admin,
    csrf: boot.csrf,
    env: boot.env,
    timezone: boot.timezone,
    demoMode: boot.demo_mode,
    paymentMode: boot.payment_mode,
    route: parseRoute(location.pathname),
    // Every navigation gets a new number: sub-views are keyed by it, so they
    // re-read their filters from the address bar after back/forward too.
    routeSeq: 0,
    toasts: [],
    sidebarOpen: false,
    // supportUnread — conversations with messages no operator has read (sidebar badge).
    supportUnread: 0
  });

  function t(key) {
    var bucket = boot.i18n[state.locale] || boot.i18n.en || {};
    return bucket[key] || (boot.i18n.en || {})[key] || key;
  }

  // tf — аударма + {name} орнына мән.
  function tf(key, vars) {
    return t(key).replace(/\{(\w+)\}/g, function (match, name) {
      return vars && vars[name] !== undefined && vars[name] !== null ? vars[name] : match;
    });
  }

  function parseRoute(path) {
    if (basePath && path.indexOf(basePath + "/") === 0) path = path.slice(basePath.length);
    var clean = path.split("?")[0].split("#")[0].replace(/\/+$/, "") || "/admin";
    var parts = clean.split("/").filter(Boolean); // ["admin", ...]
    if (parts.length <= 1) return { name: "dashboard" };
    if (parts[1] === "downloads") return { name: "downloads" };
    if (parts[1] === "users") return parts[2] ? { name: "user", id: parts[2] } : { name: "users" };
    if (parts[1] === "billing") return { name: "billing" };
    if (parts[1] === "plans") return { name: "plans" };
    if (parts[1] === "purchases") return { name: "purchases", tab: parts[2] === "transactions" ? "transactions" : "products" };
    if (parts[1] === "audit") return { name: "audit" };
    if (parts[1] === "reports") return { name: "reports" };
    if (parts[1] === "support") return parts[2] ? { name: "support", id: parts[2] } : { name: "support" };
    if (parts[1] === "settings") return { name: "settings" };
    if (parts[1] === "diagnostics") return { name: "diagnostics" };
    if (parts[1] === "notifications") {
      if (parts[2] === "new") return { name: "notifications", tab: "create" };
      if (parts[2] === "campaigns" && parts[3]) return { name: "notifications", tab: "campaign", id: parts[3] };
      if (parts[2] === "deliveries" || parts[2] === "devices") return { name: "notifications", tab: parts[2] };
      return { name: "notifications", tab: "campaigns" };
    }
    return { name: "dashboard" };
  }

  function navigate(path) {
    path = appPath(path);
    history.pushState({}, "", path);
    state.route = parseRoute(path);
    state.routeSeq++;
    state.sidebarOpen = false;
    window.scrollTo({ top: 0 });
  }
  window.addEventListener("popstate", function () {
    state.route = parseRoute(location.pathname);
    state.routeSeq++;
    state.sidebarOpen = false;
  });

  function toast(kind, message) {
    var item = { id: Date.now() + Math.random(), kind: kind, message: message };
    state.toasts.push(item);
    setTimeout(function () {
      state.toasts = state.toasts.filter(function (x) { return x.id !== item.id; });
    }, 3200);
  }

  /* -------------------------------------------------------------------- api */
  async function api(path, options) {
    options = options || {};
    var init = {
      method: options.method || "GET",
      headers: { "Accept": "application/json" },
      credentials: "same-origin"
    };
    if (options.body !== undefined) {
      init.headers["Content-Type"] = "application/json";
      init.headers["X-CSRF-Token"] = state.csrf;
      init.body = JSON.stringify(options.body);
    }
    if (options.headers) {
      for (var name in options.headers) init.headers[name] = options.headers[name];
    }
    if (options.signal) init.signal = options.signal;
    var response = await fetch(appPath("/api/v1/admin") + path, init);
    if (response.status === 401) { location.href = appPath("/admin/login"); throw new Error("unauthorized"); }
    var payload = null;
    try { payload = await response.json(); } catch (e) { payload = null; }
    if (!response.ok) {
      // message stays the bare code (older callers compare it); the rest is for errorText().
      var body = payload && payload.error ? payload.error : {};
      var error = new Error(body.code || "ERROR");
      error.code = body.code || "ERROR";
      error.status = response.status;
      error.details = body.details || {};
      throw error;
    }
    return payload;
  }

  /* ----------------------------------------------------------- errors */
  // Сервердің details.reason мәтіндері (notifications/validate.go) → аударма.
  var REASON_KEYS = {
    "1-80 characters, one line": "admin.error.reason.title_length",
    "1-400 characters": "admin.error.reason.body_length",
    "the notification is too large": "admin.error.reason.too_large",
    "the fallback language must be filled": "admin.error.reason.fallback_required",
    "unknown language": "admin.error.reason.unknown_language",
    "unknown": "admin.error.reason.unknown_value",
    "unknown value": "admin.error.reason.unknown_value",
    "authenticated or anonymous": "admin.error.reason.unknown_value",
    "too long": "admin.error.reason.link_too_long",
    "not a URL": "admin.error.reason.link_not_url",
    "unknown screen": "admin.error.reason.link_screen",
    "host is not allowed": "admin.error.reason.link_host",
    "only aireply:// screens and https links": "admin.error.reason.link_scheme",
    "at most 10 keys": "admin.error.reason.data_keys",
    "key must be lowercase snake_case and not reserved": "admin.error.reason.data_key",
    "at most 256 characters, one line": "admin.error.reason.data_value",
    "at most 1 KB in total": "admin.error.reason.data_size",
    "too many plans": "admin.error.reason.plans_count",
    "unknown plan": "admin.error.reason.unknown_plan",
    "not an id": "admin.error.reason.id",
    "at most 500 people": "admin.error.reason.recipients_count",
    "not an e-mail address": "admin.error.reason.email",
    "send an Idempotency-Key header": "admin.error.reason.idempotency",
    "range": "admin.error.reason.range",
    "required": "admin.error.reason.required",
    "too_long": "admin.error.reason.too_long",
    "value": "admin.error.reason.unknown_value",
    "pack_required": "admin.billing.android_pack_required",
    "format": "admin.iap.reason.format",
    "pass_only": "admin.iap.reason.pass_only",
    "store_id_required": "admin.iap.reason.store_id_required",
    "immutable": "admin.iap.reason.immutable"
  };

  var FIELD_KEYS = {
    name: "admin.push.form.name", title: "admin.push.form.title", body: "admin.push.form.body",
    button: "admin.push.button.label", category: "admin.push.form.category", link: "admin.push.form.link", data: "admin.push.form.data",
    fallback_locale: "admin.push.form.fallback", idempotency_key: "admin.push.form.request",
    "audience.segment": "admin.push.audience.segment", "audience.plan_ids": "admin.push.audience.plans",
    "audience.subscription": "admin.push.audience.subscription", "audience.platforms": "admin.push.audience.platforms",
    "audience.languages": "admin.push.audience.languages", "audience.quota": "admin.push.audience.quota",
    "audience.user_ids": "admin.push.audience.people", "audience.emails": "admin.push.audience.people",
    status: "admin.users.col_status", platform: "admin.users.col_platform", push_status: "admin.push.device.push",
    auth: "admin.push.device.account", channel: "admin.push.delivery.channel", source: "admin.push.delivery.source",
    type: "admin.push.delivery.type", locale: "common.language",
    units: "admin.credits.units", reason: "admin.credits.reason",
    code: "admin.iap.code", kind: "admin.iap.kind", duration_hours: "admin.iap.duration",
    apple_product_id: "admin.iap.apple_id", google_product_id: "admin.iap.google_id", is_active: "admin.iap.active",
    sort_order: "admin.iap.sort", provider: "admin.iap.provider", environment: "admin.iap.environment",
    available_android: "admin.billing.availability"
  };

  function fieldLabel(field) {
    var text = /^(title|body|name)\.([a-z]{2})$/.exec(field);
    if (text) return t(FIELD_KEYS[text[1]]) + " (" + text[2].toUpperCase() + ")";
    if (field.indexOf("data.") === 0) return t("admin.push.form.data") + " «" + field.slice(5) + "»";
    return FIELD_KEYS[field] ? t(FIELD_KEYS[field]) : field;
  }

  // errorText — API қатесі → әкімшіге түсінікті, аударылған мәтін.
  function errorText(e) {
    var code = e && e.code;
    var details = (e && e.details) || {};
    if (!code) return t("admin.error.network");
    switch (code) {
      case "CSRF_MISMATCH":
        return t("admin.error.csrf");
      case "PUSH_DISABLED":
        return t("admin.error.push_disabled");
      case "RATE_LIMITED":
        return details.retry_after_seconds
          ? tf("admin.error.rate_limited_retry", { minutes: Math.max(1, Math.ceil(details.retry_after_seconds / 60)) })
          : t("admin.error.rate_limited");
      case "INVALID_REQUEST":
        if (!details.field) return t("admin.error.invalid");
        return fieldLabel(details.field) + ": " +
          (REASON_KEYS[details.reason] ? t(REASON_KEYS[details.reason]) : t("admin.error.reason.unknown_value"));
      case "IAP_UNAVAILABLE":
        return t("admin.settings.iap_unavailable");
      case "CONFLICT":
        if (details.field === "grant_id") return t("admin.credits.already_revoked");
        if (details.field === "product") return t("admin.iap.archived_locked");
        if (details.reason === "taken") return fieldLabel(details.field) + ": " + t("admin.iap.taken");
        return details.field === "idempotency_key" ? t("admin.error.idempotency_conflict") : t("admin.error.conflict");
      case "NOT_FOUND":
        return t("admin.error.not_found");
      default:
        return t("common.error");
    }
  }

  /* ----------------------------------------------------------- formatting */
  function nf(value) {
    if (value === null || value === undefined) return "—";
    return new Intl.NumberFormat(state.locale === "kk" ? "kk-KZ" : state.locale).format(value);
  }
  function money(value) { return "$" + (Math.round(value * 100) / 100).toFixed(2); }

  function shortID(id) { return id ? String(id).slice(0, 8) : ""; }

  function clock(date) {
    function two(n) { return (n < 10 ? "0" : "") + n; }
    return two(date.getHours()) + ":" + two(date.getMinutes()) + ":" + two(date.getSeconds());
  }

  // uuid — Idempotency-Key үшін (crypto.getRandomValues, v4).
  function uuid() {
    var bytes = new Uint8Array(16);
    window.crypto.getRandomValues(bytes);
    bytes[6] = (bytes[6] & 0x0f) | 0x40;
    bytes[8] = (bytes[8] & 0x3f) | 0x80;
    var hex = Array.prototype.map.call(bytes, function (b) { return (b + 256).toString(16).slice(1); }).join("");
    return hex.slice(0, 8) + "-" + hex.slice(8, 12) + "-" + hex.slice(12, 16) + "-" + hex.slice(16, 20) + "-" + hex.slice(20);
  }

  // flatten — метадеректі "key: value" жолдарына жаю ("[object Object]" орнына).
  function flatten(value, prefix, out) {
    out = out || [];
    if (value === null || value === undefined || value === "") return out;
    if (Array.isArray(value)) {
      var simple = value.every(function (v) { return v === null || typeof v !== "object"; });
      if (simple) {
        if (value.length) out.push({ key: prefix, value: value.join(", ") });
      } else {
        value.forEach(function (v, i) { flatten(v, prefix + "[" + i + "]", out); });
      }
      return out;
    }
    if (typeof value === "object") {
      var keys = Object.keys(value).sort();
      if (!keys.length && prefix) out.push({ key: prefix, value: "—" });
      keys.forEach(function (k) { flatten(value[k], prefix ? prefix + "." + k : k, out); });
      return out;
    }
    out.push({ key: prefix, value: String(value) });
    return out;
  }

  function toQuery(params) {
    var query = new URLSearchParams();
    Object.keys(params).forEach(function (key) {
      var v = params[key];
      if (v !== "" && v !== null && v !== undefined) query.set(key, v);
    });
    var s = query.toString();
    return s ? "?" + s : "";
  }

  function fromQuery(defaults) {
    var query = new URLSearchParams(location.search), out = {};
    Object.keys(defaults).forEach(function (key) { out[key] = query.has(key) ? query.get(key) : defaults[key]; });
    return out;
  }

  /* ------------------------------------------------------------- charts */
  var uid = 0;

  var chartMixin = {
    data: function () { return { width: 560, hover: -1, gradientID: "grad" + (++uid) }; },
    mounted: function () {
      this.onResize();
      window.addEventListener("resize", this.onResize);
    },
    unmounted: function () { window.removeEventListener("resize", this.onResize); },
    methods: {
      onResize: function () {
        if (this.$el) this.width = this.$el.clientWidth || 560;
      },
      showTick: function (index, count) {
        // Reserve space for both end dates before placing the intermediate labels.
        var intervals = Math.max(1, Math.floor((this.width - 60) / 52));
        var step = Math.max(1, Math.ceil((count - 1) / intervals));
        return index === 0 || index === count - 1 || (index % step === 0 && count - 1 - index >= step);
      },
      niceMax: function (value) {
        if (value <= 0) return 1;
        var magnitude = Math.pow(10, Math.floor(Math.log10(value)));
        var scaled = value / magnitude;
        var step = scaled <= 1 ? 1 : scaled <= 2 ? 2 : scaled <= 5 ? 5 : 10;
        return step * magnitude;
      },
      shortLabel: function (label) {
        return /^\d{4}-\d{2}-\d{2}$/.test(label) ? label.slice(5) : label;
      },
      fmt: function (v) {
        if (v >= 1000000) return (v / 1000000).toFixed(1) + "M";
        if (v >= 1000) return (v / 1000).toFixed(1) + "k";
        return Math.round(v * 100) / 100;
      }
    }
  };

  var LineChart = {
    mixins: [chartMixin],
    props: { points: { type: Array, default: function () { return []; } }, unit: { type: String, default: "" } },
    computed: {
      layout: function () {
        var w = this.width, h = 210, pad = { l: 44, r: 12, t: 14, b: 26 };
        var innerW = Math.max(w - pad.l - pad.r, 10), innerH = h - pad.t - pad.b;
        var values = this.points.map(function (p) { return p.value; });
        var max = this.niceMax(Math.max.apply(null, values.concat([0])));
        var step = this.points.length > 1 ? innerW / (this.points.length - 1) : 0;
        var coords = this.points.map(function (p, i) {
          return { x: pad.l + i * step, y: pad.t + innerH - (p.value / max) * innerH, p: p };
        });
        var line = coords.map(function (c, i) { return (i ? "L" : "M") + c.x.toFixed(1) + " " + c.y.toFixed(1); }).join(" ");
        var area = coords.length
          ? line + " L" + coords[coords.length - 1].x.toFixed(1) + " " + (pad.t + innerH) +
            " L" + coords[0].x.toFixed(1) + " " + (pad.t + innerH) + " Z"
          : "";
        return { w: w, h: h, pad: pad, innerW: innerW, innerH: innerH, max: max, coords: coords, line: line, area: area };
      }
    },
    methods: {
      pick: function (event) {
        if (!this.layout.coords.length) return;
        var box = this.$el.getBoundingClientRect();
        var x = (event.clientX - box.left) * (this.layout.w / box.width);
        var best = 0, bestDistance = Infinity;
        this.layout.coords.forEach(function (c, i) {
          var d = Math.abs(c.x - x);
          if (d < bestDistance) { bestDistance = d; best = i; }
        });
        this.hover = best;
      }
    },
    template: `
      <div class="chart-holder">
        <svg v-if="points.length" class="chart" :viewBox="'0 0 ' + layout.w + ' ' + layout.h"
             @mousemove="pick" @mouseleave="hover = -1">
          <defs>
            <linearGradient :id="gradientID" x1="0" y1="0" x2="0" y2="1">
              <stop offset="0%" stop-color="#3b5bfd" stop-opacity=".22"/>
              <stop offset="100%" stop-color="#3b5bfd" stop-opacity="0"/>
            </linearGradient>
          </defs>
          <g>
            <template v-for="r in [0, 0.25, 0.5, 0.75, 1]" :key="r">
              <line class="grid-line" :x1="layout.pad.l" :x2="layout.w - layout.pad.r"
                    :y1="layout.pad.t + layout.innerH * r" :y2="layout.pad.t + layout.innerH * r"/>
              <text class="tick" x="6" :y="layout.pad.t + layout.innerH * r + 3.5">{{ fmt(layout.max * (1 - r)) }}</text>
            </template>
          </g>
          <path class="area" :d="layout.area" :fill="'url(#' + gradientID + ')'"/>
          <path class="line" :d="layout.line"/>
          <g v-if="hover >= 0 && layout.coords[hover]">
            <line class="hover-line" :x1="layout.coords[hover].x" :x2="layout.coords[hover].x"
                  :y1="layout.pad.t" :y2="layout.pad.t + layout.innerH"/>
            <circle class="dot-active" :cx="layout.coords[hover].x" :cy="layout.coords[hover].y" r="5"/>
          </g>
          <text v-for="(c, i) in layout.coords" :key="'l' + i" class="tick" :x="c.x" :y="layout.h - 8"
                text-anchor="middle" v-show="showTick(i, layout.coords.length)">
            {{ shortLabel(c.p.label) }}
          </text>
        </svg>
        <div v-else class="chart-empty">{{ t('common.empty') }}</div>
        <div v-if="hover >= 0 && layout.coords[hover]" class="chart-tip"
             :style="{ left: (layout.coords[hover].x / layout.w * 100) + '%' }">
          <b>{{ layout.coords[hover].p.label }}</b><span>{{ unit }}{{ fmt(layout.coords[hover].p.value) }}</span>
        </div>
      </div>`
  };
  LineChart.methods.t = t;

  var BarChart = {
    mixins: [chartMixin],
    props: { points: { type: Array, default: function () { return []; } }, unit: { type: String, default: "" } },
    computed: {
      layout: function () {
        var w = this.width, h = 210, pad = { l: 44, r: 12, t: 14, b: 26 };
        var innerW = Math.max(w - pad.l - pad.r, 10), innerH = h - pad.t - pad.b;
        var max = this.niceMax(Math.max.apply(null, this.points.map(function (p) { return p.value; }).concat([0])));
        var slot = this.points.length ? innerW / this.points.length : innerW;
        var barW = Math.min(34, slot * 0.75);
        var bars = this.points.map(function (p, i) {
          var height = (p.value / max) * innerH;
          return { x: pad.l + i * slot + (slot - barW) / 2, y: pad.t + innerH - height,
                   w: barW, h: Math.max(height, 2), p: p, cx: pad.l + i * slot + slot / 2 };
        });
        return { w: w, h: h, pad: pad, innerH: innerH, max: max, bars: bars };
      }
    },
    template: `
      <div class="chart-holder">
        <svg v-if="points.length" class="chart" :viewBox="'0 0 ' + layout.w + ' ' + layout.h">
          <template v-for="r in [0, 0.5, 1]" :key="r">
            <line class="grid-line" :x1="layout.pad.l" :x2="layout.w - layout.pad.r"
                  :y1="layout.pad.t + layout.innerH * r" :y2="layout.pad.t + layout.innerH * r"/>
            <text class="tick" x="6" :y="layout.pad.t + layout.innerH * r + 3.5">{{ fmt(layout.max * (1 - r)) }}</text>
          </template>
          <g v-for="(b, i) in layout.bars" :key="i" @mouseenter="hover = i" @mouseleave="hover = -1">
            <rect class="bar" :class="{ 'is-hot': hover === i }" :x="b.x" :y="b.y" :width="b.w" :height="b.h" rx="5"/>
            <text class="tick" :x="b.cx" :y="layout.h - 8" text-anchor="middle"
                  v-show="showTick(i, layout.bars.length)">
              {{ shortLabel(b.p.label) }}
            </text>
          </g>
        </svg>
        <div v-else class="chart-empty">{{ t('common.empty') }}</div>
        <div v-if="hover >= 0 && layout.bars[hover]" class="chart-tip"
             :style="{ left: (layout.bars[hover].cx / layout.w * 100) + '%' }">
          <b>{{ layout.bars[hover].p.label }}</b><span>{{ unit }}{{ fmt(layout.bars[hover].p.value) }}</span>
        </div>
      </div>`
  };
  BarChart.methods = Object.assign({}, BarChart.methods, { t: t });

  var DonutChart = {
    props: { points: { type: Array, default: function () { return []; } } },
    data: function () { return { hover: -1 }; },
    computed: {
      slices: function () {
        var total = this.points.reduce(function (sum, p) { return sum + p.value; }, 0) || 1;
        var palette = ["#3b5bfd", "#00b8d9", "#7048e8", "#0ca678", "#f59f00", "#e8590c", "#e64980"];
        var angle = -Math.PI / 2;
        return this.points.map(function (p, i) {
          var share = p.value / total;
          var start = angle;
          angle += share * Math.PI * 2;
          var end = angle;
          var large = end - start > Math.PI ? 1 : 0;
          var r = 62, ir = 40, cx = 80, cy = 80;
          function pt(radius, a) { return [cx + radius * Math.cos(a), cy + radius * Math.sin(a)]; }
          var p1 = pt(r, start), p2 = pt(r, end), p3 = pt(ir, end), p4 = pt(ir, start);
          return {
            d: "M" + p1 + " A" + r + " " + r + " 0 " + large + " 1 " + p2 +
               " L" + p3 + " A" + ir + " " + ir + " 0 " + large + " 0 " + p4 + " Z",
            color: palette[i % palette.length], label: p.label, value: p.value,
            percent: Math.round(share * 100)
          };
        });
      }
    },
    template: `
      <div class="donut-wrap">
        <svg viewBox="0 0 160 160" class="donut" v-if="points.length">
          <path v-for="(s, i) in slices" :key="i" :d="s.d" :fill="s.color"
                :opacity="hover === -1 || hover === i ? 1 : .35"
                @mouseenter="hover = i" @mouseleave="hover = -1"/>
        </svg>
        <div v-else class="chart-empty">{{ t('common.empty') }}</div>
        <ul class="legend">
          <li v-for="(s, i) in slices" :key="i" @mouseenter="hover = i" @mouseleave="hover = -1">
            <span class="swatch" :style="{ background: s.color }"></span>
            <span class="legend-label">{{ s.label }}</span>
            <b>{{ s.value }}</b><small>{{ s.percent }}%</small>
          </li>
        </ul>
      </div>`,
    methods: { t: t }
  };

  var OfferPrices = {
    props: { offers: { type: Array, required: true } },
    methods: {
      t: t,
      label: function (platform) { return { ios: "iOS", android: "Android", web: "Web" }[platform] || platform; },
      amount: function (value, currency) {
        return new Intl.NumberFormat(state.locale === "kk" ? "kk-KZ" : state.locale,
          { style: "currency", currency: currency, minimumFractionDigits: 0, maximumFractionDigits: 2 }).format(value / 100);
      },
      period: function (period) {
        return period === "month" ? t("admin.billing.month") : period === "year" ? t("admin.billing.year") : "";
      }
    },
    template: `<div v-if="offers.length">
      <div v-for="offer in offers" :key="offer.platform">
        <span class="muted">{{ label(offer.platform) }} · </span>{{ amount(offer.price_minor, offer.currency) }} {{ period(offer.billing_period) }}
        <small v-if="offer.store_price_minor" class="muted">
          ({{ t('admin.billing.reference_price') }}; {{ t('admin.billing.store_configured_price') }} {{ amount(offer.store_price_minor, offer.currency) }})
        </small>
      </div>
    </div><span v-else>—</span>`
  };

  // Receipt amounts are already transaction totals, including any quantity.
  function summarizePurchases(rows) {
    var totals = Object.create(null), purchases = 0, unknown = 0;
    rows.forEach(function (row) {
      purchases += row.purchases;
      unknown += row.unknown_price_purchases || 0;
      (row.amounts || []).forEach(function (amount) {
        totals[amount.currency] = (totals[amount.currency] || 0) + amount.amount_milliunits;
      });
    });
    return { purchases: purchases, unknown: unknown,
      amounts: Object.keys(totals).sort().map(currency => ({ currency: currency, amount_milliunits: totals[currency] })) };
  }

  /* -------------------------------------------------------------- views */
  var DownloadPanel = downloadsPanel();
  var Dashboard = {
    components: { LineChart: LineChart, BarChart: BarChart, DonutChart: DonutChart, DownloadPanel: DownloadPanel },
    data: function () {
      return { loading: true, data: null, range: "30d", from: "", to: "", appliedFrom: "", appliedTo: "",
        dateDraftEdited: false, dateError: "", error: "", refreshing: false, autoRefresh: true, downloadsRefreshKey: 0,
        lastUpdated: "", refreshTimer: null, batchTimer: null, batchController: null, visibilityHandler: null, stopped: false,
        requestVersion: 0, pendingRefresh: false, product: "", purchasePage: 1, purchaseLimit: 10,
        allTimeBreakdown: null, purchaseRows: [], purchaseTotal: 0, historyLoaded: false };
    },
    computed: {
      breakdown: function () { return (this.data && this.data.purchase_breakdown) || []; },
      productOptions: function () {
        var rows = this.breakdown.slice();
        if (this.product && !rows.some(row => row.product_code === this.product)) {
          rows.push({ product_code: this.product, name: this.product });
        }
        return rows;
      },
      purchasePages: function () { return Math.max(1, Math.ceil(this.purchaseTotal / this.purchaseLimit)); },
      periodSales: function () { return summarizePurchases(this.breakdown); },
      allTimeTotal: function () { return summarizePurchases(this.allTimeBreakdown || []); },
      allTimeGroups: function () {
        var rows = this.allTimeBreakdown || [];
        var groups = [
          { label: t("admin.dashboard.all_time_revenue"), sales: this.allTimeTotal },
          { label: t("admin.dashboard.packs"), sales: summarizePurchases(rows.filter(p => p.kind === "pack")) },
          { label: t("admin.plans.title"), sales: summarizePurchases(rows.filter(p => p.kind === "subscription")) }
        ];
        var other = rows.filter(p => p.kind !== "pack" && p.kind !== "subscription");
        if (other.length) groups.push({ label: t("admin.dashboard.other_sales"), sales: summarizePurchases(other) });
        return groups;
      }
    },
    mounted: function () {
      this.visibilityHandler = () => {
        this.clearRefreshTimer();
        if (!document.hidden && this.autoRefresh) this.load();
      };
      document.addEventListener("visibilitychange", this.visibilityHandler);
      this.load();
    },
    beforeUnmount: function () {
      this.stopped = true;
      this.requestVersion++;
      this.pendingRefresh = false;
      this.clearRefreshTimer();
      if (this.batchController) this.batchController.abort();
      if (this.batchTimer !== null) clearTimeout(this.batchTimer);
      document.removeEventListener("visibilitychange", this.visibilityHandler);
    },
    methods: {
      t: t, tf: tf, nf: nf, money: money, appPath: appPath, shortID: shortID,
      amount: function (value, currency, divisor) {
        if (!currency || value === null || value === undefined) return t("admin.dashboard.price_unknown");
        try {
          return new Intl.NumberFormat(state.locale === "kk" ? "kk-KZ" : state.locale,
            { style: "currency", currency: currency, minimumFractionDigits: 0, maximumFractionDigits: 3 }).format(value / divisor);
        } catch (e) { return nf(value / divisor) + " " + currency; }
      },
      productKind: function (kind) {
        return ["pack", "pass", "subscription"].indexOf(kind) >= 0 ? t("admin.iap.kind." + kind) : kind;
      },
      providerName: function (provider) {
        if (provider === "bcc") return "BCC";
        return ["app_store", "google_play"].indexOf(provider) >= 0 ? t("admin.iap.provider." + provider) : provider;
      },
      userPath: function (userID) { return "/admin/users/" + encodeURIComponent(userID); },
      clearRefreshTimer: function () {
        if (this.refreshTimer !== null) clearTimeout(this.refreshTimer);
        this.refreshTimer = null;
      },
      scheduleRefresh: function () {
        this.clearRefreshTimer();
        if (!this.stopped && this.autoRefresh && !document.hidden) {
          this.refreshTimer = setTimeout(() => { this.refreshTimer = null; this.load(); }, 30000);
        }
      },
      toggleRefresh: function () { this.scheduleRefresh(); },
      refreshAll() {
        this.downloadsRefreshKey++;
        return this.load();
      },
      async load() {
        this.clearRefreshTimer();
        this.requestVersion++;
        // Keep one request batch in flight. Range/product/page changes replace
        // the pending batch; an older response cannot overwrite that choice.
        if (this.refreshing) {
          this.pendingRefresh = true;
          if (this.batchController) this.batchController.abort();
          return;
        }
        if (this.stopped) return;
        this.refreshing = true;
        this.loading = !this.data;
        var version = this.requestVersion;
        var requestedPage = this.purchasePage;
        var controller = new AbortController();
        this.batchController = controller;
        this.batchTimer = setTimeout(() => { controller.abort(); }, 15000);
        try {
          var query = "?range=" + encodeURIComponent(this.range);
          if (this.range === "custom") query += "&from=" + encodeURIComponent(this.appliedFrom) + "&to=" + encodeURIComponent(this.appliedTo);
          var historyQuery = query + "&product=" + encodeURIComponent(this.product) + "&page=" + requestedPage + "&limit=" + this.purchaseLimit;
          // Wait for both requests even if one fails, before starting a queued
          // batch. One failed endpoint must not leave its sibling overlapping.
          var responses = await Promise.allSettled([
            api("/dashboard" + query, { signal: controller.signal }),
            api("/dashboard/purchases" + historyQuery, { signal: controller.signal })
          ]);
          var failed = responses.find(result => result.status === "rejected");
          if (failed) throw failed.reason;
          var results = responses.map(result => result.value);
          if (this.stopped || version !== this.requestVersion) return;
          this.data = results[0];
          // Keep the last accepted lifetime figures visible while a new range loads.
          this.allTimeBreakdown = this.data.all_time_purchase_breakdown || null;
          this.purchaseRows = results[1].purchases || [];
          this.purchaseTotal = results[1].total;
          this.historyLoaded = true;
          this.error = "";
          this.lastUpdated = clock(new Date());
          if (!this.dateDraftEdited) {
            this.from = this.data.range.from;
            this.to = this.data.range.to;
          }
          this.appliedFrom = this.data.range.from;
          this.appliedTo = this.data.range.to;
          // A refund or a changed filter can remove the last page.
          if (requestedPage > this.purchasePages) {
            this.purchasePage = this.purchasePages;
            this.pendingRefresh = true;
          }
        } catch (e) {
          if (!this.stopped && version === this.requestVersion) this.error = t("admin.dashboard.refresh_error");
        } finally {
          if (this.batchTimer !== null) clearTimeout(this.batchTimer);
          this.batchTimer = null;
          this.batchController = null;
          if (this.stopped) return;
          this.refreshing = false;
          this.loading = false;
          if (!this.stopped && this.pendingRefresh) {
            this.pendingRefresh = false;
            this.load();
          } else this.scheduleRefresh();
        }
      },
      clearRangeView: function () {
        this.data = null; this.loading = true; this.lastUpdated = "";
        this.purchaseRows = []; this.purchaseTotal = 0; this.historyLoaded = false;
      },
      setRange(key) {
        this.range = key; this.purchasePage = 1; this.dateDraftEdited = false; this.dateError = "";
        this.clearRangeView(); this.load();
      },
      applyCustom() {
        if (!this.from || !this.to || this.from > this.to) { this.dateError = t("admin.dashboard.invalid_dates"); return; }
        this.appliedFrom = this.from; this.appliedTo = this.to;
        this.range = "custom"; this.purchasePage = 1; this.dateDraftEdited = false; this.dateError = "";
        this.clearRangeView(); this.load();
      },
      selectProduct(code) {
        if (this.product !== code || this.purchasePage !== 1) {
          this.purchaseRows = []; this.purchaseTotal = 0; this.historyLoaded = false;
        }
        this.product = code; this.purchasePage = 1; this.load();
      },
      movePurchases(delta) {
        this.purchasePage = Math.max(1, Math.min(this.purchasePages, this.purchasePage + delta));
        this.purchaseRows = []; this.historyLoaded = false; this.load();
      }
    },
    template: `
      <div class="dashboard">
        <section v-if="allTimeBreakdown" class="card dashboard-revenue" :aria-label="t('admin.dashboard.all_time_revenue')">
          <div class="revenue-grid">
            <div v-for="group in allTimeGroups" :key="group.label">
              <h2>{{ group.label }}</h2>
              <b v-for="a in group.sales.amounts" :key="a.currency">{{ amount(a.amount_milliunits, a.currency, 1000) }}</b>
              <b v-if="!group.sales.amounts.length">{{ group.sales.purchases ? '—' : nf(0) }}</b>
              <span class="muted small">{{ t('admin.dashboard.purchase_count') }}: {{ nf(group.sales.purchases) }}</span>
            </div>
          </div>
          <div class="revenue-note muted small">
            <span>{{ t('admin.dashboard.revenue_hint') }}</span>
            <span v-if="allTimeTotal.unknown" class="revenue-warning">{{ tf('admin.dashboard.excluded_prices', {count: nf(allTimeTotal.unknown)}) }}</span>
          </div>
          <details v-if="allTimeBreakdown.length">
            <summary>{{ t('admin.dashboard.by_product') }}</summary>
            <div class="table-wrap">
              <table>
                <thead><tr><th>{{ t('admin.iap.product') }}</th><th>{{ t('admin.dashboard.purchase_count') }}</th><th>{{ t('admin.dashboard.received') }}</th></tr></thead>
                <tbody>
                  <tr v-for="p in allTimeBreakdown" :key="p.product_code">
                    <td>{{ p.name }}<div class="muted small">{{ productKind(p.kind) || p.product_code }}</div></td>
                    <td>{{ nf(p.purchases) }}</td>
                    <td><div v-for="a in p.amounts" :key="a.currency">{{ amount(a.amount_milliunits, a.currency, 1000) }}</div>
                      <span v-if="p.unknown_price_purchases" class="muted small">{{ tf('admin.dashboard.unknown_prices', {count: nf(p.unknown_price_purchases)}) }}</span></td>
                  </tr>
                </tbody>
              </table>
            </div>
          </details>
        </section>
        <div v-else-if="loading" class="card dashboard-revenue skeleton" aria-hidden="true"></div>
        <download-panel compact lang="ru" :auto-refresh="autoRefresh" :refresh-key="downloadsRefreshKey"
                        @open="$root.go('/admin/downloads')"/>
        <h2 id="dashboard-accounts" class="dashboard-accounts">{{ t('admin.dashboard.accounts_sales') }}</h2>
        <div class="toolbar" role="group" aria-labelledby="dashboard-accounts">
          <div class="segmented">
            <button v-for="key in ['today','7d','30d','month','prev_month']" :key="key"
                    :class="{ 'is-active': range === key }" @click="setRange(key)">{{ t('common.' + key) }}</button>
          </div>
          <div class="toolbar-right">
            <input type="date" v-model="from" :aria-label="t('common.from')" @input="dateDraftEdited = true"><span class="dash">—</span>
            <input type="date" v-model="to" :aria-label="t('common.to')" @input="dateDraftEdited = true">
            <button class="btn btn-sm" @click="applyCustom">{{ t('common.apply') }}</button>
          </div>
        </div>
        <p v-if="dateError" class="dashboard-error" role="alert">{{ dateError }}</p>
        <div class="dashboard-live">
          <label class="checkline"><input type="checkbox" v-model="autoRefresh" @change="toggleRefresh"> {{ t('admin.dashboard.auto_refresh') }}</label>
          <span class="muted small" role="status" aria-live="polite">{{ refreshing ? t('admin.dashboard.refreshing') : (lastUpdated ? tf('admin.dashboard.updated_at', {time: lastUpdated}) : '') }}</span>
          <button type="button" class="btn btn-sm" :disabled="refreshing" @click="refreshAll">{{ t('common.refresh') }}</button>
        </div>
        <p v-if="error" class="dashboard-error" role="alert">{{ error }}</p>

        <div v-if="loading && !data" class="kpis">
          <div class="kpi skeleton" v-for="n in 9" :key="n"></div>
        </div>

        <template v-else-if="data">
          <div class="kpis">
            <div class="kpi"><div class="label">{{ t('admin.metric.total_users') }}</div>
              <div class="value">{{ nf(data.stats.total_users) }}</div>
              <div class="sub">{{ t('admin.metric.new_today') }}: {{ nf(data.stats.new_today) }}</div></div>
            <div class="kpi"><div class="label">{{ t('admin.metric.active') }}</div>
              <div class="value">{{ nf(data.stats.active_30d) }}</div>
              <div class="sub">{{ t('admin.metric.new_month') }}: {{ nf(data.stats.new_month) }}</div></div>
            <div class="kpi"><div class="label">{{ t('admin.metric.paid') }}</div>
              <div class="value">{{ nf(data.stats.paid_users) }}</div>
              <div class="sub">{{ t('admin.dashboard.current_access') }} · {{ t('admin.metric.free') }}: {{ nf(data.stats.free_users) }}</div></div>
            <div class="kpi"><div class="label">{{ t('admin.metric.purchases') }}</div>
              <div class="value">{{ nf(data.stats.purchases_range) }}</div>
              <div class="sub">{{ t('admin.metric.buyers') }}: {{ nf(data.stats.buyers_range) }}</div></div>
            <div class="kpi"><div class="label">{{ t('admin.metric.requests_today') }}</div>
              <div class="value">{{ nf(data.stats.requests_today) }}</div>
              <div class="sub">{{ t('admin.metric.requests_range') }}: {{ nf(data.stats.requests_range) }}</div></div>
            <div class="kpi"><div class="label">{{ t('admin.metric.total_tokens') }}</div>
              <div class="value">{{ nf(data.stats.total_tokens) }}</div>
              <div class="sub">{{ nf(data.stats.input_tokens) }} / {{ nf(data.stats.output_tokens) }}</div></div>
            <div class="kpi"><div class="label">{{ t('admin.metric.cost') }}</div>
              <div class="value">{{ money(data.stats.cost_usd) }}</div>
              <div class="sub">{{ t('admin.settings.pricing') }}</div></div>
            <div class="kpi"><div class="label">{{ t('admin.metric.success') }}</div>
              <div class="value">{{ nf(data.stats.succeeded) }}</div>
              <div class="sub">{{ t('admin.metric.failed') }}: {{ nf(data.stats.failed) }}</div></div>
            <div class="kpi"><div class="label">{{ t('admin.metric.latency') }}</div>
              <div class="value">{{ nf(data.stats.avg_latency_ms) }} ms</div>
              <div class="sub">iOS {{ nf(data.stats.ios_users) }} · Android {{ nf(data.stats.android_users) }}</div></div>
          </div>

          <section class="card dashboard-commerce" :aria-busy="refreshing ? 'true' : 'false'">
            <div class="card-head dashboard-section-head">
              <div><h2>{{ t('admin.dashboard.products_title') }}</h2>
                <p class="muted small">{{ t('admin.dashboard.products_hint') }}</p></div>
              <div class="dashboard-received" v-if="periodSales.amounts.length">
                <span class="muted small">{{ t('admin.dashboard.received') }}</span>
                <b v-for="a in periodSales.amounts" :key="a.currency">{{ amount(a.amount_milliunits, a.currency, 1000) }}</b>
              </div>
            </div>
            <div class="table-wrap">
              <table class="dashboard-products">
                <thead><tr><th>{{ t('admin.iap.product') }}</th><th>{{ t('admin.dashboard.catalog_price') }}</th>
                  <th>{{ t('admin.dashboard.purchase_count') }}</th><th>{{ t('admin.dashboard.buyer_count') }}</th>
                  <th>{{ t('admin.dashboard.reply_units') }}</th><th>{{ t('admin.dashboard.received') }}</th><th></th></tr></thead>
                <tbody>
                  <tr v-for="p in breakdown" :key="p.product_code" :class="{'dashboard-selected': product === p.product_code}">
                    <td><b>{{ p.name }}</b><div class="dashboard-product-meta"><span v-if="p.kind" class="badge badge-muted">{{ productKind(p.kind) }}</span><span class="mono small">{{ p.product_code }}</span></div></td>
                    <td :data-label="t('admin.dashboard.catalog_price')"><offer-prices v-if="data.offer_prices && data.offer_prices[p.product_code]" :offers="data.offer_prices[p.product_code]"/>
                      <span v-else>{{ p.catalog_price_minor > 0 ? amount(p.catalog_price_minor, p.catalog_currency, 100) : '—' }}</span></td>
                    <td :data-label="t('admin.dashboard.purchase_count')"><b class="dashboard-sales-count">{{ nf(p.purchases) }}</b></td>
                    <td :data-label="t('admin.dashboard.buyer_count')">{{ nf(p.buyers) }}</td>
                    <td :data-label="t('admin.dashboard.reply_units')">{{ p.units > 0 ? nf(p.units) : '—' }}</td>
                    <td class="nowrap" :data-label="t('admin.dashboard.received')"><div v-for="a in (p.amounts || [])" :key="a.currency">{{ amount(a.amount_milliunits, a.currency, 1000) }}</div>
                      <span v-if="!(p.amounts || []).length">—</span>
                      <div class="muted small" v-if="p.unknown_price_purchases">{{ tf('admin.dashboard.unknown_prices', {count: nf(p.unknown_price_purchases)}) }}</div></td>
                    <td><button type="button" class="btn btn-sm" :aria-pressed="product === p.product_code ? 'true' : 'false'" @click="selectProduct(p.product_code)">{{ t('admin.dashboard.show_buyers') }}</button></td>
                  </tr>
                  <tr v-if="!breakdown.length"><td colspan="7" class="empty">{{ t('admin.dashboard.no_purchases') }}</td></tr>
                </tbody>
              </table>
            </div>
            <div class="dashboard-commerce-note muted small">{{ t('admin.dashboard.amount_hint') }}
              <span v-if="periodSales.unknown"> {{ tf('admin.dashboard.unknown_prices', {count: nf(periodSales.unknown)}) }}</span></div>
          </section>

          <section class="card dashboard-commerce" :aria-busy="refreshing ? 'true' : 'false'">
            <div class="card-head dashboard-section-head">
              <div><h2>{{ t('admin.dashboard.history_title') }}</h2><p class="muted small">{{ t('admin.dashboard.history_hint') }}</p></div>
              <label class="dashboard-product-filter"><span class="small muted">{{ t('admin.iap.product') }}</span>
                <select :value="product" @change="selectProduct($event.target.value)">
                  <option value="">{{ t('admin.dashboard.all_products') }}</option>
                  <option v-for="p in productOptions" :key="p.product_code" :value="p.product_code">{{ p.name }}</option>
                </select></label>
            </div>
            <div class="table-wrap">
              <table class="dashboard-history">
                <thead><tr><th>{{ t('admin.dashboard.purchase_date') }}</th><th>{{ t('admin.dashboard.buyer') }}</th>
                  <th>{{ t('admin.iap.product') }}</th><th>{{ t('admin.iap.provider') }}</th>
                  <th>{{ t('admin.dashboard.quantity') }}</th><th>{{ t('admin.dashboard.paid_amount') }}</th></tr></thead>
                <tbody>
                  <tr v-for="p in purchaseRows" :key="p.id">
                    <td class="mono nowrap" :data-label="t('admin.dashboard.purchase_date')">{{ p.purchased_at }}</td>
                    <td :data-label="t('admin.dashboard.buyer')"><template v-if="p.user_id"><a class="dashboard-buyer-link" :href="appPath(userPath(p.user_id))" @click.prevent="$root.go(userPath(p.user_id))">{{ p.identifier || shortID(p.user_id) }}</a>
                        <div class="mono muted small">{{ shortID(p.user_id) }}</div></template>
                      <span v-else class="muted">{{ t('admin.dashboard.deleted_buyer') }}</span></td>
                    <td :data-label="t('admin.iap.product')"><b>{{ p.name }}</b><div class="muted small">{{ productKind(p.kind) }}<span v-if="p.units > 0"> · {{ tf('admin.dashboard.units_count', {count: nf(p.units)}) }}</span></div></td>
                    <td class="nowrap" :data-label="t('admin.iap.provider')">{{ providerName(p.provider) }}</td>
                    <td :data-label="t('admin.dashboard.quantity')">{{ nf(p.quantity) }}</td>
                    <td class="nowrap" :data-label="t('admin.dashboard.paid_amount')">{{ p.price_known ? amount(p.amount_milliunits, p.currency, 1000) : t('admin.dashboard.price_unknown') }}</td>
                  </tr>
                  <tr v-if="!purchaseRows.length"><td colspan="6" class="empty">{{ historyLoaded ? t('admin.dashboard.no_purchases') : (refreshing ? t('admin.dashboard.refreshing') : t('admin.dashboard.refresh_error')) }}</td></tr>
                </tbody>
              </table>
            </div>
            <nav class="pagination" :aria-label="t('admin.dashboard.history_title')">
              <span class="pagination-total">{{ t('common.total') }}: {{ nf(purchaseTotal) }}</span>
              <button type="button" class="btn btn-sm" :disabled="refreshing || purchasePage <= 1" @click="movePurchases(-1)">{{ t('common.prev') }}</button>
              <span>{{ t('common.page') }} {{ purchasePage }} / {{ purchasePages }}</span>
              <button type="button" class="btn btn-sm" :disabled="refreshing || purchasePage >= purchasePages" @click="movePurchases(1)">{{ t('common.next') }}</button>
            </nav>
          </section>

          <div class="charts">
            <div class="chart-card"><h3>{{ t('admin.chart.generations') }}</h3>
              <line-chart :points="data.series.generations"/></div>
            <div class="chart-card"><h3>{{ t('admin.chart.registrations') }}</h3>
              <bar-chart :points="data.series.registrations"/></div>
            <div class="chart-card"><h3>{{ t('admin.chart.active') }}</h3>
              <line-chart :points="data.series.active_users"/></div>
            <div class="chart-card"><h3>{{ t('admin.chart.tokens') }}</h3>
              <bar-chart :points="data.series.tokens"/></div>
            <div class="chart-card"><h3>{{ t('admin.chart.cost') }}</h3>
              <line-chart :points="data.series.cost" unit="$"/></div>
            <div class="chart-card"><h3>{{ t('admin.chart.errors') }}</h3>
              <bar-chart :points="data.series.errors"/></div>
            <div class="chart-card"><h3>{{ t('admin.chart.plans') }}</h3>
              <donut-chart :points="data.series.plan_mix"/></div>
            <div class="chart-card"><h3>{{ t('admin.chart.platforms') }}</h3>
              <donut-chart :points="data.series.platform_mix"/></div>
          </div>

          <div class="card" style="margin-top:18px">
            <div class="card-head"><h2>{{ t('admin.chart.topcost') }}</h2></div>
            <div class="table-wrap">
              <table>
                <thead><tr><th>{{ t('admin.users.col_id') }}</th><th>{{ t('admin.metric.cost') }}</th></tr></thead>
                <tbody>
                  <tr v-for="row in data.series.top_cost" :key="row.label" class="clickable"
                      @click="$root.go('/admin/users/' + row.label)">
                    <td class="mono">{{ row.label.slice(0, 8) }}</td><td>{{ money(row.value) }}</td>
                  </tr>
                  <tr v-if="!data.series.top_cost.length"><td colspan="2" class="empty">{{ t('common.empty') }}</td></tr>
                </tbody>
              </table>
            </div>
          </div>
        </template>
      </div>`
  };

  var Users = {
    data: function () {
      return { loading: true, rows: [], total: 0, page: 1, limit: 25,
               filters: { q: "", status: "", platform: "", plan: "" }, plans: [] };
    },
    mounted: function () { this.load(); this.loadPlans(); },
    methods: {
      t: t, nf: nf,
      async load() {
        this.loading = true;
        try {
          var params = new URLSearchParams({ page: this.page, limit: this.limit });
          for (var key in this.filters) { if (this.filters[key]) params.set(key, this.filters[key]); }
          var data = await api("/users?" + params.toString());
          this.rows = data.users; this.total = data.total;
        } catch (e) { toast("danger", t("common.error")); }
        this.loading = false;
      },
      async loadPlans() {
        try { this.plans = (await api("/plans")).plans; } catch (e) { this.plans = []; }
      },
      search() { this.page = 1; this.load(); },
      reset() { this.filters = { q: "", status: "", platform: "", plan: "" }; this.search(); },
      move(delta) { this.page = Math.max(1, this.page + delta); this.load(); },
      usageWidth(row) { return row.daily_limit ? Math.min(100, Math.round(row.used_today / row.daily_limit * 100)) : 0; }
    },
    template: `
      <div class="card">
        <div class="card-head">
          <h2>{{ t('admin.users.title') }}</h2>
          <div class="right"><span class="badge badge-muted">{{ t('common.total') }}: {{ nf(total) }}</span></div>
        </div>
        <div class="card-body filters-row">
          <input class="user-search" type="text" v-model="filters.q" :placeholder="t('admin.users.search')"
                 :aria-label="t('admin.users.search')" @keyup.enter="search">
          <select v-model="filters.status" @change="search" :aria-label="t('admin.users.col_status')">
            <option value="">{{ t('common.all') }}</option>
            <option value="active">{{ t('common.active') }}</option>
            <option value="disabled">{{ t('common.disabled') }}</option>
          </select>
          <select v-model="filters.platform" @change="search" :aria-label="t('admin.users.col_platform')">
            <option value="">{{ t('common.all') }}</option>
            <option value="ios">iOS</option><option value="android">Android</option><option value="legacy">Legacy</option>
          </select>
          <select v-model="filters.plan" @change="search" :aria-label="t('admin.users.col_plan')">
            <option value="">{{ t('common.all') }}</option>
            <option v-for="p in plans" :key="p.id" :value="p.id">{{ p.code }}</option>
          </select>
          <button class="btn btn-sm btn-primary" @click="search">{{ t('common.search') }}</button>
          <button class="btn btn-sm" @click="reset">{{ t('common.reset') }}</button>
        </div>
        <div class="table-wrap">
          <table>
            <thead><tr>
              <th>{{ t('admin.users.col_identifier') }}</th><th>{{ t('admin.users.col_plan') }}</th>
              <th>{{ t('admin.users.col_today') }}</th><th>{{ t('admin.users.col_tokens') }}</th>
              <th>{{ t('admin.users.col_platform') }}</th><th>{{ t('admin.users.col_registered') }}</th>
              <th>{{ t('admin.users.col_last') }}</th><th>{{ t('admin.users.col_status') }}</th>
            </tr></thead>
            <tbody>
              <tr v-if="loading" v-for="n in 6" :key="'s' + n"><td colspan="8"><div class="skeleton-row"></div></td></tr>
              <tr v-else v-for="row in rows" :key="row.id" class="clickable" @click="$root.go('/admin/users/' + row.id)">
                <td><b>{{ row.identifier }}</b><div class="mono">{{ row.id.slice(0, 8) }}</div></td>
                <td><span class="badge badge-brand" v-if="row.plan_code">{{ row.plan_code }}</span>
                    <span v-else class="badge badge-muted">—</span></td>
                <td>
                  <div class="usage"><b>{{ row.used_today }}</b> / {{ row.unlimited ? '∞' : row.daily_limit }}</div>
                  <div class="meter" v-if="!row.unlimited"><span :style="{ width: usageWidth(row) + '%' }"></span></div>
                  <small class="muted">{{ t('admin.credits.remaining_total') }}: {{ row.unlimited ? '∞' : nf(row.remaining_total) }}</small>
                </td>
                <td>{{ nf(row.tokens_month) }}</td>
                <td>{{ row.platform || '—' }} <span class="mono" v-if="row.app_version">{{ row.app_version }}</span></td>
                <td class="mono">{{ row.created_at }}</td>
                <td class="mono">{{ row.last_active || '—' }}</td>
                <td><span :class="'badge ' + (row.status === 'active' ? 'badge-ok' : 'badge-danger')">
                  {{ row.status === 'active' ? t('common.active') : t('common.disabled') }}</span></td>
              </tr>
              <tr v-if="!loading && !rows.length"><td colspan="8" class="empty">{{ t('common.empty') }}</td></tr>
            </tbody>
          </table>
        </div>
        <div class="pagination">
          <button class="btn btn-sm" :disabled="page === 1" @click="move(-1)">{{ t('common.prev') }}</button>
          <span>{{ t('common.page') }} {{ page }}</span>
          <button class="btn btn-sm" :disabled="page * limit >= total" @click="move(1)">{{ t('common.next') }}</button>
        </div>
      </div>`
  };

  // Сатып алулар (domain.IAPProductKinds, IAPPurchaseStatuses, IAPProviders, IAPEnvironments).
  var IAP_KINDS = ["pack", "pass", "subscription"];
  var IAP_STATUSES = ["pending", "granted", "refunded", "revoked", "rejected"];
  var IAP_PROVIDERS = ["app_store", "google_play"];
  var IAP_ENVIRONMENTS = ["Production", "Sandbox", "Test", "Promo"];

  // iapHelpers — сатып алу беттері мен қолданушы картасының белгілері.
  var iapHelpers = {
    iapKind: function (k) { return IAP_KINDS.indexOf(k) >= 0 ? t("admin.iap.kind." + k) : k; },
    iapStatus: function (s) { return IAP_STATUSES.indexOf(s) >= 0 ? t("admin.iap.status." + s) : s; },
    iapProvider: function (p) { return IAP_PROVIDERS.indexOf(p) >= 0 ? t("admin.iap.provider." + p) : p; },
    iapEnv: function (e) { return IAP_ENVIRONMENTS.indexOf(e) >= 0 ? t("admin.iap.env." + e.toLowerCase()) : (e || "—"); },
    iapStatusBadge: function (s) {
      return { granted: "badge-ok", pending: "badge-warn", refunded: "badge-danger", revoked: "badge-danger" }[s] || "badge-muted";
    },
    iapEnvBadge: function (e) { return e === "Production" ? "badge-muted" : "badge-warn"; }
  };

  // Кредит түрлері мен журнал жазбалары (domain.GrantKinds, domain.LedgerEntries).
  var GRANT_KINDS = ["pass", "welcome", "admin", "pack"];
  var LEDGER_ENTRIES = ["grant", "consume", "refund", "revoke"];

  var UserDetail = {
    props: { id: String },
    data: function () {
      return { loading: true, data: null, proDevices: null, plans: [], planID: "", expires: "",
               grant: { units: 10, reason: "" }, granting: false };
    },
    mounted: function () { this.load(); },
    methods: {
      t: t, tf: tf, nf: nf, money: money,
      iapStatus: iapHelpers.iapStatus, iapProvider: iapHelpers.iapProvider, iapEnv: iapHelpers.iapEnv,
      iapStatusBadge: iapHelpers.iapStatusBadge, iapEnvBadge: iapHelpers.iapEnvBadge,
      async load() {
        this.loading = true;
        try {
          this.data = await api("/users/" + this.id);
          this.plans = (await api("/plans")).plans;
          this.planID = this.data.entitlement.plan_id;
          this.expires = this.data.subscription.expires_at || "";
          if (this.$root.state.admin.role === "admin") this.proDevices = await api("/users/" + this.id + "/pro-devices");
        } catch (e) { toast("danger", t("common.error")); }
        this.loading = false;
      },
      async act(path, body, confirmKey) {
        if (confirmKey && !window.confirm(t(confirmKey) + "?")) return;
        try {
          await api("/users/" + this.id + path, { method: "POST", body: body || {} });
          toast("ok", t("common.saved"));
          this.load();
        } catch (e) { toast("danger", t("common.error")); }
      },
      toggleStatus() {
        var next = this.data.user.status === "active" ? "disabled" : "active";
        this.act("/status", { status: next }, "common.confirm");
      },
      savePlan() { this.act("/plan", { plan_id: this.planID, expires_at: this.expires }); },
      revokeProDevice(device) {
        var reason = window.prompt(t("admin.pro_devices.reason"), "");
        if (reason === null || !reason.trim()) return;
        this.act("/pro-devices/" + encodeURIComponent(device.id) + "/revoke", { reason: reason.trim() }, "common.confirm");
      },
      subscriptionStatus() {
        var status = this.data.subscription.status;
        return status === "none" ? t("admin.user.sub_none") : status;
      },
      kindLabel(kind) { return GRANT_KINDS.indexOf(kind) >= 0 ? t("admin.credits.kind." + kind) : kind; },
      entryLabel(entry) { return LEDGER_ENTRIES.indexOf(entry) >= 0 ? t("admin.credits.entry." + entry) : entry; },
      grantStatus(g) { return t("admin.credits.status." + (g.status === "revoked" ? "revoked" : "active")); },
      byLabel(by) { return by === "admin" ? t("admin.credits.by_admin") : t("admin.credits.by_system"); },
      grantInvalid() {
        var units = this.grant.units, reason = (this.grant.reason || "").trim();
        return !(Number.isInteger(units) && units >= 1 && units <= 10000) || !reason || reason.length > 200;
      },
      async giveCredits() {
        if (this.grantInvalid()) { toast("danger", t("admin.credits.grant_invalid")); return; }
        if (!window.confirm(tf("admin.credits.grant_confirm", { units: this.grant.units }))) return;
        this.granting = true;
        try {
          await api("/users/" + this.id + "/credits", { method: "POST",
            body: { units: this.grant.units, reason: this.grant.reason.trim() } });
          toast("ok", t("common.saved"));
          this.grant = { units: 10, reason: "" };
          this.load();
        } catch (e) { toast("danger", errorText(e)); }
        this.granting = false;
      },
      async revokeCredits(g) {
        var reason = window.prompt(tf("admin.credits.revoke_confirm", { units: g.units_remaining }), "");
        if (reason === null) return;
        try {
          await api("/users/" + this.id + "/credits/" + g.id + "/revoke", { method: "POST",
            body: { reason: reason.trim() } });
          toast("ok", t("common.saved"));
          this.load();
        } catch (e) { toast("danger", errorText(e)); }
      },
      usagePercent() {
        var e = this.data.entitlement;
        return e.daily_limit ? Math.min(100, Math.round(e.used_today / e.daily_limit * 100)) : 0;
      }
    },
    template: `
      <div v-if="data">
        <div class="toolbar">
          <button class="btn btn-sm" @click="$root.go('/admin/users')">← {{ t('common.back') }}</button>
        </div>
        <div class="notice notice-info">{{ t('admin.user.no_messages') }}</div>
        <div class="detail-grid user-detail">
          <div>
            <div class="card">
              <div class="card-head">
                <h2>{{ data.user.identifier }}</h2>
                <div class="right">
                  <span :class="'badge ' + (data.user.status === 'active' ? 'badge-ok' : 'badge-danger')">
                    {{ data.user.status === 'active' ? t('common.active') : t('common.disabled') }}</span>
                </div>
              </div>
              <div class="card-body">
                <div class="quota-box">
                  <div class="quota-head">
                    <span>{{ t('admin.users.col_today') }}</span>
                    <b>{{ data.entitlement.used_today }} / {{ data.balances.unlimited ? '∞' : data.entitlement.daily_limit }}</b>
                  </div>
                  <div class="meter meter-lg"><span :style="{ width: usagePercent() + '%' }"></span></div>
                  <small>{{ t('common.today') }} · {{ data.entitlement.resets_at }}</small>
                </div>
                <dl class="kv">
                  <dt>{{ t('admin.users.col_id') }}</dt><dd class="mono">{{ data.user.id }}</dd>
                  <dt>{{ t('admin.users.col_registered') }}</dt><dd>{{ data.user.created_at }}</dd>
                  <dt>{{ t('admin.users.col_last') }}</dt><dd>{{ data.user.last_active || '—' }}</dd>
                  <dt>{{ t('admin.users.col_platform') }}</dt><dd>{{ data.user.platform || '—' }} {{ data.user.app_version }}</dd>
                  <dt>{{ t('common.language') }}</dt><dd>{{ data.user.locale }}</dd>
                  <dt>{{ t('admin.user.preferred_language') }}</dt>
                  <dd>{{ data.user.preferred_language ? data.user.preferred_language.toUpperCase() : t('admin.user.not_set') }}</dd>
                  <dt>{{ t('admin.users.col_plan') }}</dt><dd>{{ data.entitlement.plan_name }}
                    <span class="mono">{{ data.entitlement.plan_code }}</span></dd>
                  <dt>{{ t('admin.users.col_sub') }}</dt><dd>{{ subscriptionStatus() }}
                    <span v-if="data.subscription.expires_at">· {{ data.subscription.expires_at }}</span></dd>
                </dl>
              </div>
            </div>

            <div class="card">
              <div class="card-head"><h2>{{ t('admin.credits.title') }}</h2>
                <div class="right"><span class="badge badge-brand">{{ t('admin.credits.remaining_total') }}:
                  {{ data.balances.unlimited ? '∞' : nf(data.balances.remaining_total) }}</span></div></div>
              <div class="card-body">
                <dl class="kv">
                  <dt>{{ t('admin.credits.welcome') }}</dt>
                  <dd>{{ data.balances.welcome ? tf('admin.credits.welcome_of',
                    { remaining: data.balances.welcome.remaining, total: data.balances.welcome.total }) : t('admin.credits.none') }}</dd>
                  <dt>{{ t('admin.credits.credits') }}</dt>
                  <dd>{{ nf(data.balances.credits) }}
                    <span class="muted">({{ t('admin.credits.kind.admin') }}: {{ nf(data.balances.admin) }} ·
                      {{ t('admin.credits.kind.pack') }}: {{ nf(data.balances.packs) }})</span></dd>
                  <dt>{{ t('admin.credits.kind.pass') }}</dt>
                  <dd>{{ data.balances.pass ? tf('admin.credits.pass_until',
                    { remaining: data.balances.pass.remaining, date: data.balances.pass.expires_at }) : t('admin.credits.none') }}</dd>
                </dl>
              </div>
              <div class="table-wrap">
                <table>
                  <thead><tr><th>{{ t('admin.credits.col_kind') }}</th><th>{{ t('admin.credits.units') }}</th>
                    <th>{{ t('admin.users.col_status') }}</th><th>{{ t('admin.audit.when') }}</th>
                    <th>{{ t('admin.credits.reason') }}</th><th></th></tr></thead>
                  <tbody>
                    <tr v-for="g in data.grants" :key="g.id">
                      <td>{{ kindLabel(g.kind) }}<div class="muted small">{{ byLabel(g.by) }}</div></td>
                      <td><b>{{ nf(g.units_remaining) }}</b> / {{ nf(g.units_total) }}</td>
                      <td><span :class="'badge ' + (g.status === 'active' ? 'badge-ok' : 'badge-muted')">{{ grantStatus(g) }}</span>
                        <div class="muted small" v-if="g.expires_at">{{ t('admin.credits.expires') }} {{ g.expires_at }}</div></td>
                      <td class="mono">{{ g.created_at }}</td>
                      <td>{{ g.reason || '—' }}<div class="muted small" v-if="g.revoke_reason">{{ g.revoke_reason }}</div></td>
                      <td><button v-if="g.status === 'active'" class="btn btn-sm btn-danger" @click="revokeCredits(g)">
                        {{ t('admin.credits.revoke') }}</button></td>
                    </tr>
                    <tr v-if="!data.grants.length"><td colspan="6" class="empty">{{ t('common.empty') }}</td></tr>
                  </tbody>
                </table>
              </div>
            </div>

            <div class="card">
              <div class="card-head"><h2>{{ t('admin.credits.ledger') }}</h2></div>
              <div class="table-wrap">
                <table>
                  <thead><tr><th>{{ t('admin.audit.when') }}</th><th>{{ t('admin.credits.col_entry') }}</th>
                    <th>{{ t('admin.credits.col_kind') }}</th><th>{{ t('admin.credits.delta') }}</th>
                    <th>{{ t('admin.credits.reason') }}</th></tr></thead>
                  <tbody>
                    <tr v-for="(e, i) in data.ledger" :key="i">
                      <td class="mono">{{ e.at }}</td><td>{{ entryLabel(e.entry) }}</td><td>{{ kindLabel(e.kind) }}</td>
                      <td class="mono">{{ e.delta > 0 ? '+' + e.delta : e.delta }}</td>
                      <td>{{ e.reason || '—' }}<div class="muted small">{{ byLabel(e.by) }}</div></td>
                    </tr>
                    <tr v-if="!data.ledger.length"><td colspan="5" class="empty">{{ t('common.empty') }}</td></tr>
                  </tbody>
                </table>
              </div>
            </div>

            <div class="card">
              <div class="card-head"><h2>{{ t('admin.iap.user_title') }}</h2>
                <div class="right"><a class="btn btn-sm" :href="appPath('/admin/purchases/transactions?user_id=' + encodeURIComponent(data.user.id))"
                  @click.prevent="$root.go('/admin/purchases/transactions?user_id=' + encodeURIComponent(data.user.id))">
                  {{ t('admin.iap.all') }}</a></div></div>
              <div class="table-wrap">
                <table>
                  <thead><tr><th>{{ t('admin.audit.when') }}</th><th>{{ t('admin.iap.provider') }}</th>
                    <th>{{ t('admin.iap.product') }}</th><th>{{ t('admin.credits.units') }}</th>
                    <th>{{ t('admin.users.col_status') }}</th></tr></thead>
                  <tbody>
                    <tr v-for="p in (data.iap_purchases || [])" :key="p.id">
                      <td class="mono">{{ p.created_at }}</td>
                      <td class="nowrap">{{ iapProvider(p.provider) }}
                        <span :class="'badge ' + iapEnvBadge(p.environment)">{{ iapEnv(p.environment) }}</span></td>
                      <td>{{ p.product_code || '—' }}</td>
                      <td>{{ nf(p.units) }}</td>
                      <td><span :class="'badge ' + iapStatusBadge(p.status)">{{ iapStatus(p.status) }}</span>
                        <div class="muted small" v-if="p.revoke_reason">{{ p.revoked_at }} · {{ p.revoke_reason }}</div></td>
                    </tr>
                    <tr v-if="!(data.iap_purchases || []).length"><td colspan="5" class="empty">{{ t('common.empty') }}</td></tr>
                  </tbody>
                </table>
              </div>
            </div>

            <div class="card">
              <div class="card-head"><h2>{{ t('admin.user.events') }}</h2></div>
              <div class="table-wrap">
                <table>
                  <thead><tr><th>{{ t('admin.audit.when') }}</th><th>{{ t('admin.users.col_status') }}</th>
                    <th>{{ t('admin.settings.model') }}</th><th>Tokens</th><th>{{ t('admin.metric.cost') }}</th><th>ms</th></tr></thead>
                  <tbody>
                    <tr v-for="(e, i) in data.events" :key="i">
                      <td class="mono">{{ e.at }}</td>
                      <td><span v-if="e.status === 'success'" class="badge badge-ok">ok</span>
                          <span v-else class="badge badge-danger">{{ e.error_code }}</span></td>
                      <td class="mono">{{ e.model }}</td>
                      <td>{{ e.input_tokens }} / {{ e.output_tokens }}</td>
                      <td>{{ money(e.cost_usd) }}</td><td>{{ e.latency_ms }}</td>
                    </tr>
                    <tr v-if="!data.events.length"><td colspan="6" class="empty">{{ t('common.empty') }}</td></tr>
                  </tbody>
                </table>
              </div>
            </div>

            <div v-if="proDevices" class="card">
              <div class="card-head"><h2>{{ t('admin.pro_devices.title') }}</h2></div>
              <div class="table-wrap"><table>
                <thead><tr><th>{{ t('admin.pro_devices.category') }}</th><th>{{ t('admin.users.col_platform') }}</th>
                  <th>{{ t('admin.users.col_last') }}</th><th>{{ t('admin.pro_devices.status') }}</th><th></th></tr></thead>
                <tbody>
                  <tr v-for="d in proDevices.devices" :key="d.id">
                    <td>{{ t('pro_devices.category.' + d.device_category) }}</td><td>{{ d.platform }} {{ d.display_name }}</td>
                    <td>{{ d.last_seen_at }}</td><td>{{ t('admin.pro_devices.' + (d.revoked_at ? 'revoked' : 'authorized')) }}</td>
                    <td><button v-if="!d.revoked_at" class="btn btn-danger" @click="revokeProDevice(d)">{{ t('admin.pro_devices.revoke') }}</button></td>
                  </tr>
                  <tr v-if="!proDevices.devices.length"><td colspan="5" class="empty">{{ t('common.empty') }}</td></tr>
                </tbody>
              </table></div>
              <div class="card-head"><h3>{{ t('admin.pro_devices.events') }}</h3></div>
              <div class="card-body"><div v-for="e in proDevices.events" :key="e.id" class="small">
                {{ e.created_at }} · {{ e.kind }} · {{ e.mode }} · {{ e.platform }} · {{ e.reason }}
              </div><div v-if="!proDevices.events.length" class="muted">{{ t('common.empty') }}</div></div>
            </div>

            <div class="card">
              <div class="card-head"><h2>{{ t('admin.user.devices') }}</h2></div>
              <div class="table-wrap">
                <table>
                  <thead><tr><th>ID</th><th>{{ t('admin.users.col_platform') }}</th><th>{{ t('admin.users.col_version') }}</th>
                    <th>{{ t('admin.users.col_last') }}</th></tr></thead>
                  <tbody>
                    <tr v-for="d in data.devices" :key="d.id">
                      <td class="mono">{{ d.id.slice(0, 8) }}</td><td>{{ d.platform }}</td><td>{{ d.app_version }}</td>
                      <td class="mono">{{ d.last_seen }}</td>
                    </tr>
                    <tr v-if="!data.devices.length"><td colspan="4" class="empty">{{ t('common.empty') }}</td></tr>
                  </tbody>
                </table>
              </div>
            </div>
          </div>

          <div>
            <div class="card">
              <div class="card-head"><h2>{{ t('admin.user.actions') }}</h2></div>
              <div class="card-body">
                <button class="btn" :class="data.user.status === 'active' ? 'btn-danger' : 'btn-primary'"
                        style="width:100%; margin-bottom:14px" @click="toggleStatus">
                  {{ data.user.status === 'active' ? t('admin.user.deactivate') : t('admin.user.activate') }}
                </button>
                <label class="field"><span>{{ t('admin.user.change_plan') }}</span>
                  <select v-model="planID">
                    <option v-for="p in plans" :key="p.id" :value="p.id">
                      {{ p.code }}{{ p.daily_message_limit > 0 ? ' · ' + p.daily_message_limit + '/' + t('pricing.per_day') : '' }}</option>
                  </select></label>
                <label class="field"><span>{{ t('admin.user.set_expiry') }}</span>
                  <input type="date" v-model="expires"></label>
                <button class="btn btn-primary" style="width:100%; margin-bottom:14px" @click="savePlan">
                  {{ t('common.save') }}</button>
                <button class="btn" style="width:100%; margin-bottom:10px" :disabled="!data.entitlement.daily_limit"
                        :title="data.entitlement.daily_limit ? '' : t('admin.user.reset_quota_none')"
                        @click="act('/reset-quota', {}, 'admin.user.reset_quota')">{{ t('admin.user.reset_quota') }}</button>
                <button class="btn btn-danger" style="width:100%"
                        @click="act('/revoke-sessions', {}, 'admin.user.revoke')">
                  {{ t('admin.user.revoke') }} ({{ data.sessions.length }})</button>
              </div>
            </div>

            <div class="card">
              <div class="card-head"><h2>{{ t('admin.credits.grant') }}</h2></div>
              <div class="card-body">
                <p class="muted" style="margin-top:0">{{ t('admin.credits.grant_hint') }}</p>
                <label class="field"><span>{{ t('admin.credits.units') }}</span>
                  <input type="number" step="1" min="1" max="10000" v-model.number="grant.units"></label>
                <label class="field"><span>{{ t('admin.credits.reason') }}</span>
                  <textarea rows="2" maxlength="200" v-model="grant.reason"></textarea>
                  <small>{{ (grant.reason || '').length }} / 200</small></label>
                <button class="btn btn-primary" style="width:100%" :disabled="granting || grantInvalid()" @click="giveCredits">
                  {{ t('admin.credits.grant_button') }}</button>
              </div>
            </div>

            <div class="card">
              <div class="card-head"><h2>{{ t('admin.nav.notifications') }}</h2></div>
              <div class="card-body">
                <a v-if="data.user.status === 'active'" class="btn btn-primary btn-block" style="margin-bottom:10px"
                   :href="appPath('/admin/notifications/new?user_ids=' + encodeURIComponent(data.user.id))"
                   @click.prevent="$root.go('/admin/notifications/new?user_ids=' + encodeURIComponent(data.user.id))">
                  {{ t('admin.user.send_push') }}</a>
                <a class="btn btn-block" style="margin-bottom:10px"
                   :href="appPath('/admin/notifications/deliveries?user_id=' + encodeURIComponent(data.user.id))"
                   @click.prevent="$root.go('/admin/notifications/deliveries?user_id=' + encodeURIComponent(data.user.id))">
                  {{ t('admin.user.push_history') }}</a>
                <a class="btn btn-block" :href="appPath('/admin/notifications/devices?user_id=' + encodeURIComponent(data.user.id))"
                   @click.prevent="$root.go('/admin/notifications/devices?user_id=' + encodeURIComponent(data.user.id))">
                  {{ t('admin.user.push_devices') }}</a>
              </div>
            </div>

            <user-diagnostics :id="data.user.id" :active="data.user.status === 'active'"/>

            <div class="card">
              <div class="card-head"><h2>{{ t('admin.user.payments') }}</h2></div>
              <div class="table-wrap">
                <table>
                  <thead><tr><th>{{ t('admin.audit.when') }}</th><th>{{ t('admin.plans.price') }}</th>
                    <th>{{ t('admin.users.col_status') }}</th></tr></thead>
                  <tbody>
                    <tr v-for="(p, i) in data.payments" :key="i">
                      <td class="mono">{{ p.at }}</td><td>{{ p.amount }}</td><td>{{ p.status }}</td></tr>
                    <tr v-if="!data.payments.length"><td colspan="3" class="empty">{{ t('common.empty') }}</td></tr>
                  </tbody>
                </table>
              </div>
            </div>
          </div>
        </div>
      </div>
      <div v-else class="empty">…</div>`
  };

  var Plans = {
    data: function () {
      return { loading: true, plans: [], offerPrices: {}, purchases: null, editing: null, tab: "kk", saving: false };
    },
    mounted: function () { this.load(); },
    methods: {
      t: t, nf: nf,
      async load() {
        this.loading = true;
        try {
          var data = await api("/plans");
          this.plans = data.plans; this.offerPrices = data.offer_prices || {}; this.purchases = data.purchases || null;
        }
        catch (e) { toast("danger", t("common.error")); }
        this.loading = false;
      },
      blank() {
        return { id: "", code: "", name: { kk: "", ru: "", en: "", uz: "" },
                 description: { kk: "", ru: "", en: "", uz: "" }, price: 0, currency: "KZT",
                 daily_message_limit: 30, monthly_message_limit: 0, period_days: 30,
                 is_free: false, is_active: true, is_visible: false, sort_order: 50 };
      },
      create() { this.editing = this.blank(); this.tab = "kk"; },
      edit(plan) { this.editing = JSON.parse(JSON.stringify(plan)); this.tab = "kk"; },
      close() { this.editing = null; },
      async save() {
        this.saving = true;
        var body = this.editing;
        try {
          if (body.id) await api("/plans/" + body.id, { method: "PATCH", body: body });
          else await api("/plans", { method: "POST", body: body });
          toast("ok", t("common.saved"));
          this.close(); this.load();
        } catch (e) { toast("danger", this.planError(e)); }
        this.saving = false;
      },
      async archive(plan) {
        if (!window.confirm(t("admin.plans.archive_confirm"))) return;
        try { await api("/plans/" + plan.id + "/archive", { method: "POST", body: {} });
              toast("ok", t("common.saved")); this.load(); }
        catch (e) { toast("danger", this.planError(e)); }
      },
      planError(e) {
        return e.details && e.details.reason === "default_plan" ? t("admin.plans.default_locked") : t("common.error");
      }
    },
    template: `
      <div>
        <div class="card">
          <div class="card-head">
            <h2>{{ t('admin.plans.title') }}</h2>
            <div class="right"><button class="btn btn-sm btn-primary" @click="create">+ {{ t('admin.plans.new') }}</button></div>
          </div>
          <div class="table-wrap">
            <table>
              <thead><tr><th>{{ t('admin.plans.code') }}</th><th>{{ t('admin.plans.name') }}</th>
                <th>{{ t('admin.plans.daily') }}</th><th>{{ t('admin.plans.monthly') }}</th>
                <th>{{ t('admin.plans.price') }}</th><th>{{ t('admin.plans.subscribers') }}</th>
                <th>{{ t('admin.users.col_status') }}</th><th>{{ t('admin.plans.col_visible') }}</th><th></th></tr></thead>
              <tbody>
                <tr v-for="p in plans" :key="p.id">
                  <td><b>{{ p.code }}</b> <span v-if="p.is_free" class="badge badge-muted">free</span></td>
                  <td>{{ p.name[$root.state.locale] || p.name.en }}</td>
                  <td><b>{{ p.daily_message_limit }}</b></td>
                  <td>{{ p.monthly_message_limit || '∞' }}</td>
                  <td class="catalog-prices"><offer-prices v-if="!p.is_free && offerPrices[p.code]" :offers="offerPrices[p.code]"/>
                    <span v-else>{{ p.price_text }}</span></td>
                  <td>{{ p.subscribers }}</td>
                  <td><span :class="'badge ' + (p.is_active ? 'badge-ok' : 'badge-muted')">
                    {{ p.is_active ? t('common.active') : t('common.disabled') }}</span></td>
                  <td><span :class="'badge ' + (p.listed ? 'badge-ok' : 'badge-muted')">
                    {{ p.listed ? t('admin.plans.shown') : t('admin.plans.hidden') }}</span>
                    <span v-if="p.purchasable" class="badge badge-brand">{{ t('admin.plans.for_sale') }}</span></td>
                  <td><div class="catalog-actions">
                    <button class="btn btn-sm" v-if="!['free','base_monthly','base_yearly','pro_monthly','pro_yearly','pack30','pack500'].includes(p.code)" @click="edit(p)">{{ t('common.edit') }}</button><a v-else class="btn btn-sm" :href="appPath('/admin/billing')">{{ t('admin.billing.title') }}</a>
                    <button class="btn btn-sm btn-danger" v-if="!['free','base_monthly','base_yearly','pro_monthly','pro_yearly','pack30','pack500'].includes(p.code)" @click="archive(p)">{{ t('common.archive') }}</button>
                  </div></td>
                </tr>
                <tr v-if="!plans.length && !loading"><td colspan="9" class="empty">{{ t('common.empty') }}</td></tr>
              </tbody>
            </table>
          </div>
          <div class="card-body">
            <p class="muted" style="margin:0">{{ t('admin.plans.flags_hint') }}</p>
            <p class="muted" style="margin:8px 0 0" v-if="purchases && !purchases.enabled">{{ t('admin.plans.purchases_off') }}</p>
          </div>
        </div>

        <div class="modal-backdrop" v-if="editing" @click.self="close">
          <div class="modal">
            <div class="modal-head">
              <h2>{{ editing.id ? editing.code : t('admin.plans.new') }}</h2>
              <button class="btn btn-sm" :aria-label="t('common.cancel')" @click="close">✕</button>
            </div>
            <div class="modal-body">
              <div class="form-grid">
                <label class="field"><span>{{ t('admin.plans.code') }}</span>
                  <input type="text" v-model="editing.code" placeholder="pro"></label>
                <label class="field"><span>{{ t('admin.plans.sort') }}</span>
                  <input type="number" v-model.number="editing.sort_order"></label>
              </div>
              <div class="tabs">
                <button v-for="l in $root.state.locales" :key="l" :class="{ 'is-active': tab === l }"
                        @click="tab = l">{{ l.toUpperCase() }}</button>
              </div>
              <label class="field"><span>{{ t('admin.plans.name') }}</span>
                <input type="text" v-model="editing.name[tab]"></label>
              <label class="field"><span>{{ t('admin.plans.description') }}</span>
                <textarea rows="2" v-model="editing.description[tab]"></textarea></label>
              <div class="form-grid">
                <label class="field"><span>{{ t('admin.plans.daily') }}</span>
                  <input type="number" v-model.number="editing.daily_message_limit" min="0"></label>
                <label class="field"><span>{{ t('admin.plans.monthly') }}</span>
                  <input type="number" v-model.number="editing.monthly_message_limit" min="0"></label>
                <label class="field"><span>{{ t('admin.plans.price') }}</span>
                  <input type="number" v-model.number="editing.price" min="0"></label>
                <label class="field"><span>{{ t('admin.plans.currency') }}</span>
                  <input type="text" v-model="editing.currency" maxlength="3"></label>
                <label class="field"><span>{{ t('admin.plans.period') }}</span>
                  <input type="number" v-model.number="editing.period_days" min="0"></label>
              </div>
              <label class="checkline"><input type="checkbox" v-model="editing.is_free" :disabled="editing.is_default"> {{ t('admin.plans.is_free') }}</label>
              <label class="checkline"><input type="checkbox" v-model="editing.is_active" :disabled="editing.is_default"> {{ t('admin.plans.is_active') }}</label>
              <label class="checkline"><input type="checkbox" v-model="editing.is_visible"> {{ t('admin.plans.visible') }}</label>
              <p class="muted" v-if="editing.is_default">{{ t('admin.plans.default_locked') }}</p>
              <p class="muted" v-if="!editing.is_free && editing.is_visible">⚠ {{ t('admin.plans.paid_visible_warning') }}</p>
            </div>
            <div class="modal-foot">
              <button class="btn" @click="close">{{ t('common.cancel') }}</button>
              <button class="btn btn-primary" :disabled="saving" @click="save">{{ t('common.save') }}</button>
            </div>
          </div>
        </div>
      </div>`
  };

  var Audit = {
    data: function () { return { rows: [], total: 0, page: 1, limit: 50 }; },
    mounted: function () { this.load(); },
    methods: {
      t: t, nf: nf,
      async load() {
        try {
          var data = await api("/audit?page=" + this.page);
          this.rows = data.entries; this.total = data.total; this.limit = data.limit;
        } catch (e) { toast("danger", t("common.error")); }
      },
      move(delta) { this.page = Math.max(1, this.page + delta); this.load(); },
      meta(row) {
        if (!row.metadata) return "";
        return flatten(row.metadata, "").map(function (p) { return p.key + "=" + p.value; }).join(" ");
      }
    },
    template: `
      <div class="card">
        <div class="card-head"><h2>{{ t('admin.audit.title') }}</h2>
          <div class="right"><span class="badge badge-muted">{{ t('common.total') }}: {{ nf(total) }}</span></div></div>
        <div class="table-wrap">
          <table>
            <thead><tr><th>{{ t('admin.audit.when') }}</th><th>{{ t('admin.audit.admin') }}</th>
              <th>{{ t('admin.audit.action') }}</th><th>{{ t('admin.audit.entity') }}</th><th>IP</th><th>Meta</th></tr></thead>
            <tbody>
              <tr v-for="(row, i) in rows" :key="i">
                <td class="mono">{{ row.at }}</td><td>{{ row.admin }}</td>
                <td><span class="badge badge-brand">{{ row.action }}</span></td>
                <td class="mono">{{ row.entity_type }} {{ row.entity_id ? row.entity_id.slice(0, 8) : '' }}</td>
                <td class="mono">{{ row.ip }}</td><td class="mono">{{ meta(row) }}</td>
              </tr>
              <tr v-if="!rows.length"><td colspan="6" class="empty">{{ t('common.empty') }}</td></tr>
            </tbody>
          </table>
        </div>
        <div class="pagination">
          <button class="btn btn-sm" :disabled="page === 1" @click="move(-1)">{{ t('common.prev') }}</button>
          <span>{{ t('common.page') }} {{ page }}</span>
          <button class="btn btn-sm" :disabled="page * limit >= total" @click="move(1)">{{ t('common.next') }}</button>
        </div>
      </div>`
  };

  /* ------------------------------------------------------------ reports */
  // AI жауаптарына шағымдар. Мәтін — тек адам өзі жіберуді таңдаған жасалған жауап;
  // көшірілген хабарлама мен нұсқау шағымға ешқашан кірмейді.
  var Reports = {
    data: function () { return { loading: true, rows: [], total: 0, page: 1, limit: 25, status: "open", busy: "" }; },
    mounted: function () { this.load(); },
    methods: {
      t: t, tf: tf, nf: nf,
      async load() {
        this.loading = true;
        try {
          var params = new URLSearchParams({ page: this.page });
          if (this.status) params.set("status", this.status);
          var data = await api("/reports?" + params.toString());
          this.rows = data.reports; this.total = data.total; this.limit = data.limit;
        } catch (e) { toast("danger", t("common.error")); }
        this.loading = false;
      },
      filter() { this.page = 1; this.load(); },
      move(delta) { this.page = Math.max(1, this.page + delta); this.load(); },
      async resolve(row) {
        this.busy = row.id;
        try {
          await api("/reports/" + encodeURIComponent(row.id) + "/resolve", { method: "POST", body: {} });
          toast("ok", t("admin.reports.resolved_toast"));
          await this.load();
        } catch (e) { toast("danger", t("common.error")); }
        this.busy = "";
      }
    },
    template: `
      <div class="card">
        <div class="card-head"><h2>{{ t('admin.reports.title') }}</h2>
          <div class="right"><span class="badge badge-muted">{{ t('common.total') }}: {{ nf(total) }}</span></div></div>
        <div class="card-body filters-row">
          <select v-model="status" @change="filter" :aria-label="t('admin.reports.col_status')">
            <option value="open">{{ t('admin.reports.status.open') }}</option>
            <option value="resolved">{{ t('admin.reports.status.resolved') }}</option>
            <option value="">{{ t('common.all') }}</option>
          </select>
          <span class="muted">{{ t('admin.reports.hint') }}</span>
        </div>
        <div class="table-wrap">
          <table>
            <thead><tr><th>{{ t('admin.reports.col_when') }}</th><th>{{ t('admin.reports.col_user') }}</th>
              <th>{{ t('admin.reports.col_reason') }}</th><th>{{ t('admin.reports.col_text') }}</th>
              <th>{{ t('admin.reports.col_app') }}</th><th>{{ t('admin.reports.col_status') }}</th></tr></thead>
            <tbody>
              <tr v-if="loading" v-for="n in 4" :key="'s' + n"><td colspan="6"><div class="skeleton-row"></div></td></tr>
              <tr v-else v-for="row in rows" :key="row.id">
                <td class="mono">{{ row.created_at }}</td>
                <td><a :href="'/admin/users/' + row.user_id" @click.prevent="$root.go('/admin/users/' + row.user_id)">
                  <b>{{ row.identifier }}</b></a><div class="mono">{{ row.user_id.slice(0, 8) }}</div></td>
                <td><span class="badge badge-warn">{{ t('admin.reports.reason.' + row.reason) }}</span>
                  <div class="muted">{{ t('admin.reports.mode.' + row.mode) }}</div></td>
                <td style="min-width:240px; max-width:420px">
                  <div v-if="row.text" style="white-space:pre-line; word-break:break-word">{{ row.text }}</div>
                  <div v-else class="muted">{{ t('admin.reports.no_text') }}</div>
                  <div v-if="row.comment" class="muted" style="margin-top:6px; word-break:break-word">
                    {{ t('admin.reports.comment') }}: {{ row.comment }}</div>
                </td>
                <td>{{ row.platform || '—' }} <span class="mono" v-if="row.app_version">{{ row.app_version }}</span></td>
                <td>
                  <span :class="'badge ' + (row.status === 'open' ? 'badge-danger' : 'badge-ok')">
                    {{ t('admin.reports.status.' + row.status) }}</span>
                  <div v-if="row.status === 'resolved'" class="muted">
                    {{ tf('admin.reports.resolved_by', { admin: row.resolved_by || '—', at: row.resolved_at }) }}</div>
                  <button v-else class="btn btn-sm" :disabled="busy === row.id" @click="resolve(row)"
                          style="margin-top:6px">{{ t('admin.reports.resolve') }}</button>
                </td>
              </tr>
              <tr v-if="!loading && !rows.length"><td colspan="6" class="empty">{{ t('common.empty') }}</td></tr>
            </tbody>
          </table>
        </div>
        <div class="pagination">
          <button class="btn btn-sm" :disabled="page === 1" @click="move(-1)">{{ t('common.prev') }}</button>
          <span>{{ t('common.page') }} {{ page }}</span>
          <button class="btn btn-sm" :disabled="page * limit >= total" @click="move(1)">{{ t('common.next') }}</button>
        </div>
      </div>`
  };

  var LIMIT_FIELDS = [
    { key: "max_source_characters", label: "admin.settings.source_chars" },
    { key: "max_instruction_length", label: "admin.settings.instruction_chars" },
    { key: "max_output_tokens", label: "admin.settings.output_tokens" }
  ];

  // The account AI-context surcharge (docs/web-cabinet-ai-context.md §3).
  var CONTEXT_FIELDS = [
    { key: "chars_per_reply", setting: "ai_context_chars_per_reply", label: "admin.settings.ai_context_chars_per_reply" },
    { key: "free_chars", setting: "ai_context_free_chars", label: "admin.settings.ai_context_free_chars" },
    { key: "max_extra_replies", setting: "ai_context_max_extra_replies", label: "admin.settings.ai_context_max_extra" }
  ];

  // Screenshot replies: priced by their real tokens in standard replies
  // (docs/SCREENSHOT_REPLIES.md).
  var SHOT_FIELDS = [
    { key: "ref_input_tokens", setting: "screenshot_ref_input_tokens", label: "admin.settings.shot_ref_input" },
    { key: "ref_output_tokens", setting: "screenshot_ref_output_tokens", label: "admin.settings.shot_ref_output" },
    { key: "output_weight_x100", setting: "screenshot_output_weight_x100", label: "admin.settings.shot_output_weight" },
    { key: "rounding_grace_percent", setting: "screenshot_rounding_grace_percent", label: "admin.settings.shot_grace" },
    { key: "max_units", setting: "screenshot_max_units", label: "admin.settings.shot_max_units" },
    { key: "typical_output_percent", setting: "screenshot_typical_output_percent", label: "admin.settings.shot_typical_output" },
    { key: "image_base_tokens", setting: "screenshot_image_base_tokens", label: "admin.settings.shot_image_base" },
    { key: "image_tile_tokens", setting: "screenshot_image_tile_tokens", label: "admin.settings.shot_image_tile" },
    { key: "unlimited_images_per_day", setting: "screenshot_unlimited_images_per_day", label: "admin.settings.shot_unlimited_images" }
  ];

  var Settings = {
    data: function () {
      return {
        shotPolicy: {}, shotFields: SHOT_FIELDS, savingShot: false,
        data: null,
        form: { model: "", input_per_1m: 0.15, output_per_1m: 0.6, effective_from: "" },
        limits: {}, limitFields: LIMIT_FIELDS, savingLimits: false,
        welcomeUnits: 0, savingWelcome: false,
        contextPricing: {}, contextFields: CONTEXT_FIELDS, savingContext: false
      };
    },
    mounted: function () { this.load(); },
    methods: {
      t: t, tf: tf,
      async load() {
        try {
          this.data = await api("/settings");
          this.form.model = this.data.model;
          this.fillLimits(this.data.ai_limits);
          this.fillContext(this.data.ai_context);
          this.fillShot(this.data.screenshot);
          if (this.data.welcome_bonus) this.welcomeUnits = this.data.welcome_bonus.units;
        }
        catch (e) { toast("danger", t("common.error")); }
      },
      fillLimits(ai) {
        if (!ai) return;
        var form = {};
        LIMIT_FIELDS.forEach(function (f) { form[f.key] = ai.current[f.key]; });
        this.limits = form;
      },
      fillContext(pricing) {
        if (!pricing) return;
        var form = {};
        CONTEXT_FIELDS.forEach(function (f) { form[f.key] = pricing.current[f.key]; });
        this.contextPricing = form;
      },
      fillShot(payload) {
        if (!payload) return;
        this.shotPolicy = Object.assign({}, payload.current);
      },
      shotRange(f) { return this.data.screenshot.ranges[f.setting]; },
      shotInvalid(f) {
        var value = this.shotPolicy[f.key], r = this.shotRange(f);
        return !(Number.isInteger(value) && value >= r.min && value <= r.max);
      },
      shotMeasured(kind) {
        var m = this.data.screenshot.measured_30d && this.data.screenshot.measured_30d[kind];
        if (!m || !m.count) return t("admin.settings.shot_measured_none");
        return tf("admin.settings.shot_measured_row", { count: m.count, input: Math.round(m.input_tokens),
          output: Math.round(m.output_tokens), units: (Math.round(m.units * 100) / 100).toString() });
      },
      async saveShot() {
        var self = this;
        if (SHOT_FIELDS.some(function (f) { return self.shotInvalid(f); })) {
          toast("danger", t("admin.settings.limit_invalid"));
          return;
        }
        this.savingShot = true;
        try {
          var fresh = await api("/settings/screenshot", { method: "POST", body: this.shotPolicy });
          this.data.screenshot = fresh;
          this.fillShot(fresh);
          toast("ok", t("common.saved"));
        } catch (e) {
          toast("danger", e.message === "INVALID_REQUEST" ? t("admin.settings.limit_invalid") : t("common.error"));
        } finally {
          this.savingShot = false;
        }
      },
      contextRange(f) { return this.data.ai_context.ranges[f.setting]; },
      contextInvalid(f) {
        var value = this.contextPricing[f.key], r = this.contextRange(f);
        return !(Number.isInteger(value) && value >= r.min && value <= r.max);
      },
      async saveContext() {
        var self = this;
        if (CONTEXT_FIELDS.some(function (f) { return self.contextInvalid(f); })) {
          toast("danger", t("admin.settings.limit_invalid"));
          return;
        }
        this.savingContext = true;
        try {
          var fresh = await api("/settings/ai-context", { method: "POST", body: this.contextPricing });
          this.data.ai_context = fresh;
          this.fillContext(fresh);
          toast("ok", t("common.saved"));
        } catch (e) {
          toast("danger", e.message === "INVALID_REQUEST" ? t("admin.settings.limit_invalid") : t("common.error"));
        } finally {
          this.savingContext = false;
        }
      },
      range(key) { return this.data.ai_limits.ranges[key]; },
      outOfRange(key) {
        var value = this.limits[key], r = this.range(key);
        return !(Number.isInteger(value) && value >= r.min && value <= r.max);
      },
      async save() {
        try {
          await api("/settings/pricing", { method: "POST", body: this.form });
          toast("ok", t("common.saved")); this.load();
        } catch (e) { toast("danger", t("common.error")); }
      },
      async setIAP(enabled) {
        try {
          this.data.iap = await api("/settings/iap", { method: "POST", body: { enabled: enabled } });
          toast("ok", t("common.saved"));
        } catch (e) { toast("danger", errorText(e)); }
      },
      async setPurchases(enabled) {
        try {
          this.data.purchases = await api("/settings/purchases", { method: "POST", body: { enabled: enabled } });
          toast("ok", t("common.saved"));
        } catch (e) {
          toast("danger", e.details && e.details.reason === "checkout_unavailable"
            ? t("admin.settings.purchases_unavailable") : t("common.error"));
        }
      },
      welcomeInvalid() {
        var r = this.data.welcome_bonus.range, value = this.welcomeUnits;
        return !(Number.isInteger(value) && value >= r.min && value <= r.max);
      },
      async saveWelcome() {
        if (this.welcomeInvalid()) { toast("danger", t("admin.settings.limit_invalid")); return; }
        this.savingWelcome = true;
        try {
          this.data.welcome_bonus = await api("/settings/welcome-bonus", { method: "POST", body: { units: this.welcomeUnits } });
          this.welcomeUnits = this.data.welcome_bonus.units;
          toast("ok", t("common.saved"));
        } catch (e) {
          toast("danger", errorText(e));
        } finally {
          this.savingWelcome = false;
        }
      },
      async saveLimits() {
        var self = this;
        if (LIMIT_FIELDS.some(function (f) { return self.outOfRange(f.key); })) {
          toast("danger", t("admin.settings.limit_invalid"));
          return;
        }
        this.savingLimits = true;
        try {
          var fresh = await api("/settings/limits", { method: "POST", body: this.limits });
          this.data.ai_limits = fresh;
          this.fillLimits(fresh);
          toast("ok", t("common.saved"));
        } catch (e) {
          toast("danger", e.message === "INVALID_REQUEST" ? t("admin.settings.limit_invalid") : t("common.error"));
        } finally {
          this.savingLimits = false;
        }
      }
    },
    template: `
      <div v-if="data">
        <div class="card">
          <div class="card-head"><h2>{{ t('admin.settings.title') }}</h2></div>
          <div class="card-body">
            <dl class="kv">
              <dt>{{ t('admin.settings.env') }}</dt><dd><b>{{ data.env }}</b></dd>
              <dt>{{ t('admin.settings.timezone') }}</dt><dd>{{ data.timezone }}</dd>
              <dt>{{ t('admin.settings.demo') }}</dt>
              <dd><span :class="'badge ' + (data.demo_mode ? 'badge-warn' : 'badge-ok')">
                {{ data.demo_mode ? 'on' : 'off' }}</span></dd>
              <dt>{{ t('admin.settings.payments') }}</dt><dd><span class="badge badge-muted">{{ data.payment_mode }}</span></dd>
              <dt>{{ t('admin.settings.model') }}</dt><dd class="mono">{{ data.model }}</dd>
              <dt>Legacy API</dt><dd><span :class="'badge ' + (data.legacy_api ? 'badge-ok' : 'badge-muted')">
                {{ data.legacy_api ? 'on' : 'off' }}</span></dd>
              <dt>Access / Refresh TTL</dt><dd class="mono">{{ data.access_ttl }} · {{ data.refresh_ttl }}</dd>
            </dl>
          </div>
        </div>
        <div class="card" v-if="data.purchases">
          <div class="card-head"><h2>{{ t('admin.settings.purchases') }}</h2></div>
          <div class="card-body">
            <p class="muted" style="margin-top:0">{{ t('admin.settings.purchases_hint') }}</p>
            <dl class="kv">
              <dt>{{ t('admin.settings.purchases_provider') }}</dt>
              <dd><span class="badge badge-muted">{{ data.purchases.provider }}</span>
                <span :class="'badge ' + (data.purchases.checkout_available ? 'badge-ok' : 'badge-warn')">
                  {{ data.purchases.checkout_available ? t('admin.settings.purchases_ready') : t('admin.settings.purchases_not_ready') }}</span></dd>
              <dt>{{ t('admin.settings.purchases_state') }}</dt>
              <dd><span :class="'badge ' + (data.purchases.enabled ? 'badge-ok' : 'badge-muted')">
                {{ data.purchases.enabled ? 'on' : 'off' }}</span></dd>
            </dl>
            <button v-if="!data.purchases.enabled" class="btn btn-primary" :disabled="!data.purchases.checkout_available"
              @click="setPurchases(true)">{{ t('admin.settings.purchases_on') }}</button>
            <button v-else class="btn btn-danger" @click="setPurchases(false)">{{ t('admin.settings.purchases_off_btn') }}</button>
            <p class="muted" v-if="!data.purchases.checkout_available">{{ t('admin.settings.purchases_unavailable') }}</p>
          </div>
        </div>
        <div class="card" v-if="data.iap">
          <div class="card-head"><h2>{{ t('admin.settings.iap') }}</h2></div>
          <div class="card-body">
            <p class="muted" style="margin-top:0">{{ t('admin.settings.iap_hint') }}</p>
            <dl class="kv">
              <dt>App Store</dt>
              <dd><span :class="'badge ' + (data.iap.apple ? 'badge-ok' : 'badge-muted')">
                {{ data.iap.apple ? t('admin.iap.configured') : t('admin.iap.not_configured') }}</span>
                <span class="mono muted">{{ data.iap.bundle_id }}</span></dd>
              <dt>Google Play</dt>
              <dd><span :class="'badge ' + (data.iap.google ? 'badge-ok' : 'badge-muted')">
                {{ data.iap.google ? t('admin.iap.configured') : t('admin.iap.not_configured') }}</span>
                <span class="mono muted">{{ data.iap.package_name }}</span></dd>
              <dt>{{ t('admin.iap.sales') }}</dt>
              <dd><span :class="'badge ' + (data.iap.enabled ? 'badge-ok' : 'badge-muted')">
                {{ data.iap.enabled ? t('admin.iap.on') : t('admin.iap.off') }}</span>
                <span v-if="data.iap.available_ios" class="badge badge-brand">iOS</span>
                <span v-if="data.iap.available_android" class="badge badge-brand">Android</span></dd>
            </dl>
            <button v-if="!data.iap.enabled" class="btn btn-primary" :disabled="!data.iap.configured"
              @click="setIAP(true)">{{ t('admin.settings.iap_on') }}</button>
            <button v-else class="btn btn-danger" @click="setIAP(false)">{{ t('admin.settings.iap_off') }}</button>
            <a class="btn" :href="appPath('/admin/purchases')" @click.prevent="$root.go('/admin/purchases')">{{ t('admin.iap.open_products') }}</a>
            <p class="muted" v-if="!data.iap.configured">{{ t('admin.settings.iap_unavailable') }}</p>
            <p class="muted" v-else-if="data.iap.enabled && !data.iap.available_ios && !data.iap.available_android">
              {{ t('admin.settings.iap_no_products') }}</p>
          </div>
        </div>
        <div class="card" v-if="data.welcome_bonus">
          <div class="card-head"><h2>{{ t('admin.settings.welcome_bonus') }}</h2></div>
          <div class="card-body">
            <p class="muted" style="margin-top:0">{{ t('admin.settings.welcome_bonus_hint') }}</p>
            <div class="form-grid">
              <label class="field">
                <span>{{ t('admin.settings.welcome_bonus_units') }}
                  <span :class="'badge ' + (welcomeUnits > 0 ? 'badge-ok' : 'badge-muted')">
                    {{ welcomeUnits > 0 ? 'on' : 'off' }}</span></span>
                <input type="number" step="1" :min="data.welcome_bonus.range.min" :max="data.welcome_bonus.range.max"
                  v-model.number="welcomeUnits" :aria-invalid="welcomeInvalid()" :disabled="data.welcome_bonus.catalog_managed">
                <small class="muted">{{ t('admin.settings.limit_default') }}: {{ data.welcome_bonus.default }} ·
                  {{ t('admin.settings.limit_range') }}: {{ data.welcome_bonus.range.min }}–{{ data.welcome_bonus.range.max }}</small>
              </label>
            </div>
            <p class="muted" v-if="data.welcome_bonus.since">{{ tf('admin.settings.welcome_bonus_since', { date: data.welcome_bonus.since }) }}</p>
            <button v-if="!data.welcome_bonus.catalog_managed" class="btn btn-primary" :disabled="savingWelcome" @click="saveWelcome">{{ t('common.save') }}</button>
            <a v-else class="btn btn-primary" :href="appPath('/admin/billing')" @click.prevent="$root.go('/admin/billing')">{{ t('admin.billing.title') }}</a>
          </div>
        </div>
        <div class="card" v-if="data.ai_limits">
          <div class="card-head"><h2>{{ t('admin.settings.limits') }}</h2></div>
          <div class="card-body">
            <p class="muted" style="margin-top:0">{{ t('admin.settings.limits_hint') }}</p>
            <div class="form-grid">
              <label class="field" v-for="f in limitFields" :key="f.key">
                <span>{{ t(f.label) }}
                  <span :class="'badge ' + (data.ai_limits.overridden[f.key] ? 'badge-brand' : 'badge-muted')">
                    {{ data.ai_limits.overridden[f.key] ? t('admin.settings.limit_from_admin') : t('admin.settings.limit_from_default') }}</span>
                </span>
                <input type="number" step="1" :min="range(f.key).min" :max="range(f.key).max"
                  v-model.number="limits[f.key]" :aria-invalid="outOfRange(f.key)">
                <small class="muted">{{ t('admin.settings.limit_default') }}: {{ data.ai_limits.defaults[f.key] }} ·
                  {{ t('admin.settings.limit_range') }}: {{ range(f.key).min }}–{{ range(f.key).max }}</small>
              </label>
            </div>
            <p class="muted">{{ t('admin.settings.limits_plans_note') }}</p>
            <button class="btn btn-primary" :disabled="savingLimits" @click="saveLimits">{{ t('common.save') }}</button>
          </div>
        </div>
        <div class="card" v-if="data.ai_context">
          <div class="card-head"><h2>{{ t('admin.settings.ai_context') }}</h2></div>
          <div class="card-body">
            <p class="muted" style="margin-top:0">{{ t('admin.settings.ai_context_hint') }}</p>
            <div class="form-grid">
              <label class="field" v-for="f in contextFields" :key="f.key">
                <span>{{ t(f.label) }}</span>
                <input type="number" step="1" :min="contextRange(f).min" :max="contextRange(f).max"
                  v-model.number="contextPricing[f.key]" :aria-invalid="contextInvalid(f)">
                <small class="muted">{{ t('admin.settings.limit_default') }}: {{ data.ai_context.defaults[f.key] }} ·
                  {{ t('admin.settings.limit_range') }}: {{ contextRange(f).min }}–{{ contextRange(f).max }}</small>
              </label>
            </div>
            <button class="btn btn-primary" :disabled="savingContext" @click="saveContext">{{ t('common.save') }}</button>
          </div>
        </div>
        <div class="card" v-if="data.screenshot">
          <div class="card-head"><h2>{{ t('admin.settings.shot') }}</h2></div>
          <div class="card-body">
            <p class="muted" style="margin-top:0">{{ t('admin.settings.shot_hint') }}</p>
            <p class="muted mono">{{ data.screenshot.policy_version }}</p>
            <div class="form-grid">
              <label class="field" v-for="f in shotFields" :key="f.key">
                <span>{{ t(f.label) }}</span>
                <input type="number" step="1" :min="shotRange(f).min" :max="shotRange(f).max"
                  v-model.number="shotPolicy[f.key]" :aria-invalid="shotInvalid(f)">
                <small class="muted">{{ t('admin.settings.limit_default') }}: {{ data.screenshot.defaults[f.key] }} ·
                  {{ t('admin.settings.limit_range') }}: {{ shotRange(f).min }}–{{ shotRange(f).max }}</small>
              </label>
              <label class="field"><span>{{ t('admin.settings.shot_shortcut_url') }}</span>
                <input type="url" v-model.trim="shotPolicy.shortcut_url" placeholder="https://www.icloud.com/shortcuts/…">
                <small class="muted">{{ t('admin.settings.shot_shortcut_hint') }}</small>
              </label>
              <label class="field"><span>{{ t('admin.settings.shot_image_enabled') }}</span>
                <input type="checkbox" v-model="shotPolicy.image_enabled"></label>
            </div>
            <p class="muted">{{ t('admin.settings.shot_measured') }}</p>
            <ul class="muted">
              <li>{{ t('admin.settings.shot_measured_reply') }}: {{ shotMeasured('reply') }}</li>
              <li>{{ t('admin.settings.shot_measured_text') }}: {{ shotMeasured('screenshot_text') }}</li>
              <li>{{ t('admin.settings.shot_measured_image') }}: {{ shotMeasured('screenshot_image') }}</li>
            </ul>
            <button class="btn btn-primary" :disabled="savingShot" @click="saveShot">{{ t('common.save') }}</button>
          </div>
        </div>
        <reminder-settings/>
        <div class="card">
          <div class="card-head"><h2>{{ t('admin.settings.pricing') }}</h2></div>
          <div class="table-wrap">
            <table>
              <thead><tr><th>{{ t('admin.settings.model') }}</th><th>{{ t('admin.settings.input_price') }}</th>
                <th>{{ t('admin.settings.output_price') }}</th><th>{{ t('admin.settings.effective') }}</th></tr></thead>
              <tbody>
                <tr v-for="p in data.pricing" :key="p.id">
                  <td class="mono">{{ p.model }}</td><td>\${{ p.input_per_1m }}</td>
                  <td>\${{ p.output_per_1m }}</td><td class="mono">{{ p.effective_from }}</td></tr>
                <tr v-if="!data.pricing.length"><td colspan="4" class="empty">{{ t('common.empty') }}</td></tr>
              </tbody>
            </table>
          </div>
          <div class="card-body">
            <div class="form-grid">
              <label class="field"><span>{{ t('admin.settings.model') }}</span><input type="text" v-model="form.model"></label>
              <label class="field"><span>{{ t('admin.settings.effective') }}</span>
                <input type="date" v-model="form.effective_from"></label>
              <label class="field"><span>{{ t('admin.settings.input_price') }}</span>
                <input type="number" step="0.0001" v-model.number="form.input_per_1m"></label>
              <label class="field"><span>{{ t('admin.settings.output_price') }}</span>
                <input type="number" step="0.0001" v-model.number="form.output_per_1m"></label>
            </div>
            <button class="btn btn-primary" @click="save">{{ t('common.save') }}</button>
          </div>
        </div>
      </div>`
  };

  /* ------------------------------------------------------ notifications */
  var CAMPAIGN_STATUSES = ["draft", "scheduled", "queued", "processing", "completed", "partially_failed", "failed", "cancelled"];
  var DELIVERY_STATUSES = ["queued", "sending", "retrying", "provider_accepted", "provider_failed",
    "invalid_token", "skipped", "cancelled"];
  var PUSH_STATUSES = ["none", "active", "invalid", "replaced"];

  // Used only until GET /notifications answers (or if it fails). Plans are never
  // listed here: the audience form always loads them from GET /plans.
  var DEFAULT_PUSH_META = {
    status: { enabled: false, worker: false, fcm: false, email: false, link_hosts: [] },
    categories: ["subscription", "system", "marketing"],
    screens: ["home", "subscription", "settings", "notifications", "inbox", "templates", "profile", "keyboard", "compose",
      "onboarding", "permissions", "paste_help", "support", "purchase"],
    content_locales: ["kk", "ru", "en", "uz"], required_locales: ["kk", "ru", "en"], fallback_locale: "ru",
    languages: ["kk", "ru", "en", "uz"], segments: ["all", "free", "paid", "demo"],
    subscription: ["active", "expired"], quota: ["has_remaining", "near_exhaustion", "exhausted"],
    platforms: ["android", "ios"], channels: ["push", "email"],
    types: ["subscription_activated", "subscription_expiring", "subscription_expired", "quota_low", "quota_exhausted",
      "onboarding_incomplete", "keyboard_setup_incomplete", "clipboard_help", "account_info", "support_reply"],
    limits: { title: 80, body: 400, data_keys: 10, recipients: 500 }
  };
  var DATA_KEY_PATTERN = /^[a-z][a-z0-9_]{0,31}$/;
  var dataRowSeq = 0;

  function pushMeta(meta) { return Object.assign({}, DEFAULT_PUSH_META, meta || {}); }

  function campaignBadge(status) {
    return {
      draft: "badge-muted", scheduled: "badge-brand", queued: "badge-brand", processing: "badge-brand", completed: "badge-ok",
      partially_failed: "badge-warn", failed: "badge-danger", cancelled: "badge-muted"
    }[status] || "badge-muted";
  }
  function deliveryBadge(status) {
    return {
      queued: "badge-brand", sending: "badge-brand", retrying: "badge-brand", provider_accepted: "badge-ok",
      provider_failed: "badge-danger", invalid_token: "badge-warn", skipped: "badge-muted", cancelled: "badge-muted"
    }[status] || "badge-muted";
  }
  function pushBadge(status) {
    return { active: "badge-ok", none: "badge-muted", invalid: "badge-danger", replaced: "badge-warn" }[status] || "badge-muted";
  }
  function permissionBadge(p) {
    if (p === "denied") return "badge-danger";
    return p === "authorized" || p === "provisional" || p === "ephemeral" ? "badge-ok" : "badge-muted";
  }

  // pendingOf — әлі аяқталмаған жеткізулер (queued + sending + retrying).
  function pendingOf(stats) { return stats ? (stats.queued || 0) + (stats.sending || 0) + (stats.retrying || 0) : 0; }

  function adminName(id, email) {
    if (email) return email;
    if (!id) return "—";
    return state.admin && id === state.admin.id ? state.admin.email : tf("admin.push.admin_id", { id: shortID(id) });
  }

  function platformName(p) { return p === "ios" ? "iOS" : p === "android" ? "Android" : (p || "—"); }
  function langName(l) { return l ? String(l).toUpperCase() : "—"; }
  function runeLength(s) { return Array.from(s || "").length; }

  function planName(p) { return (p.name && (p.name[state.locale] || p.name.en)) || p.code; }

  // planLabel — аудиториядағы тариф коды; тариф өшірілген болса, қысқа ID.
  function planLabel(id, plans) {
    var plan = (plans || []).filter(function (p) { return p.id === id; })[0];
    return plan ? plan.code : shortID(id);
  }

  // textSource — l тілінің алушысы қай тілдің мәтінін алады (сервердегі Campaign.TextFor сияқты):
  // өз тілі толық болса — сол, әйтпесе қор тіл, ол да бос болса — ретімен алғашқы толтырылғаны.
  function textSource(content, l, locales) {
    var titles = content.title || {}, bodies = content.body || {};
    function filled(x) { return !!(titles[x] && bodies[x]); }
    if (filled(l)) return l;
    if (filled(content.fallback_locale)) return content.fallback_locale;
    for (var i = 0; i < locales.length; i++) {
      if (filled(locales[i])) return locales[i];
    }
    return "";
  }

  function blankAudience() {
    return { segment: "", plan_ids: [], subscription: "", platforms: [], languages: [], quota: "", people: "" };
  }

  // splitPeople — нақты адамдар өрісі: ID мен пошта бос орынмен, үтірмен не жаңа жолмен бөлінеді.
  function splitPeople(raw) {
    var ids = [], emails = [], seen = {};
    String(raw || "").split(/[\s,;]+/).forEach(function (item) {
      item = item.trim();
      if (!item) return;
      var email = item.indexOf("@") !== -1;
      if (email) item = item.toLowerCase();
      if (seen[item]) return;
      seen[item] = true;
      (email ? emails : ids).push(item);
    });
    return { user_ids: ids.sort(), emails: emails.sort() };
  }

  // buildAudience — domain.AudienceFilter JSON: бос өріс жіберілмейді (omitempty). Алушыларды тек сервер таңдайды.
  function buildAudience(a) {
    var out = {};
    if (a.segment) out.segment = a.segment;
    if (a.plan_ids.length) out.plan_ids = a.plan_ids.slice().sort();
    if (a.subscription) out.subscription = a.subscription;
    if (a.platforms.length) out.platforms = a.platforms.slice().sort();
    if (a.languages.length) out.languages = a.languages.slice().sort();
    if (a.quota) out.quota = a.quota;
    var people = splitPeople(a.people);
    if (people.user_ids.length) out.user_ids = people.user_ids;
    if (people.emails.length) out.emails = people.emails;
    return out;
  }

  // audienceSummary — сүзгінің адам оқитын сипаттамасы (науқан беті мен растау терезесі).
  function audienceSummary(a, plans) {
    a = a || {};
    var out = [];
    if (a.giveaway) out.push(t("admin.push.form.giveaway"), t("admin.push.form.giveaway_hint"));
    if (a.segment && a.segment !== "all") out.push(t("admin.push.audience.segment") + ": " + t("admin.push.segment." + a.segment));
    if (a.plan_ids && a.plan_ids.length) {
      out.push(t("admin.push.audience.plans") + ": " + a.plan_ids.map(function (id) { return planLabel(id, plans); }).join(", "));
    }
    if (a.subscription) out.push(t("admin.push.audience.subscription") + ": " + t("admin.push.subscription." + a.subscription));
    if (a.platforms && a.platforms.length) out.push(t("admin.push.audience.platforms") + ": " + a.platforms.map(platformName).join(", "));
    if (a.languages && a.languages.length) out.push(t("admin.push.audience.languages") + ": " + a.languages.map(langName).join(", "));
    if (a.quota) out.push(t("admin.push.audience.quota") + ": " + t("admin.push.quota." + a.quota));
    if (a.diagnostics) out.push(t("admin.nav.diagnostics") + ": " + t("admin.diag.filter." + a.diagnostics));
    var people = (a.user_ids || []).length + (a.emails || []).length;
    if (people) out.push(tf("admin.push.summary.people", { n: people }));
    if (!out.length) out.push(t("admin.push.summary.everyone"));
    return out;
  }

  // helpers — хабарлама беттерінің ортақ әдістері.
  var helpers = {
    t: t, tf: tf, nf: nf, go: navigate, shortID: shortID, langName: langName, platformName: platformName,
    campaignBadge: campaignBadge, deliveryBadge: deliveryBadge, pushBadge: pushBadge,
    permissionBadge: permissionBadge, pendingOf: pendingOf, adminName: adminName,
    buttonName: function (code) { return replyPushButtonName(code, state.locale); },
    pairs: function (value) { return flatten(value, "").filter(function (p) { return p.key !== "button"; }); },
    userLink: function (id) { return appPath("/admin/users/" + encodeURIComponent(id)); },
    // target — жеткізу қайда кетті: пошта не құрылғы.
    target: function (d) {
      if (d.channel === "email") return t("admin.push.channel.email");
      return d.device || platformName(d.platform);
    }
  };

  var Pager = {
    props: {
      page: { type: Number, default: 1 }, limit: { type: Number, default: 50 }, total: { type: Number, default: 0 }
    },
    emits: ["move"],
    computed: { pages: function () { return Math.max(1, Math.ceil(this.total / (this.limit || 1))); } },
    methods: { t: t, nf: nf },
    template: `
      <nav class="pagination" :aria-label="t('common.page')">
        <span class="pagination-total">{{ t('common.total') }}: {{ nf(total) }}</span>
        <button type="button" class="btn btn-sm" :disabled="page <= 1" @click="$emit('move', -1)">{{ t('common.prev') }}</button>
        <span>{{ t('common.page') }} {{ page }} / {{ pages }}</span>
        <button type="button" class="btn btn-sm" :disabled="page >= pages" @click="$emit('move', 1)">{{ t('common.next') }}</button>
      </nav>`
  };

  // listView — сүзгі, бет және мекенжай жолымен синхрондау (сілтемемен бөлісуге болады).
  function listView(options) {
    return {
      components: { Pager: Pager },
      data: function () {
        var query = new URLSearchParams(location.search);
        return {
          loading: true, rows: [], total: 0, limit: options.limit || 50, error: "",
          page: Math.max(1, parseInt(query.get("page"), 10) || 1),
          filters: fromQuery(options.defaults)
        };
      },
      mounted: function () { this.load(); },
      methods: {
        async load() {
          this.loading = true;
          this.error = "";
          try {
            var params = Object.assign({}, this.filters, { page: this.page, limit: this.limit });
            var data = await api(options.endpoint + toQuery(params));
            this.rows = data[options.rowsKey] || [];
            this.total = data.total || 0;
            if (data.limit) this.limit = data.limit;
            if (options.extra) options.extra(this, data);
          } catch (e) {
            // A failed load must never look like an empty list.
            this.rows = [];
            this.total = 0;
            this.error = errorText(e);
          }
          this.loading = false;
        },
        syncAddress() {
          var params = Object.assign({}, this.filters, { page: this.page > 1 ? this.page : "" });
          history.replaceState(history.state, "", location.pathname + toQuery(params));
        },
        search() { this.page = 1; this.syncAddress(); this.load(); },
        reset() { this.filters = Object.assign({}, options.defaults); this.search(); },
        move(delta) { this.page = Math.max(1, this.page + delta); this.syncAddress(); this.load(); }
      }
    };
  }

  // RecipientsPreview — алдын ала санау: алушылар, тіл бойынша бөлініс және табылмаған пошталар.
  var RecipientsPreview = {
    props: { preview: { type: Object, required: true }, content: { type: Object, required: true }, meta: { type: Object, default: null } },
    computed: {
      m: function () { return pushMeta(this.meta); },
      unresolved: function () { return this.preview.unresolved || []; },
      exclusions: function () {
        var reasons = this.preview.exclusions || {};
        return Object.keys(reasons).sort().map(function (code) { return { code: code, users: reasons[code].users, devices: reasons[code].devices }; });
      },
      records: function () { return this.preview.records || []; }
    },
    methods: Object.assign({}, helpers, {
      reach: function (l) { return (this.preview.by_language || {})[l] || { users: 0, devices: 0 }; },
      platformReach: function (platform) { return (this.preview.by_platform || {})[platform] || null; },
      exclusionPlatforms: function (code) {
        var platforms = this.preview.by_platform || {};
        return ["android", "ios"].filter(function (platform) {
          return platforms[platform] && platforms[platform].exclusions && platforms[platform].exclusions[code];
        }).map(function (platform) {
          var reach = platforms[platform].exclusions[code];
          return { platform: platform, name: platform === "ios" ? "iOS" : "Android", users: reach.users, devices: reach.devices };
        });
      },
      source: function (l) { return textSource(this.content, l, this.m.content_locales); }
    }),
    template: `
      <div>
        <div class="stat-grid" aria-live="polite">
          <div class="stat stat-brand"><div class="label">{{ t('admin.push.preview.users') }}</div><div class="value">{{ nf(preview.users) }}</div></div>
          <div class="stat stat-brand"><div class="label">{{ t('admin.push.preview.devices') }}</div><div class="value">{{ nf(preview.devices) }}</div></div>
          <div class="stat"><div class="label">Android</div><div class="value">{{ nf(preview.android) }}</div>
            <div v-if="platformReach('android')" class="hint">{{ tf('admin.push.preview.matched', { n: nf(platformReach('android').matched_devices) }) }}</div></div>
          <div class="stat"><div class="label">iOS</div><div class="value">{{ nf(preview.ios) }}</div>
            <div v-if="platformReach('ios')" class="hint">{{ tf('admin.push.preview.matched', { n: nf(platformReach('ios').matched_devices) }) }}</div></div>
        </div>
        <p class="hint">{{ tf('admin.push.preview.matched', { n: nf(preview.matched_devices) }) }}
          {{ tf('admin.push.preview.matched_users', { n: nf(preview.matched_users) }) }}</p>
        <div v-if="preview.empty_reason" class="notice notice-warn" role="status">{{ t('admin.push.exclusion.' + preview.empty_reason) }}</div>
        <div v-if="exclusions.length" class="notice notice-info" role="status">
          <b>{{ t('admin.push.preview.exclusions') }}</b>
          <ul class="plain-list"><li v-for="r in exclusions" :key="r.code">
            {{ t('admin.push.exclusion.' + r.code) }} — {{ tf('admin.push.preview.excluded_counts', { users: nf(r.users), devices: nf(r.devices) }) }}
            <span v-for="p in exclusionPlatforms(r.code)" :key="p.platform" class="hint"> · {{ p.name }}: {{ tf('admin.push.preview.excluded_counts', { users: nf(p.users), devices: nf(p.devices) }) }}</span>
          </li></ul>
          <p class="hint">{{ t('admin.push.preview.exclusion_hint') }}</p>
        </div>
        <p class="hint">{{ t('admin.push.preview.eligibility_hint') }}</p>
        <div v-if="records.length" class="table-wrap">
          <h3 class="subhead">{{ t('admin.push.preview.sample') }}</h3>
          <table class="mini-table"><thead><tr><th>{{ t('admin.push.preview.users') }}</th><th>{{ t('admin.push.preview.devices') }}</th><th>Push</th></tr></thead>
            <tbody><tr v-for="r in records" :key="r.device_id"><td><a :href="userLink(r.user_id)" @click.prevent="go(userLink(r.user_id))">{{ r.user || r.user_id }}</a></td>
              <td>{{ r.platform }} · {{ langName(r.locale) }}</td><td class="mono">{{ r.push }}</td></tr></tbody>
          </table>
        </div>
        <h3 class="subhead">{{ t('admin.push.preview.by_language') }}</h3>
        <div class="table-wrap">
          <table class="mini-table">
            <thead><tr><th>{{ t('common.language') }}</th><th>{{ t('admin.push.preview.users') }}</th>
              <th>{{ t('admin.push.preview.devices') }}</th><th>{{ t('admin.push.preview.text') }}</th></tr></thead>
            <tbody>
              <tr v-for="l in m.languages" :key="l" :class="{ 'is-zero': !reach(l).devices }">
                <td><b>{{ langName(l) }}</b></td>
                <td>{{ nf(reach(l).users) }}</td>
                <td>{{ nf(reach(l).devices) }}</td>
                <td><span v-if="source(l) === l" class="badge badge-ok">{{ t('admin.push.lang.own') }}</span>
                  <span v-else-if="source(l)" class="badge badge-warn">→ {{ langName(source(l)) }}</span>
                  <span v-else class="muted">—</span></td>
              </tr>
            </tbody>
          </table>
        </div>
        <p class="hint">{{ t('admin.push.preview.language_hint') }}</p>
        <div v-if="unresolved.length" class="notice notice-warn unresolved" role="status">
          <b>{{ tf('admin.push.preview.unresolved', { n: unresolved.length }) }}</b>
          <ul class="plain-list mono"><li v-for="e in unresolved" :key="e">{{ e }}</li></ul>
        </div>
      </div>`
  };

  // SendConfirm — жіберер алдында: әр тілдің мазмұны, аудитория және серверде жаңа есептелген алушылар.
  var SendConfirm = {
    components: { RecipientsPreview: RecipientsPreview },
    props: {
      content: { type: Object, required: true }, audience: { type: Object, default: function () { return {}; } },
      plans: { type: Array, default: function () { return []; } }, meta: { type: Object, default: null },
      testEmail: { type: String, default: "" },
      busy: { type: Boolean, default: false }, blocked: { type: Boolean, default: false }
    },
    emits: ["confirm", "close"],
    data: function () { return { preview: null, loading: true, error: "" }; },
    computed: {
      m: function () { return pushMeta(this.meta); },
      summary: function () { return audienceSummary(this.audience, this.plans); },
      canSend: function () { return !this.busy && !this.loading && !this.blocked && !this.error && !!this.preview && this.preview.devices > 0; },
      dataPairs: function () { return this.pairs(this.content.data || {}); }
    },
    mounted: function () {
      this.load();
      if (this.$refs.dialog) this.$refs.dialog.focus();
    },
    methods: Object.assign({}, helpers, {
      async load() {
        this.loading = true;
        this.error = "";
        try {
          var res = await api("/notifications/audience/preview", {
            method: "POST", body: { audience: this.audience, category: this.content.category }
          });
          this.preview = res.preview;
        } catch (e) { this.error = errorText(e); }
        this.loading = false;
      },
      source: function (l) { return textSource(this.content, l, this.m.content_locales); },
      close: function () { if (!this.busy) this.$emit("close"); },
      confirm: function () { if (this.canSend) this.$emit("confirm"); }
    }),
    template: `
      <div class="modal-backdrop" @click.self="close" @keydown.esc="close">
        <div class="modal modal-wide push-confirm" ref="dialog" tabindex="-1" role="dialog" aria-modal="true" aria-labelledby="send-confirm-title">
          <div class="modal-head">
            <h2 id="send-confirm-title">{{ testEmail ? tf('admin.push.form.test_confirm', {email: testEmail}) : t('admin.push.confirm.title') }}</h2>
            <button type="button" class="btn btn-sm" :aria-label="t('common.cancel')" :disabled="busy" @click="close">✕</button>
          </div>
          <div class="modal-body">
            <div v-if="blocked" class="notice notice-danger">{{ t('admin.push.confirm.blocked') }}</div>
            <p v-if="content.image" class="hint">{{ t('admin.push.form.banner') }}</p>
            <ul class="lang-list" :aria-label="t('admin.push.form.content')">
              <li v-for="l in m.content_locales" :key="l">
                <span class="lang-code">{{ langName(l) }}</span>
                <div v-if="source(l) === l" class="push-preview"><b>{{ content.title[l] }}</b><p>{{ content.body[l] }}</p></div>
                <span v-else-if="source(l)" class="muted">{{ tf('admin.push.lang.uses', { lang: langName(source(l)) }) }}</span>
                <span v-else class="muted">—</span>
              </li>
            </ul>
            <dl class="kv">
              <dt>{{ t('admin.push.form.category') }}</dt><dd>{{ t('admin.push.category.' + content.category) }}</dd>
              <dt>{{ t('admin.push.form.fallback') }}</dt><dd>{{ langName(content.fallback_locale) }}</dd>
              <dt>{{ t('admin.push.form.link') }}</dt><dd class="mono">{{ content.link || '—' }}</dd>
              <template v-if="content.button"><dt>{{ t('admin.push.button.label') }}</dt><dd>{{ buttonName(content.button) }}</dd></template>
              <dt>{{ t('admin.push.form.data') }}</dt>
              <dd><ul class="meta-list" v-if="dataPairs.length"><li v-for="p in dataPairs" :key="p.key">
                <span class="k">{{ p.key }}:</span> <span class="v">{{ p.value }}</span></li></ul><span v-else>—</span></dd>
              <dt>{{ t('admin.push.form.audience') }}</dt>
              <dd><ul class="plain-list"><li v-for="line in summary" :key="line">{{ line }}</li></ul></dd>
            </dl>
            <h3 class="subhead">{{ t('admin.push.preview.title') }}</h3>
            <div v-if="loading" class="skeleton-row" style="height:64px"></div>
            <div v-else-if="error" class="notice notice-danger" role="alert">{{ error }}</div>
            <recipients-preview v-else-if="preview" :preview="preview" :content="content" :meta="meta"/>
            <div v-if="preview && !preview.devices" class="notice notice-warn" style="margin-top:12px">{{ t('admin.push.confirm.no_devices') }}</div>
            <p class="hint">{{ t('admin.push.confirm.note') }}</p>
          </div>
          <div class="modal-foot">
            <button type="button" class="btn" :disabled="busy" @click="close">{{ t('common.cancel') }}</button>
            <button type="button" class="btn btn-primary" :disabled="!canSend" @click="confirm">
              {{ busy ? t('admin.push.sending') : (preview ? tf('admin.push.confirm.send_n', { n: nf(preview.devices) }) : t('admin.push.send')) }}</button>
          </div>
        </div>
      </div>`
  };

  var CampaignList = {
    mixins: [listView({ endpoint: "/notifications/campaigns", rowsKey: "campaigns", limit: 20, defaults: { status: "" } })],
    props: { meta: { type: Object, default: null } },
    data: function () { return { statuses: CAMPAIGN_STATUSES }; },
    computed: { m: function () { return pushMeta(this.meta); } },
    methods: Object.assign({}, helpers, {
      open: function (c) { navigate("/admin/notifications/campaigns/" + c.id); },
      headline: function (c) { return (c.title || {})[c.fallback_locale] || ""; },
      languages: function (c) {
        var titles = c.title || {}, bodies = c.body || {};
        return this.m.content_locales.filter(function (l) { return titles[l] && bodies[l]; }).map(langName).join(" · ");
      }
    }),
    template: `
      <div class="card">
        <div class="card-head">
          <h2>{{ t('admin.push.tab.campaigns') }}</h2>
          <div class="right">
            <select v-model="filters.status" @change="search" :aria-label="t('admin.users.col_status')">
              <option value="">{{ t('common.all') }}</option>
              <option v-for="s in statuses" :key="s" :value="s">{{ t('admin.push.campaign_status.' + s) }}</option>
            </select>
            <a class="btn btn-sm btn-primary" :href="appPath('/admin/notifications/new')"
               @click.prevent="go('/admin/notifications/new')">+ {{ t('admin.push.new') }}</a>
          </div>
        </div>
        <div class="table-wrap">
          <table>
            <thead><tr><th>{{ t('admin.push.col.campaign') }}</th><th>{{ t('admin.users.col_status') }}</th>
              <th>{{ t('admin.push.col.created') }}</th><th>{{ t('admin.push.col.recipients') }}</th>
              <th>{{ t('admin.push.delivery_status.provider_accepted') }}</th><th>{{ t('admin.push.stat.failed') }}</th>
              <th>{{ t('admin.push.stat.opened') }}</th></tr></thead>
            <tbody>
              <tr v-if="loading" v-for="n in 4" :key="'s' + n"><td colspan="7"><div class="skeleton-row"></div></td></tr>
              <tr v-else v-for="c in rows" :key="c.id" class="clickable" tabindex="0" @click="open(c)" @keydown.enter="open(c)">
                <td><b>{{ c.name }}</b><div class="muted small">{{ headline(c) }}</div>
                  <div class="mono">{{ languages(c) }}</div></td>
                <td><span :class="'badge ' + campaignBadge(c.status)">{{ t('admin.push.campaign_status.' + c.status) }}</span></td>
                <td class="nowrap"><span class="mono">{{ c.created_at }}</span><div class="muted small">{{ adminName(c.created_by, c.created_by_email) }}</div></td>
                <td class="nowrap">
                  <template v-if="c.recipient_snapshot_at || c.started_at">{{ nf(c.recipient_count) }} / {{ nf(c.device_count) }}</template>
                  <span v-else class="muted">—</span></td>
                <td>{{ nf(c.stats.provider_accepted) }}</td>
                <td>{{ nf(c.stats.provider_failed + c.stats.invalid_token) }}</td>
                <td>{{ nf(c.stats.opened) }}</td>
              </tr>
              <tr v-if="!loading && !rows.length"><td colspan="7" class="empty">
                <span v-if="error" class="load-error" role="alert">{{ error }}
                  <button type="button" class="btn btn-sm" @click="load">{{ t('common.refresh') }}</button></span>
                <span v-else>{{ t('admin.push.empty_campaigns') }}</span></td></tr>
            </tbody>
          </table>
        </div>
        <p class="hint card-note">{{ t('admin.push.col.recipients_hint') }}</p>
        <pager :page="page" :limit="limit" :total="total" @move="move"/>
      </div>`
  };

  var CampaignForm = {
    components: { SendConfirm: SendConfirm, RecipientsPreview: RecipientsPreview },
    props: { initial: { type: Object, default: null }, meta: { type: Object, default: null }, plans: { type: Array, default: function () { return []; } } },
    data: function () {
      var m = pushMeta(this.meta), title = {}, body = {};
      m.content_locales.forEach(function (l) { title[l] = ""; body[l] = ""; });
      var audience = blankAudience();
      // "Send push" on a user's page opens the form with that person already chosen.
      audience.people = fromQuery({ user_ids: "" }).user_ids.split(",")
        .map(function (s) { return s.trim(); }).filter(Boolean).join("\n");
      var form = {
        name: "", category: "marketing", fallback: m.fallback_locale || m.content_locales[0],
        title: title, body: body, linkType: "", screen: m.screens[0], url: "", data: [],
        giveaway: false, image: false, button: ""
      };
      var web = replyPushPolicy(basePath, boot.push_policy);
      if (this.initial) {
        var c = this.initial, link = c.link || "", a = c.audience || {};
        form.name = c.name;
        form.fallback = c.fallback_locale;
        Object.assign(title, c.title);
        Object.assign(body, c.body);
        if (link.startsWith("aireply://")) {
          form.linkType = "screen";
          form.screen = link.slice("aireply://".length);
        } else if (link) {
          form.linkType = "url";
          form.url = link;
        }
        form.button = c.data?.button || "";
        form.image = !!(c.data && c.data.marketing_image);
        form.giveaway = !!a.giveaway || form.image || form.button === "rules" || web.giveaway(link);
        Object.entries(c.data || {}).forEach(function ([key, value]) {
          if (key !== "marketing_image" && key !== "button") form.data.push({ id: ++dataRowSeq, key: key, value: value });
        });
        audience = Object.assign(blankAudience(), JSON.parse(JSON.stringify(a)));
        audience.people = (a.user_ids || []).concat(a.emails || []).join("\n");
      }
      return {
        form: form, web: web, base: basePath, email: (state.admin.email || "").trim(),
        testing: false, testKey: uuid(),
        tab: form.fallback,
        audience: audience,
        // One key per content: a double click, a retry after a timeout or a lost
        // response repeat the same command and the server returns the first campaign.
        idemKey: uuid(),
        preview: null, previewedFor: "", previewing: false, previewError: "",
        busy: "", confirming: false, fieldError: null, submitError: ""
      };
    },
    computed: {
      m: function () { return pushMeta(this.meta); },
      limits: function () { return this.m.limits; },
      locales: function () { return this.m.content_locales; },
      requiresGiveaway: function () {
        return this.form.button === "rules" || this.web.giveaway(this.link);
      },
      giveaway: function () { return this.requiresGiveaway || this.form.giveaway; },
      supportsBanner: function () {
        return this.giveaway && (!this.audience.platforms.length || this.audience.platforms.includes("android"));
      },
      checkedLink: function () {
        if (this.form.linkType === "screen" && this.m.screens.includes(this.form.screen)) return this.link;
        return this.web.web(this.link) ? this.link : "";
      },
      // Unknown status (not loaded) is not "blocked": the server decides and answers PUSH_DISABLED if so.
      ready: function () {
        var s = this.meta && this.meta.status;
        return !s || !!(s.enabled && s.fcm);
      },
      titleLength: function () { return runeLength(this.form.title[this.tab]); },
      bodyLength: function () { return runeLength(this.form.body[this.tab]); },
      peopleCount: function () {
        var people = splitPeople(this.audience.people);
        return people.user_ids.length + people.emails.length;
      },
      link: function () {
        if (this.form.linkType === "screen") return "aireply://" + this.form.screen;
        if (this.form.linkType === "url") return this.form.url.trim();
        return "";
      },
      dataObject: function () {
        var out = {};
        this.form.data.forEach(function (row) { if (row.key.trim()) out[row.key.trim()] = row.value.trim(); });
        return out;
      },
      texts: function () {
        var form = this.form, title = {}, body = {};
        this.locales.forEach(function (l) { title[l] = form.title[l].trim(); body[l] = form.body[l].trim(); });
        return { title: title, body: body };
      },
      audienceJSON: function () {
        var audience = buildAudience(this.audience);
        if (this.giveaway) audience.giveaway = true;
        return audience;
      },
      confirmedAudience: function () {
        if (!this.testing) return this.audienceJSON;
        // Preview the same restricted test audience as the dedicated endpoint.
        return { emails: [this.email], giveaway: this.giveaway };
      },
      payload: function () {
        return {
          name: this.form.name.trim(), category: this.form.category, fallback_locale: this.form.fallback,
          title: this.texts.title, body: this.texts.body, link: this.link, data: this.dataObject,
          audience: this.audienceJSON, image: this.supportsBanner && this.form.image, button: this.form.button
        };
      },
      content: function () {
        var p = this.payload;
        return {
          title: p.title, body: p.body, fallback_locale: p.fallback_locale, category: p.category,
          link: p.link, data: p.data, image: p.image, button: p.button
        };
      },
      fingerprint: function () { return JSON.stringify(this.payload); },
      previewKey: function () { return JSON.stringify([this.audienceJSON, this.form.category]); },
      previewStale: function () { return !!this.preview && this.previewedFor !== this.previewKey; }
    },
    watch: {
      // Changed content or audience is a different command: it gets a new key.
      requiresGiveaway: function (required) { if (required) this.form.giveaway = true; },
      fingerprint: function () {
        this.idemKey = uuid();
        this.testKey = uuid();
        this.confirming = false;
        this.fieldError = null;
        this.submitError = "";
      }
    },
    mounted: function () { this.runPreview(); },
    methods: Object.assign({}, helpers, {
      planName: planName,
      chooseButton: function (code) {
        if (!this.web.canChoose(code, this.checkedLink)) return;
        this.form.button = code;
        var target = this.web.buttonTarget(code, this.link);
        if (code === "pro" || code === "subscribe") {
          this.form.linkType = "screen";
          this.form.screen = target.slice("aireply://".length);
        } else if (code === "rules") {
          this.form.linkType = "url";
          this.form.url = target;
          this.form.giveaway = true;
        }
      },
      syncButton: function () {
        if (!this.web.buttonAllowed(this.form.button, this.checkedLink)) this.form.button = "";
      },
      errorFor: function (field) {
        var e = this.fieldError;
        if (!e) return "";
        return e.field === field || e.field.indexOf(field + ".") === 0 ? e.text : "";
      },
      filled: function (l) { return !!(this.texts.title[l] && this.texts.body[l]); },
      partial: function (l) { return !this.filled(l) && !!(this.texts.title[l] || this.texts.body[l]); },
      empty: function (l) { return !this.texts.title[l] && !this.texts.body[l]; },
      langError: function (l) { return !!(this.errorFor("title." + l) || this.errorFor("body." + l)); },
      optional: function (l) { return this.m.required_locales.indexOf(l) === -1; },
      sourceFor: function (l) { return textSource(this.content, l, this.locales); },
      shown: function (l) {
        var source = this.sourceFor(l);
        return { title: source ? this.texts.title[source] : "", body: source ? this.texts.body[source] : "" };
      },
      copyFrom: function (l) {
        this.form.title[this.tab] = this.form.title[l];
        this.form.body[this.tab] = this.form.body[l];
      },
      addData: function () {
        if (this.form.data.length < this.limits.data_keys) this.form.data.push({ id: ++dataRowSeq, key: "", value: "" });
      },
      removeData: function (i) { this.form.data.splice(i, 1); },
      resetAudience: function () { this.audience = blankAudience(); },
      // focusField — қате тілдің қойындысын ашады.
      focusField: function (field) {
        var text = /^(title|body)\.([a-z]{2})$/.exec(field || "");
        if (text && this.locales.indexOf(text[2]) !== -1) this.tab = text[2];
      },
      // localProblem — серверге дейінгі тексеру (сервер бәрібір қайта тексереді).
      localProblem: function () {
        var p = this.payload, limits = this.limits, seen = {}, problem = null;
        this.locales.forEach(function (l) {
          var title = p.title[l], body = p.body[l];
          if (problem || (!title && !body)) return;
          if (!title) problem = { field: "title." + l, reason: "admin.error.reason.pair" };
          else if (runeLength(title) > limits.title) problem = { field: "title." + l, reason: "admin.error.reason.title_length" };
          else if (!body) problem = { field: "body." + l, reason: "admin.error.reason.pair" };
          else if (runeLength(body) > limits.body) problem = { field: "body." + l, reason: "admin.error.reason.body_length" };
        });
        if (problem) return problem;
        if (!p.title[p.fallback_locale] || !p.body[p.fallback_locale]) {
          return { field: "title." + p.fallback_locale, reason: "admin.error.reason.fallback_required" };
        }
        if (!this.web.buttonAllowed(p.button, this.checkedLink)) return { field: "button", reason: "admin.push.button.invalid" };
        if (this.form.linkType && !this.checkedLink) {
          return { field: "link", reason: this.form.linkType === "url" ? "admin.push.link.invalid" : "admin.error.reason.link_screen" };
        }
        this.form.data.forEach(function (row) {
          var key = row.key.trim();
          if (problem || (!key && !row.value.trim())) return;
          if (!DATA_KEY_PATTERN.test(key) || key === "marketing_image" || key === "conversation_id" || key === "button") problem = { field: "data." + key, reason: "admin.error.reason.data_key" };
          else if (seen[key]) problem = { field: "data." + key, reason: "admin.error.reason.duplicate_key" };
          seen[key] = true;
        });
        if (problem) return problem;
        if (this.peopleCount > limits.recipients) return { field: "audience.user_ids", reason: "admin.error.reason.recipients_count" };
        return null;
      },
      validate: function () {
        var problem = this.localProblem();
        if (!problem) return true;
        var text = fieldLabel(problem.field) + ": " + t(problem.reason);
        this.fieldError = { field: problem.field, text: t(problem.reason) };
        this.submitError = text;
        this.focusField(problem.field);
        toast("danger", text);
        return false;
      },
      showError: function (e) {
        var text = errorText(e);
        this.submitError = e.code ? text : text + " " + t("admin.push.retry_safe");
        if (e.code === "INVALID_REQUEST" && e.details && e.details.field) {
          this.fieldError = { field: e.details.field, text: text };
          this.focusField(e.details.field);
        }
        toast("danger", text);
      },
      async runPreview() {
        if (this.previewing) return;
        this.previewing = true;
        this.previewError = "";
        var key = this.previewKey;
        try {
          var res = await api("/notifications/audience/preview", {
            method: "POST", body: { audience: this.audienceJSON, category: this.form.category }
          });
          this.preview = res.preview;
          this.previewedFor = key;
        } catch (e) {
          this.previewError = errorText(e);
          if (e.code === "INVALID_REQUEST" && e.details && e.details.field) this.fieldError = { field: e.details.field, text: this.previewError };
        }
        this.previewing = false;
      },
      openConfirm: function (test) {
        if (this.busy || !this.ready || !this.validate() || (test && !this.email)) return;
        this.testing = test;
        this.confirming = true;
      },
      async submit(send) {
        if (this.busy || (send && (!this.confirming || !this.ready))) return;
        if (!this.validate()) { this.confirming = false; return; }
        this.busy = send ? "send" : "draft";
        this.submitError = "";
        try {
          if (send && this.testing) {
            var test = await api("/notifications/test", {
              method: "POST", headers: { "Idempotency-Key": this.testKey },
              body: Object.assign({}, this.payload, { audience: this.confirmedAudience })
            });
            this.testKey = uuid();
            this.confirming = false;
            toast(test.device_count ? "ok" : "danger", test.device_count ? t("admin.push.toast_queued") : t("admin.push.confirm.no_devices"));
            return;
          }
          var res = await api("/notifications/campaigns", {
            method: "POST", headers: { "Idempotency-Key": this.idemKey },
            body: Object.assign({}, this.payload, { send: send })
          });
          this.idemKey = uuid(); // the command succeeded; anything after it is a new one
          this.confirming = false;
          toast("ok", send ? t("admin.push.toast_queued") : t("admin.push.toast_draft"));
          navigate("/admin/notifications/campaigns/" + res.id);
        } catch (e) {
          this.confirming = false;
          this.showError(e);
        } finally {
          this.busy = "";
        }
      }
    }),
    template: `
      <div class="detail-grid push-form">
        <div>
          <div class="card">
            <div class="card-head"><h2>{{ t('admin.push.form.content') }}</h2>
              <a class="link small right" :href="appPath('/admin/marketing#new')" target="_blank" rel="noopener">{{ t('admin.push.form.schedule') }} ↗</a>
            </div>
            <div class="card-body">
              <label class="field"><span>{{ t('admin.push.form.name') }}</span>
                <input type="text" v-model="form.name" maxlength="120" :placeholder="t('admin.push.form.name_hint')"></label>

              <div class="form-grid">
                <label class="field"><span>{{ t('admin.push.form.category') }}</span>
                  <select disabled><option>{{ t('admin.push.category.marketing') }}</option></select>
                  <small class="hint">{{ t('admin.push.form.category_hint') }}</small>
                  <small v-if="errorFor('category')" class="field-error" role="alert">{{ errorFor('category') }}</small></label>
                <label class="field"><span>{{ t('admin.push.form.fallback') }}</span>
                  <select v-model="form.fallback" :aria-invalid="!!errorFor('fallback_locale')">
                    <option v-for="l in locales" :key="l" :value="l">{{ langName(l) }}</option>
                  </select>
                  <small class="hint">{{ t('admin.push.form.fallback_hint') }}</small>
                  <small v-if="errorFor('fallback_locale')" class="field-error" role="alert">{{ errorFor('fallback_locale') }}</small></label>
              </div>

              <div class="tabs lang-tabs" role="tablist" :aria-label="t('admin.push.form.languages')">
                <button v-for="l in locales" :key="l" type="button" role="tab" :aria-selected="tab === l ? 'true' : 'false'"
                        :class="{ 'is-active': tab === l }" @click="tab = l">
                  {{ langName(l) }}
                  <span v-if="langError(l) || partial(l)" class="tab-mark tab-mark-danger" :title="t('admin.push.lang.incomplete')">!</span>
                  <span v-else-if="filled(l)" class="tab-mark tab-mark-ok" :title="t('admin.push.lang.filled')">✓</span>
                  <span v-else-if="sourceFor(l)" class="tab-mark" :title="tf('admin.push.lang.uses', { lang: langName(sourceFor(l)) })">→ {{ langName(sourceFor(l)) }}</span>
                  <small v-if="optional(l)" class="tab-note">{{ t('admin.push.lang.optional') }}</small>
                </button>
              </div>

              <div role="tabpanel">
                <p v-if="tab === form.fallback" class="hint lang-note">{{ t('admin.push.lang.fallback_note') }}</p>
                <div v-else-if="empty(tab) && !optional(tab)" class="notice notice-warn lang-note" role="status">
                  {{ tf('admin.push.lang.missing_note', { lang: langName(sourceFor(tab) || form.fallback) }) }}</div>
                <p v-else-if="empty(tab)" class="hint lang-note">{{ tf('admin.push.lang.empty_note', { lang: langName(sourceFor(tab) || form.fallback) }) }}</p>

                <label class="field"><span>{{ t('admin.push.form.title') }} · {{ langName(tab) }}
                    <small class="counter" :class="{ 'is-over': titleLength > limits.title }" aria-live="polite">{{ titleLength }} / {{ limits.title }}</small></span>
                  <input type="text" v-model="form.title[tab]" :lang="tab"
                         :aria-invalid="!!errorFor('title.' + tab) || titleLength > limits.title" aria-describedby="push-title-error">
                  <small v-if="errorFor('title.' + tab)" id="push-title-error" class="field-error" role="alert">{{ errorFor('title.' + tab) }}</small></label>

                <label class="field"><span>{{ t('admin.push.form.body') }} · {{ langName(tab) }}
                    <small class="counter" :class="{ 'is-over': bodyLength > limits.body }" aria-live="polite">{{ bodyLength }} / {{ limits.body }}</small></span>
                  <textarea rows="4" v-model="form.body[tab]" :lang="tab"
                            :aria-invalid="!!errorFor('body.' + tab) || bodyLength > limits.body" aria-describedby="push-body-error"></textarea>
                  <small v-if="errorFor('body.' + tab)" id="push-body-error" class="field-error" role="alert">{{ errorFor('body.' + tab) }}</small></label>

                <div class="lang-tools" v-if="tab !== form.fallback && empty(tab) && filled(form.fallback)">
                  <button type="button" class="btn btn-sm" @click="copyFrom(form.fallback)">
                    {{ tf('admin.push.form.copy_from', { lang: langName(form.fallback) }) }}</button>
                </div>

              </div>

              <div class="form-grid">
                <label class="field"><span>{{ t('admin.push.form.link') }}</span>
                  <select v-model="form.linkType" @change="syncButton">
                    <option value="">{{ t('admin.push.link.none') }}</option>
                    <option value="screen">{{ t('admin.push.link.screen') }}</option>
                    <option value="url" :disabled="!web.enabled">{{ t('admin.push.link.url') }}</option>
                  </select></label>
                <label class="field" v-if="form.linkType === 'screen'"><span>{{ t('admin.push.link.screen') }}</span>
                  <select v-model="form.screen" @change="syncButton">
                    <option v-for="s in m.screens" :key="s" :value="s">{{ t('admin.push.screen.' + s) }} · aireply://{{ s }}</option>
                  </select></label>
                <label class="field" v-if="form.linkType === 'url'"><span>{{ t('admin.push.link.url') }}</span>
                  <input type="url" v-model.trim="form.url" @change="syncButton" list="push-pages" autocomplete="off" spellcheck="false"
                    :placeholder="web.pages[0]" :aria-invalid="!!errorFor('link') || (!!form.url && !checkedLink)">
                  <datalist id="push-pages"><option v-for="url in web.pages" :key="url" :value="url"></option></datalist>
                  <small class="hint">{{ web.prefix }} · /{{ web.paths.join(', /') }}</small>
                  <small v-if="!errorFor('link')" :class="form.url && !checkedLink ? 'field-error' : 'hint'">{{ t('admin.push.link.invalid') }}</small>
                </label>
              </div>
              <small v-if="errorFor('link')" class="field-error" role="alert">{{ errorFor('link') }}</small>
              <div class="push-link-check" v-if="checkedLink">
                <span class="mono">{{ checkedLink }}</span>
                <a class="link" :href="checkedLink" target="_blank" rel="noopener noreferrer">{{ t('admin.push.link.check') }} ↗</a>
              </div>
              <label class="field"><span>{{ t('admin.push.button.label') }}</span>
                <select :value="form.button" @change="chooseButton($event.target.value)" :aria-invalid="!!errorFor('button')">
                  <option value="">{{ t('admin.push.button.none') }}</option>
                  <option v-for="code in web.buttons" :key="code" :value="code" :disabled="!web.canChoose(code, checkedLink)">{{ buttonName(code) }}</option>
                </select>
                <small class="hint">{{ t('admin.push.button.hint') }}</small>
                <small v-if="errorFor('button')" class="field-error" role="alert">{{ errorFor('button') }}</small>
              </label>
              <div class="chips">
                <label class="chip" :class="{'is-on': giveaway}">
                  <input type="checkbox" :checked="giveaway" :disabled="requiresGiveaway" @change="form.giveaway=$event.target.checked; form.image=false">
                  {{ t('admin.push.form.giveaway') }}
                </label>
                <label v-if="supportsBanner" class="chip" :class="{'is-on': form.image}">
                  <input type="checkbox" v-model="form.image">{{ t('admin.push.form.banner') }}
                </label>
              </div>
              <p class="hint" v-if="giveaway">{{ t('admin.push.form.giveaway_hint') }}</p>
              <h3 class="subhead">{{ t('admin.push.form.phone_preview') }}
                <span v-if="empty(tab) && sourceFor(tab) && sourceFor(tab) !== tab" class="badge badge-warn">{{ tf('admin.push.lang.uses', { lang: langName(sourceFor(tab)) }) }}</span>
              </h3>
              <push-preview :base="base" :language="empty(tab) ? sourceFor(tab) : tab" :image="payload.image"
                :button="web.buttonAllowed(form.button,checkedLink) ? form.button : ''"
                :title="(empty(tab) ? shown(tab).title : texts.title[tab]) || t('admin.push.form.title')"
                :body="(empty(tab) ? shown(tab).body : texts.body[tab]) || t('admin.push.form.body')"
                :now="t('admin.push.form.now')" :missing-image="t('admin.push.form.no_image')"/>
              <small v-if="form.button" class="hint">{{ t('admin.push.button.platforms') }}</small>
              <button class="btn push-test" type="button" :disabled="!!busy || !ready || !email" @click="openConfirm(true)">{{ t('admin.push.form.test') }}</button>

              <fieldset class="field">
                <legend>{{ t('admin.push.form.data') }} <small class="muted">({{ form.data.length }} / {{ limits.data_keys }})</small></legend>
                <div class="data-row" v-for="(row, i) in form.data" :key="row.id">
                  <input type="text" v-model="row.key" placeholder="promo_code" autocomplete="off" spellcheck="false"
                         :aria-label="t('admin.push.form.data_key')" :aria-invalid="!!errorFor('data.' + row.key.trim())">
                  <input type="text" v-model="row.value" maxlength="256" :aria-label="t('admin.push.form.data_value')">
                  <button type="button" class="btn btn-sm" :aria-label="t('admin.push.form.remove')" @click="removeData(i)">✕</button>
                </div>
                <button type="button" class="btn btn-sm" :disabled="form.data.length >= limits.data_keys" @click="addData">
                  + {{ t('admin.push.form.add_data') }}</button>
                <small class="hint">{{ t('admin.push.form.data_hint') }}</small>
                <small v-if="errorFor('data')" class="field-error" role="alert">{{ errorFor('data') }}</small>
              </fieldset>
            </div>
          </div>

          <div class="card">
            <div class="card-head"><h2>{{ t('admin.push.form.audience') }}</h2>
              <div class="right"><button type="button" class="btn btn-sm" @click="resetAudience">{{ t('common.reset') }}</button></div></div>
            <div class="card-body">
              <p class="muted" style="margin-top:0">{{ t('admin.push.audience.hint') }}</p>

              <fieldset class="field">
                <legend>{{ t('admin.push.audience.segment') }}</legend>
                <div class="segmented segmented-wrap" role="radiogroup" :aria-label="t('admin.push.audience.segment')">
                  <button v-for="s in m.segments" :key="s" type="button" role="radio"
                          :aria-checked="(audience.segment || 'all') === s ? 'true' : 'false'"
                          :class="{ 'is-active': (audience.segment || 'all') === s }"
                          @click="audience.segment = s === 'all' ? '' : s">{{ t('admin.push.segment.' + s) }}</button>
                </div>
                <small class="hint">{{ t('admin.push.audience.segment_hint') }}</small>
                <small v-if="errorFor('audience.segment')" class="field-error" role="alert">{{ errorFor('audience.segment') }}</small>
              </fieldset>

              <fieldset class="field">
                <legend>{{ t('admin.push.audience.plans') }}</legend>
                <div class="chips" v-if="plans.length">
                  <label v-for="p in plans" :key="p.id" class="chip"
                         :class="{ 'is-on': audience.plan_ids.indexOf(p.id) !== -1, 'is-dim': p.archived || !p.is_active }">
                    <input type="checkbox" :value="p.id" v-model="audience.plan_ids"> {{ planName(p) }}
                    <span class="mono">{{ p.code }}</span>
                    <span v-if="p.archived" class="badge badge-muted">{{ t('admin.push.audience.plan_archived') }}</span></label>
                </div>
                <small v-else class="hint">{{ t('admin.push.audience.no_plans') }}</small>
                <small class="hint">{{ t('admin.push.audience.plans_hint') }}</small>
                <small v-if="errorFor('audience.plan_ids')" class="field-error" role="alert">{{ errorFor('audience.plan_ids') }}</small>
              </fieldset>

              <div class="form-grid">
                <label class="field"><span>{{ t('admin.push.audience.subscription') }}</span>
                  <select v-model="audience.subscription" :aria-invalid="!!errorFor('audience.subscription')">
                    <option value="">{{ t('admin.push.audience.any') }}</option>
                    <option v-for="s in m.subscription" :key="s" :value="s">{{ t('admin.push.subscription.' + s) }}</option>
                  </select>
                  <small v-if="errorFor('audience.subscription')" class="field-error" role="alert">{{ errorFor('audience.subscription') }}</small></label>
                <label class="field"><span>{{ t('admin.push.audience.quota') }}</span>
                  <select v-model="audience.quota" :aria-invalid="!!errorFor('audience.quota')">
                    <option value="">{{ t('admin.push.audience.any') }}</option>
                    <option v-for="q in m.quota" :key="q" :value="q">{{ t('admin.push.quota.' + q) }}</option>
                  </select>
                  <small class="hint">{{ t('admin.push.audience.quota_hint') }}</small>
                  <small v-if="errorFor('audience.quota')" class="field-error" role="alert">{{ errorFor('audience.quota') }}</small></label>
              </div>

              <div class="form-grid">
                <fieldset class="field">
                  <legend>{{ t('admin.push.audience.platforms') }}</legend>
                  <div class="chips">
                    <label v-for="p in m.platforms" :key="p" class="chip" :class="{ 'is-on': audience.platforms.indexOf(p) !== -1 }">
                      <input type="checkbox" :value="p" v-model="audience.platforms"> {{ platformName(p) }}</label>
                  </div>
                  <small class="hint">{{ t('admin.push.audience.none_means_all') }}</small>
                  <small v-if="errorFor('audience.platforms')" class="field-error" role="alert">{{ errorFor('audience.platforms') }}</small>
                </fieldset>
                <fieldset class="field">
                  <legend>{{ t('admin.push.audience.languages') }}</legend>
                  <div class="chips">
                    <label v-for="l in m.languages" :key="l" class="chip" :class="{ 'is-on': audience.languages.indexOf(l) !== -1 }">
                      <input type="checkbox" :value="l" v-model="audience.languages"> {{ langName(l) }}</label>
                  </div>
                  <small class="hint">{{ t('admin.push.audience.languages_hint') }}</small>
                  <small v-if="errorFor('audience.languages')" class="field-error" role="alert">{{ errorFor('audience.languages') }}</small>
                </fieldset>
              </div>

              <label class="field" style="margin-bottom:0"><span>{{ t('admin.push.audience.people') }}</span>
                <textarea rows="3" v-model="audience.people" spellcheck="false" autocomplete="off"
                          :placeholder="t('admin.push.audience.people_placeholder')"
                          :aria-invalid="!!(errorFor('audience.user_ids') || errorFor('audience.emails')) || peopleCount > limits.recipients"></textarea>
                <small class="hint">{{ tf('admin.push.audience.people_count', { n: peopleCount, max: limits.recipients }) }}
                  · {{ t('admin.push.audience.people_hint') }}</small>
                <small v-if="errorFor('audience.user_ids')" class="field-error" role="alert">{{ errorFor('audience.user_ids') }}</small>
                <small v-if="errorFor('audience.emails')" class="field-error" role="alert">{{ errorFor('audience.emails') }}</small></label>
            </div>
          </div>
        </div>

        <div>
          <div class="card sticky">
            <div class="card-head"><h2>{{ t('admin.push.preview.title') }}</h2></div>
            <div class="card-body">
              <button type="button" class="btn btn-block" :disabled="previewing" @click="runPreview">
                {{ previewing ? t('admin.push.preview.counting') : t('admin.push.preview.run') }}</button>
              <p class="hint">{{ t('admin.push.preview.never_sends') }}</p>
              <div v-if="previewError" class="notice notice-danger" role="alert">{{ previewError }}</div>
              <template v-if="preview">
                <div v-if="previewStale" class="notice notice-warn" role="status">{{ t('admin.push.preview.stale') }}</div>
                <recipients-preview :preview="preview" :content="content" :meta="meta"/>
              </template>
            </div>
            <div class="card-foot">
              <div v-if="submitError" class="notice notice-danger" role="alert" style="width:100%; margin:0">{{ submitError }}</div>
              <button type="button" class="btn" :disabled="!!busy" @click="submit(false)">
                {{ busy === 'draft' ? t('admin.push.saving') : t('admin.push.save_draft') }}</button>
              <button type="button" class="btn btn-primary" :disabled="!!busy || !ready" @click="openConfirm(false)">{{ t('admin.push.send') }}…</button>
            </div>
          </div>
        </div>

        <send-confirm v-if="confirming" :content="content" :test-email="testing ? email : ''" :audience="confirmedAudience" :plans="plans" :meta="meta"
                      :busy="busy === 'send'" :blocked="!ready" @close="confirming = false" @confirm="submit(true)"/>
      </div>`
  };

  var CampaignDetail = {
    components: { SendConfirm: SendConfirm, Pager: Pager, CampaignForm: CampaignForm },
    props: {
      id: String, meta: { type: Object, default: null }, plans: { type: Array, default: function () { return []; } }
    },
    data: function () {
      return {
        data: null, loading: true, missing: false, error: "", deliveries: [], dTotal: 0, dPage: 1,
        dLimit: 20, confirming: false, copying: false, web: replyPushPolicy(basePath, boot.push_policy), busy: "", timer: null, updatedAt: "", tab: ""
      };
    },
    computed: {
      m: function () { return pushMeta(this.meta); },
      safeDraft: function () {
        var c = this.data;
        if (!c || c.category !== "marketing" || (c.data && c.data.conversation_id)) return false;
        if (!this.web.buttonAllowed(c.data?.button, c.link)) return false;
        if (c.link && !this.web.web(c.link) && !this.m.screens.some(function (screen) {
          return c.link === "aireply://" + screen;
        })) return false;
        return !!c.audience?.giveaway || !(this.web.giveaway(c.link) || c.data?.marketing_image);
      },
      canCopy: function () {
        // Never omit a recipient constraint the form cannot represent.
        var c = this.data;
        if (!c || c.category !== "marketing" || !c.audience) return false;
        var supported = ["segment", "subscription", "platforms", "languages", "quota", "plan_ids", "user_ids", "emails", "giveaway"];
        return Object.keys(c.audience).every(function (field) { return supported.includes(field); });
      },
      live: function () { return !this.copying && !!this.data && (this.data.status === "queued" || this.data.status === "processing"); },
      stats: function () { return (this.data && this.data.stats) || {}; },
      ready: function () {
        var s = this.meta && this.meta.status;
        return !s || !!(s.enabled && s.fcm);
      },
      summary: function () { return audienceSummary(this.data ? this.data.audience : {}, this.plans); },
      content: function () {
        var d = this.data;
        return {
          title: d.title || {}, body: d.body || {}, fallback_locale: d.fallback_locale, category: d.category,
          link: d.link, data: d.data, image: !!(d.data && d.data.marketing_image), button: d.data?.button
        };
      },
      segments: function () {
        var s = this.stats, total = s.total || 0;
        if (!total) return [];
        return [
          { cls: "seg-ok", n: s.provider_accepted, label: t("admin.push.delivery_status.provider_accepted") },
          { cls: "seg-pending", n: pendingOf(s), label: t("admin.push.stat.pending") },
          { cls: "seg-danger", n: s.provider_failed, label: t("admin.push.delivery_status.provider_failed") },
          { cls: "seg-warn", n: s.invalid_token, label: t("admin.push.delivery_status.invalid_token") },
          { cls: "seg-muted", n: (s.skipped || 0) + (s.cancelled || 0), label: t("admin.push.stat.not_sent") }
        ].filter(function (x) { return x.n > 0; }).map(function (x) {
          x.width = Math.max(1.5, x.n / total * 100);
          return x;
        });
      },
      segmentsLabel: function () {
        return this.segments.map(function (s) { return s.label + ": " + s.n; }).join(", ");
      }
    },
    mounted: function () {
      var self = this;
      this.load();
      // While the campaign is being sent the counters move: poll until it settles.
      this.timer = setInterval(function () { if (self.live && !document.hidden) self.load(true); }, 5000);
    },
    unmounted: function () { clearInterval(this.timer); },
    methods: Object.assign({}, helpers, {
      async load(quiet) {
        if (!quiet) this.loading = true;
        try {
          this.data = await api("/notifications/campaigns/" + encodeURIComponent(this.id));
          if (!this.tab) this.tab = this.data.fallback_locale || this.m.content_locales[0];
          this.error = "";
          await this.loadDeliveries();
          this.updatedAt = clock(new Date());
        } catch (e) {
          if (e.code === "NOT_FOUND") this.missing = true;
          else if (!this.data) this.error = errorText(e);
          else if (!quiet) toast("danger", errorText(e));
        }
        this.loading = false;
      },
      async loadDeliveries() {
        var data = await api("/notifications/deliveries" + toQuery({ campaign_id: this.id, page: this.dPage, limit: this.dLimit }));
        this.deliveries = data.deliveries || [];
        this.dTotal = data.total || 0;
      },
      async moveDeliveries(delta) {
        this.dPage = Math.max(1, this.dPage + delta);
        try { await this.loadDeliveries(); } catch (e) { toast("danger", errorText(e)); }
      },
      source: function (l) { return textSource(this.content, l, this.m.content_locales); },
      shown: function (l) {
        var source = this.source(l);
        return { title: source ? this.content.title[source] : "", body: source ? this.content.body[source] : "" };
      },
      language: function (l) {
        return (this.stats.by_language || {})[l] || { total: 0, pending: 0, provider_accepted: 0, failed: 0, skipped: 0, opened: 0 };
      },
      askSend: function () { if (!this.busy && this.safeDraft && this.ready) this.confirming = true; },
      async send() {
        if (this.busy || !this.confirming || !this.safeDraft || !this.ready) return;
        this.busy = "send";
        try {
          await api("/notifications/campaigns/" + encodeURIComponent(this.id) + "/send", { method: "POST", body: {} });
          toast("ok", t("admin.push.toast_queued"));
          await this.load(true);
        } catch (e) { toast("danger", errorText(e)); }
        this.confirming = false;
        this.busy = "";
      },
      async cancel() {
        if (this.busy || !window.confirm(t("admin.push.cancel_confirm"))) return;
        this.busy = "cancel";
        try {
          await api("/notifications/campaigns/" + encodeURIComponent(this.id) + "/cancel", { method: "POST", body: {} });
          toast("ok", t("admin.push.toast_cancelled"));
          await this.load(true);
        } catch (e) { toast("danger", errorText(e)); }
        this.busy = "";
      }
    }),
    template: `
      <div>
        <div class="toolbar">
          <a class="btn btn-sm" :href="appPath('/admin/notifications')" @click.prevent="go('/admin/notifications')">← {{ t('common.back') }}</a>
          <button v-if="canCopy && !copying" class="btn btn-sm" type="button" @click="copying=true">{{ t('admin.push.form.copy') }}</button>
          <span v-if="live" class="badge badge-brand" role="status"><span class="pulse"></span>{{ t('admin.push.auto_refresh') }}</span>
        </div>
        <campaign-form v-if="copying" :initial="data" :meta="meta" :plans="plans"/>
        <div v-else-if="missing" class="card"><div class="empty">{{ t('admin.error.not_found') }}</div></div>
        <div v-else-if="error && !data" class="notice notice-danger" role="alert">{{ error }}
          <button type="button" class="btn btn-sm" @click="load()">{{ t('common.refresh') }}</button></div>
        <div v-else-if="loading && !data" class="card"><div class="card-body"><div class="skeleton-row"></div></div></div>
        <template v-else-if="data">
          <div class="detail-grid">
            <div>
              <div class="card">
                <div class="card-head"><h2>{{ data.name }}</h2>
                  <div class="right"><span :class="'badge ' + campaignBadge(data.status)">{{ t('admin.push.campaign_status.' + data.status) }}</span></div></div>
                <div class="card-body">
                  <div class="tabs lang-tabs" role="tablist" :aria-label="t('admin.push.form.languages')">
                    <button v-for="l in m.content_locales" :key="l" type="button" role="tab" :aria-selected="tab === l ? 'true' : 'false'"
                            :class="{ 'is-active': tab === l }" @click="tab = l">
                      {{ langName(l) }}
                      <span v-if="source(l) === l" class="tab-mark tab-mark-ok">✓</span>
                      <span v-else-if="source(l)" class="tab-mark">→ {{ langName(source(l)) }}</span>
                    </button>
                  </div>
                  <div class="push-preview push-phone" role="tabpanel">
                    <div class="push-phone-head"><span class="push-app">Reply AI</span>
                      <span v-if="source(tab) && source(tab) !== tab" class="badge badge-warn">{{ tf('admin.push.lang.uses', { lang: langName(source(tab)) }) }}</span></div>
                    <b>{{ shown(tab).title }}</b><p>{{ shown(tab).body }}</p>
                  </div>
                  <dl class="kv">
                    <dt>{{ t('admin.push.form.fallback') }}</dt><dd>{{ langName(data.fallback_locale) }}</dd>
                    <dt>{{ t('admin.push.form.category') }}</dt><dd>{{ t('admin.push.category.' + data.category) }}</dd>
                    <dt>{{ t('admin.push.form.link') }}</dt><dd class="mono"><a v-if="web.web(data.link)" class="link" :href="data.link" target="_blank" rel="noopener noreferrer">{{ data.link }}</a>
                      <span v-else>{{ data.link || t('admin.push.link.none') }}</span></dd>
                    <template v-if="content.button"><dt>{{ t('admin.push.button.label') }}</dt><dd>{{ buttonName(content.button) }}</dd></template>
                    <dt>{{ t('admin.push.form.data') }}</dt>
                    <dd><ul class="meta-list" v-if="pairs(data.data).length"><li v-for="p in pairs(data.data)" :key="p.key">
                      <span class="k">{{ p.key }}:</span> <span class="v">{{ p.value }}</span></li></ul><span v-else>—</span></dd>
                    <dt>{{ t('admin.push.form.audience') }}</dt>
                    <dd><ul class="plain-list"><li v-for="line in summary" :key="line">{{ line }}</li></ul></dd>
                  </dl>
                </div>
              </div>

              <div class="card">
                <div class="card-head"><h2>{{ t('admin.push.stats.title') }}</h2>
                  <div class="right muted small" v-if="updatedAt">{{ tf('admin.push.updated_at', { time: updatedAt }) }}</div></div>
                <div class="card-body">
                  <div class="stat-grid">
                    <div class="stat stat-ok"><div class="label">{{ t('admin.push.delivery_status.provider_accepted') }}</div>
                      <div class="value">{{ nf(stats.provider_accepted) }}</div></div>
                    <div class="stat stat-brand"><div class="label">{{ t('admin.push.stat.pending') }}</div>
                      <div class="value">{{ nf(pendingOf(stats)) }}</div>
                      <div class="sub">{{ nf(stats.queued) }} · {{ nf(stats.sending) }} · {{ nf(stats.retrying) }}</div></div>
                    <div class="stat stat-danger"><div class="label">{{ t('admin.push.delivery_status.provider_failed') }}</div>
                      <div class="value">{{ nf(stats.provider_failed) }}</div></div>
                    <div class="stat stat-warn"><div class="label">{{ t('admin.push.delivery_status.invalid_token') }}</div>
                      <div class="value">{{ nf(stats.invalid_token) }}</div></div>
                    <div class="stat"><div class="label">{{ t('admin.push.delivery_status.skipped') }}</div>
                      <div class="value">{{ nf(stats.skipped) }}</div></div>
                    <div class="stat"><div class="label">{{ t('admin.push.delivery_status.cancelled') }}</div>
                      <div class="value">{{ nf(stats.cancelled) }}</div></div>
                    <div class="stat stat-brand"><div class="label">{{ t('admin.push.stat.opened') }}</div>
                      <div class="value">{{ nf(stats.opened) }}</div><div class="sub">{{ t('admin.push.stat.opened_hint') }}</div></div>
                    <div class="stat stat-brand"><div class="label">{{ t('admin.push.stat.read') }}</div>
                      <div class="value">{{ stats.read == null ? '—' : nf(stats.read) }}</div><div class="sub">{{ t('admin.push.stat.read_hint') }}</div></div>
                    <div class="stat"><div class="label">{{ t('admin.push.stat.total') }}</div>
                      <div class="value">{{ nf(stats.total) }}</div>
                      <div class="sub">Android {{ nf(stats.android) }} · iOS {{ nf(stats.ios) }}</div></div>
                  </div>
                  <div class="stacked" v-if="segments.length" role="img" :aria-label="segmentsLabel">
                    <span v-for="s in segments" :key="s.cls" :class="s.cls" :style="{ width: s.width + '%' }" :title="s.label + ': ' + s.n"></span>
                  </div>
                  <p class="hint">{{ t('admin.push.stats.note') }}</p>
                  <h3 class="subhead">{{ t('admin.push.stats.by_language') }}</h3>
                  <div class="table-wrap">
                    <table class="mini-table">
                      <thead><tr><th>{{ t('common.language') }}</th><th>{{ t('admin.push.stat.total') }}</th>
                        <th>{{ t('admin.push.stat.accepted') }}</th><th>{{ t('admin.push.stat.pending') }}</th>
                        <th>{{ t('admin.push.stat.failed') }}</th><th>{{ t('admin.push.delivery_status.skipped') }}</th>
                        <th>{{ t('admin.push.stat.opened') }}</th></tr></thead>
                      <tbody>
                        <tr v-for="l in m.languages" :key="l" :class="{ 'is-zero': !language(l).total }">
                          <td><b>{{ langName(l) }}</b>
                            <span v-if="source(l) && source(l) !== l" class="muted small"> → {{ langName(source(l)) }}</span></td>
                          <td>{{ nf(language(l).total) }}</td>
                          <td>{{ nf(language(l).provider_accepted) }}</td>
                          <td>{{ nf(language(l).pending) }}</td>
                          <td>{{ nf(language(l).failed) }}</td>
                          <td>{{ nf(language(l).skipped) }}</td>
                          <td>{{ nf(language(l).opened) }}</td>
                        </tr>
                      </tbody>
                    </table>
                  </div>
                </div>
              </div>

              <div class="card">
                <div class="card-head"><h2>{{ t('admin.push.errors.title') }}</h2></div>
                <div class="table-wrap">
                  <table>
                    <thead><tr><th>{{ t('admin.push.errors.code') }}</th><th>{{ t('admin.push.errors.count') }}</th></tr></thead>
                    <tbody>
                      <tr v-for="e in (data.errors || [])" :key="e.code"><td class="mono">{{ e.code }}</td><td>{{ nf(e.count) }}</td></tr>
                      <tr v-if="!(data.errors || []).length"><td colspan="2" class="empty">{{ t('admin.push.errors.none') }}</td></tr>
                    </tbody>
                  </table>
                </div>
              </div>

              <div class="card">
                <div class="card-head"><h2>{{ t('admin.push.tab.deliveries') }}</h2>
                  <div class="right"><a class="btn btn-sm" :href="appPath('/admin/notifications/deliveries?campaign_id=' + id)"
                    @click.prevent="go('/admin/notifications/deliveries?campaign_id=' + id)">{{ t('admin.push.all_deliveries') }}</a></div></div>
                <div class="table-wrap">
                  <table>
                    <thead><tr><th>{{ t('admin.push.device.device') }}</th><th>{{ t('common.language') }}</th>
                      <th>{{ t('admin.push.delivery.user') }}</th><th>{{ t('admin.users.col_status') }}</th>
                      <th>{{ t('admin.push.delivery.error') }}</th><th>{{ t('admin.push.delivery.sent') }}</th>
                      <th>{{ t('admin.push.delivery.opened') }}</th></tr></thead>
                    <tbody>
                      <tr v-for="d in deliveries" :key="d.id">
                        <td class="nowrap">{{ target(d) }}
                          <div class="mono" v-if="d.platform">{{ platformName(d.platform) }} {{ d.app_version }} · {{ d.push || '—' }}</div></td>
                        <td>{{ langName(d.locale) }}</td>
                        <td><a v-if="d.user_id" class="link mono" :href="userLink(d.user_id)" @click.prevent="go(userLink(d.user_id))">{{ shortID(d.user_id) }}</a>
                          <span v-else class="muted">—</span></td>
                        <td class="nowrap"><span :class="'badge ' + deliveryBadge(d.status)">{{ t('admin.push.delivery_status.' + d.status) }}</span>
                          <div class="muted small">{{ t('admin.push.delivery.attempts') }}: {{ d.attempts }}</div></td>
                        <td class="mono">{{ d.error_code || '—' }}<div class="muted small" v-if="d.error_detail">{{ d.error_detail }}</div></td>
                        <td class="mono nowrap">{{ d.sent_at || d.failed_at || '—' }}</td>
                        <td class="mono nowrap">{{ d.opened_at || '—' }}</td>
                      </tr>
                      <tr v-if="!deliveries.length"><td colspan="7" class="empty">{{ t('admin.push.no_deliveries') }}</td></tr>
                    </tbody>
                  </table>
                </div>
                <pager v-if="dTotal > dLimit" :page="dPage" :limit="dLimit" :total="dTotal" @move="moveDeliveries"/>
              </div>
            </div>

            <div>
              <div class="card">
                <div class="card-head"><h2>{{ t('admin.push.timeline') }}</h2></div>
                <div class="card-body">
                  <dl class="kv kv-tight">
                    <dt>{{ t('admin.push.col.created') }}</dt><dd><span class="mono">{{ data.created_at }}</span><div class="muted small">{{ adminName(data.created_by, data.created_by_email) }}</div></dd>
                    <dt>{{ t('admin.push.time.queued') }}</dt><dd class="mono">{{ data.queued_at || '—' }}</dd>
                    <dt>{{ t('admin.push.time.snapshot') }}</dt><dd class="mono">{{ data.recipient_snapshot_at || '—' }}</dd>
                    <dt>{{ t('admin.push.time.started') }}</dt><dd class="mono">{{ data.started_at || '—' }}</dd>
                    <dt>{{ t('admin.push.time.completed') }}</dt><dd class="mono">{{ data.completed_at || '—' }}</dd>
                    <dt>{{ t('admin.push.time.cancelled') }}</dt><dd class="mono">{{ data.cancelled_at || '—' }}</dd>
                    <dt>{{ t('admin.push.col.recipients') }}</dt>
                    <dd><template v-if="data.recipient_snapshot_at || data.started_at">{{ nf(data.recipient_count) }} / {{ nf(data.device_count) }}</template><span v-else>—</span></dd>
                  </dl>
                  <p class="hint">{{ t('admin.push.col.recipients_hint') }}</p>
                </div>
                <div class="card-foot" v-if="['draft', 'scheduled', 'queued', 'processing'].indexOf(data.status) !== -1">
                  <p v-if="data.status === 'draft' && !safeDraft" class="notice notice-warn">{{ t('admin.push.form.legacy') }}</p>
                  <button v-if="data.status === 'draft' && safeDraft" type="button" class="btn btn-primary" :disabled="!!busy || !ready" @click="askSend">
                    {{ t('admin.push.send') }}…</button>
                  <button type="button" class="btn btn-danger" :disabled="!!busy" @click="cancel">
                    {{ busy === 'cancel' ? t('admin.push.cancelling') : t('admin.push.cancel') }}</button>
                </div>
              </div>
            </div>
          </div>
          <send-confirm v-if="confirming" :content="content" :audience="data.audience || {}" :plans="plans" :meta="meta"
                        :busy="busy === 'send'" :blocked="!ready" @close="confirming = false" @confirm="send"/>
        </template>
      </div>`
  };

  var DeliveryList = {
    mixins: [listView({ endpoint: "/notifications/deliveries", rowsKey: "deliveries", limit: 50,
      defaults: { campaign_id: "", user_id: "", status: "", platform: "", channel: "", type: "", source: "", locale: "" } })],
    props: { meta: { type: Object, default: null } },
    data: function () { return { campaigns: [], statuses: DELIVERY_STATUSES, sources: ["campaign", "automatic"] }; },
    mounted: async function () {
      try { this.campaigns = (await api("/notifications/campaigns?limit=100")).campaigns || []; }
      catch (e) { this.campaigns = []; }
    },
    computed: {
      m: function () { return pushMeta(this.meta); },
      types: function () { return ["campaign"].concat(this.m.types); },
      campaignOptions: function () {
        var current = this.filters.campaign_id;
        var list = this.campaigns.map(function (c) { return { id: c.id, name: c.name }; });
        if (current && !list.some(function (c) { return c.id === current; })) list.unshift({ id: current, name: shortID(current) });
        return list;
      }
    },
    methods: Object.assign({}, helpers),
    template: `
      <div class="card">
        <div class="card-head"><h2>{{ t('admin.push.tab.deliveries') }}</h2></div>
        <form class="filter-grid" @submit.prevent="search">
          <label><span>{{ t('admin.push.col.campaign') }}</span>
            <select v-model="filters.campaign_id" @change="search">
              <option value="">{{ t('common.all') }}</option>
              <option v-for="c in campaignOptions" :key="c.id" :value="c.id">{{ c.name }}</option>
            </select></label>
          <label><span>{{ t('admin.push.filter.user_id') }}</span>
            <input type="text" v-model.trim="filters.user_id" spellcheck="false" placeholder="UUID"></label>
          <label><span>{{ t('admin.users.col_status') }}</span>
            <select v-model="filters.status" @change="search">
              <option value="">{{ t('common.all') }}</option>
              <option v-for="s in statuses" :key="s" :value="s">{{ t('admin.push.delivery_status.' + s) }}</option>
            </select></label>
          <label><span>{{ t('admin.users.col_platform') }}</span>
            <select v-model="filters.platform" @change="search">
              <option value="">{{ t('common.all') }}</option>
              <option v-for="p in m.platforms" :key="p" :value="p">{{ platformName(p) }}</option>
            </select></label>
          <label><span>{{ t('admin.push.delivery.channel') }}</span>
            <select v-model="filters.channel" @change="search">
              <option value="">{{ t('common.all') }}</option>
              <option v-for="c in m.channels" :key="c" :value="c">{{ t('admin.push.channel.' + c) }}</option>
            </select></label>
          <label><span>{{ t('admin.push.delivery.source') }}</span>
            <select v-model="filters.source" @change="search">
              <option value="">{{ t('common.all') }}</option>
              <option v-for="s in sources" :key="s" :value="s">{{ t('admin.push.source.' + s) }}</option>
            </select></label>
          <label><span>{{ t('admin.push.delivery.type') }}</span>
            <select v-model="filters.type" @change="search">
              <option value="">{{ t('common.all') }}</option>
              <option v-for="k in types" :key="k" :value="k">{{ t('admin.push.type.' + k) }}</option>
            </select></label>
          <label><span>{{ t('common.language') }}</span>
            <select v-model="filters.locale" @change="search">
              <option value="">{{ t('common.all') }}</option>
              <option v-for="l in m.languages" :key="l" :value="l">{{ langName(l) }}</option>
            </select></label>
          <div class="filter-actions">
            <button type="submit" class="btn btn-sm btn-primary">{{ t('common.search') }}</button>
            <button type="button" class="btn btn-sm" @click="reset">{{ t('common.reset') }}</button>
          </div>
        </form>
        <div class="table-wrap">
          <table>
            <thead><tr><th>{{ t('admin.push.delivery.created') }}</th><th>{{ t('admin.push.delivery.notification') }}</th>
              <th>{{ t('common.language') }}</th><th>{{ t('admin.push.delivery.channel') }}</th>
              <th>{{ t('admin.push.delivery.user') }}</th><th>{{ t('admin.users.col_status') }}</th>
              <th>{{ t('admin.push.delivery.error') }}</th><th>{{ t('admin.push.delivery.sent') }}</th>
              <th>{{ t('admin.push.delivery.opened') }}</th></tr></thead>
            <tbody>
              <tr v-if="loading" v-for="n in 5" :key="'s' + n"><td colspan="9"><div class="skeleton-row"></div></td></tr>
              <tr v-else v-for="d in rows" :key="d.id">
                <td class="mono nowrap">{{ d.created_at }}</td>
                <td class="cell-wide"><a v-if="d.campaign_id" class="link" :href="appPath('/admin/notifications/campaigns/' + d.campaign_id)"
                       @click.prevent="go('/admin/notifications/campaigns/' + d.campaign_id)">{{ d.campaign_name || d.title }}</a>
                  <span v-else>{{ d.title }}</span>
                  <div class="muted small">{{ t('admin.push.category.' + d.category) }} · {{ t('admin.push.type.' + d.type) }}</div></td>
                <td>{{ langName(d.locale) }}</td>
                <td class="nowrap"><span class="badge badge-muted">{{ t('admin.push.channel.' + d.channel) }}</span>
                  <div class="small" v-if="d.channel !== 'email'">{{ target(d) }}</div>
                  <div class="mono" v-if="d.platform">{{ platformName(d.platform) }} {{ d.app_version }} · {{ d.push || '—' }}</div></td>
                <td><a v-if="d.user_id" class="link mono" :href="userLink(d.user_id)" @click.prevent="go(userLink(d.user_id))">{{ shortID(d.user_id) }}</a>
                  <span v-else class="muted">—</span></td>
                <td class="nowrap"><span :class="'badge ' + deliveryBadge(d.status)">{{ t('admin.push.delivery_status.' + d.status) }}</span>
                  <div class="muted small">{{ t('admin.push.delivery.attempts') }}: {{ d.attempts }}</div></td>
                <td class="mono">{{ d.error_code || '—' }}<div class="muted small" v-if="d.error_detail">{{ d.error_detail }}</div></td>
                <td class="mono nowrap">{{ d.sent_at || d.failed_at || '—' }}</td>
                <td class="mono nowrap">{{ d.opened_at || '—' }}</td>
              </tr>
              <tr v-if="!loading && !rows.length"><td colspan="9" class="empty">
                <span v-if="error" class="load-error" role="alert">{{ error }}
                  <button type="button" class="btn btn-sm" @click="load">{{ t('common.refresh') }}</button></span>
                <span v-else>{{ t('common.empty') }}</span></td></tr>
            </tbody>
          </table>
        </div>
        <pager :page="page" :limit="limit" :total="total" @move="move"/>
      </div>`
  };

  var DeviceList = {
    mixins: [listView({ endpoint: "/notifications/devices", rowsKey: "devices", limit: 50,
      defaults: { q: "", user_id: "", platform: "", push_status: "", auth: "", app_version: "" } })],
    data: function () { return { statuses: PUSH_STATUSES }; },
    methods: Object.assign({}, helpers),
    template: `
      <div class="card">
        <div class="card-head"><h2>{{ t('admin.push.tab.devices') }}</h2></div>
        <form class="filter-grid" @submit.prevent="search">
          <label><span>{{ t('common.search') }}</span>
            <input type="text" v-model.trim="filters.q" spellcheck="false" :placeholder="t('admin.push.filter.device_search')"></label>
          <label><span>{{ t('admin.push.filter.user_id') }}</span>
            <input type="text" v-model.trim="filters.user_id" spellcheck="false" placeholder="UUID"></label>
          <label><span>{{ t('admin.users.col_platform') }}</span>
            <select v-model="filters.platform" @change="search">
              <option value="">{{ t('common.all') }}</option><option value="android">Android</option><option value="ios">iOS</option>
            </select></label>
          <label><span>{{ t('admin.push.device.push') }}</span>
            <select v-model="filters.push_status" @change="search">
              <option value="">{{ t('common.all') }}</option>
              <option v-for="s in statuses" :key="s" :value="s">{{ t('admin.push.push_status.' + s) }}</option>
            </select></label>
          <label><span>{{ t('admin.push.device.account') }}</span>
            <select v-model="filters.auth" @change="search">
              <option value="">{{ t('common.all') }}</option>
              <option value="authenticated">{{ t('admin.push.device.attached') }}</option>
              <option value="anonymous">{{ t('admin.push.device.anonymous') }}</option>
            </select></label>
          <label><span>{{ t('admin.push.device.app_version') }}</span>
            <input type="text" v-model.trim="filters.app_version" placeholder="1.3.2"></label>
          <div class="filter-actions">
            <button type="submit" class="btn btn-sm btn-primary">{{ t('common.search') }}</button>
            <button type="button" class="btn btn-sm" @click="reset">{{ t('common.reset') }}</button>
          </div>
        </form>
        <div class="table-wrap">
          <table>
            <thead><tr><th>{{ t('admin.push.device.device') }}</th><th>{{ t('admin.push.device.os') }}</th>
              <th>{{ t('admin.push.device.app') }}</th><th>{{ t('common.language') }}</th>
              <th>{{ t('admin.push.device.permission') }}</th><th>{{ t('admin.push.device.switch') }}</th>
              <th>{{ t('admin.push.device.push') }}</th><th>{{ t('admin.push.device.token') }}</th>
              <th>{{ t('admin.push.device.first_seen') }}</th><th>{{ t('admin.push.device.last_seen') }}</th>
              <th>{{ t('admin.push.delivery.user') }}</th></tr></thead>
            <tbody>
              <tr v-if="loading" v-for="n in 5" :key="'s' + n"><td colspan="11"><div class="skeleton-row"></div></td></tr>
              <tr v-else v-for="d in rows" :key="d.id">
                <td><b>{{ d.device || '—' }}</b><div class="mono">{{ [d.device_model, d.installation_id].filter(Boolean).join(' · ') }}</div></td>
                <td>{{ platformName(d.platform) }}<div class="mono">{{ d.os || '—' }}</div></td>
                <td class="mono nowrap">{{ d.app_version || '—' }} ({{ d.app_build || '—' }})</td>
                <td>{{ d.locale ? langName(d.locale) : '—' }}</td>
                <td><span :class="'badge ' + permissionBadge(d.push.permission)">{{ t('admin.push.permission.' + d.push.permission) }}</span></td>
                <td><span :class="'badge ' + (d.push.enabled ? 'badge-ok' : 'badge-muted')">
                  {{ d.push.enabled ? t('admin.push.status.on') : t('admin.push.status.off') }}</span></td>
                <td><span :class="'badge ' + pushBadge(d.push.status)">{{ t('admin.push.push_status.' + d.push.status) }}</span>
                  <div class="mono" v-if="d.push.reason">{{ d.push.reason }}</div></td>
                <td class="mono">{{ d.push.token || '—' }}</td>
                <td class="mono nowrap">{{ d.first_seen }}</td>
                <td class="mono nowrap">{{ d.last_seen }}</td>
                <td><a v-if="d.user_id" class="link" :href="userLink(d.user_id)" @click.prevent="go(userLink(d.user_id))">{{ d.user || shortID(d.user_id) }}</a>
                  <span v-else class="muted">{{ t('admin.push.device.anonymous') }}</span></td>
              </tr>
              <tr v-if="!loading && !rows.length"><td colspan="11" class="empty">
                <span v-if="error" class="load-error" role="alert">{{ error }}
                  <button type="button" class="btn btn-sm" @click="load">{{ t('common.refresh') }}</button></span>
                <span v-else>{{ t('common.empty') }}</span></td></tr>
            </tbody>
          </table>
        </div>
        <p class="hint card-note">{{ t('admin.push.device.token_hint') }}</p>
        <pager :page="page" :limit="limit" :total="total" @move="move"/>
      </div>`
  };

  // Notifications — бөлім: ішкі мәзір, жіберу күйі және ішкі беттер.
  var Notifications = {
    components: {
      CampaignList: CampaignList, CampaignForm: CampaignForm, CampaignDetail: CampaignDetail,
      DeliveryList: DeliveryList, DeviceList: DeviceList
    },
    props: { route: { type: Object, required: true }, seq: { type: Number, default: 0 } },
    data: function () { return { meta: null, plans: [], loaded: false }; },
    mounted: async function () {
      var results = await Promise.allSettled([api("/notifications"), api("/plans")]);
      if (results[0].status === "fulfilled") this.meta = results[0].value;
      else toast("danger", errorText(results[0].reason));
      if (results[1].status === "fulfilled") this.plans = results[1].value.plans || [];
      this.loaded = true;
    },
    computed: {
      status: function () { return (this.meta && this.meta.status) || null; },
      // banner — push жіберу мүмкін емес кезде (сервер бәрібір PUSH_DISABLED қайтарады).
      banner: function () {
        var s = this.status;
        if (!s) return "";
        if (!s.enabled) return t("admin.push.banner.disabled");
        if (!s.fcm) return t("admin.push.banner.no_fcm");
        return "";
      },
      notes: function () {
        var s = this.status, out = [];
        if (!s) return out;
        // Only when this instance has work it would do: without FCM the banner already says why.
        if (!s.worker && ((s.enabled && s.fcm) || s.email)) out.push(t("admin.push.banner.no_worker"));
        if (!s.email) out.push(t("admin.push.banner.no_email"));
        return out;
      },
      tabs: function () {
        return [
          { key: "campaigns", path: "/admin/notifications", label: t("admin.push.tab.campaigns") },
          { key: "create", path: "/admin/notifications/new", label: t("admin.push.tab.create") },
          { key: "deliveries", path: "/admin/notifications/deliveries", label: t("admin.push.tab.deliveries") },
          { key: "devices", path: "/admin/notifications/devices", label: t("admin.push.tab.devices") }
        ];
      },
      activeTab: function () { return this.route.tab === "campaign" ? "campaigns" : this.route.tab; }
    },
    methods: Object.assign({}, helpers),
    template: `
      <div>
        <div class="subnav-bar">
          <nav class="subnav" :aria-label="t('admin.nav.notifications')">
            <a v-for="item in tabs" :key="item.key" :href="appPath(item.path)" :class="{ 'is-active': activeTab === item.key }"
               :aria-current="activeTab === item.key ? 'page' : null" @click.prevent="go(item.path)">{{ item.label }}</a>
          </nav>
          <div v-if="status" class="push-status" :aria-label="t('admin.push.status.title')">
            <span :class="'badge ' + (status.enabled && status.fcm ? 'badge-ok' : 'badge-muted')">
              {{ t('admin.push.status.push') }}: {{ status.enabled && status.fcm ? t('admin.push.status.configured') : t('admin.push.status.off') }}</span>
            <span :class="'badge ' + (status.email ? 'badge-ok' : 'badge-muted')">
              {{ t('admin.push.status.email') }}: {{ status.email ? t('admin.push.status.on') : t('admin.push.status.off') }}</span>
          </div>
        </div>
        <div v-if="banner" class="notice notice-warn push-banner" role="status">
          <b>{{ banner }}</b>
          <div class="push-status">
            <span :class="'badge ' + (status.enabled ? 'badge-ok' : 'badge-muted')">{{ t('admin.push.status.sending') }}:
              {{ status.enabled ? t('admin.push.status.on') : t('admin.push.status.off') }}</span>
            <span :class="'badge ' + (status.fcm ? 'badge-ok' : 'badge-muted')">FCM (Android + iOS):
              {{ status.fcm ? t('admin.push.status.configured') : t('admin.push.status.not_configured') }}</span>
          </div>
        </div>
        <div v-for="note in notes" :key="note" class="notice notice-info" role="status">{{ note }}</div>

        <div v-if="!loaded" class="card"><div class="card-body"><div class="skeleton-row"></div></div></div>
        <campaign-form v-else-if="route.tab === 'create'" :meta="meta" :plans="plans" :key="'create' + seq"/>
        <campaign-detail v-else-if="route.tab === 'campaign'" :id="route.id" :meta="meta" :plans="plans" :key="'campaign' + route.id + seq"/>
        <delivery-list v-else-if="route.tab === 'deliveries'" :meta="meta" :key="'deliveries' + seq"/>
        <device-list v-else-if="route.tab === 'devices'" :key="'devices' + seq"/>
        <campaign-list v-else :meta="meta" :key="'campaigns' + seq"/>
      </div>`
  };

  /* -------------------------------------------------------- diagnostics */
  // Пернетақта мен рұқсаттар диагностикасы: тек күйлер мен уақыт, буфер мазмұны ешқашан.
  var DIAGNOSTIC_STATUSES = ["unknown", "not_verified", "verified_enabled", "observed_denied", "user_reported_disabled", "unsupported"];
  var DIAGNOSTIC_FILTERS = ["", "setup_incomplete", "keyboard_not_verified", "paste_problems", "full_access_disabled",
    "notifications_disabled", "unknown"];
  var REMINDER_TYPES = ["onboarding_incomplete", "keyboard_setup_incomplete", "clipboard_help", "account_info"];

  // diagBadge — расталған сәтсіздік қызыл, «белгісіз» бөлек сұр (ол дәлел емес).
  function diagBadge(v) {
    if (v === "verified_enabled" || v === "completed") return "badge-ok";
    if (v === "observed_denied" || v === "user_reported_disabled") return "badge-danger";
    if (v === "not_verified" || v === "not_started" || v === "in_progress") return "badge-warn";
    return "badge-muted";
  }
  function diagLabel(field, v) {
    if (!v) return "—";
    return field === "onboarding_status" ? t("admin.diag.onboarding." + v) : t("admin.diag.status." + v);
  }
  // sendReminder — еске салу науқаны (Idempotency-Key бір әрекетке бір).
  async function sendReminder(type, audience, key) {
    return api("/notifications/reminders", { method: "POST", body: { type: type, audience: audience },
      headers: { "Idempotency-Key": key } });
  }

  var DiagnosticsPage = {
    mixins: [listView({ endpoint: "/diagnostics", rowsKey: "rows", limit: 50, defaults: { filter: "", platform: "", q: "" } })],
    data: function () {
      return { counts: {}, chips: DIAGNOSTIC_FILTERS, types: REMINDER_TYPES, reminderType: "keyboard_setup_incomplete",
        sending: false, idemKey: uuid() };
    },
    methods: Object.assign({}, helpers, {
      diagBadge: diagBadge, diagLabel: diagLabel, uuid: uuid,
      async load() {
        this.loading = true;
        this.error = "";
        try {
          var data = await api("/diagnostics" + toQuery(Object.assign({}, this.filters, { page: this.page, limit: this.limit })));
          this.rows = data.rows || [];
          this.total = data.total || 0;
          this.counts = data.counts || {};
        } catch (e) {
          this.rows = [];
          this.total = 0;
          this.error = errorText(e);
        }
        this.loading = false;
      },
      pick(f) { this.filters.filter = f; this.idemKey = uuid(); this.search(); },
      async remind() {
        var audience = { diagnostics: this.filters.filter };
        if (this.filters.platform) audience.platforms = [this.filters.platform];
        var ask = tf("admin.diag.reminder_confirm", { type: t("admin.push.type." + this.reminderType), n: nf(this.total) });
        if (!window.confirm(ask)) return;
        this.sending = true;
        try {
          var campaign = await sendReminder(this.reminderType, audience, this.idemKey);
          toast("ok", t("admin.diag.reminder_sent"));
          navigate("/admin/notifications/campaigns/" + campaign.id);
        } catch (e) {
          toast("danger", errorText(e));
        } finally {
          this.sending = false;
        }
      }
    }),
    template: `
      <div class="card">
        <div class="card-head"><h2>{{ t('admin.diag.title') }}</h2></div>
        <div class="card-body">
          <p class="muted" style="margin-top:0">{{ t('admin.diag.hint') }}</p>
          <div class="chips">
            <button type="button" v-for="f in chips" :key="f" :class="'chip' + (filters.filter === f ? ' is-on' : '')"
                    @click="pick(f)">{{ t('admin.diag.filter.' + (f || 'all')) }}
              <span class="badge badge-muted">{{ nf(counts[f || 'all'] || 0) }}</span></button>
          </div>
        </div>
        <form class="filter-grid" @submit.prevent="search">
          <label><span>{{ t('admin.users.col_platform') }}</span>
            <select v-model="filters.platform" @change="search">
              <option value="">{{ t('common.all') }}</option>
              <option value="ios">iOS</option><option value="android">Android</option>
            </select></label>
          <label><span>{{ t('common.search') }}</span>
            <input type="text" v-model.trim="filters.q" spellcheck="false" :placeholder="t('admin.diag.search_hint')"></label>
          <div class="filter-actions">
            <button type="submit" class="btn btn-sm btn-primary">{{ t('common.search') }}</button>
            <button type="button" class="btn btn-sm" @click="reset">{{ t('common.reset') }}</button>
          </div>
        </form>
        <div class="card-body" v-if="filters.filter && filters.filter !== 'unknown' && filters.filter !== 'notifications_disabled'">
          <div class="form-grid">
            <label class="field"><span>{{ t('admin.diag.reminder_type') }}</span>
              <select v-model="reminderType" @change="idemKey = uuid()">
                <option v-for="k in types" :key="k" :value="k">{{ t('admin.push.type.' + k) }}</option>
              </select></label>
          </div>
          <button type="button" class="btn btn-primary" :disabled="sending || !total" @click="remind">{{ t('admin.diag.reminder') }}</button>
          <p class="hint">{{ t('admin.diag.reminder_hint') }}</p>
        </div>
        <div class="table-wrap">
          <table>
            <thead><tr><th>{{ t('admin.diag.col.device') }}</th><th>{{ t('admin.push.delivery.user') }}</th>
              <th>{{ t('admin.diag.col.keyboard') }}</th><th>{{ t('admin.diag.col.full_access') }}</th>
              <th>{{ t('admin.diag.col.clipboard') }}</th><th>{{ t('admin.diag.col.onboarding') }}</th>
              <th>{{ t('admin.diag.col.notifications') }}</th><th>{{ t('admin.diag.col.reported') }}</th></tr></thead>
            <tbody>
              <tr v-if="loading" v-for="n in 5" :key="'s' + n"><td colspan="8"><div class="skeleton-row"></div></td></tr>
              <tr v-else v-for="r in rows" :key="r.id">
                <td>{{ r.device || platformName(r.platform) }}
                  <div class="mono small">{{ platformName(r.platform) }} {{ r.app_version }} · {{ r.installation_id }}</div></td>
                <td><a v-if="r.user_id" class="link" :href="userLink(r.user_id)" @click.prevent="go(userLink(r.user_id))">{{ r.user }}</a>
                  <span v-else class="muted">{{ t('admin.diag.anonymous') }}</span></td>
                <td><span :class="'badge ' + diagBadge(r.diagnostics.keyboard_setup_status)">{{ diagLabel('keyboard_setup_status', r.diagnostics.keyboard_setup_status) }}</span>
                  <div class="muted small">{{ t('admin.diag.col.selected') }}: {{ diagLabel('keyboard_selected_status', r.diagnostics.keyboard_selected_status) }}</div>
                  <div class="muted small" v-if="r.diagnostics.last_keyboard_check_at">{{ t('admin.diag.col.last_check') }}: {{ r.diagnostics.last_keyboard_check_at }}</div></td>
                <td><span :class="'badge ' + diagBadge(r.diagnostics.full_access_status)">{{ diagLabel('full_access_status', r.diagnostics.full_access_status) }}</span></td>
                <td><span :class="'badge ' + diagBadge(r.diagnostics.clipboard_status)">{{ diagLabel('clipboard_status', r.diagnostics.clipboard_status) }}</span>
                  <div class="muted small" v-if="r.diagnostics.last_successful_paste_at">{{ t('admin.diag.col.last_paste') }}: {{ r.diagnostics.last_successful_paste_at }}</div></td>
                <td><span :class="'badge ' + diagBadge(r.diagnostics.onboarding_status)">{{ diagLabel('onboarding_status', r.diagnostics.onboarding_status) }}</span></td>
                <td><span :class="'badge ' + diagBadge(r.diagnostics.notification_authorization_status)">{{ diagLabel('notification_authorization_status', r.diagnostics.notification_authorization_status) }}</span></td>
                <td class="mono nowrap">{{ r.diagnostics.reported_at }}
                  <div class="small">{{ t('admin.diag.source.' + (r.diagnostics.status_source || 'unknown')) }}</div>
                  <span v-if="r.diagnostics.stale" class="badge badge-muted">{{ t('admin.diag.stale') }}</span></td>
              </tr>
              <tr v-if="!loading && !rows.length"><td colspan="8" class="empty">
                <span v-if="error" class="load-error" role="alert">{{ error }}
                  <button type="button" class="btn btn-sm" @click="load">{{ t('common.refresh') }}</button></span>
                <span v-else>{{ t('common.empty') }}</span></td></tr>
            </tbody>
          </table>
        </div>
        <pager :page="page" :limit="limit" :total="total" @move="move"/>
      </div>`
  };

  // UserDiagnostics — қолданушы бетіндегі «Пернетақта мен рұқсаттар» карточкасы.
  var UserDiagnostics = {
    props: { id: String, active: Boolean },
    data: function () {
      return { data: null, types: REMINDER_TYPES, reminderType: "keyboard_setup_incomplete", sending: false, idemKey: uuid() };
    },
    mounted: function () { this.load(); },
    methods: Object.assign({}, helpers, {
      diagBadge: diagBadge, diagLabel: diagLabel, uuid: uuid,
      async load() {
        try { this.data = await api("/users/" + encodeURIComponent(this.id) + "/diagnostics"); }
        catch (e) { this.data = { devices: [], reminders: [] }; toast("danger", errorText(e)); }
      },
      async remind() {
        if (!window.confirm(t("admin.diag.reminder") + ": " + t("admin.push.type." + this.reminderType) + "?")) return;
        this.sending = true;
        try {
          await sendReminder(this.reminderType, { user_ids: [this.id] }, this.idemKey);
          this.idemKey = uuid();
          toast("ok", t("admin.diag.reminder_sent"));
          this.load();
        } catch (e) {
          toast("danger", errorText(e));
        } finally {
          this.sending = false;
        }
      }
    }),
    template: `
      <div class="card" v-if="data">
        <div class="card-head"><h2>{{ t('admin.diag.user_card') }}</h2></div>
        <div class="card-body">
          <div v-for="d in data.devices" :key="d.id" style="margin-bottom:12px">
            <b>{{ d.device || platformName(d.platform) }}</b> · <span class="mono small">{{ platformName(d.platform) }} {{ d.app_version }}</span>
            <div v-if="!d.diagnostics.reported" class="muted small">{{ t('admin.diag.not_reported') }}</div>
            <dl class="kv" v-else>
              <dt>{{ t('admin.diag.col.keyboard') }}</dt><dd><span :class="'badge ' + diagBadge(d.diagnostics.keyboard_setup_status)">{{ diagLabel('keyboard_setup_status', d.diagnostics.keyboard_setup_status) }}</span></dd>
              <dt>{{ t('admin.diag.col.full_access') }}</dt><dd><span :class="'badge ' + diagBadge(d.diagnostics.full_access_status)">{{ diagLabel('full_access_status', d.diagnostics.full_access_status) }}</span></dd>
              <dt>{{ t('admin.diag.col.clipboard') }}</dt><dd><span :class="'badge ' + diagBadge(d.diagnostics.clipboard_status)">{{ diagLabel('clipboard_status', d.diagnostics.clipboard_status) }}</span></dd>
              <dt>{{ t('admin.diag.col.onboarding') }}</dt><dd><span :class="'badge ' + diagBadge(d.diagnostics.onboarding_status)">{{ diagLabel('onboarding_status', d.diagnostics.onboarding_status) }}</span></dd>
              <dt>{{ t('admin.diag.col.reported') }}</dt><dd class="mono">{{ d.diagnostics.reported_at }}
                <span v-if="d.diagnostics.stale" class="badge badge-muted">{{ t('admin.diag.stale') }}</span></dd>
            </dl>
            <div class="small">{{ t('admin.diag.col.notifications') }}:
              <span :class="'badge ' + diagBadge(d.diagnostics.notification_authorization_status)">{{ diagLabel('notification_authorization_status', d.diagnostics.notification_authorization_status) }}</span></div>
          </div>
          <div v-if="!data.devices.length" class="muted">{{ t('common.empty') }}</div>
          <div v-if="data.reminders.length">
            <h3 class="small">{{ t('admin.diag.reminders') }}</h3>
            <div v-for="r in data.reminders" :key="r.type" class="small">
              {{ t('admin.push.type.' + r.type) }} · {{ t('admin.diag.sent_count') }}: {{ r.send_count }}
              <span v-if="r.last_sent_at"> · {{ r.last_sent_at }} ({{ r.last_source }})</span>
              <span v-if="r.resolved_at" class="badge badge-ok">{{ t('admin.diag.resolved') }}</span>
            </div>
          </div>
          <div v-if="active" style="margin-top:12px">
            <label class="field"><span>{{ t('admin.diag.reminder_type') }}</span>
              <select v-model="reminderType" @change="idemKey = uuid()">
                <option v-for="k in types" :key="k" :value="k">{{ t('admin.push.type.' + k) }}</option>
              </select></label>
            <button type="button" class="btn btn-block" :disabled="sending" @click="remind">{{ t('admin.diag.reminder') }}</button>
          </div>
        </div>
      </div>`
  };

  // ReminderSettings — баптаулар бетіндегі еске салулар карточкасы (әдепкіде өшірулі).
  var ReminderSettings = {
    data: function () { return { data: null, form: null, saving: false }; },
    mounted: function () { this.load(); },
    methods: {
      t: t,
      async load() {
        try { this.fill(await api("/settings/reminders")); } catch (e) { toast("danger", errorText(e)); }
      },
      fill(data) {
        this.data = data;
        this.form = JSON.parse(JSON.stringify(data.current));
      },
      async save() {
        this.saving = true;
        try {
          this.fill(await api("/settings/reminders", { method: "POST", body: this.form }));
          toast("ok", t("common.saved"));
        } catch (e) {
          toast("danger", errorText(e));
        } finally {
          this.saving = false;
        }
      }
    },
    template: `
      <div class="card" v-if="form">
        <div class="card-head"><h2>{{ t('admin.reminders.title') }}</h2></div>
        <div class="card-body">
          <p class="muted" style="margin-top:0">{{ t('admin.reminders.hint') }}</p>
          <label class="chip" :class="{ 'is-on': form.enabled }" style="margin-bottom:14px">
            <input type="checkbox" v-model="form.enabled"> {{ t('admin.reminders.enabled') }}</label>
          <div class="form-grid" v-for="k in data.types" :key="k">
            <label class="field"><span>{{ t('admin.push.type.' + k) }} · {{ t('admin.reminders.cooldown') }}</span>
              <input type="number" step="1" :min="data.ranges.cooldown_hours.min" :max="data.ranges.cooldown_hours.max"
                v-model.number="form.types[k].cooldown_hours"></label>
            <label class="field"><span>{{ t('admin.reminders.max_sends') }}</span>
              <input type="number" step="1" :min="data.ranges.max_sends.min" :max="data.ranges.max_sends.max"
                v-model.number="form.types[k].max_sends"></label>
          </div>
          <div class="form-grid">
            <label class="field"><span>{{ t('admin.reminders.min_age') }}</span>
              <input type="number" step="1" :min="data.ranges.min_account_age_hours.min" :max="data.ranges.min_account_age_hours.max"
                v-model.number="form.min_account_age_hours"></label>
            <label class="field"><span>{{ t('admin.reminders.quiet_start') }}</span>
              <input type="number" step="1" min="0" max="23" v-model.number="form.quiet_start_hour"></label>
            <label class="field"><span>{{ t('admin.reminders.quiet_end') }}</span>
              <input type="number" step="1" min="0" max="23" v-model.number="form.quiet_end_hour"></label>
          </div>
          <button class="btn btn-primary" :disabled="saving" @click="save">{{ t('common.save') }}</button>
        </div>
      </div>`
  };

  /* ------------------------------------------------------------ support */
  // Қолдау чаты. Хабарлама мәтіні тек {{ }} арқылы шығады (ешқашан v-html емес);
  // жол ауыстырулар white-space: pre-line арқылы сақталады.
  var SUPPORT_STATUSES = ["open", "resolved"];
  var SUPPORT_TEXT_MAX = 2000;

  // refreshSupportBadge — бүйір мәзірдегі «оқылмаған сөйлесулер» саны.
  function refreshSupportBadge() {
    api("/support/summary").then(function (data) { state.supportUnread = data.unread || 0; }, function () {});
  }

  // mergeMessages — жаңа хабарламаларды қосады (екі сұраныс қатар келсе, қайталанбайды).
  function mergeMessages(current, incoming) {
    var seen = {};
    current.forEach(function (m) { seen[m.id] = true; });
    return current.concat(incoming.filter(function (m) { return !seen[m.id]; }));
  }

  var SupportThread = {
    props: { id: String },
    emits: ["changed"],
    data: function () {
      return { loading: true, data: null, messages: [], hasMore: false, older: false, text: "", busy: false,
               max: SUPPORT_TEXT_MAX };
    },
    computed: {
      length: function () { return runeLength(this.text.trim()); },
      canSend: function () { return !this.busy && this.length > 0 && this.length <= SUPPORT_TEXT_MAX; },
      // The person's devices with their keyboard and permission state (as on the user page).
      devices: function () { return this.data && Array.isArray(this.data.diagnostics) ? this.data.diagnostics : []; }
    },
    mounted: function () {
      var self = this;
      this.load();
      // While the conversation is open new messages appear without a reload.
      this.timer = setInterval(function () { if (!document.hidden) self.poll(); }, 10000);
    },
    unmounted: function () { clearInterval(this.timer); },
    methods: Object.assign({}, helpers, {
      diagBadge: diagBadge, diagLabel: diagLabel,
      path: function (suffix) { return "/support/conversations/" + encodeURIComponent(this.id) + (suffix || ""); },
      async load() {
        this.loading = true;
        try {
          var data = await api(this.path());
          this.data = data; this.messages = data.messages; this.hasMore = data.has_more;
          await this.markRead();
        } catch (e) { toast("danger", errorText(e)); }
        this.loading = false;
      },
      async poll() {
        if (this.loading || !this.data) return;
        var last = this.messages.length ? this.messages[this.messages.length - 1].id : "";
        try {
          var data = await api(this.path(last ? "?after=" + encodeURIComponent(last) : ""));
          this.data.conversation = data.conversation; this.data.user = data.user;
          this.messages = mergeMessages(this.messages, data.messages);
          await this.markRead();
        } catch (e) { /* the next tick tries again */ }
      },
      async loadOlder() {
        if (!this.messages.length) return;
        this.older = true;
        try {
          var data = await api(this.path("?before=" + encodeURIComponent(this.messages[0].id)));
          this.messages = mergeMessages(data.messages, this.messages); this.hasMore = data.has_more;
        } catch (e) { toast("danger", errorText(e)); }
        this.older = false;
      },
      async markRead() {
        if (!this.data || !this.data.conversation.unread) return;
        try {
          await api(this.path("/read"), { method: "POST", body: {} });
          this.data.conversation.unread = 0;
          this.$emit("changed");
        } catch (e) { /* the badge catches up on its next poll */ }
      },
      async send() {
        if (!this.canSend) return;
        this.busy = true;
        try {
          var data = await api(this.path("/messages"), { method: "POST", body: { text: this.text.trim() } });
          this.text = "";
          this.messages = mergeMessages(this.messages, [data.message]);
          toast("ok", t("admin.support.sent_toast"));
          this.$emit("changed");
        } catch (e) { toast("danger", errorText(e)); }
        this.busy = false;
      },
      async setStatus(action) {
        this.busy = true;
        try {
          await api(this.path("/" + action), { method: "POST", body: {} });
          this.data.conversation.status = action === "resolve" ? "resolved" : "open";
          toast("ok", t(action === "resolve" ? "admin.support.resolved_toast" : "admin.support.reopened_toast"));
          this.$emit("changed");
        } catch (e) { toast("danger", errorText(e)); }
        this.busy = false;
      }
    }),
    template: `
      <div class="card support-card">
        <a class="btn btn-sm support-back" :href="appPath('/admin/support')" @click.prevent="go('/admin/support')">← {{ t('common.back') }}</a>
        <div v-if="loading && !data" class="card-body"><div class="skeleton-row"></div></div>
        <template v-else-if="data">
          <div class="card-head">
            <h2><a :href="userLink(data.user.id)" @click.prevent="go(userLink(data.user.id))">{{ data.user.identifier }}</a></h2>
            <div class="right">
              <span :class="'badge ' + (data.conversation.status === 'open' ? 'badge-warn' : 'badge-ok')">
                {{ t('admin.support.status.' + data.conversation.status) }}</span>
              <button v-if="data.conversation.status === 'open'" class="btn btn-sm" :disabled="busy"
                      @click="setStatus('resolve')">{{ t('admin.support.resolve') }}</button>
              <button v-else class="btn btn-sm" :disabled="busy" @click="setStatus('reopen')">{{ t('admin.support.reopen') }}</button>
            </div>
          </div>
          <div class="card-body">
            <dl class="kv">
              <dt>{{ t('admin.support.plan') }}</dt><dd>{{ data.user.plan_name || data.user.plan_code || '—' }}</dd>
              <dt>{{ t('admin.support.device') }}</dt>
              <dd>{{ platformName(data.user.platform) }} <span class="mono">{{ data.user.app_version }}</span> {{ data.user.os_version }}</dd>
              <dt>{{ t('admin.support.last_seen') }}</dt><dd>{{ data.user.last_seen || '—' }}</dd>
              <dt>{{ t('admin.support.diagnostics') }}</dt>
              <dd><div v-for="d in devices" :key="d.id" class="small" style="margin-bottom:6px">
                  <b>{{ d.device || platformName(d.platform) }}</b> · <span class="mono">{{ d.app_version }}</span>
                  <div v-if="!d.diagnostics.reported" class="muted">{{ t('admin.diag.not_reported') }}</div>
                  <template v-else>
                    <div>{{ t('admin.diag.col.keyboard') }}: <span :class="'badge ' + diagBadge(d.diagnostics.keyboard_setup_status)">{{ diagLabel('keyboard_setup_status', d.diagnostics.keyboard_setup_status) }}</span></div>
                    <div>{{ t('admin.diag.col.full_access') }}: <span :class="'badge ' + diagBadge(d.diagnostics.full_access_status)">{{ diagLabel('full_access_status', d.diagnostics.full_access_status) }}</span></div>
                    <div>{{ t('admin.diag.col.clipboard') }}: <span :class="'badge ' + diagBadge(d.diagnostics.clipboard_status)">{{ diagLabel('clipboard_status', d.diagnostics.clipboard_status) }}</span></div>
                    <div>{{ t('admin.diag.col.onboarding') }}: <span :class="'badge ' + diagBadge(d.diagnostics.onboarding_status)">{{ diagLabel('onboarding_status', d.diagnostics.onboarding_status) }}</span></div>
                    <div class="muted">{{ t('admin.diag.col.reported') }}: <span class="mono">{{ d.diagnostics.reported_at }}</span>
                      <span v-if="d.diagnostics.stale" class="badge badge-muted">{{ t('admin.diag.stale') }}</span></div>
                  </template>
                  <div>{{ t('admin.diag.col.notifications') }}:
                    <span :class="'badge ' + diagBadge(d.diagnostics.notification_authorization_status)">{{ diagLabel('notification_authorization_status', d.diagnostics.notification_authorization_status) }}</span></div>
                </div>
                <span v-if="!devices.length" class="muted">{{ t('admin.support.no_diagnostics') }}</span></dd>
            </dl>
          </div>
          <div class="support-thread">
            <div v-if="hasMore" class="support-older">
              <button class="btn btn-sm" :disabled="older" @click="loadOlder">{{ t('admin.support.load_older') }}</button></div>
            <div v-for="m in messages" :key="m.id" :class="'support-bubble support-' + m.sender">
              <div class="support-meta">{{ m.sender === 'user' ? t('admin.support.sender.user') : t('admin.support.sender.operator') }}
                · {{ m.created_at }}<span v-if="m.read_at"> · {{ t('admin.support.read_mark') }}</span></div>
              <div class="support-text">{{ m.text }}</div>
            </div>
            <div v-if="!messages.length" class="empty">{{ t('common.empty') }}</div>
          </div>
          <div class="card-body support-reply">
            <textarea v-model="text" rows="4" :maxlength="max" :placeholder="t('admin.support.reply_placeholder')"
                      :aria-label="t('admin.support.reply_placeholder')" @keydown.ctrl.enter="send" @keydown.meta.enter="send"></textarea>
            <div class="support-actions">
              <span class="muted">{{ tf('admin.support.length', { n: length, max: max }) }}</span>
              <button class="btn btn-primary" :disabled="!canSend" @click="send">{{ t('admin.support.send') }}</button>
            </div>
          </div>
        </template>
      </div>`
  };

  var Support = {
    props: { route: Object },
    components: { SupportThread: SupportThread },
    data: function () {
      return { loading: true, rows: [], total: 0, page: 1, limit: 25, status: "open", unread: false, q: "",
               statuses: SUPPORT_STATUSES };
    },
    mounted: function () {
      var self = this;
      this.load();
      this.timer = setInterval(function () { if (!document.hidden) self.load(true); }, 30000);
    },
    unmounted: function () { clearInterval(this.timer); },
    methods: Object.assign({}, helpers, {
      async load(quiet) {
        if (!quiet) this.loading = true;
        try {
          var params = new URLSearchParams({ page: this.page, status: this.status || "all" });
          if (this.unread) params.set("unread", "1");
          if (this.q.trim()) params.set("q", this.q.trim());
          var data = await api("/support/conversations?" + params.toString());
          this.rows = data.conversations; this.total = data.total; this.limit = data.limit;
        } catch (e) { if (!quiet) toast("danger", errorText(e)); }
        this.loading = false;
      },
      filter() { this.page = 1; this.load(); },
      move(delta) { this.page = Math.max(1, this.page + delta); this.load(); },
      changed() { this.load(true); refreshSupportBadge(); }
    }),
    template: `
      <div class="detail-grid support-grid" :class="{ 'has-thread': route.id }">
        <div class="card support-inbox">
          <div class="card-head"><h2>{{ t('admin.support.title') }}</h2>
            <div class="right"><span class="badge badge-muted">{{ t('common.total') }}: {{ nf(total) }}</span></div></div>
          <div class="card-body filters-row">
            <select v-model="status" @change="filter" :aria-label="t('admin.reports.col_status')">
              <option v-for="s in statuses" :key="s" :value="s">{{ t('admin.support.status.' + s) }}</option>
              <option value="all">{{ t('common.all') }}</option>
            </select>
            <label class="checkline support-check"><input type="checkbox" v-model="unread" @change="filter">
              {{ t('admin.support.unread_only') }}</label>
            <input type="text" v-model="q" @keyup.enter="filter" @change="filter" :placeholder="t('admin.support.search')"
                   :aria-label="t('admin.support.search')">
          </div>
          <div class="card-body muted support-hint">{{ t('admin.support.hint') }}</div>
          <div class="support-list">
            <template v-if="loading"><div v-for="n in 4" :key="'s' + n" class="support-row"><div class="skeleton-row"></div></div></template>
            <template v-else>
              <a v-for="row in rows" :key="row.id" :href="'/admin/support/' + row.id"
                 :class="'support-row' + (route.id === row.id ? ' is-active' : '')"
                 @click.prevent="go('/admin/support/' + encodeURIComponent(row.id))">
                <div class="support-row-head"><b>{{ row.identifier }}</b>
                  <span v-if="row.unread" class="badge badge-danger">{{ tf('admin.support.unread_count', { n: row.unread }) }}</span>
                  <span :class="'badge ' + (row.status === 'open' ? 'badge-warn' : 'badge-ok')">{{ t('admin.support.status.' + row.status) }}</span>
                  <span class="mono muted support-when">{{ row.last_message_at }}</span></div>
                <div class="support-preview"><span v-if="row.last_sender === 'operator'" class="muted">
                  {{ t('admin.support.sender.operator') }}: </span>{{ row.preview }}</div>
              </a>
              <div v-if="!rows.length" class="empty">{{ t('common.empty') }}</div>
            </template>
          </div>
          <div class="pagination">
            <button class="btn btn-sm" :disabled="page === 1" @click="move(-1)">{{ t('common.prev') }}</button>
            <span>{{ t('common.page') }} {{ page }}</span>
            <button class="btn btn-sm" :disabled="page * limit >= total" @click="move(1)">{{ t('common.next') }}</button>
          </div>
        </div>
        <support-thread v-if="route.id" :id="route.id" :key="route.id" @changed="changed"/>
        <div v-else class="card support-placeholder"><div class="empty">{{ t('admin.support.select') }}</div></div>
      </div>`
  };
  /* ------------------------------------------------------------ purchases */
  // IAPProducts — әкімші баптайтын тауарлар: дүкендегі Product ID және не береді (бағасы дүкенде).
  var IAPProducts = {
    data: function () {
      return { loading: true, products: [], offerPrices: null, iap: null, editing: null, tab: "ru", saving: false, kinds: IAP_KINDS.filter(function(k) { return k !== "subscription"; }) };
    },
    mounted: function () { this.load(); },
    methods: Object.assign({}, helpers, iapHelpers, {
      async load() {
        this.loading = true;
        try {
          var data = await api("/iap/products");
          this.products = data.products || []; this.offerPrices = data.offer_prices || null; this.iap = data.iap || null;
        } catch (e) { toast("danger", errorText(e)); }
        this.loading = false;
      },
      offers(p, platform) {
        return ((this.offerPrices && this.offerPrices[p.code]) || []).filter(offer => offer.platform === platform);
      },
      blank() {
        return { id: "", code: "", kind: "pack", units: 50, duration_hours: 0, apple_product_id: "", google_product_id: "",
                 name: { kk: "", ru: "", en: "", uz: "" }, is_active: false, sort_order: 10 };
      },
      create() { this.editing = this.blank(); this.tab = "ru"; },
      edit(p) { this.editing = JSON.parse(JSON.stringify(p)); this.tab = "ru"; },
      close() { this.editing = null; },
      kindChanged() {
        if (this.editing.kind === "pack") this.editing.duration_hours = 0;
        else if (!this.editing.duration_hours) this.editing.duration_hours = 24;
      },
      range(key) { return (this.iap && this.iap.ranges && this.iap.ranges[key]) || { min: 1, max: key === "units" ? 100000 : 720 }; },
      invalid() {
        var p = this.editing, units = this.range("units"), hours = this.range("duration_hours");
        if (!/^[a-z0-9][a-z0-9_]{1,39}$/.test(p.code || "")) return true;
        if (!Number.isInteger(p.units) || p.units < units.min || p.units > units.max) return true;
        if (p.kind === "pass" && (!Number.isInteger(p.duration_hours) || p.duration_hours < hours.min || p.duration_hours > hours.max)) return true;
        return p.is_active && !p.apple_product_id && !p.google_product_id;
      },
      async save() {
        if (this.invalid()) { toast("danger", t("admin.iap.form_invalid")); return; }
        this.saving = true;
        var body = this.editing;
        if (body.kind === "pack") body.duration_hours = 0;
        try {
          if (body.id) await api("/iap/products/" + body.id, { method: "PATCH", body: body });
          else await api("/iap/products", { method: "POST", body: body });
          toast("ok", t("common.saved"));
          this.close(); this.load();
        } catch (e) { toast("danger", errorText(e)); }
        this.saving = false;
      },
      async archive(p) {
        if (!window.confirm(t("admin.iap.archive_confirm"))) return;
        try {
          await api("/iap/products/" + p.id + "/archive", { method: "POST", body: {} });
          toast("ok", t("common.saved")); this.load();
        } catch (e) { toast("danger", errorText(e)); }
      }
    }),
    template: `
      <div>
        <div class="card" v-if="iap">
          <div class="card-head"><h2>{{ t('admin.iap.stores') }}</h2>
            <div class="right"><span :class="'badge ' + (iap.enabled ? 'badge-ok' : 'badge-muted')">
              {{ t('admin.iap.sales') }}: {{ iap.enabled ? t('admin.iap.on') : t('admin.iap.off') }}</span></div></div>
          <div class="card-body">
            <dl class="kv store-accounts">
              <dt>App Store</dt>
              <dd><span :class="'badge ' + (iap.apple ? 'badge-ok' : 'badge-muted')">
                {{ iap.apple ? t('admin.iap.configured') : t('admin.iap.not_configured') }}</span>
                <span class="mono muted">{{ iap.bundle_id }}</span>
                <span v-if="iap.apple" :class="'badge ' + (iap.apple_sandbox ? 'badge-warn' : 'badge-muted')">
                  Sandbox: {{ iap.apple_sandbox ? t('admin.iap.accepted') : t('admin.iap.refused') }}</span></dd>
              <dt>Google Play</dt>
              <dd><span :class="'badge ' + (iap.google ? 'badge-ok' : 'badge-muted')">
                {{ iap.google ? t('admin.iap.configured') : t('admin.iap.not_configured') }}</span>
                <span class="mono muted">{{ iap.package_name }}</span>
                <span v-if="iap.google" :class="'badge ' + (iap.google_test ? 'badge-warn' : 'badge-muted')">
                  {{ t('admin.iap.env.test') }}: {{ iap.google_test ? t('admin.iap.accepted') : t('admin.iap.refused') }}</span>
                <span v-if="iap.google" :class="'badge ' + (iap.voided_polling ? 'badge-ok' : 'badge-warn')">
                  {{ t('admin.iap.voided_polling') }}: {{ iap.voided_polling ? t('admin.iap.on') : t('admin.iap.off') }}</span></dd>
              <dt>{{ t('admin.iap.notification_url') }}</dt><dd class="mono">{{ iap.notification_url }}</dd>
            </dl>
            <p class="muted" style="margin:0">{{ t('admin.iap.stores_hint') }}</p>
          </div>
        </div>

        <div class="card">
          <div class="card-head"><h2>{{ t('admin.iap.products') }}</h2>
            <div class="right"><button class="btn btn-sm btn-primary" @click="create">+ {{ t('admin.iap.new') }}</button></div></div>
          <div class="table-wrap">
            <table>
              <thead><tr><th>{{ t('admin.iap.code') }}</th><th>{{ t('admin.iap.kind') }}</th><th>{{ t('admin.credits.units') }}</th>
                <th>{{ t('admin.iap.duration') }}</th><th>App Store</th><th>Google Play</th>
                <th>{{ t('admin.users.col_status') }}</th><th>{{ t('admin.iap.sold') }}</th><th></th></tr></thead>
              <tbody>
                <tr v-if="loading" v-for="n in 3" :key="'s' + n"><td colspan="9"><div class="skeleton-row"></div></td></tr>
                <tr v-else v-for="p in products" :key="p.id">
                  <td><b>{{ p.code }}</b><div class="muted small">{{ p.name[$root.state.locale] || p.name.ru || p.name.en }}</div></td>
                  <td>{{ iapKind(p.kind) }}</td>
                  <td><b>{{ nf(p.units) }}</b></td>
                  <td>{{ p.kind === 'pass' ? tf('admin.iap.hours', { n: p.duration_hours }) : '—' }}</td>
                  <td class="catalog-prices"><div class="mono">{{ p.apple_product_id || '—' }}</div><offer-prices v-if="offers(p, 'ios').length" :offers="offers(p, 'ios')"/></td>
                  <td class="catalog-prices"><div class="mono">{{ p.google_product_id || '—' }}</div><offer-prices v-if="offers(p, 'android').length" :offers="offers(p, 'android')"/></td>
                  <td><div class="catalog-platforms"><span v-if="p.archived" class="badge badge-muted">{{ t('admin.iap.archived') }}</span>
                    <span v-else :class="'badge ' + (p.is_active ? 'badge-ok' : 'badge-muted')">
                      {{ p.is_active ? t('common.active') : t('common.disabled') }}</span>
                    <span v-if="offerPrices ? offers(p, 'ios').length : p.offered_ios" class="badge badge-brand">iOS</span>
                    <span v-if="offerPrices ? offers(p, 'android').length : p.offered_android" class="badge badge-brand">Android</span></div></td>
                  <td>{{ nf(p.sales) }}</td>
                  <td><div class="catalog-actions" v-if="!p.archived">
                    <button class="btn btn-sm" v-if="!['free','base_monthly','base_yearly','pro_monthly','pro_yearly','pack30','pack500'].includes(p.code)" @click="edit(p)">{{ t('common.edit') }}</button><a v-else class="btn btn-sm" :href="appPath('/admin/billing')">{{ t('admin.billing.title') }}</a>
                    <button class="btn btn-sm btn-danger" v-if="!['free','base_monthly','base_yearly','pro_monthly','pro_yearly','pack30','pack500'].includes(p.code)" @click="archive(p)">{{ t('common.archive') }}</button></div></td>
                </tr>
                <tr v-if="!loading && !products.length"><td colspan="9" class="empty">{{ t('admin.iap.no_products') }}</td></tr>
              </tbody>
            </table>
          </div>
          <div class="card-body"><p class="muted" style="margin:0">{{ t('admin.iap.products_hint') }}</p></div>
        </div>

        <div class="modal-backdrop" v-if="editing" @click.self="close">
          <div class="modal">
            <div class="modal-head">
              <h2>{{ editing.id ? editing.code : t('admin.iap.new') }}</h2>
              <button class="btn btn-sm" :aria-label="t('common.cancel')" @click="close">✕</button>
            </div>
            <div class="modal-body">
              <div class="form-grid">
                <label class="field"><span>{{ t('admin.iap.code') }}</span>
                  <input type="text" v-model.trim="editing.code" :disabled="!!editing.id" maxlength="40" placeholder="pack_50"
                         spellcheck="false"></label>
                <label class="field"><span>{{ t('admin.iap.kind') }}</span>
                  <select v-model="editing.kind" :disabled="!!editing.id" @change="kindChanged">
                    <option v-for="k in kinds" :key="k" :value="k">{{ iapKind(k) }}</option>
                  </select></label>
                <label class="field"><span>{{ t('admin.credits.units') }}</span>
                  <input type="number" step="1" :min="range('units').min" :max="range('units').max" v-model.number="editing.units"></label>
                <label class="field" v-if="editing.kind === 'pass'"><span>{{ t('admin.iap.duration') }}</span>
                  <input type="number" step="1" :min="range('duration_hours').min" :max="range('duration_hours').max"
                         v-model.number="editing.duration_hours"></label>
                <label class="field"><span>{{ t('admin.iap.apple_id') }}</span>
                  <input type="text" v-model.trim="editing.apple_product_id" maxlength="100" spellcheck="false"></label>
                <label class="field"><span>{{ t('admin.iap.google_id') }}</span>
                  <input type="text" v-model.trim="editing.google_product_id" maxlength="100" spellcheck="false"></label>
                <label class="field"><span>{{ t('admin.iap.sort') }}</span>
                  <input type="number" step="1" min="0" max="10000" v-model.number="editing.sort_order"></label>
              </div>
              <div class="tabs">
                <button v-for="l in $root.state.locales" :key="l" :class="{ 'is-active': tab === l }"
                        @click="tab = l">{{ l.toUpperCase() }}</button>
              </div>
              <label class="field"><span>{{ t('admin.iap.name') }}</span>
                <input type="text" maxlength="60" v-model="editing.name[tab]"></label>
              <label class="checkline"><input type="checkbox" v-model="editing.is_active"> {{ t('admin.iap.active') }}</label>
              <p class="muted">{{ t('admin.iap.form_hint') }}</p>
              <p class="muted" v-if="editing.id">{{ t('admin.iap.units_change_hint') }}</p>
            </div>
            <div class="modal-foot">
              <button class="btn" @click="close">{{ t('common.cancel') }}</button>
              <button class="btn btn-primary" :disabled="saving || invalid()" @click="save">{{ t('common.save') }}</button>
            </div>
          </div>
        </div>
      </div>`
  };

  // IAPPurchases — дүкен транзакциялары: сүзгілер, қайтарулар және нақты/тест сатылымының қорытындысы.
  var IAPPurchases = {
    mixins: [listView({ endpoint: "/iap/purchases", rowsKey: "purchases", limit: 50,
      defaults: { provider: "", status: "", environment: "", user_id: "" },
      extra: function (vm, data) { vm.stats = data.stats || []; } })],
    data: function () {
      return { stats: [], providers: IAP_PROVIDERS, statuses: IAP_STATUSES, environments: IAP_ENVIRONMENTS };
    },
    computed: {
      summary: function () {
        var out = {};
        IAP_PROVIDERS.forEach(function (p) { out[p] = { paid: 0, units: 0, testing: 0, refunded: 0 }; });
        (this.stats || []).forEach(function (g) {
          var row = out[g.provider];
          if (!row) return;
          if (g.status === "granted" && g.environment === "Production") { row.paid += g.count; row.units += g.units; }
          else if (g.status === "granted") row.testing += g.count;
          else if (g.status === "refunded" || g.status === "revoked") row.refunded += g.count;
        });
        return out;
      }
    },
    methods: Object.assign({}, helpers, iapHelpers, {
      shortTxn: function (v) { return v && v.length > 20 ? v.slice(0, 12) + "…" : (v || "—"); }
    }),
    template: `
      <div>
        <div class="card">
          <div class="card-head"><h2>{{ t('admin.iap.summary') }}</h2></div>
          <div class="table-wrap">
            <table>
              <thead><tr><th>{{ t('admin.iap.provider') }}</th><th>{{ t('admin.iap.paid') }}</th>
                <th>{{ t('admin.iap.paid_units') }}</th><th>{{ t('admin.iap.testing') }}</th>
                <th>{{ t('admin.iap.refunded') }}</th></tr></thead>
              <tbody>
                <tr v-for="p in providers" :key="p"><td>{{ iapProvider(p) }}</td><td><b>{{ nf(summary[p].paid) }}</b></td>
                  <td>{{ nf(summary[p].units) }}</td><td>{{ nf(summary[p].testing) }}</td><td>{{ nf(summary[p].refunded) }}</td></tr>
              </tbody>
            </table>
          </div>
          <div class="card-body"><p class="muted" style="margin:0">{{ t('admin.iap.summary_hint') }}</p></div>
        </div>

        <div class="card">
          <div class="card-head"><h2>{{ t('admin.iap.purchases') }}</h2></div>
          <form class="filter-grid" @submit.prevent="search">
            <label><span>{{ t('admin.iap.provider') }}</span>
              <select v-model="filters.provider" @change="search">
                <option value="">{{ t('common.all') }}</option>
                <option v-for="p in providers" :key="p" :value="p">{{ iapProvider(p) }}</option>
              </select></label>
            <label><span>{{ t('admin.users.col_status') }}</span>
              <select v-model="filters.status" @change="search">
                <option value="">{{ t('common.all') }}</option>
                <option v-for="s in statuses" :key="s" :value="s">{{ iapStatus(s) }}</option>
              </select></label>
            <label><span>{{ t('admin.iap.environment') }}</span>
              <select v-model="filters.environment" @change="search">
                <option value="">{{ t('common.all') }}</option>
                <option v-for="e in environments" :key="e" :value="e">{{ iapEnv(e) }}</option>
              </select></label>
            <label><span>{{ t('admin.iap.filter_user') }}</span>
              <input type="text" v-model.trim="filters.user_id" spellcheck="false" placeholder="UUID"></label>
            <div class="filter-actions">
              <button type="submit" class="btn btn-sm btn-primary">{{ t('common.search') }}</button>
              <button type="button" class="btn btn-sm" @click="reset">{{ t('common.reset') }}</button>
            </div>
          </form>
          <div class="table-wrap">
            <table>
              <thead><tr><th>{{ t('admin.audit.when') }}</th><th>{{ t('admin.iap.user') }}</th><th>{{ t('admin.iap.provider') }}</th>
                <th>{{ t('admin.iap.product') }}</th><th>{{ t('admin.credits.units') }}</th>
                <th>{{ t('admin.users.col_status') }}</th><th>{{ t('admin.iap.transaction') }}</th></tr></thead>
              <tbody>
                <tr v-if="loading" v-for="n in 5" :key="'s' + n"><td colspan="7"><div class="skeleton-row"></div></td></tr>
                <tr v-else v-for="p in rows" :key="p.id">
                  <td class="mono nowrap">{{ p.created_at }}
                    <div class="muted small" v-if="p.purchased_at && p.purchased_at !== p.created_at">{{ t('admin.iap.purchased') }} {{ p.purchased_at }}</div></td>
                  <td><a v-if="p.user_id" class="link" :href="userLink(p.user_id)" @click.prevent="go(userLink(p.user_id))">{{ p.identifier }}</a>
                    <span v-else class="muted">{{ t('admin.iap.deleted_account') }}</span></td>
                  <td class="nowrap">{{ iapProvider(p.provider) }}
                    <div><span :class="'badge ' + iapEnvBadge(p.environment)">{{ iapEnv(p.environment) }}</span></div></td>
                  <td class="catalog-prices"><b>{{ p.product_code || '—' }}</b><div class="mono muted small">{{ p.store_product_id }}</div></td>
                  <td>{{ nf(p.units) }}<span v-if="p.quantity > 1" class="muted"> ({{ p.quantity }}×)</span></td>
                  <td class="nowrap"><span :class="'badge ' + iapStatusBadge(p.status)">{{ iapStatus(p.status) }}</span>
                    <div class="muted small" v-if="p.provider === 'google_play' && p.status === 'granted' && !p.subscription_order">
                      {{ p.consumed ? t('admin.iap.consumed') : t('admin.iap.not_consumed') }}</div>
                    <div class="muted small" v-if="p.revoked_at">{{ p.revoked_at }} · {{ p.revoke_reason }}</div></td>
                  <td class="mono small" :title="p.transaction_id">{{ shortTxn(p.transaction_id) }}
                    <div class="muted" v-if="p.order_id">{{ p.order_id }}</div></td>
                </tr>
                <tr v-if="!loading && !rows.length"><td colspan="7" class="empty">
                  <span v-if="error" class="load-error" role="alert">{{ error }}
                    <button type="button" class="btn btn-sm" @click="load">{{ t('common.refresh') }}</button></span>
                  <span v-else>{{ t('common.empty') }}</span></td></tr>
              </tbody>
            </table>
          </div>
          <pager :page="page" :limit="limit" :total="total" @move="move"/>
        </div>
      </div>`
  };

  // Purchases — «Покупки» бөлімі: тауарлар және транзакциялар.
  var Purchases = {
    components: { IapProducts: IAPProducts, IapPurchases: IAPPurchases },
    props: { route: { type: Object, required: true } },
    computed: {
      tabs: function () {
        return [
          { key: "products", path: "/admin/purchases", label: t("admin.iap.tab.products") },
          { key: "transactions", path: "/admin/purchases/transactions", label: t("admin.iap.tab.transactions") }
        ];
      }
    },
    methods: Object.assign({}, helpers),
    template: `
      <div>
        <div class="subnav-bar">
          <nav class="subnav" :aria-label="t('admin.nav.purchases')">
            <a v-for="item in tabs" :key="item.key" :href="appPath(item.path)" :class="{ 'is-active': route.tab === item.key }"
               :aria-current="route.tab === item.key ? 'page' : null" @click.prevent="go(item.path)">{{ item.label }}</a>
          </nav>
        </div>
        <iap-purchases v-if="route.tab === 'transactions'"/>
        <iap-products v-else/>
      </div>`
  };

  /* --------------------------------------------------------------- shell */
  var BillingCatalog = {
    data: function () { return { loading: true, saving: false, published: null, draft: null, products: [], offerPrices: {}, showUnavailable: false, history: [], audit: [], dirty: false, reviewing: false, bankEnabled: false, orders: [] }; },
    computed: {
      visibleProducts: function () {
        return this.products.filter(p => this.showUnavailable || p.kind === "welcome" || (this.offerPrices[p.code] || []).length > 0);
      }
    },
    mounted: function () { this.load(); },
    methods: {
      t: t,
      money: function (p) { return new Intl.NumberFormat(state.locale === 'kk' ? 'kk-KZ' : state.locale, { style: 'currency', currency: p.currency }).format(p.price_minor / 100); },
      kind: function (p) { return p.unlimited ? t('admin.billing.unlimited') : p.kind === 'welcome' ? p.units + ' · ' + t('admin.billing.lifetime') : p.kind === 'pack' ? p.units + ' · ' + t('admin.billing.permanent') : p.monthly_limit > 0 ? p.monthly_limit + ' · ' + t('admin.billing.monthly_bundle') + ' · ' + t('admin.billing.permanent') : p.daily_limit + ' / ' + t('pricing.per_day'); },
      modified: function () { this.dirty = true; this.reviewing = false; },
      price: function (p, event) { p.price_minor = Math.round(Number(event.target.value) * 100); this.modified(); },
      async load() {
        this.loading = true;
        try { var d = await api('/billing/catalog'); this.published = d.published; this.draft = d.draft; this.products = JSON.parse(JSON.stringify((d.draft || d.published).products)); this.offerPrices = d.offer_prices || {}; this.history = d.history || []; this.audit = d.audit || []; this.bankEnabled = d.bank_enabled; if(this.bankEnabled) this.orders = (await api("/billing/orders")).orders || []; this.dirty = false; this.reviewing = false; }
        catch (e) { toast('danger', t('common.error')); }
        this.loading = false;
      },
      async save() {
        this.saving = true;
        try { var d = await api('/billing/catalog/draft', { method: 'PUT', body: { revision: this.draft ? this.draft.revision : 0, products: this.products } }); this.draft = d.draft; this.dirty = false; this.reviewing = true; toast('ok', t('admin.billing.draft_saved')); }
        catch (e) { toast('danger', e.code === 'CONFLICT' ? t('admin.billing.reload_conflict') : errorText(e)); }
        this.saving = false;
      },

      async refund(order) {
        if (!window.confirm(t('admin.billing.refund_confirm'))) return;
        this.saving = true;
        try { await api('/billing/orders/' + encodeURIComponent(order.payment_id) + '/refund', {method: 'POST', body: {}}); await this.load(); }
        catch(e) { toast('danger',t('common.error')); }
        this.saving = false;
      },
      async publish() {
        if (!this.draft || this.dirty || !this.reviewing) return;
        this.saving = true;
        try { await api('/billing/catalog/publish', { method: 'POST', body: { id: this.draft.id, revision: this.draft.revision } }); toast('ok', t('admin.billing.published')); await this.load(); }
        catch (e) { toast('danger', t('admin.billing.publish_error')); }
        this.saving = false;
      },
      old: function (code) { return this.published.products.find(function (p) { return p.code === code; }); },
      date: function (value) { return value ? new Date(value).toLocaleString() : '—'; }
    },
    template: `
      <div v-if="!loading && published">
        <div class="card"><div class="card-head"><h2>{{ t('admin.billing.title') }}</h2><span class="badge badge-ok">{{ t('admin.billing.live_version') }} {{ published.id }}</span></div>
          <div class="card-body"><p>{{ t('admin.billing.workflow') }}</p><p class="muted">{{ t('admin.billing.store_hint') }}</p><p class="muted">{{ t('admin.billing.google_hint') }}</p>
            <label class="checkline"><input type="checkbox" v-model="showUnavailable"> {{ t('admin.billing.show_unavailable') }}</label>
            <div class="billing-actions"><button class="btn" @click="load" :disabled="saving">{{ t('admin.billing.reload') }}</button><button class="btn btn-primary" @click="save" :disabled="saving">{{ t('admin.billing.save_draft') }}</button><button class="btn" v-if="draft && !dirty" @click="reviewing = !reviewing">{{ t('admin.billing.review') }}</button></div>
          </div>
          <div class="table-wrap billing-editor"><table><thead><tr><th>{{ t('admin.iap.product') }}</th><th>{{ t('admin.billing.base_price') }} · ₸</th><th>{{ t('admin.dashboard.catalog_price') }}</th><th>{{ t('admin.billing.allowance') }}</th><th>App Store Product ID</th><th>Google Play Product ID</th><th>{{ t('admin.billing.availability') }}</th></tr></thead>
            <tbody><tr v-for="p in visibleProducts" :key="p.code"><td><b>{{ p.name[$root.state.locale] || p.name.en }}</b><div class="mono muted">{{ p.code }}</div><input type="text" :aria-label="t('admin.plans.name')" v-model="p.name[$root.state.locale]" @input="modified"></td>
              <td :data-label="t('admin.billing.base_price') + ' · ₸'"><input type="number" min="0" max="1000000" step="0.01" :disabled="p.kind === 'welcome'" :value="p.price_minor / 100" @input="price(p, $event)" :aria-label="t('admin.billing.base_price')"><div class="muted">{{ p.billing_period === 'month' ? t('admin.billing.month') : p.billing_period === 'year' ? t('admin.billing.year') : t('admin.billing.once') }}</div></td>
              <td :data-label="t('admin.dashboard.catalog_price')"><offer-prices :offers="offerPrices[p.code] || []"/></td>
              <td :data-label="t('admin.billing.allowance')"><span v-if="p.unlimited">{{ t('admin.billing.unlimited') }}</span><input v-else-if="p.monthly_limit > 0" type="number" min="1" max="1000000" v-model.number="p.monthly_limit" @input="modified" :aria-label="t('admin.billing.monthly_bundle')"><input v-else-if="p.kind === 'subscription'" type="number" min="1" max="1000000" v-model.number="p.daily_limit" @input="modified" :aria-label="t('admin.plans.daily')"><input v-else type="number" min="1" max="1000000" v-model.number="p.units" @input="modified" :aria-label="t('admin.credits.units')"><div class="muted">{{ kind(p) }}</div></td>
              <td data-label="App Store Product ID"><input type="text" v-if="p.kind !== 'welcome'" v-model.trim="p.apple_product_id" @input="modified" aria-label="App Store Product ID"><span class="badge badge-warn" v-if="p.kind !== 'welcome'">{{ p.apple_product_id ? t('admin.billing.store_unverified') : t('admin.billing.store_missing') }}</span></td>
              <td data-label="Google Play Product ID"><input type="text" v-if="p.kind !== 'welcome'" v-model.trim="p.google_product_id" @input="modified" aria-label="Google Play Product ID"><span class="badge badge-warn" v-if="p.kind !== 'welcome' && !p.google_product_id">{{ t('admin.billing.store_missing') }}</span></td>
              <td :data-label="t('admin.billing.availability')"><div class="billing-platforms">
                <label><input type="checkbox" v-model="p.active" :disabled="p.kind === 'welcome'" @change="modified"> {{ t('common.active') }}</label><label><input type="checkbox" v-model="p.available_ios" @change="modified"> iOS</label><label><input type="checkbox" v-model="p.available_android" @change="modified"> Android</label><label><input type="checkbox" v-model="p.available_web" @change="modified"> Web</label>
              </div></td>
            </tr></tbody></table></div>
        </div>
        <div class="card" v-if="reviewing && draft && !dirty"><div class="card-head"><h2>{{ t('admin.billing.review') }} · {{ draft.id }} / {{ draft.revision }}</h2></div><div class="card-body"><p>{{ t('admin.billing.publish_hint') }}</p>
          <div class="table-wrap"><table><thead><tr><th>{{ t('admin.iap.product') }}</th><th>{{ t('admin.billing.before') }}</th><th>{{ t('admin.billing.after') }}</th></tr></thead><tbody><tr v-for="p in products" :key="p.code"><td>{{ p.code }}</td><td>{{ money(old(p.code)) }} · {{ kind(old(p.code)) }} · {{ old(p.code).active ? t('common.active') : t('common.disabled') }}<div class="mono">{{ old(p.code).apple_product_id || '—' }}</div></td><td>{{ money(p) }} · {{ kind(p) }} · {{ p.active ? t('common.active') : t('common.disabled') }}<div class="mono">{{ p.apple_product_id || '—' }}</div></td></tr></tbody></table></div>
          <button class="btn btn-primary" @click="publish" :disabled="saving">{{ t('admin.billing.publish') }}</button></div></div>
        <div class="card" v-if="bankEnabled"><div class="card-head"><h2>BCC · sandbox</h2></div><div class="card-body"><p>{{ t('admin.billing.refund_policy') }}</p></div><div class="table-wrap"><table><thead><tr><th>{{ t('admin.iap.product') }}</th><th>{{ t('admin.plans.price') }}</th><th>{{ t('admin.users.col_status') }}</th><th></th></tr></thead><tbody><tr v-for="o in orders" :key="o.payment_id"><td>{{ o.product_code }}<div class="mono">{{ o.payment_id }}</div></td><td>{{ money({price_minor:o.amount_minor,currency:o.currency}) }}</td><td>{{ o.status }}<div v-if="o.refund_status">{{ t('admin.billing.refund') }}: {{ o.refund_status }}</div></td><td><button v-if="o.status === 'succeeded' && !o.refund_status" class="btn btn-sm btn-danger" :disabled="saving" @click="refund(o)">{{ t('admin.billing.refund') }}</button></td></tr></tbody></table></div></div>
        <div class="card"><div class="card-head"><h2>{{ t('admin.billing.history') }}</h2></div><div class="table-wrap"><table><thead><tr><th>{{ t('admin.billing.version') }}</th><th>{{ t('admin.users.col_status') }}</th><th>{{ t('admin.audit.admin') }}</th><th>{{ t('admin.audit.when') }}</th></tr></thead><tbody><tr v-for="v in history" :key="v.id"><td>{{ v.id }} / {{ v.revision }}</td><td>{{ v.state }}</td><td>{{ v.published_by || v.updated_by }}</td><td>{{ date(v.published_at || v.updated_at) }}</td></tr></tbody></table></div></div>
        <div class="card"><div class="card-head"><h2>{{ t('admin.billing.audit') }}</h2></div><div class="table-wrap"><table><tbody><tr v-for="a in audit" :key="a.id"><td>{{ a.version_id }}</td><td>{{ a.action }}</td><td>{{ a.actor }}</td><td>{{ date(a.created_at) }}</td><td><details><summary>{{ t('admin.billing.review') }}</summary><pre class="billing-changes">{{ JSON.stringify({ before: a.before, after: a.after }, null, 2) }}</pre></details></td></tr></tbody></table></div></div>
      </div>`
  };

  // Only this embedded marketing view uses [[ ... ]] delimiters and <ico>.
  // Keep its compiler options and icon names local to the panel.
  function downloadsPanel() {
    if (!window.ReplyDownloads) {
      return { template: `<a class="btn" :href="appPath('/admin/marketing#downloads')">{{ t('admin.nav.downloads') }} ↗</a>` };
    }
    var panel = window.ReplyDownloads(function (path) { return api("/" + path); }, { base: basePath, admin: true });
    var icons = {
      flag: "M5 21V4c5-4 9 4 15 0v10c-6 4-10-4-15 0",
      forecast: "M3 17l6-6 4 4 8-10m-7 0h7v7",
      next: "M9 5l7 7-7 7",
      refresh: "M20 9a8.5 8.5 0 1 0 0 6M20 4v5h-5"
    };
    panel.compilerOptions = { delimiters: ["[[", "]]"] };
    panel.components = { ico: {
      props: ["name"],
      render: function () {
        return Vue.h("svg", { class: "dl-icon", viewBox: "0 0 24 24", "aria-hidden": "true" },
          [Vue.h("path", { d: icons[this.name] })]);
      }
    } };
    return panel;
  }

  var App = {
    components: { BillingCatalog: BillingCatalog, Dashboard: Dashboard, Users: Users, UserDetail: UserDetail, Plans: Plans,
                  Audit: Audit, Reports: Reports, Settings: Settings, Notifications: Notifications,
                  Support: Support, Purchases: Purchases, DownloadPanel: DownloadPanel },
    data: function () { return { state: state }; },
    computed: {
      title: function () {
        return {
          billing: t("admin.billing.title"), dashboard: t("admin.nav.dashboard"), users: t("admin.users.title"), user: t("admin.user.detail"),
          downloads: t("admin.nav.downloads"),
          plans: t("admin.plans.title"), audit: t("admin.audit.title"), reports: t("admin.reports.title"),
          settings: t("admin.settings.title"), notifications: t("admin.notifications.title"),
          diagnostics: t("admin.diag.title"),
          support: t("admin.support.title"), purchases: t("admin.iap.title")
        }[state.route.name];
      }
    },
    methods: {
      t: t,
      go: navigate,
      toggleMenu: function () {
        state.sidebarOpen = !state.sidebarOpen;
        this.$nextTick(() => (state.sidebarOpen ? this.$refs.closeMenu : this.$refs.openMenu).focus());
      },
      closeOnResize: function () {
        if (state.sidebarOpen && !this.$refs.openMenu.offsetWidth) state.sidebarOpen = false;
      },
      isActive: function (name) {
        return state.route.name === name || (name === "users" && state.route.name === "user");
      },
      async setLocale(locale) {
        state.locale = locale;
        document.documentElement.lang = locale;
        try {
          await api("/locale", { method: "POST", body: { locale: locale } });
          // Refresh localized product names without resetting the selected range.
          if (this.$refs.dashboard) this.$refs.dashboard.load();
        } catch (e) { /* көрнекі тіл бәрібір ауысты */ }
      },
      logout: function () { document.getElementById("logout-form").submit(); }
    },
    mounted: function () {
      window.addEventListener("resize", this.closeOnResize);
      // Operators learn about new support messages here only: poll while the panel is open.
      refreshSupportBadge();
      this.supportTimer = setInterval(function () { if (!document.hidden) refreshSupportBadge(); }, 30000);
    },
    unmounted: function () {
      window.removeEventListener("resize", this.closeOnResize);
      clearInterval(this.supportTimer);
    },
    template: `
      <div class="shell">
        <div v-if="state.sidebarOpen" class="menu-shade" aria-hidden="true" @click="toggleMenu"></div>
        <aside id="admin-menu" class="sidebar" :class="{ 'is-open': state.sidebarOpen }" :aria-label="t('admin.nav.menu')"
               @keydown.esc="state.sidebarOpen && toggleMenu()">
          <div class="brand"><img class="mark" :src="appPath('/static/reply-ai-icon.png')" alt=""> Reply&nbsp;AI
            <button type="button" class="burger" ref="closeMenu" :aria-label="t('admin.nav.close_menu')" @click="toggleMenu">
              <svg viewBox="0 0 24 24" aria-hidden="true"><path d="m6 6 12 12M6 18 18 6"/></svg>
            </button>
          </div>
          <a class="item" :href="appPath('/admin')" :class="{ 'is-active': isActive('dashboard') }"
             :aria-current="isActive('dashboard') ? 'page' : null" @click.prevent="go('/admin')">
            <svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" aria-hidden="true"><rect x="3" y="3" width="7" height="7" rx="2"/><rect x="14" y="3" width="7" height="7" rx="2"/><rect x="3" y="14" width="7" height="7" rx="2"/><rect x="14" y="14" width="7" height="7" rx="2"/></svg>
            {{ t('admin.nav.dashboard') }}</a>
          <a class="item" :href="appPath('/admin/downloads')" :class="{ 'is-active': isActive('downloads') }"
             :aria-current="isActive('downloads') ? 'page' : null" @click.prevent="go('/admin/downloads')">
            <svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" aria-hidden="true"><path d="M12 3v12m-5-5 5 5 5-5M4 15v4a2 2 0 0 0 2 2h12a2 2 0 0 0 2-2v-4"/></svg>
            {{ t('admin.nav.downloads') }}</a>
          <a class="item" :href="appPath('/admin/users')" :class="{ 'is-active': isActive('users') }"
             :aria-current="isActive('users') ? 'page' : null" @click.prevent="go('/admin/users')">
            <svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" aria-hidden="true"><circle cx="9" cy="8" r="3.2"/><path d="M3.5 20a5.5 5.5 0 0 1 11 0M16 11a3 3 0 1 0 0-6M17.5 20a5.5 5.5 0 0 0-2.2-4.4"/></svg>
            {{ t('admin.nav.users') }}</a>
          <a class="item" :href="appPath('/admin/billing')" :class="{ 'is-active': isActive('billing') }" :aria-current="isActive('billing') ? 'page' : null" @click.prevent="go('/admin/billing')"><svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" aria-hidden="true"><rect x="3" y="5" width="18" height="14" rx="2"/><path d="M3 10h18M7 15h4"/></svg>{{ t('admin.billing.title') }}</a>
          <a class="item" :href="appPath('/admin/plans')" :class="{ 'is-active': isActive('plans') }"
             :aria-current="isActive('plans') ? 'page' : null" @click.prevent="go('/admin/plans')">
            <svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" aria-hidden="true"><path d="M3 12V5a2 2 0 0 1 2-2h7l9 9-9 9z"/><circle cx="7.5" cy="7.5" r="1.4"/></svg>
            {{ t('admin.nav.plans') }}</a>
          <a class="item" :href="appPath('/admin/purchases')" :class="{ 'is-active': isActive('purchases') }"
             :aria-current="isActive('purchases') ? 'page' : null" @click.prevent="go('/admin/purchases')">
            <svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" aria-hidden="true"><path d="M5 7h14l-1.2 11.1a2 2 0 0 1-2 1.9H8.2a2 2 0 0 1-2-1.9z"/><path d="M9 7a3 3 0 0 1 6 0"/></svg>
            {{ t('admin.nav.purchases') }}</a>
          <a class="item" :href="appPath('/admin/notifications')" :class="{ 'is-active': isActive('notifications') }"
             :aria-current="isActive('notifications') ? 'page' : null" @click.prevent="go('/admin/notifications')">
            <svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" aria-hidden="true"><path d="M6 9a6 6 0 1 1 12 0c0 5 2 6 2 6H4s2-1 2-6M10 20a2 2 0 0 0 4 0"/></svg>
            {{ t('admin.nav.notifications') }}</a>
          <a class="item" :href="appPath('/admin/marketing')">
            <svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" aria-hidden="true"><path d="M3 9h5l12-5v16L8 15H3zM8 9v6M5 15l2 6h4l-2-6M21 10a2 2 0 0 1 0 4"/></svg>
            {{ t('admin.nav.marketing') }}</a>
          <a class="item" :href="appPath('/admin/diagnostics')" :class="{ 'is-active': isActive('diagnostics') }"
             :aria-current="isActive('diagnostics') ? 'page' : null" @click.prevent="go('/admin/diagnostics')">
            <svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" aria-hidden="true"><rect x="2.5" y="6" width="19" height="12" rx="2"/><path d="M6 10h.01M10 10h.01M14 10h.01M18 10h.01M8 14h8"/></svg>
            {{ t('admin.nav.diagnostics') }}</a>
          <a class="item" :href="appPath('/admin/reports')" :class="{ 'is-active': isActive('reports') }"
             :aria-current="isActive('reports') ? 'page' : null" @click.prevent="go('/admin/reports')">
            <svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" aria-hidden="true"><path d="M5 21V4M5 4h11l-2 4 2 4H5"/></svg>
            {{ t('admin.nav.reports') }}</a>
          <a class="item" :href="appPath('/admin/support')" :class="{ 'is-active': isActive('support') }"
             :aria-current="isActive('support') ? 'page' : null" @click.prevent="go('/admin/support')">
            <svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" aria-hidden="true"><path d="M21 12a8 8 0 0 1-11.6 7.1L4 20l1-4.6A8 8 0 1 1 21 12z"/></svg>
            {{ t('admin.nav.support') }}<span v-if="state.supportUnread" class="nav-badge">{{ state.supportUnread }}</span></a>
          <a class="item" :href="appPath('/admin/audit')" :class="{ 'is-active': isActive('audit') }"
             :aria-current="isActive('audit') ? 'page' : null" @click.prevent="go('/admin/audit')">
            <svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" aria-hidden="true"><path d="M8 6h13M8 12h13M8 18h13M3.5 6h.01M3.5 12h.01M3.5 18h.01"/></svg>
            {{ t('admin.nav.audit') }}</a>
          <a class="item" :href="appPath('/admin/settings')" :class="{ 'is-active': isActive('settings') }"
             :aria-current="isActive('settings') ? 'page' : null" @click.prevent="go('/admin/settings')">
            <svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" aria-hidden="true"><circle cx="12" cy="12" r="3"/><path d="M12 2v3M12 19v3M2 12h3M19 12h3M5 5l2 2M17 17l2 2M19 5l-2 2M7 17l-2 2"/></svg>
            {{ t('admin.nav.settings') }}</a>
          <div class="spacer"></div>
          <div class="env">{{ t('admin.settings.env') }}: <b>{{ state.env }}</b><br>
            {{ t('admin.settings.timezone') }}: <b>{{ state.timezone }}</b></div>
        </aside>

        <div class="main" :inert="state.sidebarOpen">
          <header class="topbar">
            <button type="button" class="burger" ref="openMenu" aria-controls="admin-menu" :aria-label="t('admin.nav.menu')"
                    :aria-expanded="state.sidebarOpen ? 'true' : 'false'" @click="toggleMenu">
              <svg viewBox="0 0 24 24" aria-hidden="true"><path d="M4 6h16M4 12h16M4 18h16"/></svg>
            </button>
            <h1>{{ title }}</h1>
            <div class="right">
              <div class="lang" role="group" :aria-label="t('common.language')">
                <button type="button" v-for="l in state.locales" :key="l" :class="{ 'is-active': state.locale === l }"
                   :aria-pressed="state.locale === l" @click="setLocale(l)">{{ l }}</button>
              </div>
              <select class="compact-language" :aria-label="t('common.language')" :value="state.locale" @change="setLocale($event.target.value)">
                <option v-for="l in state.locales" :key="l" :value="l">{{ l.toUpperCase() }}</option>
              </select>
              <span class="who">{{ state.admin.email }}</span>
              <form id="logout-form" method="post" :action="appPath('/admin/logout')">
                <input type="hidden" name="csrf" :value="state.csrf">
                <button class="btn btn-sm" type="submit" :aria-label="t('admin.nav.logout')" :title="t('admin.nav.logout')">
                  <svg viewBox="0 0 24 24" aria-hidden="true"><path d="M10 4H5a2 2 0 0 0-2 2v12a2 2 0 0 0 2 2h5M10 12h11m-5-5 5 5-5 5"/></svg>
                  <span>{{ t('admin.nav.logout') }}</span>
                </button>
              </form>
            </div>
          </header>
          <main class="content">
            <dashboard v-if="state.route.name === 'dashboard'" ref="dashboard"/>
            <download-panel v-else-if="state.route.name === 'downloads'" lang="ru"/>
            <users v-else-if="state.route.name === 'users'"/>
            <user-detail v-else-if="state.route.name === 'user'" :id="state.route.id" :key="state.route.id"/>
            <billing-catalog v-else-if="state.route.name === 'billing'"/>
            <plans v-else-if="state.route.name === 'plans'"/>
            <purchases v-else-if="state.route.name === 'purchases'" :route="state.route" :key="'purchases' + state.routeSeq"/>
            <audit v-else-if="state.route.name === 'audit'"/>
            <reports v-else-if="state.route.name === 'reports'"/>
            <support v-else-if="state.route.name === 'support'" :route="state.route"/>
            <settings v-else-if="state.route.name === 'settings'"/>
            <notifications v-else-if="state.route.name === 'notifications'" :route="state.route" :seq="state.routeSeq"/>
            <diagnostics-page v-else-if="state.route.name === 'diagnostics'" :key="state.routeSeq"/>
          </main>
        </div>

        <div class="toasts">
          <div v-for="item in state.toasts" :key="item.id" :class="'toast toast-' + item.kind">{{ item.message }}</div>
        </div>
      </div>`
  };

  state.locales = boot.locales;
  var app = Vue.createApp(App);
  app.component("push-preview", globalThis.ReplyPushPreview);
  app.component("diagnostics-page", DiagnosticsPage);
  app.component("user-diagnostics", UserDiagnostics);
  app.component("reminder-settings", ReminderSettings);
  app.component("offer-prices", OfferPrices);
  app.config.globalProperties.t = t;
  app.config.globalProperties.appPath = appPath;
  app.config.globalProperties.tf = tf;
  app.mount("#app");
  document.getElementById("app").classList.remove("app-loading");
})();
