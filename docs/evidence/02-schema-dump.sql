# Bukti 02: skema hasil migrasi pada database utama (article) di instance Compose
# Diambil: 2026-12-02T16:17:44Z memakai pg_dump -s (hanya skema)

--
-- PostgreSQL database dump
--

\restrict OnAMAFiD9fssvqGYukITEWfrmxqmnAWzH4pbk8iuqXCaSWDHFNKlCWyOO0fhZdF

-- Dumped from database version 17.11 (Debian 17.11-1.pgdg13+2)
-- Dumped by pg_dump version 17.11 (Debian 17.11-1.pgdg13+2)

SET statement_timeout = 0;
SET lock_timeout = 0;
SET idle_in_transaction_session_timeout = 0;
SET transaction_timeout = 0;
SET client_encoding = 'UTF8';
SET standard_conforming_strings = on;
SELECT pg_catalog.set_config('search_path', '', false);
SET check_function_bodies = false;
SET xmloption = content;
SET client_min_messages = warning;
SET row_security = off;

--
-- Name: normalize_author_name(text); Type: FUNCTION; Schema: public; Owner: -
--

CREATE FUNCTION public.normalize_author_name(text) RETURNS text
    LANGUAGE sql IMMUTABLE STRICT PARALLEL SAFE
    RETURN lower(btrim(regexp_replace($1, '[ \t\r\n]+'::text, ' '::text, 'g'::text), ' '::text));


SET default_tablespace = '';

SET default_table_access_method = heap;

--
-- Name: articles; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.articles (
    id uuid NOT NULL,
    author_id uuid NOT NULL,
    title text NOT NULL,
    body text NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    updated_at timestamp with time zone DEFAULT now() NOT NULL,
    search_tsv tsvector GENERATED ALWAYS AS ((to_tsvector('indonesian'::regconfig, ((title || ' '::text) || body)) || to_tsvector('english'::regconfig, ((title || ' '::text) || body)))) STORED,
    CONSTRAINT articles_body_length CHECK (((char_length(body) >= 1) AND (char_length(body) <= 100000))),
    CONSTRAINT articles_title_length CHECK (((char_length(title) >= 1) AND (char_length(title) <= 255))),
    CONSTRAINT articles_updated_after_created CHECK ((updated_at >= created_at))
);


--
-- Name: authors; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.authors (
    id uuid NOT NULL,
    name text NOT NULL,
    CONSTRAINT authors_name_length CHECK (((char_length(name) >= 1) AND (char_length(name) <= 200)))
);


--
-- Name: schema_migrations; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.schema_migrations (
    version bigint NOT NULL,
    dirty boolean NOT NULL
);


--
-- Name: articles articles_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.articles
    ADD CONSTRAINT articles_pkey PRIMARY KEY (id);


--
-- Name: authors authors_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.authors
    ADD CONSTRAINT authors_pkey PRIMARY KEY (id);


--
-- Name: schema_migrations schema_migrations_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.schema_migrations
    ADD CONSTRAINT schema_migrations_pkey PRIMARY KEY (version);


--
-- Name: articles_author_created_at_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX articles_author_created_at_id_idx ON public.articles USING btree (author_id, created_at DESC, id DESC);


--
-- Name: articles_created_at_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX articles_created_at_id_idx ON public.articles USING btree (created_at DESC, id DESC);


--
-- Name: articles_search_tsv_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX articles_search_tsv_idx ON public.articles USING gin (search_tsv);


--
-- Name: authors_name_normalized_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX authors_name_normalized_idx ON public.authors USING btree (public.normalize_author_name(name));


--
-- Name: articles articles_author_id_fkey; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.articles
    ADD CONSTRAINT articles_author_id_fkey FOREIGN KEY (author_id) REFERENCES public.authors(id);


--
-- PostgreSQL database dump complete
--

\unrestrict OnAMAFiD9fssvqGYukITEWfrmxqmnAWzH4pbk8iuqXCaSWDHFNKlCWyOO0fhZdF

