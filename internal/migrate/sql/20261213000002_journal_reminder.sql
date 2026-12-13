-- +goose Up
create table journal_reminder (
    id integer primary key check(id = 1),
    day text not null
) strict;

-- +goose Down
drop table journal_reminder;
