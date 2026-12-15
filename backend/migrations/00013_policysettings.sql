-- Capability: policysettings. Optimistic concurrency for system_settings.
--
-- Every row starts at revision 1. A write names the revision it read and the
-- UPDATE only matches that value, so two operators racing on the same key get
-- one success and one conflict instead of silently overwriting each other.
-- Existing rows keep their value and become revision 1; no table is created.

ALTER TABLE system_settings ADD COLUMN revision BIGINT NOT NULL DEFAULT 1;
