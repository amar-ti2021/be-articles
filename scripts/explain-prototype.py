#!/usr/bin/env python3
"""Prototipe strategi query alternatif (bukan kode produk) untuk dibandingkan dengan query aplikasi pada article_bench.

  baseline : SQL aplikasi saat ini
  window   : saring keyword hanya pada W baris terbaru (per author lewat LATERAL bila ada)
  gin      : paksa jalur GIN lewat CTE MATERIALIZED, urutkan setelahnya
  lateral  : author tanpa keyword, top-k per author lalu gabung

Pemakaian: scripts/explain-prototype.py [W]
"""
import json, subprocess, sys
import os
import importlib.util
spec = importlib.util.spec_from_file_location("es", os.path.join(os.path.dirname(os.path.abspath(__file__)), 'explain-suite.py'))
es = importlib.util.module_from_spec(spec); spec.loader.exec_module(es)
q, psql = es.q, es.psql
COLS = es.COLS
W = int(sys.argv[1]) if len(sys.argv) > 1 else 5000

def tsq(w): return q(es.tsquery_text(w))
AUTH = "SELECT id FROM authors WHERE normalize_author_name(name) = normalize_author_name({a}::text)"

def strategies(word, author):
    t = tsq(word) if word else None
    out = {}
    # A: query asli (baseline)
    where = []
    if t: where.append(f"a.search_tsv @@ {t}::text::tsquery")
    if author: where.append(f"a.author_id IN ({AUTH.format(a=q(author))})")
    w = ("WHERE " + " AND ".join(where)) if where else ""
    out["baseline"] = f"SELECT {COLS} FROM articles a JOIN authors au ON au.id=a.author_id {w} ORDER BY a.created_at DESC, a.id DESC LIMIT 21"
    # B: jendela terbatas W baris terbaru (per author via LATERAL bila ada), saring keyword di dalamnya
    if author:
        inner = f"SELECT a.* FROM authors a0 CROSS JOIN LATERAL (SELECT x.* FROM articles x WHERE x.author_id = a0.id ORDER BY x.created_at DESC, x.id DESC LIMIT {W}) a WHERE a0.id IN ({AUTH.format(a=q(author))})"
        # urutkan lagi sebelum disaring
        inner = f"SELECT * FROM ({inner}) z ORDER BY created_at DESC, id DESC LIMIT {W}"
    else:
        inner = f"SELECT a.* FROM articles a ORDER BY a.created_at DESC, a.id DESC LIMIT {W}"
    flt = f"WHERE w.search_tsv @@ {t}::text::tsquery" if t else ""
    out["window"] = f"SELECT {COLS.replace('a.','w.')} FROM ({inner}) w JOIN authors au ON au.id=w.author_id {flt} ORDER BY w.created_at DESC, w.id DESC LIMIT 21"
    # C: GIN dipaksa lewat CTE MATERIALIZED
    if t:
        wh = [f"a.search_tsv @@ {t}::text::tsquery"]
        if author: wh.append(f"a.author_id IN ({AUTH.format(a=q(author))})")
        out["gin"] = f"WITH m AS MATERIALIZED (SELECT a.id, a.created_at FROM articles a WHERE {' AND '.join(wh)}) SELECT {COLS} FROM (SELECT * FROM m ORDER BY created_at DESC, id DESC LIMIT 21) m JOIN articles a ON a.id=m.id JOIN authors au ON au.id=a.author_id ORDER BY a.created_at DESC, a.id DESC"
    # D: author tanpa keyword via LATERAL top-k per author
    if author and not word:
        out["lateral"] = f"SELECT {COLS.replace('a.','x.')} FROM authors a0 CROSS JOIN LATERAL (SELECT * FROM articles a WHERE a.author_id = a0.id ORDER BY a.created_at DESC, a.id DESC LIMIT 21) x JOIN authors au ON au.id=x.author_id WHERE a0.id IN ({AUTH.format(a=q(author))}) ORDER BY x.created_at DESC, x.id DESC LIMIT 21"
    return out

def run(word, author, which):
    s = strategies(word, author)
    if which not in s: return None
    script = es.PRE + "SET statement_timeout='20s';\n"
    script += f"SELECT '@@'; EXPLAIN (ANALYZE, BUFFERS, FORMAT JSON) {s[which]};\n" * 3
    try:
        out = psql(script)
    except RuntimeError as e:
        return {"err": str(e)[:80]}
    last = out.split("@@\n")[-1]
    js = json.loads(last)
    r = es.summarize(js)
    return r

cases = [(None,"Redaksi Nusantara"),(None,"Probe 5000 Artikel"),
 ("xavimura",None),("zxqvium",None),("xorimax",None),("qaldenor",None),("qbiratem",None),("qlimerak",None),("quendoral",None),("qeltrasi",None),("yang",None),("xorvanik",None),
 ("yang","Redaksi Nusantara"),("xorvanik","Redaksi Nusantara"),("qrindavo","Redaksi Nusantara"),("xenolga","Redaksi Nusantara"),("xavimura","Redaksi Nusantara"),("xastelor","Redaksi Nusantara"),("qlimerak","Probe 5000 Artikel"),("xorvanik","Probe 5000 Artikel")]
print(f"W={W}")
print(f"{'kata':10} {'author':20} {'strategi':9} {'rows':>4} {'ms':>9} {'buf':>9}")
for word, author in cases:
    for which in ("baseline","window","gin","lateral"):
        r = run(word, author, which)
        if r is None: continue
        if "err" in r: print(f"{str(word):10} {str(author)[:20]:20} {which:9} ERR {r['err']}"); continue
        print(f"{str(word):10} {str(author)[:20]:20} {which:9} {r['rows']:>4} {r['exec_ms']:>9.1f} {r['hit']+r['read']:>9}", flush=True)
