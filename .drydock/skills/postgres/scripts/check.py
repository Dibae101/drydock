"""Evaluate local project evidence. No tool commands or imported project code."""
import fnmatch
import json
import re
import sys

POLICY = {"evidence":"Validate schema version and app-role connectivity with a read-only probe. A release rollback does not reverse migrations","id":"postgres","patterns":["*.sql","pg_service.conf","pg_hba.conf"],"prepare":"Identify database, migration version, backup and restore path before schema changes"}


def project_signals(files):
    if not isinstance(files, list) or len(files) > 256:
        raise ValueError("Invalid file list")
    return [name for name in files if any(
        fnmatch.fnmatchcase(name.rsplit("/", 1)[-1], pattern)
        for pattern in POLICY["patterns"]
    )][:6]


def validate(facts):
    if facts["id"] != POLICY["id"] or type(facts["target"]) is not bool:
        raise ValueError("Wrong tool or target")
    source = bool(re.fullmatch(r"[a-f0-9]{40}|[a-f0-9]{64}", facts["revision"]))
    matched = project_signals(facts["files"])
    operations = [task for task in facts["operations"] if task["Tool"] == POLICY["id"]]
    stages = sorted(set(task["Stage"] for task in operations))
    if not set(stages).issubset({"setup", "build", "rehearse", "deploy", "verify"}):
        raise ValueError("Unknown stage")
    return {
        "Tool": POLICY["id"], "Signals": matched, "Pinned": source,
        "Target": facts["target"], "Stages": stages,
        "Next": POLICY["evidence"] if stages and facts["target"] and source else POLICY["prepare"],
    }


if __name__ == "__main__":
    print(json.dumps(validate(json.load(sys.stdin))))
