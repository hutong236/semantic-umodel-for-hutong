/* pages-config.js：五个子系统的“整理”页——采集配置和映射配置。
   页面定义见各子系统的 *-ui.md 第 3、4 节；映射配置的统一结构见 model-adaptation.md 第 3 节。
   四个页签固定为：实体映射、字段映射、关系映射、转换预览；实体类型和关系元素的下拉选项从当前模型读。 */
(function () {
  'use strict';
  const A = window.APP, S = A.S, M = A.M, E = A.E, esc = A.esc;
  const fmt = A.fmtTime, fmtNum = A.fmtNum, hasVal = E.hasVal;
  const { rowAttr, detail, open, filterOf, kwInput, filtSelect, filtSwitch, slicePage, PAGE } = A.ui;
  const canCfg = () => A.can('cfg');
  const dis = () => !canCfg();
  const kindName = k => E.KIND_LABEL[k] || k;
  const mask = v => String(v) === '<已脱敏>' ? '（已脱敏）' : String(v);

  // ---------- 公共小片段 ----------
  const NONE_OPT = { v: '', label: '不转换' };
  const entityOpts = () => Object.entries(M.entitySets).map(([k, es]) => ({ v: k, label: `${es.label} ${es.name}` }));
  const entityTypeOpts = () => [NONE_OPT].concat(entityOpts());
  const kindOf = (sub, record) => E.entityTypeFor(A.cfg(sub, 'mapping'), record);
  const svcEntry = (sub, name) => ((A.cfg(sub, 'mapping').fields || {}).service || []).find(x => x.name === name) || null;
  const relEntry = (sub, from) => ((A.cfg(sub, 'mapping').relations || [])).find(r => r.from === from) || null;
  const callMarkers = sub => { const r = relEntry(sub, 'callEdge'); return (r && r.params && r.params.healthCheckMarkers) || []; };
  const alertLabels = sub => E.serviceLabelKeys({ mapping: A.cfg(sub, 'mapping') });
  const metricLabel = sub => E.metricServiceLabel({ mapping: A.cfg(sub, 'mapping') });
  const dsName = sub => ((A.cfg(sub, 'mapping').params || {}).datasetName) || '';
  const evTpl = sub => { for (const r of A.cfg(sub, 'mapping').relations || []) { const a = (r.attrs || {}).evidence_url; if (a && a.template) return a.template; } return ''; };

  // ---------- 编辑草稿的控件：data-part=draft 写回当前子系统正在编辑的草稿 ----------
  const dInput = (part, value, bind, opt) => { opt = opt || {}; return A.input(value, opt.action || 'draft-change', { bind, data: Object.assign({ part: 'draft', draft: part }, opt.data), disabled: opt.disabled || dis(), type: opt.type, placeholder: opt.placeholder, mono: opt.mono, list: opt.list, focus: opt.focus, instant: opt.instant }); };
  const dSelect = (part, value, bind, options, opt) => { opt = opt || {}; return A.select(options, value, 'draft-change', { data: Object.assign({ part: 'draft', draft: part, bind }, opt.data), disabled: opt.disabled || dis() }); };
  const dSwitch = (part, checked, bind, label, opt) => { opt = opt || {}; return A.switch(checked, 'draft-change', { data: Object.assign({ part: 'draft', draft: part, bind }, opt.data), label: label || '', disabled: opt.disabled || dis() }); };
  const readonlySwitch = checked => A.switch(checked, 'noop', { disabled: true });
  A.on('draft-change', () => A.render());
  const draftSub = src => { const sub = A.state.subs[src]; return Object.assign({}, sub, { collect: A.cfg(sub, 'collect'), mapping: A.cfg(sub, 'mapping'), params: (sub.draft && sub.draft.params) || sub.params }); };
  const preview = src => { try { return E.convert(src, S, draftSub(src), A.state.settings, null); } catch (err) { return null; } };
  A.draftSub = draftSub; A.preview = preview;
  const checkbox = (checked, action, data, label) => `<input type="checkbox" name="pick" ${checked ? 'checked' : ''} ${dis() ? 'disabled' : ''} aria-label="${esc(label || '选择这一项')}" data-action="${action}" ${Object.keys(data).map(k => `data-${k}="${esc(data[k])}"`).join(' ')}>`;

  // ---------- 页头：数据时间、保存时间、未保存提示、保存后的下一步 ----------
  function configHead(sys, view, meta, actions, extra) {
    const sub = A.state.subs[sys.id], part = view === 'collect' ? 'collect' : 'mapping';
    const dirty = A.isDirty(sub, part), note = A.state.ui.savedNote;
    const next = `<a href="#/${sys.id}/mapping">去映射配置</a><a href="#/${sys.id}/input" style="margin-left:12px">去试算</a>`;
    let bar = '';
    if (dirty) bar = A.alertBox('warn', '有未保存的修改', `<p class="small">页面上的取值情况、预览和计数按正在编辑的内容计算。${canCfg() ? `点“保存”生效，或 ${A.btn('放弃修改', 'discard-draft', { size: 'sm', kind: 'ghost', data: { src: sys.id } })}` : '当前角色只能查看，不能修改。'}</p>`);
    else if (note && note.src === sys.id && note.part === part) bar = A.alertBox('success', esc(note.msg), `<p class="small">下一步：${next}</p>`);
    return A.pageHead(`${esc(sys.title)} · ${view === 'collect' ? '整理 · 采集配置' : '整理 · 映射配置'}`, meta, actions) + (extra || '') + bar;
  }
  const savedText = (sub, part) => sub.savedAt[part] ? `上次保存 ${fmt(sub.savedAt[part])}` : '还没有保存过';
  const saveBtn = (label, action, src, opt) => A.btn(label, action, Object.assign({ kind: 'primary', data: { src }, disabled: !canCfg(), title: canCfg() ? '' : '当前角色不能修改配置' }, opt || {}));

  // ---------- 采集配置 ----------
  function cmdbFiltered(f) {
    const ctx = E.cmdbContext(S);
    return S.cmdb.devices.filter(d => (!f.kw || String(d.id).includes(f.kw) || d.name.includes(f.kw) || d.cmdb_id.includes(f.kw)) && (!f.model || String(d.model_id) === f.model) && (!f.cat || d.model_category === f.cat)).sort((a, b) => a.id - b.id);
  }
  function cmdbCollect(sys) {
    const sub = A.state.subs[sys.id], c = A.cfg(sub, 'collect'), mapping = A.cfg(sub, 'mapping'), ctx = E.cmdbContext(S);
    const key = 'cmdb-collect', f = filterOf(key), inc = new Set(c.include);
    const list = cmdbFiltered(f), s = slicePage(list, key);
    const selected = c.include.map(id => ctx.byId.get(id)).filter(Boolean), missing = c.include.filter(id => !ctx.byId.has(id));
    const byKind = {}; for (const d of selected) { const k = E.classify(d, mapping).kind || 'none'; if (k !== 'none') byKind[k] = (byKind[k] || 0) + 1; }
    let both = 0; const partial = [];
    for (const [id, type, a, b] of S.cmdb.relations) { const ha = inc.has(a), hb = inc.has(b); if (ha && hb) both++; else if (ha || hb) partial.push({ id, type, inside: ha ? a : b, outside: ha ? b : a }); }
    const cols = [{ label: '', cls: 'col-check' }, { label: 'id', cls: 'mono' }, { label: '名称' }, { label: '模型' }, { label: '类别', cls: 'mono' }, { label: '实体类型', cls: 'nowrap' }];
    const rows = s.rows.map(d => { const k = E.classify(d, mapping).kind; return `<tr><td class="col-check">${checkbox(inc.has(d.id), 'toggle-include', { id: d.id }, `选择设备 ${d.name}（id ${d.id}）`)}</td><td class="mono">${d.id}</td><td>${esc(d.name)}</td><td>${d.model_id} ${esc(d.model_name)}</td><td class="mono">${esc(d.model_category)}</td><td>${k ? A.kindBadge(k) : '<span class="badge plain">不转换</span>'}</td></tr>`; });
    const models = ctx.modelById, cats = A.cmdb.categories();
    const modelOpts = [{ v: '', label: '全部模型' }].concat(E.unique(S.cmdb.devices.map(d => d.model_id)).sort((a, b) => a - b).map(id => ({ v: String(id), label: `${id} ${(models.get(id) || {}).name || ''}` })));
    const catOpts = [{ v: '', label: '全部类别' }].concat(Array.from(cats.values()).filter(x => x.devices).map(x => ({ v: x.code, label: x.code })));
    const kindLine = Object.keys(byKind).map(k => `${kindName(k)} ${byKind[k]}`).join('、') || '还没有勾选';
    const head = configHead(sys, 'collect', [A.target(), `数据时间 <b>${fmt(sub.dataTime)}</b>`, savedText(sub, 'collect')],
      saveBtn('保存', 'save-collect', sys.id, { disabled: !canCfg() || (!A.isDirty(sub, 'collect') && !!sub.savedAt.collect) }),
      A.alertBox('info', '采集配置只选对象，不选字段', '<p class="small">这里只选进入转换的设备；用哪些字段在映射配置里设置。</p>'));
    const left = `<div class="card flush"><div class="toolbar">${kwInput(key, 'id、名称、业务编号')}${filtSelect(key, 'model', f.model, modelOpts)}${filtSelect(key, 'cat', f.cat, catOpts)}<span class="sep"></span>${A.btn('勾选筛选结果', 'include-filtered', { size: 'sm', disabled: dis() })}${A.btn('取消勾选筛选结果', 'uninclude-filtered', { size: 'sm', disabled: dis() })}<span class="count">共 ${list.length} 台</span></div>` +
      `<div class="table-wrap">${A.table(cols, rows, { empty: '没有匹配的设备' })}</div>${A.pagerKey(key, s.total, s.page, PAGE)}</div>`;
    const typeName = code => (ctx.rtypeName.get(code) || code);
    const aside = `<div class="aside"><div class="card"><h2>已选设备 <span class="count">${c.include.length} 台</span></h2><p class="small">${Object.keys(byKind).map(k => `${kindName(k)} ${byKind[k]}`).join('、') || '还没有勾选设备'}</p>
      <ul class="list">${selected.sort((a, b) => a.id - b.id).map(d => { const k = E.classify(d, mapping).kind; return `<li>${k ? A.kindBadge(k) : '<span class="badge plain">不转换</span>'} ${d.id} ${esc(d.name)} <span class="x" data-action="remove-include" data-id="${d.id}" title="移除">×</span></li>`; }).join('') || '<li class="muted">还没有勾选设备</li>'}</ul>
      ${missing.length ? A.alertBox('warn', '', `<p class="small">设备 ${missing.join('、')} 已不在 CMDB 里。允许保存，转换时跳过它们。</p>`) : ''}</div>
      <div class="card"><h2>相关关系 <span class="count">${both + partial.length} 条</span></h2><div class="kv"><span>两端都在范围内</span><b>${both}</b></div><div class="kv"><span>另一端不在范围内</span><b>${partial.length}</b></div>
      ${partial.slice(0, 8).map(p => `<p class="small">${esc(typeName(p.type))}：${esc(ctx.byId.get(p.inside).name)} <span class="muted">→ ${esc((ctx.byId.get(p.outside) || {}).name || p.outside)}（设备 ${p.outside} 不在采集范围内，转换时跳过这条关系）</span></p>`).join('')}${partial.length > 8 ? `<p class="small muted">还有 ${partial.length - 8} 条</p>` : ''}</div></div>`;
    return head + `<div class="split">${left}${aside}</div>`;
  }
  function serviceCollect(sys) {
    const src = sys.id, sub = A.state.subs[src], c = A.cfg(sub, 'collect'), key = src + '-collect', f = filterOf(key);
    const rowsSrc = src === 'log' ? S.log.buckets24h.map(([n, d]) => [n, d]) : src === 'metric' ? A.metric.services() : A.trace.serviceRows().map(x => [x.name, (S.trace.perService[x.name] || {}).traces || 0]);
    const list = rowsSrc.filter(([n]) => !f.kw || n.includes(f.kw));
    const ex = new Set(c.excludeServices), conv = preview(src), rel = (conv && conv.summary.relations) || {};
    const included = rowsSrc.filter(([n]) => !ex.has(n));
    const keys = A.cr().serviceKeys || [];
    const mapped = included.filter(([n]) => keys.includes(A.identity.key(n))).length;
    const countLabel = { log: '窗口内文档数', metric: '行数', trace: '采样条数' }[src];
    const cols = [{ label: '', cls: 'col-check' }, { label: '服务名', cls: 'mono' }, { label: countLabel, cls: 'num' }, { label: '名单内' }, { label: '身份状态' }].concat(src === 'trace' ? [{ label: '到上限' }] : []);
    const rows = list.map(([n, d]) => { const k = A.identity.key(n), inList = keys.includes(k), p = S.trace.perService[n];
      return `<tr><td class="col-check">${checkbox(!ex.has(n), 'toggle-service', { name: n }, `选择服务 ${n}`)}</td><td class="mono">${esc(n)}</td><td class="num">${fmtNum(d)}</td><td>${inList ? '是' : '否'}</td><td>${A.identityBadge(inList ? 'mapped' : 'discovered')}</td>${src === 'trace' ? `<td>${p && p.atLimit ? '<span class="badge warn">是</span>' : '否'}</td>` : ''}</tr>`; });
    const relLines = Object.keys(rel).map(t => `<div class="kv"><span>${t}</span><b>${rel[t]}</b></div>`).join('');
    const hd = relEntry(sub, 'serviceHasDataset');
    const head = configHead(sys, 'collect', [A.target(), `数据时间 <b>${fmt(sub.dataTime)}</b>`, savedText(sub, 'collect')].concat(src === 'log' ? [`窗口：最近 ${sub.connection.lookbackSeconds / 3600} 小时`] : []),
      saveBtn('保存', 'save-collect', src, { disabled: !canCfg() || (!A.isDirty(sub, 'collect') && !!sub.savedAt.collect) }),
      A.alertBox('info', '采集配置只选对象，不选字段', `<p class="small">${src === 'metric' ? '这里只选进入转换的服务；要减少指标，在“发现”页修改采集参数。' : ''}排除在转换时生效，保存后重新试算即可。</p>${src === 'log' ? '<p class="small">服务名与名单对不上时，在设置的合成规则里添加别名。</p>' : ''}`));
    const left = `<div class="card flush"><div class="toolbar">${kwInput(key, '服务名')}${filtSelect(key, 'list', f.list, [{ v: '', label: '全部' }, { v: 'in', label: '名单内' }, { v: 'out', label: '名单外' }])}<span class="count">共 ${list.length} 个服务</span></div><div class="table-wrap">${A.table(cols, rows, { empty: '没有匹配的服务' })}</div></div>`;
    const hdText = hd?.type && hd.enabled !== false ? '已开启' : '已在映射配置里关闭';
    const aside = `<div class="aside"><div class="card"><h2>已排除 <span class="count">${c.excludeServices.length}</span></h2><ul class="list">${c.excludeServices.map(n => `<li><span class="mono">${esc(n)}</span> <span class="x" data-action="remove-exclude" data-name="${esc(n)}" title="取消排除">×</span></li>`).join('') || '<li class="muted">（无）</li>'}</ul></div>
      <div class="card"><h2>进入转换的服务 <span class="count">${included.length} 个</span></h2><p class="small">其中在名单内 ${mapped} 个${src === 'trace' ? '；以排除的服务为起点或终点的调用关系一并跳过' : ''}</p><h4>相关关系预览</h4>${relLines || '<p class="small muted">没有关系</p>'}<p class="small muted">contains 来自合成规则里的服务名单和应用设备，has_dataset ${hdText}${src === 'trace' ? '，calls 由采样的 trace 推导' : ''}</p></div></div>`;
    return head + `<div class="split">${left}${aside}</div>`;
  }
  function alertCollect(sys) {
    const src = sys.id, sub = A.state.subs[src], c = A.cfg(sub, 'collect'), key = 'alert-collect', f = filterOf(key);
    const rules = A.alert.rules().filter(r => !f.kw || r.name.includes(f.kw) || r.id === f.kw);
    const ex = new Set(c.excludeRules), conv = preview('alert'), sm = (conv && conv.summary) || {};
    const cols = [{ label: '', cls: 'col-check' }, { label: '规则（rule_id）', cls: 'mono' }, { label: '规则名称' }, { label: '级别', cls: 'num' }, { label: '告警（episode）', cls: 'num' }, { label: '带服务标签', cls: 'num' }];
    const rows = rules.map(r => `<tr><td class="col-check">${checkbox(!ex.has(r.id), 'toggle-rule', { rule: r.id }, `选择规则 ${r.name}`)}</td><td class="mono">${esc(r.id)}</td><td>${esc(r.name)}</td><td class="num">${r.severity}</td><td class="num">${fmtNum(r.episodes.size)}</td><td class="num">${fmtNum(r.svcEpisodes.size)}</td></tr>`);
    const included = A.alert.rules().filter(r => !ex.has(r.id));
    const head = configHead(sys, 'collect', [A.target(), `数据时间 <b>${fmt(sub.dataTime)}</b>`, savedText(sub, 'collect'), `原始层 ${fmtNum(S.alert.events.length)} 条事件`],
      saveBtn('保存', 'save-collect', src, { disabled: !canCfg() || (!A.isDirty(sub, 'collect') && !!sub.savedAt.collect) }),
      A.alertBox('info', '采集配置只选对象，不选字段', '<p class="small">排除在转换时生效，作用于原始层的全部事件。规则按 rule_id 识别，修改规则名称不影响排除。</p>'));
    const left = `<div class="card flush"><div class="toolbar">${kwInput(key, '规则名称或 rule_id')}<span class="count">共 ${rules.length} 个规则</span></div><div class="table-wrap">${A.table(cols, rows, { empty: '没有匹配的规则' })}</div></div>`;
    const aside = `<div class="aside"><div class="card"><h2>已排除的规则 <span class="count">${c.excludeRules.length}</span></h2><ul class="list">${c.excludeRules.map(r => `<li><span class="mono">${esc(r)}</span> ${esc((A.alert.rules().find(x => x.id === r) || {}).name || '（原始数据里没有出现过）')} <span class="x" data-action="remove-exclude" data-rule="${esc(r)}" title="取消排除">×</span></li>`).join('') || '<li class="muted">（无）</li>'}</ul></div>
      <div class="card"><h2>进入转换的告警 <span class="count">${fmtNum(sm.alerts || 0)} 个</span></h2><p class="small">来自 ${included.length} 个规则，其中已恢复 ${fmtNum(sm.recovered || 0)} 个</p><h4>相关关系预览</h4><div class="kv"><span>affects</span><b>${fmtNum((sm.relations && sm.relations.affects) || 0)}</b></div><p class="small muted">没有服务标签的告警不关联服务。</p></div></div>`;
    return head + `<div class="split">${left}${aside}</div>`;
  }
  const COLLECT = { cmdb: cmdbCollect, alert: alertCollect, log: serviceCollect, metric: serviceCollect, trace: serviceCollect };
  A.pages._collect = sys => COLLECT[sys.id](sys);
  const saveMsg = src => {
    const sub = A.state.subs[src], c = A.cfg(sub, 'collect');
    if (src === 'cmdb') return `已保存，共 ${c.include.length} 台`;
    if (src === 'alert') return `已保存，${A.alert.rules().filter(r => !c.excludeRules.includes(r.id)).length} 个规则进入转换`;
    const known = src === 'log' ? S.log.buckets24h.map(b => b[0]) : src === 'metric' ? A.metric.services().map(x => x[0]) : S.trace.services;
    return `已保存，${known.filter(n => !c.excludeServices.includes(n)).length} 个服务进入转换`;
  };
  A.on('save-collect', el => A.saveConfig(el.dataset.src, 'collect', saveMsg(el.dataset.src)));
  A.on('toggle-include', el => { const sub = A.state.subs.cmdb, id = Number(el.dataset.id); A.edit(sub, 'collect', o => { o.include = el.checked ? o.include.concat(id).sort((a, b) => a - b) : o.include.filter(x => x !== id); }); A.render(); });
  A.on('remove-include', el => { const sub = A.state.subs.cmdb, id = Number(el.dataset.id); A.edit(sub, 'collect', o => { o.include = o.include.filter(x => x !== id); }); A.render(); });
  A.on('include-filtered', () => { const sub = A.state.subs.cmdb, ids = cmdbFiltered(filterOf('cmdb-collect')).map(d => d.id); A.edit(sub, 'collect', o => { o.include = E.unique(o.include.concat(ids)).sort((a, b) => a - b); }); A.render(); });
  A.on('uninclude-filtered', () => { const sub = A.state.subs.cmdb, ids = new Set(cmdbFiltered(filterOf('cmdb-collect')).map(d => d.id)); A.edit(sub, 'collect', o => { o.include = o.include.filter(x => !ids.has(x)); }); A.render(); });
  A.on('toggle-service', el => { const sub = A.state.subs[A.uiRoute.page], n = el.dataset.name; A.edit(sub, 'collect', o => { o.excludeServices = el.checked ? o.excludeServices.filter(x => x !== n) : E.unique(o.excludeServices.concat(n)); }); A.render(); });
  A.on('toggle-rule', el => { const sub = A.state.subs.alert, r = el.dataset.rule; A.edit(sub, 'collect', o => { o.excludeRules = el.checked ? o.excludeRules.filter(x => x !== r) : E.unique(o.excludeRules.concat(r)); }); A.render(); });
  A.on('remove-exclude', el => { const sub = A.state.subs[A.uiRoute.page]; A.edit(sub, 'collect', o => { if (el.dataset.rule) o.excludeRules = o.excludeRules.filter(x => x !== el.dataset.rule); else o.excludeServices = o.excludeServices.filter(x => x !== el.dataset.name); }); A.render(); });

  // ---------- 映射配置：CMDB ----------
  const statHtml = (stat, n) => (stat.paths.length ? `<b>${stat.count}</b> / ${n} 台有值` : '<span class="muted">没有候选路径</span>') + (stat.example ? `<div class="muted small">例：${esc(mask(stat.example))}</div>` : '');
  const statusHtml = stat => stat.missing.length ? `<span class="badge warn">部分设备没有这个字段</span><div class="muted small">${stat.missing.length} 台设备在 CMDB 里没有这个字段，同步后是空的</div>` : stat.paths.length ? '<span class="badge ok">正常</span>' : '<span class="badge warn">没有配候选路径，同步后是空的</span>';
  function scopeDevices(inc, mapping) { return S.cmdb.devices.filter(d => inc.has(d.id)).map(d => ({ d, kind: E.classify(d, mapping).kind })); }
  function cmdbPaths(part, e, kind, i) {
    const pathBtn = (label, action, j, dir, disabled) => A.btn(label, action, { size: 'xs', kind: 'ghost', disabled: dis() || disabled, data: { kind, i, j, dir } });
    return `<div class="paths">${e.paths.map((p, j) => `<div class="path">${dInput(part, p, `fields.${kind}.${i}.paths.${j}`, { action: 'path-typed', instant: true, mono: true, list: 'dl-cmdb-paths', data: { kind, i, j } })}${pathBtn('↑', 'path-move', j, -1, j === 0)}${pathBtn('↓', 'path-move', j, 1, j === e.paths.length - 1)}${A.btn('×', 'path-del', { size: 'xs', kind: 'ghost', disabled: dis(), data: { kind, i, j }, title: '删除这条候选路径' })}</div>`).join('')}${A.btn('+ 添加候选路径', 'path-add', { size: 'xs', kind: 'ghost', disabled: dis(), data: { kind, i } })}</div>`;
  }
  // 产品固定项：应用的 app_code、服务的 service_key 必填且不能删除（cmdb-engineering.md 第 222 行）。
  // 这是界面约束，不写进映射配置，配置里只用 required 表达必填
  const LOCKED_FIELD = { application: 'app_code', service: 'service_key' };
  function fieldTable(kind) {
    const sub = A.state.subs.cmdb, m = A.cfg(sub, 'mapping');
    const devices = scopeDevices(new Set(A.cfg(sub, 'collect').include), m).filter(x => x.kind === kind).map(x => x.d);
    const cat = A.cmdb.fieldCatalog();
    const pathOpts = ['id', 'cmdb_id', 'name', 'status', 'model_id', 'model_name', 'model_category'].concat(Array.from(cat.keys()).sort().map(k => 'field_values.' + k));
    const entries = (m.fields || {})[kind] || [];
    const mappedNames = entries.map(e => e.name);
    const addable = M.mappableFields(kind).filter(f => !mappedNames.includes(f.name));
    const rows = entries.map((e, i) => { const f = M.mappableFields(kind).find(x => x.name === e.name) || {}; const stat = E.cmdbFieldStat(S, devices, e);
      const locked = LOCKED_FIELD[kind] === e.name;
      return `<tr><td><div class="mono">${esc(e.name)}</div><div class="muted small">${esc(f.label || '')} · ${esc(f.type || '')}</div></td>
        <td>${dSwitch('mapping', !!e.required, `fields.${kind}.${i}.required`, '', { disabled: locked })}${locked ? '<div class="muted small">固定为开</div>' : ''}</td>
        <td>${cmdbPaths('mapping', e, kind, i)}</td>
        <td id="stat-${kind}-${i}">${statHtml(stat, devices.length)}</td><td id="st-${kind}-${i}">${statusHtml(stat)}</td>
        <td>${locked ? '' : A.btn('×', 'cmdb-field-del', { size: 'xs', kind: 'ghost', disabled: dis(), data: { kind, i }, title: '删除这个字段映射' })}</td></tr>`; });
    const addCtl = addable.length ? `<div class="inline" style="padding:8px 16px">${A.select(addable.map(f => ({ v: f.name, label: `${f.label || f.name} ${f.name}` })), '', 'cmdb-add-field', { data: { kind }, disabled: dis() })}<span class="muted small">添加模型中尚未配置映射的字段</span></div>` : '';
    return `<datalist id="dl-cmdb-paths">${pathOpts.map(p => `<option value="${esc(p)}">`).join('')}</datalist>` +
      `<div class="toolbar"><span class="muted small">设备 ${devices.length} 台（采集范围内映射为${kindName(kind)}的设备）。转换时按顺序取第一个有值的候选路径。</span></div><div class="table-wrap">${A.table([{ label: '模型字段' }, { label: '必填', cls: 'nowrap' }, { label: '候选路径（有序）', cls: 'nowrap' }, { label: '取值情况', cls: 'nowrap' }, { label: '状态', cls: 'nowrap' }, { label: '', cls: 'nowrap' }], rows, { empty: '还没有字段映射' })}</div>${addCtl}` +
      A.rules(`<p>取不到值的字段写空字符串，必填字段除外；目标字段是文本的，取到的值转成文本。id、environment、source、observed_sources 由程序生成，不在这里配。字段清单从当前模型读出：模型里有的字段才能配，模型变了清单跟着变。${kind === 'service' ? ' 服务的 <code class="inline">service_key</code> 取到的服务名经别名表归一后就是实体的业务键，日志、指标、Trace 里同名的服务和它是同一个实体。' : ''}</p>`, '字段映射规则');
  }
  // 实体映射：只看采集范围内的设备，按设备模型分组；另有一条“其余设备模型”的默认行
  function ownGroups() {
    const sub = A.state.subs.cmdb, mapping = A.cfg(sub, 'mapping'), ctx = E.cmdbContext(S), em = E.entityMapOf(mapping), groups = new Map();
    for (const id of A.cfg(sub, 'collect').include) {
      const d = ctx.byId.get(id); if (!d) continue;
      let g = groups.get(d.model_id);
      if (!g) groups.set(d.model_id, g = { model: ctx.modelById.get(d.model_id) || { id: d.model_id, name: d.model_name, code: '' }, devices: [] });
      g.devices.push(d);
    }
    for (const g of groups.values()) { g.kind = E.classify(g.devices[0], mapping).kind; g.specified = em.byRecord.has(String(g.model.id)); }
    return Array.from(groups.values()).sort((a, b) => a.model.id - b.model.id);
  }
  A.on('own-set', el => {
    const sub = A.state.subs.cmdb, id = String(el.dataset.model), v = el.value;
    A.edit(sub, 'mapping', o => {
      if (!o.entities) o.entities = [];
      let e = o.entities.find(x => x.record === id);
      if (!e) { e = { record: id, entityType: v }; o.entities.push(e); } else e.entityType = v;
    });
    A.render();
  });
  A.on('cmdb-add-field', el => {
    const sub = A.state.subs.cmdb, kind = el.dataset.kind, name = el.value;
    if (!name) return;
    A.edit(sub, 'mapping', o => { o.fields[kind] = o.fields[kind] || []; if (!o.fields[kind].some(x => x.name === name)) o.fields[kind].push({ name, required: false, mode: 'paths', paths: [] }); });
    A.render();
  });
  A.on('cmdb-field-del', el => {
    const sub = A.state.subs.cmdb, kind = el.dataset.kind, i = Number(el.dataset.i);
    A.edit(sub, 'mapping', o => o.fields[kind].splice(i, 1));
    A.render();
  });

  const MAP = {};
  MAP.cmdb = {
    meta: sub => [`采集范围 ${A.cfg(sub, 'collect').include.length} 台`],
    tabs() {
      const sub = A.state.subs.cmdb, m = A.cfg(sub, 'mapping');
      const kinds = Object.keys(M.entitySets).filter(k => ((m.fields || {})[k] || []).length);
      return [
        { id: 'own', label: '实体映射', render() {
          const groups = ownGroups(), total = groups.reduce((a, g) => a + g.devices.length, 0);
          const em = E.entityMapOf(m);
          const intro = A.rules(`<p>决定采集范围内的设备变成模型里的哪类实体，同步范围在<a href="#/cmdb/collect">采集配置</a>里选。实体类型按设备模型设置：改一个模型，同模型的设备一起变；“其余设备模型”一行是默认值，可以设为不转换。选项是当前模型（${esc(M.activeModelId)}）的实体集。</p>`, '实体映射规则');
          if (!groups.length) return intro + `<div class="empty"><div class="big">还没有勾选设备</div><div>先到采集配置勾选设备，再回来定它们变成哪类实体</div><div style="margin-top:10px">${A.btn('去采集配置', 'go', { data: { to: '#/cmdb/collect' }, kind: 'primary', size: 'sm' })}</div></div>`;
          const byKind = {}; for (const g of groups) if (g.kind) byKind[g.kind] = (byKind[g.kind] || 0) + g.devices.length;
          const ctx = E.cmdbContext(S);
          const rows = groups.map(g => {
            const all = ctx.deviceCount.get(g.model.id) || g.devices.length;
            const cur = em.byRecord.has(String(g.model.id)) ? em.byRecord.get(String(g.model.id)) : undefined;
            return `<tr><td class="nowrap"><span class="mono">${g.model.id}</span> ${esc(g.model.name)}<div class="muted small mono">${esc(g.model.code || '')}</div></td>
              <td>${g.devices.map(d => `<span class="mono">${d.id}</span> ${esc(d.name)}`).join('<br>')}</td>
              <td class="num">${g.devices.length}</td>
              <td class="nowrap">${A.select(entityTypeOpts(), cur !== undefined ? cur : '__default__', 'own-set', { data: { model: g.model.id }, disabled: dis() })}<div class="muted small">${cur !== undefined ? (cur ? `${kindName(cur)} ${M.entitySets[cur].name}` : '不转换') : '没有指定，按默认行处理'}${all > g.devices.length ? `；这个模型共 ${all} 台，勾选了 ${g.devices.length} 台` : ''}</div></td></tr>`;
          }).join('');
          const dflt = em.default;
          const dfltRow = `<tr><td class="muted">其余设备模型</td><td class="muted small">没有单独设置的模型按这一行处理</td><td class="num muted">—</td>
            <td class="nowrap">${A.select(entityTypeOpts(), dflt, 'own-set', { data: { model: '*' }, disabled: dis() })}<div class="muted small">${dflt ? `默认${kindName(dflt)} ${M.entitySets[dflt].name}` : '默认不转换'}</div></td></tr>`;
          return intro + `<div class="stats" style="border:none;margin:0 0 12px;box-shadow:none;background:transparent;padding:0"><span class="stat">采集范围内 <b>${total}</b> 台设备，涉及 <b>${groups.length}</b> 个模型：${Object.keys(byKind).map(k => `${kindName(k)} <b>${byKind[k]}</b>`).join('、') || '不转换'}</span></div>
            <div class="table-wrap" style="max-height:none">${A.table([{ label: '设备模型' }, { label: '勾选的设备' }, { label: '台数', cls: 'num' }, { label: '实体类型（从模型读）' }], [rows + dfltRow])}</div>
            <div class="alert ${groups.some(g => g.kind === 'service') ? 'warn' : 'info'}" style="margin:12px 16px"><span class="ic">${groups.some(g => g.kind === 'service') ? '!' : 'i'}</span><div class="body small">${groups.some(g => g.kind === 'service') ? '归为服务的设备需要有服务名：在“字段映射 → 服务”里配置候选路径，取不到时本轮不写入。' : '把某个设备模型设为服务时，要在“字段映射 → 服务”里为 service_key 配置候选路径。'}</div></div>`;
        } },
        { id: 'fields', label: '字段映射', render() {
          const kind = kinds.includes(A.state.ui.tab['cmdb-fkind']) ? A.state.ui.tab['cmdb-fkind'] : kinds[0];
          const inc = new Set(A.cfg(sub, 'collect').include);
          const n = k => scopeDevices(inc, m).filter(x => x.kind === k).length;
          return A.tabs(kinds.map(k => ({ id: k, label: `${kindName(k)} ${M.entitySets[k].name}`, n: n(k) })), kind, 'map-kind', { sub: true }) + fieldTable(kind);
        } },
        { id: 'rel', label: '关系映射', render() {
          const c = sub.connection, cnt = {};
          for (const r of S.cmdb.relations) cnt[r[1]] = (cnt[r[1]] || 0) + 1;
          const producible = E.unique((m.entities || []).map(e => e.entityType).filter(Boolean));
          const relTypes = M.relationTypes;
          const opts = [{ v: '', label: '不映射' }].concat(relTypes.map(t => {
            const ok = M.legalPairs().some(p => p.type === t && producible.includes(p.src) && producible.includes(p.dst));
            return { v: t, label: t, disabled: !ok };
          }));
          const endName = k => `${kindName(k)} ${M.entitySets[k].name}`;
          const idxOf = code => (m.relations || []).findIndex(r => r.from === 'cmdbRelation:' + code);
          const rows = S.cmdb.relationTypes.map(t => { const i = idxOf(t.code), cur = i >= 0 ? m.relations[i].type : ''; const pairs = M.legalPairs().filter(p => p.type === cur);
            return `<tr><td>${esc(t.name)}</td><td class="mono">${esc(t.code)}</td><td>${t.is_active ? '启用' : '停用'}</td><td class="num">${cnt[t.code] || 0}</td><td class="mono">${i >= 0 ? dSelect('mapping', cur, `relations.${i}.type`, opts) : '<span class="muted">—</span>'}</td><td class="small">${cur ? (pairs.length ? pairs.map(p => `${endName(p.src)} → ${endName(p.dst)}`).join('<br>') : '<span class="badge err">没有合法端点</span>') : '<span class="muted">—</span>'}</td></tr>`; });
          const sample = S.cmdb.relations[0];
          const tpl = evTpl(sub);
          const bad = E.placeholdersOf(tpl).filter(p => !['url', 'source_device_id', 'target_device_id', 'relation_id'].includes(p));
          return `<div class="table-wrap">${A.table([{ label: 'CMDB 关系类型' }, { label: '编码', cls: 'mono' }, { label: '是否启用' }, { label: '关系数', cls: 'num' }, { label: '模型的关系元素' }, { label: '合法的起点和终点（从模型读）' }], rows)}</div>
            <div class="alert info" style="margin:0 16px 12px"><span class="ic">i</span><div class="body small">下拉选项是当前模型的关系类型。没有映射或端点组合不合法的关系，转换时跳过并在试算里报告。</div></div>
            <div class="card"><div class="field"><label>证据地址模板${A.varChip('relation_evidence_url_template')}</label>${dInput('mapping', tpl, 'relations.__evidence', { action: 'ev-tpl-input', instant: true, mono: true, focus: 'ev-tpl' })}
            <div class="hint">预览（关系 ${sample[0]}：设备 ${sample[2]} → ${sample[3]}）：<span class="mono">${esc(E.fillTemplate(tpl, { url: c.url, source_device_id: sample[2], target_device_id: sample[3], relation_id: sample[0] }))}</span>${bad.length ? ` <span class="badge err">占位符 {${esc(bad[0])}} 不在可用列表里</span>` : ''}</div>
            <div class="hint">模板对所有关系映射生效。可用占位符：<code class="inline">{url}</code> 是 CMDB 地址；<code class="inline">{source_device_id}</code>、<code class="inline">{target_device_id}</code>、<code class="inline">{relation_id}</code> 取自关系记录。</div></div></div>`;
        } },
        { id: 'preview', label: '转换预览', render: () => A.transformPreview('cmdb') },
      ];
    },
  };
  A.on('ev-tpl-input', el => { const sub = A.state.subs.cmdb; A.edit(sub, 'mapping', o => { for (const r of o.relations || []) if ((r.attrs || {}).evidence_url) r.attrs.evidence_url.template = el.value; }); A.render(); });
  A.on('path-typed', el => {
    const sub = A.state.subs.cmdb, m = A.cfg(sub, 'mapping'), kind = el.dataset.kind, i = Number(el.dataset.i);
    const list = scopeDevices(new Set(A.cfg(sub, 'collect').include), m).filter(x => x.kind === kind).map(x => x.d);
    const stat = E.cmdbFieldStat(S, list, m.fields[kind][i]);
    const a = document.getElementById(`stat-${kind}-${i}`), b = document.getElementById(`st-${kind}-${i}`);
    if (a) a.innerHTML = statHtml(stat, list.length); if (b) b.innerHTML = statusHtml(stat);
    // 输入时不整页重绘（保住焦点），所以单独刷新顶部导航条的数字
    const sb = document.querySelector('.stage-bar'); if (sb) sb.outerHTML = A.stageBar('cmdb', A.uiRoute.view);
  });
  A.on('path-add', el => { const sub = A.state.subs.cmdb, k = el.dataset.kind, i = Number(el.dataset.i); A.edit(sub, 'mapping', o => o.fields[k][i].paths.push('')); A.render(); });
  A.on('path-del', el => { const sub = A.state.subs.cmdb, k = el.dataset.kind, i = Number(el.dataset.i), j = Number(el.dataset.j); A.edit(sub, 'mapping', o => o.fields[k][i].paths.splice(j, 1)); A.render(); });
  A.on('path-move', el => { const sub = A.state.subs.cmdb, k = el.dataset.kind, i = Number(el.dataset.i), j = Number(el.dataset.j), d = Number(el.dataset.dir); A.edit(sub, 'mapping', o => { const arr = o.fields[k][i].paths, t = arr[j]; arr[j] = arr[j + d]; arr[j + d] = t; }); A.render(); });

  // ---------- 映射配置共用：实体映射表（观测子系统：两种记录种类） ----------
  function recordEntityTable(sub, records) {
    const m = A.cfg(sub, 'mapping');
    const rows = records.map(rec => {
      const i = (m.entities || []).findIndex(e => e.record === rec.id);
      const cur = i >= 0 ? m.entities[i].entityType : '';
      const keyText = typeof rec.key === 'function' ? rec.key(m) : rec.key;
      return `<tr><td><div class="mono">${esc(rec.id)}</div><div class="muted small">${esc(rec.desc)}</div></td>
        <td class="nowrap">${A.select(entityTypeOpts(), cur, 'draft-change', { data: { part: 'draft', draft: 'mapping', bind: `entities.${i}.entityType` }, disabled: dis() })}</td>
        <td class="small muted">${keyText}</td></tr>`;
    }).join('');
    return `<div class="table-wrap">${A.table([{ label: '记录种类' }, { label: '实体类型（从模型读）' }, { label: '业务键' }], [rows])}</div>
      <div class="alert info" style="margin:12px 16px"><span class="ic">i</span><div class="body small">决定每种原始记录变成模型里的哪类实体；选“不转换”则不产生这类实体。</div></div>`;
  }
  // 字段映射共用：服务实体的字段行
  const MODE_TEXT = { key: '归一后的业务键', rawKey: '原始服务名' };
  function serviceFieldRows(sub, editable, statOf) {
    const m = A.cfg(sub, 'mapping');
    return M.mappableFields('service').map(f => {
      const list = (m.fields || {}).service || [];
      const idx = list.findIndex(x => x.name === f.name), entry = idx >= 0 ? list[idx] : null;
      const ed = editable.includes(f.name) && entry;
      let take;
      if (!entry) take = `<span class="muted">本来源不提供</span>`;
      else if (entry.mode === 'derived') take = `<span class="small">派生：${entry.derived === 'identityStatus' ? '按服务名单判定' : entry.derived}</span>`;
      else take = `<span class="small">${esc(MODE_TEXT[entry.mode] || entry.mode)}</span>`;
      const note = !ed && entry && ['key', 'rawKey'].includes(entry.mode) ? '' : !entry ? '<div class="muted small">合成阶段按合成规则填</div>' : '';
      const stat = statOf ? statOf(f.name, entry) : '<span class="muted">—</span>';
      return `<tr><td><div class="mono">${esc(f.name)}</div><div class="muted small">${esc(f.label)} · ${esc(f.type)}</div></td>
        <td>${entry ? dSwitch('mapping', !!entry.required, `fields.service.${idx}.required`) : readonlySwitch(false)}${note}</td>
        <td>${take}</td><td>${stat}</td><td>${entry ? '<span class="badge ok">正常</span>' : '<span class="muted">—</span>'}</td></tr>`;
    }).join('');
  }
  function serviceFieldTable(sub, editable, statOf) {
    return `<div class="table-wrap">${A.table([{ label: '模型字段' }, { label: '必填', cls: 'nowrap' }, { label: '取值' }, { label: '取值情况', cls: 'nowrap' }, { label: '状态', cls: 'nowrap' }], [serviceFieldRows(sub, editable, statOf)])}</div>`;
  }
  function datasetBlockRows(sub, rows) {
    return `<h4 style="margin:14px 16px 0">数据集实体</h4><div class="table-wrap" style="max-height:none">${A.table([{ label: '模型字段' }, { label: '取值（只读）' }], rows.map(r => `<tr>${r.map((x, i) => `<td class="${i ? 'mono' : ''}">${typeof x === 'string' && i > 0 ? esc(x) : x}</td>`).join('')}</tr>`))}</div>`;
  }

  // ---------- 映射配置：日志 ----------
  MAP.log = {
    meta: sub => [`窗口：最近 ${sub.connection.lookbackSeconds / 3600} 小时`],
    tabs() {
      const sub = A.state.subs.log, m = A.cfg(sub, 'mapping'), c = sub.connection, n = S.log.buckets24h.length;
      const fc = Object.keys(S.log.fields).length, bytes = S.log.fieldCapsBytes, maxFields = c.maxFields;
      const hd = relEntry(sub, 'serviceHasDataset');
      return [
        { id: 'entity', label: '实体映射', render() {
          return recordEntityTable(sub, [
            { id: 'serviceBucket', desc: '服务聚合的桶：一个桶一个服务名', key: `桶键 key.service 经别名归一（${esc(((m.keys || {}).service || {}).paths ? m.keys.service.paths[0] : 'key.service')}）` },
            { id: 'fieldCaps', desc: '字段能力表：整个索引模式一个数据集', key: `log:{index_pattern} = log:${esc(c.indexPattern)}` },
          ]);
        } },
        { id: 'fields', label: '字段映射', render() {
          const stat = () => `<b>${n}</b> / ${n} 个有值`;
          return serviceFieldTable(sub, ['service_key', 'display_name', 'service_name_log'], (name, entry) => ['service_key', 'display_name', 'service_name_log'].includes(name) ? stat() : '<span class="muted">—</span>') +
            A.rules('<p>可配置的只有 service_key、display_name、service_name_log 三个字段，取值固定；对其他字段开必填会让每轮试算报错。取不到值的字段写空字符串，必填字段除外。桶的 doc_count 不写入实体。</p>', '字段映射规则') +
            datasetBlockRows(sub, [['display_name', c.indexPattern], ['fields', `${fc} 项，约 ${A.fmtBytes(bytes)}（字段能力表全量）`], ['endpoint', c.url], ['dataset_kind / model_name', 'log · 数据集的模型元素'], ['实体 ID', `<span class="mono">${E.entityId(A.state.settings.workspace, A.state.settings.environment, kindOf(sub, 'fieldCaps') || 'dataset', E.datasetKeyOf('log', draftSub('log')))}</span>`]]);
        } },
        { id: 'rel', label: '关系映射', render() {
          const inc = S.log.buckets24h.filter(([nm]) => !A.cfg(sub, 'collect').excludeServices.includes(nm));
          const keys = A.cr().serviceKeys || [];
          const contains = inc.filter(([nm]) => keys.includes(A.identity.key(nm))).length;
          const i = (m.relations || []).findIndex(r => r.from === 'serviceHasDataset');
          return `<div class="table-wrap">${A.table([{ label: '关系候选' }, { label: '设置' }, { label: '合法的端点（从模型读）' }, { label: '当前条数' }], [
            [`service → 数据集`, i >= 0 ? dSwitch('mapping', !!(hd && hd.enabled !== false), `relations.${i}.enabled`, hd && hd.enabled !== false ? '开：每个进入转换的服务连到日志数据集' : '关：试算的关系只剩 contains') : '<span class="muted">没有这条关系映射</span>', relEntry(sub, 'serviceHasDataset') && relEntry(sub, 'serviceHasDataset').type ? `${kindName('service')} → ${kindName(kindOf(sub, 'fieldCaps') || 'dataset')}` : '—', hd && hd.enabled !== false ? `${inc.length} 条` : '0 条'],
            ['contains（按合成规则的派生关系）', '<span class="small">只读。按服务名单推导：发现的服务在名单里、并且配置了应用设备时产生</span>', '应用 → 服务', `${contains} 条`]].map(r => `<tr>${r.map(x => `<td>${x}</td>`).join('')}</tr>`))}</div>
            <p class="small muted" style="margin:12px 16px">contains 的产生条件在设置的合成规则里。</p>`;
        } },
        { id: 'preview', label: '转换预览', render: () => A.transformPreview('log') },
      ];
    },
  };

  // ---------- 映射配置：指标 ----------
  MAP.metric = {
    meta: sub => [`进入转换 ${A.metric.services().filter(([n]) => !A.cfg(sub, 'collect').excludeServices.includes(n)).length} 个服务`],
    tabs() {
      const sub = A.state.subs.metric, m = A.cfg(sub, 'mapping'), c = sub.connection, p = sub.params;
      const labelKeys = A.metric.labelKeys(), names = A.metric.names();
      const label = metricLabel(sub);
      const groups = new Map(); for (const r of S.metric.rows) { const v = r[label]; if (hasVal(v)) groups.set(v, (groups.get(v) || 0) + 1); }
      const inc = Array.from(groups.keys()).filter(n => !A.cfg(sub, 'collect').excludeServices.includes(n));
      const constraints = p.queryLabels.map(q => `,${q.key}=${JSON.stringify(String(q.value))}`).join('');
      return [
        { id: 'entity', label: '实体映射', render() {
          const valid = /^[a-zA-Z_][a-zA-Z0-9_]*$/.test(label || ''), absent = !labelKeys.includes(label);
          const rows = Array.from(groups.entries()).sort((a, b) => a[0].localeCompare(b[0])).map(([n, rowsN]) => { const k = A.identity.key(n); return `<tr><td class="mono">${esc(n)}</td><td class="num">${rowsN}</td><td class="mono">${esc(k)}</td><td>${A.identityBadge(A.identity.status(k))}</td></tr>`; }).join('');
          return recordEntityTable(sub, [
            { id: 'serviceLabel', desc: '服务：服务名标签的值，一个值一个服务', key: `标签 ${esc(label)} 的值经别名归一` },
            { id: 'series', desc: '指标数据集：全部发现的 series 聚成一个', key: `metric:{dataset_name} = metric:${esc(dsName(sub))}` },
          ]) +
            `<div class="form-grid" style="margin-bottom:12px"><div class="field"><label>服务名标签${A.varChip('service_label')}</label>${A.select(labelKeys.map(k => ({ v: k, label: k })), label, 'metric-label', { data: { part: 'draft', draft: 'mapping' }, disabled: dis() })}
            <div class="hint">${!valid ? '<span class="badge err">不是合法的 Prometheus 标签名</span>' : absent ? '<span class="badge warn">不在本次发现的标签键里，按它取不到服务</span>' : `合法，出现在本次发现的 ${labelKeys.length} 个标签键里`}</div></div>
            <div class="field"><label>数据集名称${A.varChip('dataset_name')}</label>${dInput('mapping', dsName(sub), 'params.datasetName', { instant: true, mono: true, focus: 'ds-name' })}
            <div class="hint">${!dsName(sub).trim() ? '<span class="badge err">不能为空</span>' : ''} 业务键 <code class="inline">metric:${esc(dsName(sub))}</code>；写入过数据之后改名会产生新的数据集实体，旧的那条被报告为消失</div></div></div>
            <div class="table-wrap">${A.table([{ label: '服务名', cls: 'mono' }, { label: '行数', cls: 'num' }, { label: '归一后的名字', cls: 'mono' }, { label: '身份状态' }], [rows], { empty: '按这个标签取不到服务' })}</div>
            ${A.rules('<p>服务名去首尾空格、经全局设置的别名归一；身份状态由合成阶段按名单判定，有 CMDB 记录的是 verified。</p>', '服务名规则')}`;
        } },
        { id: 'fields', label: '字段映射', render() {
          return serviceFieldTable(sub, ['service_key', 'display_name', 'service_name_metric'], (name) => ['service_key', 'display_name', 'service_name_metric'].includes(name) ? `<b>${inc.length}</b> / ${inc.length} 个有值` : '<span class="muted">—</span>') +
            `<p class="small muted" style="margin:12px 16px">服务名标签一变，这里按新标签重新聚合。</p>` +
            datasetBlockRows(sub, [
              ['实体 ID', `<span class="mono">${E.entityId(A.state.settings.workspace, A.state.settings.environment, kindOf(sub, 'series') || 'dataset', E.datasetKeyOf('metric', draftSub('metric')))}</span>`],
              ['fields', `${labelKeys.length} 个标签键，每个 <code class="inline">{"type": "string"}</code>：${labelKeys.map(k => `<span class="tag">${esc(k)}</span>`).join('')}`],
              ['metric_names', `${names.length} 个指标名，排序显示：${names.map(n => `<span class="tag">${esc(n)}</span>`).join('')}`],
              ['endpoint', `<span class="mono">${esc(c.url)}</span>`], ['dataset_kind / model_name', 'metric · 数据集的模型元素']]);
        } },
        { id: 'rel', label: '关系与模型元素', render() {
          const keys = A.cr().serviceKeys || [];
          const contains = inc.filter(n => keys.includes(A.identity.key(n))).length;
          const metrics = names.map(n => `<tr><td class="mono">${esc(n)}</td><td>${A.badge('gauge', 'plain')} <span class="badge warn">未验证</span></td><td class="mono">${esc(`${n}{${label}="$service_name"${constraints}}`)}</td></tr>`).join('');
          const conv = preview('metric'), el = conv && conv.elements && conv.elements[0];
          return `<div class="card"><h2>关系 <span class="desc">按上方映射预览</span></h2><div class="table-wrap">${A.table([{ label: '关系' }, { label: '合法的端点（从模型读）' }, { label: '条数' }], [['has_dataset', `${kindName('service')} → ${kindName(kindOf(sub, 'series') || 'dataset')}`, `${conv?.summary.relations[relEntry(sub,'serviceHasDataset')?.type] || 0} 条`], ['contains（派生关系）', '应用 → 服务', `${contains} 条，等于进入转换且在名单里的服务数`]].map(r => `<tr>${r.map(x => `<td>${x}</td>`).join('')}</tr>`))}</div></div>
            <div class="card"><h2>模型元素 <span class="desc mono">${esc(el ? el.name : '')}</span></h2>
            <div class="table-wrap">${A.table([{ label: '项' }, { label: '值' }], [['名称', `<span class="mono">${esc(el ? el.name : '')}</span>`], ['标签声明', `<span class="mono">${esc(label)}</span>（跟随上面选择的服务名标签，dynamic）`], ['query_type', '<span class="mono">prom</span>'], ['固定标签条件', p.queryLabels.map(q => `<code class="inline">${esc(q.key)}=${esc(q.value)}</code>`).join(' ') || '<span class="muted">无</span>']].map(r => `<tr>${r.map(x => `<td>${x}</td>`).join('')}</tr>`))}</div>
            <h4>指标（${names.length}）</h4><div class="table-wrap">${A.table([{ label: '指标名', cls: 'mono' }, { label: '类型' }, { label: 'generator', cls: 'mono' }], [metrics])}</div>
            <p class="small muted">该元素每轮按发现的指标重新生成并最先提交。固定标签条件来自“发现”页的采集参数。</p></div>`;
        } },
        { id: 'preview', label: '转换预览', render: () => A.transformPreview('metric') },
      ];
    },
  };
  A.on('metric-label', el => {
    const sub = A.state.subs.metric;
    A.edit(sub, 'mapping', o => { o.keys.service.paths = ['tag.' + el.value]; });
    A.render();
  });

  // ---------- 映射配置：Trace ----------
  MAP.trace = {
    meta: sub => [`进入转换 ${S.trace.services.filter(n => !A.cfg(sub, 'collect').excludeServices.includes(n)).length} 个服务`],
    tabs() {
      const sub = A.state.subs.trace, m = A.cfg(sub, 'mapping'), c = sub.connection;
      const inc = S.trace.services.filter(n => !A.cfg(sub, 'collect').excludeServices.includes(n));
      const keys = A.cr().serviceKeys || [];
      const mapped = inc.filter(n => keys.includes(A.identity.key(n))).length;
      const markers = callMarkers(sub);
      const conv = preview('trace'), edges = (conv && conv.edges) || [];
      const dist = { health_check: edges.filter(e => e.health === e.count).length, mixed: edges.filter(e => e.health > 0 && e.health < e.count).length, unclassified: edges.filter(e => e.health === 0).length };
      const lower = markers.filter(Boolean).map(x => String(x).toLowerCase());
      const hit = {}; for (const [s, d, route, operation] of S.trace.edgeCalls) { const cand = (route || operation || '').toLowerCase(); if (lower.some(mk => cand.includes(mk))) { const k = route || operation; hit[k] = (hit[k] || 0) + 1; } }
      const ci = (m.relations || []).findIndex(r => r.from === 'callEdge');
      return [
        { id: 'entity', label: '实体映射', render() {
          return recordEntityTable(sub, [
            { id: 'service', desc: '服务清单里的服务名', key: '服务名经别名归一' },
            { id: 'sampleTraces', desc: '采样 trace 数据集', key: 'trace:service-traces（固定）' },
          ]);
        } },
        { id: 'fields', label: '字段映射', render() {
          return serviceFieldTable(sub, ['service_key', 'display_name', 'service_name_trace'], (name) => name === 'identity_status' ? `mapped ${mapped}、discovered ${inc.length - mapped}` : ['service_key', 'display_name', 'service_name_trace'].includes(name) ? `<b>${inc.length}</b> / ${inc.length} 个服务有值` : '<span class="muted">—</span>') +
            A.rules('<p>Trace 的字段取值由程序规则生成，这一页以必填开关为主。服务实体上 CMDB 的字段不由 Trace 提供，由合成规则决定。</p>', '字段映射规则') +
            datasetBlockRows(sub, [['display_name', 'service-traces'], ['dataset_kind / model_name', 'trace · 数据集的模型元素'], ['endpoint', c.url], ['实体 ID', `<span class="mono">${E.entityId(A.state.settings.workspace, A.state.settings.environment, kindOf(sub, 'sampleTraces') || 'dataset', E.datasetKeyOf('trace', draftSub('trace')))}</span>`]]);
        } },
        { id: 'rel', label: '关系映射', render() {
          const bad = markers.filter(x => !String(x).startsWith('/'));
          return `<div class="card"><h2>has_dataset <span class="desc">按上方映射预览</span></h2><div class="table-wrap">${A.table([{ label: '关系' }, { label: '合法的端点（从模型读）' }, { label: '条数' }], [[`服务 → ${kindName(kindOf(sub, 'sampleTraces') || 'dataset')}`, `${kindName('service')} → ${kindName(kindOf(sub, 'sampleTraces') || 'dataset')}`, `${preview('trace')?.summary.relations[relEntry(sub,'serviceHasDataset')?.type] || 0} 条`]].map(r => `<tr>${r.map(x => `<td>${x}</td>`).join('')}</tr>`))}</div></div>
            <div class="card"><h2>calls 关系 <span class="desc">由采样的 trace 推导</span></h2>
            <div class="field"><span class="field-label">健康检查标记${A.varChip('health_check_markers')}</span><div class="chips">${markers.map((x, i) => `<span class="chip"><span class="mono">${esc(x)}</span><span class="x" data-action="marker-del" data-i="${i}" title="删除">×</span></span>`).join('')}</div>
            <div class="inline" style="margin-top:6px">${A.input('', 'noop', { id: 'marker-input', placeholder: '例如 /health', aria: '健康检查标记（以 / 开头）', mono: true, disabled: dis(), instant: true })}${A.btn('添加', 'marker-add', { size: 'sm', disabled: dis() })}</div>
            <div class="hint">${!markers.length ? '<span class="badge err">清单不能为空</span>' : bad.length ? `<span class="badge err">${esc(bad.join('、'))} 不以 / 开头</span>` : !Object.keys(hit).length ? '<span class="badge warn">标记在当前采样里一次都没命中</span>' : `路由或操作名包含任一标记（不区分大小写）的调用算健康检查`}</div></div>
            <h4>三档分布 <span class="muted" style="font-weight:400">按当前采样的 span 实时判定</span></h4><div class="bar-chart">${['health_check', 'mixed', 'unclassified'].map(k => `<div class="row"><span class="mono">${k}</span><div class="bar"><i style="width:${edges.length ? dist[k] / edges.length * 100 : 0}%"></i></div><span class="v">${dist[k]} 条</span></div>`).join('')}</div>
            <p class="small muted">health_check：这条边的调用全部命中标记；mixed：部分命中；unclassified：一次都没命中。</p>
            <h4>命中明细（采样里命中标记的路由）</h4>${A.table([{ label: '路由', cls: 'mono' }, { label: '命中次数', cls: 'num' }], Object.entries(hit).sort((a, b) => b[1] - a[1]).map(([k, v]) => `<tr><td class="mono">${esc(k)}</td><td class="num">${fmtNum(v)}</td></tr>`), { empty: '没有命中' })}
            <p class="small muted">由 ${fmtNum(S.trace.totals.spans)} 个 span 推导出 ${edges.length} 条边。calls 的关系元素${ci >= 0 && m.relations[ci].type ? `映射为 <span class="mono">${esc(m.relations[ci].type)}</span>` : '没有映射'}。</p></div>
            ${A.rules(`<h4>固定属性（不可配置）</h4>${A.table([{ label: '属性', cls: 'mono' }, { label: '规则' }], [['call_count', '采样里这条边的调用次数'], ['evidence_kind', '依赖路径 jaeger_dependencies，推导路径 span_parent_child'], ['window_start / window_end', '采集时刻减回看窗口 / 采集时刻'], ['sampled', 'true：来自采样'], ['interaction_kind', 'health_check、mixed、unclassified 三档'], ['evidence_trace_ids / evidence_routes', '各最多 5 个，路由截 200 字符'], ['last_interaction_time', '最后一个 span 的时间']].map(r => `<tr>${r.map(x => `<td>${x}</td>`).join('')}</tr>`))}
            <h4>跳过规则</h4>${A.table([{ label: '分组' }, { label: '规则' }], [
              ['边的方向', '父服务 → 子服务。依赖路径按记录的 parent/child，推导路径按父 span 服务 → 子 span 服务'],
              ['引用与 span 类型', '只取同 trace 的 CHILD_OF 引用；目的 span 的 span.kind 只认 server、consumer，缺省按 server'],
              ['自调用与排除', '父子同一服务跳过；排除清单里的服务不参与，也不记提示'],
              ['证据上限', 'evidence_trace_ids 最多 5 个、evidence_routes 最多 5 个，路由截 200 字符'],
              ['最近观测时间', '统一用采集成功时间；最后一个 span 的时间记在 last_interaction_time 属性'],
              ['依赖聚合为空时', c.fallbackToSpans ? '逐服务采样 trace 推导调用关系（当前就是这条路径）' : '不采样，本轮没有调用关系']].map(r => `<tr>${r.map(x => `<td>${x}</td>`).join('')}</tr>`))}`, '查看 calls 关系的固定属性和推导规则')}`;
        } },
        { id: 'preview', label: '转换预览', render: () => A.transformPreview('trace') },
      ];
    },
  };
  A.on('marker-add', () => { const el = document.getElementById('marker-input'); const v = (el.value || '').trim(); if (!v) { A.toast('先填一个标记', 'err'); return; } A.edit(A.state.subs.trace, 'mapping', o => { const r = (o.relations || []).find(x => x.from === 'callEdge'); if (r) { r.params = r.params || {}; r.params.healthCheckMarkers = r.params.healthCheckMarkers || []; if (!r.params.healthCheckMarkers.includes(v)) r.params.healthCheckMarkers.push(v); } }); A.render(); });
  A.on('marker-del', el => { A.edit(A.state.subs.trace, 'mapping', o => { const r = (o.relations || []).find(x => x.from === 'callEdge'); if (r) r.params.healthCheckMarkers.splice(Number(el.dataset.i), 1); }); A.render(); });

  // ---------- 映射配置：告警 ----------
  const DERIVED = { status: 'is_recovered 为 1 或 recover_time 非零时为 recovered，否则 active', correlation_status: '命中服务标签为 service_label，否则 unmatched' };
  MAP.alert = {
    meta: sub => [`原始层 ${fmtNum(S.alert.events.length)} 条事件`],
    tabs() {
      const sub = A.state.subs.alert, m = A.cfg(sub, 'mapping'), c = sub.connection, N = S.alert.events.length;
      const labels = alertLabels(sub), tagKeys = E.unique(S.alert.tagCombos.flatMap(x => x[0])).sort();
      const paths = ['id', 'rule_id', 'rule_name', 'severity', 'is_recovered', 'trigger_time', 'recover_time', 'hash'];
      const indexOf = k => ({ id: 0, rule_id: 1, rule_name: 2, severity: 3, is_recovered: 4, trigger_time: 5, recover_time: 6, hash: 7 }[k]);
      const hits = {}; let unmatched = 0; const example = {};
      for (const ev of S.alert.events) { const combo = S.alert.tagCombos[ev[9]] || [[], {}]; const hit = labels.find(k => hasVal(combo[1][k])); if (hit) { hits[hit] = (hits[hit] || 0) + 1; if (!example[hit]) example[hit] = combo[1][hit]; } else unmatched++; }
      const akRule = (m.keys || {}).alert || {};
      return [
        { id: 'entity', label: '实体映射', render() {
          const btn = (label, action, i, dir, dis2) => A.btn(label, action, { size: 'xs', kind: 'ghost', disabled: dis() || dis2, data: { i, dir } });
          const list = `<div class="paths">${labels.map((k, i) => `<div class="path">${dInput('mapping', k, `keys.service.paths.${i}`, { action: 'label-typed', instant: true, mono: true, list: 'dl-alert-tags', data: { i } })}${btn('↑', 'label-move', i, -1, i === 0)}${btn('↓', 'label-move', i, 1, i === labels.length - 1)}${A.btn('×', 'label-del', { size: 'xs', kind: 'ghost', disabled: dis(), data: { i } })}</div>`).join('')}${A.btn('+ 添加候选键', 'label-add', { size: 'xs', kind: 'ghost', disabled: dis() })}</div>`;
          const rows = labels.map((k, i) => `<tr><td class="num">${i + 1}</td><td class="mono">${esc(k)}</td><td class="num">${fmtNum(hits[k] || 0)}</td><td>${Object.keys(hits).length && hits[k] ? `<span class="mono">${esc(example[k])}</span>` : '<span class="muted">—</span>'}</td><td>${tagKeys.includes(k) ? '<span class="badge ok">正常</span>' : '<span class="badge warn">在原始数据的标签键目录里从未出现</span>'}</td></tr>`).join('');
          return recordEntityTable(sub, [
            { id: 'episode', desc: '告警 episode：同一告警的多条记录归并成一个', key: `模板 ${esc(akRule.template || '')}；三项有缺失时回退为 history:<事件 id>` },
            { id: 'serviceTag', desc: '命中服务标签的服务', key: '候选键命中的标签值经别名归一' },
          ]) +
            `<div class="field" style="margin:14px 16px 0"><label>服务标签候选键${A.varChip('service_labels')}</label>${list}<div class="hint">候选键的顺序就是优先级，取第一个非空的标签值</div></div>
            <div class="card flush" style="margin-top:12px"><div class="card-title" style="padding:12px 16px 0"><span>命中预览</span><span class="desc">原始层 ${fmtNum(N)} 条事件</span></div><div class="table-wrap">${A.table([{ label: '优先级', cls: 'num' }, { label: '候选键', cls: 'mono' }, { label: '作为第一个命中', cls: 'num' }, { label: '示例值' }, { label: '状态' }], [rows], { empty: '没有候选键' })}</div>
            <p class="small muted" style="margin:12px 16px">${fmtNum(unmatched)} 条事件没有命中任何候选键，不关联服务。</p></div>`;
        } },
        { id: 'fields', label: '字段映射', render() {
          const rows = ((m.fields || {}).alert || []).map((f, i) => {
            const meta = M.mappableFields('alert').find(x => x.name === f.name) || {};
            let control, stat = '<span class="muted">—</span>', status = '<span class="badge ok">正常</span>';
            if (f.mode === 'paths') {
              // 页面上编辑第一条候选路径；配置了多条时按顺序取第一个有值的
              const list = f.paths || [], first = list[0] || '', idx = indexOf(first);
              control = dInput('mapping', first, `fields.alert.${i}.paths.0`, { instant: true, mono: true, list: 'dl-alert-paths' }) + (list.length > 1 ? `<div class="muted small">另有 ${list.length - 1} 条候选路径，按顺序取第一个有值的</div>` : '');
              if (idx === undefined) { stat = '<span class="muted">—</span>'; status = '<span class="badge warn">候选路径在事件记录里不存在</span>'; }
              else { let cnt = 0, ex = ''; for (const ev of S.alert.events) if (list.some(p => hasVal(ev[indexOf(p)]))) { cnt++; if (!ex) ex = String(ev[idx]); } stat = `<b>${fmtNum(cnt)}</b> / ${fmtNum(N)} 条有值<div class="muted small">例：${esc(ex)}</div>`; }
            } else if (f.mode === 'block') { control = '<span class="small">解析事件的 tags 字段为对象（只读）</span>'; let cnt = 0; for (const ev of S.alert.events) if (Object.keys((S.alert.tagCombos[ev[9]] || [[], {}])[1]).length) cnt++; stat = `<b>${fmtNum(cnt)}</b> / ${fmtNum(N)} 条有值`; }
            else if (f.mode === 'derived') { control = `<span class="small">${esc(DERIVED[f.name] || '派生')}</span>`; }
            else if (f.mode === 'template') { control = dInput('mapping', f.template, `fields.alert.${i}.template`, { instant: true, mono: true }); stat = `<div class="muted small">例：${esc(E.fillTemplate(f.template, { url: c.url, lifecycle: 'his', id: S.alert.events[0][0] }))}</div>`; }
            else { control = '<span class="badge warn">没有配置取值方式</span>'; status = '<span class="badge warn">写入时会是空字符串</span>'; }
            return `<tr><td><div class="mono">${esc(f.name)}</div><div class="muted small">${esc(meta.label || '')} · ${esc(meta.type || '')}</div></td><td>${dSwitch('mapping', !!f.required, `fields.alert.${i}.required`)}</td><td>${control}</td><td>${stat}</td><td>${status}</td></tr>`;
          }).join('');
          return `<datalist id="dl-alert-paths">${paths.map(p => `<option value="${p}">`).join('')}</datalist><div class="table-wrap" style="max-height:none">${A.table([{ label: '模型字段' }, { label: '必填', cls: 'nowrap' }, { label: '取值方式' }, { label: '取值情况', cls: 'nowrap' }, { label: '状态' }], [rows])}</div>
            ${A.rules('<p>取不到值的字段写空字符串，recover_time 例外写 0；目标字段是文本的，取到的值转成文本（severity 的 1、2、3 写成 "1"、"2"、"3"）。取值情况按原始层的全部事件算。字段清单从当前模型读出。</p>', '字段映射规则')}
            <h4 style="margin:14px 16px 0">服务实体字段 <span class="muted" style="font-weight:400">由命中标签和合成规则决定</span></h4>` +
            serviceFieldTable(sub, ['service_key', 'display_name', 'service_name_alert'], (name) => ['service_key', 'display_name', 'service_name_alert'].includes(name) ? `<b>${fmtNum(hits[labels.find(k => hits[k])] || 0)}</b> 个命中` : '<span class="muted">—</span>');
        } },
        { id: 'rel', label: '关系映射', render() {
          const conv = preview('alert'), sm = (conv && conv.summary) || {};
          const affects = relEntry(sub, 'alertAffects');
          const pairs = M.legalPairs().filter(p => p.type === (affects ? affects.type : 'affects'));
          const endName = k => `${kindName(k)} ${M.entitySets[k].name}`;
          return `<div class="table-wrap">${A.table([{ label: '关系候选' }, { label: '模型的关系元素' }, { label: '合法端点（从模型读）' }, { label: '当前条数' }, { label: '附加属性' }], [[
            '告警 → 命中服务标签的服务',
            affects ? `<span class="mono">${esc(affects.type || '（不映射）')}</span>` : '<span class="muted">没有这条关系映射</span>',
            !affects?.type ? '已跳过' : pairs.length ? pairs.map(p => `${endName(p.src)} → ${endName(p.dst)}`).join('；') : '<span class="badge err">没有合法端点</span>',
            `${fmtNum((sm.relations && sm.relations[affects?.type]) || 0)} 条`,
            '不携带附加属性；证据地址在告警实体的 evidence_url 上']].map(r => `<tr>${r.map(x => `<td>${x}</td>`).join('')}</tr>`))}</div>
            <p class="small muted" style="margin:12px 16px">选择“不映射”后不生成该关系，告警实体仍可输出。</p>`;
        } },
        { id: 'preview', label: '转换预览', render: () => A.transformPreview('alert') },
      ];
    },
  };
  A.on('label-add', () => { A.edit(A.state.subs.alert, 'mapping', o => o.keys.service.paths.push('tag:')); A.render(); });
  A.on('label-del', el => { A.edit(A.state.subs.alert, 'mapping', o => o.keys.service.paths.splice(Number(el.dataset.i), 1)); A.render(); });
  A.on('label-move', el => { const i = Number(el.dataset.i), d = Number(el.dataset.dir); A.edit(A.state.subs.alert, 'mapping', o => { const t = o.keys.service.paths[i]; o.keys.service.paths[i] = o.keys.service.paths[i + d]; o.keys.service.paths[i + d] = t; }); A.render(); });
  A.on('label-typed', () => { const sb = document.querySelector('.stage-bar'); if (sb) sb.outerHTML = A.stageBar('alert', A.uiRoute.view); });

  // ---------- 映射页 ----------
  A.pages._mapping = sys => {
    const src = sys.id, sub = A.state.subs[src], D = MAP[src], tabs = D.tabs();
    const tab = tabs.find(t => t.id === A.state.ui.tab['map-' + src]) || tabs[0];
    const offline = !!A.state.ui.modelOffline;
    const actions = A.btn('校验', 'check-mapping', { data: { src }, disabled: offline }) + saveBtn('保存', 'save-mapping', src, { disabled: !canCfg() || offline });
    const head = configHead(sys, 'mapping', [A.target(), `基于 <b>${fmt(sub.dataTime)}</b> 的数据`, savedText(sub, 'mapping'), `模型 <b>${esc(M.activeModel.title)}</b>`].concat(D.meta(sub).map(x => esc(x))), actions,
      offline ? A.alertBox('warn', '无法读取模型', `<p class="small">当前显示上次读取的模型（${M.modelReadAt}）。可以查看，不能保存和写入。</p>`) : '');
    const m = A.cfg(sub,'mapping');
    const templates=tab.id==='own' ? Object.entries(m.keys||{}).filter(([,v])=>v.mode==='template').map(([kind,v])=>
      A.field(esc(kind)+' 业务键', A.input(v.template,'draft-change',{bind:'keys.'+kind+'.template',data:{part:'draft',draft:'mapping'},disabled:!canCfg()||offline,mono:true}))).join('') : '';
    const controls = templates || (tab.id==='rel' && src!=='cmdb' ? (m.relations || []).map((r,i) =>
      A.field(esc(r.from),dSelect('mapping',r.type,'relations.'+i+'.type',
        [{v:'',label:'不映射'},...M.relationTypes.map(v=>({v,label:v}))],{disabled:!canCfg() || offline}))).join('') : '');
    return head + `<div class="card flush">${A.tabs(tabs.map(t => ({ id: t.id, label: t.label })), tab.id, 'map-tab', { sub: true })}<div style="padding:14px 16px 6px">${controls ? '<div class="form-grid">'+controls+'</div>' : ''}${tab.render()}</div></div>`;
  };
  A.on('map-tab', el => { A.state.ui.tab['map-' + A.uiRoute.page] = el.dataset.tab; A.render(); });
  A.on('map-kind', el => { A.state.ui.tab['cmdb-fkind'] = el.dataset.tab; A.render(); });
  A.on('check-mapping', el => A.saveConfig(el.dataset.src, 'mapping', '映射配置已保存', 'check'));
  A.on('save-mapping', el => A.saveConfig(el.dataset.src, 'mapping', '映射配置已保存'));
})();
