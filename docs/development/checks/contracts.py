import json, re, sqlite3, subprocess, yaml
from pathlib import Path
from jsonschema import Draft4Validator, FormatChecker

p = Path("docs/development")
d = yaml.safe_load((p / "openapi.yaml").read_text())
schemas = d["components"]["schemas"]


def validator(name):
    return Draft4Validator(
        {"$ref": "#/components/schemas/" + name, "components": d["components"]},
        format_checker=FormatChecker(),
    )


n = 0
for name, s in schemas.items():
    if "example" in s:
        validator(name).validate(s["example"])
        n += 1
print("Schema examples:", n)
for name, x in zip(
    ["Accepted", "Run", "Error"],
    re.findall(r"```json\n(.*?)\n```", (p / "03-api.md").read_text(), re.S),
    strict=True,
):
    validator(name).validate(json.loads(x))
validator("Lineage").validate(
    json.loads(
        re.search(
            r"```json\n(.*?)\n```", (p / "02-database.md").read_text(), re.S
        ).group(1)
    )
)
for name, x in zip(
    ["TrialInput", "SyncInput"],
    re.findall(r"```http.*?\n\n(.*?)\n```", (p / "03-api.md").read_text(), re.S),
    strict=True,
):
    validator(name).validate(json.loads(x))
print("Markdown examples: 6")
for name, x in [
    ("SyncInput", dict(entry="input", confirm_workspace="y")),
    ("SyncInput", dict(entry="manual", confirm_workspace="y", sources=["cmdb"])),
    ("Selection", {"include_device_ids": []}),
    ("TrialInput", {"sources": []}),
    (
        "Schedule",
        dict(
            enabled=True,
            sync_interval_seconds=30,
            sync_retry_count=0,
            sync_retry_delay_seconds=60,
        ),
    ),
    ("ValueRule", dict(mode="template")),
    ("SecretInput", dict(password="123")),
    ("DraftInput", dict(mode="copy", base_fingerprint="abc")),
    # FieldOwner 按 mode 分支：缺必带属性、带不属于该分支的属性、回退超过一层均被拒
    ("FieldOwner", dict(mode="derived")),
    ("FieldOwner", dict(mode="const")),
    ("FieldOwner", dict(mode="template")),
    ("FieldOwner", dict(mode="key", source="cmdb")),
    ("FieldOwner", dict(mode="perSource", derived="identityStatus")),
    (
        "FieldOwner",
        dict(mode="source", fallback=dict(mode="key", fallback=dict(mode="key"))),
    ),
]:
    assert not validator(name).is_valid(x), (name, x)
print("Invalid cases rejected: 14")
# FieldOwner 的合法形态：原型默认规则用到的五种写法都通过，且恰好命中一个分支
def branches(name):
    return [
        Draft4Validator(
            {"$ref": f"#/components/schemas/{name}/oneOf/{i}", "components": d["components"]},
            format_checker=FormatChecker(),
        )
        for i in range(len(schemas[name]["oneOf"]))
    ]


owner_branches = branches("FieldOwner")
n = 0
for x in [
    dict(mode="source", source="cmdb"),
    dict(mode="source"),
    dict(mode="source", source="cmdb", fallback=dict(mode="key")),
    dict(mode="perSource"),
    dict(mode="derived", derived="identityStatus"),
]:
    validator("FieldOwner").validate(x)
    assert sum(b.is_valid(x) for b in owner_branches) == 1, x
    n += 1
assert not validator("FieldFallback").is_valid(
    dict(mode="source", fallback=dict(mode="key"))
), "FieldFallback 不允许再出现 fallback"
print("FieldOwner valid shapes:", n)
for path, items in d["paths"].items():
    for meth, obj in items.items():
        if meth != "get" and obj["x-roles"]:
            assert any(x.get("$ref", "").endswith("CSRF") for x in obj["parameters"])
        if "202" in obj["responses"]:
            assert {s.get("$ref", "").split("/")[-1] for s in obj["parameters"]} >= {
                "Revision",
                "Idem",
                "CSRF",
            }
