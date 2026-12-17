#!/usr/bin/env python3
"""Content-addressed cross-worktree build cache for Pebble Remote Desktop.

Two-tier acceleration:
  L1 (stat-fingerprint fastpath): Pure-Python os.scandir/lstat walk over inputs
      + tool binary stat + output stat + salts. Zero git/go/node subprocesses,
      zero file content reads -> warm no-op builds finish in <50ms.
  L2 (cross-worktree shared cache): Content-addressed SHA-256 key under
      ~/.cache/pebble-remote-desktop-build (or $XDG_CACHE_HOME /
      $PEBBLE_BUILD_CACHE_DIR) with APFS clonefile(2) / cp -c zero-copy restore.
"""
from __future__ import annotations

import argparse
import hashlib
import json
import os
import sys
from pathlib import Path

STAMP_VERSION = 2
SKIP_DIR_NAMES = frozenset({
    ".git",
    "node_modules",
    ".gradle",
    ".DS_Store",
    ".stamps",
    ".vite",
    ".cache",
})
EXTERNAL_SKIP_DIR_NAMES = SKIP_DIR_NAMES | frozenset({
    "build",
    "dist",
    "apps",
    "web",
    "worktrees",
    "sdk",
    "docs",
    "scripts",
    ".build",
    ".swiftpm",
    "DerivedData",
    "vendor",
})

_LIBC = None


def _get_darwin_clonefile():
    global _LIBC
    if sys.platform != "darwin":
        return None
    if _LIBC is None:
        try:
            import ctypes

            lib = ctypes.CDLL("/usr/lib/libSystem.B.dylib")
            lib.clonefile.argtypes = [ctypes.c_char_p, ctypes.c_char_p, ctypes.c_uint32]
            lib.clonefile.restype = ctypes.c_int
            _LIBC = lib
        except Exception:
            _LIBC = False
    return _LIBC if _LIBC else None


def _which_fast(name: str) -> str:
    """Fast PATH lookup without importing shutil on the L1 hot path."""
    if os.path.sep in name:
        return name if os.access(name, os.X_OK) else ""
    for directory in os.environ.get("PATH", "").split(os.pathsep):
        if not directory:
            continue
        candidate = os.path.join(directory, name)
        if os.path.isfile(candidate) and os.access(candidate, os.X_OK):
            return candidate
    return ""


def _tool_l1_tokens(tool_envs: list[str]) -> list[str]:
    """Build zero-subprocess L1 identity tokens for requested toolchains."""
    tokens: list[str] = []
    for tool in sorted(set(tool_envs)):
        if tool == "go":
            go_bin = _which_fast("go")
            if go_bin:
                try:
                    real = os.path.realpath(go_bin)
                    st = os.stat(real)
                    tokens.append(f"go_bin={real}:{st.st_ino}:{st.st_size}:{st.st_mtime_ns}")
                except OSError:
                    tokens.append(f"go_bin={go_bin}")
            else:
                tokens.append("go_bin=MISSING")
            for k in ("GOOS", "GOARCH", "CGO_ENABLED", "CGO_CFLAGS", "CGO_LDFLAGS", "GOFLAGS", "GOEXPERIMENT"):
                tokens.append(f"env:{k}={os.environ.get(k, '')}")
        elif tool == "node":
            node_bin = _which_fast("node")
            if node_bin:
                try:
                    real = os.path.realpath(node_bin)
                    st = os.stat(real)
                    tokens.append(f"node_bin={real}:{st.st_ino}:{st.st_size}:{st.st_mtime_ns}")
                except OSError:
                    tokens.append(f"node_bin={node_bin}")
            else:
                tokens.append("node_bin=MISSING")
        else:
            t_bin = _which_fast(tool)
            tokens.append(f"tool:{tool}={t_bin}")
    return tokens


def _tool_l2_salts(tool_envs: list[str]) -> list[str]:
    """Resolve portable toolchain version salts (called only on L1 miss)."""
    import subprocess

    salts: list[str] = []
    for tool in sorted(set(tool_envs)):
        if tool == "go":
            res = subprocess.run(
                ["go", "env", "GOVERSION", "GOOS", "GOARCH", "CGO_ENABLED"],
                capture_output=True,
                text=True,
            )
            go_meta = "|".join(line.strip() for line in res.stdout.splitlines()) if res.returncode == 0 else "unknown"
            salts.append(f"go={go_meta}")
            salts.append(
                f"cgo_flags={os.environ.get('CGO_CFLAGS', '')}|{os.environ.get('CGO_LDFLAGS', '')}"
            )
            if os.environ.get("GOEXPERIMENT"):
                salts.append(f"goexp={os.environ.get('GOEXPERIMENT', '')}")
        elif tool == "node":
            res = subprocess.run(["node", "-v"], capture_output=True, text=True)
            node_ver = res.stdout.strip() if res.returncode == 0 else "unknown"
            salts.append(f"node={node_ver}")
    return salts


