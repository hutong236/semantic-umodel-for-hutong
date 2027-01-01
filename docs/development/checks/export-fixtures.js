// 导出三层测试夹具到 testdata/。从项目根目录执行：node docs/development/checks/export-fixtures.js [--check]
//
// 第 1 层 testdata/snapshot/            原型固定快照（data.js 的五个来源，模型无关）
// 第 2 层 testdata/<样本>/convert/      各来源 E.convert 的输出（候选、边、跳过、提示、错误；夜莺含 episode 分组）
// 第 3 层 testdata/<样本>/graph.json    E.compose 的输出；expected.json 是从产品文档抄录的独立期望值
//
// 约束：只写入 process.stdout；不读时钟、不访问网络、不引用绝对路径（全部相对本脚本位置解析）。
// 原型文件只在 Node vm 上下文里加载，不修改原型。--check 只比对不写文件，供 make contract 使用。
'use strict';
const fs = require('node:fs');
const path = require('node:path');
const vm = require('node:vm');
const crypto = require('node:crypto');
const { isDeepStrictEqual } = require('node:util');

const ROOT = path.resolve(__dirname, '..', '..', '..');
const PROTO = path.join(ROOT, 'docs', 'product', 'prototype');
const OUT = path.join(ROOT, 'testdata');
const PROTOTYPE_SOURCES = ['data.js', 'business-fixture.js', 'adapt.js', 'model.js', 'engine.js'];
const SOURCE_ORDER = ['cmdb', 'log', 'metric', 'trace', 'alert'];
const GENERATED_DIRS = ['snapshot', 'aiops', 'modelB', 'aiops-business'];
const COLLECTED_AT = 1798473797; // data.js 的 SAMPLE.collectedAt，固定采集时钟
const CHECK = process.argv.includes('--check');

const say = s => process.stdout.write(s + '\n');
const fail = msg => { process.stderr.write('export-fixtures: ' + msg + '\n'); process.exit(1); };
const sha256 = buf => crypto.createHash('sha256').update(buf).digest('hex');

// ---------- 在独立 vm 上下文加载原型（UMD）；时钟与随机数被禁止，保证导出确定性 ----------
const sandbox = { TextEncoder, module: { exports: {} } };
sandbox.window = sandbox;
sandbox.globalThis = sandbox;
sandbox.Date = class extends Date { static now() { throw new Error('原型读取了时钟，导出必须确定性'); } };
sandbox.Math = Object.create(Math, { random: { value() { throw new Error('原型使用了随机数，导出必须确定性'); } } });
vm.createContext(sandbox);
for (const file of PROTOTYPE_SOURCES) {
  sandbox.module = { exports: {} };
  vm.runInContext(fs.readFileSync(path.join(PROTO, file), 'utf8'), sandbox, { filename: file });
  if (file === 'business-fixture.js') vm.runInContext('__fixture = module.exports', sandbox);
  if (file === 'engine.js') vm.runInContext('__E = module.exports', sandbox);
}
// 原型对象留在上下文内，跨边界只传 JSON 文本
const json = expr => JSON.parse(vm.runInContext('JSON.stringify(' + expr + ')', sandbox));

