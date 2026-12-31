/* pages-common.js：五个子系统页面共用的派生数据、校验和页面骨架。 */
(function () {
  'use strict';
  const A = window.APP, S = A.S, M = A.M, E = A.E, esc = A.esc;
  const fmt = A.fmtTime, fmtNum = A.fmtNum;
  const hasVal = E.hasVal;
  const SOURCE_LABEL = { cmdb: 'CMDB', log: '日志', metric: '指标', trace: 'Trace', alert: '夜莺' };

  // ---------- 合成规则与模型的常用访问器 ----------
  A.cr = () => A.state.settings.composeRules || {};
  A.serviceKeys = () => A.cr().serviceKeys || [];
  A.entityTypeOpts = () => [{ v: '', label: '不转换' }].concat(Object.entries(M.entitySets).map(([k, es]) => ({ v: k, label: `${es.label} ${es.name}` })));

  // ---------- CMDB ----------
  let catalogCache = null;
  A.cmdb = {
    fieldCatalog() {
      if (catalogCache) return catalogCache;
      const map = new Map();
      for (const m of S.cmdb.models) for (const f of m.fields) {
        let x = map.get(f.name);
        if (!x) map.set(f.name, x = { name: f.name, label: f.label, type: f.type, models: [], devices: 0, common: false });
        if (!x.models.includes(m.id)) x.models.push(m.id);
      }
      for (const f of S.cmdb.commonFields) { let x = map.get(f.name); if (!x) map.set(f.name, x = { name: f.name, models: [], devices: 0 }); x.common = true; x.label = f.label; x.type = f.type; }
      for (const d of S.cmdb.devices) for (const [k, v] of Object.entries(d.fv)) { const x = map.get(k); if (x && hasVal(v)) x.devices++; }
      catalogCache = map;
      return map;
    },
    device(id) { return E.cmdbContext(S).byId.get(Number(id)); },
    classify(device, mapping) { return E.classify(device, mapping || A.cfg(A.state.subs.cmdb, 'mapping')); },
    relationsOf(id) { return S.cmdb.relations.filter(r => r[2] === Number(id) || r[3] === Number(id)); },
    categories() {
      // 分类树拍平：编码 → {code, name, depth, parent, devices, models}
      const out = new Map();
      const walk = (nodes, depth, parent) => { for (const n of nodes) { out.set(n.code, { code: n.code, name: n.name, depth, parent, devices: 0, models: new Set() }); walk(n.children || [], depth + 1, n.code); } };
      walk(S.cmdb.categories, 0, null);
      for (const d of S.cmdb.devices) { const c = out.get(d.model_category); if (c) { c.devices++; c.models.add(d.model_id); } }
      return out;
    },
  };

  // ---------- 指标 ----------
  A.metric = {
    names() { return E.unique(S.metric.rows.map(r => r.__name__)).sort(); },
    labelKeys() { return E.unique(S.metric.rows.flatMap(r => Object.keys(r).filter(k => k !== '__name__'))).sort(); },
    services() { const m = new Map(); for (const r of S.metric.rows) { const v = r.service_name; if (hasVal(v)) m.set(v, (m.get(v) || 0) + 1); } return Array.from(m.entries()).sort((a, b) => a[0].localeCompare(b[0])); },
  };

  // ---------- Trace ----------
  A.trace = {
    serviceRows() { return S.trace.services.slice().sort().map(name => ({ name, sampled: S.trace.perService[name] || null })); },
  };

  // ---------- 夜莺 ----------
  A.alert = {
    rules() {
      const by = new Map();
      for (const ev of S.alert.events) {
        let r = by.get(ev[1]); if (!r) by.set(ev[1], r = { id: String(ev[1]), name: ev[2], severity: ev[3], episodes: new Set(), svcEpisodes: new Set(), records: 0 });
        r.records++; r.episodes.add(`${ev[1]}:${ev[7]}:${ev[5]}`);
        if (ev[9] !== undefined && S.alert.tagCombos[ev[9]][1].service) r.svcEpisodes.add(`${ev[1]}:${ev[7]}:${ev[5]}`);
      }
      return Array.from(by.values());
    },
    tagsOf(ev) { return S.alert.tagCombos[ev[9]] || [[], {}]; },
  };

  // ---------- 服务身份（判定逻辑在合成规则里） ----------
  A.identity = {
    key(name) { return E.serviceKey(name, A.state.settings); },
    status(key) { return E.identityStatus(key, false, A.state.settings); },
  };
  // 记录详情里每个键的中文名：系统字段、关系属性，业务字段取模型里的显示名
  const KEY_LABELS = { __domain__: '域', __entity_type__: '实体类型', __entity_id__: '实体 ID', __category__: '类别', __method__: '写入方式', __first_observed_time__: '第一次观测时间',
    __last_observed_time__: '最近观测时间', __keep_alive_seconds__: '保活时间（秒）', environment: '环境', source: '来源', observed_sources: '观测来源（给出候选的子系统）', id: '实体 ID',
    __src_domain__: '起点域', __src_entity_type__: '起点实体类型', __src_entity_id__: '起点实体 ID', __dest_domain__: '终点域', __dest_entity_type__: '终点实体类型', __dest_entity_id__: '终点实体 ID',
    __relation_type__: '关系类型', __key: '业务键', display_name: '名称', service_key: '服务名', identity_status: '身份状态', evidence_url: '证据地址', evidence_kind: '证据类型',
    call_count: '调用次数', window_start: '窗口起点', window_end: '窗口终点', sampled: '来自采样', interaction_kind: '交互类型', health_check_count: '健康检查次数',
    evidence_trace_ids: '证据 trace', evidence_routes: '证据路由', last_interaction_time: '最近交互时间' };
  A.fieldLabel = (key, kind) => KEY_LABELS[key] || ((M.entitySets[kind] || { fields: [] }).fields.find(f => f.name === key) || {}).label || '';

  // ---------- 阶段导航条：四个阶段的进度状态、核心指标和状态徽标，按正在编辑的草稿计算 ----------
  // stageModel 产出结构化的指标，stageBar 负责排成步骤轨道；悬停提示放完整说明，窄屏截断时不丢信息
  const CHECK_SVG = '<svg width="12" height="12" viewBox="0 0 16 16" fill="none" stroke="currentColor" stroke-width="2.2" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true"><path d="M3.5 8.5l3 3 6-6.5"/></svg>';
  const STAGES = [
    { id: 'discover', name: '发现', sub: '采集入库' },
    { id: 'collect', name: '采集配置', sub: '选对象' },
    { id: 'mapping', name: '映射配置', sub: '转换' },
    { id: 'input', name: '输入', sub: '写入' },
  ];
  const fmtK = n => fmtNum(n);
  const kindLineOf = byKind => Object.keys(byKind || {}).map(k => `${E.KIND_LABEL[k]} ${byKind[k]}`).join('、');
  // 指标片段 [数字, 单位]；徽标 { t, tone }；note 是没有可拆指标时的说明文字
  A.stageModel = (src, view) => {
    const sub = A.state.subs[src], st = A.state, dirty = A.anyDirty(sub);
    const s = { dirty, stages: {} };
    for (const d of STAGES) s.stages[d.id] = { parts: [], badges: [], note: '', noteTone: '', detail: '' };
    const collectNote = (parts, detail, badges) => { s.stages.collect = Object.assign(s.stages.collect, { parts, detail, badges: badges || [] }); };
    if (sub.status !== 'collected') {
      s.stages.discover = sub.status === 'unconfigured'
        ? { parts: [], badges: [], note: '还没有配置连接', noteTone: 'warn', detail: '先到“发现”配置连接并保存，再立即采集' }
        : { parts: [], badges: [], note: '还没有原始数据', noteTone: 'muted', detail: '连接已保存，点“立即采集”把原始数据拿进来' };
      for (const id of ['collect', 'mapping', 'input']) s.stages[id] = { parts: [], badges: [], note: '—', noteTone: 'muted', detail: '完成一次采集后才能使用这个阶段' };
    } else {
      const c = A.cfg(sub, 'collect'), v = A.validate(src), conv = v.conv, sm = (conv && conv.summary) || {}, byKind = sm.byKind || {};
      const sum = o => Object.values(o || {}).reduce((a, b) => a + b, 0);
      const entTotal = Object.values(byKind).reduce((a, b) => a + b, 0);
      const mapBadges = [];
      if (conv && conv.skipped.length) mapBadges.push({ t: `跳过 ${conv.skipped.length}`, tone: '' });
      if (v.warnings.length) mapBadges.push({ t: `警告 ${v.warnings.length}`, tone: 'warn' });
      if (v.errors.length) mapBadges.push({ t: `错误 ${v.errors.length}`, tone: 'err' });
      const mapParts = entTotal ? [['实体', entTotal], ['关系', sum(sm.relations)]] : [];
      const mapNote = mapParts.length ? '' : '没有实体';
      if (src === 'cmdb') {
        const ctx = E.cmdbContext(S), inc = new Set(c.include), mapping = A.cfg(sub, 'mapping'), kinds = {}; let none = 0;
        for (const id of c.include) { const d = ctx.byId.get(id); if (d) { const k = E.classify(d, mapping).kind; if (k) kinds[k] = (kinds[k] || 0) + 1; else none++; } }
        let touch = 0; for (const r of S.cmdb.relations) if (inc.has(r[2]) || inc.has(r[3])) touch++;
        const kindLine = kindLineOf(kinds);
        s.stages.discover = { parts: [['设备', S.cmdb.devices.length], ['关系', S.cmdb.relations.length]], badges: [], note: '', noteTone: '', detail: `原始层共 ${S.cmdb.devices.length} 台设备、${S.cmdb.relations.length} 条设备关系` };
        const cb = c.include.length ? (none ? [{ t: `不转换 ${none}`, tone: 'warn' }] : []) : [];
        collectNote(c.include.length ? [['已选', c.include.length], ['相关关系', touch]] : [], c.include.length ? `已选 ${c.include.length} 台（${kindLine || '还没有勾选'}）· 相关关系 ${touch} 条` : '采集范围不能为空，到采集配置勾选设备', cb);
        if (!c.include.length) { s.stages.collect.note = '还没有勾选设备'; s.stages.collect.noteTone = 'warn'; }
      } else if (src === 'alert') {
        const rules = A.alert.rules(), inRules = rules.filter(r => !c.excludeRules.includes(r.id)).length, eps = new Set(S.alert.events.map(e => E.alertKey(e))).size;
        s.stages.discover = { parts: [['事件', fmtK(S.alert.events.length)], ['episode', fmtK(eps)]], badges: [], note: '', noteTone: '', detail: `原始层 ${fmtK(S.alert.events.length)} 条事件，归并为 ${fmtK(eps)} 个告警 episode` };
        collectNote([['规则', inRules]], `进入转换 ${inRules} 个规则${c.excludeRules.length ? `，排除 ${c.excludeRules.length} 个` : ''}`, c.excludeRules.length ? [{ t: `排除 ${c.excludeRules.length}`, tone: '' }] : []);
      } else {
        const discovered = src === 'log' ? S.log.buckets24h.map(b => b[0]) : src === 'metric' ? A.metric.services().map(x => x[0]) : S.trace.services;
        const inCount = discovered.filter(n => !c.excludeServices.includes(n)).length;
        s.stages.discover = src === 'log'
          ? { parts: [['字段', Object.keys(S.log.fields).length], ['服务', S.log.buckets24h.length]], badges: [], note: '', noteTone: '', detail: `${Object.keys(S.log.fields).length} 个字段 · 窗口内 ${S.log.buckets24h.length} 个服务` }
          : src === 'metric'
            ? { parts: [['series', S.metric.rows.length], ['服务', A.metric.services().length]], badges: [], note: '', noteTone: '', detail: `${S.metric.rows.length} 行 series · ${A.metric.names().length} 个指标名 · ${A.metric.services().length} 个服务` }
            : { parts: [['服务', S.trace.services.length], ['采样', fmtK(S.trace.sampleTraces.length)]], badges: [], note: '', noteTone: '', detail: `${S.trace.services.length} 个服务 · 采样 trace ${fmtK(S.trace.sampleTraces.length)} 条` };
        collectNote([['服务', inCount]], `进入转换 ${inCount} 个服务${c.excludeServices.length ? `，排除 ${c.excludeServices.length} 个` : ''}`, c.excludeServices.length ? [{ t: `排除 ${c.excludeServices.length}`, tone: '' }] : []);
      }
      let mapDetail = `${kindLineOf(byKind) || '没有实体'} · 关系 ${sum(sm.relations)}`;
      if (conv && conv.skipped.length) mapDetail += ` · 跳过 ${conv.skipped.length}`;
      if (v.warnings.length) mapDetail += ` · 警告 ${v.warnings.length}`;
      if (v.errors.length) mapDetail += ` · 错误 ${v.errors.length}`;
      if (src === 'metric' && conv && conv.elements.length) mapDetail += ` · 模型元素 ${conv.elements.length}`;
      if (src === 'trace' && sm.relations && sm.relations.calls) mapDetail += `（其中 calls ${sm.relations.calls}）`;
      s.stages.mapping = { parts: mapParts, badges: mapBadges, note: mapNote, noteTone: 'warn', detail: mapDetail };
    }
    // 输入阶段：试算状态决定主文字和徽标（未采集的已在上面置为“—”）
    const tr = st.trial[src];
    let inputCell;
    if (!tr) inputCell = { note: '还没有试算', noteTone: 'muted', detail: '到输入页点“试算”，通过后生成可写入的数据' };
    else if (tr.stamp !== A.stamp()) inputCell = { note: '试算已过期', noteTone: 'warn', detail: '配置或数据在试算后变了，需要重新试算' };
    else if (tr.errors.length) inputCell = { parts: [['实体', tr.entities.length], ['关系', tr.relations.length]], badges: [{ t: `${tr.errors.length} 个错误`, tone: 'err' }], note: '', noteTone: '', detail: `试算有 ${tr.errors.length} 个错误，修正后重新试算才能写入` };
    else if (!tr.eligible) inputCell = {note:tr.staleSource?'旧快照试算':tr.full?'离线试算':'局部试算',noteTone:'warn',detail:'需在线完成全部启用来源试算才能确认'};
    else inputCell = { parts: [['实体', tr.entities.length], ['关系', tr.relations.length]], badges: [{ t: '可写入', tone: 'ok' }], note: '', noteTone: '', detail: `试算通过：实体 ${tr.entities.length} 个、关系 ${tr.relations.length} 条，可以写入` };
    if (sub.status === 'collected') s.stages.input = Object.assign({ parts: [], badges: [], note: '', noteTone: '', detail: '' }, inputCell);

    // 每一步的进度样式：当前页最高优先；其余按是否完成给“已完成对勾”或“未完成”
    for (const d of STAGES) {
      const cell = s.stages[d.id], ready = d.id === 'discover' || sub.status === 'collected';
      let state = 'todo', dotNum = STAGES.indexOf(d) + 1;
      if (!ready) state = 'locked';
      else if (d.id === view) state = 'current';
      else if (d.id === 'discover') state = sub.status === 'collected' ? 'done' : 'current';
      else if (d.id === 'collect' && sub.savedAt.collect && !A.isDirty(sub, 'collect')) state = 'done';
      else if (d.id === 'mapping' && sub.savedAt.mapping && !A.isDirty(sub, 'mapping')) state = 'done';
      else if (d.id === 'input' && cell.badges.some(b => b.tone === 'ok')) state = 'done';
      cell.state = state; cell.dotNum = dotNum;
      cell.lockedReason = !ready ? (sub.status === 'unconfigured' ? '先配置连接并采集一次' : '先完成一次采集') : '';
    }
    return s;
  };

  // 规则说明默认折叠：页面上只留操作提示，细则点开才看
  A.rules = (inner, title) => `<details class="rules"><summary>${esc(title || '查看规则')}</summary><div class="rules-body">${inner}</div></details>`;

  const NO_TRANSLATE = /series|episode|calls/;
  A.stageBar = (src, view) => {
    const m = A.stageModel(src, view), sys = A.sys(src), sub = A.state.subs[src];
    const items = STAGES.map(d => {
      const c = m.stages[d.id], active = d.id === view, disabled = c.state === 'locked';
      const inner = `<span class="step-rail"><span class="step-dot" aria-hidden="true">${c.state === 'done' ? CHECK_SVG : c.dotNum}</span><span class="step-line" aria-hidden="true"></span></span>` +
        `<span class="step-titles"><span class="step-name">${d.name}</span><span class="step-sub">${d.sub}</span></span>` +
        `<span class="step-meta">${c.parts.map(([u, v]) => `<span class="m"><span class="u"${NO_TRANSLATE.test(u) ? ' translate="no"' : ''}>${esc(u)}</span><b>${esc(v)}</b></span>`).join('')}${c.note ? `<span class="m-note ${c.noteTone || ''}">${esc(c.note)}</span>` : ''}${c.badges.map(b => `<span class="m-tag ${b.tone || ''}">${esc(b.t)}</span>`).join('')}</span>`;
      const titleAttr = c.detail ? ` title="${esc(c.detail)}"` : '';
      const cls = `step ${c.state}`;
      const link = disabled
        ? `<span class="${cls} disabled" aria-disabled="true"${titleAttr}>${inner}</span>`
        : `<a class="${cls}" href="#/${src}/${d.id}"${active ? ' aria-current="step"' : ''}${titleAttr}>${inner}</a>`;
      return `<li class="step-item ${c.state}">${link}</li>`;
    }).join('');
    // “从头走一遍”是演示设施：地址带 ?demo=1 时才出现
    const restart = A.demo && sub.status === 'collected' ? A.btn('从头走一遍', 'restart-subsystem', { size: 'sm', kind: 'ghost', data: { src }, disabled: !A.can('conn'), title: A.can('conn') ? `把${sys.title}恢复为还没有配置连接，按顺序做连接、采集、勾选、映射、写入` : '当前角色不能配置连接，不能从头走一遍' }) : '';
    return `<nav class="stage-bar" aria-label="${esc(sys.title)}的四个阶段"><ol class="step-track">${items}</ol><div class="stage-side">${m.dirty ? '<span class="badge warn">按未保存的修改计算</span>' : ''}${restart}</div></nav>`;
  };
  A.on('restart-subsystem', el => {
    const sys = A.sys(el.dataset.src);
    A.modal({ title: `从头走一遍 ${sys.title}`, body: `<p>会把${sys.title}恢复为“还没有配置连接”：连接设置、采集配置、映射配置回到初始状态，试算结果清空。原始数据不变。</p><p class="small muted">映射配置恢复为默认映射；连接地址恢复为默认值，凭据需要重新填写。</p>`,
      actions: [{ label: '取消', action: 'modal-close' }, { label: '重置并开始', action: 'restart-confirm', kind: 'danger', primary: true, data: { src: sys.id } }] });
  });
  A.on('restart-confirm', el => {
    const src = el.dataset.src, sub = A.state.subs[src], fresh = M.defaultSubsystems(S.collectedAt)[src], st = A.state;
    Object.assign(sub, { status: 'unconfigured', dataTime: null, collectError: null, collectSeconds: null, draft: null, savedAt: {}, collect: A.clone(fresh.collect), mapping: A.clone(fresh.mapping), connection: Object.assign(A.clone(fresh.connection), { hasCredentials: false }) });
    // 读取参数（params）只有指标有；其余子系统保持没有这个键
    if (fresh.params) sub.params = A.clone(fresh.params); else delete sub.params;
    if (src === 'cmdb') sub.collect = { include: [] };
    delete st.trial[src]; st.ui.connDraft = null; st.ui.connTest = null; st.ui.busy = null; st.ui.savedNote = null; st.ui.tab['map-' + src] = null; if (st.ui.tf) delete st.ui.tf[src];
    A.closeModal(); A.go('#/' + src + '/discover');
    A.toast(`${A.sys(src).title}已重置，从配置连接开始`, 'ok');
  });
  A.kindBadge = kind => A.badge(E.KIND_LABEL[kind] || kind, M.kindTone(kind));
  A.identityBadge = s => A.badge(s, s === 'verified' ? 'ok' : s === 'mapped' ? 'info' : 'warn');
  A.levelBadge = level => A.badge(level === 'error' ? '错误' : level === 'warning' ? '警告' : '提示', level === 'error' ? 'err' : level === 'warning' ? 'warn' : '');
  A.hintList = items => A.table([{ label: '级别', cls: 'nowrap' }, { label: '类型', cls: 'nowrap' }, { label: '对象' }, { label: '说明' }],
    items.map(i => `<tr><td>${A.levelBadge(i.level)}</td><td class="mono">${esc(i.type)}</td><td>${esc(i.object || '')}</td><td>${i.text}</td></tr>`), { empty: '没有提示和错误' });

  // ---------- 写入前核对模型：映射引用的实体类型、字段、关系元素都在当前模型里 ----------
  A.modelCheck = () => {
    if (A.state.ui.modelOffline) return {ok:false,text:'模型离线，禁止写入'};
    const missing = [];
    for (const src of A.enabledSources()) {
      const sub = A.state.subs[src];
      if (sub.status !== 'collected' || sub.collectError) continue;
      const m = sub.mapping;
      for (const e of m.entities || []) if (e.entityType && !M.entitySets[e.entityType]) missing.push(`${A.sys(src).title}：实体类型 ${e.entityType} 不在当前模型里`);
      for (const [kind, list] of Object.entries(m.fields || {})) for (const f of list || []) {
        if (!M.entitySets[kind]) continue;
        if (!M.mappableFields(kind).some(x => x.name === f.name)) missing.push(`${A.sys(src).title}：字段 ${kind}.${f.name} 不在当前模型里`);
      }
      for (const r of m.relations || []) if (r.type && !M.relationTypes.includes(r.type)) missing.push(`${A.sys(src).title}：关系类型 ${r.type} 不在当前模型里`);
    }
    return missing.length
      ? { ok: false, text: `未通过：${missing[0]}${missing.length > 1 ? `（另有 ${missing.length - 1} 处）` : ''}，本轮不写入` }
      : { ok: true, text: '通过：映射用到的实体类型、字段和关系元素都在当前模型里' };
  };

  // ---------- 采集的步骤和结果（各子系统文档第 2 节）----------
  const COLLECT = {
    cmdb: () => ({ steps: ['登录', '读设备模型', '读通用字段', '读模型分类树', '读关系类型', '读设备', '读设备关系', '汇总字段目录'],
      res: ['成功', `成功，${S.cmdb.models.length} 个模型`, `成功，${S.cmdb.commonFields.length} 个字段`, `成功，${S.cmdb.categories.length} 个顶层分类`, `成功，${S.cmdb.relationTypes.length} 种`, `成功，${S.cmdb.devices.length} 台设备`, `成功，${S.cmdb.relations.length} 条关系`, `成功，${A.cmdb.fieldCatalog().size} 个字段名`] }),
    log: () => ({ steps: ['读字段能力表', '校验字段数和服务字段', '服务聚合第一页', '翻页到最后一页'],
      res: [`成功，${Object.keys(S.log.fields).length} 个字段，${A.fmtBytes(S.log.fieldCapsBytes)}`, `通过：服务字段 ${esc(A.cfg(A.state.subs.log, 'connection').serviceField)} 可聚合`, `成功，${S.log.buckets24h.length} 个服务桶，${A.fmtBytes(S.log.buckets24hBytes)}`, `第二页 0 桶，停止，${A.fmtBytes(S.log.page2Bytes)}`] }),
    metric: () => ({ steps: ['组装查询参数', '读取 series 行', '校验响应', '读取指标类型', '汇总字段目录'],
      res: [`选择器 ${A.cfg(A.state.subs.metric, 'params').selectors.length} 条，窗口 ${A.cfg(A.state.subs.metric, 'params').lookbackSeconds} 秒`, `成功，${S.metric.rows.length} 行，${A.fmtBytes(S.metric.rawBytes)}`, `是列表，${S.metric.rows.length} 行，未达到上限`, '跳过：读取指标类型的开关是关的（这个部署的 /metadata 返回 400）', `指标名 ${A.metric.names().length}、标签键 ${A.metric.labelKeys().length}、服务 ${A.metric.services().length}`] }),
    trace: () => ({ steps: ['读服务名清单', '读依赖聚合', '逐服务采样 trace', '汇总'],
      res: [`成功，${S.trace.services.length} 个服务名`, '0 条，依赖为空，走回退采样', `${S.trace.totals.requests} 次请求，${S.trace.totals.traces} 条，${A.fmtBytes(S.trace.totals.bytes)}`, `去重后 ${S.trace.totals.unique} 条，${fmtNum(S.trace.totals.spans)} 个 span，${A.fmtSeconds ? '' : ''}用时约 27 秒`] }),
    alert: () => ({ steps: ['登录', '计算采集窗口', '读当前表', '读历史表'],
      res: ['成功', '起点 = 上次成功时间 − 300 秒，终点 = 现在', `total = ${S.alert.activeTotal}`, `total = ${fmtNum(S.alert.historyTotal)}，${fmtNum(S.alert.events.length)} 条，约 2.3 MB`] }),
  };
  A.pages.collectSteps = src => COLLECT[src]().steps;
  A.pages.collectResult = (src, i) => COLLECT[src]().res[i];

  // ---------- 校验：用正在编辑的配置试转一遍，收集错误和警告 ----------
  A.validate = src => {
    const sub = A.state.subs[src];
    const draft = Object.assign({}, sub, { collect: A.cfg(sub, 'collect'), mapping: A.cfg(sub, 'mapping'), params: (sub.draft && sub.draft.params) || sub.params });
    let conv;
    try { conv = E.convert(src, S, draft, A.state.settings, A.state.lastWritten); } catch (err) { return { errors: [{ level: 'error', type: 'exception', text: String(err) }], warnings: [], conv: null }; }
    const errors = conv.errors.slice(), warnings = conv.warnings.slice();
    const m = draft.mapping;
    if (src === 'cmdb') {
      const inc = new Set(draft.collect.include);
      // 映射引用的实体类型必须还在模型里（模型变了映射没跟上的情况）
      for (const e of m.entities || []) if (e.entityType && !M.entitySets[e.entityType]) errors.push({ level: 'error', type: 'entity-type-missing', object: `记录 ${e.record}`, text: `实体映射引用的实体类型 ${e.entityType} 不在当前模型里，转换会跳过它` });
      for (const kind of Object.keys(m.fields || {})) for (const e of m.fields[kind]) {
        const known = !!M.entitySets[kind] && !!M.mappableFields(kind).find(f => f.name === e.name);
        const label = (M.mappableFields(kind).find(f => f.name === e.name) || {}).label || e.name;
        if (!known) errors.push({ level: 'error', type: 'field-missing', object: `${E.KIND_LABEL[kind]} · ${e.name}`, text: `字段映射的目标字段 ${e.name} 不在当前模型的 ${M.entitySets[kind] ? M.entitySets[kind].name : kind} 里，转换会跳过它` });
        if (e.required && !E.fieldPaths(e).length) errors.push({ level: 'error', type: 'required-no-path', object: `${E.KIND_LABEL[kind]} · ${e.name}`, text: `必填字段“${label}”没有配候选路径` });
        if (!E.fieldPaths(e).length) warnings.push({ level: 'warning', type: 'no-path', object: `${E.KIND_LABEL[kind]} · ${e.name}`, text: `字段“${label}”没有配候选路径，同步后${label}会是空的` });
        // 候选路径的写法与设备无关，这里整体检查一遍：前缀写错的路径在任何设备上都取不到值
        for (const p of E.fieldPaths(e)) { const bad = E.pathFormError(S, p); if (bad) warnings.push({ level: 'warning', type: 'path-form', object: `${E.KIND_LABEL[kind]} · ${e.name}`, text: `候选路径 ${p} 的写法不对：${bad}` }); }
      }
      // 关系映射：引用的关系元素要存在，端点组合要能由 CMDB 的设备产生
      const em = E.entityMapOf(m);
      const producible = E.unique((m.entities || []).map(e => e.entityType).filter(Boolean).concat([em.default, 'service']).filter(Boolean));
      for (const r of m.relations || []) {
        if (r.from && r.from.startsWith('cmdbRelation:') && r.type) {
          const ct = r.from.slice('cmdbRelation:'.length);
          if (!M.relationTypes.includes(r.type)) errors.push({ level: 'error', type: 'relation-missing', object: ct, text: `关系映射引用的关系类型 ${r.type} 不在当前模型里，这类关系会被跳过` });
          else if (!producible.some(a => producible.some(b => M.isLegalPair(a, r.type, b)))) errors.push({ level: 'error', type: 'illegal-mapping', object: ct, text: `CMDB 关系类型 ${ct} 对应的 ${r.type} 没有 CMDB 能产生的合法端点组合` });
        }
        for (const attr of Object.values(r.attrs || {})) if (attr.mode === 'template') for (const ph of E.placeholdersOf(attr.template)) if (!['url', 'source_device_id', 'target_device_id', 'relation_id'].includes(ph)) errors.push({ level: 'error', type: 'template', object: attr.template, text: `证据地址模板里的占位符 {${ph}} 不在可用列表里` });
      }
      // 设为服务的模型下要有一台被勾选的设备，否则这个设置这一轮不起作用
      const svcModels = (m.entities || []).filter(e => e.entityType === 'service' && e.record !== '*').map(e => e.record);
      const hasService = S.cmdb.devices.some(d => inc.has(d.id) && E.classify(d, m).kind === 'service');
      if (svcModels.length && !hasService) warnings.push({ level: 'warning', type: 'no-service-device', object: `模型 ${svcModels.join('、')}`, text: `模型 ${svcModels.join('、')} 设为服务，但采集范围内没有勾选它们的设备，这一轮不会产生服务实体` });
    }
    // 采集配置的检查（各子系统界面文档第 3 节）
    const c = draft.collect, scopeLabel = { cmdb: '采集范围', log: '排除清单', metric: '排除清单', trace: '排除清单', alert: '排除的规则' }[src];
    // 这一段的检查项带 part: 'collect'，只在采集配置页的保存弹窗里出现；其余检查项（转换产生的、下面映射配置的）都算映射配置
    const dupCheck = (list, what) => { if (new Set(list).size !== list.length) errors.push({ level: 'error', type: 'duplicate', part: 'collect', object: scopeLabel, text: `${scopeLabel}里有重复的${what}` }); };
    if (src === 'cmdb') {
      if (!c.include.length) errors.push({ level: 'error', type: 'empty-scope', part: 'collect', object: scopeLabel, text: '采集范围不能为空：至少勾选一台设备' });
      dupCheck(c.include, '设备 id');
      const missing = c.include.filter(id => !E.cmdbContext(S).byId.has(id));
      if (missing.length) warnings.push({ level: 'warning', type: 'missing-device', part: 'collect', object: missing.join('、'), text: `设备 ${missing.join('、')} 已不在原始数据里，转换时跳过它们` });
    } else if (src === 'alert') {
      dupCheck(c.excludeRules, '规则');
      const known = new Set(S.alert.events.map(e => String(e[1])));
      const miss = c.excludeRules.filter(r => !known.has(r));
      if (miss.length) warnings.push({ level: 'warning', type: 'stale-exclude', part: 'collect', object: miss.join('、'), text: `被排除的规则 ${miss.join('、')} 在原始数据里没有出现过，这条排除暂时不生效` });
    } else {
      dupCheck(c.excludeServices, '服务名');
      const known = new Set(src === 'log' ? S.log.buckets24h.map(b => b[0]) : src === 'metric' ? A.metric.services().map(x => x[0]) : S.trace.services);
      const miss = c.excludeServices.filter(x => !known.has(x));
      if (miss.length) warnings.push({ level: 'warning', type: 'stale-exclude', part: 'collect', object: miss.join('、'), text: `被排除的服务 ${miss.join('、')} 不在最近一次采集的清单里，这条排除暂时不生效` });
    }
    // 映射配置的检查
    const provided = ['key', 'rawKey'];
    if (src === 'log') {
      for (const f of (m.fields || {}).service || []) if (f.required && !provided.includes(f.mode) && f.mode !== 'derived') warnings.push({ level: 'warning', type: 'required-unavailable', object: f.name, text: `对 ${f.name} 开了必填，但日志数据取不到这个字段的值，每轮试算都会报错` });
      const fc = Object.keys(S.log.fields).length, mf = A.cfg(draft, 'connection').maxFields;
      if (fc > mf) errors.push({ level: 'error', type: 'max-fields', object: '数据集', text: `字段能力表有 ${fc} 个字段，超过上限 ${mf}` });
      else if (fc > mf * 0.9) warnings.push({ level: 'warning', type: 'max-fields', object: '数据集', text: `字段能力表有 ${fc} 个字段，接近上限 ${mf}` });
    }
    if (src === 'metric') {
      const dn = (m.params || {}).datasetName;
      if (!String(dn || '').trim()) errors.push({ level: 'error', type: 'dataset-name', object: '数据集名称', text: '数据集名称不能为空' });
      else if (['app-log-*', 'service-traces'].includes(dn)) errors.push({ level: 'error', type: 'dataset-name', object: dn, text: `数据集名称 ${dn} 与日志或 Trace 的数据集重名` });
      const label = E.metricServiceLabel({ mapping: m });
      if (!String(label || '').trim()) errors.push({ level: 'error', type: 'label', object: '服务名标签', text: '服务名标签不能为空' });
    }
    if (src === 'trace') {
      const calls = (m.relations || []).find(r => r.from === 'callEdge');
      const mk = (calls && calls.params && calls.params.healthCheckMarkers) || [];
      if (!mk.length) errors.push({ level: 'error', type: 'markers', object: '健康检查标记', text: '健康检查标记清单不能为空' });
      const bad = mk.filter(x => !String(x).startsWith('/'));
      if (bad.length) errors.push({ level: 'error', type: 'markers', object: bad.join('、'), text: `健康检查标记 ${bad.join('、')} 不以 / 开头` });
    }
    if (src === 'alert') {
      for (const f of (m.fields || {}).alert || []) if (f.required && !f.mode) errors.push({ level: 'error', type: 'required-no-mode', object: f.name, text: `标为必填的字段 ${f.name} 没有配取值方式` });
      if (!E.serviceLabelKeys({ mapping: m }).length) errors.push({ level: 'error', type: 'labels', object: '服务标签', text: '至少要有一个服务标签候选键' });
    }
    for (const x of errors.concat(warnings)) if (!x.part) x.part = 'mapping';
    return { errors, warnings, conv };
  };

  // ---------- 保存配置的通用流程 ----------
  // mode='check' 只看校验结果（页面的“校验”按钮），默认走保存
  A.saveConfig = (src, part, okMsg, mode) => {
    // 只列当前页面这份配置的检查项：采集配置页不看字段映射的警告，映射配置页也不被采集配置的错误挡住（cmdb-ui.md 第 3 节、4.4 节）
    const all = A.validate(src), v = { errors: all.errors.filter(x => (x.part || 'mapping') === part), warnings: all.warnings.filter(x => (x.part || 'mapping') === part) };
    const block = (list, tone, title) => list.length ? A.alertBox(tone, title, `<ul style="margin:4px 0 0 16px;padding:0">${list.map(x => `<li>${x.text}${x.object ? ` <span class="muted small">(${esc(x.object)})</span>` : ''}</li>`).join('')}</ul>`) : '';
    if (v.errors.length) { A.modal({ title: '不能保存：有错误', body: block(v.errors, 'error', `${v.errors.length} 个错误`) + (v.warnings.length ? block(v.warnings, 'warn', `另有 ${v.warnings.length} 个警告`) : '') + `<p class="small muted">请修正错误后再保存。</p>`, actions: [{ label: '知道了', action: 'modal-close', primary: true }] }); return; }
    if (mode === 'check' && !v.warnings.length) { A.toast('校验通过，没有错误和警告', 'ok'); return; }
    A.modal({ title: mode === 'check' ? '校验结果' : '保存前确认', body: (v.warnings.length ? block(v.warnings, 'warn', `${v.warnings.length} 个警告，不影响保存`) : '<p class="muted">校验通过，没有错误和警告。</p>') + `<p class="small muted">保存后，之前的试算结果会标为“已过期”，需要重新试算才能写入。</p>`,
      actions: [{ label: mode === 'check' ? '关闭' : '取消', action: 'modal-close' }, { label: '确认保存', action: 'save-config-confirm', primary: true, data: { src, part, msg: okMsg } }] });
  };
  A.on('save-config-confirm', el => { if (!A.can('cfg') || (el.dataset.part==='mapping' && A.state.ui.modelOffline)) return; const src = el.dataset.src, part = el.dataset.part, sub = A.state.subs[src]; A.savePart(sub, part); A.state.ui.savedNote = { src, part, msg: el.dataset.msg }; A.closeModal(); A.toast(el.dataset.msg, 'ok'); });
  A.on('discard-draft', el => { const sub = A.state.subs[el.dataset.src]; A.discardDraft(sub); A.render(); A.toast('已放弃未保存的修改'); });

  // ---------- 列表页共用的小片段：行展开、筛选、分页 ----------
  const PAGE = 20;
  A.ui = {
    PAGE,
    // data-focus：展开会整页重绘，靠它把键盘焦点还给同一行
    rowAttr: (key, isOpen) => `class="expandable ${isOpen ? 'open' : ''}" data-action="toggle-open" data-key="${esc(key)}" data-focus="row-${esc(key)}" tabindex="0" aria-expanded="${isOpen ? 'true' : 'false'}" title="展开或收起这一行"`,
    detail: (n, html) => `<tr class="detail"><td colspan="${n}">${html}</td></tr>`,
    open: key => !!A.state.ui.open[key],
    filterOf: key => A.state.ui.filter[key] || {},
    kwInput: (key, placeholder) => { let p = placeholder || '关键词'; if (!p.endsWith('…')) p += '…'; return A.input((A.state.ui.filter[key] || {}).kw || '', 'noop', { part: 'filter', key, pagekey: key, bind: 'kw', instant: true, placeholder: p, focus: 'kw-' + key, small: true }); },
    filtSelect: (key, field, value, options) => `<select class="control sm" name="filter-${esc(key)}-${esc(field)}" aria-label="${esc((options[0] && options[0].label) || field)}" autocomplete="off" data-action="noop" data-part="filter" data-key="${key}" data-pagekey="${key}" data-bind="${field}">${options.map(o => `<option value="${esc(o.v)}" ${String(o.v) === String(value || '') ? 'selected' : ''}>${esc(o.label)}</option>`).join('')}</select>`,
    filtSwitch: (key, field, checked, label) => A.switch(checked, 'noop', { data: { part: 'filter', key, pagekey: key, bind: field }, label }),
    slicePage(list, key) { const p = Math.min(Math.max(1, A.state.ui.tab[key] || 1), Math.max(1, Math.ceil(list.length / PAGE))); return { rows: list.slice((p - 1) * PAGE, p * PAGE), page: p, total: list.length }; },
  };
  window.addEventListener('hashchange', () => { A.state.ui.savedNote = null; });

  // ---------- 页面骨架 ----------
  A.pages.settingTabs = () => [
    { id: 'workspace', label: '工作空间与写入' }, { id: 'schedule', label: '子系统与调度' }, { id: 'compose', label: '合成规则' },
    { id: 'model', label: '模型' }, { id: 'data', label: '数据' }, { id: 'users', label: '用户' },
  ];
  function gatePage(sys, sub, view) {
    const what = sub.status === 'unconfigured' ? '还没有配置连接' : '还没有成功采集过';
    return A.pageHead(esc(sys.name) + ` <span class="muted" style="font-weight:400">· ${{ collect: '整理 · 采集配置', mapping: '整理 · 映射配置', input: '输入' }[view] || ''}</span>`, [], '') +
      A.alertBox('warn', `此页面暂不可用：${what}`, `<p>请先在“发现”页${sub.status === 'unconfigured' ? '配置连接并' : ''}完成一次采集，原始数据入库后才能整理和输入。</p><p>${A.btn('去发现', 'go', { data: { to: `#/${sys.id}/discover` }, kind: 'primary', size: 'sm' })}</p>`);
  }
  A.gatePage = gatePage;
  A.on('go', el => A.go(el.dataset.to));
  // 带页键的分页：页码存在 state.ui.tab[key] 里
  A.pagerKey = (key, total, page, pageSize) => {
    const pages = Math.max(1, Math.ceil(total / pageSize));
    return `<div class="pager">${A.btn('上一页', 'page', { size: 'sm', disabled: page <= 1, data: { key, page: page - 1 } })}<span>第 ${page} / ${pages} 页，共 ${fmtNum(total)} 条</span>${A.btn('下一页', 'page', { size: 'sm', disabled: page >= pages, data: { key, page: page + 1 } })}</div>`;
  };
  M.subsystems.forEach(sys => {
    A.pages[sys.id] = r => {
      const sub = A.state.subs[sys.id];
      const view = ['discover', 'collect', 'mapping', 'input'].includes(r.view) ? r.view : 'discover';
      if (view !== 'discover' && sub.status !== 'collected') return gatePage(sys, sub, view);
      return (A.pages['_' + view] || (() => ''))(sys, r);
    };
  });
  // 每个子系统页头都要带的写入目标
  A.target = () => `写入目标 <b>${esc(A.state.settings.workspace)}</b>`;
})();
