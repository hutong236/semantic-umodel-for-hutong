/* 公共页面。只读本地样本，操作状态随刷新重置。 */
(function (A) {
  'use strict';
  const {M,S,E,esc,btn,clone,fmtFull} = A;
  const go = (text,to) => btn(text,'go',{size:'sm',data:{to}});
  const table = (names,rows) => '<div class="table-wrap">'+A.table(names.map(label=>({label})),rows)+'</div>';
  const row = cells => '<tr>'+cells.map(c=>'<td>'+c+'</td>').join('')+'</tr>';
  const panel = (title,html) => `<section class="card"><h2>${title}</h2>${html}</section>`;
  const current = () => A.state.runs.find(r=>r.conclusion==='written');
  const needsReview = r => ['partial','unknown'].includes(r.conclusion) && !r.closed;
  const empty = text => `<div class="empty">${text}</div>`;
  A.sections = {overview:'运行总览',results:'合成结果',quality:'数据质量',versions:'配置历史'};
  A.runContext = () => ({workspace:A.state.settings.workspace,environment:A.state.settings.environment,
    model:M.activeModelId,batchSize:A.state.settings.batchSize,revision:A.state.executionRevision||1});
  A.verdict = r => ({written:'已写入',partial:'部分写入',unknown:'结果未知','not-written':'未写入'})[r.conclusion];
  A.on('simulate-batch',el=>{ A.state.ui.batchFailure=el.value; A.render(); });
  A.batchPlan = (c,eb,rb,modelCheck,failure) => {
    const batches = c.elements.map(()=>({kind:'model',count:1})).concat(eb,rb);
    const stop = failure ? Math.min(11,batches.length) : Infinity;
    batches.forEach((b,i)=>{
      b.seq=i+1;
      b.state=b.seq<stop?'accepted':b.seq>stop?'planned':failure==='unknown'?'unknown':'rejected';
      b.ok=b.state==='accepted';
    });
    return {batches,modelCheck,elements:c.elements.length,ok:!failure,failed:stop,
      result:failure==='partial' && stop===1?'not-written':failure};
  };
  A.batchPanel = run => {
    const w=run.write;
    const rows=w.batches.map(b=>row([b.seq,({entities:'实体',relations:'关系',model:'模型'})[b.kind],b.count,
      A.badge(({accepted:'已确认',planned:'未发送',rejected:'拒绝',unknown:'未知'})[b.state],b.ok?'ok':b.state==='planned'?'':'err')]));
    const checks=(run.checks||[]).map(x=>`<p>${esc(x)}</p>`).join('');
    const action=run.checks?.length?'结案':'记录核查';
    return `<p>${esc(w.modelCheck)} · 已确认 ${w.batches.filter(b=>b.ok).length} / ${w.batches.length} 批</p>`+
      (w.ok ? go('查看结果','#/results/'+run.id)+' '+btn('下载本轮写入的完整数据','download-round',{data:{id:run.id},disabled:!A.can('trial')}) :
        A.alertBox('warn',A.verdict(run),'请按批次核对远端记录，后续同步不会撤销已生效的写入。'))+
      table(['序号','内容','计划条数','回执'],rows)+checks+
      (needsReview(run)?btn(action,'review-run',{data:{id:run.id},disabled:!A.can('write')}):run.closed?A.badge('已结案','ok'):'');
  };
  A.on('review-run',el=>{
    const run=A.findRun(el.dataset.id);
    if (!A.can('write') || !needsReview(run)) return;
    const title=run.checks?.length?'结案':'记录核查';
    A.modal({title,body:'<p>填写回读范围、结果及残留处置依据。不要填入凭据。原始结论保持不变。</p><input id="proof" maxlength="1000" aria-label="核查依据">',
      actions:[{label:'取消',action:'modal-close'},{label:title,action:'record-review',data:{id:run.id},primary:true}]});
  });
  A.on('record-review',el=>{
    const run=A.findRun(el.dataset.id),proof=document.getElementById('proof').value.trim();
    if (!proof) return A.toast('需要核查依据','err');
    if (!A.can('write') || !needsReview(run)) return;
    run.closed=!!run.checks?.length;
    (run.checks ||= []).push((run.closed?'结案 · ':'核查 · ')+proof);
    A.closeModal(); A.render();
  });
  A.pages.overview=()=>{
    const st=A.state, cfg=st.settings, base=current(), latest=st.runs[0], graph=base?.composed;
    const pending=st.runs.filter(needsReview);
    const cards=[['基线实体',graph?.entities.length],['基线关系',graph?.relations.length],['启用来源',A.enabledSources().length],['待核查',pending.length]];
    const rows=M.subsystems.map(src=>{
      const sub=st.subs[src.id],ready=sub.status==='collected',status=sub.collectError?'采集失败':ready?'已有快照':sub.status==='configured'?'待采集':'待配置';
      return row([esc(src.title),st.enabled[src.id]?'启用':'停用',A.badge(status,sub.collectError?'err':ready?'ok':''),fmtFull(sub.dataTime),
        base?.convert[src.id]?.entities.length ?? '—',go('发现','#/'+src.id+'/discover')+' '+(ready?go('映射','#/'+src.id+'/mapping'):'')]);
    });
    return A.pageHead('运行总览',[esc(cfg.workspace),esc(cfg.environment),esc(M.activeModel.title),cfg.scheduleEnabled?'模拟调度 · '+cfg.intervalSeconds+' 秒':'调度暂停'],
      go('调度设置','#/settings/schedule')+' '+go('同步记录','#/sync'))+
      (st.ui.modelOffline?A.alertBox('error','线上模型不可读','只允许查看缓存和试算。'):'')+
      (latest && latest.conclusion!=='written'?A.alertBox('warn','最近一次同步 · '+A.verdict(latest),esc(latest.reason)+' '+go('查看详情','#/sync/'+latest.id)):'')+
      pending.map(r=>A.alertBox('warn','第 '+r.id+' 轮待核查',go('核对批次','#/sync/'+r.id))).join('')+
      `<div class="platform-metrics">${cards.map(([n,v])=>`<div class="card"><span class="muted">${n}</span><strong>${v??'—'}</strong></div>`).join('')}</div>`+
      panel('最近完整同步',base?`<p>第 ${base.id} 轮 · ${fmtFull(base.at)} · ${esc(base.model)} ${base.seeded?' · 预置演示记录':''} ${A.now()-base.at>2*cfg.intervalSeconds?A.badge('可能过期','warn'):''}</p>`+go('浏览实体与关系','#/results')+' '+go('查看质量问题','#/quality'):empty('暂无成功基线，请先试算并完成同步。'))+
      panel('来源与采集',table(['来源','状态','采集','快照时间','基线候选数','操作'],rows))+
      (A.demo?panel('验收样本',`<p>${S.fixture?'已加入一条模拟商城告警。':'默认快照中没有可从商城服务到达的告警。'} 切换会重置本页演示状态。</p><a class="btn" href="?demo=1${S.fixture?'':'&fixture=business'}#/overview">${S.fixture?'返回原始样本':'打开补充样本'}</a>`):'');
  };
  const name=e=>e.display_name||e.service_key||e.id;
  A.pages.results=r=>{
    const run=r.view?A.findRun(r.view):current();
    if (run?.conclusion!=='written') return empty('没有可显示的完整结果。')+go('查看同步','#/sync');
    const g=run.composed, byId=new Map(g.entities.map(e=>[e.id,e]));
    const path='#/results/'+run.id, entry=e=>go(esc(name(e)),path+'/'+e.id);
    const head=A.pageHead('合成结果',[esc(run.workspace),esc(run.environment),'第 '+run.id+' 轮',fmtFull(run.at),S.fixture?'补充验收样本':'原始样本'],go('运行详情','#/sync/'+run.id));
    if (r.extra) {
      const e=byId.get(r.extra);
      if (!e) return head+empty('未找到此实体')+go('返回列表',path);
      const edges=g.relations.filter(x=>x.__src_entity_id__===e.id || x.__dest_entity_id__===e.id);
      const rows=edges.map(x=>{
        const out=x.__src_entity_id__===e.id, other=byId.get(out?x.__dest_entity_id__:x.__src_entity_id__);
        return row([out?'出向 →':'入向 ←',esc(x.__relation_type__),entry(other),esc(E.kindOfRecord(other)),esc(x.source)]);
      });
      const fields=Object.entries(e).filter(([k])=>!k.startsWith('__')).map(([k,v])=>{
        const text=typeof v==='object'?JSON.stringify(v):String(v);
        return row([esc(k),`<div class="platform-value">${esc(text)}</div>`,esc(g.lineage?.[e.id]?.[k] || '系统生成')]);
      });
      return head+go('返回列表',path)+panel(esc(name(e)),`<p class="mono">${esc(e.id)}</p>`+
        (E.kindOfRecord(e)==='service' && !edges.some(x=>x.__relation_type__==='affects')?'<p>此服务没有关联告警</p>':'')+
        (rows.length?table(['方向','关系','相邻实体','类型','来源'],rows):empty('没有关联记录')))+panel('字段来源',table(['字段','值','规则或来源'],fields));
    }
    const q=A.state.ui.resultQuery||'', matches=g.entities.filter(e=>[name(e),e.id,e.service_key,E.kindOfRecord(e)].join(' ').toLowerCase().includes(q.toLowerCase()));
    const page=Math.max(1,Math.min(A.state.ui.resultPage||1,Math.ceil(matches.length/20)));
    const rows=matches.slice((page-1)*20,page*20).map(e=>row([entry(e),esc(E.kindOfRecord(e)),esc(e.id),esc(e.source)]));
    return head+panel('实体目录',`<div class="toolbar"><input id="result-query" value="${esc(q)}" placeholder="名称、服务键、类型或 ID" aria-label="搜索实体">${btn('搜索','search-graph')} 共 ${matches.length} 个实体 · ${g.relations.length} 条关系</div>`+
      (rows.length?table(['名称','类型','ID','来源'],rows)+A.pager(matches.length,page,20,'graph-page'):empty('没有匹配的实体')));
  };
  A.on('search-graph',()=>{ A.state.ui.resultQuery=document.getElementById('result-query').value.trim(); A.state.ui.resultPage=1; A.render(); });
  A.on('graph-page',el=>{A.state.ui.resultPage=+el.dataset.page; A.render();});

  function issues() {
    const run=A.state.runs[0], list=[];
    for (const [src,c] of Object.entries(run?.convert||{})) {
      for (const x of [...c.errors,...c.warnings,...c.hints]) list.push({...x,src});
      if (c.skipped?.length) list.push({src,level:'hint',text:'跳过 '+c.skipped.length+' 条关系，检查范围和端点。'});
    }
    for (const c of run?.collect||[]) if (!c.ok) list.push({src:c.src,level:'error',text:c.reason});
    for (const e of run?.composed?.entities||[]) if (e.identity_status==='discovered')
      list.push({src:e.source,level:'hint',text:'未登记服务 · '+e.service_key,identity:true});
    return list;
  }
  A.pages.quality=()=>{
    const st=A.state, ignored=st.ignored ||= {};
    const rows=issues().map((v,i)=>{
      const key=JSON.stringify([st.executionRevision,v.src,v.object,v.text]);
      return row([esc(A.sys(v.src)?.title),A.badge(({error:'错误',warning:'警告',hint:'提示'})[v.level],v.level==='error'?'err':'warn'),
        esc(v.text),ignored[key]?'已忽略 · '+esc(ignored[key]):'待处理',
        go('定位',v.identity?'#/settings/compose':'#/'+v.src+(st.subs[v.src].collectError?'/discover':'/mapping'))+
        (v.level!=='error'?btn(ignored[key]?'重新检查':'忽略','issue-action',{size:'sm',data:{i},disabled:!A.can('trial')}):'')]);
    });
    return A.pageHead('数据质量',['最近一次运行','忽略只影响待办显示'],go('配置历史','#/versions'))+
      panel('问题清单',rows.length?table(['来源','级别','说明','状态','操作'],rows):empty('暂无可展示的问题'));
  };
  A.on('issue-action',el=>{
    const v=issues()[+el.dataset.i];
    if (!A.can('trial') || !v || v.level==='error') return;
    const key=JSON.stringify([A.state.executionRevision,v.src,v.object,v.text]);
    if (A.state.ignored[key]) { delete A.state.ignored[key]; A.render(); return; }
    A.modal({title:'忽略此问题',body:'<input id="ignore-reason" placeholder="填写原因" aria-label="忽略原因">',
      actions:[{label:'确认忽略',action:'ignore-confirm',data:{key},primary:true}]});
  });
  A.on('ignore-confirm',el=>{
    const reason=document.getElementById('ignore-reason').value.trim();
    if (!reason || !A.can('trial')) return A.toast('请填写原因','err');
    A.state.ignored[el.dataset.key]=reason; A.closeModal(); A.render();
  });
  const component=(src,part)=>src?A.sub(src)[part]:A.state.settings.composeRules;
  function snapshot(src,part) {
    return {src,part,model:M.activeModelId,at:A.now(),body:clone(component(src,part))};
  }
  A.initVersions=()=>{
    const st=A.state;
    if (st.versions) return;
    st.executionRevision=1;
    st.versions=[snapshot(null,'composition'),...E.SOURCE_ORDER.flatMap(src=>['collect','mapping'].map(p=>snapshot(src,p)))];
  };
  A.captureVersion=(sub,part)=>{
    A.initVersions();
    const st=A.state, src=sub?E.SOURCE_ORDER.find(k=>A.sub(k)===sub):null;
    const next=snapshot(src,part), prior=st.versions.find(v=>v.src===src && v.part===part && v.model===next.model);
    if (JSON.stringify(prior?.body)===JSON.stringify(next.body)) return;
    st.versions.unshift({...next,revision:++st.executionRevision});
  };
  // 设置页未保存的修改离页撤销，保留实例级用户及工作空间目录。
  A.stageSettings=()=>{
    const st=A.state;
    if (!['compose','schedule','workspace','data'].includes(A.uiRoute.view) || st.settingsBefore) return;
    st.settingsBefore={view:A.uiRoute.view,settings:clone(st.settings),enabled:clone(st.enabled)};
  };
  A.discardSettings=()=>{
    const st=A.state, old=st.settingsBefore;
    if (!old) return;
    const {users,workspaces}=st.settings;
    st.settings={...old.settings,users,workspaces};
    st.enabled=old.enabled;
    st.settingsBefore=null;
  };
  A.on('rotate-provider',el=>{
    if (A.state.settingsBefore) return A.toast('请先保存其他设置','err');
    if (!A.can('settings') || A.state.ui.modelOffline) return;
    const list=A.state.settings.composeRules.providers[el.dataset.kind];
    list.push(list.shift()); A.captureVersion(null,'composition'); A.render();
  });
  A.pages.versions=()=>{
    const rows=A.state.versions.map((v,i)=>row([v.revision||1,esc(v.model),v.src?esc(A.sys(v.src).title):'全局',
      ({composition:'合成规则',mapping:'映射配置',collect:'采集范围'})[v.part],fmtFull(v.at),
      btn('比较与恢复','compare-config',{data:{i},size:'sm'})]));
    return A.pageHead('配置历史',[esc(A.state.settings.workspace),'恢复会新增修订'],go('合成规则','#/settings/compose'))+
      panel('组件版本',table(['修订','模型','范围','组件','保存时间','操作'],rows));
  };
  const canRestore=v=>v && A.can(v.src?'cfg':'settings') && !A.state.ui.modelOffline && v.model===M.activeModelId &&
    !Object.values(A.state.subs).some(A.anyDirty) && JSON.stringify(v.body)!==JSON.stringify(component(v.src,v.part));
  A.on('compare-config',el=>{
    const v=A.state.versions[+el.dataset.i];
    const show=o=>`<pre class="platform-value">${esc(JSON.stringify(o,null,2))}</pre>`;
    A.modal({title:'配置对比 · '+esc(v.model),wide:true,body:`<div class="grid-two"><div>历史版本${show(v.body)}</div><div>当前配置${show(component(v.src,v.part))}</div></div>`+
      (canRestore(v)?'按当前样本重新校验，恢复后请重新试算。':'内容相同、模型不兼容、离线、尚有草稿或当前角色无权恢复。'),
      actions:[{label:'取消',action:'modal-close'},{label:'恢复为新版本',action:'restore-config',data:{i:el.dataset.i},disabled:!canRestore(v),primary:true}]});
  });
  A.on('restore-config',el=>{
    const v=A.state.versions[+el.dataset.i];
    if (!canRestore(v)) return;
    const sub=v.src?A.sub(v.src):null;
    if (sub) {
      const candidate={...sub,[v.part]:clone(v.body)};
      if (E.convert(v.src,S,candidate,A.state.settings).errors.length) return A.toast('当前数据校验失败','err');
      sub[v.part]=candidate[v.part];
    } else A.state.settings.composeRules=clone(v.body);
    A.captureVersion(sub,v.part); A.closeModal(); A.render();
  });
  A.reviewModel=(target,action)=>{
    if (!A.can('settings') || A.state.ui.modelOffline) return A.toast('模型离线或无权应用','err');
    A.modal({title:'复核模型草稿',body:esc(action)+'到 '+esc(target)+'。本地演示仅模拟管理员确认，不提交远端。',actions:[
      {label:'取消',action:'modal-close'},{label:'模拟确认',action:'confirm-draft',primary:true}]});
  };
  A.on('confirm-draft',()=>{A.closeModal(); A.toast('演示完成，未提交到远端');});
  A.initVersions();
  A.seed();
})(window.APP);
