/* pages-input.js：五个子系统的“输入”页（试算与写入），以及公共的“同步”和“设置”页面。
   页面定义见各子系统的 *-ui.md 第 5 节、global-settings.md 第 4 节、sync-engine.md 第 8 节。 */
(function () {
  'use strict';
  const A = window.APP, S = A.S, M = A.M, E = A.E, esc = A.esc;
  const fmt = A.fmtTime, fmtFull = A.fmtFull, fmtNum = A.fmtNum, hasVal = E.hasVal;
  const { rowAttr, detail, open, slicePage, filterOf, kwInput, filtSelect, PAGE } = A.ui;
  const kindName = k => E.KIND_LABEL[k] || k;
  const SRC = { cmdb: 'CMDB', log: '日志', metric: '指标', trace: 'Trace', alert: '夜莺' };
  const kindLine = (counts, label) => counts && Object.keys(counts).length ? Object.keys(counts).map(k => `${kindName(k)} ${counts[k]}`).join('、') : `无${label || ''}`;

  // ---------- 预置一轮写入：让“与上一轮比较”和同步详情在打开原型时就有内容 ----------
  A.seed = () => {
    const st = A.state; if (st.seeded) return; st.seeded = true;
    const all = A.convertAll(), composed = E.compose(all, st.settings, st.settings.workspace), c = composed.counts;
    const eb = E.batches(composed.entities.length, st.settings.batchSize).map(b => ({ kind: 'entities', index: b.index, count: b.count, ok: true }));
    const rb = E.batches(composed.relations.length, st.settings.batchSize).map(b => ({ kind: 'relations', index: b.index, count: b.count, ok: true }));
    st.runs.push({ ...A.runContext(), id: ++st.runSeq, at: S.collectedAt, seeded: true, conclusion: 'written',
      collect: E.SOURCE_ORDER.map(src => ({ src, ok: true, reason: '', dataTime: st.subs[src].dataTime })), convert: all, composed, diff: null,
      write: A.batchPlan(composed, eb, rb, A.modelCheck().text) });
    st.lastWritten = { at: S.collectedAt, entities: composed.entities, relations: composed.relations, elements: composed.elements };
  };

  // ---------- 输入页 ----------
  // 这条记录在映射配置“转换预览”里对应的原始记录：CMDB 实体是设备 id，服务是原始服务名，告警是 episode
  function previewKeyOf(src, e) {
    const kind = E.kindOfRecord(e);
    if (kind === 'service') return e['service_name_' + src] || e.service_key;
    if (src === 'cmdb' && ['application', 'resource', 'service'].includes(kind)) return String(e.cmdb_id);
    if (kind === 'alert') return e.id;
    return null;
  }
  function entityTable(ents, key, src) {
    const s = slicePage(ents, key);
    return A.table([{ label: '类型' }, { label: '实体 ID', cls: 'mono' }, { label: '名称' }, { label: '来源' }],
      s.rows.map(e => { const k = 'ent-' + e.__key; const pk = previewKeyOf(src, e);
        return `<tr ${rowAttr(k, open(k))}><td>${A.kindBadge(E.kindOfRecord(e))}</td><td class="mono">${esc(e.__entity_id__.slice(0, 12))}…</td><td>${esc(e.display_name)}</td><td>${esc(e.source)}${e.observed_sources.length > 1 ? ` <span class="muted small">（${esc(e.observed_sources.join('、'))}）</span>` : ''}</td></tr>` +
          (open(k) ? detail(4, A.recordBlock(e) + (pk !== null ? `<p>${A.btn('看这条记录怎么来的', 'goto-preview', { size: 'sm', kind: 'ghost', data: { src, key: pk } })} <span class="muted small">跳到映射配置的转换预览，看每个值取自哪里</span></p>` : '')) : ''); }),
      { empty: '没有实体' }) + (s.total > PAGE ? A.pagerKey(key, s.total, s.page, PAGE) : '');
  }
  function relationTable(rels, t, key, withEvidence) {
    const s = slicePage(rels, key);
    const byId = new Map(t.composed.entities.map(e => [e.__entity_id__, e]));
    const name = id => (byId.get(id) || {}).display_name || (id || '').slice(0, 8) + '…';
    return A.table([{ label: '起点' }, { label: '关系类型', cls: 'mono' }, { label: '终点' }].concat(withEvidence ? [{ label: '证据地址', cls: 'mono' }] : []),
      s.rows.map(r => { const k = 'rel-' + r.__key; return `<tr ${rowAttr(k, open(k))}><td>${esc(name(r.__src_entity_id__))}</td><td class="mono">${esc(r.__relation_type__)}</td><td>${esc(name(r.__dest_entity_id__))}</td>${withEvidence ? `<td class="mono ellipsis" style="max-width:300px" title="${esc(r.evidence_url || '')}">${esc(r.evidence_url || '—')}</td>` : ''}</tr>` + (open(k) ? detail(withEvidence ? 4 : 3, A.recordBlock(r)) : ''); }),
      { empty: '没有关系' }) + (s.total > PAGE ? A.pagerKey(key, s.total, s.page, PAGE) : '');
  }
  function diffBlock(d) {
    if (!d) return '<div class="empty"><div class="big">还没有写入过，没有可比对的数据</div><div>第一次写入之后，这里显示这一轮相对上一轮的新增、变化、消失</div></div>';
    const obj = r => r.__category__ === 'entity_link' ? `关系 ${esc(r.__key)}` : `${kindName(E.kindOfRecord(r))} ${esc(r.display_name || r.id)}`;
    const changed = d.changed.map(x => `<tr><td>${obj(x.record)}</td><td class="mono">${esc(x.field)}</td><td class="mono diff-del">${esc(typeof x.from === 'object' ? JSON.stringify(x.from) : (x.from === undefined ? '（无）' : x.from))}</td><td class="mono diff-add">${esc(typeof x.to === 'object' ? JSON.stringify(x.to) : x.to)}</td></tr>`).join('');
    return `<div class="three" style="margin-bottom:12px"><div class="box"><h4>新增</h4><div class="big">${d.added.length}</div><div class="small muted">这一轮有、上一轮没有</div></div><div class="box"><h4>变化</h4><div class="big">${d.changed.length}</div><div class="small muted">字段值不同的记录</div></div><div class="box"><h4>消失</h4><div class="big">${d.removed.length}</div><div class="small muted">上一轮有、这一轮没有。只报告，不做过期</div></div></div>` +
      `<div class="grid-two"><div class="card flush"><div class="card-title" style="padding:12px 16px 0"><span>变化明细</span></div><div class="table-wrap" style="max-height:360px">${A.table([{ label: '对象' }, { label: '字段', cls: 'mono' }, { label: '旧值', cls: 'mono' }, { label: '新值', cls: 'mono' }], [changed], { empty: '没有变化' })}</div></div>` +
      `<div class="card flush"><div class="card-title" style="padding:12px 16px 0"><span>新增与消失</span></div><div class="table-wrap" style="max-height:360px">${A.table([{ label: '项', cls: 'nowrap' }, { label: '对象' }], d.added.map(r => `<tr><td><span class="badge ok">新增</span></td><td>${obj(r)}</td></tr>`).concat(d.removed.map(r => `<tr><td><span class="badge err">消失</span></td><td>${obj(r)}</td></tr>`)), { empty: '没有新增，也没有消失' })}</div></div></div>`;
  }
  // ---------- 写入内容：最终写进 uModel 的数据、字段说明、生效的配置 ----------
  const KEY_DOC = [
    ['__domain__', '域', '写入参数里的 domain，这里是 aiops'],
    ['__entity_type__', '实体类型', '域加实体类型，例如 aiops.application'],
    ['__entity_id__ / id', '实体 ID', 'UUIDv5，由工作空间、环境、实体类型、业务键算出。同一个业务键在同一工作空间里永远是同一个 ID，所以重复写入是更新，不会新建'],
    ['display_name 和业务字段', '业务字段', '按映射配置从原始数据取值；取不到的写空字符串，必填字段除外'],
    ['environment', '环境', '写入参数里的 environment，参与实体 ID 的计算'],
    ['source', '来源', '提供这条记录的子系统。多个子系统都提供时 CMDB 优先，否则按 CMDB、日志、指标、Trace、夜莺取第一个'],
    ['observed_sources', '观测来源', '所有给出过这个实体候选的子系统'],
    ['__first_observed_time__ / __last_observed_time__', '观测时间', '本轮的采集时间。再次写入时 uModel 保留第一次观测时间，只更新最近观测时间'],
    ['__keep_alive_seconds__', '保活时间', '全局设置里按实体类型配置的秒数。只影响带时间范围的查询，uModel 不会删除到期记录'],
    ['__method__', '写入方式', 'Update：不存在就新建，存在就更新'],
    ['__src_entity_id__ / __dest_entity_id__', '起点 / 终点实体 ID', '关系两端的实体 ID'],
    ['__relation_type__', '关系类型', 'contains、runs_on、depends_on、calls、has_dataset、affects、belongs_to 之一；关系上的其他属性按关系类型不同'],
    ['__category__', '类别', 'entity 是实体，entity_link 是关系'],
  ];
  const jsonBlock = (id, title, list, big) => `<div><h4>${esc(title)}（${fmtNum(list.length)} 条${big ? '，下面只显示前 3 条，完整内容请下载' : ''}）</h4><pre class="record json" id="${id}">${esc(JSON.stringify(big ? list.slice(0, 3) : list, null, 2))}</pre></div>`;
  function payloadBlock(src, tr, sub) {
    const st = A.state, size = st.settings.batchSize, ents = tr.entities, rels = tr.relations, big = ents.length + rels.length > 60;
    const eb = E.batches(ents.length, size), rb = E.batches(rels.length, size);
    return `<div class="card"><div class="card-title"><span>本子系统的候选数据</span><span class="desc">按 ${fmt(tr.at)} 的试算，是整轮数据里本子系统的部分；整轮写入的数据在同步详情里下载</span></div>
      <div class="toolbar" style="background:#fff"><span class="small">实体 <b>${fmtNum(ents.length)}</b> 条 → ${eb.length} 批（每批最多 ${size} 条）→ <code class="inline">entities:write</code></span><span class="small">关系 <b>${fmtNum(rels.length)}</b> 条 → ${rb.length} 批 → <code class="inline">relations:write</code></span><span class="spacer"></span>
      ${A.btn('复制实体 JSON', 'copy-json', { size: 'sm', data: { src, kind: 'entities' }, disabled: !ents.length })}${A.btn('复制关系 JSON', 'copy-json', { size: 'sm', data: { src, kind: 'relations' }, disabled: !rels.length })}${A.btn('下载 JSON 文件', 'download-json', { size: 'sm', kind: 'primary', data: { src } })}</div>
      <div class="${rels.length ? 'grid-two' : ''}" style="padding:12px 16px 4px">${jsonBlock('json-entities', 'entities', ents, big)}${rels.length ? jsonBlock('json-relations', 'relations', rels, big) : ''}</div>
      <p class="small muted" style="margin:8px 16px 12px">记录是合成后的结果：服务、应用这类多来源实体的 source 和 observed_sources 可能包含其他子系统。</p>
      ${A.rules(A.table([{ label: '键', cls: 'mono' }, { label: '含义' }, { label: '说明' }], KEY_DOC.map(r => `<tr><td class="mono">${esc(r[0])}</td><td class="nowrap">${esc(r[1])}</td><td class="small muted">${esc(r[2])}</td></tr>`)), '查看记录里每个键的含义')}</div>
    <div class="card"><div class="card-title"><span>最终生效的配置</span><span class="desc">${A.anyDirty(sub) ? '有未保存的修改，试算按下面这份已保存的配置算' : '试算按下面两份已保存的配置算'}</span></div>
      <details class="advanced"><summary>采集配置${A.varChip('collect')}（${src === 'cmdb' ? '采集范围 ' + sub.collect.include.length + ' 台' : src === 'alert' ? '排除 ' + sub.collect.excludeRules.length + ' 个规则' : '排除 ' + sub.collect.excludeServices.length + ' 个服务'}）</summary><pre class="record json">${esc(JSON.stringify(sub.collect, null, 2))}</pre></details>
      <details class="advanced"><summary>映射配置${A.varChip('mapping')}</summary><pre class="record json">${esc(JSON.stringify(sub.mapping, null, 2))}</pre></details></div>`;
  }
  // 复制：先用剪贴板接口，不行再用隐藏文本框，还不行就选中页面上的 JSON 让用户按 ⌘C
  function copyText(text, okMsg, preId) {
    const done = () => A.toast(okMsg, 'ok');
    const legacy = () => { try { const ta = document.createElement('textarea'); ta.value = text; ta.setAttribute('readonly', ''); ta.style.position = 'fixed'; ta.style.opacity = '0'; document.body.appendChild(ta); ta.select(); const ok = document.execCommand('copy'); ta.remove(); if (ok) { done(); return; } } catch (err) { /* 落到下一步 */ }
      // 提示会触发整页重绘，所以选中 JSON 要放在重绘之后
      const pre = preId && document.getElementById(preId);
      A.toast(pre ? '浏览器不允许脚本写剪贴板：已选中 JSON，按 ⌘C 或 Ctrl+C 复制' : '复制失败，请手动选中 JSON 复制', 'warn');
      if (!pre) return;
      setTimeout(() => { const p = document.getElementById(preId); if (!p) return; const range = document.createRange(); range.selectNodeContents(p); const sel = window.getSelection(); sel.removeAllRanges(); sel.addRange(range); }, 0); };
    if (navigator.clipboard && navigator.clipboard.writeText) return navigator.clipboard.writeText(text).then(done, legacy);
    legacy(); return null;
  }
  function downloadJson(name, obj) {
    const url = URL.createObjectURL(new Blob([JSON.stringify(obj, null, 2)], { type: 'application/json' }));
    const a = document.createElement('a'); a.href = url; a.download = name; document.body.appendChild(a); a.click();
    setTimeout(() => { URL.revokeObjectURL(url); a.remove(); }, 1500);
    A.toast(`已下载 ${name}`, 'ok');
  }
  const stampName = ts => { const d = new Date(ts * 1000), p = x => String(x).padStart(2, '0'); return `${d.getFullYear()}${p(d.getMonth() + 1)}${p(d.getDate())}-${p(d.getHours())}${p(d.getMinutes())}`; };
  A.on('copy-json', el => { const tr = A.state.trial[el.dataset.src]; if (!A.can("trial") || !tr) return; const list = tr[el.dataset.kind]; copyText(JSON.stringify(list, null, 2), `已复制${el.dataset.kind === 'entities' ? '实体' : '关系'} JSON，共 ${list.length} 条`, 'json-' + el.dataset.kind); });
  A.on('download-json', el => { const src = el.dataset.src, tr = A.state.trial[src], st = A.state; if (!A.can("trial") || !tr) return;
    downloadJson(`umodel-${st.settings.workspace}-${src}-${stampName(tr.at)}.json`, { workspace: st.settings.workspace, environment: st.settings.environment, subsystem: src, generatedAt: A.fmtFull(tr.at), note: '试算结果，未写入 uModel', entities: tr.entities, relations: tr.relations }); });
  A.on('download-round', el => { const run = A.findRun(el.dataset.id), st = A.state; if (!A.can('trial') || run?.conclusion !== 'written') return;
    downloadJson(`umodel-${run.workspace}-round-${run.id}-${stampName(run.at)}.json`, { workspace: run.workspace, environment: run.environment, run_id:run.id, generatedAt: A.fmtFull(run.at), entities: run.composed.entities, relations: run.composed.relations, modelElements: run.composed.elements }); });
  A.on('show-payload', () => { A.state.ui.tab['trial-' + A.uiRoute.page] = 'payload'; A.state.ui.open = {}; A.render(); });

  A.pages._input = sys => {
    A.seed();
    const src = sys.id, sub = A.state.subs[src], st = A.state;
    const tr = st.trial[src], stale = !!tr && tr.stamp !== A.stamp();
    const canTrial = A.can('trial'), canWrite = A.can('write');
    const offline = !!st.ui.modelOffline;
    const conv = tr && tr.conv;
    const errors = tr ? tr.errors : [], hints = tr ? (conv ? conv.hints.concat(conv.warnings) : []) : [];
    const nSkipped = conv ? conv.skipped.length : 0;
    const canWriteNow = !!tr && tr.eligible && !stale && !errors.length && canWrite && !offline;
    const actions = (tr ? A.btn('查看写入内容', 'show-payload', { data: { src }, disabled: A.state.ui.tab['trial-' + src] === 'payload' }) : '') +
      A.btn('仅本源试算','single-trial',{data:{src},disabled:!canTrial}) +
      A.btn('全量试算', 'trial', { kind: tr ? '' : 'primary', data: { src }, disabled: !canTrial || !st.enabled[src], title: canTrial ? '' : '当前角色不能试算' }) +
      A.btn('同步并写入', 'write', { kind: 'primary', data: { src }, disabled: !canWriteNow, title: !canWrite ? '当前角色不能写入' : !tr ? '先试算' : stale ? '试算结果已过期，重新试算后才能写入' : errors.length ? '试算有错误，不能写入' : offline ? '读不到线上模型，不能写入' : '' });
    const configAt = Math.max(sub.savedAt.collect || 0, sub.savedAt.mapping || 0);
    const meta = [A.target(), `数据时间 <b>${fmt(sub.dataTime)}</b>`, `配置 <b>${fmt(configAt)}</b>`, `上次写入 ${st.lastWritten ? fmt(st.lastWritten.at) : '还没有'}`];
    let verdict = A.alertBox('info', '还没有试算', '<p class="small">点“试算”会按已保存的配置对原始数据走一遍转换和合成，不写入 uModel。试算通过后才能写入。</p>');
    if (tr && stale) verdict = A.alertBox('warn', '试算结果已过期', `<p class="small">这是 ${fmt(tr.at)} 的试算结果。之后的配置或数据有变化，请重新试算后再写入。</p>`);
    else if (tr && errors.length) verdict = `<div class="verdict bad"><span class="label">不能写入</span><span class="items"><span>错误 <b>${errors.length}</b></span><span>实体 <b>${tr.entities.length}</b></span><span>关系 <b>${tr.relations.length}</b></span><span>跳过 <b>${nSkipped}</b></span><span>提示 <b>${hints.length}</b></span></span></div>`;
    else if (tr && !tr.eligible) verdict=A.alertBox('info',tr.staleSource?'旧快照试算':tr.full?'离线试算':'局部试算','仅供检查，采集失败时先重新采集，在线完成全部启用来源试算后才能确认。');
    else if (tr) verdict = `<div class="verdict ok"><span class="label">可以写入</span><span class="items"><span>实体 <b>${tr.entities.length}</b> 个</span><span>关系 <b>${tr.relations.length}</b> 条</span><span>跳过 <b>${nSkipped}</b> 条</span><span>提示 <b>${hints.length}</b> 条</span><span class="muted">试算于 ${fmt(tr.at)}</span></span></div>`;
    const dirty = A.anyDirty(sub) ? A.alertBox('warn', '有未保存的配置修改', '<p class="small">试算按已保存的配置算。回到整理页面保存后，再重新试算。</p>') : '';
    const gate = (!sub.savedAt.collect || !sub.savedAt.mapping) ? A.alertBox('warn', '配置尚未全部保存', `<p class="small">${A.btn('去采集配置', 'go', { size: 'sm', data: { to: `#/${src}/collect` } })}${A.btn('去映射配置', 'go', { size: 'sm', data: { to: `#/${src}/mapping` } })}</p>`) : '';
    let body = '';
    if (tr) {
      const tabs = [{ id: 'entities', label: '实体', n: tr.entities.length }, { id: 'relations', label: '关系', n: tr.relations.length }, { id: 'skipped', label: '跳过的关系', n: nSkipped }, { id: 'hints', label: '提示与错误', n: errors.length + hints.length }, { id: 'payload', label: '写入内容' }];
      if (tr.diff) tabs.push({ id: 'diff', label: '与上次完整基线比较', n: tr.diff ? tr.diff.added.length + tr.diff.changed.length + tr.diff.removed.length : 0, tone: tr.diff && (tr.diff.added.length + tr.diff.changed.length + tr.diff.removed.length) ? 'warn' : '' });
      const tabId = st.ui.tab['trial-' + src] || 'entities', tab = tabs.find(t => t.id === tabId) || tabs[0];
      const content = {
        entities: () => entityTable(tr.entities, 'trial-ents', src),
        payload: () => payloadBlock(src, tr, sub),
        relations: () => relationTable(tr.relations, tr, 'trial-rels', true),
        skipped: () => A.table([{ label: '关系 id', cls: 'mono' }, { label: '类型' }, { label: '起点' }, { label: '终点' }, { label: '原因' }, { label: '说明' }],
          (conv ? conv.skipped : []).map(x => `<tr><td class="mono">${x.id}</td><td>${esc(x.typeName || x.type)}</td><td>${esc(x.srcName)} <span class="muted small">#${x.src}</span></td><td>${esc(x.dstName)} <span class="muted small">#${x.dst}</span></td><td>${esc(x.reason)}</td><td class="muted small">${esc(x.detail)}</td></tr>`),
          { empty: '没有跳过的关系' }),
        hints: () => A.hintList(errors.map(h => Object.assign({}, h, { level: 'error' })).concat(hints)),
        diff: () => diffBlock(tr.diff),
      }[tab.id]();
      body = `<div class="card flush">${A.tabs(tabs, tab.id, 'trial-tab', { sub: true })}<div style="padding:0 0 4px">${content}</div></div>`;
    }
    return A.pageHead(`${esc(sys.title)} · 输入`, meta, actions) + gate + dirty + verdict + body +
      (offline && tr && !stale ? A.alertBox('warn', '无法读取模型', '<p class="small">写入前要核对线上模型，现在读不到，不能写入。</p>') : '');
  };
  A.on('trial-tab', el => { A.state.ui.tab['trial-' + A.uiRoute.page] = el.dataset.tab; A.state.ui.open = {}; A.render(); });
  A.on('single-trial',el=>{if (!A.can('trial')) return; A.trialFor(el.dataset.src,true); A.render();});
  A.on('trial', el => { if (!A.can('trial')) return; A.seed(); A.trialFor(el.dataset.src); A.render(); });
  A.on('write', el => {
    // 五个子系统的输入页各有一个按钮，做的都是同一件事：运行一轮完整同步，写的是全部子系统合成后的数据，不只是本子系统
    const src = el.dataset.src, tr = A.state.trial[src], st = A.state, sys = A.sys(src);
    if (!tr?.eligible || tr.errors.length || tr.stamp !== A.stamp() || st.ui.modelOffline || !A.can('write')) return;
    const n = tr.entities.length, m = tr.relations.length, enabled = A.enabledSources().map(s => A.sys(s).title).join('、');
    const ws = st.settings.workspaces.find(w => w.id === st.settings.workspace) || {};
    const els = (tr.conv && tr.conv.elements && tr.conv.elements.length) || 0;
    A.modal({ title: '同步并写入', body: `<ol>
      <li>这一步运行一轮完整同步：重新采集全部启用的子系统（${esc(enabled)}），全部成功后转换、合成，分批写入 <b>${esc(st.settings.workspace)}</b>${ws.formal ? ' <span class="badge warn">正式</span>' : ''}。任何一个启用的子系统采集失败，这一轮就不写入。</li>
      <li>本页试算的实体 <b>${n}</b> 个、关系 <b>${m}</b> 条${els ? `、模型元素 <b>${els}</b> 个` : ''}只是 ${esc(sys.title)} 这一部分，不是整轮写入的数量。整轮写入的是全部子系统合成后的数据，数量在同步详情里，以实际写入为准。</li>
      ${els ? '<li>本轮会重新提交模型元素，uModel 原地替换线上的同名元素。</li>' : ''}
      <li>同步进行中不能再次触发。确认后跳转到本轮的同步详情。</li></ol>`,
      actions: [{ label: '取消', action: 'modal-close' }, { label: '确认写入', action: 'write-confirm', kind: 'primary', primary: true }] });
  });
  A.on('write-confirm', () => {
    const tr = A.state.trial[A.uiRoute.page];
    if (!tr?.eligible || tr.stamp !== A.stamp() || tr.errors.length) return A.toast('请重新试算','err');
    A.state.pendingTrial = tr; A.closeModal(); A.runSync(); });

  // ---------- 同步页：列表与详情 ----------
  function conclusionBadge(run) { return run.conclusion === 'written' ? '<span class="badge ok">已写入</span>' : A.badge(A.verdict(run),"err"); }
  A.pages.sync = r => {
    A.seed();
    const st = A.state, busy = st.ui.busy && st.ui.busy.kind === 'sync';
    if (r.view) return syncDetail(r.view);
    const f = filterOf('sync'), flt = f.c || '';
    const list = st.runs.filter(run => !flt || run.conclusion === flt);
    const rows = list.map(run => `<tr ${rowAttr('run-' + run.id, open('run-' + run.id))}><td class="mono">${run.id}</td><td>${fmtFull(run.at)}</td><td>${conclusionBadge(run)}${run.reason ? `<div class="small muted">${esc(run.reason)}</div>` : ''}</td>
      <td>${run.collect.map(c => `<span title="${esc(A.sys(c.src).title)}：${esc(c.ok ? '成功' : c.reason)}">${A.badge(A.sys(c.src).title, c.ok ? 'ok' : 'err')}</span>`).join(' ')}</td>
      <td class="num">${run.conclusion === 'written' ? `${fmtNum(run.composed.counts.entities && Object.values(run.composed.counts.entities).reduce((a, b) => a + b, 0))} / ${fmtNum(Object.values(run.composed.counts.relations).reduce((a, b) => a + b, 0))}` : '—'}</td>
      <td>${A.btn('详情', 'go', { size: 'sm', data: { to: `#/sync/${run.id}` } })}</td></tr>`);
    const schedule = !st.settings.scheduleEnabled ? "调度暂停" : `调度：每 ${st.settings.intervalSeconds} 秒一轮`;
    return A.pageHead('同步', [schedule, busy ? '<span class="badge warn">一轮同步进行中</span>' : `共 ${st.runs.length} 轮`], A.btn('立即同步', 'sync-now', { kind: 'primary', disabled: busy || st.ui.modelOffline || !A.enabledSources().length || !A.can('write'), title: A.can('write') ? '' : '当前角色不能手动同步' })) +
      `<div class="card flush"><div class="toolbar"><span class="muted small">列表默认显示最近 100 轮</span><span class="spacer"></span><span class="muted small">结论</span>${filtSelect('sync', 'c', flt, [{ v: '', label: '全部' }, { v: 'written', label: '已写入' }, { v: 'not-written', label: '未写入' },{v:'partial',label:'部分写入'},{v:'unknown',label:'结果未知'}])}</div>` +
      (rows.length ? `<div class="table-wrap">${A.table([{ label: '轮次', cls: 'mono' }, { label: '时间' }, { label: '结论' }, { label: '采集' }, { label: '实体 / 关系', cls: 'num' }, { label: '' }], [rows])}</div>` : `<div class="empty"><div class="big">还没有同步过</div><div>点“立即同步”运行一轮：先采集全部启用的子系统，全部成功后转换、合成、写入。</div></div>`) + `</div>`;
  };
  A.on('sync-now', () => {
    const st = A.state;
    A.modal({ title: '立即同步', body: `<p>运行一轮完整同步：先采集全部启用的子系统（${esc(A.enabledSources().map(s => A.sys(s).title).join('、'))}），全部成功后转换、合成、写入到 <b>${esc(st.settings.workspace)}</b>。任何一个启用的子系统采集失败，这一轮不写入。</p>`,
      actions: [{ label: '取消', action: 'modal-close' }, { label: '开始', action: 'sync-confirm', kind: 'primary', primary: true }] });
  });
  A.on('sync-confirm', () => { A.closeModal(); A.runSync(); });
  function syncDetail(id) {
    const run = A.findRun(id);
    if (!run) return A.pageHead('同步', ['没有这一轮'], '') + `<div class="empty"><div class="big">找不到第 ${esc(id)} 轮</div><div>${A.btn('回同步列表', 'go', { data: { to: '#/sync' } })}</div></div>`;
    const written = run.conclusion === 'written';
    const collectRows = run.collect.map(c => `<tr><td>${A.badge(A.sys(c.src).title, c.ok ? 'ok' : 'err')}</td><td>${c.ok ? `成功，数据时间 ${fmt(c.dataTime)}` : esc(c.reason)}</td></tr>`).join('');
    const sec = (title, desc, inner, cls) => `<div class="card ${cls || ''}"><div class="card-title"><span>${title}</span><span class="desc">${desc}</span></div>${inner}</div>`;
    let convert = '<p class="muted small">有子系统采集失败，本轮没有执行转换。</p>', compose = '<p class="muted small">本轮没有执行合成。</p>', write = '<p class="muted small">本轮没有写入。</p>';
    if (run.convert) {
      convert = A.table([{ label: '子系统' }, { label: '实体', cls: 'nowrap' }, { label: '关系', cls: 'nowrap' }, { label: '跳过', cls: 'num' }, { label: '提示 / 警告 / 错误', cls: 'nowrap' }],
        Object.keys(run.convert).map(src => { const c = run.convert[src]; const k = 'cv-' + src;
          return `<tr ${rowAttr(k, open(k))}><td>${A.badge(SRC[src], 'plain')}</td><td>${kindLine(c.summary.byKind)}</td><td>${kindLine(c.summary.relations)}</td><td class="num">${c.skipped.length}</td><td>${c.hints.length} / ${c.warnings.length} / ${A.badge(String(c.errors.length), c.errors.length ? 'err' : 'ok')}</td></tr>` +
            (open(k) ? detail(5, `<div class="grid-two"><div><h4>提示与警告</h4>${A.hintList(c.hints.concat(c.warnings, c.errors))}</div><div><h4>转换出的实体（${c.entities.length}）</h4><div class="table-wrap" style="max-height:300px">${A.table([{ label: '类型' }, { label: '业务键', cls: 'mono' }, { label: '名称' }], c.entities.slice(0, 200).map(e => `<tr><td>${A.kindBadge(e.kind)}</td><td class="mono">${esc(e.key)}</td><td>${esc(e.fields.display_name || '')}</td></tr>`))}</div></div></div>`) : ''); }));
    }
    if (run.composed) {
      const c = run.composed.counts;
      compose = `<div class="stats" style="border:none;margin:0 0 12px;box-shadow:none;padding-left:0"><span class="stat">实体 <b>${Object.values(c.entities).reduce((a, b) => a + b, 0)}</b> ${esc(kindLine(c.entities))}</span><span class="stat">关系 <b>${Object.values(c.relations).reduce((a, b) => a + b, 0)}</b> ${esc(kindLine(c.relations))}</span><span class="stat">模型元素 <b>${run.composed.elements.length}</b></span><span class="stat">多来源服务 <b>${c.servicesMultiSource}</b></span><span class="stat">悬空关系 <b>${run.composed.dangling.length}</b></span></div>` +
        (run.composed.elements.length ? `<h4>提交的模型元素</h4>${A.table([{ label: '元素', cls: 'mono' }, { label: '指标数', cls: 'num' }], run.composed.elements.map(el => `<tr><td class="mono">${esc(el.name)}</td><td class="num">${el.metrics.length}</td></tr>`))}` : '') +
        `<p class="small muted">悬空关系（端点不在本轮实体里）已丢弃：${run.composed.dangling.length} 条。</p>`;
      if (run.write?.batches) write = A.batchPanel(run);
      else if (run.write) write = esc(run.write.modelCheck || run.reason);
    }
    return A.pageHead(`同步 <span class="crumb">· 第 ${run.id} 轮</span>`, [fmtFull(run.at),esc(run.workspace),esc(run.environment),esc(run.model),"修订 "+run.revision], A.btn('回列表', 'go', { data: { to: '#/sync' } })) +
      sec('本轮结论', '', `<div class="verdict ${written ? 'ok' : 'bad'}" style="margin-bottom:0"><span class="label">${A.verdict(run)}</span><span class="items"><span>${written ? `写入目标 ${esc(run.workspace)}` : esc(run.reason || '')}</span></span></div>`) +
      sec('采集', '启用的子系统全部成功后才进入下一步', `<div class="table-wrap" style="max-height:none">${A.table([{ label: '子系统' }, { label: '结果' }], [collectRows])}</div>`) +
      sec('转换', '按已保存的配置把原始数据转成候选', convert) + sec('合成', '多来源的候选按业务键合成一条记录', compose) + sec('写入', `模型、实体、关系，每批最多 ${run.batchSize} 条`, write) +
      (run.trialDiff ? sec('与引用试算比较','',diffBlock(run.trialDiff)) : '') + (run.diff ? sec('与上次完整基线比较', '', diffBlock(run.diff)) : '');
  }

  // ---------- 设置页：六个页签 ----------
  // 只有平台管理员能改：其余角色控件全部置灰
  const canSet = () => A.can('settings');
  const sInput = (value, bind, opt) => { opt = opt || {}; return A.input(value, 'settings-change', { bind, data: { part: 'settings' }, type: opt.type, placeholder: opt.placeholder, mono: opt.mono, min: opt.min, max: opt.max, id: opt.id, small: opt.small, disabled: opt.disabled === undefined ? !canSet() : opt.disabled }); };
  const sSelect = (value, bind, options) => A.select(options, value, 'settings-change', { data: { part: 'settings', bind }, disabled: !canSet() });
  const sSwitch = (checked, bind, label) => A.switch(checked, 'settings-change', { data: { part: 'settings', bind }, label, disabled: !canSet() });
  const sField = (label, control, varName, hint) => A.field(label, control, { var: varName, hint });
  const setBtn = (label, action, opt) => A.btn(label, action, Object.assign({ disabled: !canSet() }, opt || {}));
  // 向导按文档对模型设计者开放（global-settings.md 3.8）
  const canWizard = () => canSet() || A.can('cfg');
  A.on('settings-change', () => A.render());
  function cmdbApps() { const sub = A.state.subs.cmdb; return S.cmdb.devices.filter(d => (E.classify(d, sub.mapping).kind) === 'application'); }
  // CMDB 归为服务且取得到服务名的设备，它们的业务键（归一后的服务名）
  function cmdbServiceKeys() { const sub = A.state.subs.cmdb, inc = new Set(sub.collect.include), st = A.state.settings; const out = new Set(); for (const d of S.cmdb.devices) if (inc.has(d.id) && E.classify(d, sub.mapping).kind === 'service') { const k = E.cmdbServiceKey(S, sub, st, d); if (k) out.add(k.key); } return out; }
  const SETTINGS = {};
  SETTINGS.workspace = () => {
    const st = A.state.settings;
    const wsRows = st.workspaces.map((w, i) => `<tr><td class="mono">${esc(w.id)}</td><td>${esc(w.name)}</td><td>${w.formal ? '<span class="badge warn">正式</span>' : '<span class="badge plain">测试</span>'}</td><td>${esc(w.note || '—')}</td>
      <td>${sSwitch(!!w.formal, `workspaces.${i}.formal`, '标为正式')}${w.id === st.workspace ? ' <span class="badge info">当前写入目标</span>' : ` ${A.btn('设为写入目标', 'pick-workspace', { size: 'xs', data: { id: w.id } })}`}</td></tr>`).join('');
    return `<div class="grid-two"><div class="card"><h2>uModel 连接</h2><div class="form-grid">${sField('uModel 地址', sInput(st.umodelUrl, 'umodelUrl',{disabled:true}), 'umodel_url')}${sField('认证方式', sSelect(st.umodelAuth, 'umodelAuth', [{ v: 'none', label: '无' }, { v:'token',label:'Token' }]), 'umodel_auth')}${sField('Token', sInput('', 'umodelToken', { type: 'password', placeholder: st.umodelToken ? '已设置（不回显）' : '' }), 'umodel_token', '保存后不回显')}</div>
      <div class="inline">${A.btn('检查连接', 'check-umodel', { disabled: !canSet() })}${setBtn('保存设置', 'save-settings', { kind: 'primary' })}</div><div id="umodel-check"></div></div>
      <div class="card nowrap-cells"><h2>写入目标 <span class="desc">当前 ${esc(st.workspace)}</span></h2><div class="table-wrap" style="max-height:260px">${A.table([{ label: '工作空间', cls: 'mono' }, { label: '名称' }, { label: '类型' }, { label: '说明' }, { label: '操作', cls: 'nowrap' }], [wsRows])}</div>
      <h4>新建工作空间</h4><div class="inline">${A.input('', 'noop', { id: 'new-ws-id', placeholder: 'id，如 ymall-dev', instant: true, mono: true, disabled: !canSet() })}${A.input('', 'noop', { id: 'new-ws-name', placeholder: '名称', instant: true, disabled: !canSet() })}${setBtn('创建', 'new-workspace', { size: 'sm' })}</div><p class="small muted">新建后请先在“模型”页签复制或导入模型，再切换写入目标。切换到正式工作空间要输入工作空间名确认。</p></div></div>
      <div class="card"><h2>写入参数</h2><div class="form-grid">${sField('domain', sInput(st.domain, 'domain', { disabled:true, mono:true }), 'domain', '写入第一批数据后不能再改：它出现在每条记录的实体类型里')}${sField('environment', sInput(st.environment, 'environment', { disabled:true, mono:true }), 'environment', '参与实体 ID 的计算，写入第一批数据后不能再改')}${sField('每批条数', sInput(st.batchSize, 'batchSize', { type: 'number', min: 1, max: 1000 }), 'batch_size', '先实体后关系，每批这么多条')}
      ${sField('请求超时（秒）', sInput(st.timeoutSeconds, 'timeoutSeconds', { type: 'number', min: 1 }), 'timeout_seconds')}${sField('重试次数', sInput(st.retries, 'retries', { type: 'number', min: 0, max: 10 }), 'retries')}</div>
      <div class="inline" style="margin-top:8px">${setBtn('保存设置', 'save-settings', { kind: 'primary' })}</div></div>`;
  };
  A.on('pick-workspace', el => { const sel = document.querySelector('.topbar select'); if (sel) { sel.value = el.dataset.id; sel.dispatchEvent(new Event('change', { bubbles: true })); } });
  A.on('new-workspace', () => { const id = (document.getElementById('new-ws-id').value || '').trim(), name = (document.getElementById('new-ws-name').value || '').trim(); if (!/^[a-z0-9][a-z0-9-]*$/.test(id)) { A.toast('工作空间 id 只能用小写字母、数字和连字符', 'err'); return; } if (A.state.settings.workspaces.some(w => w.id === id)) { A.toast(`工作空间 ${id} 已存在`, 'err'); return; } A.state.settings.workspaces.push({ id, name: name || id, formal: false, state: 'active', note: '' }); A.render(); A.toast(`已创建工作空间 ${id}`, 'ok'); });
  // 检查连接：先显示“正在连接”，稍后给出结果
  A.on('check-umodel', () => {
    const box = () => document.getElementById('umodel-check');
    if (box()) box().innerHTML = A.alertBox('info', '', '<p class="small">正在连接 uModel…</p>');
    setTimeout(() => { if (box()) box().innerHTML = A.alertBox('success', '连接成功', `<p class="small">读到 ${A.state.settings.workspaces.length} 个工作空间：${esc(A.state.settings.workspaces.map(w => w.id).join('、'))}。模型读取时间 ${esc(M.modelReadAt)}。</p>`); }, 700);
  });
  A.on('save-settings', () => { if (!canSet()) { A.toast('当前角色不能修改全局设置', 'err'); return; } if (!(A.state.settings.intervalSeconds >= 60) || !(A.state.settings.batchSize > 0)) return A.toast('间隔至少 60 秒，批大小必须为正','err');
    if (A.state.ui.modelOffline && ['compose','schedule'].includes(A.uiRoute.view)) return A.toast('模型离线，不能保存','err');
    A.state.settingsBefore=null; A.captureVersion(null,'composition'); A.render(); A.toast('设置已保存', 'ok'); });

  SETTINGS.schedule = () => {
    const st = A.state.settings, en = A.state.enabled;
    const rows = M.subsystems.map(sys => { const sub = A.state.subs[sys.id]; return `<tr><td>${esc(sys.name)}</td><td>${A.switch(!!en[sys.id], 'toggle-enabled', { data: { id: sys.id }, label: en[sys.id] ? '已启用' : '未启用', disabled: !canSet() })}</td>
      <td>${sub.status === 'unconfigured' ? '<span class="badge err">未配置</span>' : `<span class="badge ok">已配置</span> <span class="muted small">凭据${sub.connection.hasCredentials ? '已设置' : '未设置'}</span>`}</td>
      <td>${sub.status !== 'collected' && !sub.collectError ? '<span class="muted">还没有采集过</span>' : sub.collectError ? `<span class="badge err">失败</span> <span class="small">${esc(sub.collectError)}</span>` : `<span class="badge ok">成功</span> <span class="small">${fmt(sub.dataTime)}，用时 ${A.fmtSec(sub.collectSeconds)}</span>`}</td></tr>`; }).join('');
    return `<div class="card"><h2>子系统 <span class="desc">一轮同步只采集启用的子系统；启用的必须全部采集成功才合成和写入</span></h2><div class="table-wrap" style="max-height:none">${A.table([{ label: '子系统' }, { label: '启用' }, { label: '连接' }, { label: '最近一次采集' }], [rows])}</div>
      <p class="small muted">停用一个子系统后它不再被采集，也不再产生候选；它以前写入的实体和关系留在 uModel 里，在同步结果里报告为“消失的记录”。</p></div>
      <div class="card"><h2>同步调度</h2>${sSwitch(!!st.scheduleEnabled,'scheduleEnabled','启用定时同步（仅模拟状态）')}<div class="form-grid">${sField('同步间隔（秒）', sInput(st.intervalSeconds, 'intervalSeconds', { type: 'number', min: 60 }), 'interval_seconds', '五个子系统共用，最小 60 秒')}${sField('整轮失败后的自动重试次数', sInput(st.retryCount, 'retryCount', { type: 'number', min: 0, max: 10 }), 'retry_count', '默认 0：单个请求失败时 HTTP 层已经重试过')}${sField('重试间隔（秒）', sInput(st.retryDelaySeconds, 'retryDelaySeconds', { type: 'number', min: 1 }), 'retry_delay_seconds')}</div>
      <div class="inline" style="margin-top:8px">${setBtn('保存设置', 'save-settings', { kind: 'primary' })}</div><p class="small muted">一轮同步还没结束时，下一个时间点直接跳过，不并行运行；同步进行中不能手动触发。</p></div>`;
  };
  A.on('toggle-enabled', el => { if(!A.can('settings')) return; A.stageSettings(); A.state.enabled[el.dataset.id] = el.checked; A.render(); });

  SETTINGS.compose = () => {
    const st = A.state.settings, cr = st.composeRules, svcKeys = cr.serviceKeys || [], apps = cmdbApps();
    const inc = new Set(A.state.subs.cmdb.collect.include);
    const appOk = inc.has(Number(cr.applicationCmdbId));
    const svcFields = cr.fields && cr.fields.service ? cr.fields.service : {};
    const ruleText = r => !r ? '由提供方候选填充' : r.mode === 'key' ? '业务键' : r.mode === 'perSource' ? '各来源各写一个字段' : r.mode === 'derived' ? `派生：${r.derived === 'identityStatus' ? '名单判定' : r.derived}` : r.mode === 'source' && r.source ? `只取 ${r.source}${r.fallback ? '，缺省用业务键' : ''}` : '由提供方候选填充';
    const fieldRows = M.mappableFields('service').map(f => { const r = svcFields[f.name] || svcFields['*']; return `<tr><td class="mono">${esc(f.name)}</td><td>${esc(f.label)}</td><td class="small">${ruleText(r)}</td></tr>`; }).join('');
    const provRows = Object.entries(cr.providers || {}).map(([k, list]) => `<tr><td>${A.kindBadge(k)} <span class="mono small">${k}</span></td><td class="small">${list.map(x => esc(A.sys(x) ? A.sys(x).title : x)).join(' → ')} ${list.length>1 ? A.btn('调整顺序','rotate-provider',{data:{kind:k},size:'sm',disabled:!canSet()||A.state.ui.modelOffline}):''}</td></tr>`).join('');
    const drRows = (cr.derivedRelations || []).map(r => `<tr><td class="mono">${esc(r.type)}</td><td class="small">${A.kindBadge(r.src.entityType)} ${esc(r.src.entityType)}（业务键 ${esc(r.src.keyTemplate || '')}）→ 本实体</td><td class="small muted">${r.when && r.when.keyIn === 'serviceKeys' ? '服务的业务键在名单里' : ''}${r.when && r.when.needs === 'applicationCmdbId' ? '，并且配置了应用设备' : ''}</td></tr>`).join('');
    const rows = [];
    const add = (src, name, note) => { const key = A.identity.key(name), ali = cr.aliases[name]; rows.push({ src, name, key, ali, st: E.identityStatus(key, cmdbServiceKeys().has(key), st), note }); };
    for (const [n] of S.log.buckets24h) add('日志', n, '');
    for (const [n] of A.metric.services()) add('指标', n, '');
    for (const n of S.trace.services) add('Trace', n, A.state.subs.trace.collect.excludeServices.includes(n) ? '已排除' : '');
    const alertNames = E.unique(S.alert.tagCombos.map(c => c[1].service).filter(Boolean)); for (const n of alertNames) add('夜莺', n, '取自事件标签 service');
    const keyRows = rows.map(x => `<tr><td>${esc(x.src)}</td><td class="mono">${esc(x.name)}</td><td class="mono">${esc(x.key)}${x.ali ? ' <span class="muted small">（别名）</span>' : ''}</td><td>${A.identityBadge(x.st)}</td><td class="small muted">${esc(x.note)}</td></tr>`).join('');
    const found = new Set(rows.map(x => x.key));
    const ka = label => `<tr><td>${A.kindBadge(label)} <span class="mono small">${label}</span></td><td>${sInput(cr.keepAlive[label], 'composeRules.keepAlive.' + label, { type: 'number', min: 60, small: true })}</td></tr>`;
    const kaRel = key => `<tr><td class="mono">${key}</td><td>${sInput(cr.keepAlive[key] !== undefined ? cr.keepAlive[key] : '', 'composeRules.keepAlive.' + key, { type: 'number', min: 60, small: true })}</td></tr>`;
    return `<div class="card"><h2>提供方优先级 <span class="desc">每个实体类型由哪些子系统提供、谁优先；source 取第一个给出完整候选的</span></h2>
      <div class="table-wrap">${A.table([{ label: '实体类型（从模型读）' }, { label: '提供方，按优先级' }], [provRows])}</div></div>
      <div class="card"><h2>字段归属 <span class="desc">以服务为例；其余实体类型的字段由唯一提供方填充</span></h2>
      <div class="table-wrap">${A.table([{ label: '字段', cls: 'mono' }, { label: '显示名' }, { label: '归属规则' }], [fieldRows])}</div></div>
      <div class="card"><h2>派生关系规则 <span class="desc">按服务名单推导的关系</span></h2>
      <div class="table-wrap">${A.table([{ label: '关系类型', cls: 'mono' }, { label: '产生规则' }, { label: '条件' }], drRows.length ? [drRows] : [])}</div></div>
      <div class="card"><div class="form-grid">${sField('应用设备', sSelect(cr.applicationCmdbId, 'composeRules.applicationCmdbId', apps.map(d => ({ v: String(d.id), label: `${d.id} ${d.name}` }))), 'application_cmdb_id', appOk ? '在 CMDB 采集范围内。日志、指标、Trace、夜莺发现名单内的服务时，产生“应用包含服务”关系' : '<span class="badge warn">该设备不在 CMDB 采集范围内：应用实体不会产生，相关的关系会被跳过</span>')}</div>
      <h4>服务名单<span class="count"> ${svcKeys.length} 个</span></h4><div class="chips">${svcKeys.map((k, i) => `<span class="chip"><span class="mono">${esc(k)}</span><span class="x" data-action="key-del" data-i="${i}" title="移除">×</span></span>`).join('')}</div>
      <div class="inline" style="margin-top:8px">${A.input('', 'noop', { id: 'key-add', placeholder: '服务名', mono: true, instant: true, disabled: !canSet() })}${setBtn('添加', 'key-add', { size: 'sm' })}</div>
      <div id="key-warn">${E.unique(svcKeys).length !== svcKeys.length ? '<span class="badge err">名单里有重复项</span>' : ''}</div>
      <h4>别名<span class="count"> ${Object.keys(cr.aliases || {}).length} 条</span></h4><div class="inline-fields">${Object.entries(cr.aliases || {}).map(([a, b]) => `<div class="kv-row">${A.input(a, 'noop', { instant: true, mono: true, placeholder: '别名', id: 'al-' + a, disabled: !canSet() })}${A.input(b, 'noop', { instant: true, mono: true, placeholder: '归一后的名字', disabled: !canSet() })}${setBtn('×', 'alias-del', { size: 'sm', kind: 'ghost', data: { a } })}</div>`).join('')}
      <div class="kv-row">${A.input('', 'noop', { id: 'alias-a', placeholder: '别名，如 xxl-job-admin', mono: true, instant: true, disabled: !canSet() })}${A.input('', 'noop', { id: 'alias-b', placeholder: '归一后的名字，如 yshop-xxljob', mono: true, instant: true, disabled: !canSet() })}${setBtn('+', 'alias-add', { size: 'sm', kind: 'ghost' })}</div></div>
      <p class="small muted">每项首尾的空格会被去掉，区分大小写。别名的右边不能同时又是另一个别名。</p></div>
      <div class="card flush"><div class="card-title" style="padding:12px 16px 0"><span>身份预览</span><span class="desc">各子系统发现的服务名，归一后是哪个名字、身份状态是什么</span></div>
      <div class="table-wrap">${A.table([{ label: '子系统' }, { label: '发现的服务名', cls: 'mono' }, { label: '归一后', cls: 'mono' }, { label: '身份状态' }, { label: '备注' }], [keyRows])}</div>
      <div style="padding:12px 16px"><h4>名单里没有被任何子系统发现的服务</h4><div>${svcKeys.filter(k => !found.has(k)).map(k => `<span class="tag">${esc(k)}</span>`).join('') || '<span class="muted">无</span>'}</div></div></div>
      <div class="grid-two"><div class="card"><h2>保活时间 · 实体 <span class="desc">按实体类型，未列出的用默认值</span></h2>${A.table([{ label: '实体类型' }, { label: '保活时间（秒）', cls: 'nowrap' }], [['application', 86400], ['service', 86400], ['resource', 86400], ['dataset', 86400], ['alert', 604800]].filter(([k]) => M.entitySets[k] || k === 'application').map(([k]) => M.entitySets[k] ? ka(k) : '').filter(Boolean))}</div>
      <div class="card"><h2>保活时间 · 关系 <span class="desc">按关系类型</span></h2>${A.table([{ label: '关系类型', cls: 'mono' }, { label: '保活时间（秒）', cls: 'nowrap' }], ['contains', 'runs_on', 'depends_on', 'calls', 'has_dataset', 'belongs_to', 'affects'].map(kaRel))}</div></div>
      <div class="inline" style="margin:8px 0">${setBtn('保存设置', 'save-settings', { kind: 'primary' })}</div><p class="small muted">保活时间只影响带时间范围的查询：最近观测时间加保活时间早于查询起点的记录不返回。uModel 不会自动删除保活到期的记录。</p>`;
  };

  // ---------- 模型页签：元素表、体检、变更检测、导入导出、向导 ----------
  const modelCount = () => { const m = M.activeModel; return Object.keys(m.entitySets).length + m.relations.length + (m.observeSets || []).length; };
  // 导出的模型文件：实体集、关系元素、观测数据集
  const modelFile = () => ({ model: M.activeModelId, workspace: A.state.settings.workspace, entitySets: M.activeModel.entitySets, relations: M.activeModel.relations, observeSets: M.activeModel.observeSets || [] });
  SETTINGS.model = () => {
    const st = A.state, mdl = M.activeModel, sets = Object.entries(mdl.entitySets), rels = mdl.relations, obs = mdl.observeSets || [];
    const audit = A.modelAudit();
    const tone = { error: 'err', warning: 'warn', hint: '' };
    const auditRows = audit.items.map(x => `<tr><td>${A.badge(x.level === 'error' ? '错误' : x.level === 'warning' ? '警告' : '提示', tone[x.level] || '')}</td><td class="mono small">${esc(x.type)}</td><td>${esc(x.object || '')}</td><td class="small">${esc(x.text)}</td></tr>`).join('');
    const changes = st.ui.modelChanges;
    const changeRows = changes ? ['added', 'removed', 'changed'].flatMap(kind => changes[kind].map(x => `<tr><td><span class="badge ${kind === 'added' ? 'ok' : kind === 'removed' ? 'err' : 'warn'}">${kind === 'added' ? '新增' : kind === 'removed' ? '删除' : '修改'}</span></td><td class="mono small">${esc(x.name)}</td><td class="small muted">${esc(x.note || '')}</td></tr>`)) : [];
    // 上次读取的副本：打开这个页签时记下，之后每次读取都和它比较
    if (!st.ui.modelSnapshot) st.ui.modelSnapshot = elementSnapshot();
    return `<div class="card"><h2>当前模型 <span class="desc">${esc(mdl.title)} · 模型元素 ${modelCount()} 个 · 上次读取 ${esc(M.modelReadAt)}</span></h2>
      ${A.demo && M.activeModelId !== 'aiops' ? `<p class="small muted">演示模型：把资源拆成虚拟机、K8s 集群、数据库服务器，加业务线；映射配置已换成它的映射。</p>` : ''}
      <div class="grid-two"><div><h4>实体集（${sets.length}）</h4><div class="table-wrap" style="max-height:260px">${A.table([{ label: '元素', cls: 'mono' }, { label: '名称' }, { label: '字段数', cls: 'num' }], sets.map(([k, es]) => `<tr><td class="mono">${esc(es.name)}</td><td>${esc(es.label)}</td><td class="num">${es.fields.length + 5}</td></tr>`))}</div></div>
      <div><h4>关系元素（${rels.length}）与观测数据集（${obs.length}）</h4><div class="table-wrap" style="max-height:260px">${A.table([{ label: '元素', cls: 'mono' }, { label: '端点或种类' }], rels.map(r => `<tr><td class="mono">${esc(r.name)}</td><td class="small">${esc(r.src)} → ${esc(r.dst)}，${esc(r.type)}</td></tr>`).concat(obs.map(o => `<tr><td class="mono">${esc(o.name)}</td><td class="small">${esc(o.kind)}</td></tr>`)))}</div></div></div>
      <div class="inline" style="margin-top:10px">${setBtn('导出模型', 'model-export')}${setBtn('复制模型到另一个工作空间', 'model-copy')}${setBtn('导入模型文件', 'model-import')}</div>
      ${A.rules('<p>映射配置里出现的实体类型、字段、关系元素全部从当前模型读出：模型里有的才能配，模型变了选项跟着变。</p>', '模型与映射配置的关系')}</div>
      <div class="card"><h2>体检 <span class="desc">检查模型本身，以及映射与模型是否一致</span></h2>
      <div class="table-wrap" style="max-height:300px">${A.table([{ label: '级别' }, { label: '类型', cls: 'mono' }, { label: '对象' }, { label: '说明' }], auditRows.length ? [auditRows] : [], { empty: '没有发现任何问题' })}</div>
      ${A.rules('<p>模型本身：关系元素引用的实体类型、数据集、存储是否存在（uModel 的校验不做跨元素检查）。</p><p>映射与模型：映射配置引用的实体类型、字段、关系元素是否都在模型里；每个实体类型是否有业务键规则、有没有记录产出；没有任何记录映射到的实体类型列为提示。</p>', '体检查什么')}</div>
      <div class="card"><h2>变更检测 <span class="desc">每次读取模型时和上次比较</span></h2>
      ${changes ? `<div class="table-wrap">${A.table([{ label: '变化' }, { label: '元素', cls: 'mono' }, { label: '说明' }], changeRows.length ? [changeRows] : [], { empty: '没有变化' })}</div><p class="small muted">实体类型被删除或改名时旧数据仍在 uModel 里，只报告数量，不做过期处理。指标的动态元素视为预期变化。</p>` : '<p class="small muted">还没有重新读取过。每次读取都会和上次比较，列出新增、删除、修改的元素。</p>'}
      <div class="inline" style="margin-top:8px">${setBtn('重新读取模型', 'model-reread')}</div></div>
      <div class="card"><h2>模型设计向导 <span class="desc">根据已启用子系统的记录种类和字段目录生成模型草稿</span></h2>
      <div class="inline" style="margin-top:6px">${setBtn('打开向导', 'model-wizard', { kind: 'primary', disabled: !canWizard() })}<span class="muted small">草稿先经 uModel 校验，确认后写入；同名元素原地替换，不删除任何元素。</span></div></div>`;
  };
  A.modelAudit = () => {
    const items = [];
    const mdl = M.activeModel, sets = Object.entries(mdl.entitySets);
    // 结构层：关系元素引用的实体类型要存在
    for (const r of mdl.relations) {
      if (!mdl.entitySets[r.src]) items.push({ level: 'error', type: 'relation-src', object: r.name, text: `关系元素引用的起点类型 ${r.src} 不存在` });
      if (!mdl.entitySets[r.dst]) items.push({ level: 'error', type: 'relation-dst', object: r.name, text: `关系元素引用的终点类型 ${r.dst} 不存在` });
    }
    // 就绪层：映射引用的东西是否都在模型里；每个实体类型的业务键与产出
    const fed = new Set();
    for (const sys of M.subsystems) {
      const m = A.cfg(A.state.subs[sys.id], 'mapping');
      for (const e of m.entities || []) {
        if (e.entityType && !mdl.entitySets[e.entityType]) items.push({ level: 'error', type: 'entity-missing', object: `${sys.title} · ${e.record}`, text: `映射引用的实体类型 ${e.entityType} 不在模型里` });
        else if (e.entityType) fed.add(e.entityType);
      }
      for (const [kind, list] of Object.entries(m.fields || {})) for (const f of list || []) {
        if (!mdl.entitySets[kind]) continue;
        if (!M.mappableFields(kind).some(x => x.name === f.name)) items.push({ level: 'error', type: 'field-missing', object: `${sys.title} · ${kind}.${f.name}`, text: `映射引用的字段 ${f.name} 不在 ${mdl.entitySets[kind].name} 里` });
      }
      for (const r of m.relations || []) if (r.type && !mdl.relationTypes.includes(r.type)) items.push({ level: 'error', type: 'relation-type-missing', object: `${sys.title} · ${r.from}`, text: `映射引用的关系类型 ${r.type} 不在模型里` });
    }
    for (const [k, es] of sets) {
      const hasKey = M.subsystems.some(sys => { const m = A.cfg(A.state.subs[sys.id], 'mapping'); return !!E.keyRuleOf(m, k); });
      if (!hasKey) items.push({ level: 'warning', type: 'no-key-rule', object: es.name, text: `模型里的实体类型 ${es.name} 没有任何子系统为它配业务键规则，配置了映射也合成不出实体` });
      if (!fed.has(k)) items.push({ level: 'hint', type: 'not-fed', object: es.name, text: `模型里的实体类型 ${es.name} 没有任何记录种类映射到它，不会有这个类型的实体` });
    }
    return { items };
  };
  const elementSnapshot = () => { const mdl = M.activeModel; return JSON.stringify({ sets: Object.keys(mdl.entitySets).sort(), rels: mdl.relations.map(r => r.name).sort(), obs: (mdl.observeSets || []).map(o => o.name).sort() }); };
  A.modelSnapshotOf = elementSnapshot;
  // 重新读取模型：和上次读取的副本比较，列出新增、删除的元素
  A.on('model-reread', () => {
    const st = A.state, snap = elementSnapshot(), prev = st.ui.modelSnapshot;
    st.ui.modelSnapshot = snap;
    M.modelReadAt = A.fmtFull(A.now());
    if (!prev) { st.ui.modelChanges = null; A.toast('已读取模型', 'ok'); A.render(); return; }
    const cur = JSON.parse(snap), old = JSON.parse(prev);
    const changes = { added: [], removed: [], changed: [] };
    const all = new Set(cur.sets.concat(cur.rels, cur.obs, old.sets, old.rels, old.obs));
    for (const name of all) {
      const inNew = cur.sets.includes(name) || cur.rels.includes(name) || cur.obs.includes(name);
      const inOld = old.sets.includes(name) || old.rels.includes(name) || old.obs.includes(name);
      if (inNew && !inOld) changes.added.push({ name, note: '上次读取时没有的元素' });
      else if (!inNew && inOld) changes.removed.push({ name, note: '映射引用到它时会报错，不写入；旧数据仍在，只报告数量' });
    }
    st.ui.modelChanges = changes;
    const n = changes.added.length + changes.removed.length + changes.changed.length;
    A.toast(n ? `读取完成：新增 ${changes.added.length}、删除 ${changes.removed.length}、修改 ${changes.changed.length}` : '已读取模型，与上次相比没有变化', n ? 'ok' : '');
    A.render();
  });
  A.on('model-wizard', () => {
    const kinds = M.subsystems.filter(s => A.state.enabled[s.id]).map(s => s.title).join('、');
    const sets = Object.entries(M.activeModel.entitySets).map(([k, es]) => `<tr><td class="mono">${esc(es.name)}</td><td>${esc(es.label)}</td><td class="num small">${es.fields.length + 5} 个字段</td><td class="small muted">${E.SOURCE_ORDER.filter(src => { const m = A.cfg(A.state.subs[src], 'mapping'); return (m.entities || []).some(e => e.entityType === k); }).map(src => esc(A.sys(src).title)).join('、') || '没有记录产出'}</td></tr>`).join('');
    A.modal({ title: '模型设计向导', wide: true, body: `<p>输入：已启用子系统（${esc(kinds)}）的记录种类和字段目录。草稿按 aiops 模型的约定生成：公共字段 id、display_name、environment、source、observed_sources，主键 id，观测时间字段。</p>
      <div class="table-wrap">${A.table([{ label: '实体集', cls: 'mono' }, { label: '中文名' }, { label: '字段' }, { label: '记录来源' }], [sets])}</div>
      <p class="small muted">下一步：为每个实体集挑字段、把关系候选定成关系元素。草稿先经 uModel 校验，通过后管理员确认再写入；也可以只导出文件。</p>`,
      actions: [{ label: '关闭', action: 'modal-close' }, { label: '校验草稿', action: 'wizard-validate', primary: true }] });
  });
  A.on('wizard-validate', () => { A.closeModal(); A.toast('草稿校验通过：跨元素引用完整', 'ok'); });

  A.on('key-add', () => { if(!A.can('settings'))return; A.stageSettings(); const el = document.getElementById('key-add'), v = (el.value || '').trim(); if (!v) return; const cr = A.state.settings.composeRules; cr.serviceKeys = cr.serviceKeys || []; if (cr.serviceKeys.includes(v)) { A.toast('名单里已有这个服务', 'err'); return; } cr.serviceKeys.push(v); A.render(); });
  // 这两类删除立即写入全局设置，先弹确认再执行（其余删除都在草稿里，保存才生效，可用“放弃修改”撤销）
  A.on('key-del', el => {
    const i = Number(el.dataset.i), key = (A.state.settings.composeRules.serviceKeys || [])[i];
    A.modal({ title: '移除服务名单项', body: `<p>把 <b class="mono">${esc(key)}</b> 从服务名单移除？移除后新同步的服务不再按名单判定身份。</p>`, actions: [{ label: '取消', action: 'modal-close' }, { label: '移除', action: 'key-del-confirm', kind: 'danger', primary: true, data: { i } }] });
  });
  A.on('key-del-confirm', el => { if(!A.can('settings'))return; A.stageSettings(); A.state.settings.composeRules.serviceKeys.splice(Number(el.dataset.i), 1); A.closeModal(); A.toast('已从服务名单移除', 'ok'); });
  A.on('alias-del', el => {
    const a = el.dataset.a, b = (A.state.settings.composeRules.aliases || {})[a] || '';
    A.modal({ title: '删除别名', body: `<p>删除别名 <b class="mono">${esc(a)}</b> → <b class="mono">${esc(b)}</b>？删除后各来源的“${esc(a)}”不再归一为“${esc(b)}”。</p>`, actions: [{ label: '取消', action: 'modal-close' }, { label: '删除', action: 'alias-del-confirm', kind: 'danger', primary: true, data: { a: el.dataset.a } }] });
  });
  A.on('alias-del-confirm', el => { if(!A.can('settings'))return; A.stageSettings(); delete A.state.settings.composeRules.aliases[el.dataset.a]; A.closeModal(); A.toast('已删除别名', 'ok'); });
  A.on('alias-add', () => { if(!A.can('settings'))return; A.stageSettings(); const a = (document.getElementById('alias-a').value || '').trim(), b = (document.getElementById('alias-b').value || '').trim(); if (!a || !b) { A.toast('别名和归一后的名字都要填', 'err'); return; } const al = A.state.settings.composeRules.aliases; if (a===b || Object.values(al).includes(a) || Object.hasOwn(al,a) || Object.keys(al).includes(b)) { A.toast('归一后的名字不能同时又是另一个别名', 'err'); return; } if (al[b]) { A.toast('归一后的名字本身是一个别名，会被继续归一', 'err'); return; } al[a] = b; A.render(); });

  SETTINGS.data = () => {
    const st = A.state.settings, bytes = JSON.stringify(S).length;
    return `<div class="card"><h2>数据保留</h2>${sField('保留天数', sInput(st.retentionDays, 'retentionDays', { type: 'number', min: 1 }), 'history_retention_days', '采集记录、同步记录、审计记录、配置的保存历史保留这么多天；夜莺的事件也按这个天数保留。每天清理一次过期的记录')}
      <div class="inline" style="margin-top:8px">${setBtn('保存设置', 'save-settings', { kind: 'primary' })}</div><h4>各类数据当前占用的空间</h4>${A.table([{ label: '数据' }, { label: '留多少' }, { label: '当前占用' }], [
        ['原始层', '每个子系统只留最近一次成功采集的那份；夜莺按事件累积', A.fmtBytes(bytes)], ['采集记录、同步记录、审计记录', `保留 ${st.retentionDays} 天`, '—'], ['配置的保存历史', `保留 ${st.retentionDays} 天`, '—'], ['上一轮写入的完整数据', '只留最近一轮', A.state.lastWritten ? `${A.state.lastWritten.entities.length} 个实体、${A.state.lastWritten.relations.length} 条关系` : '—']].map(r => `<tr>${r.map((x, i) => `<td class="${i === 2 ? 'muted small' : ''}">${x}</td>`).join('')}</tr>`))}</div>`;
  };

  // 导出、复制、导入模型：导出下载真实的 JSON 文件
  A.on('model-export', () => downloadJson(`${M.activeModelId}.json`, modelFile()));
  A.on('model-copy', () => {
    const others = A.state.settings.workspaces.filter(w => w.id !== A.state.settings.workspace);
    if (!others.length) { A.toast('没有其他工作空间可以复制', 'err'); return; }
    A.modal({ title: '复制模型到另一个工作空间', body: `<p>把 <b>${esc(A.state.settings.workspace)}</b> 的 ${modelCount()} 个模型元素复制到：</p>${A.select(others.map(w => ({ v: w.id, label: w.id })), others[0].id, 'noop', { id: 'copy-target' })}<p class="small muted">目标空间里同名元素原地替换，不删除任何元素。</p>`,
      actions: [{ label: '取消', action: 'modal-close' }, { label: '复制', action: 'model-copy-confirm', primary: true }] });
  });
  A.on('model-copy-confirm', () => { const sel = document.getElementById('copy-target'); if (!sel || !sel.value) return; A.reviewModel(sel.value,'复制'); });
  A.on('model-import', () => A.modal({ title: '导入模型文件', body: `<p>上传模型 JSON，给新的工作空间初始化模型。文件里的元素写入当前写入目标 <b>${esc(A.state.settings.workspace)}</b>，同名元素原地替换。</p><input type="file" id="model-file" accept=".json,application/json">`,
    actions: [{ label: '取消', action: 'modal-close' }, { label: '导入', action: 'model-import-confirm', primary: true }] }));
  A.on('model-import-confirm', () => { const f = document.getElementById('model-file'), file = f && f.files && f.files[0]; if (!file) { A.toast('请先选择模型文件', 'err'); return; } file.text().then(raw=>{const doc=JSON.parse(raw); if (!doc.entitySets || !Array.isArray(doc.relations)) throw Error(); A.reviewModel(A.state.settings.workspace,'导入');}).catch(()=>A.toast('请使用原型导出的模型 JSON','err')); });

  SETTINGS.users = () => {
    const st = A.state.settings;
    const rows = st.users.map((u, i) => `<tr><td>${esc(u.name)}</td><td>${sSelect(u.role, `users.${i}.role`, M.roles.map(r => ({ v: r.id, label: r.name })))}</td><td class="muted small">${esc(u.note || '')}</td><td>${setBtn('修改密码', 'change-password', { size: 'xs', kind: 'ghost', data: { name: u.name } })}</td></tr>`).join('');
    return `<div class="card"><h2>账号 <span class="desc">使用四个固定角色</span></h2><div class="table-wrap" style="max-height:none">${A.table([{ label: '用户名' }, { label: '角色' }, { label: '说明' }, { label: '' }], [rows])}</div>
      <div class="inline" style="margin-top:10px">${A.input('', 'noop', { id: 'user-name', placeholder: '用户名', instant: true, disabled: !canSet() })}${A.select(M.roles.map(r => ({ v: r.id, label: r.name })), 'designer', 'noop', { id: 'user-role', disabled: !canSet() })}${setBtn('创建账号', 'user-add', { size: 'sm' })}</div>
      <p class="small muted">口令加盐存储。账号和角色的变更记入审计记录，不包含口令内容。</p></div>
      <div class="card"><h2>四个角色</h2>${A.table([{ label: '角色' }, { label: '能做什么' }], M.roles.map(r => `<tr><td>${esc(r.name)}</td><td class="small">${r.perms.map(p => esc(M.permNames[p])).join('、') || '只能查看'}</td></tr>`))}</div>`;
  };
  // 修改密码：原密码、新密码、确认新密码。输入绑定到 state.ui.pwDraft：提示消息会触发整页重绘，绑定了才不会把填好的值清掉
  const pwProblemOf = d => d.new1 && d.new1.length < 8 ? '新密码至少 8 位' : d.new1 && d.new2 && d.new1 !== d.new2 ? '两次输入的新密码不一致' : '';
  const pwShown = () => { const d = A.state.ui.pwDraft; return d && d.new2 ? pwProblemOf(d) : ''; };
  const pwForm = () => { const d = A.state.ui.pwDraft; return `<div class="form-grid">
    <div class="field"><label>原密码</label>${A.input(d.old, 'noop', { id: 'pw-old', bind: 'old', part: 'pw', type: 'password', instant: true, autocomplete: 'current-password' })}</div>
    <div class="field"><label>新密码</label>${A.input(d.new1, 'pw-check', { id: 'pw-new', bind: 'new1', part: 'pw', type: 'password', instant: true, autocomplete: 'new-password', placeholder: '至少 8 位' })}</div>
    <div class="field"><label>确认新密码</label>${A.input(d.new2, 'pw-check', { id: 'pw-new2', bind: 'new2', part: 'pw', type: 'password', instant: true, autocomplete: 'new-password' })}<div class="err" id="pw-err" role="alert">${pwShown()}</div></div></div>`; };
  // 填到确认框才开始提示不一致；长度不足在提交时提示
  A.on('pw-check', () => { const err = document.getElementById('pw-err'); if (err) err.textContent = pwShown(); });
  A.on('change-password', el => { A.state.ui.pwDraft = { old: '', new1: '', new2: '' }; A.modal({ title: `修改密码 · ${esc(el.dataset.name)}`, body: pwForm(), actions: [{ label: '取消', action: 'modal-close' }, { label: '保存', action: 'change-password-confirm', primary: true, data: { name: el.dataset.name } }] }); });
  A.on('change-password-confirm', el => {
    const d = A.state.ui.pwDraft;
    if (!d.old || !d.new1 || !d.new2) { A.toast('请填写原密码、新密码和确认新密码', 'err'); return; }
    const p = pwProblemOf(d); if (p) { A.toast(p, 'err'); return; }
    A.closeModal(); A.toast(`已修改 ${el.dataset.name} 的密码`, 'ok');
  });
  A.on('user-add', () => { if (!canSet()) return; const name = (document.getElementById('user-name').value || '').trim(); if (!name) { A.toast('先填用户名', 'err'); return; } if (A.state.settings.users.some(u => u.name === name)) { A.toast('用户名已存在', 'err'); return; } const role = document.getElementById('user-role').value; A.state.settings.users.push({ name, role, note: '' }); A.render(); A.toast(`已创建账号 ${name}`, 'ok'); });

  A.pages.settings = r => {
    const tabs = A.pages.settingTabs().filter(t=>canSet() || !['users','data'].includes(t.id)), tab = tabs.find(t => t.id === r.view) || tabs[0];
    const can = A.can('settings');
    return A.pageHead('设置', ['全局设置对所有子系统生效'], '') +
      (can && ['schedule','compose','workspace','data'].includes(tab.id) ? '<p class="small muted">请在切换页面前保存设置。调整提供方顺序会立即保存该规则。</p>' : '')+
      (can ? '' : A.alertBox('warn', '当前角色只能查看全局设置', '<p class="small">只有平台管理员能修改全局设置和管理账号。</p>')) +
      `<div class="card flush">${A.tabs(tabs, tab.id, 'settings-tab', { sub: true })}<div style="padding:14px 16px 6px">${SETTINGS[tab.id]()}</div></div>`;
  };
  A.on('settings-tab', el => { A.go('#/settings/' + el.dataset.tab); });
})();
