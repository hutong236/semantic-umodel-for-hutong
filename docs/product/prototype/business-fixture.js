// 独立验收夹具，不更改 data.js 或默认页面的数据。
(function (root) {
  function withBusinessAlert(sample) {
    const alert = sample.alert;
    const tags = [['service_name'], {service_name: 'yshop-mall'}];
    const event = [900001, 900001, '验收样例 · 商城请求超时', 2, 0,
      sample.collectedAt - 120, 0, 'fixture-mall-001', 1, alert.tagCombos.length];
    return {...sample, fixture: true, alert: {...alert,
      events: [...alert.events, event], tagCombos: [...alert.tagCombos, tags]}};
  }
  if (typeof module === 'object') module.exports = withBusinessAlert;
  else {
    const query = new URLSearchParams(location.search);
    if (query.get('demo') === '1' && query.get('fixture') === 'business')
      root.SAMPLE = withBusinessAlert(root.SAMPLE);
  }
})(globalThis);
