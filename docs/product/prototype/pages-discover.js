/* pages-discover.js：五个子系统的“发现”页——连接设置、采集进度、原始数据页签。页面定义见各子系统的 *-ui.md 第 2 节。 */
(function () {
  'use strict';
  const A = window.APP, S = A.S, M = A.M, E = A.E, esc = A.esc;
  const fmt = A.fmtTime, fmtNum = A.fmtNum, hasVal = E.hasVal;
  const root = () => document.getElementById('app');

  // ---------- 连接设置表单（各子系统 *-ui.md 2.1）----------
  const connInput = (label, path, value, varName, opt) => {
    opt = opt || {};
    const control = A.input(value, 'conn-input', { bind: path, instant: true, focus: 'conn-' + path, data: Object.assign({ part: 'conn' }, opt.data), type: opt.type, placeholder: opt.placeholder, disabled: opt.disabled, min: opt.min, max: opt.max, mono: opt.mono });
    return A.field(label, control, { var: varName, required: opt.required, hint: opt.hint });
  };
  const connSelect = (label, path, value, options, varName, opt) => {
    opt = opt || {};
    return A.field(label, A.select(options, value, 'conn-change', { data: Object.assign({ bind: path, part: 'conn' }, opt.data), disabled: opt.disabled }), { var: varName, required: opt.required, hint: opt.hint });
  };
  const connSwitch = (label, path, value, varName, hint) => `<div class="field"><span class="field-label">${esc(label)}${A.varChip(varName)}</label>${A.switch(value, 'conn-change', { data: { bind: path, part: 'conn' }, label: value ? '开' : '关' })}${hint ? `<div class="hint">${hint}</div>` : ''}</div>`;
  const LOOKBACK = [{ v: 3600, label: '1 小时' }, { v: 21600, label: '6 小时' }, { v: 43200, label: '12 小时' }, { v: 86400, label: '24 小时' }, { v: 604800, label: '7 天' }];
  const credHint = '保存后不再回显，只显示“已设置”；凭据加密存储。';
  const saved = c => (c.hasCredentials ? { placeholder: '已保存' } : {});
  const pwField = c => A.field('密码', A.input('', 'conn-input', { bind: 'password', instant: true, data: { part: 'conn' }, type: 'password', placeholder: c.hasCredentials ? '已设置（不回显）' : '' }), { var: 'password', required: true, hint: credHint });
  const filterRows = (list, scope, k1, k2) => `<div class="inline-fields">${list.map((f, i) => `<div class="kv-row">${A.input(f.key, 'conn-input', { bind: `${scope}.${i}.key`, instant: true, data: { part: 'conn' }, placeholder: k1, aria: `${k1}（第 ${i + 1} 条）`, mono: true })}${A.input(f.value, 'conn-input', { bind: `${scope}.${i}.value`, instant: true, data: { part: 'conn' }, placeholder: k2, aria: `${k2}（第 ${i + 1} 条）`, mono: true })}${A.btn('×', 'conn-filter-del', { size: 'sm', kind: 'ghost', data: { i, scope }, title: '删除这个条件' })}</div>`).join('')}${A.btn('+ 添加一个条件', 'conn-filter-add', { size: 'sm', kind: 'ghost', data: { scope } })}</div>`;

  const FORMS = {
    cmdb: c => `<div class="form-grid">
        ${connInput('CMDB 地址', 'url', c.url, 'url', { required: true, placeholder: 'http://' })}
        ${connSelect('认证方式', 'auth', c.auth, [{ v: 'login', label: '登录' }, { v: 'none', label: '无' }], 'auth', { required: true })}
        ${c.auth === 'login' ? connInput('用户名', 'username', c.username || '', 'username', Object.assign({ required: true }, saved(c))) : ''}
        ${c.auth === 'login' ? pwField(c) : ''}
      </div><details class="advanced"><summary>高级（一般不用改）</summary><div class="form-grid">
        ${connInput('登录接口', 'loginPath', c.loginPath, 'login_path')} ${connInput('token 位置', 'tokenPath', c.tokenPath, 'token_path', { hint: '登录响应里取 token 的路径，例如 data.token' })}
        ${connInput('超时（秒）', 'timeoutSeconds', c.timeoutSeconds, 'timeout_seconds', { type: 'number', min: 1 })} ${connInput('重试次数', 'retries', c.retries, 'retries', { type: 'number', min: 0, max: 10 })}
      </div></details>`,
    log: c => `<div class="form-grid">
        ${connInput('Dashboards 地址', 'url', c.url, 'url', { required: true, placeholder: 'http://' })}
        ${connInput('用户名', 'username', c.username || '', 'username', Object.assign({ required: true }, saved(c)))}
        ${pwField(c)}
        ${connInput('索引模式', 'indexPattern', c.indexPattern, 'index_pattern', { required: true })}
        ${connSelect('服务字段', 'serviceField', c.serviceField, Object.keys(S.log.fields).filter(k => S.log.fields[k].some(t => t[2])).sort().map(k => ({ v: k, label: k })), 'service_field', { hint: '选项是字段能力表里可聚合的字段' })}
        ${connSelect('时间字段', 'timeField', c.timeField, Object.keys(S.log.fields).filter(k => S.log.fields[k].some(t => t[0] === 'date')).sort().map(k => ({ v: k, label: k })), 'time_field')}
        ${connSelect('回看窗口', 'lookbackSeconds', c.lookbackSeconds, LOOKBACK, 'lookback_seconds', { hint: '窗口是 [采集时刻 − 回看窗口, 采集时刻]，随采集时刻滚动' })}
      </div>
      <div class="field"><span class="field-label">过滤条件${A.varChip('filters')}</span>${filterRows(c.filters, 'filters', '字段名', '值')}
        <div class="hint">每项一个等值条件，作为聚合查询的 term 过滤。它们是接口要求的查询参数，改了要重新采集。</div></div>
      <details class="advanced"><summary>高级</summary><div class="form-grid">
        ${connInput('字段数上限', 'maxFields', c.maxFields, 'max_fields', { type: 'number', min: 1 })} ${connInput('每页桶数', 'pageSize', c.pageSize, 'page_size', { type: 'number', min: 1, max: 1000 })}
        ${connInput('最大页数', 'maxPages', c.maxPages, 'max_pages', { type: 'number', min: 1 })} ${connInput('超时（秒）', 'timeoutSeconds', c.timeoutSeconds, 'timeout_seconds', { type: 'number', min: 1 })}
        ${connInput('重试次数', 'retries', c.retries, 'retries', { type: 'number', min: 0, max: 10 })}
      </div></details>`,
    metric: c => `<div class="form-grid">
        ${connInput('vmauth 地址', 'url', c.url, 'url', { required: true, placeholder: 'http://' })}
        ${connSelect('认证方式', 'auth', c.auth, [{ v: 'basic', label: 'Basic' }, { v: 'none', label: '无' }], 'auth', { required: true })}
        ${c.auth === 'basic' ? connInput('用户名', 'username', c.username || '', 'username', Object.assign({ required: true }, saved(c))) : ''}
        ${c.auth === 'basic' ? pwField(c) : ''}
      </div><details class="advanced"><summary>高级</summary><div class="form-grid">
        ${connInput('接口前缀', 'apiPrefix', c.apiPrefix, 'api_prefix')} ${connInput('超时（秒）', 'timeoutSeconds', c.timeoutSeconds, 'timeout_seconds', { type: 'number', min: 1 })}
        ${connInput('重试次数', 'retries', c.retries, 'retries', { type: 'number', min: 0, max: 10 })} ${connInput('响应上限（字节）', 'maxResponseBytes', c.maxResponseBytes, 'max_response_bytes', { type: 'number', min: 1 })}
      </div></details><p class="hint">查询哪些指标在“采集参数”里设置。</p>`,
    trace: c => `<div class="form-grid">
        ${connInput('Jaeger 地址', 'url', c.url, 'url', { required: true, placeholder: 'http://' })}
        ${connSelect('认证方式', 'auth', c.auth, [{ v: 'none', label: '无' }, { v: 'basic', label: 'Basic' }, { v: 'bearer', label: 'Bearer' }], 'auth', { required: true })}
        ${c.auth === 'basic' ? connInput('用户名', 'username', c.username || '', 'username', { required: true }) : ''}
        ${c.auth === 'basic' ? A.field('密码', A.input('', 'conn-input', { bind: 'password', instant: true, data: { part: 'conn' }, type: 'password' }), { var: 'password', required: true, hint: credHint }) : ''}
        ${c.auth === 'bearer' ? A.field('Token', A.input('', 'conn-input', { bind: 'token', instant: true, data: { part: 'conn' }, type: 'password', placeholder: c.hasToken ? '已设置（不回显）' : '' }), { var: 'token', required: true, hint: credHint }) : ''}
      </div><details class="advanced"><summary>高级</summary><div class="form-grid">
        ${connSelect('回看窗口', 'lookbackSeconds', c.lookbackSeconds, LOOKBACK, 'lookback_seconds')} ${connInput('服务数上限', 'maxServices', c.maxServices, 'max_services', { type: 'number', min: 1 })}
        ${connInput('每服务采样上限', 'traceLimitPerService', c.traceLimitPerService, 'trace_limit_per_service', { type: 'number', min: 1, hint: '到上限的服务，拓扑可能不完整' })}
        ${connSwitch('依赖为空时采样 trace', 'fallbackToSpans', c.fallbackToSpans, 'fallback_to_spans', '依赖聚合为空时，逐服务采样 trace 推导调用关系')}
        ${connInput('超时（秒）', 'timeoutSeconds', c.timeoutSeconds, 'timeout_seconds', { type: 'number', min: 1 })} ${connInput('重试次数', 'retries', c.retries, 'retries', { type: 'number', min: 0, max: 10 })}
      </div></details>`,
    alert: c => `<div class="form-grid">
        ${connInput('夜莺地址', 'url', c.url, 'url', { required: true, placeholder: 'http://' })}
        ${connSelect('认证方式', 'auth', c.auth, [{ v: 'login', label: '登录' }, { v: 'none', label: '无' }], 'auth', { required: true })}
        ${c.auth === 'login' ? connInput('用户名', 'username', c.username || '', 'username', Object.assign({ required: true }, saved(c))) : ''}
        ${c.auth === 'login' ? pwField(c) : ''}
      </div><details class="advanced"><summary>高级</summary><div class="form-grid">
        ${connInput('登录接口', 'loginPath', c.loginPath, 'login_path')} ${connInput('token 位置', 'tokenPath', c.tokenPath, 'token_path', { hint: '夜莺是 dat.access_token，与 CMDB 的 data.token 不同' })}
        ${connSwitch('读取当前表', 'collectActive', c.collectActive, 'collect_active', '活跃告警，不带时间参数')}
        ${connSwitch('读取历史表', 'collectHistory', c.collectHistory, 'collect_history', '关闭后拿不到恢复状态')}
        ${connSelect('首次采集的回看窗口', 'lookbackSeconds', c.lookbackSeconds, LOOKBACK, 'lookback_seconds')} ${connInput('游标重叠（秒）', 'overlapSeconds', c.overlapSeconds, 'overlap_seconds', { type: 'number', min: 0 })}
        ${connInput('每页条数', 'pageSize', c.pageSize, 'page_size', { type: 'number', min: 1 })} ${connInput('超时（秒）', 'timeoutSeconds', c.timeoutSeconds, 'timeout_seconds', { type: 'number', min: 1 })}
        ${connInput('重试次数', 'retries', c.retries, 'retries', { type: 'number', min: 0, max: 10 })}
      </div></details>`,
  };
  const TEST_OK = {
    cmdb: () => ({ ok: true, msg: `连接成功，读到 ${S.cmdb.models.length} 个设备模型` }),
    log: d => { const f = S.log.fields[d.serviceField]; if (!f) return { ok: false, msg: `服务字段 ${d.serviceField} 不在字段能力表里` }; if (!f.some(t => t[2])) return { ok: false, msg: `服务字段 ${d.serviceField} 不可聚合，请选可聚合的字段` }; const agg = Object.keys(S.log.fields).filter(k => S.log.fields[k].some(t => t[2])).length; return { ok: true, msg: `连接成功，${Object.keys(S.log.fields).length} 个字段，${agg} 个可聚合` }; },
    metric: () => ({ ok: true, msg: `连接成功，命中 ${S.metric.rows.length} 行` }),
    trace: () => ({ ok: true, msg: `连接成功，读到 ${S.trace.services.length} 个服务名` }),
    alert: () => ({ ok: true, msg: `连接成功，当前表 total = ${S.alert.activeTotal}` }),
  };
  const needCred = d => d.auth === 'login' || d.auth === 'basic' || d.auth === 'bearer';
  function connProblem(d) {
    if (!/^https?:\/\/.+/.test(d.url || '')) return '地址必须是合法的 http 或 https 地址';
    if (needCred(d) && !d.hasCredentials && !d.password && !d.token) return '缺少用户名和密码';
    return null;
  }
  function testConnection(src, d) { const p = connProblem(d); return p ? { ok: false, msg: p } : Object.assign({ ok: true }, TEST_OK[src](d)); }
  const testAlert = () => { const t = A.state.ui.connTest; return t ? A.alertBox(t.ok ? 'success' : 'error', '', esc(t.msg)) : ''; };

  function paramsForm(p) { // 指标的采集参数（指标界面 2.2）
    const f = (label, control, varName, hint) => A.field(label, control, { var: varName, hint });
    return `<div class="form-grid">
      ${f('选择器', `<textarea class="control mono" rows="3" data-part="conn" data-bind="selectorsText" data-action="conn-input" data-instant data-focus="p-selectors">${esc(p.selectors.join('\n'))}</textarea>`, 'selectors', '每行一条，以 { 开头、以 } 结尾；决定哪些 series 进入采集范围')}
      ${f('回看窗口（秒）', A.input(p.lookbackSeconds, 'conn-input', { bind: 'lookbackSeconds', instant: true, data: { part: 'conn' }, type: 'number', min: 1 }), 'lookback_seconds', '从采集时刻往前取这段时间的数据')}
      ${f('行数上限', A.input(p.maxSeries, 'conn-input', { bind: 'maxSeries', instant: true, data: { part: 'conn' }, type: 'number', min: 1 }), 'max_series', 'series 行数超过上限时采集失败')}
      ${f('指标名上限', A.input(p.maxMetrics, 'conn-input', { bind: 'maxMetrics', instant: true, data: { part: 'conn' }, type: 'number', min: 1 }), 'max_metrics', '指标名数量超过上限时采集失败')}
    </div>
    ${f('固定标签条件', filterRows(p.queryLabels, 'queryLabels', '标签名', '值'), 'query_labels', '追加到每条指标查询后面的固定条件，键必须是合法的 Prometheus 标签名')}
    ${A.switch(p.readMetadata, 'conn-change', { data: { bind: 'readMetadata', part: 'conn' }, label: '读取指标类型' })}
    <div class="hint" style="margin-top:4px">开启后从 /metadata 读取指标类型；关闭时发现的 series 一律按 gauge。</div>`;
  }

  // ---------- 动作 ----------
  function refreshForm() { const m = A.state.ui.modal; if (m && m.modalBody) { m.body = m.modalBody(); A.modal(m); } else A.render(); }
  A.on('conn-input', () => { A.state.ui.connTest = null; const a = root().querySelector('.m-body .alert, .content .card .alert'); if (a) a.remove(); });
  A.on('conn-change', () => { A.state.ui.connTest = null; refreshForm(); });
  A.on('conn-filter-add', el => { A.state.ui.connDraft[el.dataset.scope || 'filters'].push({ key: '', value: '' }); refreshForm(); });
  A.on('conn-filter-del', el => { A.state.ui.connDraft[el.dataset.scope || 'filters'].splice(Number(el.dataset.i), 1); refreshForm(); });
  A.on('open-connection', el => {
    const src = el.dataset.src;
    A.state.ui.connDraft = A.clone(A.state.subs[src].connection); A.state.ui.connTest = null;
    const body = () => FORMS[src](A.state.ui.connDraft) + testAlert();
    A.modal({ title: `${A.sys(src).title} · 连接设置`, body: body(), modalBody: body, wide: true,
      actions: [{ label: '取消', action: 'modal-close' }, { label: '测试连接', action: 'test-connection', data: { src } }, { label: '保存', action: 'save-connection', kind: 'primary', primary: true, data: { src } }] });
  });
  A.on('open-params', () => {
    const sub = A.state.subs.metric;
    A.state.ui.connDraft = Object.assign(A.clone(sub.params), { selectorsText: sub.params.selectors.join('\n') });
    const body = () => paramsForm(A.state.ui.connDraft);
    A.modal({ title: '指标 · 采集参数', body: body(), modalBody: body, wide: true, actions: [{ label: '取消', action: 'modal-close' }, { label: '保存', action: 'save-params', kind: 'primary', primary: true }] });
  });
  A.on('save-params', () => {
    const d = A.state.ui.connDraft;
    const lines = String(d.selectorsText || '').split('\n').map(x => x.trim()).filter(Boolean);
    const bad = lines.filter(l => !(l.startsWith('{') && l.endsWith('}')));
    if (!lines.length) { A.toast('选择器不能为空', 'err'); return; }
    if (bad.length) { A.toast(`选择器格式不对：${bad[0]}（要以 { 开头、以 } 结尾）`, 'err'); return; }
    if (!(d.maxSeries > 0) || !(d.maxMetrics > 0) || !(d.lookbackSeconds > 0)) { A.toast('回看窗口、行数上限、指标名上限都要大于 0', 'err'); return; }
    A.state.subs.metric.params = { selectors: lines, lookbackSeconds: d.lookbackSeconds, maxSeries: d.maxSeries, maxMetrics: d.maxMetrics, readMetadata: d.readMetadata, queryLabels: d.queryLabels.filter(q => q.key) };
    A.state.ui.connDraft = null; A.closeModal(); A.toast('采集参数已保存，重新采集后生效', 'ok');
  });
  A.on('test-connection', el => { A.state.ui.connTest = testConnection(el.dataset.src, A.state.ui.connDraft); refreshForm(); });
  A.on('save-connection', el => {
    const src = el.dataset.src, sub = A.state.subs[src], d = A.clone(A.state.ui.connDraft);
    const p = connProblem(d);
    if (p) { A.state.ui.connTest = { ok: false, msg: p }; refreshForm(); return; }
    if (d.password || d.token) d.hasCredentials = true;
    d.password = ''; d.token = '';
    const first = sub.status === 'unconfigured';
    sub.connection = d; if (first) sub.status = 'configured';
    A.state.ui.connDraft = null; A.state.ui.connTest = null;
    if (A.state.ui.modal) A.closeModal(); else A.render();
    A.toast(first ? '连接设置已保存，下一步请采集一次' : '连接设置已保存，重新采集后生效', 'ok');
  });
  A.on('collect-now', el => A.collectOne(el.dataset.src));
  A.on('dismiss-collect', () => { A.state.ui.busy = null; A.render(); });
  window.addEventListener('hashchange', () => { const b = A.state.ui.busy; if (b && b.kind === 'collect' && b.done) A.state.ui.busy = null; });

  // ---------- 还没配置连接：页面主体是连接表单 ----------
  function firstTimePage(sys) {
    if (!A.state.ui.connDraft) A.state.ui.connDraft = A.clone(A.state.subs[sys.id].connection);
    const actions = A.can('conn') ? `${A.btn('测试连接', 'test-connection', { data: { src: sys.id } })}${A.btn('保存', 'save-connection', { kind: 'primary', data: { src: sys.id } })}` : '<span class="perm-note">当前角色不能配置连接</span>';
    return A.pageHead(`${esc(sys.title)} · 发现`, ['还没有配置连接'], actions) +
      `<div class="card"><div class="card-title"><span>连接设置</span><span class="desc">填写后先测试，再保存</span></div>${testAlert()}${FORMS[sys.id](A.state.ui.connDraft)}</div>`;
  }
  // 配置了连接、还没有原始数据
  function notCollectedPage(sys) {
    const sub = A.state.subs[sys.id], c = sub.connection;
    const busy = A.state.ui.busy && A.state.ui.busy.src === sys.id ? A.state.ui.busy : null;
    return A.pageHead(`${esc(sys.title)} · 发现`, ['连接已保存，还没有原始数据'], `${A.btn('连接设置', 'open-connection', { data: { src: sys.id }, disabled: !A.can('conn') })}${A.btn(busy && !busy.done ? '采集中…' : '立即采集', 'collect-now', { kind: 'primary', data: { src: sys.id }, disabled: !A.can('collect') || !!(busy && !busy.done) })}`) +
      `<div class="card"><h2>还没有原始数据</h2><p>连接已保存，还没有采集过。采集会把 ${esc(sys.title)} 的数据存入原始层，之后才能进行采集配置、映射配置和试算。</p>
      <div style="margin-top:8px">${A.kv([['地址', `<span class="mono">${esc(c.url)}</span>`], ['认证方式', { none: '无', basic: 'Basic', bearer: 'Bearer', login: '登录' }[c.auth] || c.auth], ['凭据', c.hasCredentials ? '已设置' : '未设置']])}</div></div>`;
  }

  // ---------- 通用的小片段 ----------
  const { rowAttr, detail, open, filterOf, kwInput, filtSelect, filtSwitch, slicePage } = A.ui;
  const PAGE = A.ui.PAGE;
  const maskVal = v => v === '<已脱敏>' ? '<span class="muted">（已脱敏）</span>' : v === '' || v === null || v === undefined ? '<span class="muted">（空）</span>' : esc(v);
  function relationsTable(list) {
    const name = id => (A.cmdb.device(id) || {}).name || id;
    return A.table([{ label: '关系 id' }, { label: '类型', cls: 'mono' }, { label: '起点' }, { label: '终点' }, { label: '状态' }],
      list.map(r => `<tr><td class="mono">${r[0]}</td><td class="mono">${esc(r[1])}</td><td>${esc(name(r[2]))} <span class="muted small">#${r[2]}</span></td><td>${esc(name(r[3]))} <span class="muted small">#${r[3]}</span></td><td>${esc(r[4])}</td></tr>`), { empty: '这台设备没有关系' });
  }

  // ---------- 各子系统的原始数据页签 ----------
  const RAW = {};
  RAW.cmdb = {
    meta: () => [],
    stats() { return [['设备', S.cmdb.devices.length], ['设备模型', S.cmdb.models.length], ['通用字段', S.cmdb.commonFields.length], ['模型分类', S.cmdb.categories.length], ['关系类型', S.cmdb.relationTypes.length], ['设备关系', S.cmdb.relations.length], ['字段目录', A.cmdb.fieldCatalog().size]]; },
    tabs() {
      const sub = A.state.subs.cmdb, mapping = A.cfg(sub, 'mapping'), include = A.cfg(sub, 'collect').include, cats = A.cmdb.categories();
      const ctx = E.cmdbContext(S), models = ctx.modelById, counts = ctx.deviceCount;
      return [
        { id: 'devices', label: '设备', n: S.cmdb.devices.length, render() {
          const key = 'cmdb-devices', f = filterOf(key);
          const list = S.cmdb.devices.filter(d => (!f.kw || String(d.id).includes(f.kw) || d.name.includes(f.kw) || d.cmdb_id.includes(f.kw)) && (!f.model || String(d.model_id) === f.model) && (!f.cat || d.model_category === f.cat) && (!f.status || d.status === f.status)).sort((a, b) => a.id - b.id);
          const s = slicePage(list, key);
          const cols = [{ label: '采集范围', cls: 'nowrap' }, { label: 'id', cls: 'mono' }, { label: '名称' }, { label: '模型' }, { label: '类别', cls: 'mono' }, { label: '状态' }, { label: '有值字段', cls: 'num' }, { label: '实体类型', cls: 'nowrap' }];
          const rows = s.rows.flatMap(d => { const k = `cmdb-devices-${d.id}`, cl = E.classify(d, mapping), vals = Object.values(d.fv).filter(hasVal).length;
            return [`<tr ${rowAttr(k, open(k))}><td>${include.includes(d.id) ? '<span class="badge ok">在范围内</span>' : '<span class="muted">—</span>'}</td><td class="mono">${d.id}</td><td>${esc(d.name)}</td><td>${d.model_id} ${esc(d.model_name)}</td><td class="mono">${esc(d.model_category)}</td><td>${esc(d.status)}</td><td class="num">${vals}</td><td>${A.kindBadge(cl.kind)}</td></tr>`].concat(open(k) ? [detail(cols.length, deviceDetail(d))] : []); });
          const modelOpts = [{ v: '', label: '全部模型' }].concat(E.unique(S.cmdb.devices.map(d => d.model_id)).sort((a, b) => a - b).map(id => ({ v: String(id), label: `${id} ${(models.get(id) || {}).name || ''}` })));
          const catOpts = [{ v: '', label: '全部类别' }].concat(Array.from(cats.values()).filter(c => c.devices).map(c => ({ v: c.code, label: c.code })));
          const stOpts = [{ v: '', label: '全部状态' }].concat(E.unique(S.cmdb.devices.map(d => d.status)).sort().map(x => ({ v: x, label: x })));
          return `<div class="toolbar">${kwInput(key, 'id、名称、业务编号')}${filtSelect(key, 'model', f.model, modelOpts)}${filtSelect(key, 'cat', f.cat, catOpts)}${filtSelect(key, 'status', f.status, stOpts)}<span class="count">共 ${list.length} 台</span></div>` +
            `<div class="table-wrap">${A.table(cols, rows, { empty: '没有匹配的设备' })}</div>${A.pagerKey(key, s.total, s.page, PAGE)}`;
        } },
        { id: 'models', label: '设备模型', n: S.cmdb.models.length, render() {
          const key = 'cmdb-models', f = filterOf(key), only = f.only !== false;
          const list = S.cmdb.models.filter(m => (!only || counts.has(m.id)) && (!f.kw || m.name.includes(f.kw) || m.code.includes(f.kw) || String(m.id) === f.kw)).sort((a, b) => a.id - b.id);
          const s = slicePage(list, key);
          const cols = [{ label: 'id', cls: 'mono' }, { label: '名称' }, { label: '编码', cls: 'mono' }, { label: '类别', cls: 'mono' }, { label: '字段数', cls: 'num' }, { label: '设备数', cls: 'num' }];
          const rows = s.rows.flatMap(m => { const k = `cmdb-models-${m.id}`;
            return [`<tr ${rowAttr(k, open(k))}><td class="mono">${m.id}</td><td>${esc(m.name)}</td><td class="mono">${esc(m.code)}</td><td class="mono">${esc(m.category)}</td><td class="num">${m.fields.length}</td><td class="num">${counts.get(m.id) || 0}</td></tr>`].concat(open(k) ? [detail(cols.length, A.table([{ label: '字段名', cls: 'mono' }, { label: '显示名' }, { label: '类型' }, { label: '必填' }, { label: '唯一' }], m.fields.map(x => `<tr><td class="mono">${esc(x.name)}</td><td>${esc(x.label)}</td><td>${esc(x.type)}</td><td>${x.required ? '是' : '否'}</td><td>${x.unique ? '是' : '否'}</td></tr>`)))] : []); });
          return `<div class="toolbar">${kwInput(key, '名称、编码、id')}${filtSwitch(key, 'only', only, '只看有设备的模型')}<span class="count">共 ${list.length} 个模型${only ? `（全部 ${S.cmdb.models.length} 个）` : ''}</span></div><div class="table-wrap">${A.table(cols, rows, { empty: '没有匹配的模型' })}</div>${A.pagerKey(key, s.total, s.page, PAGE)}`;
        } },
        { id: 'common', label: '通用字段', n: S.cmdb.commonFields.length, render() { return `<div class="toolbar"><span class="muted small">通用字段对所有设备模型生效，和设备模型自己的字段一起出现在设备的 field_values 里</span></div><div class="table-wrap">${A.table([{ label: '字段名', cls: 'mono' }, { label: '显示名' }, { label: '类型', cls: 'mono' }, { label: '必填' }], S.cmdb.commonFields.map(x => `<tr><td class="mono">${esc(x.name)}</td><td>${esc(x.label)}</td><td class="mono">${esc(x.type)}</td><td>${x.required ? '是' : '否'}</td></tr>`))}</div>`; } },
        { id: 'cats', label: '模型分类', n: S.cmdb.categories.length, render() {
          const cats = A.cmdb.categories();
          const node = n => `<li>${esc(n.name)} <span class="mono muted">${esc(n.code)}</span><span class="cnt">${cats.get(n.code) && cats.get(n.code).devices ? `${cats.get(n.code).devices} 台设备` : ''}</span>${n.children && n.children.length ? `<ul>${n.children.map(node).join('')}</ul>` : ''}</li>`;
          return `<div class="toolbar"><span class="muted small">CMDB 的模型分类树，仅供查阅。设备归为哪类实体，在映射配置的“实体映射”里按设备模型设置</span></div><div class="table-wrap"><div class="tree" style="padding:12px 16px"><ul>${S.cmdb.categories.map(node).join('')}</ul></div></div>`;
        } },
        { id: 'rtypes', label: '关系类型', n: S.cmdb.relationTypes.length, render() {
          const cnt = {}; for (const r of S.cmdb.relations) cnt[r[1]] = (cnt[r[1]] || 0) + 1;
          const cols = [{ label: 'id', cls: 'mono' }, { label: '编码', cls: 'mono' }, { label: '名称' }, { label: '是否启用' }, { label: '关系数', cls: 'num' }];
          return `<div class="table-wrap">${A.table(cols, S.cmdb.relationTypes.map(t => { const k = `cmdb-rtypes-${t.id}`; return `<tr ${rowAttr(k, open(k))}><td class="mono">${t.id}</td><td class="mono">${esc(t.code)}</td><td>${esc(t.name)}</td><td>${t.is_active ? '启用' : '停用'}</td><td class="num">${cnt[t.code] || 0}</td></tr>` + (open(k) ? detail(cols.length, `<p class="small">CMDB 里对这个类型的说明：${esc(t.description || '（没有）')}</p>`) : ''); }))}</div>`;
        } },
        { id: 'rels', label: '设备关系', n: S.cmdb.relations.length, render() {
          const key = 'cmdb-rels', f = filterOf(key), name = id => (A.cmdb.device(id) || {}).name || id;
          const list = S.cmdb.relations.filter(r => (!f.type || r[1] === f.type) && (!f.kw || name(r[2]).includes(f.kw) || name(r[3]).includes(f.kw) || String(r[0]).includes(f.kw)));
          const s = slicePage(list, key);
          const cols = [{ label: '关系 id', cls: 'mono' }, { label: '类型', cls: 'mono' }, { label: '起点设备' }, { label: '终点设备' }, { label: '状态' }];
          const rows = s.rows.flatMap(r => { const k = `cmdb-rels-${r[0]}`; return [`<tr ${rowAttr(k, open(k))}><td class="mono">${r[0]}</td><td class="mono">${esc(r[1])}</td><td>${esc(name(r[2]))} <span class="muted small">#${r[2]}</span></td><td>${esc(name(r[3]))} <span class="muted small">#${r[3]}</span></td><td>${esc(r[4])}</td></tr>`].concat(open(k) ? [detail(cols.length, A.kv([['起点设备', `${esc(name(r[2]))}（模型 ${(A.cmdb.device(r[2]) || {}).model_name || '—'}）`], ['终点设备', `${esc(name(r[3]))}（模型 ${(A.cmdb.device(r[3]) || {}).model_name || '—'}）`]]))] : []); });
          return `<div class="toolbar">${kwInput(key, '起点或终点的名称、关系 id')}${filtSelect(key, 'type', f.type, [{ v: '', label: '全部类型' }].concat(S.cmdb.relationTypes.map(t => ({ v: t.code, label: t.name }))))}<span class="count">共 ${list.length} 条</span></div><div class="table-wrap">${A.table(cols, rows)}</div>${A.pagerKey(key, s.total, s.page, PAGE)}`;
        } },
        { id: 'catalog', label: '字段目录', n: A.cmdb.fieldCatalog().size, render() {
          const key = 'cmdb-catalog', f = filterOf(key), cat = A.cmdb.fieldCatalog();
          const list = Array.from(cat.values()).filter(x => (!f.kw || x.name.includes(f.kw) || (x.label || '').includes(f.kw))).sort((a, b) => a.name.localeCompare(b.name));
          const s = slicePage(list, key);
          const cols = [{ label: '字段名', cls: 'mono' }, { label: '显示名' }, { label: '类型', cls: 'mono' }, { label: '出现在几个模型里', cls: 'num' }, { label: '多少台设备有值', cls: 'num' }];
          const rows = s.rows.flatMap(x => { const k = `cmdb-catalog-${x.name}`;
            return [`<tr ${rowAttr(k, open(k))}><td class="mono">${esc(x.name)}</td><td>${esc(x.label || '')}</td><td class="mono">${esc(x.type || '')}</td><td class="num">${x.common ? '通用' : x.models.length}</td><td class="num">${x.devices || 0}</td></tr>`].concat(open(k) ? [detail(cols.length, x.common ? '<p class="small">通用字段：对所有模型生效。</p>' : `<p class="small">出现在这些模型里：</p><div>${x.models.map(id => `<span class="tag">${id} ${esc((models.get(id) || {}).name || '')}</span>`).join('')}</div>`)] : []); });
          return `<div class="toolbar">${kwInput(key, '字段名、显示名')}<span class="muted small">映射配置里候选路径的下拉选项来自这份目录</span><span class="count">共 ${list.length} 个字段名</span></div><div class="table-wrap">${A.table(cols, rows)}</div>${A.pagerKey(key, s.total, s.page, PAGE)}`;
        } },
      ];
    },
  };
  function deviceDetail(d) {
    const cat = A.cmdb.fieldCatalog();
    return `<div class="two"><div><h4>根字段</h4>${A.kv([['id', d.id], ['cmdb_id', esc(d.cmdb_id)], ['name', esc(d.name)], ['model_id', `${d.model_id} ${esc(d.model_name)}`], ['model_category', esc(d.model_category)], ['status', esc(d.status)]])}<h4>标签</h4><div>${d.tags.length ? d.tags.map(t => `<span class="tag">${esc(t)}</span>`).join('') : '<span class="muted">无</span>'}</div></div>` +
      `<div><h4>字段值（${Object.keys(d.fv).length} 个）</h4>${A.table([{ label: '字段', cls: 'mono' }, { label: '显示名' }, { label: '类型' }, { label: '值' }], Object.entries(d.fv).map(([k, v]) => { const x = cat.get(k); return `<tr><td class="mono">${esc(k)}</td><td>${esc(x ? x.label : '')}</td><td>${esc(x ? x.type : '')}</td><td>${maskVal(v)}</td></tr>`; }), { empty: '没有字段值' })}</div></div>` +
      `<h4>这台设备作为起点或终点的关系</h4>${relationsTable(A.cmdb.relationsOf(d.id))}`;
  }

  RAW.log = {
    meta: () => { const c = A.state.subs.log.connection; return [`窗口：最近 ${c.lookbackSeconds / 3600} 小时`]; },
    stats() { const f = S.log.fields; return [['字段', Object.keys(f).length], ['可聚合', Object.keys(f).filter(k => f[k].some(t => t[2])).length], ['服务（窗口内）', S.log.buckets24h.length], ['日志文档', `≥${fmtNum(S.log.hitsTotal)}`], ['响应', A.fmtBytes(S.log.fieldCapsBytes + S.log.buckets24hBytes + S.log.page2Bytes)]]; },
    tabs() {
      const sub = A.state.subs.log, c = sub.connection, ex = A.cfg(sub, 'collect').excludeServices;
      return [
        { id: 'fields', label: '字段能力', n: Object.keys(S.log.fields).length, render() {
          const key = 'log-fields', f = filterOf(key), show = !!f.showMeta;
          const list = Object.keys(S.log.fields).filter(k => (show || !k.startsWith('_')) && (!f.kw || k.includes(f.kw))).sort();
          const s = slicePage(list, key);
          const used = k => k === c.serviceField ? '<span class="badge info">服务字段</span>' : k === c.timeField ? '<span class="badge info">时间字段</span>' : (c.filters.find(x => x.key === k) ? `<span class="badge plain">过滤：${esc(k)}=${esc(c.filters.find(x => x.key === k).value)}</span>` : '<span class="muted">—</span>');
          const cols = [{ label: '字段名', cls: 'mono' }, { label: '类型', cls: 'mono' }, { label: '可搜索' }, { label: '可聚合' }, { label: '在配置里' }];
          const rows = s.rows.flatMap(k => { const k2 = `log-fields-${k}`, types = S.log.fields[k];
            return [`<tr ${rowAttr(k2, open(k2))}><td class="mono">${esc(k)}</td><td class="mono">${types.map(t => t[0]).join('、')}</td><td>${types.some(t => t[1]) ? '是' : '否'}</td><td>${types.some(t => t[2]) ? '是' : '否'}</td><td>${used(k)}</td></tr>`].concat(open(k2) ? [detail(cols.length, A.table([{ label: '类型', cls: 'mono' }, { label: '可搜索' }, { label: '可聚合' }], types.map(t => `<tr><td class="mono">${esc(t[0])}</td><td>${t[1] ? '是' : '否'}</td><td>${t[2] ? '是' : '否'}</td></tr>`)))] : []); });
          return `<div class="toolbar">${kwInput(key, '字段名')}${filtSwitch(key, 'showMeta', show, `显示全部 ${Object.keys(S.log.fields).length} 个字段`)}<span class="muted small">默认隐藏 ${Object.keys(S.log.fields).filter(k => k.startsWith('_')).length} 个以 _ 开头的元字段</span><span class="count">共 ${list.length} 个字段</span></div><div class="table-wrap">${A.table(cols, rows)}</div>${A.pagerKey(key, s.total, s.page, PAGE)}`;
        } },
        { id: 'services', label: '服务聚合', n: S.log.buckets24h.length, render() {
          const key = 'log-services', f = filterOf(key);
          const list = S.log.buckets24h.filter(([n]) => (!f.kw || n.includes(f.kw)) && (!f.list || (f.list === 'in') === A.serviceKeys().includes(A.identity.key(n))));
          const cols = [{ label: '服务名', cls: 'mono' }, { label: '窗口内文档数', cls: 'num' }, { label: '名单内' }, { label: '身份状态' }, { label: '采集配置' }];
          const rows = list.map(([n, d]) => { const k = `log-svc-${n}`, mapped = A.serviceKeys().includes(A.identity.key(n));
            return `<tr ${rowAttr(k, open(k))}><td class="mono">${esc(n)}</td><td class="num">${fmtNum(d)}</td><td>${mapped ? '是' : '否'}</td><td>${A.identityBadge(mapped ? 'mapped' : 'discovered')}</td><td>${ex.includes(n) ? '<span class="badge warn">已排除</span>' : '进入转换'}</td></tr>` + (open(k) ? detail(cols.length, `<div class="two"><div><h4>本轮的查询条件和窗口</h4>${A.kv([['索引模式', `<code class="inline">${esc(c.indexPattern)}</code>`], ['服务字段', `<code class="inline">${esc(c.serviceField)}</code>`], ['时间字段', `<code class="inline">${esc(c.timeField)}</code>`], ['过滤条件', c.filters.map(x => `<code class="inline">${esc(x.key)}=${esc(x.value)}</code>`).join(' ')], ['回看窗口', `${c.lookbackSeconds} 秒`], ['数据时间', fmt(sub.dataTime)]])}</div><div><h4>这个桶的原始响应</h4><pre class="record">${esc(JSON.stringify({ key: { service: n }, doc_count: d }))}</pre></div></div>`) : ''); });
          return `<div class="toolbar">${kwInput(key, '服务名')}${filtSelect(key, 'list', f.list, [{ v: '', label: '全部' }, { v: 'in', label: '名单内' }, { v: 'out', label: '名单外' }])}<span class="muted small">服务清单对应最近 ${c.lookbackSeconds / 3600} 小时的窗口</span></div><div class="table-wrap">${A.table(cols, rows, { empty: '没有匹配的服务' })}</div>`;
        } },
        { id: 'query', label: '查询条件', n: 6, render() {
          return `<div class="table-wrap">${A.table([{ label: '项' }, { label: '值' }], [['索引模式', c.indexPattern], ['服务字段', c.serviceField], ['时间字段', c.timeField], ['过滤条件', c.filters.map(x => `${x.key} = ${x.value}`).join('；')], ['回看窗口', `${c.lookbackSeconds} 秒（窗口 [采集时刻 − ${c.lookbackSeconds}, 采集时刻]）`], ['数据时间', fmt(sub.dataTime)]].map(([k, v]) => `<tr><td>${esc(k)}</td><td class="mono">${esc(v)}</td></tr>`))}</div>`;
        } },
      ];
    },
  };

  RAW.metric = {
    meta: () => { const p = A.state.subs.metric.params; return [`窗口：最近 ${p.lookbackSeconds / 3600} 小时`, `选择器 ${p.selectors.length} 条`]; },
    stats() { return [['指标名', A.metric.names().length], ['标签键', A.metric.labelKeys().length], ['series 行', S.metric.rows.length], ['服务', A.metric.services().length], ['模型元素', `1（${A.metric.names().length} 条指标）`], ['指标类型', '按 gauge']]; },
    tabs() {
      const sub = A.state.subs.metric, ex = A.cfg(sub, 'collect').excludeServices, label = E.metricServiceLabel({ mapping: A.cfg(sub, 'mapping') });
      return [
        { id: 'rows', label: 'series 行', n: S.metric.rows.length, render() {
          const key = 'metric-rows', f = filterOf(key);
          const list = S.metric.rows.filter(r => (!f.kw || Object.values(r).some(v => String(v).includes(f.kw))) && (!f.metric || r.__name__ === f.metric) && (!f.svc || r[label] === f.svc));
          const s = slicePage(list, key);
          const cols = [{ label: '指标名', cls: 'mono' }, { label: '服务', cls: 'mono' }, { label: 'pod', cls: 'mono' }, { label: 'container', cls: 'mono' }, { label: '其余标签' }];
          const rows = s.rows.flatMap((r, i) => { const k = `metric-row-${s.page}-${i}`;
            return [`<tr ${rowAttr(k, open(k))}><td class="mono">${esc(r.__name__)}</td><td>${esc(r[label])}</td><td>${esc(r.pod)}</td><td>${esc(r.container)}</td><td>${Object.entries(r).filter(([k2]) => !['__name__', 'pod', 'container', 'service_name', label].includes(k2)).map(([k2, v]) => `<span class="tag">${esc(k2)}=${esc(v)}</span>`).join('')}</td></tr>`].concat(open(k) ? [detail(cols.length, `<div class="two"><div><h4>全部标签键值对</h4>${A.kv(Object.entries(r).map(([k2, v]) => [esc(k2), `<span class="mono">${esc(v)}</span>`]))}</div><div><h4>这个服务名会产生的实体</h4>${(() => { const name = r[label]; if (!hasVal(name)) return '<p class="small muted">这一行没有服务名，不产生服务实体，仍计入数据集的指标名和标签。</p>'; const k2 = A.identity.key(name); return A.kv([['服务实体', `<span class="mono">${esc(k2)}</span>`], ['实体 ID', `<span class="mono">${E.entityId(A.state.settings.workspace, A.state.settings.environment, 'service', k2)}</span>`], ['has_dataset', ex.includes(name) ? '不产生（服务在排除清单里）' : `→ ${esc((A.cfg(sub, 'mapping').params || {}).datasetName || '')}`], ['身份状态', A.identityBadge(A.identity.status(k2))]]); })()}</div></div>`)] : []); });
          return `<div class="toolbar">${kwInput(key, '任意标签值')}${filtSelect(key, 'metric', f.metric, [{ v: '', label: '全部指标名' }].concat(A.metric.names().map(n => ({ v: n, label: n }))))}${filtSelect(key, 'svc', f.svc, [{ v: '', label: '全部服务' }].concat(A.metric.services().map(([n]) => ({ v: n, label: n }))))}<span class="muted small">pod、container 的值已做脱敏处理</span><span class="count">共 ${list.length} 行</span></div><div class="table-wrap">${A.table(cols, rows)}</div>${A.pagerKey(key, s.total, s.page, PAGE)}`;
        } },
        { id: 'catalog', label: '字段目录', n: A.metric.names().length + A.metric.labelKeys().length + A.metric.services().length, render() {
          const svcCount = {}; for (const r of S.metric.rows) (svcCount[r.__name__] = svcCount[r.__name__] || new Set()).add(r.service_name);
          const hasValCount = k => S.metric.rows.filter(r => hasVal(r[k])).length;
          return `<div class="three" style="padding:14px 16px">
            <div class="box"><h4>指标名（${A.metric.names().length}）</h4>${A.table([{ label: '指标名', cls: 'mono' }, { label: '覆盖的服务', cls: 'num' }], A.metric.names().map(n => `<tr><td class="mono">${esc(n)}</td><td class="num">${(svcCount[n] || new Set()).size}</td></tr>`))}</div>
            <div class="box"><h4>标签键（${A.metric.labelKeys().length}）</h4>${A.table([{ label: '标签键', cls: 'mono' }, { label: '有值的行', cls: 'num' }], A.metric.labelKeys().map(k => `<tr><td class="mono">${esc(k)}</td><td class="num">${hasValCount(k)}</td></tr>`))}</div>
            <div class="box"><h4>服务名（${A.metric.services().length}）</h4>${A.table([{ label: '服务名', cls: 'mono' }, { label: '行数', cls: 'num' }], A.metric.services().map(([n, c]) => `<tr><td class="mono">${esc(n)}</td><td class="num">${c}</td></tr>`))}</div></div>`;
        } },
        { id: 'types', label: '指标类型', n: A.metric.names().length, render() {
          return `<div class="toolbar"><span class="muted small">未开启读取指标类型，发现的 series 一律按 gauge</span></div><div class="table-wrap">${A.table([{ label: '指标名', cls: 'mono' }, { label: '类型' }, { label: '状态' }], A.metric.names().map(n => `<tr><td class="mono">${esc(n)}</td><td>${A.badge('gauge', 'plain')}</td><td><span class="badge warn">未验证</span></td></tr>`))}</div>`;
        } },
        { id: 'record', label: '采集记录', n: 1, render() {
          return `<div class="table-wrap">${A.table([{ label: '数据时间' }, { label: '结果' }, { label: '行数', cls: 'num' }, { label: '字节数', cls: 'num' }, { label: '提示' }], [`<tr><td>${fmt(sub.dataTime)}</td><td>${A.badge('成功', 'ok')}</td><td class="num">${S.metric.rows.length}</td><td class="num">${fmtNum(S.metric.rawBytes)}</td><td>指标类型元数据关闭，按 gauge</td></tr>`])}</div>`;
        } },
      ];
    },
  };

  RAW.trace = {
    meta: () => { const c = A.state.subs.trace.connection; return [`窗口：最近 ${c.lookbackSeconds / 3600} 小时`, '调用关系：由采样 trace 推导']; },
    stats() { const t = S.trace.totals, ex = A.cfg(A.state.subs.trace, 'collect').excludeServices; return [['服务', S.trace.services.length], ['进入转换', S.trace.services.length - ex.length], ['依赖聚合', `${S.trace.dependencies.length} 条`], ['采样 trace', fmtNum(t.traces)], ['提示', 10]]; },
    tabs() {
      const sub = A.state.subs.trace, ex = A.cfg(sub, 'collect').excludeServices, c = sub.connection;
      return [
        { id: 'services', label: '服务清单', n: S.trace.services.length, render() {
          const cols = [{ label: '服务名', cls: 'mono' }, { label: '身份状态' }, { label: '是否排除' }, { label: '采样条数', cls: 'num' }, { label: '到上限' }];
          const rows = A.trace.serviceRows().map(s => { const k = `trace-svc-${s.name}`, mapped = A.serviceKeys().includes(A.identity.key(s.name)), p = S.trace.perService[s.name];
            return `<tr ${rowAttr(k, open(k))}><td class="mono">${esc(s.name)}</td><td>${ex.includes(s.name) ? '<span class="muted">—</span>' : A.identityBadge(mapped ? 'mapped' : 'discovered')}</td><td>${ex.includes(s.name) ? '<span class="badge warn">是</span>' : '否'}</td><td class="num">${p ? fmtNum(p.traces) : '—'}</td><td>${p && p.atLimit ? '<span class="badge warn">是</span>' : p ? '否' : '—'}</td></tr>` + (open(k) ? detail(cols.length, `<div class="two"><div><h4>原始记录</h4><pre class="record">${esc(JSON.stringify({ name: s.name }))}</pre></div><div><h4>本次采样</h4>${A.kv([['采样条数', p ? fmtNum(p.traces) : '未采样（在排除清单里）'], ['span 数', p ? fmtNum(p.spans) : '—'], ['字节', p ? A.fmtBytes(p.bytes) : '—'], ['到上限', p && p.atLimit ? `是（上限 ${c.traceLimitPerService} 条，拓扑可能不完整）` : '否']])}</div></div>`) : ''); });
          return `<div class="table-wrap">${A.table(cols, rows)}</div>`;
        } },
        { id: 'deps', label: '依赖聚合', n: S.trace.dependencies.length, render() {
          return `<div class="empty"><div class="big">无数据</div><div>依赖聚合接口没有返回数据（24 小时、7 天、30 天三个窗口均为 0 条）。调用关系改由逐服务采样 trace 推导。</div></div>`;
        } },
        { id: 'traces', label: '采样 trace', n: S.trace.sampleTraces.length, render() {
          const key = 'trace-traces', f = filterOf(key);
          const list = S.trace.sampleTraces.filter(t => (!f.kw || t[0].includes(f.kw)) && (!f.svc || t[2].includes(f.svc)));
          const s = slicePage(list, key);
          const cols = [{ label: 'traceID', cls: 'mono' }, { label: 'span 数', cls: 'num' }, { label: '涉及的服务' }, { label: '开始时间' }, { label: '被多个服务重复返回' }];
          const rows = s.rows.flatMap(t => { const k = `trace-tr-${t[0]}`;
            return [`<tr ${rowAttr(k, open(k))}><td class="mono">${esc(t[0].slice(0, 16))}…</td><td class="num">${t[1]}</td><td>${t[2].map(x => `<span class="tag">${esc(x)}</span>`).join('')}</td><td>${fmt(t[3])}</td><td>${t[5].length > 1 ? `是（${t[5].length} 个服务）` : '否'}</td></tr>`].concat(open(k) ? [detail(cols.length, A.kv([['span.kind 分布', Object.entries(t[4]).map(([k2, v]) => `${esc(k2)} ${v}`).join('，')], ['查询它的服务', t[5].map(x => `<span class="tag">${esc(x)}</span>`).join('')], ['traceID', `<span class="mono">${esc(t[0])}</span>`]]))] : []); });
          return `<div class="toolbar">${kwInput(key, 'traceID')}${filtSelect(key, 'svc', f.svc, [{ v: '', label: '全部服务' }].concat(S.trace.services.map(n => ({ v: n, label: n }))))}<span class="muted small">原始层只保存每个服务最近 20 条 trace 的摘要（共 ${S.trace.sampleTraces.length} 条），完整数据以 Jaeger 为准</span><span class="count">共 ${list.length} 条</span></div><div class="table-wrap">${A.table(cols, rows)}</div>${A.pagerKey(key, s.total, s.page, PAGE)}`;
        } },
        { id: 'hints', label: '采集提示', n: 10, render() {
          const hints = E.convert('trace', S, sub, A.state.settings, null).hints;
          return `<div class="toolbar"><span class="muted small">转换阶段按规则计算的提示，说明这批 trace 的局限</span></div><div class="table-wrap">${A.table([{ label: '级别' }, { label: '内容' }, { label: '涉及的服务' }, { label: '类型', cls: 'mono' }], hints.map(h => `<tr><td>${A.levelBadge(h.level)}</td><td>${esc(h.text)}</td><td class="mono">${esc(h.object)}</td><td class="mono">${esc(h.type)}</td></tr>`))}</div>`;
        } },
      ];
    },
  };

  RAW.alert = {
    meta: () => [`游标 ${fmt(A.state.subs.alert.dataTime)}`],
    stats() { const eps = new Set(S.alert.events.map(e => `${e[1]}:${e[7]}:${e[5]}`)).size; return [['当前事件', S.alert.activeTotal], ['历史事件', fmtNum(S.alert.events.length)], ['episode', fmtNum(eps)], ['规则', A.alert.rules().length]]; },
    tabs() {
      const sub = A.state.subs.alert, ex = A.cfg(sub, 'collect').excludeRules;
      return [
        { id: 'active', label: '当前事件', n: S.alert.activeTotal, render() {
          return `<div class="empty"><div class="big">当前没有活跃告警</div><div>活跃告警显示在这里；触发过并已处理的告警在“历史事件”里。</div></div>`;
        } },
        { id: 'history', label: '历史事件', n: S.alert.events.length, render() {
          const key = 'alert-history', f = filterOf(key), rules = A.alert.rules();
          const list = S.alert.events.filter(e => (!f.kw || String(e[0]).includes(f.kw) || e[2].includes(f.kw)) && (!f.rule || String(e[1]) === f.rule) && (!f.st || (e[4] === 1 ? 'recovered' : 'active') === f.st) && (!f.sev || String(e[3]) === f.sev)).sort((a, b) => b[0] - a[0]);
          const s = slicePage(list, key);
          const cols = [{ label: '事件 id', cls: 'mono' }, { label: '规则名称' }, { label: '级别' }, { label: '状态' }, { label: '触发时间' }, { label: '恢复时间' }, { label: '服务标签' }];
          const rows = s.rows.flatMap(e => { const k = `alert-ev-${e[0]}`, rec = e[4] === 1, tags = A.alert.tagsOf(e);
            return [`<tr ${rowAttr(k, open(k))}><td class="mono">${e[0]}</td><td>${esc(e[2])}${ex.includes(String(e[1])) ? ' <span class="badge warn">规则已排除</span>' : ''}</td><td>${e[3]}</td><td>${rec ? A.badge('已恢复', 'ok') : A.badge('未恢复', 'warn')}</td><td>${fmt(e[5])}</td><td>${rec ? fmt(e[6]) : '—'}</td><td>${tags[1].service ? `<span class="mono">${esc(tags[1].service)}</span>` : '<span class="muted">无</span>'}</td></tr>`].concat(open(k) ? [detail(cols.length, eventDetail(e))] : []); });
          return `<div class="toolbar">${kwInput(key, '事件 id、规则名称')}${filtSelect(key, 'rule', f.rule, [{ v: '', label: '全部规则' }].concat(rules.map(r => ({ v: r.id, label: r.name }))))}${filtSelect(key, 'st', f.st, [{ v: '', label: '全部状态' }, { v: 'recovered', label: '已恢复' }, { v: 'active', label: '未恢复' }])}${filtSelect(key, 'sev', f.sev, [{ v: '', label: '全部级别' }, { v: '1', label: '1 级' }, { v: '2', label: '2 级' }, { v: '3', label: '3 级' }])}<span class="count">共 ${fmtNum(list.length)} 条</span></div><div class="table-wrap">${A.table(cols, rows)}</div>${A.pagerKey(key, s.total, s.page, PAGE)}`;
        } },
        { id: 'catalog', label: '字段目录', n: S.alert.keys.length, render() {
          const tagCount = {}; for (const ev of S.alert.events) for (const k of A.alert.tagsOf(ev)[0]) tagCount[k] = (tagCount[k] || 0) + 1;
          const typeOf = k => ({ id: 'integer', rule_id: 'integer', severity: 'integer', is_recovered: 'integer', trigger_time: 'integer（秒）', recover_time: 'integer（秒）', rule_name: 'string', hash: 'string', tags: 'string（JSON）', tags_map: 'object' }[k] || '—');
          return `<div class="two" style="padding:14px 16px"><div class="box"><h4>根字段（${S.alert.keys.length}）</h4>${A.table([{ label: '字段', cls: 'mono' }, { label: '类型', cls: 'mono' }], S.alert.keys.map(k => `<tr><td class="mono">${esc(k)}</td><td class="mono">${esc(typeOf(k))}</td></tr>`))}</div><div class="box"><h4>标签键（${Object.keys(tagCount).length}）</h4>${A.table([{ label: '标签键', cls: 'mono' }, { label: '出现的事件', cls: 'num' }], Object.entries(tagCount).sort((a, b) => b[1] - a[1]).map(([k, v]) => `<tr><td class="mono">${esc(k)}</td><td class="num">${fmtNum(v)}</td></tr>`))}</div></div>`;
        } },
      ];
    },
  };
  function eventDetail(e) {
    const tags = A.alert.tagsOf(e);
    const twins = S.alert.events.filter(x => x !== e && x[1] === e[1] && x[7] === e[7] && x[5] === e[5]);
    const known = { id: e[0], rule_id: e[1], rule_name: e[2], severity: e[3], is_recovered: e[4], trigger_time: e[5], recover_time: e[6], hash: e[7] };
    return `<div class="two"><div><h4>${S.alert.keys.length} 个根字段</h4><div class="table-wrap" style="max-height:260px">${A.table([{ label: '字段', cls: 'mono' }, { label: '值' }], S.alert.keys.map(k => `<tr><td class="mono">${esc(k)}</td><td>${known[k] === undefined ? '<span class="muted">—</span>' : esc(String(known[k]))}</td></tr>`))}</div></div><div><h4>解析后的标签（${tags[0].length} 个键）</h4>${A.kv(Object.entries(tags[1]).map(([k, v]) => [esc(k), `<span class="mono">${esc(v)}</span>`]))}<h4>同一 episode 的另一条记录</h4>${twins.length ? twins.map(x => `<p class="small">事件 <b>${x[0]}</b>：${x[4] === 1 ? '已恢复' : '未恢复'}记录，恢复时间 ${x[6] ? fmt(x[6]) : '0'}</p>`).join('') : '<p class="small muted">只有这一条记录</p>'}<h4>事件在夜莺的地址</h4><p class="small mono">${esc(A.state.subs.alert.connection.url)}/alert-his-events/${e[0]}</p></div></div>`;
  }

  // ---------- 发现页 ----------
  A.pages._discover = sys => {
    const src = sys.id, sub = A.state.subs[src];
    if (sub.status === 'unconfigured') return firstTimePage(sys);
    if (sub.status !== 'collected') return notCollectedPage(sys);
    const busy = A.state.ui.busy && A.state.ui.busy.src === src ? A.state.ui.busy : null;
    const D = RAW[src], tabs = D.tabs();
    const tab = tabs.find(t => t.id === A.state.ui.tab['raw-' + src]) || tabs[0];
    const actions = A.btn('连接设置', 'open-connection', { data: { src }, disabled: !A.can('conn'), title: A.can('conn') ? '' : '当前角色不能配置连接' }) +
      (src === 'metric' ? A.btn('采集参数', 'open-params', { disabled: !A.can('conn') }) : '') +
      A.btn(busy && !busy.done ? '采集中…' : '立即采集', 'collect-now', { kind: 'primary', data: { src }, disabled: !A.can('collect') || !!(busy && !busy.done), title: A.can('collect') ? '' : '当前角色不能手动采集' });
    const head = A.pageHead(`${esc(sys.title)} · 发现`, [A.target(), `数据时间 <b>${fmt(sub.dataTime)}</b>`, sub.collectError ? '<span class="badge err">上次采集失败</span>' : `上次采集成功${sub.collectSeconds ? '，用时 ' + A.fmtSec(sub.collectSeconds) : ''}`].concat(D.meta().map(x => esc(x))), actions);
    const progress = busy ? `<div class="card"><div class="card-title"><span>采集进度</span><span class="desc">只刷新 ${esc(sys.title)} 的原始数据，不触发合成和写入</span>${busy.done ? `<span class="spacer"></span>${A.btn('知道了', 'dismiss-collect', { size: 'sm' })}` : ''}</div><ul class="steps">${busy.steps.map(s => `<li><span class="st ${s.st}"></span><span class="name">${esc(s.name)}</span><span class="res">${esc(s.res || '')}</span></li>`).join('')}</ul>${busy.done ? A.alertBox(busy.failed ? 'error' : 'success', busy.failed ? '这次采集失败' : '采集成功', `<p>${busy.failed ? '原始数据仍为上一次成功采集的那份，本轮同步不会合成、不会写入。' : `原始数据已整体替换，数据时间更新为 ${fmt(sub.dataTime)}。之前的试算结果已标为过期。`}</p>`) : ''}</div>` : '';
    const error = sub.collectError && !busy ? A.alertBox('error', `上次采集失败：${esc(sub.collectError)}`, '<p>原始数据仍为上一次成功采集的那份。请检查连接设置后重试“立即采集”。</p>') : '';
    return head + progress + error + `<div class="stats">${D.stats().map(([k, v]) => `<span class="stat">${esc(k)} <b>${esc(v)}</b></span>`).join('')}</div>` +
      `<div class="card flush">${A.tabs(tabs.map(t => ({ id: t.id, label: t.label, n: t.n })), tab.id, 'raw-tab', { sub: true })}<div style="padding:0 0 4px">${tab.render()}</div></div>`;
  };
  A.on('raw-tab', el => { A.state.ui.tab['raw-' + A.uiRoute.page] = el.dataset.tab; A.state.ui.open = {}; A.render(); });
})();
