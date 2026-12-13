-- +goose Up
-- +goose StatementBegin
drop trigger zettel_after_update;
drop trigger zettel_after_delete;

create trigger zettel_after_update after update of id, title, content, path on zettel begin
  insert into zettel_fts(zettel_fts, rowid, id, title, content, path)
    values('delete', old.rowid, old.id, old.title, old.content, old.path);
  insert into zettel_fts(rowid, id, title, content, path)
    values(new.rowid, new.id, new.title, new.content, new.path);
end;

create trigger zettel_after_delete after delete on zettel begin
  insert into zettel_fts(zettel_fts, rowid, id, title, content, path)
    values('delete', old.rowid, old.id, old.title, old.content, old.path);
end;

insert into zettel_fts( zettel_fts ) values('rebuild');
-- +goose StatementEnd

-- Retain unresolved targets so creating a note can resolve older references.
create table note_ref (
    source text not null references zettel(id) on delete cascade,
    slug text not null,
    primary key(source,slug)
) strict;
create index note_ref_target on note_ref(slug,source);
insert or ignore into note_ref
  select l.zettel_id,z.slug from link l join zettel z on z.id=l.link_id;
