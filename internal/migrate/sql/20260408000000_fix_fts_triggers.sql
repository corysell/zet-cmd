-- +goose Up
-- +goose StatementBegin

-- Fix FTS5 rowid strategy: use the zettel table's implicit integer rowid
-- (content_rowid = 'rowid') instead of content_rowid = 'id'. The id column is
-- TEXT, so CAST(id AS INTEGER) silently produces 0 for slug-based IDs like
-- "ospf-route-filtering", causing FTS to break for those zettels.
-- The zettel table is not WITHOUT ROWID, so every row has an implicit integer
-- rowid that FTS5 can use directly. Triggers pass new.rowid / old.rowid for the
-- FTS rowid slot and continue to pass new.id / old.id as data.

drop trigger zettel_after_insert;
drop trigger zettel_after_update;
drop trigger zettel_after_delete;
drop table zettel_fts;

create virtual table zettel_fts
  using fts5(id, title, content, path, tokenize = porter, content = 'zettel', content_rowid = 'rowid');

create trigger zettel_after_insert after insert on zettel begin
  insert into zettel_fts(rowid, id, title, content, path)
    values (new.rowid, new.id, new.title, new.content, new.path);
end;

create trigger zettel_after_update after update on zettel begin
  insert into zettel_fts(zettel_fts, rowid)
    values('delete', old.rowid);
  insert into zettel_fts(rowid, id, title, content, path)
    values (new.rowid, new.id, new.title, new.content, new.path);
end;

create trigger zettel_after_delete after delete on zettel begin
  insert into zettel_fts(zettel_fts, rowid)
    values('delete', old.rowid);
end;

-- Rebuild the FTS index from existing zettel rows so the rowid mapping is correct.
insert into zettel_fts(zettel_fts) values('rebuild');

-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
drop trigger zettel_after_insert;
drop trigger zettel_after_update;
drop trigger zettel_after_delete;
drop table zettel_fts;

create virtual table zettel_fts
  using fts5(id, title, content, path, tokenize = porter, content = 'zettel', content_rowid = 'id');

create trigger zettel_after_insert after insert on zettel begin
  insert into zettel_fts(rowid, id, title, content, path)
    values (new.id, new.id, new.title, new.content, new.path);
end;

create trigger zettel_after_update after update on zettel begin
  insert into zettel_fts(zettel_fts, rowid)
    values('delete', old.id);
  insert into zettel_fts(rowid, id, title, content, path)
    values (new.id, new.id, new.title, new.content, new.path);
end;

create trigger zettel_after_delete after delete on zettel begin
  insert into zettel_fts(zettel_fts, rowid)
    values('delete', old.id);
end;

insert into zettel_fts(zettel_fts) values('rebuild');
-- +goose StatementEnd