def _resolve_input_path(root: Path, raw: str) -> tuple[Path, bool]:
    p = Path(raw)
    if p.is_absolute():
        return p, True
    target = (root / p).resolve()
    try:
        target.relative_to(root)
        is_external = False
    except ValueError:
        is_external = True
    return target, is_external


def _stat_walk_into(target: Path, prefix: str, hasher, skip_names: frozenset[str]) -> None:
    """Fast pure-Python os.scandir stat walk (ino + size + mtime_ns)."""
    try:
        st = os.lstat(target)
    except OSError:
        hasher.update(f"M:{prefix}\n".encode("utf-8", errors="surrogateescape"))
        return

    mode = st.st_mode
    # Regular file (0o100000) or symlink (0o120000)
    if (mode & 0o170000) != 0o040000:
        hasher.update(
            f"F:{prefix}:{st.st_ino}:{st.st_size}:{st.st_mtime_ns}\n".encode("utf-8", errors="surrogateescape")
        )
        return

    # Directory: iterative sorted scandir walk
    stack: list[tuple[str, str]] = [(str(target), prefix)]
    while stack:
        cur_dir, cur_rel = stack.pop()
        try:
            with os.scandir(cur_dir) as it:
                entries = sorted(it, key=lambda e: e.name)
        except OSError:
            continue
        subdirs: list[tuple[str, str]] = []
        for entry in entries:
            name = entry.name
            if name in skip_names:
                continue
            rel = f"{cur_rel}/{name}" if cur_rel else name
            try:
                est = entry.stat(follow_symlinks=False)
            except OSError:
                continue
            if (est.st_mode & 0o170000) == 0o040000:
                subdirs.append((entry.path, rel))
            else:
                hasher.update(
                    f"F:{rel}:{est.st_ino}:{est.st_size}:{est.st_mtime_ns}\n".encode("utf-8", errors="surrogateescape")
                )
        # Push in reverse so pop() visits in ascending lexicographical order
        for item in reversed(subdirs):
            stack.append(item)


def compute_l1_fingerprint(
    root: Path,
    namespace: str,
    git_paths: list[str],
    extra_paths: list[str],
    salts: list[str],
    tool_envs: list[str],
) -> str:
    h = hashlib.blake2b(digest_size=20)
    h.update(f"V:{STAMP_VERSION}|NS:{namespace}\n".encode())
    for s in sorted(salts):
        h.update(f"S:{s}\n".encode())
    for t in _tool_l1_tokens(tool_envs):
        h.update(f"T:{t}\n".encode())

    seen: set[str] = set()
    for raw in sorted(git_paths) + sorted(extra_paths):
        if raw in seen:
            continue
        seen.add(raw)
        target, is_external = _resolve_input_path(root, raw)
        skip = EXTERNAL_SKIP_DIR_NAMES if is_external else SKIP_DIR_NAMES
        _stat_walk_into(target, raw, h, skip)
    return h.hexdigest()


def output_stat(path: Path, sentinel: str = "") -> dict | None:
    try:
        st = os.stat(path)
    except OSError:
        return None
    if (st.st_mode & 0o170000) == 0o100000:
        return {"kind": "file", "ino": st.st_ino, "size": st.st_size, "mtime_ns": st.st_mtime_ns}
    if (st.st_mode & 0o170000) == 0o040000:
        if sentinel:
            sp = path / sentinel
            try:
                sst = os.stat(sp)
            except OSError:
                return None
            return {
                "kind": "dir",
                "sentinel": sentinel,
                "ino": sst.st_ino,
                "size": sst.st_size,
                "mtime_ns": sst.st_mtime_ns,
            }
        try:
            with os.scandir(path) as it:
                has_child = next(it, None) is not None
        except OSError:
            return None
        if not has_child:
            return None
        return {"kind": "dir", "ino": st.st_ino, "mtime_ns": st.st_mtime_ns}
    return None


