#!/usr/bin/env python3
"""Fetch the pinned Mesa llvmpipe opengl32.dll for a Windows build.

Reads third_party/mesa/manifest.json, downloads the archive for --arch into a
fresh temporary directory, verifies its SHA-256, extracts only the pinned DLL
member with 7-Zip, verifies the DLL's SHA-256 and size, and copies it to --out.
Anything that does not match the manifest is fatal. The archive is treated as
untrusted data: nothing is executed from it, and it is deleted afterwards.

Usage: python3 -I scripts/fetch-mesa.py --arch amd64 --out build
       python3 -I scripts/fetch-mesa.py --arch amd64 --archive <local .7z> --out build
"""
import argparse
import hashlib
import json
import os
import pathlib
import re
import shutil
import subprocess
import sys
import tempfile
import urllib.request

ROOT = pathlib.Path(__file__).resolve().parent.parent
MANIFEST = ROOT / 'third_party' / 'mesa' / 'manifest.json'


def sha256(path):
    h = hashlib.sha256()
    with path.open('rb') as f:
        for chunk in iter(lambda: f.read(1 << 20), b''):
            h.update(chunk)
    return h.hexdigest()


def seven_zip(arch):
    rejected = []
    # Prefer upstream 7-Zip over old p7zip installations elsewhere on PATH.
    candidates = []
    for name in ['7zz', '7zz.exe', '7z', '7z.exe', '7za', '7za.exe', '7zr', '7zr.exe']:
        # Check later PATH entries too: MSYS /usr/bin/7z can shadow native 7z.
        for directory in os.get_exec_path():
            p = shutil.which(name, path=directory)
            if p and p not in candidates:
                candidates.append(p)
    for p in candidates:
        if arch != 'arm64':
            return p
        try:
            info = subprocess.run([p, 'i'], check=True, capture_output=True,
                                  text=True, errors='replace', timeout=15).stdout
            # Decoder flag D in the codec table, not an ARM64 host banner.
            if re.search(r'^\s*\d+\s+[A-Z]*D[A-Z]*\s+[0-9A-Fa-f]+\s+ARM64\s*$', info, re.M):
                return p
        except (OSError, subprocess.SubprocessError):
            pass
        rejected.append(p)
    if arch == 'arm64':
        sys.exit('fetch-mesa: a modern 7-Zip with the ARM64 decoder is required; '
                 'install mingw-w64-clang-aarch64-7zip in MSYS2 '
                 '(old p7zip cannot decode this archive). Checked: ' + ', '.join(rejected))
    sys.exit('fetch-mesa: 7-Zip (7zz or 7z) is required to extract the Mesa archive')


def download(url, dest):
    req = urllib.request.Request(url, headers={'User-Agent': 'andr36oid-sdflasher-build'})
    with urllib.request.urlopen(req, timeout=120) as r, dest.open('wb') as f:
        shutil.copyfileobj(r, f, 1 << 20)


def main():
    ap = argparse.ArgumentParser()
    ap.add_argument('--arch', required=True, choices=['amd64', 'arm64'])
    ap.add_argument('--out', required=True, help='directory that receives opengl32.dll')
    ap.add_argument('--archive', help='already downloaded archive (still hash-checked) instead of downloading')
    ap.add_argument('--manifest', default=str(MANIFEST))
    a = ap.parse_args()

    manifest = json.loads(pathlib.Path(a.manifest).read_text(encoding='utf-8'))
    entry = manifest['arch'][a.arch]
    out = pathlib.Path(a.out)
    out.mkdir(parents=True, exist_ok=True)
    target = out / entry['member']
    if target.is_file() and sha256(target) == entry['sha256'] and target.stat().st_size == entry['size']:
        print('fetch-mesa: %s already present and matches manifest (Mesa %s, %s)' % (target, manifest['version'], a.arch))
        return

    tmp = pathlib.Path(tempfile.mkdtemp(prefix='mesa-llvmpipe-', dir=str(out)))
    try:
        archive = tmp / pathlib.Path(entry['url']).name
        if a.archive:
            shutil.copyfile(a.archive, archive)
        else:
            print('fetch-mesa: downloading', entry['url'])
            download(entry['url'], archive)
        got = sha256(archive)
        if got != entry['archive_sha256']:
            sys.exit('fetch-mesa: archive sha256 mismatch\n  expected %s\n  got      %s' % (entry['archive_sha256'], got))
        extract = tmp / 'extract'
        extract.mkdir()
        extractor = seven_zip(a.arch)
        print('fetch-mesa: extracting with', extractor)
        subprocess.run([extractor, 'e', '-y', '-o' + str(extract), str(archive), entry['member']],
                       check=True, stdout=subprocess.DEVNULL, cwd=str(ROOT))
        dll = extract / entry['member']
        if not dll.is_file():
            sys.exit('fetch-mesa: %s not found in archive' % entry['member'])
        got = sha256(dll)
        size = dll.stat().st_size
        if got != entry['sha256'] or size != entry['size']:
            sys.exit('fetch-mesa: %s mismatch\n  expected %s (%d bytes)\n  got      %s (%d bytes)'
                     % (entry['member'], entry['sha256'], entry['size'], got, size))
        shutil.copyfile(dll, target)
    finally:
        shutil.rmtree(tmp, ignore_errors=True)
    print('fetch-mesa: wrote %s (Mesa %s llvmpipe, %s, sha256 %s)' % (target, manifest['version'], a.arch, entry['sha256']))


if __name__ == '__main__':
    main()
