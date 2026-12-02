#!/usr/bin/env python3
"""Suite EXPLAIN (ANALYZE, BUFFERS) untuk bukti query plan. Hanya pustaka standar.

SQL di bawah ini SALINAN PERSIS dari yang dikirim aplikasi (ditangkap dari log Postgres, lihat
docs/evidence/07-captured-sql.txt), dijalankan lewat PREPARE/EXECUTE dengan plan_cache_mode=force_custom_plan
seperti pool aplikasi. Hanya menyentuh database article_bench di container article-be-db.

  scripts/explain-suite.py required  > keluaran teks mentah untuk 4 query wajib
  scripts/explain-suite.py matrix    > matriks selektivitas keyword (JSON lines ke stdout)
  scripts/explain-suite.py specs     > spesifikasi mesin dan pengaturan Postgres
"""
import json
import subprocess
import sys

DB = "article_bench"
CONTAINER = "article-be-db"
COLS = "a.id, a.author_id, au.name, a.title, a.body, a.created_at, a.updated_at"

BIG = "Redaksi Nusantara"
P50 = "Probe 50 Artikel"
P5000 = "Probe 5000 Artikel"

SQL_LIST = f"SELECT {COLS}\nFROM articles a JOIN authors au ON au.id = a.author_id\n{{where}}ORDER BY a.created_at DESC, a.id DESC\nLIMIT {{limit}}"
AUTHOR_W = "a.author_id IN (SELECT id FROM authors WHERE normalize_author_name(name) = normalize_author_name(${n}::text))"
TS_W = "a.search_tsv @@ ${n}::text::tsquery"
CUR_W = "(a.created_at, a.id) < (${n}::timestamptz, ${m}::uuid)"


def q(s):
    return "'" + s.replace("'", "''") + "'"


def build(keyword=None, author=None, cursor=None):
    """Mengembalikan (PREPARE, EXECUTE) untuk kombinasi filter; urutan parameter sama dengan adapter."""
    where, types, vals = [], [], []

    def arg(t, v):
        types.append(t)
        vals.append(v)
        return len(types)

    if keyword:
        where.append(TS_W.format(n=arg("text", q(tsquery_text(keyword)))))
    if author:
        where.append(AUTHOR_W.format(n=arg("text", q(author))))
    if cursor:
        n = arg("timestamptz", q(cursor[0]))
        m = arg("uuid", q(cursor[1]))
        where.append(CUR_W.format(n=n, m=m))
    limit_n = arg("bigint", "21")
    w = ("WHERE " + "\n  AND ".join(where) + "\n") if where else ""
    sql = SQL_LIST.format(where=w, limit=f"${limit_n}")
    return f"PREPARE s({', '.join(types)}) AS\n{sql};", f"EXECUTE s({', '.join(vals)})"


def tsquery_text(word):
    # Sama dengan hasil buildTSQuery untuk satu kata tanpa spasi; kata ber-lexeme ganda dicek di bawah.
    out = psql(f"SELECT '(' || (plainto_tsquery('indonesian', {q(word)}) || plainto_tsquery('english', {q(word)}))::text || ')'")
    return out.strip()[1:-1] if out.strip().startswith("(") else out.strip()


def psql(sql, timeout=600):
    p = subprocess.run(
        ["docker", "exec", "-i", CONTAINER, "psql", "-U", "article", "-d", DB, "-X", "-q", "-At", "-v", "ON_ERROR_STOP=1"],
        input=sql, capture_output=True, text=True, timeout=timeout)
    if p.returncode != 0:
        raise RuntimeError(p.stderr.strip())
    return p.stdout


PRE = "SET plan_cache_mode = force_custom_plan;\nSET client_min_messages = error;\n"


def deep_cursor():
    row = psql("SELECT created_at, id FROM articles ORDER BY created_at DESC, id DESC OFFSET 500000 LIMIT 1").strip()
    c, i = row.split("|")
    return c, i


def required():
    cur = deep_cursor()
    cases = [
        ("Q1  daftar tanpa filter, halaman pertama", build()),
        ("Q1b daftar tanpa filter, cursor di tengah (baris ke-500.001)", build(cursor=cur)),
        ("Q2  author besar 'Redaksi Nusantara' (300.000 artikel + 1 author senama kecil), halaman pertama", build(author=BIG)),
        ("Q2b author besar, cursor di tengah", build(author=BIG, cursor=cur)),
        ("Q3  author long-tail 'Probe 50 Artikel' (50 artikel), halaman pertama", build(author=P50)),
        ("Q4  keyword 'xorvanik' (10% artikel), halaman pertama", build(keyword="xorvanik")),
    ]
    for title, (prep, exe) in cases:
        print("=" * 100)
        print(title)
        print("=" * 100)
        print(prep)
        print()
        script = PRE + "SET jit = on;\n" + prep + "\n"
        for run in (1, 2, 3):
            script += f"SELECT '@@RUN {run}';\nEXPLAIN (ANALYZE, BUFFERS, SETTINGS) {exe};\n"
        out = psql(script)
        for part in out.split("@@RUN ")[1:]:
            run, _, body = part.partition("\n")
            print(f"--- run {run} ({'pertama setelah restart/beban lain' if run == '1' else 'hangat'}) ---")
            print(body.rstrip())
            print()


