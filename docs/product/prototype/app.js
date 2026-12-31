/* app.js：状态、路由、框架和公共动作。各页面的内容在 pages-*.js。无外部依赖，直接用浏览器打开 index.html。
   演示设施（演示控制、从头走一遍、变量名开关）默认不出现，地址带 ?demo=1 时才显示。 */
(function () {
  'use strict';
  const S = window.SAMPLE, M = window.MODEL, E = window.Engine;
  const A = window.APP = { actions: {}, pages: {} };
  const root = document.getElementById('app');
  const DEMO = /(?:^|[?&])demo=1(?:&|$)/.test(location.search);
  A.demo = DEMO;

  // ---------- 工具 ----------
  const esc = s => String(s === undefined || s === null ? '' : s).replace(/[&<>"']/g, c => ({ '&': '&amp;', '<': '&lt;', '>': '&gt;', '"': '&quot;', "'": '&#39;' }[c]));
  const clone = o => JSON.parse(JSON.stringify(o));
  const pad = n => String(n).padStart(2, '0');
  const sleep = ms => new Promise(r => setTimeout(r, ms));
  const fmtTime = ts => { if (!ts) return '—'; const d = new Date(ts * 1000); return `${pad(d.getMonth() + 1)}-${pad(d.getDate())} ${pad(d.getHours())}:${pad(d.getMinutes())}`; };
  const fmtFull = ts => { if (!ts) return '—'; const d = new Date(ts * 1000); return `${d.getFullYear()}-${pad(d.getMonth() + 1)}-${pad(d.getDate())} ${pad(d.getHours())}:${pad(d.getMinutes())}:${pad(d.getSeconds())}`; };
  const fmtNum = n => (n === undefined || n === null) ? '—' : Number(n).toLocaleString('zh-CN');
  const fmtBytes = n => n < 1024 ? `${fmtNum(n)} 字节` : n < 1048576 ? `${(n / 1024).toFixed(1)} KB` : `${(n / 1048576).toFixed(2)} MB`;
  const fmtSec = s => s === undefined || s === null ? '—' : s < 1 ? `${Math.round(s * 100)} 毫秒` : s < 60 ? `${s} 秒` : `${Math.floor(s / 60)} 分 ${Math.round(s % 60)} 秒`;
  const now = () => Math.floor(Date.now() / 1000);
  A.S = S; A.M = M; A.E = E; // 页面脚本从这里取数据、模型和逻辑层
  A.esc = esc; A.clone = clone; A.sleep = sleep; A.fmtTime = fmtTime; A.fmtFull = fmtFull; A.fmtNum = fmtNum; A.fmtBytes = fmtBytes; A.fmtSec = fmtSec; A.now = now;

  // ---------- 时间基准 ----------
  // data.js 是一份固定时刻的快照。打开页面时把整份快照平移到“现在”：采集时刻、trace 的采样时间、
  // 告警的触发和恢复时间加同一个偏移量，各页面的数据时间、窗口、同步记录才是当前时间。数据内容不变。
  (function shiftClock() {
    const offset = now() - S.collectedAt;
    S.collectedAt += offset;
    for (const t of S.trace.sampleTraces) t[3] += offset;
    for (const c of S.trace.edgeCalls) c[4] += offset;
    for (const e of S.alert.events) { e[5] += offset; if (e[6]) e[6] += offset; }
    // 上次读取模型：采集时刻前 23 分钟（与快照里的先后关系一致）
    M.modelReadAt = fmtFull(S.collectedAt - 23 * 60);
  })();

  // ---------- 状态 ----------
  function initialState() {
    return {
      settings: M.defaultSettings(), subs: M.defaultSubsystems(S.collectedAt),
      enabled: { cmdb: true, log: true, metric: true, trace: true, alert: true },
      role: 'admin', showVars: false, lastWritten: null, runs: [], trial: {}, runSeq: 0,
      ui: { modal: null, dropdown: null, toasts: [], tab: {}, filter: {}, open: {}, busy: null, failNext: null, scroll: {} },
    };
  }
  let state = initialState();
  Object.defineProperty(A, 'state', { get: () => state });
  A.reset = () => { targets.clear(); M.setActiveModel('aiops'); state = initialState(); A.seed(); A.toast('数据已恢复到初始状态', 'ok'); render(); };

  // ---------- 路由 ----------
  function parseHash() {
    const parts = location.hash.replace(/^#\/?/, '').split('/');
    return { page: parts[0] || 'overview', view: parts[1] || null, extra: parts.slice(2).join('/') || null };
  }
  A.go = hash => { if (location.hash === hash) render(); else location.hash = hash; };
  A.route = parseHash;

  // ---------- 权限 ----------
  A.can = perm => M.roles.find(r => r.id === state.role).perms.includes(perm);
  A.role = () => M.roles.find(r => r.id === state.role);

  // ---------- 子系统的配置：保存值与编辑中的草稿分开 ----------
  A.sub = id => state.subs[id];
  A.sys = id => M.subsystems.find(s => s.id === id);
  A.cfg = (sub, part) => (sub.draft && sub.draft[part] !== undefined ? sub.draft[part] : sub[part]);
  A.isDirty = (sub, part) => !!sub.draft && JSON.stringify(sub.draft[part]) !== JSON.stringify(sub[part]);
  A.anyDirty = sub => !!sub.draft && ['collect', 'mapping', 'params'].some(p => A.isDirty(sub, p));
  A.edit = (sub, part, fn) => {
    if (!sub.draft) sub.draft = { collect: clone(sub.collect), mapping: clone(sub.mapping), params: sub.params ? clone(sub.params) : undefined };
    if (sub.draft[part] === undefined) sub.draft[part] = clone(sub[part]);
    fn(sub.draft[part]);
  };
  A.setPath = (obj, path, value) => { const ks = path.split('.'); let o = obj; for (let i = 0; i < ks.length - 1; i++) o = o[ks[i]]; o[ks[ks.length - 1]] = value; };
  // 草稿里所有相对保存值变过的叶子路径，用于定位到具体输入框
  A.draftPartOf = path => path.split('.')[0];

  // ---------- 公共片段 ----------
  A.varChip = name => state.showVars && name ? `<span class="var">${esc(name)}</span>` : '';
  A.badge = (text, tone) => `<span class="badge ${tone || ''}">${esc(text)}</span>`;
  A.btn = (label, action, opt) => {
    opt = opt || {};
    const dis = opt.disabled ? ' disabled' : '';
    const aria = opt.aria || (String(label).trim().length <= 2 && opt.title ? opt.title : '');
    const attrs = [action ? `data-action="${action}"` : '', opt.data ? Object.keys(opt.data).map(k => `data-${k}="${esc(opt.data[k])}"`).join(' ') : '', aria ? `aria-label="${esc(aria)}"` : '',
                   opt.title ? `title="${esc(opt.title)}"` : '', opt.href ? `href="${opt.href}"` : '', opt.id ? `id="${opt.id}"` : ''].filter(Boolean).join(' ');
    const cls = ['btn', opt.kind || '', opt.size || '', opt.pending ? 'pending' : ''].filter(Boolean).join(' ');
    return opt.href ? `<a class="${cls}${dis}" ${attrs}>${label}</a>` : `<button type="button" class="${cls}"${dis} ${attrs}>${label}</button>`;
  };
  A.switch = (checked, action, opt) => {
    opt = opt || {};
    const data = Object.keys(opt.data || {}).map(k => `data-${k}="${esc(opt.data[k])}"`).join(' ');
    return `<label class="switch ${opt.disabled ? 'disabled' : ''}"><input type="checkbox" data-action="${action}" ${data} ${checked ? 'checked' : ''} ${opt.disabled ? 'disabled' : ''}><span class="track"></span>${opt.label ? esc(opt.label) : ''}</label>`;
  };
  A.select = (options, value, action, opt) => {
    opt = opt || {};
    const data = Object.keys(opt.data || {}).map(k => `data-${k}="${esc(opt.data[k])}"`).join(' ');
    return `<select class="control ${opt.small ? 'sm' : ''}" data-action="${action}" name="${esc(opt.name || opt.bind || opt.id || ('sel-' + action))}" autocomplete="off" ${data} ${opt.disabled ? 'disabled' : ''} ${opt.id ? `id="${opt.id}"` : ''}>${options.map(o => `<option value="${esc(o.v)}" ${String(o.v) === String(value) ? 'selected' : ''} ${o.disabled ? 'disabled' : ''}>${esc(o.label)}</option>`).join('')}</select>`;
  };
  let fieldSeq = 0;
  A.field = (label, control, opt) => {
    opt = opt || {};
    // label 通过 for 关联到第一个表单控件：点击标签可聚焦；没有 id 时生成一个注入控件
    let id = (String(control).match(/<(?:input|select|textarea)\b[^>]*\bid="([^"]+)"/) || [])[1];
    let inner = control;
    if (!id) { id = opt.id || `f-${++fieldSeq}`; inner = String(control).replace(/<(input|select|textarea)\b/, m => `${m} id="${esc(id)}"`); }
    return `<div class="field ${opt.cls || ''}"><label for="${esc(id)}">${opt.required ? '<span class="req">*</span> ' : ''}${esc(label)}${A.varChip(opt.var)}</label>${inner}${opt.hint ? `<div class="hint">${opt.hint}</div>` : ''}${opt.err ? `<div class="err">${esc(opt.err)}</div>` : ''}</div>`;
  };
  A.input = (value, action, opt) => {
    opt = opt || {};
    // part / key / pagekey：筛选条件里的关键词框靠它们把输入记到 state.ui.filter[key]（和 filtSelect 一致）
    const data = ['data-action="' + action + '"', opt.bind ? `data-bind="${opt.bind}"` : '', opt.instant ? 'data-instant' : '', opt.focus ? `data-focus="${opt.focus}"` : '',
                  opt.part ? `data-part="${opt.part}"` : '', opt.key ? `data-key="${opt.key}"` : '', opt.pagekey ? `data-pagekey="${opt.pagekey}"` : '',
                  Object.keys(opt.data || {}).map(k => `data-${k}="${esc(opt.data[k])}"`).join(' '), opt.id ? `id="${opt.id}"` : ''].filter(Boolean).join(' ');
    const name = opt.name || opt.bind || opt.id || ('fld-' + action);
    // 提示输入的占位符以省略号结尾；状态类占位（如“已设置（不回显）”）不加
    const rawPh = opt.placeholder || '';
    const isText = !opt.type || opt.type === 'text';
    const ph = isText && rawPh && !rawPh.endsWith('…') && !rawPh.includes('（') && rawPh !== '关键词' ? rawPh + '…' : rawPh;
    return `<input class="control ${opt.small ? 'sm' : ''} ${opt.mono ? 'mono' : ''}" type="${opt.type || 'text'}" name="${esc(name)}"${opt.aria ? ` aria-label="${esc(opt.aria)}"` : ''} value="${esc(value)}" placeholder="${esc(ph)}" ${data} ${opt.disabled ? 'disabled' : ''} ${opt.min !== undefined ? `min="${opt.min}"` : ''} ${opt.max !== undefined ? `max="${opt.max}"` : ''} ${opt.list ? `list="${opt.list}"` : ''} autocomplete="${esc(opt.autocomplete || 'off')}">`;
  };
  A.tabs = (items, active, action, opt) => {
    opt = opt || {};
    const cls = opt.sub ? 'tabs sub' : 'tabs';
    return `<div class="${cls}" role="group">${items.map(it => `<button type="button" class="tab ${it.id === active ? 'active' : ''}" aria-pressed="${it.id === active ? 'true' : 'false'}" data-action="${action}" data-tab="${esc(it.id)}">${esc(it.label)}${it.n !== undefined && it.n !== null ? `<span class="n ${it.tone || ''}">${esc(it.n)}</span>` : ''}</button>`).join('')}</div>`;
  };
  A.table = (cols, rows, opt) => {
    opt = opt || {};
    if (!rows.length) return `<div class="empty"><div class="big">${esc(opt.empty || '没有数据')}</div>${opt.emptyHint ? `<div>${opt.emptyHint}</div>` : ''}</div>`;
    return `<table class="grid ${opt.cls || ''}"><thead><tr>${cols.map(c => `<th class="${c.cls || ''}">${c.label}</th>`).join('')}</tr></thead><tbody>${rows.join('')}</tbody></table>`;
  };
  A.pager = (total, page, pageSize, action) => {
    const pages = Math.max(1, Math.ceil(total / pageSize));
    return `<div class="pager">${A.btn('上一页', action, { size: 'sm', disabled: page <= 1, data: { page: page - 1 } })}<span>第 ${page} / ${pages} 页，共 ${fmtNum(total)} 条</span>${A.btn('下一页', action, { size: 'sm', disabled: page >= pages, data: { page: page + 1 } })}</div>`;
  };
  A.alertBox = (tone, title, body) => `<div class="alert ${tone}"><span class="ic">${tone === 'error' ? '!' : tone === 'warn' ? '!' : tone === 'success' ? '✓' : 'i'}</span><div class="body">${title ? `<b>${title}</b>` : ''}${body}</div></div>`;
  A.kv = (pairs) => `<dl class="dl">${pairs.map(([k, v]) => `<dt>${k}</dt><dd>${v}</dd>`).join('')}</dl>`;
  A.fieldLabel = () => ''; // pages-common.js 换成带中文名的实现
  A.recordBlock = rec => {
    const keys = Object.keys(rec);
    const kind = (rec.__entity_type__ || '').split('.').pop();
    const lines = keys.map(k => {
      let v = rec[k];
      const lbl = A.fieldLabel(k, kind);
      let vs = typeof v === 'string' ? v : JSON.stringify(v);
      if (vs === '') vs = '<span class="dim">""</span>';
      else if (typeof v === 'string') vs = `<span class="s">"${esc(v)}"</span>`;
      else vs = `<span class="v">${esc(vs)}</span>`;
      return `<div class="record-line"><span class="label">${esc(k)}${lbl ? `<span class="lbl">${esc(lbl)}</span>` : ''}</span><span>${vs}</span></div>`;
    });
    return `<div class="record">${lines.join('')}</div>`;
  };
  A.pageHead = (title, meta, actions, nextSteps) => `<div class="page-head"><div class="txt"><h1>${title}</h1>${meta && meta.length ? `<div class="meta">${meta.map(m => `<span>${m}</span>`).join('')}</div>` : ''}${nextSteps || ''}</div><div class="actions">${actions || ''}</div></div>`;
  A.on = (name, fn) => { A.actions[name] = fn; };
  // 提示只更新自己的容器，不整页重绘：出错提示一出现就重绘的话，页面上没保存的输入会被清空
  const toastItems = () => state.ui.toasts.map(t => `<div class="toast ${t.tone || ''}"><span>${t.msg}</span><span class="x" data-action="dismiss-toast" title="关闭">×</span></div>`).join('');
  const paintToasts = () => { let el = root.querySelector('.toasts'); if (!el) { root.insertAdjacentHTML('beforeend', '<div class="toasts" role="status" aria-live="polite"></div>'); el = root.querySelector('.toasts'); } el.innerHTML = toastItems(); };
  A.toast = (msg, tone) => {
    state.ui.toasts.push({ msg, tone, at: Date.now() }); if (state.ui.toasts.length > 4) state.ui.toasts.shift();
    paintToasts();
    setTimeout(() => { state.ui.toasts = state.ui.toasts.filter(t => Date.now() - t.at < 4200); paintToasts(); }, 4200);
  };
  // 关闭弹窗后把焦点还给打开前的按钮。弹窗开合都会整页重绘，旧节点已被销毁，所以存它的特征而不是节点引用
  const focusKeyOf = el => {
    if (!el || !el.dataset) return null;
    if (el.id) return `#${CSS.escape(el.id)}`;
    if (!el.dataset.action) return null;
    let sel = `[data-action="${CSS.escape(el.dataset.action)}"]`;
    for (const k of ['src', 'tab', 'part']) if (el.dataset[k] !== undefined) sel += `[data-${k}="${CSS.escape(el.dataset[k])}"]`;
    return sel;
  };
  let modalReturnSel = null, lastModal = null;
  A.modal = m => { if (!state.ui.modal) modalReturnSel = focusKeyOf(document.activeElement); state.ui.modal = m; render(); };
  A.closeModal = () => {
    state.ui.modal = null; render();
    const sel = modalReturnSel; modalReturnSel = null;
    const back = sel ? root.querySelector(sel) : null;
    if (back && back.focus) { try { back.focus({ preventScroll: true }); } catch (err) { /* 忽略 */ } }
  };

  // ---------- 转换、试算、同步 ----------
  A.enabledSources = () => E.SOURCE_ORDER.filter(s => state.enabled[s]);
  A.convertAll = (sources=A.enabledSources(),allowStale=false) => {
    const out = {};
    for (const src of sources) { const sub = state.subs[src]; if (sub.status !== 'collected' || (!allowStale && sub.collectError)) continue; out[src] = E.convert(src, S, sub, state.settings, state.lastWritten); }
    return out;
  };
  function stamp() {
    const cr = state.settings.composeRules || {};
    return JSON.stringify({ model:M.activeModelId, offline:!!state.ui.modelOffline, revision:state.executionRevision, rules:cr, batch:state.settings.batchSize, ws: state.settings.workspace, env: state.settings.environment, en: state.enabled, keys: cr.serviceKeys, al: cr.aliases, app: cr.applicationCmdbId,
      subs: E.SOURCE_ORDER.map(src => { const s = state.subs[src]; return [src, s.status, s.dataTime, s.collectError, s.collect, s.mapping, s.params, s.connection, s.generation]; }) });
  }
  A.stamp = stamp;
  A.trialFor = (src, single=false) => {
    const st = stamp();
    if (state.trial[src] && state.trial[src].stamp === st && state.trial[src].single===single) return state.trial[src];
    const enabled = A.enabledSources(), sources=single?[src]:enabled;
    const full = enabled.length===sources.length && enabled.every(k=>sources.includes(k));
    const all = A.convertAll(sources,true);
    const conv = all[src] || null;
    const composed = E.compose(all, state.settings, state.settings.workspace);
    const byId = new Map(composed.entities.map(e => [e.__entity_id__, e])), byKey = new Map(composed.relations.map(r => [r.__key, r]));
    const entities = [], relations = [], errors = [];
    const ws = state.settings.workspace, env = state.settings.environment;
    if (conv) {
      for (const e of conv.entities) { const rec = byId.get(E.entityId(ws, env, e.kind, e.key)); if (rec) entities.push(rec); }
      for (const r of conv.relations) { const rec = byKey.get(E.relationKey(r)); if (rec) relations.push(rec); else conv.warnings.push({ level: 'warning', type: 'dangling', object: `${r.srcKey} → ${r.dstKey}`, text: `关系 ${r.type}（${r.srcKey} → ${r.dstKey}）的端点不在本轮实体里，没有输出` }); }

    } else errors.push({ level: 'error', type: 'uncollected', object: A.sys(src).title, text: '这个子系统没有可用的原始数据（没有成功采集过，或上次采集失败），写入会失败' });
    for (const o of sources) if (o !== src && !all[o]) errors.push({ level: 'error', type: 'uncollected', object: A.sys(o).title, text: `启用的子系统“${A.sys(o).title}”没有可用的原始数据，本轮不会写入` });
    for (const o of Object.keys(all)) errors.push(...all[o].errors);
    const staleSource=sources.some(k=>state.subs[k].collectError);
    const eligible=full && !errors.length && !state.ui.modelOffline && !staleSource;
    const t = { stamp: st, single, full, eligible, staleSource, conv, all, composed, entities, relations, errors, at: now(),
      diff: full && !errors.length ? E.diff(composed, state.lastWritten) : null };
    state.trial[src] = t;
    return t;
  };
  A.invalidateTrials = () => { state.trial = {}; };

  // 采集进度：每个子系统在自己的文档第 2 节里定义了步骤
  A.collectSteps = src => A.pages.collectSteps(src);
  A.collectResult = (src, step) => A.pages.collectResult(src, step);
  async function collectOne(src, silent) {
    const steps = A.collectSteps(src);
    state.ui.busy = { kind: 'collect', src, steps: steps.map(s => ({ name: s, st: 'wait' })), done: false };
    if (!silent) render();
    for (let i = 0; i < steps.length; i++) {
      state.ui.busy.steps[i].st = 'run'; if (!silent) render();
      await sleep(260 + Math.random() * 240);
      const sub = state.subs[src];
      const fail = state.ui.failNext === src;
      state.ui.busy.steps[i].st = fail && i === steps.length - 1 ? 'err' : 'ok';
      state.ui.busy.steps[i].res = fail && i === steps.length - 1 ? 'HTTP 503 Service Unavailable' : A.collectResult(src, i);
      if (!silent) render();
    }
    if (state.ui.failNext === src) state.ui.failNext = null;
    const sub = state.subs[src];
    const failed = state.ui.busy.steps.some(s => s.st === 'err');
    if (failed) { sub.collectError = `HTTP 503 Service Unavailable（${sub.connection.url.replace(/^https?:\/\//, '')}）`; sub.collectSeconds = null; }
    else { sub.collectError = null; sub.generation = (sub.generation || 0) + 1; sub.dataTime = now(); sub.status = 'collected'; sub.collectSeconds = (S.cmdb.elapsedSeconds && { cmdb: S.cmdb.elapsedSeconds, log: 1, metric: S.metric.elapsedSeconds, trace: 27.1, alert: S.alert.elapsedSeconds }[src]) || 1; }
    state.ui.busy.done = true; state.ui.busy.failed = failed;
    if (!silent) render();
    return !failed;
  }
  A.collectOne = collectOne;

  async function runSync() {
    if (!A.can('write') || state.ui.busy) return;
    if (!A.enabledSources().length || state.ui.modelOffline || !(state.settings.batchSize > 0))
      return A.toast('请检查启用来源、批大小和线上模型连接', 'err');
    const sources = A.enabledSources();
    state.ui.busy = { kind: 'sync', rows: sources.map(src => ({ src, st: 'wait', res: '' })), phase: 'collect' };
    render();
    const collect = [];
    for (const row of state.ui.busy.rows) {
      row.st = 'run'; render();
      await sleep(380);
      const sub = state.subs[row.src];
      let ok = true, reason = '';
      if (state.ui.failNext === row.src) { state.ui.failNext = null; ok = false; reason = 'HTTP 503 Service Unavailable'; sub.collectError = 'HTTP 503 Service Unavailable'; }
      else if (sub.status === 'unconfigured') { ok = false; reason = '连接未配置'; }
      else { sub.status = 'collected'; sub.generation = (sub.generation || 0) + 1; sub.dataTime = now(); sub.collectError = null; }
      row.st = ok ? 'ok' : 'err'; row.res = ok ? `成功，数据时间 ${fmtTime(sub.dataTime)}` : reason;
      collect.push({ src: row.src, ok, reason, dataTime: sub.dataTime });
      render();
    }
    const failed = collect.filter(c => !c.ok);
    const run = { ...A.runContext(), id: ++state.runSeq, at: now(), conclusion: failed.length ? 'not-written' : 'written', collect };
    if (failed.length) {
      run.reason = failed.map(c => `${A.sys(c.src).title}采集失败：${c.reason}`).join('；');
      state.ui.busy = null;
    } else {
      state.ui.busy.phase = 'convert'; render(); await sleep(300);
      const all = A.convertAll();
      run.convert = all;
      const errors = Object.values(all).flatMap(r => r.errors);

      if (errors.length) {
        run.conclusion = 'not-written'; run.reason = `转换阶段有 ${errors.length} 个错误，本轮不合成、不写入`; run.write = { ok: false };
      } else {
        state.ui.busy.phase = 'write'; render(); await sleep(300);
        const c = run.composed = E.compose(all, state.settings, state.settings.workspace);
        run.diff = E.diff(c, state.lastWritten);
        if (state.pendingTrial) run.trialDiff = E.diff(c, state.pendingTrial.composed);
        const check = A.modelCheck();
        if (!check.ok) {
          run.conclusion = 'not-written'; run.reason = '写入前核对模型未通过，本轮不写入'; run.write = { ok: false, modelCheck: check.text };
        } else {
          const eb = E.batches(c.entities.length, state.settings.batchSize).map(b => ({ kind: 'entities', index: b.index, count: b.count, ok: true }));
          const rb = E.batches(c.relations.length, state.settings.batchSize).map(b => ({ kind: 'relations', index: b.index, count: b.count, ok: true }));
          run.write = A.batchPlan(c, eb, rb, check.text, state.ui.batchFailure);
          state.ui.batchFailure = '';
          if (!run.write.ok) {
            run.conclusion = run.write.result;
            run.reason = '第 ' + run.write.failed + ' 批' + (run.conclusion === 'unknown' ? '回执未知' : '被拒绝') + '，停止后续提交，保留上次完整基线';
          } else state.lastWritten = { at: run.at, entities: c.entities, relations: c.relations, elements: c.elements };
        }
      }
      state.ui.busy = null;
    }
    A.invalidateTrials();
    state.pendingTrial = null; state.runs.unshift(run);
    A.go(`#/sync/${run.id}`);
  }
  A.runSync = runSync;
  A.findRun = id => state.runs.find(r => r.id === Number(id));

  // ---------- 框架 ----------
  function routeTitle(r) {
    if (Object.hasOwn(A.sections,r.page)) return A.sections[r.page];
    if (r.page === 'sync') return r.view ? `同步 <span class="crumb">· 第 ${esc(r.view)} 轮</span>` : '同步';
    if (r.page === 'settings') return `设置${r.view ? ` <span class="crumb">· ${esc((A.pages.settingTabs().find(t => t.id === r.view) || {}).label || '')}</span>` : ''}`;
    const sys = A.sys(r.page); if (!sys) return '';
    const stage = { discover: '发现', collect: '整理 · 采集配置', mapping: '整理 · 映射配置', input: '输入' }[r.view] || '发现';
    return `${esc(sys.name)} <span class="crumb">· ${stage}</span>`;
  }
  // 侧栏底部：当前连接的 uModel。读不到模型时（演示控制里的开关）换成红点和原因
  function sidebarFoot() {
    if (state.ui.modelOffline) return `<div class="foot"><span class="dot err"></span><span>uModel 无法读取模型</span></div>`;
    return `<div class="foot"><span class="dot ok"></span><span>uModel</span><span class="mono ellipsis">${esc(state.settings.umodelUrl.replace(/^https?:\/\//, ''))}</span></div>`;
  }
  function sidebar(r) {
    const item = (page, view, label, active, disabled, stage) => `<a class="nav-item ${active ? 'active' : ''} ${disabled ? 'disabled' : ''}" ${disabled ? '' : `href="#/${page}${view ? '/' + view : ''}"`}>${stage ? `<span class="stage">${stage}</span>` : ''}${label}</a>`;
    const groups = M.subsystems.map(s => {
      const sub = state.subs[s.id];
      const dot = sub.status === 'unconfigured' ? 'off' : sub.status === 'configured' ? 'warn' : sub.collectError ? 'err' : 'ok';
      const ready = sub.status === 'collected';
      return `<div class="nav-group"><div class="group-head" title="${esc(s.name)}"><span class="dot ${dot}"></span><span class="name">${esc(s.name)}</span>${state.enabled[s.id] ? '<span class="small" style="color:#9ca3af">已启用</span>' : '<span class="small" style="color:#6b7280">未启用</span>'}</div>` +
        item(s.id, 'discover', '发现', r.page === s.id && r.view === 'discover', false) +
        item(s.id, 'collect', '采集配置', r.page === s.id && r.view === 'collect', !ready, '整理') +
        item(s.id, 'mapping', '映射配置', r.page === s.id && r.view === 'mapping', !ready, '整理') +
        item(s.id, 'input', '输入', r.page === s.id && r.view === 'input', !ready) + `</div>`;
    }).join('');
    return `<aside class="sidebar"><div class="brand"><h1>uModel 同步平台</h1><div class="sub">${S.fixture ? '补充验收样本 · 含模拟告警' : '离线原型 · 固定样本'}</div></div><nav><div class="nav-group">${Object.entries(A.sections).map(([id,label]) => item(id,null,label,r.page===id)).join('')}</div>${groups}` +
      `<div class="nav-group"><div class="group-head"><span class="name">公共页面</span></div>` +
      `<a class="nav-item ${r.page === 'sync' ? 'active' : ''}" href="#/sync">同步</a>` +
      `<a class="nav-item ${r.page === 'settings' ? 'active' : ''}" href="#/settings/workspace">设置</a></div></nav>` +
      sidebarFoot() + `</aside>`;
  }
  // 当前登录用户：按当前角色取账号表里的第一个账号
  function me() {
    const u = state.settings.users.find(x => x.role === state.role) || { name: state.role, role: state.role };
    return { name: u.name, roleName: (A.role() || {}).name || state.role };
  }
  function userBadge() {
    const u = me();
    return `<div class="user" title="当前登录：${esc(u.name)}（${esc(u.roleName)}）"><span class="avatar" aria-hidden="true">${esc(u.name.slice(0, 1).toUpperCase())}</span><span class="who"><span class="uname">${esc(u.name)}</span><span class="urole">${esc(u.roleName)}</span></span></div>`;
  }
  // 演示控制：只在地址带 ?demo=1 时出现，用来演示异常状态和换模型
  function demoMenu(r) {
    const menu = state.ui.dropdown === 'demo' ? `<div class="menu">
      <h4>下一次采集失败</h4>
      <div class="row"><span class="muted small">演示“有一个子系统采集失败，本轮不写入”</span>${A.select([{ v: '', label: '不模拟' }].concat(M.subsystems.map(s => ({ v: s.id, label: s.title }))), state.ui.failNext || '', 'demo-fail-next', { small: true })}</div>
      <h4>当前模型</h4>
      <div class="row"><span class="muted small">切换后映射配置换成该模型的映射，试算、写入全部按它算</span>${A.select([{ v: 'aiops', label: 'aiops' }, { v: 'modelB', label: '示例模型 B（资源拆三类+业务线）' }], M.activeModelId, 'demo-model-switch', { small: true })}</div>
      <h4>当前角色</h4>
      <div class="row"><span class="muted small">换一个账号登录，看按钮和控件的可用情况</span>${A.select(M.roles.map(x => ({ v: x.id, label: x.name })), state.role, 'set-role', { small: true })}</div>
      <h4>页面状态</h4><div class="muted small">在某个子系统的页面上，把它的状态改成下面三种之一，看页面怎么表现。</div>
      <div class="row"><span class="muted small">${A.sys(r.page) ? A.sys(r.page).name : '先进入一个子系统'}</span>${A.select([{ v: 'unconfigured', label: '还没配置连接' }, { v: 'configured', label: '已配置，没有采集过' }, { v: 'collected', label: '已采集' }], (A.sys(r.page) && state.subs[r.page].status) || '', 'demo-status', { small: true, disabled: !A.sys(r.page) })}</div>
      <div class="row">下一轮写入 ${A.select([{v:'',label:'正常'},{v:'partial',label:'部分写入'},{v:'unknown',label:'回执未知'}],state.ui.batchFailure||'', 'simulate-batch',{small:true})}</div>
      <div class="row">${A.switch(!!state.ui.modelOffline, 'demo-model', { label: 'uModel 读不到模型' })}</div>
      <div class="row">${A.switch(state.showVars, 'toggle-vars', { label: '显示配置项的变量名' })}</div>
      <div class="rule"></div>
      <div class="row"><span class="muted small">配置、试算结果、同步记录都回到初始状态</span>${A.btn('重置数据', 'demo-reset', { size: 'sm', kind: 'danger' })}</div>
    </div>` : '';
    return `<div class="dropdown">${A.btn('演示控制', 'toggle-demo-menu', { size: 'sm', kind: 'ghost', title: '演示设施：地址带 ?demo=1 时出现' })}${menu}</div>`;
  }
  function topbar(r) {
    const st = state.settings;
    const wsOptions = st.workspaces.map(w => ({ v: w.id, label: `${w.id}${w.formal ? '（正式）' : ''}` }));
    return `<header class="topbar"><div class="title">${routeTitle(r)}</div>
      <div class="ctrl">写入目标${A.select(wsOptions, st.workspace, 'set-workspace', { small: true, disabled:!A.can('settings') })}</div>
      ${userBadge()}
      ${DEMO ? demoMenu(r) : ''}</header>`;
  }
  function scrollKey(r) { return `#${r.page}${r.view ? '/' + r.view : ''}`; }
  function render() {
    const r = parseHash();
    const prevContent = root.querySelector('.content');
    if (prevContent && A.uiRoute) state.ui.scroll[scrollKey(A.uiRoute)] = prevContent.scrollTop;
    const active = document.activeElement;
    const focusKey = active && active.dataset && active.dataset.focus ? active.dataset.focus : null;
    const isText = active && active.tagName === 'INPUT' && !['number', 'checkbox'].includes(active.type);
    const caret = isText ? [active.selectionStart, active.selectionEnd] : null;
    if (state.settingsBefore && (r.page!=='settings' || r.view!==state.settingsBefore.view)) A.discardSettings();
    const pageFn = Object.hasOwn(A.pages,r.page) && !r.page.startsWith('_') ? A.pages[r.page] : A.pages.overview;
    A.uiRoute = r;
    root.innerHTML = `<div class="layout">${sidebar(r)}<div class="main">${topbar(r)}${A.sys(r.page) && A.stageBar ? A.stageBar(r.page, r.view) : ''}<main class="content" id="main-content" tabindex="-1"><div class="inner">${(pageFn || (() => ''))(r)}</div></main></div></div>` +
      (state.ui.modal ? modalHtml() : '') + A.busyOverlay() + `<div class="toasts" role="status" aria-live="polite">${toastItems()}</div>`;
    const content = root.querySelector('.content');
    const saved = state.ui.scroll[scrollKey(r)];
    if (saved !== undefined && !state.ui.modal) content.scrollTop = saved;
    // 弹窗首次打开时把焦点移进对话框（同一次编辑里的重绘不动焦点）；关闭后由 closeModal 还回原元素
    if (state.ui.modal && state.ui.modal !== lastModal) { const d = root.querySelector('.modal'); if (d && d.focus) d.focus({ preventScroll: true }); }
    lastModal = state.ui.modal;
    if (focusKey) {
      // 不用属性选择器：键里可能有引号等字符
      const el = Array.from(root.querySelectorAll('[data-focus]')).find(n => n.dataset.focus === focusKey);
      if (el && el.focus) { el.focus(); if (caret && el.tagName === 'INPUT') { try { el.setSelectionRange(caret[0], caret[1]); } catch (err) { /* number 等类型不支持 */ } } }
    }
  }
  function modalHtml() {
    const m = state.ui.modal;
    return `<div class="overlay" data-action="overlay-click"><div class="modal ${m.wide ? 'wide' : ''}" role="dialog" aria-modal="true" aria-labelledby="modal-title" tabindex="-1"><div class="m-head"><h2 id="modal-title">${m.title}</h2>${A.btn('×', 'modal-close', { size: 'sm', kind: 'ghost', aria: '关闭' })}</div><div class="m-body">${m.body}</div>` +
      `<div class="m-foot">${(m.actions || [{ label: '关闭', action: 'modal-close' }]).map(a => A.btn(a.label, a.action, { kind: a.primary ? 'primary' : a.kind || '', size: 'sm', data: a.data, disabled: a.disabled, id: a.id })).join('')}</div></div></div>`;
  }
  A.render = render;
  A.busyOverlay = () => {
    const b = state.ui.busy;
    if (!b) return '';
    if (b.kind === 'sync') {
      const phaseText = { collect: '正在采集全部启用的子系统', convert: '采集全部成功，正在转换和合成', write: '正在写入 uModel' }[b.phase];
      return `<div class="overlay"><div class="modal" role="status" aria-live="polite"><div class="m-head"><h2>一轮同步</h2></div><div class="m-body"><p class="muted small">${phaseText}</p><ul class="steps">${b.rows.map(row => `<li><span class="st ${row.st}"></span><span class="name">${esc(A.sys(row.src).name)}</span><span class="res">${esc(row.res)}</span></li>`).join('')}</ul></div></div></div>`;
    }
    if (b.kind === 'collect' && !b.done) {
      return `<div class="overlay overlay-soft"><div class="modal" role="status" aria-live="polite"><div class="m-head"><h2>正在采集 ${esc(A.sys(b.src).name)}</h2></div><div class="m-body"><ul class="steps">${b.steps.map(s => `<li><span class="st ${s.st}"></span><span class="name">${esc(s.name)}</span><span class="res">${esc(s.res || '')}</span></li>`).join('')}</ul></div></div></div>`;
    }
    return '';
  };

  // ---------- 公共动作 ----------
  const actions = A.actions;
  actions['dismiss-toast'] = el => { const toasts = root.querySelectorAll('.toast'); const i = Array.from(toasts).indexOf(el.closest('.toast')); if (i >= 0) state.ui.toasts.splice(i, 1); paintToasts(); };
  actions['modal-close'] = () => A.closeModal();
  actions['overlay-click'] = (el, e) => { if (e.target === el) A.closeModal(); };
  actions['toggle-demo-menu'] = () => { state.ui.dropdown = state.ui.dropdown === 'demo' ? null : 'demo'; render(); };
  actions['demo-reset'] = () => A.modal({ title: '重置数据', body: '<p>配置、试算结果、同步记录都会回到初始状态。</p>', actions: [{ label: '取消', action: 'modal-close' }, { label: '重置', action: 'demo-reset-confirm', kind: 'danger', primary: true }] });
  actions['demo-reset-confirm'] = () => { A.closeModal(); A.reset(); };
  actions['demo-fail-next'] = el => { state.ui.failNext = el.value || null; render(); };
  actions['demo-status'] = el => { const src = A.uiRoute.page; if (!A.sys(src)) return; const sub = state.subs[src]; sub.status = el.value; if (el.value !== 'collected') sub.collectError = null; render(); };
actions['demo-model'] = el => { state.ui.modelOffline = el.checked; state.executionRevision=(state.executionRevision||1)+1; render(); };
  actions['demo-model-switch'] = el => {
  const id = el.value;
  if (id === M.activeModelId) return;
  A.discardSettings();
  // 切换前记下当前模型的副本：之后在“模型”页签点“重新读取模型”才能看到两套模型的差异
  if (!state.ui.modelSnapshot) state.ui.modelSnapshot = A.modelSnapshotOf();
  const copies = state.modelCopies ||= {};
  copies[M.activeModelId] = clone({rules:state.settings.composeRules, mappings:Object.fromEntries(Object.entries(state.subs).map(([k,v])=>[k,v.mapping]))});
  M.setActiveModel(id);
  state.settings.composeRules = copies[id]?.rules || window.ADAPT.defaultComposeRules(id);
  for (const sys of M.subsystems) { const sub = state.subs[sys.id]; sub.mapping = copies[id]?.mappings[sys.id] || window.ADAPT.defaultMapping(id, sys.id); if (sub.draft) delete sub.draft.mapping; if (Object.keys(sub.draft || {}).length === 0) sub.draft = null; }
  state.trial = {};
  state.ui.modelChanges = null;
  render();
  A.toast(`已切换到模型 ${M.activeModelId}：已加载对应的映射与合成规则`, 'ok');
};
  actions['toggle-vars'] = el => { state.showVars = el.checked; render(); };
  actions['set-role'] = el => { A.discardSettings(); state.trial={}; state.role = el.value; render(); };
  const targets = new Map();
  function activate(id) {
    if (!A.can('settings') || state.ui.busy || id === state.settings.workspace) return;
    A.discardSettings();
    const {workspaces,users} = state.settings, role = state.role;
    state.model = M.activeModelId;
    state.settings.scheduleEnabled = false;
    state.ui.modal = null;
    state.trial = {};
    targets.set(state.settings.workspace,state);
    M.setActiveModel(targets.get(id)?.model || 'aiops');
    state = targets.get(id) || initialState();
    Object.assign(state.settings,{workspace:id,workspaces,users,scheduleEnabled:false});
    state.role = role;
    state.seeded = true;
    state.ui.filter = {}; state.ui.open = {};
    A.initVersions();
    A.go('#/overview');
    render();
  }
  actions['set-workspace'] = el => {
    if (!A.can('settings') || state.ui.busy) return;
    if (Object.values(state.subs).some(s => A.anyDirty(s))) {
      A.toast('请先保存或放弃当前配置草稿','err'); render(); return;
    }
    const id = el.value; const w = state.settings.workspaces.find(x => x.id === id);
    if (!w) return;
    if (w.formal && id !== state.settings.workspace) {
      A.modal({ title: '切换到正式工作空间', body: `<p>写入目标将切换到正式工作空间 <b>${esc(id)}</b>（${esc(w.name)}），之后的同步都会写入这个工作空间。</p><p class="small muted">请输入工作空间名 <code class="inline">${esc(id)}</code> 确认。</p><div class="field"><label>工作空间名</label>${A.input('', 'ws-type', { id: 'ws-confirm', instant: true, data: { target: id }, mono: true })}</div>`,
        actions: [{ label: '取消', action: 'modal-close' }, { label: '确认切换', action: 'workspace-confirm', primary: true, id: 'ws-confirm-btn', disabled: true }] });
      return;
    }
    activate(id);
  };
  actions['noop'] = () => {};
  actions['ws-type'] = el => { const btn = document.getElementById('ws-confirm-btn'); if (btn) btn.disabled = el.value.trim() !== el.dataset.target; };
  actions['workspace-confirm'] = () => { const input = document.getElementById('ws-confirm'); const id = input && input.value.trim(); const w = state.settings.workspaces.find(x => x.formal && x.id === id); if (!w) return; activate(id); A.closeModal(); A.toast(`写入目标已切换到 ${id}`, 'ok'); };
  actions['close-dropdown'] = () => { state.ui.dropdown = null; render(); };
  actions['set-tab'] = el => { state.ui.tab[el.dataset.tab] = el.dataset.value; if (el.dataset.reset) delete state.ui.open[el.dataset.reset]; render(); };
  actions['toggle-open'] = el => { const k = el.dataset.key; if (state.ui.open[k]) delete state.ui.open[k]; else state.ui.open[k] = true; render(); };
  actions['page'] = el => { const k = el.dataset.key; state.ui.tab[k] = Number(el.dataset.page); render(); };

  // 输入框和下拉：data-bind 是保存对象里的路径；data-part=settings 写到全局设置，data-part=draft 写到当前子系统正在编辑的草稿。
  // 带 data-instant 的每敲一个字符就写回，不重绘；其余在 change 时写回，再执行 data-action
  function bindInput(el) {
    const val = el.type === 'checkbox' ? el.checked : el.type === 'number' ? (el.value === '' ? '' : Number(el.value)) : el.value;
    if (el.dataset.part === 'settings') {
      if (!A.can('settings')) return;
      A.stageSettings();
      A.setPath(state.settings, el.dataset.bind, el.dataset.bind==='umodelToken'?!!val:val);
    }
    else if (el.dataset.part === 'draft') { const sub = A.sys(A.uiRoute.page) ? state.subs[A.uiRoute.page] : null; if (!sub) return; A.edit(sub, el.dataset.draft, o => A.setPath(o, el.dataset.bind, val)); }
    else if (el.dataset.part === 'conn') { if (state.ui.connDraft) A.setPath(state.ui.connDraft, el.dataset.bind, val); }
    else if (el.dataset.part === 'pw') { if (state.ui.pwDraft) A.setPath(state.ui.pwDraft, el.dataset.bind, val); }
    else if (el.dataset.part === 'filter') { const o = state.ui.filter[el.dataset.key] || (state.ui.filter[el.dataset.key] = {}); A.setPath(o, el.dataset.bind, val); state.ui.tab[el.dataset.pagekey] = 1; if (el.dataset.instant !== undefined) render(); }
  }
  // 没有改过的部分保持已保存的值（映射页的“保存”在没有修改时也可以点）
  A.savePart = (sub, part) => { if (sub.draft && sub.draft[part] !== undefined) sub[part] = clone(sub.draft[part]); A.captureVersion(sub,part); sub.savedAt[part] = now(); if (!A.anyDirty(sub)) sub.draft = null; };
  A.discardDraft = sub => { sub.draft = null; };
  A.bindInput = bindInput;
  root.addEventListener('input', e => {
    const el = e.target;
    if (el.matches && el.matches('[data-bind]')) bindInput(el);
    if (el.matches && el.hasAttribute('data-instant') && el.dataset.action && actions[el.dataset.action]) actions[el.dataset.action](el, e);
  });
  root.addEventListener('change', e => {
    const el = e.target.closest('[data-bind][data-action], [data-action]');
    if (!el || !actions[el.dataset.action]) return;
    if (el.matches('[data-bind]') && el.hasAttribute('data-instant')) return;
    if (el.matches('[data-bind]')) bindInput(el);
    if (!el.hasAttribute('data-instant')) actions[el.dataset.action](el, e);
  });
  root.addEventListener('click', e => {
    const el = e.target.closest('[data-action]');
    if (el && actions[el.dataset.action] && !el.disabled && !['SELECT', 'INPUT', 'TEXTAREA'].includes(el.tagName) && !el.hasAttribute('data-instant')) { e.preventDefault(); actions[el.dataset.action](el, e); return; }
    if (!e.target.closest('.dropdown') && state.ui.dropdown) { state.ui.dropdown = null; render(); }
  });
  // 可展开的表格行：Tab 聚焦后按 Enter 或空格展开
  root.addEventListener('keydown', e => { if ((e.key === 'Enter' || e.key === ' ') && e.target.matches && e.target.matches('tr.expandable')) { e.preventDefault(); actions['toggle-open'](e.target, e); } });
  document.addEventListener('keydown', e => {
    if (!state.ui.modal) return;
    if (e.key === 'Escape') { A.closeModal(); return; }
    // 焦点圈在弹窗内：Tab 到末尾回到开头，Shift+Tab 反过来
    if (e.key === 'Tab') {
      const d = root.querySelector('.modal'); if (!d) return;
      const list = Array.from(d.querySelectorAll('a[href], button:not(:disabled), input:not(:disabled), select:not(:disabled), textarea:not(:disabled), summary, [tabindex]:not([tabindex="-1"])'))
        .filter(x => !x.closest('.hidden') && x.getClientRects().length > 0);
      if (!list.length) { e.preventDefault(); d.focus(); return; }
      const first = list[0], last = list[list.length - 1], a = document.activeElement;
      const inside = d.contains(a);
      if (e.shiftKey && (!inside || a === first || a === d)) { e.preventDefault(); last.focus(); }
      else if (!e.shiftKey && (a === last || !inside)) { e.preventDefault(); first.focus(); }
    }
  });
  // 有未保存的配置草稿时刷新或关闭页面给浏览器原生提醒
  window.addEventListener('beforeunload', e => { if (Object.values(state.subs).some(s => A.anyDirty(s))) { e.preventDefault(); e.returnValue = ''; } });
  window.addEventListener('hashchange', render);
  // 跳到主内容：阻止默认的 hash 跳转，避免 #main-content 被当成路由解析
  document.querySelector('.skip-link').addEventListener('click', e => {
    e.preventDefault();
    const m = document.getElementById('main-content');
    if (m) { m.focus({ preventScroll: true }); m.scrollIntoView({ block: 'start' }); }
  });
  // 各页面脚本在本文件之后加载，首屏渲染等到它们都执行完
  document.addEventListener('DOMContentLoaded', () => { if (!location.hash) location.hash = '#/overview'; render(); });
})();
