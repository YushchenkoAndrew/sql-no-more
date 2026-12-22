-- A table for checking large results against a real PostgreSQL (see
-- docs/performance.md, "Checking against a real database and terminal").
--
--   psql "$URL" -v rows=200000 -f scripts/large-result-fixture.sql
--
-- It is safe to run again: it replaces the table lazysql_large. Every column of
-- every row is derived from the row number, so what a check should see is known:
--
--   id        the row number, 1..rows
--   n         every 7th row is NULL
--   note      every 5th row is NULL, every 5th+1 row is the empty string ''
--   label     'label-<id>', over 100 characters long on every 100th row
--   payload   JSON, with a nested array
--   amount    numeric with 2 decimals
--   created   a timestamp, one minute per row
--   wide_NN   30 more text columns, for results that are wide

\if :{?rows}
\else
  \set rows 200000
\endif

DROP TABLE IF EXISTS lazysql_large;

CREATE TABLE lazysql_large AS
SELECT
  g                                                              AS id,
  CASE WHEN g % 7 = 0 THEN NULL ELSE g * 3 END                   AS n,
  CASE WHEN g % 5 = 0 THEN NULL WHEN g % 5 = 1 THEN '' ELSE 'note ' || g END AS note,
  CASE WHEN g % 100 = 0 THEN 'label-' || g || repeat('x', 100) ELSE 'label-' || g END AS label,
  jsonb_build_object('id', g, 'tags', jsonb_build_array('a', g % 13, NULL)) AS payload,
  round((g % 100000)::numeric / 7, 2)                            AS amount,
  timestamp '2026-01-01' + (g || ' minutes')::interval           AS created
  , 'w' || g AS wide_00, 'w' || g AS wide_01, 'w' || g AS wide_02, 'w' || g AS wide_03, 'w' || g AS wide_04
  , 'w' || g AS wide_05, 'w' || g AS wide_06, 'w' || g AS wide_07, 'w' || g AS wide_08, 'w' || g AS wide_09
  , 'w' || g AS wide_10, 'w' || g AS wide_11, 'w' || g AS wide_12, 'w' || g AS wide_13, 'w' || g AS wide_14
  , 'w' || g AS wide_15, 'w' || g AS wide_16, 'w' || g AS wide_17, 'w' || g AS wide_18, 'w' || g AS wide_19
  , 'w' || g AS wide_20, 'w' || g AS wide_21, 'w' || g AS wide_22, 'w' || g AS wide_23, 'w' || g AS wide_24
  , 'w' || g AS wide_25, 'w' || g AS wide_26, 'w' || g AS wide_27, 'w' || g AS wide_28, 'w' || g AS wide_29
FROM generate_series(1, :rows) AS g;

ALTER TABLE lazysql_large ADD PRIMARY KEY (id);
ANALYZE lazysql_large;

-- What the table holds, to compare with what the program shows.
SELECT count(*)                                  AS rows,
       count(*) FILTER (WHERE n IS NULL)         AS n_null,
       count(*) FILTER (WHERE note IS NULL)      AS note_null,
       count(*) FILTER (WHERE note = '')         AS note_empty,
       max(length(label))                        AS longest_label,
       md5(string_agg(id::text || coalesce(note, '<NULL>'), ',' ORDER BY id)) AS checksum
FROM lazysql_large;
