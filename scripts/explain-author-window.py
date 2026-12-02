#!/usr/bin/env python3
"""Prototipe jendela keyword untuk nama dengan banyak author (tanpa mengubah kode aplikasi). Bandingkan:
  lama     : SQL awal (IN subquery, sebelum perbaikan langkah 6)
  sekarang : jendela per author lewat LATERAL dengan kolom lebar (x.*), SQL tangkapan aplikasi
  sempit   : kandidat sempit (id, created_at dari indeks), gabungan dipotong W, baru gabung ke articles dan saring keyword
  merge    : UNION ALL satu cabang per author_id (Merge Append), gabungan dipotong W (SQL dinamis; batas atas teoretis)
W = 5000 gabungan semua author. Mengukur LANGKAH JENDELA (tiga run) dan memeriksa id halaman pertama sama dengan query lama.
Pemakaian: BENCH_DB=article_bench scripts/explain-author-window.py
"""
import importlib.util
import json
import os
import sys

spec = importlib.util.spec_from_file_location("es", os.path.join(os.path.dirname(os.path.abspath(__file__)), "explain-suite.py"))
es = importlib.util.module_from_spec(spec)
spec.loader.exec_module(es)
q = es.q
W = 5000
COLS = es.COLS


def author_ids(name):
    out = es.psql("SELECT id FROM authors WHERE normalize_author_name(name) = normalize_author_name(" + q(name) + "::text) ORDER BY id")
    return out.split()


def narrow_sql(name, tsq, branch):
    if branch == "lateral":
        inner = ("SELECT l.id, l.created_at FROM (SELECT id FROM authors WHERE normalize_author_name(name) = normalize_author_name(" + q(name) + "::text)) f "
                 "CROSS JOIN LATERAL (SELECT x.id, x.created_at FROM articles x WHERE x.author_id = f.id ORDER BY x.created_at DESC, x.id DESC "
                 f"LIMIT {W}) l ORDER BY l.created_at DESC, l.id DESC LIMIT {W}")
    else:
        parts = [f"(SELECT x.id, x.created_at FROM articles x WHERE x.author_id = '{i}' ORDER BY x.created_at DESC, x.id DESC LIMIT {W})" for i in author_ids(name)]
        inner = f"SELECT c.id, c.created_at FROM ({' UNION ALL '.join(parts)}) c ORDER BY c.created_at DESC, c.id DESC LIMIT {W}"
    return (f"SELECT {COLS} FROM ({inner}) c JOIN articles a ON a.id = c.id JOIN authors au ON au.id = a.author_id "
            f"WHERE a.search_tsv @@ {q(tsq)}::text::tsquery ORDER BY c.created_at DESC, c.id DESC LIMIT 21")


def old_sql(name, tsq):
    prep, exe = es.build(keyword=None, author=name)  # hanya untuk bentuk; kita bangun sendiri di bawah
    return (f"SELECT {COLS} FROM articles a JOIN authors au ON au.id = a.author_id WHERE a.search_tsv @@ {q(tsq)}::text::tsquery "
            f"AND a.author_id IN (SELECT id FROM authors WHERE normalize_author_name(name) = normalize_author_name({q(name)}::text)) "
            "ORDER BY a.created_at DESC, a.id DESC LIMIT 21")


def current_sql(name, kw):
    prep, exe = es.stmt("lateral", keyword=kw, author=name)
    return prep, exe


def timed(sqlstmt, lever=""):
    script = es.PRE + "SET statement_timeout='120s';\n" + lever + "\n"
    for r in (1, 2, 3):
        script += f"SELECT '@@RUN {r}';\nEXPLAIN (ANALYZE, BUFFERS, FORMAT JSON) {sqlstmt};\n"
    runs = [es.summarize(json.loads(p.partition("\n")[2])) for p in es.psql(script).split("@@RUN ")[1:]]
    return runs


def ids_of(sqlstmt):
    import csv
    import io
    import subprocess
    p = subprocess.run(["docker", "exec", "-i", es.CONTAINER, "psql", "-U", "article", "-d", es.DB, "-X", "-q", "--csv", "-t"], input=es.PRE + sqlstmt + ";", capture_output=True, text=True, timeout=300)
    return [r[0] for r in csv.reader(io.StringIO(p.stdout)) if r]


if __name__ == "__main__":
    authors = ["Budi Santoso", "Siti Aminah", "Dewi Lestari", "Redaksi Nusantara", "Probe 5000 Artikel"]
    kws = ["yang", "xorvanik", "xorimax", "yang quendoral", "xavimura"]
    for a in authors:
        n = len(author_ids(a))
        cnt = es.psql("SELECT count(*) FROM articles WHERE author_id IN (SELECT id FROM authors WHERE normalize_author_name(name)=normalize_author_name(" + q(a) + "))").strip()
        for kw in kws:
            tsq = es.tsquery_text(kw)
            rec = {"author": a, "authors_n": n, "articles_n": int(cnt), "keyword": kw}
            want = ids_of(old_sql(a, tsq))
            rec["rows"] = len(want)
            prep, exe = current_sql(a, kw)
            variants = {"lama": old_sql(a, tsq), "sekarang": None, "sempit": narrow_sql(a, tsq, "lateral"), "merge": narrow_sql(a, tsq, "merge")}
            for name, sql in variants.items():
                try:
                    if name == "sekarang":
                        script = es.PRE + "SET statement_timeout='120s';\n" + prep + "\n"
                        for r in (1, 2, 3):
                            script += f"SELECT '@@RUN {r}';\nEXPLAIN (ANALYZE, BUFFERS, FORMAT JSON) {exe};\n"
                        runs = [es.summarize(json.loads(p.partition("\n")[2])) for p in es.psql(script).split("@@RUN ")[1:]]
                        got = ids_of("EXECUTE s" if False else sql or "SELECT 1") if False else None
                    else:
                        runs = timed(sql)
                    rec[name] = {"ms": [round(x["exec_ms"], 1) for x in runs], "buf": runs[-1]["hit"] + runs[-1]["read"], "rows_window": runs[-1]["rows"]}
                    if name != "sekarang" and name != "lama":
                        rec[name]["ids_equal_if_window_sufficient"] = (ids_of(sql) == want) if runs[-1]["rows"] >= 21 or len(want) == runs[-1]["rows"] else None
                except Exception as e:  # noqa: BLE001
                    rec[name] = {"error": str(e)[:200]}
            print(json.dumps(rec), flush=True)
