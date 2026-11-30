#!/usr/bin/env python3
"""Prepare only the exact historical workspace dependency cache; execute no case."""
import argparse
import json
import os
from pathlib import Path
import shutil

from run import ROOT, HERE, check_checkout, render_workspaces, run, sha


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
    workspaces = render_workspaces(result_dir, inputs, lock)
    initial_hashes = {str(path): sha(path) for pair in workspaces.values() for path in pair}
    for name, pair in workspaces.items():
        cwd = inputs['node'] if name == 'node' else ROOT
        local_env = dict(env, GOWORK=str(pair[0]))
        # The historical checks read both complete module graphs, and their
        # compiled packages belong to the simulator workspace. Fetch those
        # package sources and the separately locked VM library, rather than
        # downloading every unrelated transitive module archive.
        commands = [('modules', ['list', '-m', '-json', 'all'])]
        if name == 'simulator':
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
    if {str(path): sha(path) for pair in workspaces.values() for path in pair} != initial_hashes:
        raise RuntimeError('preparation changed sealed workspace inputs')
    check_checkout(ROOT, args.simulator_commit, env)
    for name, val in lock['sources'].items():
        check_checkout(inputs[name], val['commit'], env)
    print('Historical workspace cache prepared; no qualification executed.')


if __name__ == '__main__':
    main()
