-- name: SearchGyms :many
-- Matches when every word of the query appears in the name, area or city (any order), or the name is similar
-- enough. Both sides are normalised the same way (apostrophes dropped, punctuation squeezed), so "gold's gym" finds
-- "Golds Gym". The query's longest word narrows the candidates through the trigram index on search_norm and the
-- name similarity through the one on name_norm; the every-word test then runs only on those. Ranking: whole
-- matches first, then the better name match, then the gyms the caller trained at most recently, then verified
-- ones, then by name. Use ListGyms for an empty query.
with q as (
    select x.nq,
           coalesce((select w from unnest(string_to_array(x.nq, ' ')) as w order by length(w) desc, w limit 1), '') as anchor
      from (select btrim(lower(regexp_replace(replace(replace(@q::text, '''', ''), '’', ''), '[^[:alnum:]]+', ' ', 'g'))) as nq) x
), scored as (
    select g.id, g.name, g.chain, g.area, g.address, g.city, g.lat, g.lng, g.maps_url, g.verified, g.country_code, g.state,
           (select max(w.started_at) from workouts w
             where w.gym_id = g.id and w.user_id = @user_id and w.deleted_at is null) as last_used,
           similarity(g.name_norm, q.nq) as score,
           not exists (
               select 1 from unnest(string_to_array(q.nq, ' ')) as w
                where w <> '' and g.search_norm not like '%' || w || '%'
           ) as contains
      from gyms g
     cross join q
     where g.deleted_at is null
       and ((g.search_norm like '%' || q.anchor || '%'
             and not exists (select 1 from unnest(string_to_array(q.nq, ' ')) as w
                              where w <> '' and g.search_norm not like '%' || w || '%'))
            or g.name_norm % q.nq)
)
select id, name, chain, area, address, city, lat, lng, maps_url, verified, country_code, state
  from scored
 order by contains desc, score desc, last_used desc nulls last, verified desc, name
 limit @max_rows;

-- name: ListGyms :many
-- The directory with no search text: the gyms the caller trained at most recently first, then verified ones, then by
-- name.
select g.id, g.name, g.chain, g.area, g.address, g.city, g.lat, g.lng, g.maps_url, g.verified, g.country_code, g.state
  from gyms g
 where g.deleted_at is null
 order by (select max(w.started_at) from workouts w
            where w.gym_id = g.id and w.user_id = @user_id and w.deleted_at is null) desc nulls last,
          g.verified desc, g.name
 limit @max_rows;

-- name: SimilarGyms :many
-- Gyms whose name is close to @name (in the same city when one is given): the near-duplicate guard's candidates.
-- `%` lets the trigram index find the candidates; the score then keeps only the close ones.
with q as (
    select btrim(lower(regexp_replace(replace(replace(@name::text, '''', ''), '’', ''), '[^[:alnum:]]+', ' ', 'g'))) as nq
)
select g.id, g.name, g.chain, g.area, g.address, g.city, g.lat, g.lng, g.maps_url, g.verified, g.country_code, g.state
  from gyms g, q
 where g.deleted_at is null
   and g.name_norm % q.nq and similarity(g.name_norm, q.nq) > 0.5
   and (sqlc.narg('city')::text is null or lower(g.city) = lower(sqlc.narg('city')))
 order by similarity(g.name_norm, q.nq) desc, g.name
 limit @max_rows;

-- name: InsertGym :one
insert into gyms (name, chain, area, address, city, state, country_code, maps_url, created_by)
values (@name, @chain, @area, @address, @city, @state, @country_code, @maps_url, @created_by)
returning id, name, chain, area, address, city, lat, lng, maps_url, verified, country_code, state;

-- name: GetGym :one
-- One gym, with how often and when the caller last trained there. last_visit is the epoch when there were none.
select g.id, g.name, g.chain, g.area, g.address, g.city, g.lat, g.lng, g.maps_url, g.verified, g.country_code, g.state,
       v.visits::int4 as visits, v.last_visit
  from gyms g
  left join lateral (
      select count(*) as visits, coalesce(max(w.started_at), 'epoch'::timestamptz)::timestamptz as last_visit from workouts w
       where w.gym_id = g.id and w.user_id = @user_id and w.deleted_at is null
  ) v on true
 where g.id = @id and g.deleted_at is null;

-- name: LockGym :one
select id, name, chain, area, address, city, lat, lng, maps_url, verified, country_code, state
  from gyms where id = @id and deleted_at is null for update;

-- name: UpdateGym :exec
update gyms set name = @name, chain = @chain, area = @area, address = @address, city = @city, state = @state,
                country_code = @country_code, maps_url = @maps_url
 where id = @id;

-- name: InsertGymEdit :exec
insert into gym_edits (gym_id, user_id, kind, changes, revert_of)
values (@gym_id, @user_id, @kind, @changes, @revert_of);

-- name: ListGymEdits :many
-- editor_name is only ever shown to moderators; the service drops it for everyone else.
select e.id, e.user_id, e.kind, e.changes, e.revert_of, e.created_at,
       u.display_name as editor_name,
       exists (select 1 from gym_edits r where r.revert_of = e.id) as reverted
  from gym_edits e
  left join users u on u.id = e.user_id
 where e.gym_id = @gym_id
 order by e.created_at desc, e.id desc
 limit @max_rows;

-- name: GetGymEdit :one
select e.id, e.kind, e.changes,
       exists (select 1 from gym_edits r where r.revert_of = e.id) as reverted
  from gym_edits e
 where e.id = @id and e.gym_id = @gym_id;

-- name: GymUserRole :one
select role from users where id = @id and deleted_at is null;

-- name: CountRecentGymEdits :one
-- Edits and reverts a user made since a moment: the edit rate limit.
select count(*)::int4 from gym_edits
 where user_id = @user_id and kind in ('edit', 'revert') and created_at > @since;

-- name: SetGymVerified :exec
update gyms set verified = @verified,
                verified_at = case when @verified then now() end,
                verified_by = case when @verified then sqlc.narg('by')::uuid end
 where id = @id;

-- name: SoftDeleteGym :exec
update gyms set deleted_at = now() where id = @id and deleted_at is null;

-- name: MoveGymWorkouts :execrows
update workouts set gym_id = @target_id where gym_id = @source_id;

-- name: MoveUserGyms :exec
-- Saved gyms follow the merge. A user's default is not carried over: they may already have another one.
insert into user_gyms (user_id, gym_id, is_default)
select ug.user_id, @target_id::uuid, false from user_gyms ug where ug.gym_id = @source_id
on conflict do nothing;

-- name: DropUserGyms :exec
delete from user_gyms where gym_id = @gym_id;

-- name: MarkGymMerged :exec
update gyms set deleted_at = now(), merged_into_id = @target_id where id = @id and deleted_at is null;

-- name: ListGymChains :many
-- Chain names, most used first: the suggestions for the chain field.
select c.name from gym_chains c
 order by (select count(*) from gyms g where g.chain = c.name and g.deleted_at is null) desc, c.name limit @max_rows;

-- name: ListChainsWithCounts :many
select c.id, c.name,
       (select count(*) from gyms g where g.chain = c.name and g.deleted_at is null)::int as gyms
  from gym_chains c order by lower(c.name);

-- name: FindChain :one
select id, name from gym_chains where lower(name) = lower(@name::text);

-- name: InsertChain :one
-- Nothing comes back when the chain exists already (in any capitalisation): look it up with FindChain.
insert into gym_chains (name, created_by) values (@name, @created_by)
on conflict (lower(name)) do nothing returning id, name;

-- name: LockChain :one
select id, name from gym_chains where id = @id for update;

-- name: RenameChain :exec
update gym_chains set name = @name where id = @id;

-- name: MoveChainGyms :exec
update gyms set chain = @to_name where chain = @from_name;

-- name: DeleteChain :exec
delete from gym_chains where id = @id;

-- name: CountChainGyms :one
select count(*)::int from gyms where chain = @name;
-- name: ListChainRequests :many
select r.id, r.name, r.created_at, u.username::text as username, u.display_name
  from gym_chain_requests r join users u on u.id = r.user_id
 order by r.created_at;

-- name: InsertChainRequest :one
-- Nothing comes back when the same chain is already asked for (in any capitalisation).
insert into gym_chain_requests (user_id, name) values (@user_id, @name)
on conflict (lower(name)) do nothing returning id, name, created_at;

-- name: CountUserChainRequests :one
select count(*)::int from gym_chain_requests where user_id = @user_id;

-- name: LockChainRequest :one
select id, name from gym_chain_requests where id = @id for update;

-- name: DeleteChainRequest :exec
delete from gym_chain_requests where id = @id;

-- name: DeleteChainRequestsNamed :exec
-- A chain added by any route settles every request for it.
delete from gym_chain_requests where lower(name) = lower(@name::text);
