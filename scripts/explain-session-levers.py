#!/usr/bin/env python3
"""Bandingkan pengaturan sesi Postgres (tanpa mengubah SQL aplikasi) pada ALUR PENUH ListArticles, selang-seling antar putaran
supaya derau cache/mesin tidak menumpuk pada satu pengaturan. Tiap kasus: total waktu semua langkah alur, run ke-3 (hangat),
diulang ROUNDS putaran per pengaturan; yang dilaporkan semua putaran, bukan hanya yang terbaik.

  BENCH_DB=article_bench_old scripts/explain-session-levers.py old
  BENCH_DB=article_bench     scripts/explain-session-levers.py matrix
"""
import importlib.util
import json
import os
import sys

spec = importlib.util.spec_from_file_location("es", os.path.join(os.path.dirname(os.path.abspath(__file__)), "explain-suite.py"))
es = importlib.util.module_from_spec(spec)
spec.loader.exec_module(es)

BASE_PRE = es.PRE
SETTINGS = {"bawaan": "", "rpc_1.1": "SET random_page_cost = 1.1;\n"}
ROUNDS = 3

CASES = {
    "old": [(k, a) for k in ("xlamaran", "xlamasangat", "qlamasedang", "xlamaran yang") for a in (None, es.BIG, es.P5000)],
    "matrix": [(k, a) for k in ("yang", "xorvanik", "xorimax", "xavimura", "yang quendoral", "pemerintah government", "jakarta bandung", "xorvanik qeltrasi quendoral")
               for a in (None, es.BIG, es.P5000, "Budi Santoso")] + [(None, es.BIG), (None, "Budi Santoso"), (None, None)],
}


def total(kw, a):
    path, steps = es.flow(keyword=kw, author=a)
    runs = [sum(s[2][i]["exec_ms"] for s in steps) for i in range(3)]
    buf = sum(s[2][-1]["hit"] + s[2][-1]["read"] for s in steps)
    return path, runs, buf


if __name__ == "__main__":
    which = sys.argv[1]
    for kw, a in CASES[which]:
        rec = {"keyword": kw, "author": a, "db": es.DB, "settings": {n: [] for n in SETTINGS}}
        for _ in range(ROUNDS):
            for name, sql in SETTINGS.items():
                es.PRE = BASE_PRE + sql
                try:
                    path, runs, buf = total(kw, a)
                    rec["settings"][name].append({"path": path, "run3_ms": round(runs[-1], 1), "runs_ms": [round(x, 1) for x in runs], "buffers": buf})
                except Exception as e:  # noqa: BLE001
                    rec["settings"][name].append({"error": str(e)[:120]})
        print(json.dumps(rec), flush=True)
