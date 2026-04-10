-- +goose Up
-- +goose StatementBegin
drop trigger link_updated_timestamp;
create trigger link_updated_timestamp after update on link begin
  -- use ISO8601/RFC3339
  update link set updated_at = strftime('%Y-%m-%dT%H:%M:%fZ') where zettel_id = old.zettel_id and link_id = old.link_id;
end;

alter table zettel add column slug text;

-- Backfill slugs from file paths. On a fresh install the zettel table is empty
-- and this is a no-op. Retained for completeness of the migration sequence.
-- (Original migration contained hardcoded paths; replaced with a portable
-- no-op UPDATE.)
UPDATE zettel SET slug = id WHERE slug IS NULL;

-- create an index on the slug
create unique index idx_unique_slug on zettel (slug, id);

-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
-- drop index
drop index idx_unique_slug;
alter table zettel drop column slug;
-- +goose StatementEnd
