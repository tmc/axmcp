#!/usr/bin/env python3
"""Exercise shared capture plus primitive MCP/CLI without production probe APIs."""
import argparse
from datetime import datetime
import hashlib
import json
import os
from pathlib import Path
import subprocess
import tempfile
import sys


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    negative = parser.add_mutually_exclusive_group()
    negative.add_argument('--negative', action='store_true',
                        help='remove capture-local grant history in the overlay')
    negative.add_argument('--negative-cancellation', action='store_true',
                          help='remove shared capture context guards in the overlay')
    parser.add_argument('--count', type=int, default=1)
    args = parser.parse_args()
    if sys.platform != 'darwin':
        parser.error('this capture probe requires Darwin')
    if args.count < 1:
        parser.error('--count must be positive')
    root = Path(__file__).resolve().parent.parent
    scratch_root = Path.home() / 'tmp' / 'axmcp' / (datetime.now().strftime('%Y%m%d') + '-capture-probe')
    scratch_root.mkdir(parents=True, exist_ok=True)
    scratch = Path(tempfile.mkdtemp(prefix='run-', dir=scratch_root))
    replacements = {}
    identities = {'devscripts/appshot-capture-probe.py': hashlib.sha256(Path(__file__).read_bytes()).hexdigest()}
    pairs = [
        ('internal/appshot/core/capture_darwin.go', 'appshot_capture_probe.go'),
        ('cmd/axmcp/appshot_test.go', 'appshot_transport_probe_test.go'),
    ]
    for original, snippet in pairs:
        source = root / original
        probe = root / 'devscripts/testdata' / snippet
        text = source.read_text()
        identities[original] = hashlib.sha256(source.read_bytes()).hexdigest()
        identities[str(probe.relative_to(root))] = hashlib.sha256(probe.read_bytes()).hexdigest()
        if args.negative and original.endswith('capture_darwin.go'):
            guard = 'result.screenRequired = screenWasGranted || len(raw.PNG) > 0'
            if text.count(guard) != 1:
                raise RuntimeError('capture grant-history assignment changed; inspect before probing')
            text = text.replace(guard, 'result.screenRequired = len(raw.PNG) > 0')
        if args.negative_cancellation and original.endswith('capture_darwin.go'):
            start = text.index('func captureWith(')
            end = text.index('func captureError(', start)
            body = text[start:end]
            guard = '\tif err := ctx.Err(); err != nil {\n\t\treturn Result{}, err\n\t}\n'
            if body.count(guard) < 3:
                raise RuntimeError('capture context guards changed; inspect before probing')
            text = text[:start] + body.replace(guard, '') + text[end:]
        overlay_source = scratch / Path(original).name
        overlay_source.write_text(text + '\n' + probe.read_text())
        subprocess.run(['gofmt', '-w', str(overlay_source)], check=True)
        # Go may canonicalize the workspace symlink during package loading.
        for workspace in {root, Path.cwd(), Path.home() / 'go/src/github.com/tmc/axmcp'}:
            if (workspace / original).resolve() == source.resolve():
                replacements[str(workspace / original)] = str(overlay_source)
    overlay = scratch / 'overlay.json'
    overlay.write_text(json.dumps({'Replace': replacements}, indent=2) + '\n')
    command = ['go', 'test', '-race', '-overlay', str(overlay), './cmd/axmcp',
               '-run', '^TestAppshotCaptureTransportProbe$', '-count', str(args.count)]
    environment = dict(os.environ, GOWORK='off')
    with (scratch / 'test.log').open('w') as log:
        result = subprocess.run(command, cwd=root, env=environment,
                                stdout=log, stderr=subprocess.STDOUT)
    receipt = {
        'command': command, 'exit_status': result.returncode,
        'negative': args.negative, 'negative_cancellation': args.negative_cancellation, 'source_sha256': identities,
        'overlay_sha256': {p.name: hashlib.sha256(p.read_bytes()).hexdigest() for p in scratch.glob('*.go')},
        'log_sha256': hashlib.sha256((scratch / 'test.log').read_bytes()).hexdigest(),
        'head': subprocess.check_output(['git', 'rev-parse', 'HEAD'], cwd=root, text=True).strip(),
        'scope': '60 controlled cases: shared captureWith plus registered primitive MCP or CLI stdout/export; no physical AX/TCC or process-resolution qualification',
    }
    (scratch / 'receipt.json').write_text(json.dumps(receipt, indent=2) + '\n')
    # Retain evidence, but discard generated overlays after hashing them.
    for path in scratch.glob('*.go'):
        path.unlink()
    overlay.unlink()
    print((scratch / 'test.log').read_text(), end='')
    print('receipt:', scratch / 'receipt.json')
    return result.returncode


if __name__ == '__main__':
    raise SystemExit(main())