// ---------- 期望值：从产品文档抄录，不从引擎输出反推 ----------
const EXPECTED = {
  aiops: {
    sample: 'default', model: 'aiops',
    documents: ['docs/development/04-roadmap.md 第 1 节（C-01、L-01、M-01、T-01、A-01、F-01、F-11）', 'docs/product/acceptance-scenarios.md'],
    convert: {
      cmdb: { entities: 7, relations: 7, skipped: 1, ref: 'C-01' },
      log: { input_buckets: 8, entities: 10, relations: 15, ref: 'L-01' },
      metric: { input_rows: 63, entities: 11, relations: 18, model_elements: 1, metrics_in_element: 7, ref: 'M-01' },
      trace: { entities: 11, relations: 24, calls: 7, ref: 'T-01' },
      alert: { input_events: 1056, episodes: 533, services: 2, entities: 535, relations: 523, ref: 'A-01' },
    },
    graph: {
      entities: 557, relations: 573, dangling: 0, ref: 'F-01',
      entities_by_kind: { application: 1, service: 14, resource: 6, dataset: 3, alert: 533 },
      relations_by_type: { contains: 10, runs_on: 6, belongs_to: 1, has_dataset: 26, calls: 7, affects: 523 },
    },
    reachability: { application: '电子商城', contains_services: 10, reachable_datasets: 3, reachable_alerts: 0, ref: 'F-11 默认样本' },
    a01: {
      ref: 'docs/development/04-roadmap.md 第 1 节 A-01、docs/product/acceptance-scenarios.md',
      sets: [
        { name: '固定快照', input: 'testdata/snapshot/alert.json', input_available: true, events: 1056, episodes: 533, services: 2, entities: 535, relations: 523 },
        { name: '12-28 夜莺 30 天历史实测', input: null, input_available: false, fill_at: 'M4d',
          note: '原始事件未逐条落盘；M4d 从授权测试环境只读重采或由参考工程重跑生成后再补输入', events: 1058, episodes: 534, services: 2, entities: 536, relations: 524 },
      ],
    },
  },
  modelB: {
    sample: 'default', model: 'modelB',
    documents: ['docs/product/model-adaptation.md 第 7 节', 'docs/development/04-roadmap.md 第 1 节（C-01、F-01）'],
    convert: {
      cmdb: { entities: 7, relations: 0, skipped: 8, ref: 'C-01 模型 B' },
      log: { entities: 10, relations: 15, ref: '与 aiops 相同：四个观测子系统沿用 aiops 映射' },
      metric: { entities: 11, relations: 18, ref: '与 aiops 相同' },
      trace: { entities: 11, relations: 24, calls: 7, ref: '与 aiops 相同' },
      alert: { input_events: 1056, episodes: 533, services: 2, entities: 535, relations: 523, ref: '与 aiops 相同' },
    },
    graph: {
      entities: 557, relations: 566, dangling: 0, ref: 'F-01 模型 B',
      entities_by_kind: { application: 1, service: 14, vm: 4, k8s_cluster: 1, dbserver: 1, dataset: 3, alert: 533 },
      relations_by_type: { contains: 10, has_dataset: 26, calls: 7, affects: 523 },
    },
  },
  'aiops-business': {
    sample: 'business', model: 'aiops',
    documents: ['docs/product/acceptance-scenarios.md（补充夹具）', 'docs/development/04-roadmap.md 第 1 节 F-11'],
    fixture: { file: 'docs/product/prototype/business-fixture.js', event_id: 900001, service_name: 'yshop-mall' },
    convert: {
      cmdb: { entities: 7, relations: 7, skipped: 1, ref: '只增加一条模拟事件，其余来源与默认样本相同' },
      log: { entities: 10, relations: 15, ref: '同默认样本' },
      metric: { entities: 11, relations: 18, ref: '同默认样本' },
      trace: { entities: 11, relations: 24, calls: 7, ref: '同默认样本' },
    },
    graph: { entities: 558, relations: 574, dangling: 0, ref: 'F-11 补充样本' },
    reachability: { application: '电子商城', contains_services: 10, reachable_datasets: 3, reachable_alerts: 1, alert_event_ids: ['900001'], ref: 'F-11 补充样本：恰好 1 条可达告警' },
  },
};

// ---------- 逐项断言引擎输出等于文档期望 ----------
const problems = [];
function check(label, actual, expected) {
  if (!isDeepStrictEqual(actual, expected)) problems.push(`${label} (${expected && expected.ref || ''}) 引擎输出 ${JSON.stringify(actual)}，文档期望 ${JSON.stringify(expected)}`);
}

function convertAll(sampleExpr) {
  return json(`(() => {
    const settings = MODEL.defaultSettings(), subs = MODEL.defaultSubsystems(${sampleExpr}.collectedAt);
    const sources = Object.fromEntries(__E.SOURCE_ORDER.map(s => [s, __E.convert(s, ${sampleExpr}, subs[s], settings)]));
    for (const [s, r] of Object.entries(sources)) if (r.errors.length) throw new Error(s + ' 转换报错: ' + JSON.stringify(r.errors));
    const graph = __E.compose(sources, settings, settings.workspace);
    const groups = __E.groupAlerts(${sampleExpr}, subs.alert);
    return { settings: { workspace: settings.workspace, environment: settings.environment, domain: settings.domain },
      sources, graph, episodes: Array.from(groups.groups, ([key, events]) => ({ key, events: events.map(e => e[0]) })) };
  })()`);
}

