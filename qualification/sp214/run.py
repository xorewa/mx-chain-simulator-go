#!/usr/bin/env python3
"""Run the historical, input-bound simulator qualification without FINAL-1."""
import argparse
import base64
import collections
import hashlib
import json
import os
from pathlib import Path
import shutil
import socket
import subprocess
import sys

ROOT = Path(__file__).resolve().parents[2]
HERE = Path(__file__).resolve().parent
POSITIVE_AND_FIXTURE_ROOTS = (
    'TestQualSP214PreCaseRejectsMissingAndSubstitutedInputs',
    'TestQualSP214PreCaseRejectsConfigurationSubstitution',
    'TestQualSP214CompiledCLIIdentity',
    'TestQualSP214SharedDependencyGraph',
    'TestQualSP214SharedDependencyGraphRejectsWrongSource',
    'TestQualSP214NativeSelectionControls',
    'TestQualSP214ExecutableIdentityControls',
    'TestQualSP214ProxyConfigurationBinding',
)
FINAL_1_ROOTS = (
    'TestQualSP214SelectedNodeRuntimeConfiguration',
    'TestQualSP214CompiledCLIConfigurationBinding',
    'TestQualSP214NativeFactoryLiveStateAssembly',
)


class MissingInput(Exception):
    pass


def sha(path):
    return hashlib.sha256(path.read_bytes()).hexdigest()


def run(argv, cwd, env):
    return subprocess.run(argv, cwd=cwd, env=env, stdout=subprocess.PIPE,
                          stderr=subprocess.PIPE, check=False)


def git(root, args, env):
    result = run(['git', '-c', 'protocol.allow=never', '-C', str(root), *args], root, env)
    if result.returncode:
        raise RuntimeError('local Git read failed: ' + result.stderr.decode(errors='replace'))
    return result.stdout


def check_checkout(root, commit, env):
    if not (root / '.git').exists():
        raise MissingInput('missing Git fixture checkout: ' + root.name)
    if git(root, ['rev-parse', 'HEAD'], env).decode().strip() != commit:
        raise RuntimeError('fixture commit differs: ' + root.name)
    if git(root, ['status', '--porcelain', '--untracked-files=all'], env):
        raise RuntimeError('fixture is not a clean checkout: ' + root.name)


def committed_hash1(root, commit, env):
    # Expected source bytes come from the fixed Git object, not the working
    # tree handed to the qualification assertions.
    rows = git(root, ['ls-tree', '-r', '-z', commit], env).split(b'\0')
    items = []
    for row in filter(None, rows):
        meta, name = row.split(b'\t', 1)
        mode, kind, object_id = meta.split()
        if mode not in (b'100644', b'100755') or kind != b'blob' or b'\n' in name:
            raise RuntimeError('unsupported committed fixture member')
        body = git(root, ['cat-file', 'blob', object_id.decode()], env)
        items.append((name, hashlib.sha256(body).hexdigest().encode()))
    combined = b''.join(digest + b'  ' + name + b'\n' for name, digest in sorted(items))
    return 'h1:' + base64.b64encode(hashlib.sha256(combined).digest()).decode()


def render_workspaces(result_dir, inputs, lock):
    workdir = result_dir / 'workspace'
    workdir.mkdir()
    values = {'NODE': inputs['node'], 'COMMON': inputs['common'], 'SIMULATOR': ROOT}
    workspaces = {}
    for name in ('node', 'simulator'):
        template = (HERE / (name + '.work.template')).read_text()
        for key, path in values.items():
            # The committed fixture names and templates are portable.
            # Render resolved absolute paths only in the temporary workspace:
            # Go records replacements in CLI build metadata verbatim, and
            # the existing identity assertion requires the actual source.
            template = template.replace('@' + key + '@', json.dumps(str(path)))
        work = workdir / (name + '.work')
        work.write_text(template)
        sum_fixture = HERE / (name + '.work.sum.fixture')
        if sha(sum_fixture) != lock['workspace_sums'][name]:
            raise RuntimeError('committed workspace sum fixture differs: ' + name)
        sums = Path(str(work) + '.sum')
        shutil.copyfile(sum_fixture, sums)
        workspaces[name] = (work, sums)
    return workspaces


