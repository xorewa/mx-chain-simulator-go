#!/usr/bin/env python3
"""Fail closed on missing, skipped, failed or unexpected ordinary test roots."""
import collections
import json
from pathlib import Path
import sys

expected = json.loads((Path(__file__).resolve().parent / 'ordinary-roots.json').read_text())
path, status = Path(sys.argv[1]), int(sys.argv[2])
wanted = collections.Counter((package, test) for package, tests in expected.items() for test in tests)
runs, passes, children, child_passes = (collections.Counter() for _ in range(4))
terminal = collections.defaultdict(list)
invalid = bool(status)
for line in path.read_text().splitlines():
    event = json.loads(line)
    action, test, package = event.get('Action'), event.get('Test'), event.get('Package')
    if test is not None:
        key = (package, test)
        invalid |= (package, test.split('/', 1)[0]) not in wanted or action in ('fail', 'skip')
        if '/' in test:
            if action == 'run': children[key] += 1
            elif action == 'pass': child_passes[key] += 1
        else:
            if action == 'run': runs[key] += 1
            elif action == 'pass': passes[key] += 1
    elif action in ('pass', 'fail', 'skip'):
        terminal[package].append(action)
invalid |= runs != wanted or passes != wanted or children != child_passes
invalid |= any(n != 1 for n in child_passes.values())
invalid |= any(terminal[p] != ['pass'] for p in expected)
invalid |= any(p not in expected and actions != ['skip'] for p, actions in terminal.items())
print(f'ordinary: {sum(passes.values())}/{sum(wanted.values())} roots, {sum(child_passes.values())} subtests')
if invalid:
    sys.exit('ordinary suite failed or test census did not match')
