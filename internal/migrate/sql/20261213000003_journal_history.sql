-- +goose Up
-- Keep private visits separate from the note index. Keys hash the full path
-- so switching ZET_JOURNAL_PATH cannot mix same-day entries.
create table journal_history (
    file_key text primary key,
    updated_at text not null default (strftime('%Y-%m-%dT%H:%M:%fZ'))
) strict;

-- +goose Down
drop table journal_history;