function verify(name, run) {
  const exp = EXPECTED[name], g = run.graph, s = run.sources;
  check(`${name} workspace`, run.settings.workspace, 'ymall-test');
  check(`${name} environment`, run.settings.environment, 'prod');
  check(`${name} domain`, run.settings.domain, 'aiops');
  for (const [src, want] of Object.entries(exp.convert)) {
    const r = s[src];
    for (const field of ['entities', 'relations', 'skipped']) if (field in want) check(`${name} ${src}.${field}`, r[field].length, want[field]);
    if ('calls' in want) check(`${name} ${src}.calls`, r.relations.filter(x => x.type === 'calls').length, want.calls);
    if ('episodes' in want) {
      check(`${name} ${src}.episodes`, r.entities.filter(e => e.kind === 'alert').length, want.episodes);
      check(`${name} ${src}.services`, r.entities.filter(e => e.kind === 'service').length, want.services);
    }
    if ('model_elements' in want) check(`${name} ${src}.model_elements`, [s.metric.elements.length, s.metric.elements[0].metrics.length], [want.model_elements, want.metrics_in_element]);
  }
  for (const field of ['entities', 'relations', 'dangling']) check(`${name} graph.${field}`, g[field].length, exp.graph[field]);
  if (exp.graph.entities_by_kind) check(`${name} graph.entities_by_kind`, g.counts.entities, exp.graph.entities_by_kind);
  if (exp.graph.relations_by_type) check(`${name} graph.relations_by_type`, g.counts.relations, exp.graph.relations_by_type);
  if (exp.reachability) {
    const app = g.entities.find(e => e.display_name === exp.reachability.application);
    const contains = g.relations.filter(r => r.__relation_type__ === 'contains' && r.__src_entity_id__ === app.id).map(r => r.__dest_entity_id__);
    const datasets = new Set(g.relations.filter(r => r.__relation_type__ === 'has_dataset' && contains.includes(r.__src_entity_id__)).map(r => r.__dest_entity_id__));
    const affects = g.relations.filter(r => r.__relation_type__ === 'affects' && contains.includes(r.__dest_entity_id__));
    check(`${name} 电子商城 contains 服务数`, contains.length, exp.reachability.contains_services);
    check(`${name} 电子商城可达数据集`, datasets.size, exp.reachability.reachable_datasets);
    check(`${name} 电子商城可达告警`, affects.length, exp.reachability.reachable_alerts);
    if (exp.reachability.alert_event_ids) check(`${name} 电子商城可达告警事件 ID`, affects.map(a => g.entities.find(e => e.id === a.__src_entity_id__).source_event_id), exp.reachability.alert_event_ids);
  }
}

// ---------- 生成 ----------
const outputs = new Map(); // 相对 testdata/ 的路径 -> Buffer
const put = (rel, value) => outputs.set(rel, Buffer.from(JSON.stringify(value, null, 2) + '\n', 'utf8'));
const prototypeSources = PROTOTYPE_SOURCES.map(f => ({ path: path.posix.join('docs', 'product', 'prototype', f), sha256: sha256(fs.readFileSync(path.join(PROTO, f))) }));
const recordsOf = value => { const out = {}; for (const [k, v] of Object.entries(value)) if (Array.isArray(v)) out[k] = v.length; return out; };
const manifest = (dir, extra, files) => put(path.posix.join(dir, 'manifest.json'), {
  collected_at: COLLECTED_AT, workspace: 'ymall-test', environment: 'prod', domain: 'aiops', ...extra, prototype_sources: prototypeSources, files,
});

// 第 1 层：先序列化快照，再跑引擎（convert 会在样本对象上缓存上下文）
const base = json('SAMPLE');
if (base.collectedAt !== COLLECTED_AT) fail('data.js 的 collectedAt 应为 ' + COLLECTED_AT + '，实际 ' + base.collectedAt);
for (const src of SOURCE_ORDER) put(path.posix.join('snapshot', src + '.json'), base[src]);
const business = json('__fixture(SAMPLE)');
const appendedEvents = business.alert.events.slice(base.alert.events.length);
const appendedCombos = business.alert.tagCombos.slice(base.alert.tagCombos.length);
if (!isDeepStrictEqual(business.alert.events.slice(0, base.alert.events.length), base.alert.events)) fail('补充样本应只在默认样本末尾追加事件');
put('aiops-business/snapshot.json', {
  base: '../snapshot', collected_at: COLLECTED_AT,
  note: '补充样本 = 第 1 层默认快照 + 本文件追加的一条模拟事件及其标签组合（来源 business-fixture.js）',
  alert: { events_append: appendedEvents, tag_combos_append: appendedCombos },
});

