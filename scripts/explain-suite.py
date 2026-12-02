#!/usr/bin/env python3
"""Suite EXPLAIN (ANALYZE, BUFFERS) untuk bukti query plan. Hanya pustaka standar.

SQL di bawah ini SALINAN PERSIS dari yang dikirim aplikasi (ditangkap dari log Postgres, lihat
docs/evidence/07-captured-sql.txt), dijalankan lewat PREPARE/EXECUTE dengan plan_cache_mode=force_custom_plan
seperti pool aplikasi. Hanya menyentuh database article_bench di container article-be-db.

  scripts/explain-suite.py required        > teks mentah untuk query wajib, SQL BASELINE (sebelum perubahan, hanya untuk arsip)
  scripts/explain-suite.py matrix          > matriks keyword BASELINE (JSON lines)
  scripts/explain-suite.py after-required  > teks mentah query wajib, SQL SESUDAH perubahan (ditangkap dari aplikasi)
  scripts/explain-suite.py after-matrix    > matriks keyword SESUDAH, mengikuti alur aplikasi: jendela -> probe -> GIN
  scripts/explain-suite.py crosscheck      > membandingkan daftar id halaman pertama dan kedua: query lama vs alur baru
  scripts/explain-suite.py compare "kata1" "kata dua" ...   > per keyword (boleh multi-kata) x author none/big/p5000: query lama vs alur baru
  scripts/explain-suite.py specs           > spesifikasi mesin dan pengaturan Postgres

Lingkungan: BENCH_DB (bawaan article_bench; harus berawalan article_bench).

Mode "after-*" memakai SQL dari docs/evidence/08-captured-sql.txt (ditangkap dari log Postgres saat aplikasi berjalan);
hanya nilai parameternya yang diganti. Alur keputusan (jendela penuh? jendela habis?) mengikuti internal/article/postgres/list.go.
"""
import json
import os
import re
import subprocess
import sys

DB = os.environ.get("BENCH_DB", "article_bench")
if not DB.startswith("article_bench"):
    sys.exit("BENCH_DB harus diawali article_bench")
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


def tsquery_text(keyword):
    """Sama dengan Store.buildTSQuery: tiap kata (dipisah spasi) = Indonesia ATAU Inggris, antar kata AND, kata tanpa lexeme dibuang.
    Mengembalikan "" bila semua kata dibuang (aplikasi menjawab halaman kosong tanpa menyentuh tabel)."""
    terms = "ARRAY[" + ", ".join(q(t) for t in keyword.split()) + "]::text[]"
    return psql("SELECT coalesce(string_agg('(' || q::text || ')', ' & '), '') FROM (SELECT plainto_tsquery('indonesian', t) || "
                f"plainto_tsquery('english', t) AS q FROM unnest({terms}) AS t) s WHERE numnode(q) > 0").strip()


def psql(sql, timeout=600):
    p = subprocess.run(
        ["docker", "exec", "-i", CONTAINER, "psql", "-U", "article", "-d", DB, "-X", "-q", "-At", "-v", "ON_ERROR_STOP=1"],
        input=sql, capture_output=True, text=True, timeout=timeout)
    if p.returncode != 0:
        raise RuntimeError(p.stderr.strip())
    return p.stdout


PRE = "SET plan_cache_mode = force_custom_plan;\nSET client_min_messages = error;\n" + os.environ.get("BENCH_SESSION_SQL", "") + "\n"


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


# ---------------------------------------------------------------------------------------------------------------------
# Mode "sesudah": SQL aplikasi hasil tangkapan, dengan parameter diganti.
# ---------------------------------------------------------------------------------------------------------------------

CAPTURE = os.path.join(os.path.dirname(os.path.abspath(__file__)), "..", "docs", "evidence", "08-captured-sql.txt")
WINDOW = "5000"
LIMIT = "21"


def shape_of(sql):
    kind = ("gin" if "hits AS" in sql else "probe" if sql.lstrip().startswith("SELECT count") else
            "lateral" if "LATERAL" in sql else "newest")
    return (kind, "search_tsv @@" in sql, "normalize_author_name($" in sql, "::timestamptz" in sql)


