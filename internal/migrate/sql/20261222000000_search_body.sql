-- +goose Up
-- +goose StatementBegin
-- Search only the title and the note's own words. Indexing id, path and the
-- metadata lines made "fleet", "md" or "created" match every note.
drop trigger zettel_after_insert;
drop trigger zettel_after_update;
drop trigger zettel_after_delete;
drop table zettel_fts;

-- The index now sets updated_at itself, from the file, so rebuilding it or
-- filling in body below does not mark every note as just modified.
drop trigger zettel_updated_timestamp;

alter table zettel add column body text not null default '';

create virtual table zettel_fts
  using fts5(title, body, tokenize = porter, content = 'zettel', content_rowid = 'rowid');

create trigger zettel_after_insert after insert on zettel begin
  insert into zettel_fts(rowid, title, body) values(new.rowid, new.title, new.body);
end;

create trigger zettel_after_update after update of title, body on zettel begin
  insert into zettel_fts(zettel_fts, rowid, title, body)
    values('delete', old.rowid, old.title, old.body);
  insert into zettel_fts(rowid, title, body) values(new.rowid, new.title, new.body);
end;

create trigger zettel_after_delete after delete on zettel begin
  insert into zettel_fts(zettel_fts, rowid, title, body)
    values('delete', old.rowid, old.title, old.body);
end;

insert into zettel_fts(zettel_fts) values('rebuild');

-- Go fills in body and applies the current tag rules on the next start.
insert or ignore into pending_parse select id from zettel;
-- +goose StatementEnd
