#!/usr/bin/env python3
"""Menjalankan lonjakan HTTP terhadap GET /articles dengan cache MATI (ARTICLE_CACHE_TTL=0) dan HIDUP (bawaan 5s),
untuk permintaan identik dan beragam. Setiap run memulai proses API baru (cache kosong) terhadap article_bench.

Mencatat per run: throughput, persentil latensi, status, sebaran X-Cache, jumlah transaksi di database selama run
(pool memakai autocommit, jadi sebanding dengan jumlah statement), dan memori proses API (RSS awal/akhir, puncak).

Prasyarat: .cache/api dan .cache/burst sudah dibangun (scripts/go.sh build -o .cache/api ./cmd/api ; ... ./cmd/burst).
Hanya pustaka standar. Keluaran: JSON lines ke stdout.
"""
import json
import os
import subprocess
import sys
import time
import urllib.request

ROOT = os.path.join(os.path.dirname(os.path.abspath(__file__)), "..")
PORT = "9081"
DSN = "postgres://article:article@127.0.0.1:9432/article_bench?sslmode=disable"
DURATION = os.environ.get("BURST_SECONDS", "12s")
CONC = os.environ.get("BURST_CONC", "64")

SCENARIOS = [
    ("identik-murah", ["-mode", "identical", "-path", "/articles?limit=20"]),
    ("identik-kata-langka", ["-mode", "identical", "-path", "/articles?query=xavimura&limit=20"]),
    ("identik-kata+author-besar", ["-mode", "identical", "-path", "/articles?query=xorvanik&author=Redaksi+Nusantara&limit=20"]),
    ("beragam-200-url-seragam", ["-mode", "varied", "-distinct", "200", "-dist", "uniform"]),
    ("beragam-5000-url-seragam", ["-mode", "varied", "-distinct", "5000", "-dist", "uniform"]),
    ("beragam-5000-url-zipf", ["-mode", "varied", "-distinct", "5000", "-dist", "zipf"]),
]


def psql(sql):
    p = subprocess.run(["docker", "exec", "-i", "article-be-db", "psql", "-U", "article", "-d", "article_bench", "-X", "-q", "-At"],
                       input=sql, capture_output=True, text=True, timeout=60)
    return p.stdout.strip()


def xacts():
    return int(psql("SELECT xact_commit FROM pg_stat_database WHERE datname='article_bench'"))


def status_kb(pid, key):
    for line in open(f"/proc/{pid}/status"):
        if line.startswith(key):
            return int(line.split()[1])
    return -1


def start_api(cache_on):
    env = dict(os.environ, ARTICLE_DSN=DSN, ARTICLE_ADDR="127.0.0.1:" + PORT)
    env.pop("ARTICLE_CACHE_TTL", None)
    if not cache_on:
        env["ARTICLE_CACHE_TTL"] = "0"
    proc = subprocess.Popen([os.path.join(ROOT, ".cache", "api")], env=env, stdout=subprocess.DEVNULL, stderr=subprocess.DEVNULL)
    for _ in range(100):
        try:
            urllib.request.urlopen(f"http://127.0.0.1:{PORT}/healthz", timeout=1).read()
            return proc
        except Exception:  # noqa: BLE001 - menunggu proses siap
            time.sleep(0.1)
    proc.terminate()
    raise RuntimeError("API tidak siap")


def run(name, args, cache_on):
    api = start_api(cache_on)
    try:
        rss0, x0 = status_kb(api.pid, "VmRSS:"), xacts()
        out = subprocess.run([os.path.join(ROOT, ".cache", "burst"), "-base", f"http://127.0.0.1:{PORT}", "-duration", DURATION,
                              "-concurrency", CONC, "-label", name, *args], capture_output=True, text=True, timeout=300)
        rec = json.loads(out.stdout)
        rec["cache"] = "hidup" if cache_on else "mati"
        rec["db_xacts"] = xacts() - x0
        rec["db_xacts_per_request"] = round(rec["db_xacts"] / max(1, rec["requests"]), 3)
        rec["rss_kb_before"], rec["rss_kb_after"], rec["rss_kb_peak"] = rss0, status_kb(api.pid, "VmRSS:"), status_kb(api.pid, "VmHWM:")
        return rec
    finally:
        api.terminate()
        api.wait(timeout=20)


if __name__ == "__main__":
    # Argumen: "nowarm" melewati pemanasan; "only=<nama>" membatasi skenario; "repeat=N" mengulang tiap skenario N kali.
    args = sys.argv[1:]
    only = next((a[5:] for a in args if a.startswith("only=")), None)
    repeat = int(next((a[7:] for a in args if a.startswith("repeat=")), "1"))
    # Pemanasan (hasil dibuang): memuat halaman data umum ke cache OS dan shared_buffers.
    if "nowarm" not in args:
        run("pemanasan", ["-mode", "varied", "-distinct", "5000", "-dist", "uniform"], False)
    for name, a in SCENARIOS:
        if only and name != only:
            continue
        for _ in range(repeat):
            for cache_on in (False, True):
                print(json.dumps(run(name, a, cache_on)), flush=True)