print("HTTP guards: pass")
conn = sqlite3.connect(":memory:", isolation_level=None)
print(sqlite3.sqlite_version)
conn.executescript((p / "001-init.sql").read_text())
sql = conn.execute
reject = []


def bad(stmt):
    try:
        sql(stmt)
    except sqlite3.IntegrityError as e:
        reject.append(str(e))
    else:
        raise AssertionError(stmt)


sql(
    "insert into targets(id,endpoint,workspace,environment,domain,active,created_at) values('t','url','w','prod','d',1,1),('u','url','v','prod','d',0,1)"
)
bad("update targets set active=1 where id='u'")
bad("update targets set workspace='z' where id='u'")
sql("update targets set locked_at=3 where id='t'")
bad("update targets set domain='q' where id='t'")
bad("insert into schedules(target_id,interval_seconds) values('t',59)")
bad("insert into schedules(target_id) values('missing')")
base = "insert into runs(id,target_id,kind,trigger_type,revision,context,status,phase,created_at) values"
sql(base + "('r','t','sync','manual',1,'{}','queued','queued',1)")
bad(base + "('r2','u','trial','manual',1,'{}','running','convert',1)")
bad("update runs set context='[]'")
sql("insert into run_outputs values('t','r','graph','a','json',x'7b7d')")
bad("insert into baselines values('t','r')")
sql(
    "update runs set status='succeeded',phase='finish',write_state='complete',finished_at=2"
)
sql("insert into baselines values('t','r')")
bad("delete from run_outputs where run_id='r'")
bad("update run_outputs set content=x'00' where run_id='r'")
bad("update baselines set target_id='u'")
bad("update runs set status='failed',write_state='none'")
sql(base + "('r2','t','sync','manual',1,'{}','running','write',4)")
sql("insert into run_outputs values('t','r2','graph','b','json',x'7b7d')")
bad(
    "insert into write_batches(run_id,seq,kind,state,request_key,digest,planned) values('r2',1,'entities','accepted','k','d',3)"
)
sql(
    "insert into write_batches(run_id,seq,kind,state,request_key,digest,planned,confirmed) values('r2',1,'entities','accepted','k','d',3,3)"
)
sql(
    "update runs set status='partial',phase='finish',write_state='partial',finished_at=5 where id='r2'"
)
bad("update baselines set run_id='r2'")
bad(
    "insert into write_batches(run_id,seq,kind,state,request_key,digest,planned) values('r2',1,'entities','accepted','k','d',3)"
)
bad("insert into config_versions values('t',1,'mapping','cmdb','','{}',null,1)")
sql("insert into snapshots values('a','t','cmdb',1,1,'[]','{}',x'00',1)")
bad("insert into snapshots values('b','t','cmdb',1,2,'[]','{}',x'00',1)")
sql("begin immediate")
sql("update snapshots set current=0")
sql("insert into alert_cursors values('t',1,10,11)")
sql("rollback")
assert (
    sql("select current from snapshots").fetchone()[0] == 1
    and not sql("select * from alert_cursors").fetchall()
)
# New lifecycle constraints. Runs with the wrong target must fail even without a competing job.
sql("insert into users values('admin','admin','test','admin',1,1,1,1)")
bad(base + "('inactive','u','trial','manual',1,'{}','running','convert',1)")
bad(base + "('stale','t','trial','manual',2,'{}','running','convert',1)")
bad("insert into schedules(target_id,enabled,next_at) values('u',1,100)")
sql("insert into schedules(target_id,enabled,next_at) values('t',1,100)")
sql(
    "insert into config_versions values('t',1,'settings','','','{}',null,1),('t',1,'schedule','','','{}',null,1)"
)
bad("insert into config_versions values('t',1,'settings','','','{}',null,1)")
bad("update write_batches set state='unknown' where run_id='r2'")
bad("insert into run_outputs values('t','r2','sample','a','json',x'00')")
bad("delete from runs where id='r2'")
bad("insert into run_reviews values('u','r2',1,'inspect','E',null,'admin',6)")
bad("insert into run_reviews values('t','r2',1,'close','E',null,'admin',6)")
sql("insert into run_reviews values('t','r2',1,'inspect','E',null,'admin',6)")
bad("insert into run_reviews values('t','r2',2,'close','E','r','admin',6)")
sql(base + "('r3','t','sync','manual',1,'{}','running','write',7)")
bad("update targets set active=0 where id='t'")
sql(
    "update runs set status='succeeded',write_state='complete',finished_at=8 where id='r3'"
)
sql("insert into run_reviews values('t','r2',2,'close','E','r3','admin',9)")
bad("update run_reviews set evidence='new'")
bad("insert into run_reviews values('t','r2',3,'inspect','E',null,'admin',10)")
ins = "insert into quality_issues(target_id,id,source,code,object_key,path,message,level,execution_revision,first_run,last_run,updated_at) values"
bad(ins + "('u','i','log','rule','obj','p','test','error',1,'r','r',4)")
sql(ins + "('t','i','log','rule','obj','p','test','error',1,'r','r',4)")
bad("update quality_issues set state='ignored',version=2,reason='test'")
bad("update quality_issues set state='resolved'")
sql("update quality_issues set state='resolved',version=2")
sql("update targets set active=0 where id='t'")
assert sql("select enabled,next_at from schedules where target_id='t'").fetchone() == (
    0,
    None,
)
assert sql("select count(*) from sqlite_master where type='table'").fetchone()[0] == 21
assert sql("pragma user_version").fetchone()[0] == 1
assert len(d["paths"]) == 52 and sum(map(len, d["paths"].values())) == 65
assert not validator("ReviewInput").is_valid({"action": "close", "evidence": "  "})
assert not validator("Restore").is_valid({"component": "connection", "revision": 1})
assert not validator("Disposition").is_valid({"action": "ignore", "reason": "x"})
for path, ops in d["paths"].items():
    for method, op in ops.items():
        if method != "get" and op["operationId"] not in {"logout", "changePassword"}:
            assert "viewer" not in op["x-roles"]
        refs = {x.get("$ref", "").split("/")[-1] for x in op.get("parameters", [])}
        if op["operationId"] == "setMapping":
            assert {"Revision", "SnapshotMatch", "ModelMatch"} <= refs
        if op["operationId"] == "setComposition":
            assert {"Revision", "ModelMatch"} <= refs

