\encoding UTF8
\pset pager off
\pset border 1
SET client_min_messages = notice;

\echo '=== A. Panjang token maksimum (huruf ASCII): berapa lexeme terbentuk? ==='
SELECT n AS panjang, length(to_tsvector('simple', repeat('a', n))) AS lexeme_simple,
       length(to_tsvector('indonesian', repeat('a', n))) AS lexeme_indonesian,
       length(to_tsvector('english', repeat('a', n))) AS lexeme_english
FROM unnest(ARRAY[1000, 2000, 2045, 2046, 2047, 2048, 2049, 3000, 100000]) AS n;

\echo '=== B. Token multibyte (huruf e-akut, 2 byte/karakter): batas dalam karakter atau byte? ==='
SELECT n AS karakter, n*2 AS byte, length(to_tsvector('simple', repeat('é', n))) AS lexeme_simple
FROM unnest(ARRAY[1000, 1022, 1023, 1024, 1025]) AS n;

\echo '=== C. Token campuran huruf+angka dan URL panjang ==='
SELECT 'campuran 2046' AS kasus, length(to_tsvector('simple', repeat('a1', 1023))) AS lexeme
UNION ALL SELECT 'campuran 2048', length(to_tsvector('simple', repeat('a1', 1024)))
UNION ALL SELECT 'url path 3000', length(to_tsvector('simple', 'https://contoh.com/' || repeat('a', 3000)))
UNION ALL SELECT 'url path 100', length(to_tsvector('simple', 'https://contoh.com/' || repeat('a', 100)));

\echo '=== D. Token di dalam kalimat: hanya token terlalu panjang yang hilang ==='
SELECT to_tsvector('simple', 'awal ' || repeat('x', 3000) || ' akhir')::text AS tsvector;

\echo '=== E. Emoji dan simbol: token apa yang dikenali parser? ==='
SELECT alias, token FROM ts_debug('simple', 'halo😀dunia 😀😀😀 👍🏽 ❤️ 🇮🇩 1️⃣ #tagar @user kata😀');
\echo '--- tsvector hasilnya (simple / indonesian / english)'
SELECT to_tsvector('simple', 'halo😀dunia 😀😀😀 👍🏽 ❤️ 🇮🇩 1️⃣ #tagar @user kata😀')::text AS simple,
       to_tsvector('indonesian', 'halo😀dunia 😀😀😀 👍🏽 ❤️ 🇮🇩 1️⃣ #tagar @user kata😀')::text AS indonesian;
SELECT length(to_tsvector('simple', repeat('😀', 100000))) AS lexeme_untuk_100000_emoji;

\echo '=== F. Posisi dan jumlah posisi per lexeme ==='
SELECT lexeme, positions[1:3] AS tiga_posisi_pertama, cardinality(positions) AS jumlah_posisi, positions[cardinality(positions)] AS posisi_terakhir
FROM unnest(to_tsvector('simple', repeat('kata ', 20000) || 'akhir')) WHERE lexeme IN ('kata','akhir');

\echo '=== G. Dokumen dengan lexeme unik terbanyak (batas ukuran tsvector sekitar 1 MiB) ==='
SELECT 'token latin unik 7 karakter' AS kasus, length(v) AS lexeme, pg_column_size(v) AS byte_tsvector
FROM (SELECT to_tsvector('indonesian', left(string_agg('w' || lpad(i::text, 5, '0'), ' '), 100000)) || to_tsvector('english', left(string_agg('w' || lpad(i::text, 5, '0'), ' '), 100000)) AS v
      FROM generate_series(0, 14285) i) s;

\echo '=== H. Sisi query: token panjang dan emoji pada plainto_tsquery ==='
SELECT 'emoji saja' AS query, plainto_tsquery('indonesian', '😀')::text AS tsquery, numnode(plainto_tsquery('indonesian', '😀')) AS node
UNION ALL SELECT 'halo + emoji', plainto_tsquery('indonesian', 'halo 😀')::text, numnode(plainto_tsquery('indonesian', 'halo 😀'))
UNION ALL SELECT 'token 3000 huruf', plainto_tsquery('indonesian', repeat('a', 3000))::text, numnode(plainto_tsquery('indonesian', repeat('a', 3000)))
UNION ALL SELECT 'halo + token 3000', plainto_tsquery('indonesian', 'halo ' || repeat('a', 3000))::text, numnode(plainto_tsquery('indonesian', 'halo ' || repeat('a', 3000)));
