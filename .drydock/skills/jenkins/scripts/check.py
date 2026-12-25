"""Compare redacted, typed Jenkins observations. Never contact a controller."""
import json
import sys


def evaluate(data):
    policy = data["policy"]
    observed = data["observed"] or {}
    checks = []

    def check(name, expected, actual, valid):
        status = "unknown" if actual is None else ("passed" if valid else "failed")
        checks.append(dict(ID=name, Expected=str(expected),
                           Actual="" if actual is None else str(actual), Status=status))

    for key, wanted in (("Version", policy["Version"]), ("Job", policy["Job"]),
                        ("Result", "SUCCESS"), ("Checkout", data["revision"])):
        value = observed.get(key) or None
        check(key, wanted, value, value == wanted)

    number = observed.get("Number") or None
    check("Number", "positive", number, number and number > 0)
    passed = observed.get("Passed")
    check("Passed", ">= " + str(policy["MinTests"]), passed,
          passed is not None and passed >= policy["MinTests"])
    failed = observed.get("Failed")
    check("Failed", 0, failed, failed == 0)

    if not policy["TestsOnly"]:
        artifact = observed.get("Artifact") or None
        wanted = data["artifact"] or None
        check("Artifact", wanted or "receipt digest", artifact if wanted else None,
              artifact == wanted)

    return {"Schema": "jenkins/v1", "Checks": checks}


if __name__ == "__main__":
    json.dump(evaluate(json.load(sys.stdin)), sys.stdout)
