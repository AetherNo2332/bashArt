-- 00092_logicalmodel: align the logical_models token price column names with the
-- *_token_price_microcredits vocabulary already used by logical_model_price_skus.
-- unit_price_microcredits is unchanged. The four renamed columns keep their
-- type, NOT NULL and DEFAULT 0; no data is rewritten.
ALTER TABLE logical_models RENAME COLUMN input_price_microcredits TO input_token_price_microcredits;
ALTER TABLE logical_models RENAME COLUMN output_price_microcredits TO output_token_price_microcredits;
ALTER TABLE logical_models RENAME COLUMN cached_price_microcredits TO cached_token_price_microcredits;
ALTER TABLE logical_models RENAME COLUMN cache_write_price_microcredits TO cache_write_token_price_microcredits;
