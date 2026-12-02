#!/usr/bin/env python3
"""Mengubah keluaran JSON lines dari `explain-suite.py compare` menjadi tabel markdown. Hanya pustaka standar."""
import json
import sys

rows = [json.loads(line) for line in open(sys.argv[1])]
print("| keyword | DF | author | query lama (run 3) | alur baru (run 3) | jalur | baris | id halaman 1/2 identik |")
print("|---|---:|---|---|---|---|---:|---|")
for r in rows:
    if r.get("empty_after_term_filter"):
        print(f"| `{r['keyword']}` | — | semua | semua kata dibuang (tanpa lexeme): aplikasi menjawab halaman kosong tanpa query | | | 0 | |")
        continue

    def cell(runs, err):
        if err or not runs:
            return "GAGAL: " + (err or "tidak ada data")[:60]
        c = runs[-1]
        return f"{c['exec_ms']:.1f} ms · {c['hit'] + c['read']} buf"

    ids = r.get("ids")
    ok = "ERROR: " + r.get("ids_error", "")[:50] if not ids else " / ".join("ya" if x[1] else "**TIDAK**" for x in ids)
    rows_n = r["base"][-1]["rows"] if r.get("base") else "?"
    print(f"| `{r['keyword']}` | {r['df']} | {r['author']} | {cell(r.get('base'), r.get('base_error'))} | "
          f"{cell(r.get('after'), r.get('after_error'))} | {r.get('path', '?')} | {rows_n} | {ok} |")
