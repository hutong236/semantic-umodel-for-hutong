/* pages-transform.js：映射配置的“转换预览”页签。
   左边是进入转换的原始记录，右边是它变成的实体和关系；每个值标明取自哪里、原始值是什么、为什么是这个值。
   解释逻辑在 engine.js 的 explain* 函数里，这里只负责显示。 */
(function () {
  'use strict';
  const A = window.APP, S = A.S, M = A.M, E = A.E, esc = A.esc;
  const { filterOf, kwInput, filtSelect, slicePage, PAGE } = A.ui;
  const fmt = A.fmtTime, fmtNum = A.fmtNum, hasVal = E.hasVal;
  const ORIGIN = { path: '候选路径', key: '业务键', raw: '原始值', derived: '派生', template: '模板', fixed: '固定值', none: '不提供' };
  const ORIGIN_TONE = { none: 'plain', derived: 'info', template: 'info', fixed: 'plain' };
  const sum = o => Object.values(o || {}).reduce((a, b) => a + b, 0);
  const relLine = rels => Object.keys(rels || {}).map(t => `${t} ${rels[t]}`).join('、');

  // ---------- 显示片段 ----------
  const mask = v => String(v) === '<已脱敏>' ? '（已脱敏）' : String(v);
  const isTime = (name, v) => /(_time|_at)$/.test(name) && typeof v === 'number' && v > 1e9;
  function valHtml(v, name) {
    if (v === '' || v === undefined || v === null) return '<span class="muted">""（空字符串）</span>';
    if (typeof v === 'object') { const j = JSON.stringify(v); return `<span class="mono">${esc(j.length > 160 ? j.slice(0, 160) + '…' : j)}</span>`; }
    if (typeof v === 'boolean') return A.badge(v ? '是' : '否', v ? 'ok' : 'plain');
    if (typeof v === 'number') return `<span class="mono">${fmtNum(v)}</span>${isTime(name, v) ? `<div class="muted small">${A.fmtFull(v)}</div>` : ''}`;
    return esc(mask(v));
  }
  function fieldTable(fields) {
    return A.table([{ label: 'UModel 字段' }, { label: '转换后的值' }, { label: '取自' }, { label: '原始值' }, { label: '说明' }],
      fields.map(x => `<tr><td><div class="mono">${esc(x.name)}</div><div class="muted small">${esc(x.label || '')}${x.required ? ' · 必填' : ''}</div></td>
        <td>${valHtml(x.value, x.name)}</td>
        <td>${A.badge(ORIGIN[x.origin] || x.origin, ORIGIN_TONE[x.origin] || '')}${x.from ? `<div class="muted small mono nowrap">${esc(String(x.from))}</div>` : ''}</td>
        <td>${x.raw === undefined ? '<span class="muted">—</span>' : valHtml(x.raw, x.name)}</td>
        <td class="small${x.origin === 'none' ? ' muted' : ''}">${esc(x.note || '')}</td></tr>`));
  }
  function generatedBlock(g) {
    return A.kv([
      ['实体类型', `<span class="mono">${esc(g.entityType)}</span>`],
      ['实体 ID', `<span class="mono">${g.id}</span><div class="muted small">按写入目标算：UUIDv5(${esc(g.idInput)})</div>`],
      ['域 / 环境', `${esc(g.domain)} / ${esc(g.environment)}`],
      ['来源', `${esc(g.source)}${g.observed_sources.length > 1 ? '（合成后 ' + esc(g.observed_sources.join('、')) + '）' : ''}`],
      ['保活时间', `${fmtNum(g.keepAlive)} 秒`],
      ['写入方式', 'Update：已存在就更新；第一次观测时间由 uModel 保留']]);
  }
  const sectionTitle = (title, sub) => `<h4 style="margin:12px 16px 6px">${title}${sub ? ` <span class="muted" style="font-weight:400">${sub}</span>` : ''}</h4>`;
  const head = (title, sub, inner) => `<div class="card"><div class="card-title"><span>${title}</span>${sub ? `<span class="desc">${sub}</span>` : ''}</div>${inner}</div>`;
  const relationRows = rels => rels.map(r => { const other = r.otherKind === 'dataset' ? `数据集 <span class="mono">${esc(r.otherKey)}</span>` : r.otherKind === 'application' ? `应用 <span class="mono">${esc(r.otherKey)}</span>` : esc(r.otherKey);
    return `<tr><td class="mono">${esc(r.type)}</td><td>${r.side === 'out' ? '本服务' : other} <span class="muted">→</span> ${r.side === 'out' ? other : '本服务'}</td><td class="small muted">${esc(r.note)}</td></tr>`; }).join('');
  const REL_COLS = [{ label: '关系', cls: 'mono' }, { label: '起点 → 终点' }, { label: '怎么来的' }];
  const tfState = () => A.state.ui.tf || (A.state.ui.tf = {});
  const item = (src, key, active, main, sub) => `<li><button type="button" class="tf-item${active ? ' active' : ''}" data-action="tf-select" data-src="${src}" data-key="${esc(key)}" aria-pressed="${active ? 'true' : 'false'}"><span class="tf-main">${main}</span>${sub ? `<span class="tf-sub">${sub}</span>` : ''}</button></li>`;
  const listCard = (title, count, toolbar, items, pager) => `<div class="card flush tf-list"><div class="card-title" style="padding:12px 16px 0"><span>${title}</span><span class="count">${count}</span></div><div class="toolbar">${toolbar}</div><ul class="tf-items">${items}</ul>${pager || ''}</div>`;
  const summaryLine = parts => `<div class="tf-summary">${parts.filter(Boolean).map(p => `<span>${p}</span>`).join('')}</div>`;
  // 从一页的切片里显示当前选中的记录：不在本页时置顶一行
  function pageWith(list, key, cur) { const s = slicePage(list, key), rows = s.rows.slice(); if (cur && !rows.includes(cur)) rows.unshift(cur); return { rows, pager: s.total > PAGE ? A.pagerKey(key, s.total, s.page, PAGE) : '' }; }
  A.on('tf-select', el => { tfState()[el.dataset.src] = el.dataset.key; A.render(); });
  // 从输入页跳过来：选中这条记录并打开转换预览
  A.on('goto-preview', el => { const src = el.dataset.src; tfState()[src] = el.dataset.key; A.state.ui.tab['map-' + src] = 'preview'; A.go('#/' + src + '/mapping'); });

  // ---------- CMDB：设备 → 实体，设备关系 → 关系 ----------
  function cmdbPreview() {
    const sub = A.draftSub('cmdb'), c = sub.collect, mapping = sub.mapping, ctx = E.cmdbContext(S), settings = A.state.settings;
    const key = 'tf-cmdb', f = filterOf(key);
    const scope = c.include.map(id => ctx.byId.get(id)).filter(Boolean).map(d => ({ d, kind: E.classify(d, mapping).kind })).sort((a, b) => a.d.id - b.d.id);
    const kindOf = new Map(scope.map(x => [x.d.id, x.kind]));
    const conv = A.validate('cmdb').conv;
    const list = scope.filter(x => (!f.kw || String(x.d.id).includes(f.kw) || x.d.name.includes(f.kw)) && (!f.kind || x.kind === f.kind));
    const cur = scope.find(x => String(x.d.id) === String(tfState().cmdb)) || list[0] || scope[0];
    const pg = pageWith(list, key, cur);
    const kindOpts = [{ v: '', label: '全部类型' }].concat(Object.entries(M.entitySets).map(([k, es]) => ({ v: k, label: `${es.label} ${es.name}` })));
    const left = listCard('采集范围内的设备', `${scope.length} 台`, `${kwInput(key, 'id、名称')}${filtSelect(key, 'kind', f.kind, kindOpts)}`,
      pg.rows.map(x => item('cmdb', x.d.id, x === cur, `${A.kindBadge(x.kind)}<span class="mono">${x.d.id}</span> ${esc(x.d.name)}`, `${x.d.model_id} ${esc(x.d.model_name)}`)).join('') || '<li class="muted" style="padding:10px 16px">采集配置里还没有勾选设备</li>', pg.pager);
    const top = summaryLine([`实体候选 ${conv.entities.length}（${Object.keys(conv.summary.byKind).map(k => `${E.KIND_LABEL[k]} ${conv.summary.byKind[k]}`).join('、') || '无'}）`, `关系候选 ${conv.relations.length}`, conv.skipped.length ? `跳过 ${conv.skipped.length}` : '', conv.warnings.length ? `警告 ${conv.warnings.length}` : '', conv.errors.length ? `<span class="badge err">错误 ${conv.errors.length}</span>` : '', '点左边的设备，右边看它变成了什么']);
    if (!cur) return top + `<div class="tf">${left}<div class="card"><p class="muted">先到采集配置勾选设备。</p></div></div>`;
    const x = E.explainCmdbEntity(S, sub, settings, cur.d);
    const keyOf = E.cmdbKeysOf(S, sub, settings, kindOf);
    const rels = S.cmdb.relations.filter(r => (r[2] === cur.d.id || r[3] === cur.d.id) && (kindOf.has(r[2]) || kindOf.has(r[3]))).map(r => E.explainCmdbRelation(S, sub, settings, r, kindOf, keyOf));
    const mapped = rels.filter(r => r.outcome === 'mapped').length;
    const keyHtml = x.key ? `业务键 <span class="mono">${esc(x.key)}</span>` : '<span class="badge err">取不到服务名，算不出业务键</span>';
    const right = head(`设备 ${cur.d.id} ${esc(cur.d.name)} <span class="muted">→</span> ${E.KIND_LABEL[x.kind]} <span class="mono">${esc(M.entitySets[x.kind].name)}</span>`, `归为这一类的依据：${esc(x.rule)}；${keyHtml}<div class="muted small">${esc(x.keyNote)}</div>`,
      sectionTitle('字段怎么来的') + `<div class="table-wrap" style="max-height:none;padding:0 8px">${fieldTable(x.fields)}</div>` +
      sectionTitle('由程序生成的字段') + `<div style="padding:0 16px">${x.generated ? generatedBlock(x.generated) : A.alertBox('error', '没有实体 ID', `<p class="small">${esc(x.keyNote)}</p>`)}</div>` +
      sectionTitle('这台设备的关系怎么转的', `共 ${rels.length} 条：映射 ${mapped}、跳过 ${rels.length - mapped}`) +
      `<div class="table-wrap" style="max-height:none;padding:0 8px 8px">${A.table([{ label: '原始关系（CMDB）' }, { label: '转换结果' }], rels.map(r => `<tr><td><span class="mono">${r.id}</span> ${esc(r.typeName)}<div class="muted small">${esc(r.srcName)} <span class="mono">#${r.src}</span> → ${esc(r.dstName)} <span class="mono">#${r.dst}</span></div></td>
        <td>${r.outcome === 'mapped' ? `${A.badge(r.mapped, 'ok')} ${E.KIND_LABEL[r.srcKind]} → ${E.KIND_LABEL[r.dstKind]}<div class="mono small muted">${esc(r.fields[0].value)}</div>` : `${A.badge('跳过', 'warn')} ${esc(r.reason)}<div class="muted small">${esc(r.detail)}</div>`}</td></tr>`), { empty: '这台设备没有涉及采集范围的关系' })}</div>`);
    return top + `<div class="tf">${left}${right}</div>`;
  }
  // ---------- 日志、指标、Trace：服务 → 服务实体 ----------
  function serviceList(src, names, countOf) {
    const key = 'tf-' + src, f = filterOf(key), c = A.cfg(A.state.subs[src], 'collect'), ex = new Set(c.excludeServices);
    const list = names.filter(n => (!f.kw || n.includes(f.kw)) && (!f.list || (f.list === 'in') === A.serviceKeys().includes(A.identity.key(n))));
    const cur = list.find(n => n === tfState()[src]) || list.find(n => !ex.has(n)) || list[0];
    const pg = pageWith(list, key, cur);
    const items = pg.rows.map(n => item(src, n, n === cur, `<span class="mono">${esc(n)}</span>${ex.has(n) ? ' <span class="badge warn">已排除</span>' : A.identityBadge(A.identity.status(A.identity.key(n)))}`, countOf(n))).join('');
    return { cur, left: listCard('进入转换的服务', `${names.filter(n => !ex.has(n)).length} 个`, `${kwInput(key, '服务名')}${filtSelect(key, 'list', f.list, [{ v: '', label: '全部' }, { v: 'in', label: '名单内' }, { v: 'out', label: '名单外' }])}`, items || '<li class="muted" style="padding:10px 16px">没有匹配的服务</li>', pg.pager) };
  }
  function serviceDetail(src, name, sub, rawHtml, sub2) {
    const settings = A.state.settings, x = E.explainService(src, name, sub, settings);
    return head(`服务名 <span class="mono">${esc(name)}</span> <span class="muted">→</span> 服务实体 <span class="mono">${esc(M.entitySets.service.name)}</span>`, `归一后的名字 <span class="mono">${esc(x.key)}</span>${sub2 || ''}`,
      (rawHtml ? sectionTitle('原始记录') + `<div style="padding:0 16px">${rawHtml}</div>` : '') +
      sectionTitle('字段怎么来的') + `<div class="table-wrap" style="max-height:none;padding:0 8px">${fieldTable(x.fields)}</div>` +
      sectionTitle('由程序生成的字段') + `<div style="padding:0 16px">${generatedBlock(x.generated)}</div>` +
      sectionTitle('这个服务产生的关系') + `<div class="table-wrap" style="max-height:none;padding:0 8px 8px">${A.table(REL_COLS, [relationRows(x.relations)], { empty: '没有关系' })}</div>`);
  }
  function datasetBlock(src, sub, settings) {
    const x = E.explainDataset(src, sub, settings, S);
    return `<div class="card"><div class="card-title"><span>数据集实体</span><span class="desc mono">${esc(M.entitySets.dataset.name)}</span><span class="desc">业务键 <span class="mono">${esc(x.key)}</span></span></div>
      <div class="table-wrap" style="max-height:none">${fieldTable(x.fields)}</div>${sectionTitle('由程序生成的字段')}<div style="padding:0 16px 8px">${generatedBlock(x.generated)}</div></div>`;
  }
  function logPreview() {
    const sub = A.draftSub('log'), conv = A.validate('log').conv, countOf = n => (S.log.buckets24h.find(b => b[0] === n) || [0, 0])[1];
    const { cur, left } = serviceList('log', S.log.buckets24h.map(b => b[0]), n => `${fmtNum(countOf(n))} 篇日志`);
    const raw = `<pre class="record">${esc(JSON.stringify({ key: { service: cur }, doc_count: countOf(cur) }, null, 2))}</pre><p class="small muted">这是服务聚合查询返回的一个桶。doc_count 只在采集记录和试算结果里显示，不写入实体。</p>`;
    return summaryLine([`服务候选 ${conv.summary.services}`, `关系候选 ${sum(conv.summary.relations)}（${relLine(conv.summary.relations)}）`, conv.summary.excluded ? `排除 ${conv.summary.excluded}` : '', `窗口：最近 ${sub.connection.lookbackSeconds / 3600} 小时`, '点左边的服务，右边看它变成了什么']) +
      `<div class="tf">${left}${cur ? serviceDetail('log', cur, sub, raw) : ''}</div><div style="margin-top:16px">${datasetBlock('log', sub, A.state.settings)}</div>`;
  }
  function metricPreview() {
    const sub = A.draftSub('metric'), settings = A.state.settings, conv = A.validate('metric').conv, label = E.metricServiceLabel(sub);
    const groups = new Map(); for (const r of S.metric.rows) { const v = r[label]; if (hasVal(v)) groups.set(v, (groups.get(v) || []).concat(r)); }
    const { cur, left } = serviceList('metric', Array.from(groups.keys()).sort(), n => `${(groups.get(n) || []).length} 行 series`);
    const rows = groups.get(cur) || [];
    const raw = `<div class="table-wrap" style="max-height:260px">${A.table([{ label: '指标名', cls: 'mono' }, { label: '标签', cls: 'mono' }], rows.map(r => `<tr><td>${esc(r.__name__)}</td><td>${Object.entries(r).filter(([k]) => k !== '__name__').map(([k, v]) => `<span class="tag">${esc(k)}=${esc(v)}</span>`).join('')}</td></tr>`), { empty: '这个服务名下没有 series 行' })}</div><p class="small muted">series 行里标签 <code class="inline">${esc(label)}</code> 的值就是这个服务名。</p>`;
    const el = conv.elements[0];
    const element = el ? `<div class="card"><div class="card-title"><span>模型元素</span><span class="desc mono">${esc(el.name)}</span><span class="desc">每轮按发现的指标重新生成并最先提交</span></div>
      <div class="table-wrap" style="max-height:none">${A.table([{ label: '指标名', cls: 'mono' }, { label: '类型' }, { label: 'generator', cls: 'mono' }, { label: '怎么来的' }], el.metrics.map(m => `<tr><td>${esc(m.name)}</td><td>${A.badge(m.type, 'plain')} <span class="badge warn">未验证</span></td><td>${esc(m.generator)}</td><td class="small muted">指标名 + 服务名标签 <code class="inline">${esc(label)}="$service_name"</code> + 采集参数里的固定标签条件 ${sub.params.queryLabels.map(q => `<code class="inline">${esc(q.key)}=${esc(q.value)}</code>`).join(' ')}</td></tr>`))}</div></div>` : '';
    return summaryLine([`服务候选 ${conv.summary.services}`, `关系候选 ${sum(conv.summary.relations)}（${relLine(conv.summary.relations)}）`, `指标名 ${A.metric.names().length}`, `模型元素 ${conv.elements.length}`, '点左边的服务，右边看它变成了什么']) +
      `<div class="tf">${left}${cur ? serviceDetail('metric', cur, sub, raw) : ''}</div><div class="grid-two" style="margin-top:16px">${datasetBlock('metric', sub, settings)}${element}</div>`;
  }
  function tracePreview() {
    const sub = A.draftSub('trace'), settings = A.state.settings, conv = A.validate('trace').conv;
    const { cur, left } = serviceList('trace', S.trace.services.slice().sort(), n => { const p = S.trace.perService[n]; return p ? `采样 ${fmtNum(p.traces)} 条 trace` : '未采样'; });
    const p = cur && S.trace.perService[cur];
    const raw = `<pre class="record">${esc(JSON.stringify({ name: cur }, null, 2))}</pre>${p ? `<p class="small muted">本次采样：${fmtNum(p.traces)} 条 trace、${fmtNum(p.spans)} 个 span、${A.fmtBytes(p.bytes)}${p.atLimit ? '，达到每服务采样上限，拓扑可能不完整' : ''}。</p>` : ''}`;
    const edges = conv.edges || [];
    const calls = `<div class="card"><div class="card-title"><span>采样 trace → calls 关系</span><span class="desc">${edges.length} 条边；点开一行看每个属性怎么来的</span></div>
      <div class="table-wrap" style="max-height:none">${A.table([{ label: '父服务 → 子服务' }, { label: '调用次数', cls: 'num' }, { label: '交互类型' }, { label: '证据路由', cls: 'mono' }], edges.map(e => { const x = E.explainTraceEdge(e, sub, settings), k = 'tf-edge-' + e.src + '>' + e.dst, isOpen = A.ui.open(k);
        return [`<tr ${A.ui.rowAttr(k, isOpen)}><td><span class="mono">${esc(e.src)}</span> <span class="muted">→</span> <span class="mono">${esc(e.dst)}</span></td><td class="num">${fmtNum(e.count)}</td><td>${A.badge(x.fields.find(f => f.name === 'interaction_kind').value, 'plain')}</td><td>${e.routes.map(r => `<div>${esc(r)}</div>`).join('')}</td></tr>`,
          isOpen ? `<tr class="detail"><td colspan="4">${A.table([{ label: '属性', cls: 'mono' }, { label: '值' }, { label: '取自' }, { label: '说明' }], x.fields.map(f => `<tr><td class="mono">${esc(f.name)}</td><td>${valHtml(f.value, f.name)}</td><td>${A.badge(ORIGIN[f.origin] || f.origin, ORIGIN_TONE[f.origin] || '')}<div class="muted small mono">${esc(f.from)}</div></td><td class="small muted">${esc(f.note)}</td></tr>`))}</td></tr>` : ''].join(''); }))}</div></div>`;
    return summaryLine([`服务候选 ${conv.summary.services}`, `关系候选 ${sum(conv.summary.relations)}（${relLine(conv.summary.relations)}）`, '依赖聚合为空，calls 由采样的 trace 推导', '点左边的服务，右边看它变成了什么']) +
      `<div class="tf">${left}${cur ? serviceDetail('trace', cur, sub, raw) : ''}</div><div class="grid-two" style="margin-top:16px">${datasetBlock('trace', sub, settings)}</div><div style="margin-top:16px">${calls}</div>`;
  }

  // ---------- 夜莺：事件 → 告警实体 → affects 关系 ----------
  function alertPreview() {
    const sub = A.draftSub('alert'), settings = A.state.settings, conv = A.validate('alert').conv;
    const groups = E.groupAlerts(S, sub).groups, key = 'tf-alert', f = filterOf(key);
    const all = Array.from(groups.entries()).map(([k, g]) => { const h = E.alertHead(g); return { key: k, g, ruleName: h[2], severity: h[3], recovered: g.some(E.alertRecovered), size: g.length, trigger: h[5] }; });
    const list = all.filter(x => (!f.kw || x.ruleName.includes(f.kw) || x.key.includes(f.kw)) && (!f.st || (x.recovered ? 'recovered' : 'active') === f.st) && (!f.sev || String(x.severity) === f.sev)).sort((a, b) => b.trigger - a.trigger);
    const cur = list.find(x => x.key === tfState().alert) || list[0] || all[0];
    const pg = pageWith(list, key, cur);
    const items = pg.rows.map(x => item('alert', x.key, x === cur, `${esc(x.ruleName)} ${A.badge(x.severity + ' 级', 'plain')}`, `${x.recovered ? '已恢复' : '未恢复'}${x.size > 1 ? ' · ' + x.size + ' 条记录' : ''} · ${fmt(x.trigger)}`)).join('');
    const left = listCard('进入转换的告警（episode）', `${fmtNum(all.length)} 个`, `${kwInput(key, '规则名称')}${filtSelect(key, 'st', f.st, [{ v: '', label: '全部状态' }, { v: 'recovered', label: '已恢复' }, { v: 'active', label: '未恢复' }])}${filtSelect(key, 'sev', f.sev, [{ v: '', label: '全部级别' }, { v: '1', label: '1 级' }, { v: '2', label: '2 级' }, { v: '3', label: '3 级' }])}`, items || '<li class="muted" style="padding:10px 16px">没有匹配的告警</li>', pg.pager);
    const top = summaryLine([`告警 ${fmtNum(conv.summary.alerts)}`, `服务候选 ${conv.summary.byKind.service || 0}`, `关系候选 ${sum(conv.summary.relations)}`, conv.hints.length ? `提示 ${conv.hints.length}` : '', conv.warnings.length ? `警告 ${conv.warnings.length}` : '', '点左边的告警，右边看它变成了什么']);
    if (!cur) return top + `<div class="tf">${left}<div class="card"><p class="muted">没有进入转换的告警。</p></div></div>`;
    const x = E.explainAlertEpisode(S, sub, settings, cur.g);
    const known = { id: x.head[0], rule_id: x.head[1], rule_name: x.head[2], severity: x.head[3], is_recovered: x.head[4], trigger_time: x.head[5], recover_time: x.head[6], hash: x.head[7] };
    const combo = S.alert.tagCombos[x.head[9]] || [[], {}];
    const raw = `<pre class="record">${esc(JSON.stringify(known, null, 2))}</pre>
      <div class="small" style="margin-top:6px">解析后的标签（${combo[0].length} 个键）：${Object.entries(combo[1]).map(([k, v]) => `<span class="tag">${esc(k)}=${esc(v)}</span>`).join('')}</div>
      ${x.group.length > 1 ? `<p class="small muted">同一 episode 有 ${x.group.length} 条记录：${x.group.map(ev => `事件 ${ev[0]}（${E.alertRecovered(ev) ? '已恢复' : '未恢复'}）`).join('、')}。按“已恢复优先”取代表记录：事件 ${x.head[0]}。</p>` : ''}`;
    const mapped = conv.relations.find(r=>r.srcKey===cur.key);
    const rel = !mapped && x.svc ? '<tr><td colspan="3">关系未映射或端点已停用，不输出</td></tr>' : x.svc
      ? `<tr><td class="mono">${esc(mapped.type)}</td><td>本告警 → 服务 <span class="mono">${esc(E.serviceKey(x.svc, settings))}</span></td><td class="small muted">代表记录的标签 <code class="inline">${esc(x.hitLabel)}</code> 命中服务标签候选键，值是 <span class="mono">${esc(x.svc)}</span></td></tr>`
      : `<tr><td class="mono">affects</td><td><span class="badge warn">不关联服务</span></td><td class="small muted">没有任何服务标签候选键命中，correlation_status 为 unmatched，不猜服务</td></tr>`;
    const right = head(`事件 ${x.head[0]} <span class="muted">→</span> 告警实体 <span class="mono">${esc(M.entitySets.alert.name)}</span>`, `业务键 <span class="mono">${esc(x.key)}</span>`,
      sectionTitle('原始记录（代表记录）') + `<div style="padding:0 16px">${raw}</div>` +
      sectionTitle('字段怎么来的') + `<div class="table-wrap" style="max-height:none;padding:0 8px">${fieldTable(x.fields)}</div>` +
      sectionTitle('由程序生成的字段') + `<div style="padding:0 16px">${generatedBlock(x.generated)}</div>` +
      sectionTitle('这个告警产生的关系') + `<div class="table-wrap" style="max-height:none;padding:0 8px 8px">${A.table(REL_COLS, [rel])}</div>`);
    return top + `<div class="tf">${left}${right}</div>`;
  }

  const PREVIEW = { cmdb: cmdbPreview, log: logPreview, metric: metricPreview, trace: tracePreview, alert: alertPreview };
  A.transformPreview = src => PREVIEW[src]();
})();