assert (
    sql("pragma integrity_check").fetchall() == [("ok",)]
    and not sql("pragma foreign_key_check").fetchall()
)
print("SQLite constraints:", len(reject), "rollback: ok")
# The prototype's shipped default rules must satisfy the contract schemas.
script = """
global.window = global;
for (const f of ['data', 'adapt', 'model']) require('./docs/product/prototype/' + f);
const out = {};
for (const id of ['aiops', 'modelB']) {
  MODEL.setActiveModel(id);
  const s = MODEL.defaultSettings(), subs = MODEL.defaultSubsystems(SAMPLE.collectedAt);
  out[id] = {composition: s.composeRules,
    mappings: Object.fromEntries(Object.entries(subs).map(([k, v]) => [k, v.mapping]))};
}
process.stdout.write(JSON.stringify(out));
"""
rules = json.loads(subprocess.check_output(["node", "-e", script], text=True))
n = 0
for cfg in rules.values():
    validator("Composition").validate(cfg["composition"])
    n += 1
    for m in cfg["mappings"].values():
        validator("Mapping").validate(m)
        n += 1
print("Prototype default rules:", n)
links = 0
for md in [Path("README.md"), *Path("docs").rglob("*.md")]:
    for href in re.findall(r"\]\(([^)]+)\)", md.read_text()):
        if "://" not in href:
            assert (md.parent / href.split("#")[0]).exists(), (md, href)
        links += 1
print("Links:", links)