def load_templates():
    """Peta bentuk -> (sql, peran tiap parameter). Peran: author, tsq, cursor_ts, cursor_id, limit, window."""
    body = open(CAPTURE).read().split("\n\n", 1)[1].strip().split("\n\n")
    out = {}
    for blk in body:
        sql, _, par = blk.partition("\n-- Parameters: ")
        vals = {int(i): v.replace("''", "'") for i, v in re.findall(r"\$(\d+) = '((?:[^']|'')*)'", par)}
        roles = {}
        for rx, role in ((r"normalize_author_name\(\$(\d+)::text\)", "author"), (r"\$(\d+)::text::tsquery", "tsq"),
                         (r"\$(\d+)::timestamptz", "cursor_ts"), (r"\$(\d+)::uuid", "cursor_id")):
            for m in re.finditer(rx, sql):
                roles[int(m.group(1))] = role
        for i, v in vals.items():
            if i not in roles:
                roles[i] = {LIMIT: "limit", WINDOW: "window"}[v]
        out.setdefault(shape_of(sql), (sql, roles))
    return out


TEMPLATES = None


def stmt(kind, keyword=None, author=None, cursor=None):
    """(PREPARE, EXECUTE) dari bentuk tangkapan yang cocok."""
    global TEMPLATES
    if TEMPLATES is None:
        TEMPLATES = load_templates()
    key = (kind, kind in ("gin",) or (keyword is not None and kind != "probe"), author is not None, cursor is not None)
    if kind == "probe":
        key = ("probe", False, author is not None, cursor is not None)
    if key not in TEMPLATES:
        raise KeyError(f"tidak ada tangkapan untuk bentuk {key}")
    sql, roles = TEMPLATES[key]
    vals = {"limit": LIMIT, "window": WINDOW}
    if author is not None:
        vals["author"] = author
    if keyword is not None:
        vals["tsq"] = tsquery_text(keyword)
    if cursor is not None:
        vals["cursor_ts"], vals["cursor_id"] = cursor
    args = [q(vals[roles[i]]) for i in sorted(roles)]
    return "PREPARE s AS\n" + sql.strip() + ";", "EXECUTE s(" + ", ".join(args) + ")"


def explain_json(kind, **kw):
    prep, exe = stmt(kind, **kw)
    script = PRE + "SET statement_timeout = '60s';\n" + prep + "\n"
    for run in (1, 2, 3):
        script += f"SELECT '@@RUN {run}';\nEXPLAIN (ANALYZE, BUFFERS, FORMAT JSON) {exe};\n"
    runs = []
    for part in psql(script).split("@@RUN ")[1:]:
        js = json.loads(part.partition("\n")[2])
        r = summarize(js)
        root = js[0]["Plan"]
        r["child_rows"] = root["Plans"][0]["Actual Rows"] if root.get("Plans") else None  # untuk probe: hasil count(*)
        runs.append(r)
    return runs


def flow(keyword=None, author=None, cursor=None):
    """Mengikuti alur ListArticles. Mengembalikan (path, daftar (nama, kind, runs))."""
    kw = dict(keyword=keyword, author=author, cursor=cursor)
    if keyword is None:
        kind = "lateral" if author else "newest"
        return ("author" if author else "terbaru"), [(kind, kind, explain_json(kind, **kw))]
    base = "lateral" if author else "newest"
    steps = [("jendela", base, explain_json(base, **kw))]
    if steps[0][2][-1]["rows"] >= int(LIMIT):
        return "jendela", steps
    probe = explain_json("probe", author=author, cursor=cursor)
    steps.append(("probe", "probe", probe))
    if probe[-1]["child_rows"] < int(WINDOW):
        return "jendela-habis", steps
    steps.append(("gin", "gin", explain_json("gin", **kw)))
    return "gin", steps