def verify_events(path, returncode):
    roots, root_passes, children, child_passes = (collections.Counter() for _ in range(4))
    terminals = []
    invalid = bool(returncode)
    expected = collections.Counter({name: 1 for name in POSITIVE_AND_FIXTURE_ROOTS})
    for line in path.read_text().splitlines():
        event = json.loads(line)
        action, test = event.get('Action'), event.get('Test')
        if test is not None or action in ('pass', 'fail', 'skip'):
            invalid |= event.get('Package') != 'github.com/multiversx/mx-chain-simulator-go/pkg/proxy/configs'
        if test is not None:
            invalid |= test.split('/', 1)[0] not in expected or action in ('fail', 'skip')
            if '/' in test:
                if action == 'run': children[test] += 1
                elif action == 'pass': child_passes[test] += 1
            else:
                if action == 'run': roots[test] += 1
                elif action == 'pass': root_passes[test] += 1
        elif action in ('pass', 'fail', 'skip'):
            terminals.append(action)
    invalid |= roots != expected or root_passes != expected or terminals != ['pass']
    invalid |= children != child_passes or any(n != 1 for n in child_passes.values())
    return {'status': 'FAIL' if invalid else 'PASS', 'root_passes': sum(root_passes.values()),
            'child_passes': sum(child_passes.values()), 'exit': returncode}


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument('--fixtures', type=Path, required=True,
                        help='directory containing node, common and proxy Git checkouts')
    parser.add_argument('--simulator-commit', required=True)
    parser.add_argument('--results', type=Path, required=True)
    args = parser.parse_args()
    result_dir = args.results.resolve()
    if result_dir == ROOT or ROOT in result_dir.parents:
        parser.error('results must be outside simulator source')
    result_dir.mkdir(parents=True, exist_ok=False)
    summary = {'scope': 'historical source-bound qualification; not final baseline',
               'simulator_commit': args.simulator_commit,
               'final_1': {root: 'NOT RUN: independent exact case oracle pending' for root in FINAL_1_ROOTS},
               'roots': list(POSITIVE_AND_FIXTURE_ROOTS), 'modes': {}}
    # Preserve a distinct non-pass classification for missing inputs; do not
    # let a skipped or incomplete test invocation become a successful run.
    def finish(status, reason=None):
        summary['status'] = status
        if reason: summary['reason'] = reason
        (result_dir / 'summary.json').write_text(json.dumps(summary, indent=2) + '\n')
        print(json.dumps({k: v for k, v in summary.items() if k != 'inputs'}, indent=2))
        return 0 if status == 'PASS' else 77 if status == 'NOT RUN' else 1

    try:
        if {name for _, name in socket.if_nameindex()} != {'lo'}:
            raise RuntimeError('offline network namespace with loopback only is required')
        if len(Path('/proc/net/route').read_text().splitlines()) > 1:
            raise RuntimeError('offline network namespace must have no IPv4 routes')
        lock = json.loads((HERE / 'historical-fixture.json').read_text())
        env = {k: v for k, v in os.environ.items() if not k.startswith('SP214_')}
        env.update(GOTOOLCHAIN='local', GOENV='off', GOPROXY='off', GOSUMDB='off',
                   GOVCS='*:off', GOWORK='off', GOFLAGS='-mod=readonly -buildvcs=false',
                   GIT_NO_LAZY_FETCH='1', GIT_ALLOW_PROTOCOL='file', GOTELEMETRY='off',
                   GOMAXPROCS='2')
        go = shutil.which('go')
        if not go: raise MissingInput('pinned Go executable unavailable')
        version = run([go, 'version'], ROOT, env)
        if version.returncode or version.stdout.decode().strip() != 'go version ' + lock['toolchain'] + ' linux/amd64':
            raise RuntimeError('historical qualification requires the selected Go 1.26.11 linux/amd64 toolchain')
        if len(args.simulator_commit) != 40:
            raise RuntimeError('full simulator commit is required')
        check_checkout(ROOT, args.simulator_commit, env)
        inputs = {name: (args.fixtures / val['directory']).resolve()
                  for name, val in lock['sources'].items()}
        for name, val in lock['sources'].items():
            check_checkout(inputs[name], val['commit'], env)
        workspaces = render_workspaces(result_dir, inputs, lock)
        initial_hashes = {str(path): sha(path) for pair in workspaces.values() for path in pair}
        for name, pair in workspaces.items():
            cwd = inputs['node'] if name == 'node' else ROOT
            local_env = dict(env, GOWORK=str(pair[0]))
            listing = run([go, 'list', '-m', '-json', 'all'], cwd, local_env)
            (result_dir / (name + '.modules.json')).write_bytes(listing.stdout)
            (result_dir / (name + '.modules.stderr')).write_bytes(listing.stderr)
            if listing.returncode:
                if b'module lookup disabled by GOPROXY=off' in listing.stderr:
                    raise MissingInput('offline module cache lacks historical graph: ' + name)
                raise RuntimeError('historical module graph inspection failed: ' + name)
        vm_meta = run([go, 'list', '-m', '-json', lock['vm_module']], ROOT,
                      dict(env, GOWORK=str(workspaces['simulator'][0])))
        if vm_meta.returncode:
            raise MissingInput('historical VM module unavailable')
        vm = json.loads(vm_meta.stdout)
        vm = vm.get('Replace') or vm
        if vm.get('Version') != lock['vm_version']:
            raise RuntimeError('historical VM version differs')
        library = Path(vm.get('Dir', '')) / lock['vm_library']
        if not library.is_file():
            raise MissingInput('historical native library unavailable')
        if sha(library) != lock['vm_library_sha256']:
            raise RuntimeError('historical native library digest differs')
        if {str(path): sha(path) for pair in workspaces.values() for path in pair} != initial_hashes:
            raise RuntimeError('module read changed sealed workspace inputs')
        env.update(SP214_SIMULATOR_SOURCE=str(ROOT), SP214_SIMULATOR_COMMIT=args.simulator_commit,
                   SP214_SIMULATOR_SOURCE_SUM=committed_hash1(ROOT, args.simulator_commit, env),
                   SP214_NODE_SOURCE=str(inputs['node']), SP214_NODE_COMMIT=lock['sources']['node']['commit'],
                   SP214_COMMON_COMMIT=lock['sources']['common']['commit'],
                   SP214_PROXY_SOURCE=str(inputs['proxy']), SP214_PROXY_COMMIT=lock['sources']['proxy']['commit'],
                   SP214_VM_LIBRARY_SHA256=lock['vm_library_sha256'])
        for name, prefix in (('node', 'SP214_NODE'), ('simulator', 'SP214_SIMULATOR')):
            work, sums = workspaces[name]
            env[prefix + '_WORKSPACE'] = str(work)
            env[prefix + '_WORKSPACE_SHA256'] = initial_hashes[str(work)]
            env[prefix + '_WORKSPACE_SUM_SHA256'] = initial_hashes[str(sums)]
        env['GOWORK'] = env['SP214_SIMULATOR_WORKSPACE']
        summary['inputs'] = {k: v for k, v in env.items() if k.startswith('SP214_')}
        for mode in ('normal', 'race'):
            argv = [go, 'test', '-tags=drwa_qualification', '-json', '-count=1', '-p=1', '-timeout=300s']
            if mode == 'race': argv.append('-race')
            argv += ['-run', '^(' + '|'.join(POSITIVE_AND_FIXTURE_ROOTS) + ')$', './pkg/proxy/configs']
            events = result_dir / (mode + '.json')
            with events.open('wb') as out, (result_dir / (mode + '.stderr')).open('wb') as err:
                execution = subprocess.run(argv, cwd=ROOT, env=env, stdout=out, stderr=err, check=False)
            summary['modes'][mode] = verify_events(events, execution.returncode)
        for name, val in lock['sources'].items():
            check_checkout(inputs[name], val['commit'], env)
        check_checkout(ROOT, args.simulator_commit, env)
        if {str(path): sha(path) for pair in workspaces.values() for path in pair} != initial_hashes:
            raise RuntimeError('qualification changed sealed workspace inputs')
        return finish('PASS' if all(m['status'] == 'PASS' for m in summary['modes'].values()) else 'FAIL')
    except MissingInput as exc:
        return finish('NOT RUN', str(exc))
    except (OSError, RuntimeError, ValueError) as exc:
        return finish('FAIL', str(exc))


if __name__ == '__main__':
    sys.exit(main())
