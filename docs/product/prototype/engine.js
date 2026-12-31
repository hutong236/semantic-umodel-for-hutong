/* engine.js：与界面无关的转换、合成、比对逻辑，浏览器和 Node 都能加载。
   引擎是通用的：五个连接器只产出记录种类和关系候选，实体映射、业务键、字段映射、关系映射、
   合成规则全部来自配置（映射配置在各子系统的 mapping，合成规则在全局设置 composeRules）。
   结构见 docs/product/model-adaptation.md 第 3、4 节；规则来源 sync-engine.md 第 3、4 节。
   换一套 uModel 模型只改配置，不改本文件。 */
(function (root, factory) {
  if (typeof module === 'object' && module.exports) module.exports = factory();
  else root.Engine = factory();
})(typeof self !== 'undefined' ? self : this, function () {
  'use strict';
  const M = typeof window !== 'undefined' ? window.MODEL : global.MODEL;

  const SOURCE_ORDER = ['cmdb', 'log', 'metric', 'trace', 'alert'];
  const KIND_LABEL = new Proxy({}, { get: (t, k) => M.kindLabel(String(k)) });
  const hasVal = v => v !== undefined && v !== null && (typeof v !== 'string' || v.trim() !== '');
  const text = v => hasVal(v) ? String(v) : '';
  const unique = arr => Array.from(new Set(arr));

  // ---------- 实体 ID：UUIDv5(工作空间, 环境, 实体类型, 业务键)，与参考工程 semantics.py:9-10 一致 ----------
  const NAMESPACE_URL = '6ba7b8119dad11d180b400c04fd430c8';
  function sha1(bytes) {
    const blocks = ((bytes.length + 8) >> 6) + 1;
    const words = new Uint32Array(blocks * 16);
    for (let i = 0; i < bytes.length; i++) words[i >> 2] |= bytes[i] << (24 - (i % 4) * 8);
    words[bytes.length >> 2] |= 0x80 << (24 - (bytes.length % 4) * 8);
    words[words.length - 1] = (bytes.length * 8) >>> 0;
    let h0 = 0x67452301, h1 = 0xEFCDAB89, h2 = 0x98BADCFE, h3 = 0x10325476, h4 = 0xC3D2E1F0;
    const w = new Uint32Array(80);
    for (let b = 0; b < words.length; b += 16) {
      for (let t = 0; t < 16; t++) w[t] = words[b + t];
      for (let t = 16; t < 80; t++) { const x = w[t - 3] ^ w[t - 8] ^ w[t - 14] ^ w[t - 16]; w[t] = (x << 1) | (x >>> 31); }
      let a = h0, c0 = h1, d0 = h2, e0 = h3, f0 = h4;
      for (let t = 0; t < 80; t++) {
        let f, k;
        if (t < 20) { f = (c0 & d0) | (~c0 & e0); k = 0x5A827999; }
        else if (t < 40) { f = c0 ^ d0 ^ e0; k = 0x6ED9EBA1; }
        else if (t < 60) { f = (c0 & d0) | (c0 & e0) | (d0 & e0); k = 0x8F1BBCDC; }
        else { f = c0 ^ d0 ^ e0; k = 0xCA62C1D6; }
        const temp = (((a << 5) | (a >>> 27)) + f + f0 + k + w[t]) >>> 0;
        f0 = e0; e0 = d0; d0 = (c0 << 30) | (c0 >>> 2); c0 = a; a = temp;
      }
      h0 = (h0 + a) >>> 0; h1 = (h1 + c0) >>> 0; h2 = (h2 + d0) >>> 0; h3 = (h3 + e0) >>> 0; h4 = (h4 + f0) >>> 0;
    }
    const out = new Uint8Array(20);
    [h0, h1, h2, h3, h4].forEach((h, i) => { out[i * 4] = h >>> 24; out[i * 4 + 1] = (h >>> 16) & 255; out[i * 4 + 2] = (h >>> 8) & 255; out[i * 4 + 3] = h & 255; });
    return out;
  }
  function uuid5(nsHex, name) {
    const ns = new Uint8Array(16);
    for (let i = 0; i < 16; i++) ns[i] = parseInt(nsHex.substr(i * 2, 2), 16);
    const nb = new TextEncoder().encode(name);
    const input = new Uint8Array(ns.length + nb.length);
    input.set(ns); input.set(nb, ns.length);
    const b = sha1(input).slice(0, 16);
    b[6] = 0x50 | (b[6] & 0x0f);
    b[8] = 0x80 | (b[8] & 0x3f);
    return Array.from(b, x => x.toString(16).padStart(2, '0')).join('');
  }
  // Python 的 json.dumps 对列表用“, ”分隔，这里保持一致
  const pyList = parts => '[' + parts.map(p => JSON.stringify(p)).join(', ') + ']';
  function entityId(workspace, environment, kind, key) { return uuid5(NAMESPACE_URL, pyList([workspace, environment, kind, key])); }

  // ---------- 合成规则的读取与身份判定 ----------
  const cr = settings => settings.composeRules || {};
  function serviceKey(name, settings) { const n = String(name).trim(); return (cr(settings).aliases && cr(settings).aliases[n]) || n; }
  // 派生规则（封闭的小集合）：身份状态、告警状态、服务关联方式
  function derivedValue(rule, arg) {
    if (rule === 'identityStatus') return identityStatus(arg.key, arg.fromCmdb, arg.settings);
    if (rule === 'alertStatus') return arg.recovered ? 'recovered' : 'active';
    if (rule === 'correlationStatus') return arg.svc ? 'service_label' : 'unmatched';
    return '';
  }
  function identityStatus(key, fromCmdb, settings) { return fromCmdb ? 'verified' : ((cr(settings).serviceKeys || []).includes(key) ? 'mapped' : 'discovered'); }
  // 派生关系的属性按字段规则取值，与关系映射的 attrs 同一结构。原型实现默认配置用到的常量和模板
  function derivedAttrs(attrs, vars) {
    const out = {};
    for (const [name, rule] of Object.entries(attrs || {})) {
      if (rule.mode === 'const') out[name] = rule.value;
      else if (rule.mode === 'template') out[name] = fillTemplate(rule.template, vars);
    }
    return out;
  }
  // 派生关系规则：服务名单内的服务挂到配置的实体下（aiops 是应用 contains 服务）
  function membershipRule(settings) { return (cr(settings).derivedRelations || []).find(r => r.when && r.when.keyIn === 'serviceKeys') || null; }
  function membership(key, src, settings) {
    const rule = membershipRule(settings), c = cr(settings);
    if (!rule || !key || !(c.serviceKeys || []).includes(key)) return null;
    if (rule.when.needs === 'applicationCmdbId' && !c.applicationCmdbId) return null;
    const appKey = fillTemplate(rule.src.keyTemplate, { application_cmdb_id: c.applicationCmdbId });
    return {
      application: { kind: rule.src.entityType, key: appKey, source: src, idOnly: true, fields: {} },
      relation: { srcKind: rule.src.entityType, srcKey: appKey, type: rule.type, dstKind: 'service', dstKey: key, source: src,
                  fields: derivedAttrs(rule.attrs, { application_cmdb_id: c.applicationCmdbId, service_key: key }) },
    };
  }

  // ---------- 模板 ----------
  function placeholdersOf(tpl) { return unique((tpl || '').match(/\{([a-z_]+)\}/g) || []).map(x => x.slice(1, -1)); }
  function fillTemplate(tpl, vars) { return (tpl || '').replace(/\{([a-z_]+)\}/g, (m, k) => (hasVal(vars[k]) ? String(vars[k]) : m)); }

  // ---------- 映射配置的读取（结构见 model-adaptation.md 第 3 节） ----------
  const fieldPaths = entry => entry.paths || [];
  function entityMapOf(mapping) {
    const byRecord = new Map(); let dflt = '';
    for (const e of mapping.entities || []) { if (e.record === '*') dflt = e.entityType; else byRecord.set(String(e.record), e.entityType); }
    return { byRecord, default: dflt };
  }
  function entityTypeFor(mapping, record) {
    const m = entityMapOf(mapping);
    return m.byRecord.has(String(record)) ? m.byRecord.get(String(record)) : m.default;
  }
  const keyRuleOf = (mapping, kind) => ((mapping.keys || {})[kind]) || null;
  const fieldEntry = (mapping, kind, name) => ((mapping.fields || {})[kind] || []).find(f => f.name === name) || null;
  const relationRule = (mapping, from) => ((mapping.relations || []).find(r => r.from === from)) || null;
  // 数据集业务键的模板变量：日志是索引模式，指标是数据集名称
  function datasetKeyOf(src, sub) {
    const rule = keyRuleOf(sub.mapping, 'dataset');
    if (!rule) return src + ':dataset';
    if (rule.mode === 'const') return rule.value;
    const vars = src === 'log' ? { index_pattern: sub.connection.indexPattern } : { dataset_name: (sub.mapping.params || {}).datasetName };
    return fillTemplate(rule.template, vars);
  }
  // 夜莺服务标签候选键：业务键规则里的 tag: 前缀路径，顺序即优先级
  function serviceLabelKeys(sub) {
    const rule = keyRuleOf(sub.mapping, 'service');
    return (rule && rule.paths || []).map(p => p.startsWith('tag:') ? p.slice(4) : p);
  }
  // 指标的服务名标签：业务键规则里 tag. 前缀路径的标签名
  function metricServiceLabel(sub) {
    const rule = keyRuleOf(sub.mapping, 'service');
    const p = (rule && rule.paths || [])[0] || '';
    return p.startsWith('tag.') ? p.slice(4) : p;
  }

  // ---------- 通用执行器：按映射配置把一条记录变成实体候选 ----------
  // 记录要提供：getPath(path)（按字段目录取值）、pathExists(path)、rawKeyOf()（归一前的业务键值）
  function evalKeyRule(rule, rec, settings) {
    if (!rule) return { key: '', raw: '' };
    if (rule.mode === 'const') return { key: rule.value, raw: rule.value };
    if (rule.mode === 'template') {
      const vars = Object.assign({}, rec.templateVars ? rec.templateVars() : {});
      const key = fillTemplate(rule.template, vars);
      return { key, raw: key };
    }
    // paths：按顺序取第一个有值的
    const paths = rule.paths || [];
    const first = paths.find(p => rec.pathExists(p) && hasVal(rec.getPath(p)));
    const rawVal = first !== undefined ? rec.getPath(first) : '';
    const key = hasVal(rawVal) ? (rule.normalize ? serviceKey(rawVal, settings) : String(rawVal).trim()) : '';
    return { key, raw: hasVal(rawVal) ? String(rawVal).trim() : '' };
  }
  function evalFieldEntry(entry, rec, ctx) {
    // ctx: { key, rawKey, settings, kind, requiredError?, vars }
    const mode = entry.mode || 'paths';
    if (mode === 'paths') { const r = resolveRecord(rec, fieldPaths(entry)); return hasVal(r.value) ? text(r.value) : ''; }
    if (mode === 'key') return ctx.key;
    if (mode === 'rawKey') return ctx.rawKey;
    if (mode === 'const') return hasVal(entry.value) ? String(entry.value) : '';
    if (mode === 'template') return fillTemplate(entry.template, ctx.vars || {});
    if (mode === 'derived') return derivedValue(entry.derived || entry.name, ctx);
    if (mode === 'block') return entry.block === 'tags' && ctx.tags ? Object.assign({}, ctx.tags) : {};
    if (mode === 'special') return ctx.special ? (ctx.special[entry.special] || '') : '';
    return '';
  }
  function resolveRecord(rec, paths) {
    for (const p of paths) { if (rec.pathExists(p) && hasVal(rec.getPath(p))) return { value: rec.getPath(p), path: p }; }
    return { value: '', path: null };
  }
  // 一类实体候选的全部字段：映射配置里列出的按配置取，模型声明的其余字段写空字符串
  function buildFields(mapping, kind, entries, rec, ctx, fillAll) {
    const fields = {};
    const list = entries || [];
    for (const entry of list) {
      const v = evalFieldEntry(entry, rec, ctx);
      fields[entry.name] = v;
      if (entry.required && !hasVal(v) && ctx.requiredError) ctx.requiredError(entry, v);
    }
    if (fillAll) for (const f of M.mappableFields(kind)) if (!(f.name in fields)) fields[f.name] = '';
    return fields;
  }

  // ---------- CMDB ----------
  const ROOT_KEYS = ['id', 'cmdb_id', 'name', 'status', 'model_id', 'model_name', 'model_category'];
  const COMMON_KEYS = ['department', 'owner'];
  function cmdbContext(S) {
    if (!S.__ctx) {
      const byId = new Map(), modelById = new Map(), modelFields = new Map(), deviceCount = new Map(), rtypeName = new Map();
      for (const m of S.cmdb.models) { modelById.set(m.id, m); modelFields.set(m.id, new Set(m.fields.map(f => f.name))); }
      for (const d of S.cmdb.devices) { byId.set(d.id, d); deviceCount.set(d.model_id, (deviceCount.get(d.model_id) || 0) + 1); }
      for (const r of S.cmdb.relationTypes) rtypeName.set(r.code, r.name);
      S.__ctx = { byId, modelById, modelFields, deviceCount, rtypeName };
    }
    return S.__ctx;
  }
  // 候选路径的写法和取值位置必须一致：field_values.<字段名> 从设备的自定义字段取，字段名必须在设备模型的字段或通用字段里；不带前缀的是根字段
  function allFieldNames(S) { if (!S.__allFields) S.__allFields = new Set(S.cmdb.models.flatMap(m => m.fields.map(f => f.name))); return S.__allFields; }
  function getPath(device, p) { return p.startsWith('field_values.') ? device.fv[p.slice(13)] : device[p]; }
  function pathExists(S, device, p) {
    if (p.startsWith('field_values.')) { const k = p.slice(13); return COMMON_KEYS.includes(k) || (cmdbContext(S).modelFields.get(device.model_id) || new Set()).has(k); }
    return ROOT_KEYS.includes(p);
  }
  // 候选路径的写法是否正确（与具体设备无关）：正确返回 null，否则返回哪里不对
  function pathFormError(S, p) {
    if (p.startsWith('field_values.')) {
      const k = p.slice(13);
      if (!k) return '“field_values.” 后面没有写字段名';
      if (ROOT_KEYS.includes(k) && !allFieldNames(S).has(k)) return `${k} 是设备的根字段，去掉前缀，写成 ${k}`;
      return null;
    }
    if (ROOT_KEYS.includes(p)) return null;
    if (COMMON_KEYS.includes(p)) return `${p} 是通用字段，要写成 field_values.${p}`;
    if (allFieldNames(S).has(p)) return `${p} 是设备的自定义字段，要写成 field_values.${p}`;
    return `“${p}”既不是设备的根字段，也没有带 field_values. 前缀`;
  }
  // 针对一台设备的写法检查：有的模型（云主机等）自己也定义了叫 name 的自定义字段，所以 field_values.name 只在没定义它的模型上算写错
  function pathFormErrorFor(S, device, p) {
    if (p.startsWith('field_values.')) { const k = p.slice(13); if (ROOT_KEYS.includes(k) && !(cmdbContext(S).modelFields.get(device.model_id) || new Set()).has(k)) return `${k} 是设备的根字段，去掉前缀，写成 ${k}`; }
    return pathFormError(S, p);
  }
  function resolve(S, device, paths) {
    for (const p of paths) { if (pathExists(S, device, p) && hasVal(getPath(device, p))) return { value: getPath(device, p), path: p }; }
    return { value: '', path: null };
  }
  // 某个字段映射在一组设备上的取值情况：几台设备有值、示例值、结构里没有这个字段的设备
  function cmdbFieldStat(S, devices, entry) {
    const paths = fieldPaths(entry);
    let count = 0, example = ''; const missing = [];
    for (const d of devices) {
      if (!paths.some(p => pathExists(S, d, p))) missing.push(d.id);
      const r = resolve(S, d, paths);
      if (hasVal(r.value)) { count++; if (!example) example = String(r.value); }
    }
    return { count, example, missing, paths };
  }
  // 实体映射：设备模型 → 实体类型（model-adaptation.md 第 3 节；取代写死的归属判定）
  function classify(device, mapping) {
    const kind = entityTypeFor(mapping || { entities: [] }, device.model_id);
    if (!kind) return { kind: '', rule: `模型 ${device.model_id} 指定为不转换` };
    const m = entityMapOf(mapping || { entities: [] });
    return { kind, rule: m.byRecord.has(String(device.model_id)) ? `模型 ${device.model_id} 指定为${M.kindLabel(kind)}` : `模型 ${device.model_id} 没有指定，归为${M.kindLabel(kind)}` };
  }
  function deviceRecord(S, device) {
    return {
      getPath: p => getPath(device, p), pathExists: p => pathExists(S, device, p),
      templateVars: () => ({ id: device.id, cmdb_id: device.cmdb_id, name: device.name, status: device.status, model_id: device.model_id, model_name: device.model_name, model_category: device.model_category }),
    };
  }
  // 服务的业务键：按业务键规则的候选路径取服务名，经别名表归一。取不到返回 null
  function cmdbServiceKey(S, sub, settings, device) {
    const rule = keyRuleOf(sub.mapping, 'service');
    const paths = (rule && rule.paths) || [];
    const r = resolve(S, device, paths);
    if (!hasVal(r.value)) return null;
    return { key: serviceKey(text(r.value), settings), path: r.path, raw: getPath(device, r.path), paths };
  }
  // 采集范围内每台设备的业务键：按各自的业务键规则算
  function cmdbKeysOf(S, sub, settings, kindOf) {
    const ctx = cmdbContext(S), out = new Map();
    for (const [id, kind] of kindOf) {
      if (!kind) continue;
      if (kind === 'service' && (keyRuleOf(sub.mapping, 'service') || {}).mode === 'paths') {
        const k = cmdbServiceKey(S, sub, settings, ctx.byId.get(id)); if (k) out.set(id, k.key);
      } else {
        const rule = keyRuleOf(sub.mapping, kind);
        const d = ctx.byId.get(id);
        if (!rule) continue;
        if (rule.mode === 'template') out.set(id, fillTemplate(rule.template, deviceRecord(S, d).templateVars()));
        else if (rule.mode === 'paths') { const r = resolve(S, d, rule.paths || []); if (hasVal(r.value)) out.set(id, rule.normalize ? serviceKey(text(r.value), settings) : text(r.value)); }
      }
    }
    return out;
  }
  function convertCmdb(S, sub, settings, last) {
    const ctx = cmdbContext(S), mapping = sub.mapping;
    const entities = [], relations = [], skipped = [], hints = [], errors = [], warnings = [];
    const scope = [];
    for (const id of sub.collect.include) {
      const d = ctx.byId.get(id);
      if (!d) { hints.push({ level: 'hint', type: 'missing-device', object: id, text: `采集范围里的设备 ${id} 已不在 CMDB 里，转换时跳过它` }); continue; }
      const cl = classify(d, mapping); scope.push({ id, d, kind: cl.kind, rule: cl.rule });
    }
    const kept = [];
    for (const x of scope) {
      if (!x.kind) continue; // 实体映射设为不转换的设备不产生候选，也不记提示
      const rec = deviceRecord(S, x.d);
      const rule = keyRuleOf(mapping, x.kind);
      const key = x.kind === 'service' ? cmdbServiceKey(S, sub, settings, x.d) : null;
      const entityKey = x.kind === 'service' ? (key ? key.key : '') : (rule ? evalKeyRule(rule, rec, settings).key : '');
      const fields = {};
      for (const entry of mapping.fields[x.kind] || []) {
        const paths = fieldPaths(entry), r = resolve(S, x.d, paths);
        fields[entry.name] = text(r.value);
        if (entry.required && !hasVal(r.value)) errors.push({ level: 'error', type: 'required', object: `${x.d.name}（${x.id}）`, field: entry.name,
          text: x.kind === 'service' && entry.name === 'service_key' ? `设备 ${x.id} 归为服务，但取不到服务名（字段 ${entry.name}），算不出业务键，本轮不合成、不写入`
               : `设备 ${x.id}（${x.d.model_name}）的“${labelOf(x.kind, entry.name)}”没有值，它是必填字段，本轮不合成、不写入` });
        if (!paths.some(p => pathExists(S, x.d, p))) {
          const bad = paths.map(p => pathFormErrorFor(S, x.d, p)).filter(Boolean);
          warnings.push({ level: 'warning', type: 'field-structure', object: `${x.d.name}（${x.id}）`, field: entry.name, paths,
            text: (bad.length ? `候选路径的写法不对：${bad.join('；')}。这台设备因此取不到“${labelOf(x.kind, entry.name)}”，同步后${labelOf(x.kind, entry.name)}会是空的`
                              : `设备 ${x.id}（${x.d.model_name}）在 CMDB 里没有“${labelOf(x.kind, entry.name)}”这个字段，同步后${labelOf(x.kind, entry.name)}会是空的`) + (entry.required ? '；它是必填字段，这一轮会报错' : '') });
        }
      }
      // 服务实体的业务键是归一后的服务名：和日志、指标、Trace 观测到的同名服务是同一个实体
      if (x.kind === 'service') {
        if (!hasVal(fields.service_key)) fields.service_key = entityKey;
        fields.service_key = entityKey;
      }
      const finalKey = entityKey;
      kept.push({ id: x.id, kind: x.kind, key: finalKey });
      entities.push({ kind: x.kind, key: finalKey, source: 'cmdb', fields });
      if (last) {
        const prev = last.entities.find(e => e.cmdb_id === String(x.id) && Object.keys(M.entitySets).includes(kindOfRecord(e)));
        if (prev && kindOfRecord(prev) !== x.kind) hints.push({ level: 'hint', type: 'kind-change', object: `${x.d.name}（${x.id}）`, text: `设备 ${x.id} 上一轮是${M.kindLabel(kindOfRecord(prev))}，这一轮归为${M.kindLabel(x.kind)}。旧实体不处理，也不过期` });
      }
    }
    const kindOf = new Map(kept.map(k => [k.id, k.kind])), keyOf = new Map(kept.map(k => [k.id, k.key]));
    // 关系映射的属性检查：每条启用的关系映射里的模板占位符（同一模板只报一次）
    const seenTpl = new Set();
    for (const entry of mapping.relations || []) {
      for (const attr of Object.values(entry.attrs || {})) {
        if (attr.mode !== 'template' || seenTpl.has(attr.template)) continue;
        seenTpl.add(attr.template);
        const allowed = ['url', 'source_device_id', 'target_device_id', 'relation_id'];
        for (const ph of placeholdersOf(attr.template)) if (!allowed.includes(ph)) errors.push({ level: 'error', type: 'template', object: attr.template, text: `证据地址模板里的占位符 {${ph}} 不在可用列表里` });
      }
    }
    for (const [id, type, src, dst] of S.cmdb.relations) {
      if (!kindOf.has(src) && !kindOf.has(dst)) continue;
      const x = explainCmdbRelation(S, sub, settings, [id, type, src, dst], kindOf, keyOf);
      if (x.outcome === 'skipped') { skipped.push({ id, type, typeName: x.typeName, src, dst, srcName: x.srcName, dstName: x.dstName, reason: x.reason, detail: x.detail }); continue; }
      relations.push({ srcKind: x.srcKind, srcKey: x.srcKey, type: x.mapped, dstKind: x.dstKind, dstKey: x.dstKey, source: 'cmdb', fields: { evidence_url: x.fields[0].value } });
    }
    return { source: 'cmdb', observedAt: sub.dataTime, entities, relations, skipped, hints, errors, warnings,
             summary: { scope: scope.length, byKind: countBy(entities.map(e => e.kind)), relations: countBy(relations.map(r => r.type)), relationsWritten: relations.length, skipped: skipped.length } };
  }
  function kindOfRecord(record) { return (record.__entity_type__ || '').split('.').pop(); }
  function countBy(list) { const out = {}; for (const x of list) out[x] = (out[x] || 0) + 1; return out; }

  // ---------- 通用片段：服务候选与派生关系 ----------
  const requiredOf = mapping => { const out = {}; for (const e of (mapping.fields && mapping.fields.service) || []) if (e.required) out[e.name] = true; return out; };
  // 观测子系统的服务记录：整条记录就是“一个原始服务名”
  function nameRecord(name) {
    const raw = String(name).trim();
    return { rawName: raw, getPath: p => raw, pathExists: () => true, rawKeyOf: () => raw };
  }
  // 日志、指标、Trace、夜莺的服务实体候选：按映射配置的字段取值
  function serviceCandidate(src, name, sub, settings) {
    const rec = nameRecord(name), mapping = sub.mapping;
    const kind = entityTypeFor(mapping, {log:'serviceBucket',metric:'serviceLabel',trace:'service',alert:'serviceTag'}[src]);
    const kr = evalKeyRule(keyRuleOf(mapping, kind), rec, settings);
    const ctx = { key: kr.key, rawKey: kr.raw, settings, kind };
    const errors = [];
    const fields = buildFields(mapping, kind, (mapping.fields || {})[kind], rec, Object.assign({}, ctx, {
      requiredError: entry => errors.push({ level: 'error', type: 'required', object: name, field: entry.name, text: `必填字段 ${entry.name} 取不到值：${src} 的数据里没有这个字段` }),
    }), true);
    return { kind, key: kr.key, source: src, fields, rawName: name, errors };
  }
  // 名单内的服务按派生关系规则挂到配置的实体下：产生关系候选和只带 ID 的实体候选
  function applyMembership(cand, src, settings, entities, relations, state) {
    const m = membership(cand.key, src, settings);
    if (!m || cand.kind !== m.relation.dstKind) return;
    if (!state[m.application.key]) { state[m.application.key] = true; entities.push(m.application); }
    relations.push(m.relation);
  }
  const datasetRelation = sub => relationRuleType(sub.mapping, 'serviceHasDataset');

  // ---------- 日志 ----------
  function convertLog(S, sub, settings) {
    const c = sub.connection, req = requiredOf(sub.mapping), mapping = sub.mapping;
    const ETds = entityTypeFor(mapping, 'fieldCaps'), ETsvc = entityTypeFor(mapping, 'serviceBucket');
    const datasetKey = datasetKeyOf('log', sub);
    const entities = [], relations = [], hints = [], errors = [], warnings = [], excluded = [];
    const memState = {};
    if (ETds) entities.push({ kind: ETds, key: datasetKey, source: 'log', fields: { display_name: c.indexPattern, fields: S.log.fields, endpoint: c.url, dataset_kind: 'log', model_name: observeSetName('log_set') } });
    for (const [name, docCount] of S.log.buckets24h) {
      if (sub.collect.excludeServices.includes(name)) { excluded.push(name); continue; }
      if (!ETsvc) continue;
      const cand = serviceCandidate('log', name, sub, settings, req);
      cand.docCount = docCount; entities.push(cand); errors.push(...cand.errors);
      if (ETds && datasetRelation(sub)) relations.push({ srcKind: cand.kind, srcKey: cand.key, type: datasetRelation(sub), dstKind: ETds, dstKey: datasetKey, source: 'log', fields: {} });
      applyMembership(cand, 'log', settings, entities, relations, memState);
    }
    if (!S.log.buckets24h.length) hints.push({ level: 'hint', type: 'empty-window', object: '服务聚合', text: '窗口内没有服务，字段能力表照常入库' });
    return { source: 'log', observedAt: sub.dataTime, entities, relations, skipped: [], hints, errors, warnings, excluded,
             summary: { services: entities.filter(e => e.kind === 'service').length, byKind: countBy(entities.map(e => e.kind)), relations: countBy(relations.map(r => r.type)), excluded: excluded.length } };
  }

  // ---------- 指标 ----------
  // 观测数据集对应的模型元素名来自当前模型；指标的元素清单每轮按发现结果生成（model-adaptation.md 第 9 节 M1）
  function observeSetName(kind) { const o = (M.observeSets || []).find(x => x.kind === kind); return o ? o.name : ''; }
  function convertMetric(S, sub, settings) {
    const c = sub.connection, p = sub.params, mapping = sub.mapping;
    const label = metricServiceLabel(sub), req = requiredOf(mapping);
    const ETds = entityTypeFor(mapping, 'series'), ETsvc = entityTypeFor(mapping, 'serviceLabel');
    const datasetName = (mapping.params || {}).datasetName || 'service-metrics';
    const rows = S.metric.rows;
    const names = unique(rows.map(r => r.__name__).filter(n => /^[a-zA-Z_:][a-zA-Z0-9_:]*$/.test(n || ''))).sort();
    const labelKeys = unique(rows.flatMap(r => Object.keys(r).filter(k => k !== '__name__'))).sort();
    const datasetKey = datasetKeyOf('metric', sub);
    const hints = [], errors = [], warnings = [], excluded = [];
    if (!/^[a-zA-Z_][a-zA-Z0-9_]*$/.test(label)) errors.push({ level: 'error', type: 'label', object: label, text: `服务名标签 ${label} 不是合法的 Prometheus 标签名` });
    if (!labelKeys.includes(label)) warnings.push({ level: 'warning', type: 'label-absent', object: label, text: `服务名标签 ${label} 不在本次发现的标签键里，按它取不到服务` });
    for (const q of p.queryLabels) if (!/^[a-zA-Z_][a-zA-Z0-9_]*$/.test(q.key)) errors.push({ level: 'error', type: 'label', object: q.key, text: `固定标签条件的键 ${q.key} 不是合法的 Prometheus 标签名` });
    const rowsByService = new Map(); let noLabel = 0;
    for (const r of rows) { const v = r[label]; if (!hasVal(v)) { noLabel++; continue; } rowsByService.set(v, (rowsByService.get(v) || 0) + 1); }
    if (noLabel) warnings.push({ level: 'warning', type: 'field-value', object: label, text: `${noLabel} 行的服务名标签 ${label} 没有值，这些行不产生服务实体，仍计入数据集的指标名和标签` });
    const entities = [];
    if (ETds) entities.push({ kind: ETds, key: datasetKey, source: 'metric', fields: { display_name: datasetName, fields: labelKeys.reduce((o, k) => { o[k] = { type: 'string' }; return o; }, {}), metric_names: names, endpoint: c.url, dataset_kind: 'metric', model_name: observeSetName('metric_set') } });
    const relations = []; const memState = {};
    for (const [name, rowCount] of rowsByService) {
      if (sub.collect.excludeServices.includes(name)) { excluded.push(name); continue; }
      if (!ETsvc) continue;
      const cand = serviceCandidate('metric', name, sub, settings, req);
      cand.rowCount = rowCount; entities.push(cand); errors.push(...cand.errors);
      if (ETds && datasetRelation(sub)) relations.push({ srcKind: cand.kind, srcKey: cand.key, type: datasetRelation(sub), dstKind: ETds, dstKey: datasetKey, source: 'metric', fields: {} });
      applyMembership(cand, 'metric', settings, entities, relations, memState);
    }
    const constraints = p.queryLabels.map(q => `,${q.key}=${JSON.stringify(String(q.value))}`).join('');
    const elements = names.length ? [{
      name: observeSetName('metric_set'),
      labels: { keys: [{ name: label, type: 'string' }], dynamic: true }, query_type: 'prom', needs_processing: false,
      metrics: names.map(n => ({ name: n, display_name: { zh_cn: n, en_us: n }, type: 'gauge', query_mode: 'range', golden_metric: false, generator: `${n}{${label}="$service_name"${constraints}}` })),
    }] : [];
    if (!names.length) hints.push({ level: 'hint', type: 'empty', object: 'series', text: '窗口内没有匹配的 series，不提交模型元素' });
    if (!p.readMetadata) hints.push({ level: 'hint', type: 'metadata', object: '指标类型', text: '指标类型元数据关闭，发现的 series 一律按 gauge' });
    return { source: 'metric', observedAt: sub.dataTime, entities, relations, elements, skipped: [], hints, errors, warnings, excluded,
             summary: { services: entities.filter(e => e.kind === 'service').length, byKind: countBy(entities.map(e => e.kind)), relations: countBy(relations.map(r => r.type)), metrics: names.length, excluded: excluded.length } };
  }

  // ---------- Trace ----------
  function convertTrace(S, sub, settings) {
    const c = sub.connection, req = requiredOf(sub.mapping), mapping = sub.mapping;
    const callsRule = relationRule(mapping, 'callEdge');
    const markers = (callsRule && ((callsRule.params || {}).healthCheckMarkers)) || [];
    const ETds = entityTypeFor(mapping, 'sampleTraces'), ETsvc = entityTypeFor(mapping, 'service');
    const datasetKey = datasetKeyOf('trace', sub);
    const entities = [], relations = [], hints = [], errors = [], warnings = [], excluded = [];
    const memState = {};
    if (ETds) entities.push({ kind: ETds, key: datasetKey, source: 'trace', fields: { display_name: 'service-traces', dataset_kind: 'trace', model_name: observeSetName('trace_set'), endpoint: c.url } });
    const excludedService = n => sub.collect.excludeServices.includes(n);
    const included = S.trace.services.filter(n => { if (excludedService(n)) { excluded.push(n); return false; } return true; });
    for (const name of included) {
      if (!ETsvc) break;
      const cand = serviceCandidate('trace', name, sub, settings, req);
      entities.push(cand); errors.push(...cand.errors);
      if (ETds && datasetRelation(sub)) relations.push({ srcKind: cand.kind, srcKey: cand.key, type: datasetRelation(sub), dstKind: ETds, dstKey: datasetKey, source: 'trace', fields: {} });
      applyMembership(cand, 'trace', settings, entities, relations, memState);
    }
    // 调用关系：从 CHILD_OF 引用推导，目的 span 只认 server 和 consumer。用的是原始层保存的采样样本
    const edges = new Map(); const lower = markers.filter(Boolean).map(m => String(m).toLowerCase());
    for (const [src, dst, route, operation, at, traceId] of S.trace.edgeCalls) {
      if (excludedService(src) || excludedService(dst)) continue;
      const k = src + '>' + dst;
      const e = edges.get(k) || { src, dst, count: 0, health: 0, routes: [], last: 0, evidence: [] };
      e.count++;
      const cand = (route || operation || '').toLowerCase();
      if (lower.some(m => cand.includes(m))) e.health++;
      if (route && !e.routes.includes(route) && e.routes.length < 5) e.routes.push(route.slice(0, 200));
      e.last = Math.max(e.last, at || 0);
      if (traceId && !e.evidence.includes(traceId) && e.evidence.length < 5) e.evidence.push(traceId);
      edges.set(k, e);
    }
    const edgeList = Array.from(edges.values());
    if (ETsvc && callsRule && callsRule.type && callsRule.enabled !== false) for (const e of edgeList) {
      relations.push({ srcKind: ETsvc, srcKey: serviceKey(e.src, settings), type: callsRule.type, dstKind: ETsvc, dstKey: serviceKey(e.dst, settings), source: 'trace', fields: traceEdgeFields(e, sub) });
    }
    if (!S.trace.dependencies.length) hints.push({ level: 'hint', type: 'fallback', object: '依赖聚合', text: c.fallbackToSpans ? '依赖聚合为空，调用关系由采样的 trace 推导' : '依赖聚合为空，没有采样，本轮没有调用关系' });
    for (const name of included) if ((S.trace.perService[name] || {}).atLimit) hints.push({ level: 'hint', type: 'limit', object: name, text: `${name} 的采样达到上限 ${c.traceLimitPerService} 条，拓扑可能不完整` });
    if (edgeList.length && edgeList.every(e => e.health === e.count)) hints.push({ level: 'hint', type: 'all-health', object: '调用关系', text: '推导出的调用关系全部是健康检查，业务依赖没有被验证' });
    return { source: 'trace', observedAt: sub.dataTime, entities, relations, skipped: [], hints, errors, warnings, excluded, edges: edgeList,
             summary: { services: entities.filter(e => e.kind === 'service').length, byKind: countBy(entities.map(e => e.kind)), relations: countBy(relations.map(r => r.type)), excluded: excluded.length } };
  }

  // ---------- 夜莺（告警）----------
  const ALERT_PATHS = { id: 0, rule_id: 1, rule_name: 2, severity: 3, is_recovered: 4, trigger_time: 5, recover_time: 6, hash: 7 };
  const alertRaw = (ev, path) => ALERT_PATHS[path] !== undefined ? ev[ALERT_PATHS[path]] : undefined;
  const alertRecovered = ev => ev[4] === 1 || !!ev[6];
  const alertKey = ev => ev[1] && ev[7] && ev[5] ? `episode:${ev[1]}:${ev[7]}:${ev[5]}` : `history:${ev[0]}`;
  // 同一 episode 的记录里，已恢复的优先作为代表记录，取恢复时间最晚的一条
  const alertHead = group => group.reduce((a,b) => {
    const order = Number(alertRecovered(b)) - Number(alertRecovered(a)) || (b[6] || 0) - (a[6] || 0) || b[0] - a[0];
    return order > 0 ? b : a;
  });
  // 候选路径按顺序取第一个有值的；都没有值时取第一条，供解释和报错定位
  const alertFirstPath = (ev, paths) => (paths || []).find(p => hasVal(alertRaw(ev, p))) || (paths || [])[0];
  // 字段映射的取值（model-adaptation.md 第 3 节的派生、模板等，这里按代表记录算）
  function alertValue(f, ev, svc, recovered, S, c) {
    switch (f.mode) {
      case 'paths': {
        const v = alertRaw(ev, alertFirstPath(ev, f.paths));
        if (f.name === 'display_name') return text(v) || `alert-${ev[0]}`;
        if (f.name === 'source_event_id' || f.name === 'rule_id') return text(v);
        if (f.name === 'severity') return hasVal(v) ? String(v) : 'unknown';
        if (f.name === 'trigger_time' || f.name === 'recover_time') return Number(v) || 0;
        return text(v);
      }
      case 'block': { const combo = f.block === 'tags' ? S.alert.tagCombos[ev[9]] : null; return Object.assign({}, combo ? combo[1] : {}); }
      case 'derived': return derivedValue(f.derived || f.name, { recovered, svc });
      case 'template': return fillTemplate(f.template, { url: c.url, lifecycle: 'his', id: ev[0] });
      default: return '';
    }
  }
  // 把原始层的事件按 episode 分组；被排除规则的事件不进组
  function groupAlerts(S, sub) {
    const groups = new Map(); const excluded = []; let excludedEvents = 0;
    const exRules = sub.collect.excludeRules || [];
    for (const ev of S.alert.events) {
      if (exRules.includes(String(ev[ALERT_PATHS.rule_id]))) { excludedEvents++; continue; }
      const key = alertKey(ev);
      if (!groups.has(key)) groups.set(key, []);
      groups.get(key).push(ev);
    }
    for (const id of exRules) excluded.push(id);
    return { groups, excluded, excludedEvents };
  }
  // 代表记录上，服务标签候选键按顺序取第一个非空的值
  function alertService(S, sub, head) {
    const labels = serviceLabelKeys(sub), combo = S.alert.tagCombos[head[9]] || [[], {}];
    const hit = labels.find(k => hasVal(combo[1][k]));
    return { svc: hit ? combo[1][hit] : '', hit: hit || '', combo };
  }
  function convertAlert(S, sub, settings) {
    const c = sub.connection, mapping = sub.mapping;
    const ETalert = entityTypeFor(mapping, 'episode'), ETsvc = entityTypeFor(mapping, 'serviceTag');
    const { groups, excluded, excludedEvents } = groupAlerts(S, sub);
    const entities = [], relations = [], hints = [], errors = [], warnings = [];
    const services = new Map(); const memState = {}; let unmatched = 0, recoveredCount = 0, mergedPairs = 0;
    for (const [key, group] of groups) {
      const recs = group.filter(alertRecovered), head = alertHead(group);
      if (recs.length && group.length > recs.length) mergedPairs++;
      const recovered = recs.length > 0; if (recovered) recoveredCount++;
      const { svc } = alertService(S, sub, head);
      if (ETalert) {
        const fields = {};
        for (const f of (mapping.fields || {}).alert || []) { fields[f.name] = alertValue(f, head, svc, recovered, S, c); if (f.required && !hasVal(fields[f.name])) errors.push({ level: 'error', type: 'required', object: `告警 ${key}`, field: f.name, text: `必填字段 ${f.name} 没有值：事件 ${head[0]} 取不到，本轮不合成、不写入` }); }
        entities.push({ kind: ETalert, key, source: 'alert', fields, episode: { size: group.length, recovered, ruleId: head[1], ruleName: head[2] } });
      }
      if (svc && ETsvc) {
        const sk = serviceKey(svc, settings);
        let cand = services.get(sk);
        if (!cand) { cand = serviceCandidate('alert', svc, sub, settings); services.set(cand.key, cand); errors.push(...cand.errors); }
        const type = relationRuleType(mapping, 'alertAffects');
        if (ETalert && type) relations.push({ srcKind: ETalert, srcKey: key, type, dstKind: cand.kind, dstKey: cand.key, source: 'alert', fields: {} });
        applyMembership(cand, 'alert', settings, entities, relations, memState);
      } else if (!svc) unmatched++;
    }
    for (const cand of services.values()) entities.push(cand);
    if (unmatched) hints.push({ level: 'hint', type: 'unmatched', object: '告警', text: `${unmatched} 个告警没有服务标签，未关联到服务` });
    const allKeys = unique(S.alert.tagCombos.flatMap(c => c[0]));
    for (const k of serviceLabelKeys(sub)) if (!allKeys.includes(k)) warnings.push({ level: 'warning', type: 'label-absent', object: k, text: `服务标签候选键 ${k} 在原始数据里从未出现，这个候选不会命中` });
    if (!serviceLabelKeys(sub).length) errors.push({ level: 'error', type: 'labels', object: '服务标签', text: '至少要有一个服务标签候选键' });
    const byRule = {}; for (const e of entities) if (e.kind === 'alert') byRule[e.episode.ruleId] = (byRule[e.episode.ruleId] || 0) + 1;
    return { source: 'alert', observedAt: sub.dataTime, entities, relations, skipped: [], hints, errors, warnings, excluded,
             summary: { alerts: entities.filter(e => e.kind === 'alert').length, recovered: recoveredCount, byRule, byKind: countBy(entities.map(e => e.kind)), relations: countBy(relations.map(r => r.type)), mergedPairs, excludedEvents } };
  }
  function relationRuleType(mapping, from, dflt) { const r = relationRule(mapping, from); return r ? (r.enabled === false ? '' : r.type) : (dflt || ''); }

  const CONVERT = { cmdb: convertCmdb, log: convertLog, metric: convertMetric, trace: convertTrace, alert: convertAlert };
  function convert(source, S, sub, settings, last) {
    const result = CONVERT[source](S, sub, settings, last), keys = new Set();
    const error = (object, text) => result.errors.push({level:'error', type:'mapping', object, text});
    for (const e of result.entities) {
      const k = JSON.stringify([e.kind, e.key]);
      if (!hasVal(e.key) || /[{}]/.test(e.key)) error(e.kind, '缺少业务键或存在未解析的模板变量 ' + (e.key || ''));
      if (source === 'cmdb' && keys.has(k)) error(e.kind, '不同设备生成了相同业务键 ' + e.key);
      keys.add(k);
      if (!e.idOnly && !(cr(settings).providers[e.kind] || []).includes(source)) error(e.kind, '合成规则未配置该来源');
      if (e.kind === 'application' && !e.idOnly && source === 'cmdb' && !hasVal(e.fields.app_code) &&
        M.mappableFields(e.kind).some(f => f.name === 'app_code')) error(e.kind, '应用必须有 app_code');
    }
    for (const r of result.relations) {
      if (!M.isLegalPair(r.srcKind,r.type,r.dstKind)) error(r.type, '模型不支持这组关系端点');
    }
    return result;
  }
  const relationKey = r => JSON.stringify([r.srcKind,r.srcKey,r.type,r.dstKind,r.dstKey]);
  function missingValue(type) {
    if (type === 'json_array') return [];
    if (type === 'json_object') return {};
    if (type === 'string') return '';
  }

  // ---------- 解释：一条候选的每个值取自哪里（界面“转换预览”用）----------
  // 统一形状 { name, label, value, origin, from, raw, note }
  //   origin：path 候选路径 | key 业务键 | raw 原始值 | derived 派生 | template 模板 | fixed 固定值 | none 这个来源不提供
  //   from：取值的位置（命中的候选路径、桶键、标签名、规则）；raw：原始记录里的值；note：为什么是这个值
  const SRC_LABEL = { cmdb: 'CMDB', log: '日志', metric: '指标', trace: 'Trace', alert: '夜莺' };
  const labelOf = (kind, name) => (M.mappableFields(kind).find(x => x.name === name) || {}).label || '';
  // 程序生成的字段：实体 ID 由工作空间、环境、实体类型、业务键算出
  function generatedOf(kind, key, settings, source, providers) {
    return { id: entityId(settings.workspace, settings.environment, kind, key), idInput: pyList([settings.workspace, settings.environment, kind, key]),
             domain: settings.domain, entityType: `${settings.domain}.${kind}`, environment: settings.environment, source, observed_sources: SOURCE_ORDER.filter(x => providers.includes(x)),
             keepAlive: (cr(settings).keepAlive || {})[kind], method: 'Update' };
  }
  function explainCmdbEntity(S, sub, settings, device) {
    const mapping = sub.mapping, cl = classify(device, mapping), kind = cl.kind;
    const rec = deviceRecord(S, device);
    const kr = kind === 'service' ? null : evalKeyRule(keyRuleOf(mapping, kind), rec, settings);
    const svc = kind === 'service' ? cmdbServiceKey(S, sub, settings, device) : null;
    const key = kind === 'service' ? (svc ? svc.key : '') : (kr ? kr.key : '');
    const fields = ((mapping.fields || {})[kind] || []).map(entry => {
      const paths = fieldPaths(entry), exists = paths.some(p => pathExists(S, device, p)), first = paths.find(p => pathExists(S, device, p)), r = resolve(S, device, paths);
      let origin = 'none', from = paths.join('、'), raw, note, value = text(r.value);
      if (hasVal(r.value)) {
        origin = 'path'; from = r.path; raw = getPath(device, r.path);
        note = paths.length > 1 ? `候选路径按顺序取第一个有值的，命中 ${r.path}` : '';
      } else if (!exists) {
        const bad = paths.map(p => pathFormErrorFor(S, device, p)).filter(Boolean);
        note = (bad.length ? `候选路径的写法不对：${bad[0]}` : `设备所属模型“${device.model_name}”在 CMDB 里没有“${labelOf(kind, entry.name)}”这个字段`) + `，同步后是空字符串${entry.required ? '；它是必填字段，本轮不合成、不写入' : ''}`;
      } else {
        origin = 'path'; from = first; raw = getPath(device, first);
        note = entry.required ? '必填字段没有值，本轮不合成、不写入' : '设备有这个字段但没有填值，写入时是空字符串';
      }
      // 服务的 service_key：归一后的服务名就是业务键
      if (kind === 'service' && entry.name === 'service_key' && hasVal(r.value)) {
        value = serviceKey(value, settings);
        if (value !== text(r.value)) note = `按别名表归一：${text(r.value)} → ${value}`;
      }
      return { name: entry.name, label: labelOf(kind, entry.name), value, origin, from, raw, note, required: !!entry.required };
    });
    const keyNote = kind !== 'service' ? 'CMDB 设备的数字 id，前面加 cmdb:'
      : svc ? '字段映射里 service_key 的候选路径取到的服务名，经别名表归一；日志、指标、Trace 里同名的服务和它是同一个实体'
      : '取不到服务名，算不出业务键，这台设备本轮不合成、不写入';
    return { kind, kindLabel: M.kindLabel(kind), rule: cl.rule, key, keyNote, fields, generated: key ? generatedOf(kind, key, settings, 'cmdb', ['cmdb']) : null };
  }
  function explainCmdbRelation(S, sub, settings, rel, kindOf, keyOf) {
    const ctx = cmdbContext(S), mapping = sub.mapping, c = sub.connection;
    const [id, type, src, dst] = rel;
    const nameOf = x => (ctx.byId.get(x) || {}).name || String(x);
    const base = { id, type, typeName: ctx.rtypeName.get(type) || type, src, dst, srcName: nameOf(src), dstName: nameOf(dst) };
    const noKey = x => kindOf.has(x) && !keyOf.has(x);
    if (noKey(src) || noKey(dst)) return Object.assign(base, { outcome: 'skipped', reason: '服务取不到业务键', detail: `设备 ${noKey(src) ? src : dst} 归为服务但取不到服务名，这台设备本轮不合成` });
    const s = keyOf.has(src), d = keyOf.has(dst);
    if (!s || !d) return Object.assign(base, { outcome: 'skipped', reason: '另一端不在采集范围内', detail: `设备 ${s ? dst : src} 不在采集范围内` });
    const rule = relationRule(mapping, 'cmdbRelation:' + type);
    const mapped = rule ? rule.type : '';
    if (!mapped) return Object.assign(base, { outcome: 'skipped', reason: '关系类型没有映射', detail: `CMDB 关系类型 ${type} 没有对应 UModel 关系类型` });
    const sk = kindOf.get(src), dk = kindOf.get(dst);
    if (!M.isLegalPair(sk, mapped, dk)) return Object.assign(base, { outcome: 'skipped', reason: '端点组合不合法', detail: `${M.kindLabel(sk)} → ${M.kindLabel(dk)} 不是 ${mapped} 的合法端点` });
    const evRule = ((rule.attrs || {}).evidence_url) || {};
    return Object.assign(base, { outcome: 'mapped', mapped, srcKind: sk, dstKind: dk, srcKey: keyOf.get(src), dstKey: keyOf.get(dst),
      fields: [{ name: 'evidence_url', label: '证据地址', value: fillTemplate(evRule.template || '', { url: c.url, source_device_id: src, target_device_id: dst, relation_id: id }), origin: 'template', from: evRule.template || '',
                 note: '{url} 是 CMDB 地址，{source_device_id}、{target_device_id}、{relation_id} 取自这条关系' }] });
  }
  // 日志、指标、Trace 的服务实体候选
  function keyFromName(src, sub) {
    const rule = keyRuleOf(sub.mapping, 'service');
    const p = (rule && rule.paths || [])[0] || '';
    if (src === 'log') return `聚合桶的键 ${p}`;
    if (src === 'metric') return `标签 ${p.startsWith('tag.') ? p.slice(4) : p}`;
    if (src === 'alert') return `标签 ${p.startsWith('tag:') ? p.slice(4) : p}`;
    return 'Jaeger 的服务名';
  }
  function explainService(src, name, sub, settings) {
    const key = serviceKey(name, settings), rawName = String(name).trim(), mapping = sub.mapping;
    const fromName = keyFromName(src, sub);
    const rules = ((cr(settings).fields || {}).service) || {};
    const fields = M.mappableFields('service').map(f => {
      const entry = fieldEntry(mapping, 'service', f.name) || {};
      let value = '', origin = 'none', from = '', raw, note = '';
      const mode = entry.mode || '';
      if (mode === 'key' || mode === 'rawKey') {
        value = mode === 'key' ? key : rawName; origin = 'raw'; from = fromName; raw = rawName;
        if (mode === 'key') note = cr(settings).aliases && cr(settings).aliases[rawName] ? `别名归一：${rawName} → ${key}` : '原始服务名，去首尾空格';
        else note = '原始服务名';
      } else if (mode === 'derived') {
        value = derivedValue(entry.derived || f.name, { key, fromCmdb: false, settings }); origin = 'derived';
        from = f.name === 'identity_status' ? '全局设置的服务名单' : '派生';
        note = value === 'mapped' ? '归一后的名字在名单里' : '归一后的名字不在名单里';
      } else if (mode === 'derived') {
        value = derivedValue(entry.derived || f.name, { key, fromCmdb: false, settings }); origin = 'derived';
        from = '全局设置的服务名单';
        note = value === 'mapped' ? '归一后的名字在名单里' : '归一后的名字不在名单里';
      } else {
        const rule = rules[f.name] || {};
        if (rule.mode === 'source' && rule.source === 'cmdb') { from = '只取 CMDB'; note = `${SRC_LABEL[src]}不提供这个字段：CMDB 有这台设备时由合成阶段填上，否则是空字符串`; }
        else if (rule.mode === 'perSource') { const o = f.name.slice('service_name_'.length); from = `${SRC_LABEL[o]}子系统提供`; note = `这个字段由${SRC_LABEL[o]}子系统填，${SRC_LABEL[src]}不写`; }
        else if (rule.mode === 'derived') { value = derivedValue(rule.derived, { key, fromCmdb: false, settings }); origin = 'derived'; from = '全局设置的服务名单'; note = value === 'mapped' ? '归一后的名字在名单里' : '归一后的名字不在名单里'; }
        else { from = '不提供'; note = `${SRC_LABEL[src]}不提供这个字段`; }
      }
      if (entry.required && !hasVal(value)) note = '开了必填，但取不到值，试算会报错。' + note;
      return { name: f.name, label: f.label, value, origin, from, raw, note, required: !!entry.required };
    });
    const relations = [];
    const dsRule = relationRule(mapping, 'serviceHasDataset');
    const dsKind = entityTypeFor(mapping, src === 'log' ? 'fieldCaps' : src === 'metric' ? 'series' : 'sampleTraces');
    if (dsRule && dsRule.type && dsRule.enabled !== false && dsKind) relations.push({ type: dsRule.type, side: 'out', otherKind: dsKind, otherKey: datasetKeyOf(src, sub), note: src === 'log' ? '映射配置里开启了 has_dataset：每个进入转换的服务连到日志数据集' : `固定产生：每个进入转换的服务连到${SRC_LABEL[src]}数据集` });
    const m = membership(key, src, settings);
    if (m) relations.push({ type: m.relation.type, side: 'in', otherKind: m.relation.srcKind, otherKey: m.relation.srcKey, note: `归一后的名字在名单里，并且设置了应用设备 ${cr(settings).applicationCmdbId}：服务挂到这个应用下` });
    return { kind: 'service', kindLabel: M.kindLabel('service'), key, rawName, fields, relations, generated: generatedOf('service', key, settings, src, [src]) };
  }
  function explainDataset(src, sub, settings, S) {
    const c = sub.connection, key = datasetKeyOf(src, sub);
    const mapping = sub.mapping, dsKind = entityTypeFor(mapping, src === 'log' ? 'fieldCaps' : src === 'metric' ? 'series' : 'sampleTraces') || 'dataset';
    const fixed = (name, value, note) => ({ name, label: labelOf(dsKind, name), value, origin: 'fixed', from: '固定值', note });
    let fields;
    if (src === 'log') fields = [
      { name: 'display_name', label: '名称', value: c.indexPattern, origin: 'fixed', from: '连接设置的索引模式', note: '整个索引模式一个数据集' },
      fixed('dataset_kind', 'log', ''), fixed('model_name', observeSetName('metric_set'), ''), { name: 'endpoint', label: '端点', value: c.url, origin: 'fixed', from: '连接地址', note: '' },
      { name: 'fields', label: '字段', value: S.log.fields, origin: 'raw', from: '字段能力表', note: `${Object.keys(S.log.fields).length} 个字段，取字段能力表全量` },
      { name: 'metric_names', label: '指标名', value: '', origin: 'none', from: '', note: '日志数据集没有指标名' }];
    else if (src === 'metric') fields = [
      { name: 'display_name', label: '名称', value: (mapping.params || {}).datasetName, origin: 'fixed', from: '映射配置的数据集名称', note: '' },
      { name: 'fields', label: '字段', value: unique(S.metric.rows.flatMap(r => Object.keys(r).filter(k => k !== '__name__'))).sort().reduce((o, k) => { o[k] = { type: 'string' }; return o; }, {}), origin: 'raw', from: 'series 行的标签键', note: '每个标签键记为文本类型' },
      { name: 'metric_names', label: '指标名', value: unique(S.metric.rows.map(r => r.__name__)).filter(n => /^[a-zA-Z_:][a-zA-Z0-9_:]*$/.test(n || '')).sort(), origin: 'raw', from: 'series 行的指标名', note: '排序显示' },
      { name: 'endpoint', label: '端点', value: c.url, origin: 'fixed', from: '连接地址', note: '' }, fixed('dataset_kind', 'metric', ''), fixed('model_name', observeSetName('metric_set'), '')];
    else fields = [fixed('display_name', 'service-traces', ''), fixed('dataset_kind', 'trace', ''), fixed('model_name', observeSetName('metric_set'), ''),
      { name: 'endpoint', label: '端点', value: c.url, origin: 'fixed', from: '连接地址', note: '' },
      { name: 'fields', label: '字段', value: '', origin: 'none', from: '', note: 'Trace 数据集不写字段清单' }, { name: 'metric_names', label: '指标名', value: '', origin: 'none', from: '', note: 'Trace 数据集没有指标名' }];
    return { kind: dsKind, kindLabel: M.kindLabel(dsKind), key, fields, generated: generatedOf(dsKind, key, settings, src, [src]) };
  }
  function traceEdgeFields(e, sub) {
    const c = sub.connection;
    return { call_count: e.count, evidence_kind: 'span_parent_child', window_start: sub.dataTime - c.lookbackSeconds, window_end: sub.dataTime, sampled: true,
             interaction_kind: e.health === e.count ? 'health_check' : (e.health ? 'mixed' : 'unclassified'), health_check_count: e.health,
             evidence_trace_ids: e.evidence, evidence_routes: e.routes, last_interaction_time: Math.min(sub.dataTime, e.last) };
  }
  const EDGE_NOTES = {
    call_count: ['调用次数', 'raw', '采样的 span', e => `采样里 ${e.src} → ${e.dst} 的 CHILD_OF 调用 ${e.count} 次`],
    evidence_kind: ['证据类型', 'fixed', '固定值', () => '依赖聚合为空，调用关系由采样的 trace 推导'],
    window_start: ['窗口起点', 'derived', '采集时刻 − 回看窗口', () => ''],
    window_end: ['窗口终点', 'derived', '采集时刻', () => ''],
    sampled: ['来自采样', 'fixed', '固定值', () => ''],
    interaction_kind: ['交互类型', 'derived', '健康检查标记', e => `${e.health} / ${e.count} 次调用命中标记：全部命中是 health_check，部分是 mixed，没有是 unclassified`],
    health_check_count: ['健康检查次数', 'raw', '采样的 span', () => '路由或操作名包含健康检查标记的调用次数'],
    evidence_trace_ids: ['证据 trace', 'raw', '采样的 trace', () => '最多 5 个'],
    evidence_routes: ['证据路由', 'raw', '采样的 span', () => '最多 5 个，每个截 200 字符'],
    last_interaction_time: ['最近交互时间', 'raw', '最后一个 span 的时间', () => '不晚于采集时刻'],
  };
  function explainTraceEdge(e, sub, settings) {
    const values = traceEdgeFields(e, sub);
    const fields = Object.keys(values).map(k => ({ name: k, label: EDGE_NOTES[k][0], value: values[k], origin: EDGE_NOTES[k][1], from: EDGE_NOTES[k][2], note: k === 'window_start' ? `${sub.connection.lookbackSeconds} 秒的回看窗口` : EDGE_NOTES[k][3](e) }));
    return { src: e.src, dst: e.dst, srcKey: serviceKey(e.src, settings), dstKey: serviceKey(e.dst, settings), fields };
  }
  function explainAlertEpisode(S, sub, settings, group) {
    const c = sub.connection, head = alertHead(group), recs = group.filter(alertRecovered), recovered = recs.length > 0;
    const { svc, hit, combo } = alertService(S, sub, head);
    const key = alertKey(head);
    const fields = ((sub.mapping.fields || {}).alert || []).map(f => {
      const value = alertValue(f, head, svc, recovered, S, c);
      let origin = f.mode || 'none', from = '', raw, note = '';
      if (f.mode === 'paths') {
        const hit = alertFirstPath(head, f.paths);
        from = `记录字段 ${(f.paths || []).join('、')}`; raw = alertRaw(head, hit);
        note = f.name === 'severity' ? '数字 1、2、3 写成文本' : (f.name === 'trigger_time' || f.name === 'recover_time') ? '整数秒；未恢复时 recover_time 写 0' : f.name === 'display_name' && !hasVal(raw) ? '没有规则名称时回退为 alert-<事件 id>' : '';
        if ((f.paths || []).length > 1) note = `${note ? note + '；' : ''}候选路径按顺序取第一个有值的，命中 ${hit}`;
      } else if (f.mode === 'block') { from = '记录字段 tags 解析'; raw = combo[0]; note = `${combo[0].length} 个标签键`; }
      else if (f.mode === 'derived') { from = '派生'; note = (f.derived || f.name) === 'alertStatus' ? 'is_recovered 为 1 或 recover_time 非零时为 recovered，否则 active' : '命中服务标签为 service_label，否则 unmatched'; }
      else if (f.mode === 'template') { from = `模板 ${f.template}`; note = '{url} 是夜莺地址，{lifecycle} 取 his，{id} 是事件 id'; }
      else note = '没有配置取值方式，写入时是空字符串';
      return { name: f.name, label: labelOf('alert', f.name), value, origin, from, raw, note, required: !!f.required };
    });
    return { kind: entityTypeFor(sub.mapping, 'episode') || 'alert', kindLabel: M.kindLabel(entityTypeFor(sub.mapping, 'episode') || 'alert'), key, head, group, recovered, size: group.length, ruleId: head[1], ruleName: head[2], svc, hitLabel: hit, fields, generated: generatedOf(entityTypeFor(sub.mapping, 'episode') || 'alert', key, settings, 'alert', ['alert']) };
  }

  // ---------- 合成：通用算法，参数来自合成规则（sync-engine.md 第 4 节、model-adaptation.md 第 4 节） ----------
  function compose(results, settings, workspace) {
    const c = cr(settings), domain = settings.domain, env = settings.environment;
    const groups = new Map(), rels = new Map(), lineage = {}; const elements = [];
    for (const src of SOURCE_ORDER) {
      const r = results[src]; if (!r) continue;
      if (r.elements) elements.push(...r.elements);
      for (const e of r.entities) {
        const gk = JSON.stringify([e.kind,e.key]);
        let g = groups.get(gk);
        if (!g) groups.set(gk, g = { kind: e.kind, key: e.key, providers: new Set(), times: {}, fulls: new Map(), names: {} });
        g.providers.add(src); g.times[src] = r.observedAt;
        if (e.idOnly) continue;
        if (!g.fulls.has(src)) g.fulls.set(src, e);
        if (hasVal(e.fields['service_name_' + src])) g.names['service_name_' + src] = e.fields['service_name_' + src];
      }
      for (const rel of r.relations) {
        const id = relationKey(rel);
        let x = rels.get(id);
        if (!x) rels.set(id, x = { srcKind: rel.srcKind, srcKey: rel.srcKey, type: rel.type, dstKind: rel.dstKind, dstKey: rel.dstKey, providers: new Set(), times: {}, cand: null });
        x.providers.add(src); x.times[src] = r.observedAt; if (!x.cand) x.cand = rel;
      }
    }
    const ordered = set => SOURCE_ORDER.filter(s => set.has(s));
    const latest = times => Math.max(...Object.values(times));
    const keepAliveOf = kind => { const ka = c.keepAlive || {}; return ka[kind] !== undefined ? ka[kind] : (ka.default !== undefined ? ka.default : 86400); };
    // 按合成规则把一组同键候选合成一条完整记录；只写模型为这类实体声明的字段，取不到值的写空字符串
    function composedFields(g) {
      const rules = (c.fields || {})[g.kind] || {};
      const out = {};
      const fromRule = (rule, fname) => {
        if (!rule || rule.mode === 'source') {
          if (rule && rule.source) { const cand = g.fulls.get(rule.source); if (cand && hasVal(cand.fields[fname])) return cand.fields[fname]; return ''; }
          const first = firstFull(g);
          const cand = first !== undefined ? g.fulls.get(first) : null;
          return cand && hasVal(cand.fields[fname]) ? cand.fields[fname] : '';
        }
        if (rule.mode === 'key') return g.key;
        if (rule.mode === 'perSource') return g.names[fname] || '';
        if (rule.mode === 'derived') return derivedValue(rule.derived, { key: g.key, fromCmdb: g.fulls.has('cmdb'), settings });
        return '';
      };
      for (const f of M.mappableFields(g.kind)) {
        const rule = rules[f.name] || rules['*'] || null;
        let v = fromRule(rule, f.name);
        if (!hasVal(v) && rule && rule.fallback) v = fromRule(rule.fallback, f.name);
        const value = hasVal(v) ? v : missingValue(f.type);
        if (value !== undefined) out[f.name] = value;
        const id = entityId(workspace, env, g.kind, g.key);
        const owner = rule && rule.mode === 'perSource' ? f.name.replace('service_name_', '') :
          rule && rule.mode === 'source' && rule.source ? rule.source : firstFull(g);
        const origin = !hasVal(v) ? '缺失处理' : rule && ['derived','key'].includes(rule.mode) ? '派生 · ' + rule.mode :
          rule && rule.fallback && !hasVal(fromRule(rule,f.name)) ? '回退 · ' + rule.fallback.mode : owner;
        (lineage[id] ||= {})[f.name] = origin;
      }
      return out;
    }
    function entity(g, source, fields) {
      const t = latest(g.times), id = entityId(workspace, env, g.kind, g.key);
      return Object.assign({ __domain__: domain, __entity_type__: `${domain}.${g.kind}`, __entity_id__: id, __category__: 'entity', __method__: 'Update',
                             __first_observed_time__: t, __last_observed_time__: t, __keep_alive_seconds__: keepAliveOf(g.kind), id,
                             environment: env, source, observed_sources: ordered(g.providers) }, fields);
    }
    const entities = [];
    const all = Array.from(groups.values());
    const firstFull = g => (c.providers[g.kind] || SOURCE_ORDER).find(src => g.fulls.has(src));
    // 输出顺序：应用、服务、其余实体，来源内的顺序不变
    for (const g of all) {
      if (!g.fulls.size || g.kind !== 'application') continue; // 只有 ID 候选（如派生关系给出的应用）不落成实体
      entities.push(entity(g, firstFull(g), composedFields(g)));
    }
    for (const g of all) { if (g.fulls.size && g.kind === 'service') entities.push(entity(g, firstFull(g), composedFields(g))); }
    for (const g of all) { if (g.fulls.size && g.kind !== 'application' && g.kind !== 'service') entities.push(entity(g, firstFull(g), composedFields(g))); }
    const ids = new Set(entities.map(e => e.__entity_id__));
    const relKey = relationKey;
    const idOf = (kind, key) => entityId(workspace, env, kind, key);
    const relations = []; const dangling = [];
    for (const x of rels.values()) {
      const sid = idOf(x.srcKind, x.srcKey), did = idOf(x.dstKind, x.dstKey);
      if (!ids.has(sid) || !ids.has(did)) { dangling.push(x); continue; }
      const t = latest(x.times), provider = ordered(x.providers)[0];
      relations.push(Object.assign({ __src_domain__: domain, __src_entity_type__: `${domain}.${x.srcKind}`, __src_entity_id__: sid,
                                     __dest_domain__: domain, __dest_entity_type__: `${domain}.${x.dstKind}`, __dest_entity_id__: did,
                                     __relation_type__: x.type, __category__: 'entity_link', __method__: 'Update',
                                     __first_observed_time__: t, __last_observed_time__: t, __keep_alive_seconds__: keepAliveOf(x.type),
                                     source: provider, environment: env }, x.cand.fields, { __key: relKey(x) }));
    }
    entities.forEach(e => { e.__key = kindOfRecord(e) + '|' + e.id; });
    return { entities, relations, elements, dangling, lineage,
             counts: { entities: countBy(entities.map(kindOfRecord)), relations: countBy(relations.map(r => r.__relation_type__)),
                       servicesMultiSource: Array.from(groups.values()).filter(g => g.kind === 'service' && g.providers.size > 1).length } };
  }

  // ---------- 与上一轮比对：只有观测时间不同的记录不算变化 ----------
  const VOLATILE = ['__first_observed_time__', '__last_observed_time__'];
  function canonical(v) {
    if (Array.isArray(v)) return v.map(canonical);
    if (!v || typeof v !== 'object') return v;
    return Object.fromEntries(Object.keys(v).sort().map(k => [k,canonical(v[k])]));
  }
  function compareFields(old, record, changed) {
    for (const field of new Set([...Object.keys(old), ...Object.keys(record)])) {
      if (VOLATILE.includes(field) || field === '__key') continue;
      if (JSON.stringify(canonical(old[field])) !== JSON.stringify(canonical(record[field])))
        changed.push({ record, field, from:old[field], to:record[field] });
    }
  }
  function diff(current, previous) {
    if (!previous) return null;
    const before = new Map(previous.entities.map(e => [e.__key, e])), beforeRel = new Map(previous.relations.map(r => [r.__key, r]));
    const added = [], removed = [], changed = [];
    for (const e of current.entities) {
      const old = before.get(e.__key); before.delete(e.__key);
      if (!old) added.push(e);
      else compareFields(old, e, changed);
    }
    for (const r of current.relations) {
      const old = beforeRel.get(r.__key); beforeRel.delete(r.__key);
      if (!old) added.push(r);
      else compareFields(old, r, changed);
    }
    for (const e of before.values()) removed.push(e);
    for (const r of beforeRel.values()) removed.push(r);
    return { added, removed, changed };
  }

  // ---------- 写入批次：先实体后关系，每批 batch_size 条 ----------
  function batches(total, size) { return total === 0 ? [] : Array.from({ length: Math.ceil(total / size) }, (_, i) => ({ index: i + 1, count: Math.min(size, total - i * size) })); }

  return { entityId, relationKey, missingValue, SOURCE_ORDER, KIND_LABEL, hasVal, text, unique, serviceKey, identityStatus, membership, placeholdersOf, fillTemplate,
           cr, entityMapOf, entityTypeFor, keyRuleOf, fieldEntry, relationRule, datasetKeyOf, serviceLabelKeys, metricServiceLabel,
           cmdbContext, classify, cmdbFieldStat, pathExists, resolve, fieldPaths, convert, compose, diff, batches, countBy, kindOfRecord,
           cmdbServiceKey, cmdbKeysOf, pathFormError, pathFormErrorFor, explainCmdbEntity, explainCmdbRelation, explainService, explainDataset, explainTraceEdge, explainAlertEpisode, groupAlerts, alertKey, alertHead, alertRecovered, traceEdgeFields };
});