def read_stamp(stamp_path: Path) -> dict | None:
    try:
        data = json.loads(stamp_path.read_text(encoding="utf-8"))
        if isinstance(data, dict):
            return data
    except Exception:
        pass
    return None


def write_stamp(stamp_path: Path, key: str, l1_fp: str, out_path: Path, sentinel: str = "") -> None:
    import random

    st = output_stat(out_path, sentinel)
    if st is None:
        return
    stamp_path.parent.mkdir(parents=True, exist_ok=True)
    tmp = stamp_path.parent / f".{stamp_path.name}.tmp.{os.getpid()}.{random.randint(100000, 999999)}"
    payload = {"v": STAMP_VERSION, "key": key, "l1_fp": l1_fp, "stat": st}
    tmp.write_text(json.dumps(payload, separators=(",", ":")) + "\n", encoding="utf-8")
    os.replace(tmp, stamp_path)


def clone_path(src: Path, dst: Path) -> str:
    import shutil
    import subprocess

    src = Path(src)
    dst = Path(dst)
    dst.parent.mkdir(parents=True, exist_ok=True)
    if dst.exists() or dst.is_symlink():
        if dst.is_dir() and not dst.is_symlink():
            shutil.rmtree(dst)
        else:
            dst.unlink()
    if sys.platform == "darwin":
        try:
            if os.stat(src).st_dev == os.stat(dst.parent).st_dev:
                lib = _get_darwin_clonefile()
                if lib is not None:
                    rc = lib.clonefile(os.fsencode(src), os.fsencode(dst), 0)
                    if rc == 0:
                        return "APFS clonefile"
                res = subprocess.run(
                    ["cp", "-cRp", str(src), str(dst)],
                    stdout=subprocess.DEVNULL,
                    stderr=subprocess.DEVNULL,
                )
                if res.returncode == 0:
                    return "APFS cp -c"
                if dst.exists():
                    if dst.is_dir() and not dst.is_symlink():
                        shutil.rmtree(dst, ignore_errors=True)
                    else:
                        dst.unlink(missing_ok=True)
        except OSError:
            pass
    if src.is_symlink():
        os.symlink(os.readlink(src), dst)
        return "symlink"
    if src.is_dir():
        if sys.platform.startswith("linux"):
            res = subprocess.run(
                ["cp", "-a", "--reflink=auto", str(src), str(dst)],
                stdout=subprocess.DEVNULL,
                stderr=subprocess.DEVNULL,
            )
            if res.returncode == 0:
                return "copy (reflink=auto)"
            if dst.exists():
                shutil.rmtree(dst, ignore_errors=True)
        shutil.copytree(src, dst, symlinks=True)
        return "copy"
    shutil.copy2(src, dst)
    return "copy"


def atomic_clone_into(src: Path, dst: Path) -> str:
    import random
    import shutil

    dst = Path(dst)
    dst.parent.mkdir(parents=True, exist_ok=True)
    tmp = dst.parent / f".{dst.name}.tmp.{os.getpid()}.{random.randint(100000, 999999)}"
    backup = None
    try:
        method = clone_path(src, tmp)
        if dst.exists() or dst.is_symlink():
            if dst.is_file() or dst.is_symlink():
                os.replace(tmp, dst)
                return method
            backup = dst.parent / f".{dst.name}.old.{os.getpid()}.{random.randint(100000, 999999)}"
            os.rename(dst, backup)
            try:
                os.rename(tmp, dst)
            except Exception:
                os.rename(backup, dst)
                raise
            shutil.rmtree(backup, ignore_errors=True)
            backup = None
            return method
        os.rename(tmp, dst)
        return method
    except Exception:
        if tmp.exists() or tmp.is_symlink():
            if tmp.is_dir() and not tmp.is_symlink():
                shutil.rmtree(tmp, ignore_errors=True)
            else:
                try:
                    tmp.unlink()
                except OSError:
                    pass
        if backup is not None and backup.exists() and not dst.exists():
            try:
                os.rename(backup, dst)
            except OSError:
                pass
        raise


def sha256_file(path: Path) -> str:
    h = hashlib.sha256()
    with path.open("rb") as f:
        while True:
            chunk = f.read(1024 * 1024)
            if not chunk:
                break
            h.update(chunk)
    return h.hexdigest()


