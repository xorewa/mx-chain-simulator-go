#!/usr/bin/env python3
"""Prepare only the exact historical workspace dependency cache; execute no case."""
import argparse
import base64
import json
import os
from pathlib import Path
import shutil

from run import ROOT, HERE, check_checkout, render_workspaces, run, sha


def workspace_snapshots(workspaces):
    return {path: path.read_bytes() for pair in workspaces.values() for path in pair}


def sum_entries(body):
    entries = {}
    for line in body.decode().splitlines():
        module, version, value = line.split()
        key = (module, version)
        if key in entries or not value.startswith('h1:'):
            raise RuntimeError('invalid or duplicate preparation checksum entry')
        if len(base64.b64decode(value[3:], validate=True)) != 32:
            raise RuntimeError('invalid preparation checksum encoding')
        entries[key] = value
    return entries


def verify_preparation_scratch(initial, workspaces):
    additions = {}
    for name, (work, sums) in workspaces.items():
        if work.read_bytes() != initial[work]:
            raise RuntimeError('preparation changed selected workspace configuration')
        before, after = sum_entries(initial[sums]), sum_entries(sums.read_bytes())
        if any(after.get(key) != value for key, value in before.items()):
            raise RuntimeError('preparation changed a committed workspace checksum')
        additions[name] = len(after.keys() - before.keys())
    return additions


def cache_commands(go, inputs, workspaces, env, result_dir):
    for name, pair in workspaces.items():
        cwd = inputs['node'] if name == 'node' else ROOT
        local_env = dict(env, GOWORK=str(pair[0]))
        # The historical checks read both complete module graphs, and their
        # compiled packages belong to the simulator workspace. Fetch those
        # package sources and the separately locked VM library, rather than
        # downloading every unrelated transitive module archive.
        commands = [('modules', ['list', '-m', '-json', 'all'])]
        if name == 'simulator':
            lock = json.loads((HERE / 'historical-fixture.json').read_text())
            commands.extend([
                ('vm', ['mod', 'download', lock['vm_module'] + '@' + lock['vm_version']]),
                ('packages', ['list', '-deps', '-test', '-tags=drwa_qualification',
                              './pkg/proxy/configs']),
                ('cli-packages', ['list', '-deps', './cmd/chainsimulator']),
            ])
        for label, argv in commands:
            execution = run([go, *argv], cwd, local_env)
            (result_dir / (name + '.' + label + '.stdout')).write_bytes(execution.stdout)
            (result_dir / (name + '.' + label + '.stderr')).write_bytes(execution.stderr)
            if execution.returncode:
                raise RuntimeError('historical workspace preparation failed: ' + name + '/' + label)


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument('--fixtures', type=Path, required=True)
    parser.add_argument('--simulator-commit', required=True)
    parser.add_argument('--results', type=Path, required=True)
    args = parser.parse_args()
    result_dir = args.results.resolve()
    if result_dir == ROOT or ROOT in result_dir.parents:
        parser.error('results must be outside simulator source')
    result_dir.mkdir(parents=True, exist_ok=False)
    lock = json.loads((HERE / 'historical-fixture.json').read_text())
    env = {k: v for k, v in os.environ.items() if not k.startswith('SP214_')}
    env.update(GOTOOLCHAIN='local', GOENV='off', GOVCS='*:off', GOWORK='off',
               GOFLAGS='-mod=readonly -buildvcs=false', GIT_NO_LAZY_FETCH='1',
               GIT_ALLOW_PROTOCOL='file', GOTELEMETRY='off', GOMAXPROCS='2')
    go = shutil.which('go')
    if not go:
        raise RuntimeError('pinned Go executable unavailable')
    version = run([go, 'version'], ROOT, env)
    if version.returncode or version.stdout.decode().strip() != 'go version ' + lock['toolchain'] + ' linux/amd64':
        raise RuntimeError('historical preparation requires the pinned Go toolchain')
    if len(args.simulator_commit) != 40:
        raise RuntimeError('full simulator commit is required')
    inputs = {name: (args.fixtures / val['directory']).resolve()
              for name, val in lock['sources'].items()}
    check_checkout(ROOT, args.simulator_commit, env)
    for name, val in lock['sources'].items():
        check_checkout(inputs[name], val['commit'], env)
    # The authenticated online resolver may append checksums to this
    # disposable workspace. It must never alter an existing committed entry
    # or the workspace configuration. No generated sum is adopted.
    online = result_dir / 'online'
    online.mkdir()
    workspaces = render_workspaces(online, inputs, lock)
    initial = workspace_snapshots(workspaces)
    cache_commands(go, inputs, workspaces, env, online)
    additions = verify_preparation_scratch(initial, workspaces)
    # Re-render the ORIGINAL sealed fixture in a separate directory and
    # prove the cache is sufficient with both network resolvers disabled.
    # Do not hand the generated online work.sum to this or the qualification.
    offline = result_dir / 'offline'
    offline.mkdir()
    workspaces = render_workspaces(offline, inputs, lock)
    initial = workspace_snapshots(workspaces)
    offline_env = dict(env, GOPROXY='off', GOSUMDB='off')
    cache_commands(go, inputs, workspaces, offline_env, offline)
    if workspace_snapshots(workspaces) != initial:
        raise RuntimeError('offline recheck changed sealed workspace inputs')
    (result_dir / 'preparation-summary.json').write_text(json.dumps({
        'online_temporary_checksum_additions': additions,
        'offline_original_workspace_unchanged': True,
        'qualification_executed': False,
    }, indent=2) + '\n')
    check_checkout(ROOT, args.simulator_commit, env)
    for name, val in lock['sources'].items():
        check_checkout(inputs[name], val['commit'], env)
    print('Historical workspace cache prepared; no qualification executed.')


if __name__ == '__main__':
    main()
