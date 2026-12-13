-- +goose Up
-- Preserve unique storage slugs while resolving wikilinks by the title
-- actually in Markdown. A numeric suffix must never hide an ambiguity.
alter table zettel add column link_slug text not null default '';
create index idx_link_slug on zettel(link_slug);
insert or ignore into pending_parse select id from zettel;

-- +goose Down
drop index idx_link_slug;
alter table zettel drop column link_slug;
