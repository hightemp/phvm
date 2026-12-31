#!/usr/bin/env python3
"""Regenerate internal/winbuild/packages.lock from the official PHP SDK series."""
import argparse, concurrent.futures, hashlib, pathlib, urllib.request

BASE = "https://downloads.php.net/~windows/php-sdk/deps"
# PHP 7.0 has no published series; its toolchain and libraries match 7.1.
SERIES = {"7.0": ("7.1", "vc14"), "7.1": ("7.1", "vc14"), "7.2": ("7.2", "vc15"), "7.3": ("7.3", "vc15"),
          "7.4": ("7.4", "vc15"), "8.0": ("8.0", "vs16"), "8.1": ("8.1", "vs16"), "8.2": ("8.2", "vs16"),
          "8.3": ("8.3", "vs16"), "8.4": ("8.4", "vs17"), "8.5": ("8.5", "vs17"), "8.6": ("8.6", "vs18")}
SKIP = ("apache-", "dirent-")


def fetch(url):
    with urllib.request.urlopen(url, timeout=120) as response:
        return response.read()


def digest(item, cache):
    crt, name = item
    local = cache / f"{crt}_{name}" if cache else None
    data = local.read_bytes() if local and local.exists() else fetch(f"{BASE}/{crt}/x64/{name}")
    return hashlib.sha256(data).hexdigest()


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--cache", type=pathlib.Path, help="directory with CRT_NAME.zip files")
    args = parser.parse_args()
    users = {}
    for branch, (series, crt) in SERIES.items():
        for name in fetch(f"{BASE}/series/packages-{series}-{crt}-x64-staging.txt").decode().split():
            if not name.startswith(SKIP):
                users.setdefault((crt, name), []).append(branch)
    with concurrent.futures.ThreadPoolExecutor(8) as pool:
        hashes = dict(zip(users, pool.map(lambda item: digest(item, args.cache), users)))
    lines = sorted((name, crt, ",".join(branches)) for (crt, name), branches in users.items())
    target = pathlib.Path(__file__).resolve().parents[1] / "internal/winbuild/packages.lock"
    target.write_text("".join(f"{branches} {hashes[crt, name]} {name}\n" for name, crt, branches in lines))


if __name__ == "__main__":
    main()