def hash_tree_direct(root: Path, raw_path: str, hasher, skip_names: frozenset[str]) -> None:
    target, is_external = _resolve_input_path(root, raw_path)
    if not os.path.lexists(target):
        hasher.update(f"MISSING:{raw_path}\n".encode())
        return
    if target.is_symlink():
        hasher.update(f"LINK:{raw_path}->{os.readlink(target)}\n".encode())
        return
    if target.is_file():
        hasher.update(f"FILE:{raw_path}:{sha256_file(target)}\n".encode())
        return

    effective_skip = EXTERNAL_SKIP_DIR_NAMES if is_external else skip_names
    entries: list[tuple[str, Path]] = []
    for dirpath, dirnames, filenames in os.walk(target):
        dirnames[:] = sorted(d for d in dirnames if d not in effective_skip)
        filenames.sort()
        for fn in filenames:
            if fn in effective_skip:
                continue
            p = Path(dirpath) / fn
            rel = p.relative_to(target).as_posix()
            entries.append((f"{raw_path}/{rel}", p))
    for rp, p in entries:
        if p.is_symlink():
            hasher.update(f"LINK:{rp}->{os.readlink(p)}\n".encode("utf-8", errors="surrogateescape"))
        else:
            hasher.update(f"FILE:{rp}:{sha256_file(p)}\n".encode("utf-8", errors="surrogateescape"))


def hash_git_inputs(root: Path, git_paths: list[str], hasher) -> bool:
    import subprocess

    if not git_paths:
        return True
    rev_args = ["git", "-C", str(root), "rev-parse", "--verify", "HEAD"]
    if subprocess.run(rev_args, stdout=subprocess.DEVNULL, stderr=subprocess.DEVNULL).returncode != 0:
        return False

    tree_specs = [f"HEAD:{p}" for p in git_paths]
    rev = subprocess.run(["git", "-C", str(root), "rev-parse", *tree_specs], capture_output=True, text=True)
    if rev.returncode == 0:
        lines = rev.stdout.splitlines()
        if len(lines) != len(git_paths):
            return False
        for p, oid in zip(git_paths, lines):
            hasher.update(f"GIT_TREE:{p}:{oid}\n".encode())
    else:
        for p in git_paths:
            single = subprocess.run(["git", "-C", str(root), "rev-parse", f"HEAD:{p}"], capture_output=True, text=True)
            if single.returncode == 0:
                hasher.update(f"GIT_TREE:{p}:{single.stdout.strip()}\n".encode())
            else:
                hasher.update(f"GIT_TREE:{p}:NONE\n".encode())

    st = subprocess.run(
        ["git", "-C", str(root), "status", "--porcelain=v1", "-z", "-uall", "--", *git_paths],
        capture_output=True,
    )
    if st.returncode != 0:
        return False

    items = st.stdout.split(b"\0")
    i = 0
    dirty = []
    while i < len(items):
        entry = items[i]
        i += 1
        if not entry:
            continue
        status = entry[:2].decode("utf-8", errors="replace")
        rel = entry[3:].decode("utf-8", errors="surrogateescape")
        if status[0] in ("R", "C") and i < len(items):
            orig = items[i].decode("utf-8", errors="surrogateescape")
            i += 1
            dirty.append((status, rel, orig))
        else:
            dirty.append((status, rel, ""))
    dirty.sort()

    for status, rel, orig in dirty:
        full = root / rel
        if not os.path.lexists(full):
            hasher.update(f"DIRTY:{status}:{rel}:{orig}:DELETED\n".encode("utf-8", errors="surrogateescape"))
        elif full.is_symlink():
            hasher.update(f"DIRTY:{status}:{rel}:{orig}:LINK:{os.readlink(full)}\n".encode("utf-8", errors="surrogateescape"))
        elif full.is_file():
            hasher.update(f"DIRTY:{status}:{rel}:{orig}:FILE:{sha256_file(full)}\n".encode("utf-8", errors="surrogateescape"))
        elif full.is_dir():
            hash_tree_direct(root, rel, hasher, SKIP_DIR_NAMES)
    return True


def compute_key(
    root: Path,
    namespace: str,
    git_paths: list[str],
    extra_paths: list[str],
    salts: list[str],
    tool_envs: list[str],
) -> str:
    h = hashlib.sha256()
    h.update(f"NS:{namespace}\n".encode())
    all_salts = list(salts) + _tool_l2_salts(tool_envs)
    for s in sorted(all_salts):
        h.update(f"SALT:{s}\n".encode())
    if git_paths:
        if not hash_git_inputs(root, git_paths, h):
            for gp in sorted(git_paths):
                hash_tree_direct(root, gp, h, SKIP_DIR_NAMES)
    for ep in sorted(extra_paths):
        hash_tree_direct(root, ep, h, SKIP_DIR_NAMES)
    return h.hexdigest()


