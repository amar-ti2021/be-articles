#!/usr/bin/env python3
"""Percobaan pengungkit sisi database untuk langkah GIN (tanpa mengubah SQL aplikasi): parameter sesi yang bisa dipasang
lewat konfigurasi pool atau SET LOCAL. Memakai SQL tangkapan aplikasi (docs/evidence/08-captured-sql.txt).

  BENCH_DB=article_bench_old scripts/explain-levers.py "xlamaran" "xlamaran yang" ...
Keluaran: JSON lines (tiap kata x pengungkit x author, tiga run).
"""
import importlib.util
import json
import os
import sys

spec = importlib.util.spec_from_file_location("es", os.path.join(os.path.dirname(os.path.abspath(__file__)), "explain-suite.py"))
es = importlib.util.module_from_spec(spec)
spec.loader.exec_module(es)

LEVERS = {
    "bawaan": "",
    "seqscan_off": "SET enable_seqscan = off;",
    "rpc_1.1": "SET random_page_cost = 1.1;",
    "seqscan_off+work_mem_64MB": "SET enable_seqscan = off; SET work_mem = '64MB';",
    "rpc_1.1+work_mem_64MB": "SET random_page_cost = 1.1; SET work_mem = '64MB';",
}


def node_info(n, out):
    out.append(n)
    for c in n.get("Plans", []):
        node_info(c, out)


def run(kw, author, lever):
    prep, exe = es.stmt("gin", keyword=kw, author=author)
    script = es.PRE + "SET statement_timeout='120s';\n" + LEVERS[lever] + "\n" + prep + "\n"
    for r in (1, 2, 3):
        script += f"SELECT '@@RUN {r}';\nEXPLAIN (ANALYZE, BUFFERS, FORMAT JSON) {exe};\n"
    res = []
    for part in es.psql(script).split("@@RUN ")[1:]:
        js = json.loads(part.partition("\n")[2])
        s = es.summarize(js)
        nodes = []
        node_info(js[0]["Plan"], nodes)
        s["heap_exact"] = sum(n.get("Exact Heap Blocks", 0) for n in nodes)
        s["heap_lossy"] = sum(n.get("Lossy Heap Blocks", 0) for n in nodes)
        s["recheck_removed"] = sum(n.get("Rows Removed by Index Recheck", 0) for n in nodes)
        res.append(s)
    return res


if __name__ == "__main__":
    for kw in sys.argv[1:]:
        for aname, a in (("none", None), ("big", es.BIG)):
            for lever in LEVERS:
                try:
                    runs = run(kw, a, lever)
                    print(json.dumps({"keyword": kw, "author": aname, "lever": lever, "runs": runs}), flush=True)
                except Exception as e:  # noqa: BLE001
                    print(json.dumps({"keyword": kw, "author": aname, "lever": lever, "error": str(e)[:200]}), flush=True)
