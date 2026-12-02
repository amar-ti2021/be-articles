-- Skema awal. Alasan tiap keputusan: docs/decisions.md.

-- Normalisasi nama author untuk filter `author`: huruf kecil, spasi tepi dipangkas, whitespace
-- berulang digabung jadi satu. "Whitespace" = spasi, tab, CR, LF (eksplisit; NBSP dan sejenisnya
-- tidak ditangani). Satu definisi ini dipakai oleh indeks DAN query supaya selalu konsisten.
-- IMMUTABLE karena dipakai di indeks ekspresi. lower() mengikuti collation database (en_US.utf8).
CREATE FUNCTION normalize_author_name(text) RETURNS text
    LANGUAGE sql IMMUTABLE STRICT PARALLEL SAFE
    RETURN lower(btrim(regexp_replace($1, '[ \t\r\n]+', ' ', 'g'), ' '));

CREATE TABLE authors (
    id   uuid PRIMARY KEY,
    -- Nama TIDAK unik (dokumen, constraint 3).
    name text NOT NULL,
    CONSTRAINT authors_name_length CHECK (char_length(name) BETWEEN 1 AND 200)
);

CREATE TABLE articles (
    id         uuid        PRIMARY KEY,
    author_id  uuid        NOT NULL REFERENCES authors (id),
    title      text        NOT NULL,
    body       text        NOT NULL,
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now(),

    -- Pencarian bahasa campuran (keputusan 7): tiap artikel diindeks dengan stemmer Indonesia DAN
    -- Inggris, tanpa stopword Indonesia kustom. Kolom disimpan agar planner tidak menghitung ulang
    -- to_tsvector per baris dan agar ikut berubah otomatis saat title/body diedit.
    search_tsv tsvector GENERATED ALWAYS AS (
        to_tsvector('indonesian', title || ' ' || body) || to_tsvector('english', title || ' ' || body)
    ) STORED,

    -- Satuan: karakter (code point), bukan byte. Lihat bagian "Karakter vs byte" di docs/decisions.md.
    CONSTRAINT articles_title_length CHECK (char_length(title) BETWEEN 1 AND 255),
    CONSTRAINT articles_body_length  CHECK (char_length(body) BETWEEN 1 AND 100000),
    CONSTRAINT articles_updated_after_created CHECK (updated_at >= created_at)
);

-- Daftar terbaru tanpa filter; keyset pagination memakai (created_at, id).
CREATE INDEX articles_created_at_id_idx ON articles (created_at DESC, id DESC);

-- Filter author (besar maupun long-tail) dengan urutan terbaru. Juga melayani lookup FK.
CREATE INDEX articles_author_created_at_id_idx ON articles (author_id, created_at DESC, id DESC);

-- Keyword search.
CREATE INDEX articles_search_tsv_idx ON articles USING gin (search_tsv);

-- Filter author berdasarkan nama (tidak unik, jadi indeks non-unik).
CREATE INDEX authors_name_normalized_idx ON authors (normalize_author_name(name));