def default_cache_root() -> Path:
    env = os.environ.get("PEBBLE_BUILD_CACHE_DIR", "").strip()
    if env:
        return Path(env)
    xdg = os.environ.get("XDG_CACHE_HOME", "").strip()
    base = Path(xdg) if xdg else Path.home() / ".cache"
    return base / "pebble-remote-desktop-build"


def prune_namespace(ns_dir: Path, max_entries: int) -> None:
    import shutil

    if max_entries <= 0 or not ns_dir.is_dir():
        return
    entries = []
    for p in ns_dir.iterdir():
        if p.name.startswith(".") or p.name.endswith(".lock"):
            continue
        try:
            entries.append((p.stat().st_mtime, p))
        except OSError:
            continue
    if len(entries) <= max_entries:
        return
    entries.sort(reverse=True)
    for _, old in entries[max_entries:]:
        if old.is_dir() and not old.is_symlink():
            shutil.rmtree(old, ignore_errors=True)
        else:
            try:
                old.unlink()
            except OSError:
                pass


def cmd_clone(args) -> int:
    method = clone_path(Path(args.src), Path(args.dst))
    if args.print_method:
        print(method)
    return 0


def cmd_key(args) -> int:
    root = Path(args.root).resolve()
    key = compute_key(root, args.namespace, args.git_path, args.extra_path, args.salt, args.tool_env)
    print(key)
    return 0


def cmd_fetch(args) -> int:
    if os.environ.get("FORCE_REBUILD") == "1" or os.environ.get("PEBBLE_NO_BUILD_CACHE") == "1":
        return 1

    root = Path(args.root).resolve()
    out_path = Path(args.output)
    if not out_path.is_absolute():
        out_path = root / out_path
    stamp_path = Path(args.stamp)
    if not stamp_path.is_absolute():
        stamp_path = root / stamp_path

    # --- L1 fastpath: stat-fingerprint check (zero subprocesses, zero file reads) ---
    l1_fp = compute_l1_fingerprint(
        root, args.namespace, args.git_path, args.extra_path, args.salt, args.tool_env
    )
    stamp_data = read_stamp(stamp_path)
    if (
        stamp_data is not None
        and stamp_data.get("v") == STAMP_VERSION
        and stamp_data.get("l1_fp") == l1_fp
    ):
        cur_stat = output_stat(out_path, args.sentinel)
        if cur_stat is not None and cur_stat == stamp_data.get("stat"):
            if not args.quiet:
                cached_key = str(stamp_data.get("key", ""))[:12]
                print(f"{args.namespace}: up-to-date (L1 fastpath, {cached_key})")
            return 0

    # --- L2: content-addressed SHA-256 key + shared cross-worktree cache ---
    key = args.key or compute_key(
        root, args.namespace, args.git_path, args.extra_path, args.salt, args.tool_env
    )

    # Content unchanged despite mtime drift (e.g. git branch switch / touch)
    if stamp_data is not None and stamp_data.get("key") == key:
        cur_stat = output_stat(out_path, args.sentinel)
        if cur_stat is not None and cur_stat == stamp_data.get("stat"):
            write_stamp(stamp_path, key, l1_fp, out_path, args.sentinel)
            if not args.quiet:
                print(f"{args.namespace}: up-to-date ({key[:12]})")
            return 0

    cache_entry = default_cache_root() / args.namespace / key / "payload"
    if cache_entry.exists():
        try:
            method = atomic_clone_into(cache_entry, out_path)
            if args.executable and out_path.is_file():
                os.chmod(out_path, out_path.stat().st_mode | 0o111)
            write_stamp(stamp_path, key, l1_fp, out_path, args.sentinel)
            try:
                os.utime(cache_entry.parent, None)
            except OSError:
                pass
            if not args.quiet:
                print(f"{args.namespace}: restored from shared cache ({key[:12]}, {method})")
            return 0
        except Exception:
            pass

    if args.key_out:
        kp = Path(args.key_out)
        if not kp.is_absolute():
            kp = root / kp
        kp.parent.mkdir(parents=True, exist_ok=True)
        kp.write_text(f"{key}\n{l1_fp}\n", encoding="utf-8")
    return 1