for (const [name, modelId, sampleExpr] of [['aiops', 'aiops', 'SAMPLE'], ['modelB', 'modelB', 'SAMPLE'], ['aiops-business', 'aiops', '__SAMPLE_BUSINESS']]) {
  vm.runInContext(`__SAMPLE_BUSINESS = __fixture(SAMPLE); MODEL.setActiveModel(${JSON.stringify(modelId)});`, sandbox);
  const run = convertAll(sampleExpr);
  verify(name, run);
  const exp = EXPECTED[name];
  for (const [src, want] of Object.entries(exp.convert)) {
    if ('input_buckets' in want) check(`${name} ${src}.input_buckets`, base.log.buckets24h.length, want.input_buckets);
    if ('input_rows' in want) check(`${name} ${src}.input_rows`, base.metric.rows.length, want.input_rows);
    if ('input_events' in want) check(`${name} ${src}.input_events`, base.alert.events.length, want.input_events);
  }
  if (exp.fixture) check(`${name} 补充事件`, [appendedEvents.length, appendedEvents[0][0], appendedCombos[0][1].service_name], [1, exp.fixture.event_id, exp.fixture.service_name]);
  for (const src of SOURCE_ORDER) {
    const value = Object.assign({}, run.sources[src]);
    if (src === 'alert') value.episodes = run.episodes; // 夜莺：episode 键 -> 事件 id 列表（E.groupAlerts）
    put(path.posix.join(name, 'convert', src + '.json'), value);
  }
  put(path.posix.join(name, 'graph.json'), run.graph);
  put(path.posix.join(name, 'expected.json'), Object.assign({ sample: name, collected_at: COLLECTED_AT, workspace: 'ymall-test', environment: 'prod', domain: 'aiops' }, exp));
}
if (problems.length) fail('引擎输出与文档期望不一致：\n' + problems.map(p => '  - ' + p).join('\n'));

// 清单：摘要按文件字节计算，记录数 = 文件顶层各数组的长度
function describe(dir, rels) {
  return rels.map(rel => { const buf = outputs.get(rel); return { path: rel.slice(dir.length + 1), sha256: sha256(buf), bytes: buf.length, records: recordsOf(JSON.parse(buf.toString('utf8'))) }; });
}
const listDir = dir => Array.from(outputs.keys()).filter(k => k.startsWith(dir + '/')).sort();
manifest('snapshot', { layer: 1, sample: 'default', note: '原型固定快照（data.js 的 SAMPLE，已脱敏），模型无关' }, describe('snapshot', listDir('snapshot')));
for (const [name, note] of [['aiops', 'aiops 默认模型 + 默认样本'], ['modelB', '示例模型 B + 默认样本'], ['aiops-business', 'aiops 默认模型 + 补充样本（snapshot.json 叠加在 ../snapshot 上）']]) {
  manifest(name, { layer: [2, 3], sample: EXPECTED[name].sample, model: EXPECTED[name].model, note }, describe(name, listDir(name)));
}

// ---------- 写出或比对 ----------
const walk = (dir, base) => fs.readdirSync(dir, { withFileTypes: true })
  .flatMap(e => e.isDirectory() ? walk(path.join(dir, e.name), base) : [path.relative(base, path.join(dir, e.name)).split(path.sep).join('/')]);
const onDisk = GENERATED_DIRS.flatMap(d => fs.existsSync(path.join(OUT, d)) ? walk(path.join(OUT, d), OUT) : []);
if (CHECK) {
  const diffs = [];
  for (const [rel, buf] of outputs) {
    const file = path.join(OUT, rel);
    if (!fs.existsSync(file)) diffs.push('缺少 ' + rel);
    else if (!fs.readFileSync(file).equals(buf)) diffs.push('内容不同 ' + rel);
  }
  for (const rel of onDisk) if (!outputs.has(rel)) diffs.push('多出未登记的文件 ' + rel);
  if (diffs.length) fail('夹具与导出结果不一致（运行 make fixtures 后重新提交）：\n' + diffs.map(d => '  - ' + d).join('\n'));
  say(`Fixtures check: ${outputs.size} files match`);
} else {
  let written = 0;
  for (const [rel, buf] of outputs) {
    const file = path.join(OUT, rel);
    fs.mkdirSync(path.dirname(file), { recursive: true });
    if (!fs.existsSync(file) || !fs.readFileSync(file).equals(buf)) { fs.writeFileSync(file, buf); written++; }
  }
  say(`Fixtures exported: ${outputs.size} files, ${written} written`);
}
