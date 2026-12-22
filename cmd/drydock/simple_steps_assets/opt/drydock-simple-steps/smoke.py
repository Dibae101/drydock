import json
import re
import urllib.request
import uuid
base = "http://127.0.0.1:18083"
def get(path, method="GET", data=None):
    q = urllib.request.Request(base+path, data=json.dumps(data).encode() if data is not None else None, method=method, headers={"Content-Type": "application/json"})
    with urllib.request.urlopen(q, timeout=8) as r:
        assert r.status in (200, 201)
        return r.read(), r.headers.get_content_type()
page, mime = get("/")
assert mime=="text/html"
asset = re.search(rb'src="(/assets/[^"]+\.js)"', page)
assert asset
script, mime = get(asset.group(1).decode())
assert len(script)>100 and "javascript" in mime
workspace = json.loads(get("/api/workspace")[0])
assert workspace["workspace_root"]=="/workspace"
name = "Drydock-smoke-" + uuid.uuid4().hex
created = json.loads(get("/api/projects","POST",{"name":name})[0])
identifier = created["id"]
assert re.fullmatch(r"[A-Za-z0-9_-]+",identifier)
try:
    assert any(p["id"]==identifier for p in json.loads(get("/api/projects")[0]))
finally:
    get("/api/projects/"+identifier,"DELETE")
assert not any(p["id"]==identifier for p in json.loads(get("/api/projects")[0]))
print("PASS: Simple Steps frontend assets, workspace API, project create/read/delete, and fixture cleanup.")