def after_required():
    cur = deep_cursor()
    cases = [
        ("Q1  daftar tanpa filter, halaman pertama", {}),
        ("Q1b daftar tanpa filter, cursor di tengah (baris ke-500.001)", {"cursor": cur}),
        ("Q2  author besar 'Redaksi Nusantara', halaman pertama", {"author": BIG}),
        ("Q2b author besar, cursor di tengah", {"author": BIG, "cursor": cur}),
        ("Q3  author long-tail 'Probe 50 Artikel', halaman pertama", {"author": P50}),
        ("Q4  keyword 'xorvanik' (10% artikel), halaman pertama", {"keyword": "xorvanik"}),
        ("Q4b keyword langka 'xavimura' (10 artikel), halaman pertama", {"keyword": "xavimura"}),
        ("Q4c keyword 'xorimax' (1%, hanya di 10% waktu tertua), halaman pertama", {"keyword": "xorimax"}),
        ("Q5  keyword 'xorvanik' + author besar", {"keyword": "xorvanik", "author": BIG}),
        ("Q5b keyword langka 'xavimura' + author besar", {"keyword": "xavimura", "author": BIG}),
        ("Q6  keyword 'xorvanik', cursor di tengah", {"keyword": "xorvanik", "cursor": cur}),
        ("Q6b keyword 'xavimura' + author besar, cursor di tengah", {"keyword": "xavimura", "author": BIG, "cursor": cur}),
    ]
    for title, kw in cases:
        path, steps = flow(**kw)
        print("=" * 100)
        print(f"{title}\nalur aplikasi: {' -> '.join(n for n, _, _ in steps)}   (jalur: {path})")
        print("=" * 100)
        for name, kind, _ in steps:
            prep, exe = stmt(kind, **{k: v for k, v in kw.items() if not (kind == "probe" and k == "keyword")})
            script = PRE + "SET jit = on;\n" + prep + "\n"
            for run in (1, 2, 3):
                script += f"SELECT '@@RUN {run}';\nEXPLAIN (ANALYZE, BUFFERS, SETTINGS) {exe};\n"
            print(f"##### statement: {name}\n{prep}\n{exe}\n")
            for part in psql(script).split("@@RUN ")[1:]:
                run, _, body = part.partition("\n")
                print(f"--- run {run} ({'pertama setelah restart/beban lain' if run == '1' else 'hangat'}) ---")
                print(body.rstrip())
                print()


def after_matrix():
    words = [("natural", w) for w in NATURAL] + [("probe", w) for w in PROBES]
    for kind, w in words:
        for aname, a in [("none", None), ("big", BIG), ("p50", P50), ("p5000", P5000)]:
            if w == "zxqvium" and aname != "none":
                continue
            rec = {"word": w, "kind": kind, "author": aname}
            try:
                path, steps = flow(keyword=w, author=a)
                rec["path"] = path
                rec["steps"] = [{"name": n, "runs": r} for n, _, r in steps]
                rec["rows"] = steps[-1][2][-1]["rows"] if path != "jendela-habis" else steps[0][2][-1]["rows"]
                rec["runs"] = [{"exec_ms": sum(s[2][i]["exec_ms"] for s in steps), "hit": sum(s[2][i]["hit"] for s in steps),
                                "read": sum(s[2][i]["read"] for s in steps), "rows": rec["rows"]} for i in range(3)]
            except Exception as e:  # noqa: BLE001 - dicatat apa adanya di keluaran bukti
                rec["error"] = str(e)[:300]
            print(json.dumps(rec), flush=True)


def run_ids(prep, exe):
    # CSV agar body bertanda baris baru tidak merusak pemisahan baris; hanya kolom pertama (id) yang dipakai.
    import csv
    import io
    p = subprocess.run(
        ["docker", "exec", "-i", CONTAINER, "psql", "-U", "article", "-d", DB, "-X", "-q", "--csv", "-t", "-v", "ON_ERROR_STOP=1"],
        input=PRE + "SET statement_timeout = '120s';\n" + prep + "\n" + exe + ";\n", capture_output=True, text=True, timeout=600)
    if p.returncode != 0:
        raise RuntimeError(p.stderr.strip())
    return [row[0] for row in csv.reader(io.StringIO(p.stdout)) if row]


def new_ids(keyword=None, author=None, cursor=None):
    """Menjalankan alur aplikasi (bukan EXPLAIN) dan mengembalikan id hasil."""
    kw = dict(keyword=keyword, author=author, cursor=cursor)
    if keyword is None:
        return run_ids(*stmt("lateral" if author else "newest", **kw))
    ids = run_ids(*stmt("lateral" if author else "newest", **kw))
    if len(ids) >= int(LIMIT):
        return ids
    count = run_ids(*stmt("probe", author=author, cursor=cursor))
    if int(count[0]) < int(WINDOW):
        return ids
    return run_ids(*stmt("gin", **kw))


