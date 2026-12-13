-- +goose Up
-- +goose StatementBegin

-- The previous "unique" index covered (slug, id); since id is already unique,
-- it constrained nothing and duplicate slugs could exist. De-duplicate any
-- existing collisions by suffixing the (unique) id, then enforce uniqueness
-- on slug alone. If the id-suffixed slug itself collides (vanishingly
-- unlikely), the CREATE UNIQUE INDEX below fails and the migration rolls back.
UPDATE zettel SET slug = slug || '-' || id
WHERE rowid NOT IN (SELECT MIN(rowid) FROM zettel GROUP BY slug);

DROP INDEX idx_unique_slug;
CREATE UNIQUE INDEX idx_zettel_slug ON zettel (slug);

-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
DROP INDEX idx_zettel_slug;
CREATE UNIQUE INDEX idx_unique_slug ON zettel (slug, id);
-- +goose StatementEnd
