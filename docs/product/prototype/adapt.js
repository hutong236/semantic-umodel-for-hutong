/* adapt.js：aiops 的默认映射与合成规则、示例模型 B 的映射示例。
   结构见 docs/product/model-adaptation.md 第 3、4、5 节；aiops 的字段取值见 subsystem-fields.md。
   换模型 = 换这里的映射与合成规则，engine.js 不改。 */
window.ADAPT = (function () {
  'use strict';

  // 业务键的两种常配：CMDB 设备是 cmdb:{id} 模板；服务是候选路径加别名归一
  const cmdbKey = { mode: 'template', template: 'cmdb:{id}' };
  const serviceKeyOf = paths => ({ mode: 'paths', paths, normalize: true });

  // 字段映射里三处通用的行：CMDB 设备的识别与通用字段
  const cmdbField = (name, paths, required) => ({ name, required: !!required, mode: 'paths', paths });
  const cmdbBase = () => [
    cmdbField('cmdb_id', ['id']), cmdbField('display_name', ['name']), cmdbField('status', ['status']),
    cmdbField('owner', ['field_values.owner']), cmdbField('department', ['field_values.department']), cmdbField('version', ['field_values.version']),
  ];
  // 日志、指标、Trace、夜莺的服务字段：业务键、原始名和身份状态，其余由合成规则决定
  const svcKeyFields = () => [
    { name: 'service_key', mode: 'key', required: false }, { name: 'display_name', mode: 'key', required: false },
  ];
  const perSourceField = name => ({ name, mode: 'rawKey', required: false });
  const cmdbRelationAttrs = () => ({ evidence_url: { mode: 'template', template: '{url}/devices/{source_device_id}' } });

  // ---------- 合成规则（全局设置的“合成规则”页签） ----------
  const composeRules = {
    aiops: {
      providers: {
        application: ['cmdb'], service: ['cmdb', 'log', 'metric', 'trace', 'alert'],
        resource: ['cmdb'], dataset: ['log', 'metric', 'trace'], alert: ['alert'],
      },
      fields: {
        application: { '*': { mode: 'source', source: 'cmdb' } },
        service: {
          service_key: { mode: 'source', source: 'cmdb', fallback: { mode: 'key' } }, display_name: { mode: 'source', source: 'cmdb', fallback: { mode: 'key' } },
          cmdb_id: { mode: 'source', source: 'cmdb' }, owner: { mode: 'source', source: 'cmdb' },
          status: { mode: 'source', source: 'cmdb' }, department: { mode: 'source', source: 'cmdb' }, version: { mode: 'source', source: 'cmdb' },
          service_name_log: { mode: 'perSource' }, service_name_metric: { mode: 'perSource' },
          service_name_trace: { mode: 'perSource' }, service_name_alert: { mode: 'perSource' },
          identity_status: { mode: 'derived', derived: 'identityStatus' },
        },
        resource: { '*': { mode: 'source', source: 'cmdb' } },
        dataset: { '*': { mode: 'source' } },
        alert: { '*': { mode: 'source', source: 'alert' } },
      },
      derivedRelations: [
        // 派生关系的属性与关系映射的 attrs 同一结构，每条属性是一条字段规则
        { type: 'contains', src: { entityType: 'application', keyTemplate: 'cmdb:{application_cmdb_id}' },
          when: { keyIn: 'serviceKeys', needs: 'applicationCmdbId' }, attrs: { evidence_kind: { mode: 'const', value: 'configured_application_membership' } } },
      ],
      keepAlive: { application: 86400, service: 86400, resource: 86400, dataset: 86400, alert: 604800,
                   contains: 86400, runs_on: 86400, depends_on: 86400, has_dataset: 86400, belongs_to: 86400, calls: 86400, affects: 604800 },
      serviceKeys: ['yshop-mall', 'yshop-gateway', 'yshop-auth', 'yshop-gen', 'yshop-weixin', 'yshop-monitor', 'yshop-upms', 'yshop-umps', 'yshop-xxljob', 'yshop-h5', 'yshop-admin'],
      aliases: {}, applicationCmdbId: '54',
    },
    modelB: null, // 在文件末尾基于 aiops 派生
  };

  // ---------- 五个子系统的默认映射（aiops） ----------
  const mappingFor = {
    aiops: {
      cmdb: {
        entities: [{ record: '22', entityType: 'application' }, { record: '*', entityType: 'resource' }],
        keys: { application: cmdbKey, resource: Object.assign({}, cmdbKey), service: serviceKeyOf(['field_values.service_name']) },
        fields: {
          application: cmdbBase().concat([cmdbField('app_code', ['field_values.app_code'], true)]),
          service: cmdbBase().concat([cmdbField('service_key', ['field_values.service_name'], true)]),
          resource: cmdbBase().concat([
            cmdbField('resource_type', ['model_category']), cmdbField('hostname', ['field_values.hostname']),
            cmdbField('ip_address', ['field_values.ip_address', 'field_values.IP']),
          ]),
        },
        relations: [
          { from: 'cmdbRelation:contains', type: 'contains', attrs: cmdbRelationAttrs() },
          { from: 'cmdbRelation:runs_on', type: 'runs_on', attrs: cmdbRelationAttrs() },
          { from: 'cmdbRelation:depends_on', type: 'depends_on', attrs: cmdbRelationAttrs() },
          { from: 'cmdbRelation:belongs_to', type: 'belongs_to', attrs: cmdbRelationAttrs() },
        ],
      },
      log: {
        entities: [{ record: 'serviceBucket', entityType: 'service' }, { record: 'fieldCaps', entityType: 'dataset' }],
        keys: { service: serviceKeyOf(['key.service']), dataset: { mode: 'template', template: 'log:{index_pattern}' } },
        fields: {
          service: svcKeyFields().concat([perSourceField('service_name_log')]),
          dataset: [], // 数据集的字段是整块来源（字段能力表等），页面上只读展示
        },
        relations: [{ from: 'serviceHasDataset', type: 'has_dataset', enabled: true }],
      },
      metric: {
        entities: [{ record: 'serviceLabel', entityType: 'service' }, { record: 'series', entityType: 'dataset' }],
        keys: { service: serviceKeyOf(['tag.service_name']), dataset: { mode: 'template', template: 'metric:{dataset_name}' } },
        fields: {
          service: svcKeyFields().concat([perSourceField('service_name_metric')]),
          dataset: [],
        },
        relations: [{ from: 'serviceHasDataset', type: 'has_dataset' }],
        params: { datasetName: 'service-metrics' },
      },
      trace: {
        entities: [{ record: 'service', entityType: 'service' }, { record: 'sampleTraces', entityType: 'dataset' }],
        keys: { service: serviceKeyOf(['serviceName']), dataset: { mode: 'const', value: 'trace:service-traces' } },
        fields: {
          service: svcKeyFields().concat([perSourceField('service_name_trace')]),
          dataset: [],
        },
        relations: [
          { from: 'serviceHasDataset', type: 'has_dataset' },
          { from: 'callEdge', type: 'calls', params: { healthCheckMarkers: ['/actuator', '/health', '/readyz', '/livez', '/metrics'] } },
        ],
      },
      alert: {
        entities: [{ record: 'episode', entityType: 'alert' }, { record: 'serviceTag', entityType: 'service' }],
        keys: { alert: { mode: 'template', template: 'episode:{rule_id}:{hash}:{trigger_time}' }, service: serviceKeyOf(['tag:service_name', 'tag:service', 'tag:application']) },
        fields: {
          // 字段取值与其他来源同一套写法：候选路径用 paths 数组，事件的标签整体用 block
          alert: [
            { name: 'display_name', required: false, mode: 'paths', paths: ['rule_name'] }, { name: 'source_event_id', required: false, mode: 'paths', paths: ['id'] },
            { name: 'rule_id', required: false, mode: 'paths', paths: ['rule_id'] }, { name: 'severity', required: false, mode: 'paths', paths: ['severity'] },
            { name: 'status', required: false, mode: 'derived', derived: 'alertStatus' }, { name: 'trigger_time', required: false, mode: 'paths', paths: ['trigger_time'] },
            { name: 'recover_time', required: false, mode: 'paths', paths: ['recover_time'] }, { name: 'tags', required: false, mode: 'block', block: 'tags' },
            { name: 'evidence_url', required: false, mode: 'template', template: '{url}/alert-{lifecycle}-events/{id}' },
            { name: 'correlation_status', required: false, mode: 'derived', derived: 'correlationStatus' },
          ],
          service: svcKeyFields().concat([perSourceField('service_name_alert')]),
        },
        relations: [{ from: 'alertAffects', type: 'affects' }],
      },
    },
    modelB: null, // 在文件末尾基于 aiops 派生
  };

  // ---------- 示例模型 B 的映射示例：资源拆三类、加业务线 ----------
  mappingFor.modelB = {
    cmdb: {
      entities: [
        { record: '22', entityType: 'application' }, { record: '2', entityType: 'vm' }, { record: '5', entityType: 'dbserver' },
        { record: '19', entityType: 'k8s_cluster' }, { record: '23', entityType: 'bizline' },
        { record: '*', entityType: '' }, // 其余设备模型不转换
      ],
      keys: { application: cmdbKey, vm: Object.assign({}, cmdbKey), dbserver: Object.assign({}, cmdbKey), k8s_cluster: Object.assign({}, cmdbKey), bizline: Object.assign({}, cmdbKey), service: serviceKeyOf(['field_values.service_name']) },
      fields: {
        application: cmdbBase().concat([cmdbField('app_code', ['field_values.app_code'], true)]),
        service: cmdbBase().concat([cmdbField('service_key', ['field_values.service_name'], true)]),
        // 每类只配模型声明过的字段：模型没有的字段配了映射，就绪层体检会报错
        vm: [cmdbField('cmdb_id', ['id']), cmdbField('display_name', ['name']), cmdbField('status', ['status']), cmdbField('owner', ['field_values.owner']), cmdbField('department', ['field_values.department']),
             cmdbField('hostname', ['field_values.hostname']), cmdbField('ip_address', ['field_values.ip_address', 'field_values.IP']), cmdbField('os_version', ['field_values.os_version'])],
        dbserver: [cmdbField('cmdb_id', ['id']), cmdbField('display_name', ['name']), cmdbField('status', ['status']), cmdbField('owner', ['field_values.owner']),
                   cmdbField('db_type', ['field_values.db_type']), cmdbField('version', ['field_values.version']), cmdbField('port', ['field_values.port'])],
        k8s_cluster: [cmdbField('cmdb_id', ['id']), cmdbField('display_name', ['name']),
                      cmdbField('cluster_name', ['field_values.cluster_name']), cmdbField('k8s_version', ['field_values.k8s_version']), cmdbField('node_count', ['field_values.node_count'])],
        bizline: [cmdbField('cmdb_id', ['id']), cmdbField('display_name', ['name']),
                  cmdbField('app_code', ['field_values.app_code']), cmdbField('business', ['field_values.business']), cmdbField('importance', ['field_values.importance'])],
      },
      relations: [
        { from: 'cmdbRelation:contains', type: 'contains', attrs: cmdbRelationAttrs() },
        { from: 'cmdbRelation:runs_on', type: 'runs_on', attrs: cmdbRelationAttrs() },
        { from: 'cmdbRelation:belongs_to', type: 'belongs_to', attrs: cmdbRelationAttrs() },
        { from: 'cmdbRelation:depends_on', type: '' }, // 模型 B 没有 depends_on 的关系元素，不映射
      ],
    },
    // 服务、数据集、告警在模型 B 里同名同字段，四个观测子系统的映射沿用 aiops
    log: JSON.parse(JSON.stringify(mappingFor.aiops.log)),
    metric: JSON.parse(JSON.stringify(mappingFor.aiops.metric)),
    trace: JSON.parse(JSON.stringify(mappingFor.aiops.trace)),
    alert: JSON.parse(JSON.stringify(mappingFor.aiops.alert)),
  };

  composeRules.modelB = JSON.parse(JSON.stringify(composeRules.aiops));
  composeRules.modelB.providers = {
    application: ['cmdb'], service: ['cmdb', 'log', 'metric', 'trace', 'alert'],
    vm: ['cmdb'], k8s_cluster: ['cmdb'], dbserver: ['cmdb'], bizline: ['cmdb'], dataset: ['log', 'metric', 'trace'], alert: ['alert'],
  };
  composeRules.modelB.fields = Object.assign({}, composeRules.modelB.fields, {
    vm: { '*': { mode: 'source', source: 'cmdb' } }, k8s_cluster: { '*': { mode: 'source', source: 'cmdb' } },
    dbserver: { '*': { mode: 'source', source: 'cmdb' } }, bizline: { '*': { mode: 'source', source: 'cmdb' } },
  });
  delete composeRules.modelB.fields.resource;
  composeRules.modelB.keepAlive = Object.assign({}, composeRules.modelB.keepAlive, { vm: 86400, k8s_cluster: 86400, dbserver: 86400, bizline: 86400 });
  delete composeRules.modelB.keepAlive.resource;

  function clone(o) { return JSON.parse(JSON.stringify(o)); }
  return {
    composeRules,
    mappingFor,
    defaultComposeRules: modelId => clone(composeRules[modelId] || composeRules.aiops),
    defaultMapping: (modelId, src) => clone((mappingFor[modelId] || mappingFor.aiops)[src]),
  };
})();