def crosscheck():
    """Untuk setiap kombinasi kata x author: halaman pertama, lalu halaman kedua memakai kursor dari halaman pertama.
    Query lama (SQL baseline dengan LIMIT 21) dan alur baru harus mengembalikan id yang sama dan berurutan sama."""
    words = NATURAL + PROBES
    total = bad = 0
    for w in words:
        for aname, a in [("none", None), ("big", BIG), ("p50", P50), ("p5000", P5000)]:
            cursor = None
            for page in (1, 2):
                old = run_ids(*build(keyword=w, author=a, cursor=cursor))
                new = new_ids(keyword=w, author=a, cursor=cursor)
                total += 1
                ok = old == new
                bad += not ok
                print(f"{'OK  ' if ok else 'BEDA'} kata={w:10} author={aname:6} halaman={page} baris={len(old):2}", flush=True)
                if not ok:
                    print("   lama:", old[:3], "...\n   baru:", new[:3], "...")
                if len(old) < int(LIMIT):
                    break
                last = psql("SELECT created_at, id FROM articles WHERE id = '" + old[int(LIMIT) - 2] + "'").strip().split("|")
                cursor = (last[0], last[1])
    print(f"RINGKASAN: {total - bad} dari {total} pemeriksaan identik")
    sys.exit(1 if bad else 0)


def explain_plain(prep, exe):
    script = PRE + "SET statement_timeout = '120s';\n" + prep + "\n"
    for run in (1, 2, 3):
        script += f"SELECT '@@RUN {run}';\nEXPLAIN (ANALYZE, BUFFERS, FORMAT JSON) {exe};\n"
    return [summarize(json.loads(part.partition("\n")[2])) for part in psql(script).split("@@RUN ")[1:]]


def check_ids(keyword, author):
    """Halaman 1 dan 2: id query lama vs alur baru. Mengembalikan daftar (halaman, identik, baris)."""
    res, cursor = [], None
    for page in (1, 2):
        old = run_ids(*build(keyword=keyword, author=author, cursor=cursor))
        new = new_ids(keyword=keyword, author=author, cursor=cursor)
        res.append((page, old == new, len(old)))
        if len(old) < int(LIMIT):
            break
        last = psql("SELECT created_at, id FROM articles WHERE id = '" + old[int(LIMIT) - 2] + "'").strip().split("|")
        cursor = (last[0], last[1])
    return res


def compare(keywords, authors):
    """Untuk tiap keyword (boleh multi-kata) x author: DF, plan query lama (3 run), plan alur baru (3 run), kesamaan id.
    Setiap kegagalan atau timeout dicatat apa adanya di keluaran."""
    for kw in keywords:
        tsq = tsquery_text(kw)
        if not tsq:
            print(json.dumps({"keyword": kw, "empty_after_term_filter": True}), flush=True)
            continue
        df = int(psql("SET client_min_messages=error; SELECT count(*) FROM articles WHERE search_tsv @@ " + q(tsq) + "::text::tsquery").strip().splitlines()[-1])
        for aname, a in authors:
            rec = {"keyword": kw, "tsquery": tsq, "df": df, "author": aname}
            for label, fn in (("base", lambda: explain_plain(*build(keyword=kw, author=a))),
                              ("after", lambda: flow(keyword=kw, author=a))):
                try:
                    if label == "base":
                        rec["base"] = fn()
                    else:
                        path, steps = fn()
                        rec["path"] = path
                        rec["steps"] = [{"name": n, "runs": r} for n, _, r in steps]
                        rec["after"] = [{"exec_ms": sum(st[2][i]["exec_ms"] for st in steps), "hit": sum(st[2][i]["hit"] for st in steps),
                                         "read": sum(st[2][i]["read"] for st in steps),
                                         "rows": steps[0][2][i]["rows"] if path == "jendela-habis" else steps[-1][2][i]["rows"]} for i in range(3)]
                except Exception as e:  # noqa: BLE001
                    rec[label + "_error"] = str(e)[:300]
            try:
                rec["ids"] = check_ids(kw, a)
            except Exception as e:  # noqa: BLE001
                rec["ids_error"] = str(e)[:300]
            print(json.dumps(rec), flush=True)


if __name__ == "__main__":
    {"required": required, "matrix": matrix, "specs": specs, "after-required": after_required, "after-matrix": after_matrix, "crosscheck": crosscheck,
     "compare": lambda: compare(sys.argv[2:], [("none", None), ("big", BIG), ("p5000", P5000)])}[sys.argv[1]]()