def cmd_store(args) -> int:
    import random
    import shutil

    if os.environ.get("PEBBLE_NO_BUILD_CACHE") == "1":
        return 0

    root = Path(args.root).resolve()
    out_path = Path(args.output)
    if not out_path.is_absolute():
        out_path = root / out_path
    stamp_path = Path(args.stamp)
    if not stamp_path.is_absolute():
        stamp_path = root / stamp_path
    if not out_path.exists():
        return 0

    key = args.key
    l1_fp = ""
    if args.key_file:
        kf = Path(args.key_file)
        if not kf.is_absolute():
            kf = root / kf
        if kf.is_file():
            lines = [ln.strip() for ln in kf.read_text(encoding="utf-8").splitlines() if ln.strip()]
            if not key and len(lines) >= 1:
                key = lines[0]
            if len(lines) >= 2:
                l1_fp = lines[1]

    if not key:
        key = compute_key(
            root, args.namespace, args.git_path, args.extra_path, args.salt, args.tool_env
        )
    if not l1_fp:
        l1_fp = compute_l1_fingerprint(
            root, args.namespace, args.git_path, args.extra_path, args.salt, args.tool_env
        )

    write_stamp(stamp_path, key, l1_fp, out_path, args.sentinel)

    ns_dir = default_cache_root() / args.namespace
    ns_dir.mkdir(parents=True, exist_ok=True)
    entry_dir = ns_dir / key
    if not (entry_dir / "payload").exists() or os.environ.get("FORCE_REBUILD") == "1":
        lock_dir = ns_dir / f".{key}.lock"
        got_lock = False
        try:
            os.mkdir(lock_dir)
            got_lock = True
        except FileExistsError:
            pass
        if got_lock:
            tmp_entry = ns_dir / f".tmp.{key}.{os.getpid()}.{random.randint(100000, 999999)}"
            try:
                tmp_entry.mkdir(parents=True, exist_ok=True)
                clone_path(out_path, tmp_entry / "payload")
                if entry_dir.exists():
                    old_entry = ns_dir / f".old.{key}.{os.getpid()}.{random.randint(100000, 999999)}"
                    os.rename(entry_dir, old_entry)
                    try:
                        os.rename(tmp_entry, entry_dir)
                    except Exception:
                        os.rename(old_entry, entry_dir)
                        raise
                    shutil.rmtree(old_entry, ignore_errors=True)
                else:
                    os.rename(tmp_entry, entry_dir)
            except Exception:
                shutil.rmtree(tmp_entry, ignore_errors=True)
            finally:
                try:
                    os.rmdir(lock_dir)
                except OSError:
                    pass

    prune_namespace(ns_dir, args.max_entries)
    return 0


def build_parser() -> argparse.ArgumentParser:
    p = argparse.ArgumentParser(prog="build-cache.py")
    sub = p.add_subparsers(dest="cmd", required=True)

    pc = sub.add_parser("clone")
    pc.add_argument("src")
    pc.add_argument("dst")
    pc.add_argument("--print-method", action="store_true")
    pc.set_defaults(func=cmd_clone)

    def add_common(sp):
        sp.add_argument("--root", default=".")
        sp.add_argument("--namespace", required=True)
        sp.add_argument("--git-path", action="append", default=[])
        sp.add_argument("--extra-path", action="append", default=[])
        sp.add_argument("--salt", action="append", default=[])
        sp.add_argument("--tool-env", action="append", default=[])

    pk = sub.add_parser("key")
    add_common(pk)
    pk.set_defaults(func=cmd_key)

    pf = sub.add_parser("fetch")
    add_common(pf)
    pf.add_argument("--key", default="")
    pf.add_argument("--key-out", default="")
    pf.add_argument("--output", required=True)
    pf.add_argument("--stamp", required=True)
    pf.add_argument("--sentinel", default="")
    pf.add_argument("--executable", action="store_true")
    pf.add_argument("--quiet", action="store_true")
    pf.set_defaults(func=cmd_fetch)

    ps = sub.add_parser("store")
    add_common(ps)
    ps.add_argument("--key", default="")
    ps.add_argument("--key-file", default="")
    ps.add_argument("--output", required=True)
    ps.add_argument("--stamp", required=True)
    ps.add_argument("--sentinel", default="")
    ps.add_argument("--max-entries", type=int, default=8)
    ps.set_defaults(func=cmd_store)

    return p


def main() -> int:
    parser = build_parser()
    args = parser.parse_args()
    return args.func(args)


if __name__ == "__main__":
    sys.exit(main())
