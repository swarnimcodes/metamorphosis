-- +goose Up
-- A person who cannot find their gym's chain asks for it; a moderator adds it or turns it down.
create table gym_chain_requests (
    id         uuid primary key default uuidv7(),
    user_id    uuid not null references users (id) on delete cascade,
    name       text not null check (btrim(name) <> '' and length(name) <= 200),
    created_at timestamptz not null default now()
);
-- Two people asking for the same chain are one request.
create unique index gym_chain_requests_lower_name_idx on gym_chain_requests (lower(name));
create index gym_chain_requests_user_idx on gym_chain_requests (user_id);
comment on table gym_chain_requests is 'Chains people asked to have added. Approving one adds it to gym_chains and removes the request.';

-- +goose Down
drop table gym_chain_requests;
