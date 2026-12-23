-- Enable trigram indexing for fast substring domain searches (e.g. LIKE '%tracker%')
-- across tens of millions of DNS query log rows.
CREATE EXTENSION IF NOT EXISTS pg_trgm;
