#!/usr/bin/env python3
"""Audit the publication candidate, reporting locations without exposing values.

Docs and README may only use documentation addresses (192.0.2.0/24,
198.51.100.0/24, 203.0.113.0/24), loopback and the special values below.
Code and tests may also use private (RFC 1918) addresses, because NAT and
LAN-candidate logic depends on them. Email addresses must use reserved test
domains.

Use --git to inspect every staged/tracked file in a clean publication checkout.
This is a bounded secret/privacy check, not a guarantee against every secret format.
"""
from __future__ import annotations

import argparse
import ipaddress
from pathlib import Path
import re
import subprocess

PUBLIC_DIRS = ("cmd", "internal", "tests", "scripts", "tools", "ghidra", "configs", "docs", "deploy", ".github")
PUBLIC_FILES = ("README.md", "AGENTS.md", "CLAUDE.md", "THIRD_PARTY_NOTICES.md", "LICENSE", ".coderabbit.yaml", "compose.yaml",
                "Dockerfile", ".dockerignore", ".gitignore", ".env.example", "go.mod", "go.sum")
PATTERNS = {
    "private-key material": re.compile(r"-----BEGIN (?:RSA |EC |OPENSSH |DSA |ENCRYPTED )?PRIVATE KEY-----"),
    "GitHub token": re.compile(r"\b(?:gh[pousr]_[A-Za-z0-9]{30,}|github_pat_[A-Za-z0-9_]{30,})\b"),
    "cloud access key": re.compile(r"\b(?:AKIA|ASIA)[A-Z0-9]{16}\b"),
    "personal home path": re.compile(r"/(?:home|Users)/[A-Za-z0-9_.-]+/"),
    "email address": re.compile(r"\b[A-Za-z0-9._%+-]+@[A-Za-z0-9.-]+\.[A-Za-z]{2,}\b"),
}
DOCUMENTATION_NETWORKS = tuple(ipaddress.IPv4Network(value) for value in
                             ("0.0.0.0/32", "127.0.0.0/8", "192.0.2.0/24", "198.51.100.0/24",
                              "203.0.113.0/24", "255.255.255.255/32",
                              # Multicast: rejected-address test cases, never infrastructure.
                              "224.0.0.0/4",
                              # Benchmarking (RFC 2544), never a host: 187's relay port markers.
                              "198.18.0.0/15"))
PRIVATE_NETWORKS = tuple(ipaddress.IPv4Network(value) for value in ("10.0.0.0/8", "172.16.0.0/12", "192.168.0.0/16"))
# The whole domain must be reserved: person@example.com.customer.org is not.
RESERVED_MAIL = re.compile(r"@(?:[A-Za-z0-9-]+\.)*(?:example\.(?:com|net|org)|[A-Za-z0-9-]+\.(?:test|invalid|example))$")
# Exact values that are not infrastructure, by file.
ALLOWED = {
    # The WCC client's built-in placeholder for the e-mail field (0x006e3860).
    ("docs/games/wcc/analysis.md", "qwerty@keyboard.com"),
    ("internal/games/wcc/game_test.go", "qwerty@keyboard.com"),
    # Byte-reversed renderings of documentation addresses: the wrong byte
    # order this fixture proves the server never sends.
    ("internal/games/tdu/testdata/native-bootstrap-address.json", "77.113.0.203"),
    ("docs/games/tdu/startup-handoff.md", "141.2.0.192"),
    # The directory address that obstructs TDU startup (not a host).
    ("docs/games/tdu/startup-handoff.md", "0.0.0.1"),
}
SELF = "tools/publication_audit.py"  # its allowlist names the values above
FORBIDDEN_SUFFIXES = (".pem", ".key", ".pfx", ".p12", ".iso", ".ovl", ".umd", ".ps2", ".pcap", ".pcapng", ".log", ".raw", ".pyc", ".bin", ".irx", ".img", ".p2s", ".elf", ".soz", ".unpacked", ".lin", ".data")


def candidate_files(root: Path, *, git: bool = False) -> list[Path]:
    if git:
        output = subprocess.check_output(["git", "ls-files", "-z", "--cached"], cwd=root)
        return [root / name.decode() for name in output.split(b"\0") if name]
    paths = [root / name for name in PUBLIC_FILES if (root / name).exists()]
    for directory in PUBLIC_DIRS:
        paths.extend(path for path in (root / directory).rglob("*")
                     if path.is_file() and "__pycache__" not in path.parts and not any(p.endswith(".egg-info") for p in path.parts))
    return sorted(paths)


def inspect(path: Path, relative: str = "") -> list[tuple[int, str]]:
    documentation = relative.startswith("docs/") or relative == "README.md"
    allowed = lambda value: relative == SELF or (relative, value) in ALLOWED
    findings = []
    lowered = path.name.lower()
    if (lowered.endswith(FORBIDDEN_SUFFIXES) or ".sqlite" in lowered or lowered.endswith(".db")
            or lowered in ("id_rsa", "id_ed25519") or lowered.startswith(".env") and lowered != ".env.example"):
        return [(0, "private/runtime artifact filename")]
    if relative.startswith("docs/images/") and lowered.endswith((".png", ".jpg", ".jpeg", ".gif", ".webp")):
        return []  # project artwork, reviewed by hand
    if path.is_symlink():
        return [(0, "symlink requires separate review")]
    try:
        content = path.read_text(encoding="utf-8")
    except (UnicodeDecodeError, OSError):
        return [(0, "unreadable or non-text artifact")]
    for number, line in enumerate(content.splitlines(), 1):
        for label, pattern in PATTERNS.items():
            for match in pattern.finditer(line):
                if label == "email address" and (RESERVED_MAIL.search(match.group()) or allowed(match.group())):
                    continue
                findings.append((number, label))
        for match in re.finditer(r"\b(?:\d{1,3}\.){3}\d{1,3}\b", line):
            try:
                address = ipaddress.IPv4Address(match.group())
            except ValueError:
                continue
            if allowed(str(address)) or any(address in network for network in DOCUMENTATION_NETWORKS):
                continue
            if not documentation and any(address in network for network in PRIVATE_NETWORKS):
                continue
            findings.append((number, "non-example network address"))
    return findings


def main() -> int:
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--root", type=Path, default=Path.cwd())
    parser.add_argument("--git", action="store_true")
    args = parser.parse_args()
    if not args.root.is_dir():
        # An empty scan of a missing tree must not pass as a clean audit.
        print(f"Audit root {args.root} is not a directory.")
        return 2
    paths = candidate_files(args.root, git=args.git)
    failures = 0
    for path in paths:
        for line, label in inspect(path, path.relative_to(args.root).as_posix()):
            print(f"{path.relative_to(args.root)}:{line}: {label}")
            failures += 1
    print(f"Audited {len(paths)} publication files; {failures} findings. No matched values printed.")
    return int(bool(failures))


if __name__ == "__main__":
    raise SystemExit(main())