NATURAL = ["yang", "the", "aplikasi", "pemerintah", "jakarta", "government"]
PROBES = ["xorvanik", "qeltrasi", "quendoral", "xavimura", "zxqvium", "qrelundo", "xorimax", "qaldenor",
          "xelitrun", "xandikor", "qmerlika", "qrindavo", "xastelor", "xenolga", "qbiratem", "qlimerak"]


def walk(node, acc):
    acc.append(node)
    for ch in node.get("Plans", []):
        walk(ch, acc)


def summarize(js):
    top = js[0]
    plan = top["Plan"]
    nodes = []
    walk(plan, nodes)
    desc = []
    for n in nodes:
        t = n["Node Type"]
        if "Scan" in t or t in ("Sort", "Incremental Sort", "Limit"):
            name = n.get("Index Name") or n.get("Relation Name") or ""
            desc.append(f"{t}({name})" if name else t)
    return {
        "exec_ms": top["Execution Time"], "plan_ms": top["Planning Time"], "rows": plan["Actual Rows"],
        "hit": plan.get("Shared Hit Blocks", 0), "read": plan.get("Shared Read Blocks", 0),
        "nodes": desc, "timeout": False,
    }


def matrix():
    cur = None
    words = [("natural", w) for w in NATURAL] + [("probe", w) for w in PROBES]
    authors = [("none", None), ("big", BIG), ("p50", P50), ("p5000", P5000)]
    for kind, w in words:
        for aname, a in authors:
            if kind == "probe" and w == "zxqvium" and aname != "none":
                continue
            try:
                prep, exe = build(keyword=w, author=a, cursor=cur)
            except RuntimeError as e:
                print(json.dumps({"word": w, "author": aname, "error": str(e)}), flush=True)
                continue
            script = PRE + "SET statement_timeout = '60s';\n" + prep + "\n"
            for run in (1, 2, 3):
                script += f"SELECT '@@RUN {run}';\nEXPLAIN (ANALYZE, BUFFERS, FORMAT JSON) {exe};\n"
            rec = {"word": w, "kind": kind, "author": aname, "runs": []}
            try:
                out = psql(script)
                for part in out.split("@@RUN ")[1:]:
                    _, _, body = part.partition("\n")
                    rec["runs"].append(summarize(json.loads(body)))
            except RuntimeError as e:
                rec["error"] = str(e)[:300]
            print(json.dumps(rec), flush=True)


def specs():
    def sh(c):
        return subprocess.run(c, shell=True, capture_output=True, text=True).stdout.strip()

    print("== Mesin ==")
    print(sh("lscpu | grep -E 'Model name|^CPU\\(s\\)|Thread|Core|MHz|L2|L3'"))
    print(sh("grep -m1 -o 'scaling_governor.*' /dev/null; cat /sys/devices/system/cpu/cpu0/cpufreq/scaling_governor 2>/dev/null | sed 's/^/governor: /'"))
    print(sh("free -h | head -2"))
    print(sh("uname -srm"))
    print(sh("lsblk -d -o NAME,MODEL,SIZE,ROTA | grep -i nvme"))
    print(sh("docker --version"))
    print("== Postgres ==")
    print(psql("SELECT version()"))
    print(psql("SELECT name || ' = ' || setting || coalesce(unit,'') FROM pg_settings WHERE name IN ('shared_buffers','work_mem','effective_cache_size','random_page_cost','seq_page_cost','jit','max_parallel_workers_per_gather','maintenance_work_mem','default_statistics_target','gin_pending_list_limit','effective_io_concurrency','max_wal_size') ORDER BY 1"))
    print("== Ukuran ==")
    print(psql("SELECT 'articles=' || count(*) FROM articles"))
    print(psql("SELECT 'authors=' || count(*) FROM authors"))
    print(psql("SELECT 'tabel (heap+toast)=' || pg_size_pretty(pg_table_size('articles')) || ', gin=' || pg_size_pretty(pg_relation_size('articles_search_tsv_idx')) || ', semua indeks=' || pg_size_pretty(pg_indexes_size('articles')) || ', total=' || pg_size_pretty(pg_total_relation_size('articles'))"))
    print(psql("SELECT indexrelid::regclass || ' ' || pg_size_pretty(pg_relation_size(indexrelid)) FROM pg_index WHERE indrelid = 'articles'::regclass ORDER BY 1"))


if __name__ == "__main__":
    {"required": required, "matrix": matrix, "specs": specs}[sys.argv[1]]()
