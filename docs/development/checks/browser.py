from playwright.sync_api import sync_playwright
from pathlib import Path

with sync_playwright() as p:
    b = p.chromium.launch()
    page = b.new_page(viewport={"width": 1440, "height": 900})
    page.set_default_timeout(6000)
    errs = []
    urls = []
    page.on("pageerror", lambda e: (print("ERROR", str(e)), errs.append(str(e))))
    page.route("http**/*", lambda r: (urls.append(r.request.url), r.abort())[-1])
    url = (Path.cwd() / "docs/product/prototype/index.html").as_uri() + "?demo=1"
    page.goto(url)

    def act(a):
        return page.locator('[data-action="' + a + '"]')

    def nav(route):
        page.goto(url + "#/" + route)
        page.wait_for_function(
            "route => APP.uiRoute.page===route", arg=route.split("/")[0]
        )
        page.wait_for_timeout(80)

    page.locator(".platform-metrics").wait_for()
    assert page.evaluate("APP.state.runs[0].composed.entities.length") == 557
    print(page.locator("main").inner_text()[:132])
    for route in [
        "results",
        "versions",
        "quality",
        "settings/workspace",
        "settings/compose",
        "settings/model",
        "sync",
        "sync/1",
    ] + [
        s + "/" + r
        for s in ["cmdb", "log", "metric", "trace", "alert"]
        for r in ["discover", "collect", "mapping", "input"]
    ]:
        nav(route)
        if route.endswith("mapping"):
            page.locator('[data-action="map-tab"][data-tab="rel"]').click()
        if route.endswith("input"):
            act("single-trial").click()
            assert act("write").is_disabled()
            assert page.evaluate("APP.state.trial[APP.uiRoute.page].diff===null")
            act("trial").click()
            assert act("write").is_enabled()
    nav("alert/mapping")
    page.locator('[data-action="map-tab"][data-tab="rel"]').click()
    page.locator('select[data-bind="relations.0.type"]').select_option("")
    act("save-mapping").click()
    act("save-config-confirm").click()
    nav("alert/input")
    act("trial").click()
    assert page.evaluate("APP.state.trial.alert.relations.length") == 0
    nav("versions")
    page.locator("tr").filter(has_text="告警").filter(has_text="映射配置").last.locator(
        "button"
    ).click()
    act("restore-config").click()
    nav("settings/compose")
    act("rotate-provider").first.click()
    nav("versions")
    page.locator("tr").filter(has_text="合成规则").last.locator("button").click()
    act("restore-config").click()
    nav("results")
    page.get_by_text("电子商城", exact=True).first.click()
    page.get_by_text("yshop-mall", exact=True).first.click()
    page.wait_for_timeout(140)
    print(page.locator("main").inner_text()[:140])
    nav("sync")
    for fail in ["partial", "unknown"]:
        act("toggle-demo-menu").click()
        act("simulate-batch").select_option(fail)
        page.locator("main h1").click()
        act("sync-now").click()
        act("sync-confirm").click()
        act("review-run").wait_for()
        assert page.evaluate("APP.state.runs[0].conclusion") == fail
        assert page.evaluate('APP.state.runs.find(r=>r.conclusion==="written").id') == 1
        assert (
            page.evaluate("APP.state.runs[0].write.batches.filter(b=>b.ok).length")
            == 10
        )
        for i in range(2):
            act("review-run").click()
            page.locator("#proof").fill("测试目标核查记录")
            act("record-review").click()
        nav("sync")
    act("set-workspace").select_option("demo")
    assert page.evaluate("APP.state.runs.length") == 0
    act("set-workspace").select_option("ymall-test")
    assert page.evaluate("APP.state.runs.length") == 3
    act("toggle-demo-menu").click()
    act("demo-model").locator("..").click()
    nav("sync")
    assert act("sync-now").is_disabled()
    page.goto(url + "&fixture=business#/overview")
    page.wait_for_function("APP.S.fixture===true")
    print(page.locator("main").inner_text()[:132])
    assert page.evaluate("APP.state.runs[0].composed.entities.length") == 558
    act("toggle-demo-menu").click()
    act("set-role").select_option("viewer")
    assert act("set-workspace").is_disabled()
    print("errors", errs, "network", urls)
    assert not errs + urls
    b.close()
