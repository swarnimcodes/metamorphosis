-- +goose Up
-- Chains become a list that moderators keep, instead of free text anyone could type.
--
-- gyms.chain stays a plain text column (the API still sends it as a string), but it now has to name a row here, so
-- "Gold's Gym" and "Golds Gym" can no longer drift apart, and renaming a chain renames it on every gym at once.

create table gym_chains (
    id         uuid primary key default uuidv7(),
    name       text not null check (btrim(name) <> '' and length(name) <= 200),
    created_by uuid references users (id) on delete set null,
    created_at timestamptz not null default now(),
    unique (name)
);
-- "cult" and "Cult" are the same chain.
create unique index gym_chains_lower_name_idx on gym_chains (lower(name));
comment on table gym_chains is 'The chains a gym may belong to. Moderators and admins keep it; gyms.chain must name one.';

-- Start from what is in use. Where the same chain was typed in two spellings, the most used one wins.
insert into gym_chains (name)
select distinct on (lower(btrim(chain))) btrim(chain)
  from gyms
 where chain is not null and btrim(chain) <> ''
 group by lower(btrim(chain)), btrim(chain)
 order by lower(btrim(chain)), count(*) desc, btrim(chain);

update gyms g set chain = c.name
  from gym_chains c
 where g.chain is not null and lower(btrim(g.chain)) = lower(c.name) and g.chain <> c.name;
update gyms set chain = null where chain is not null and btrim(chain) = '';

alter table gyms add constraint gyms_chain_fkey foreign key (chain) references gym_chains (name) on update cascade on delete restrict;
create index gyms_chain_idx on gyms (chain) where chain is not null;

-- +goose Down
alter table gyms drop constraint gyms_chain_fkey;
drop index gyms_chain_idx;
drop table gym_chains;
