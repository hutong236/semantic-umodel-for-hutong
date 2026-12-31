// 从项目根目录执行 node --test docs/development/checks/prototype.test.js
const {test} = require('node:test');
const assert = require('node:assert/strict');
global.window=global;
for (const file of ['data','adapt','model']) require('../../product/prototype/'+file);
const E=require('../../product/prototype/engine');
const fixture=require('../../product/prototype/business-fixture');
function graph(model='aiops',sample=SAMPLE,adjust=()=>{}) {
  MODEL.setActiveModel(model);
  const settings=MODEL.defaultSettings(), subs=MODEL.defaultSubsystems(sample.collectedAt);
  adjust(settings,subs);
  const sources=Object.fromEntries(E.SOURCE_ORDER.map(s=>[s,E.convert(s,sample,subs[s],settings)]));
  assert.deepEqual(Object.values(sources).flatMap(x=>x.errors),[]);
  const g=E.compose(sources,settings,settings.workspace);
  assert.equal(g.dangling.length,0);
  const app=g.entities.find(e=>e.display_name==='电子商城');
  const edges=t=>g.relations.filter(r=>r.__relation_type__===t);
  const services=edges('contains').filter(r=>r.__src_entity_id__===app.id).map(r=>r.__dest_entity_id__);
  const datasets=new Set(edges('has_dataset').filter(r=>services.includes(r.__src_entity_id__)).map(r=>r.__dest_entity_id__));
  const alerts=edges('affects').filter(r=>services.includes(r.__dest_entity_id__));
  return {g,sources,services,datasets,alerts};
}
test('原始快照和业务可达性',()=>{
  const {g,sources,services,datasets,alerts}=graph();
  assert.deepEqual([g.entities.length,g.relations.length,services.length,datasets.size,alerts.length],[557,573,10,3,0]);
  assert.deepEqual([SAMPLE.alert.events.length,g.counts.entities.alert,g.counts.relations.affects],[1056,533,523]);
  assert.deepEqual([sources.cmdb.entities.length,sources.cmdb.relations.length,sources.cmdb.skipped.length],[7,7,1]);
});
test('ID-01 实体 ID 与 umodel-model.md 第 7 节七组向量逐字节一致',()=>{
  // workspace=ymall、environment=prod；期望值抄自文档，不从引擎反推
  const vectors=[
    ['application','cmdb:54','0f597b3349a35192a0f5439db2fe0558'],
    ['service','yshop-mall','09b8876149a55f0ab669e7a37c861d48'],
    ['service','yshop-gateway','0457c7cc2f565f019f52a67618e54bf2'],
    ['resource','cmdb:60','43a55cb814f851c5b9db8ada20f8d848'],
    ['resource','cmdb:59','90a90748c048567ea4bea7ac38f4c949'],
    ['dataset','metric:service-metrics','90d9640ed4615dd58cfb06f9a6bd789a'],
    ['dataset','log:app-log-*','d1e6294d6c9e5b5a9c59787316ae0503'],
  ];
  for (const [kind,key,id] of vectors) assert.equal(E.entityId('ymall','prod',kind,key),id,kind+'/'+key);
  // 中文与非 ASCII 原样进入序列化；<> & 不转义（与参考工程一致，期望值同 testdata/id-vectors.json 的 html-chars 向量）
  assert.equal(E.entityId('ymall','prod','dataset','log:电子商城-日志'),'94a8905480345128a9c0962fbfadd2eb');
  assert.equal(E.entityId('ymall','prod','service','<>&'),'13c187f15d1e5a3fac41dc04549805cd');
  assert.notEqual(E.entityId('ymall-test','prod','service','yshop-mall'),E.entityId('ymall','prod','service','yshop-mall'));
});
test('独立补充样本只新增一条可达业务告警',()=>{
  const {g,alerts}=graph('aiops',fixture(SAMPLE));
  assert.deepEqual([g.entities.length,g.relations.length,alerts.length,SAMPLE.alert.events.length],[558,574,1,1056]);
  assert.equal(g.entities.find(e=>e.id===alerts[0].__src_entity_id__).source_event_id,'900001');
});
test('示例 B 拆分类别后不输出不合法的 CMDB 边',()=>{
  const {g,sources}=graph('modelB');
  assert.deepEqual([g.entities.length,g.relations.length,sources.cmdb.skipped.length],[557,566,8]);
});
test('提供方顺序及字段证据',()=>{
  const {g}=graph('aiops',SAMPLE,st=>st.composeRules.providers.service.reverse());
  const mall=g.entities.find(e=>e.service_key==='yshop-mall');
  assert.equal(mall.source,'trace');
  assert.equal(g.lineage[mall.id].service_name_metric,'metric');
});
test('显式不映射与关闭开关',()=>{
  const {g}=graph('aiops',SAMPLE,(_,s)=>{
    s.alert.mapping.relations[0].type='';
    s.trace.mapping.relations.find(r=>r.from==='callEdge').enabled=false;
    s.log.mapping.relations[0].type='';
  });
  assert.equal(g.counts.relations.affects,undefined);
  assert.equal(g.counts.relations.calls,undefined);
  assert.equal(g.counts.relations.has_dataset,18);
});
test('业务键未知变量、重复键均阻断',()=>{
  const st=MODEL.defaultSettings(),sub=MODEL.defaultSubsystems(1).cmdb;
  for (const template of ['cmdb:{unknown}','same']) {
    sub.mapping.keys.resource.template=template;
    assert.ok(E.convert('cmdb',SAMPLE,sub,st).errors.length);
  }
});
test('关系端点类型、字段删除和保活进入差异',()=>{
  const x={srcKey:'x',type:'r',dstKind:'t',dstKey:'d'};
  assert.notEqual(E.relationKey({...x,srcKind:'a'}),E.relationKey({...x,srcKind:'b'}));
  const rec={__key:'x',__keep_alive_seconds__:5,__last_observed_time__:7,tags:{a:1,b:2}};
  const now={entities:[rec],relations:[]};
  const before={entities:[{...rec,__keep_alive_seconds__:6,__last_observed_time__:1,deleted:'old',tags:{b:2,a:1}}],relations:[]};
  assert.deepEqual(E.diff(now,before).changed.map(c=>c.field).sort(),['__keep_alive_seconds__','deleted']);
});
test('缺失值与恢复判定',()=>{
  assert.equal(E.hasVal(false)&&E.hasVal(0)&&!E.hasVal('   '),true);
  assert.deepEqual(['string','time','json_array','json_object'].map(E.missingValue),['',undefined,[],{}]);
  const a=[1,1,'r',1,1,10,12], b=[2,1,'r',1,0,10,0];
  assert.equal(E.alertHead([a,b]),a);
  assert.equal(E.alertHead([b,a]),a);
});
