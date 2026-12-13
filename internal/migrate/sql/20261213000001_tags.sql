-- +goose Up
create table note_tag (
    note_id text not null references zettel(id) on delete cascade,
    tag text not null,
    primary key(note_id,tag)
) strict;
create index note_tag_lookup on note_tag(tag,note_id);

-- Queue pre-upgrade notes for parsing in Go with the same Markdown rules as save.
create table pending_parse (
    id text primary key references zettel(id) on delete cascade
) strict;
insert into pending_parse select id from zettel;
