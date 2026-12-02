-- +goose Up
-- Split templates: splits an admin offers to everyone. A template is an ordinary program flagged is_template,
-- owned by the admin who made it and edited in the same editor; "use" copies it into the caller's account.
alter table programs add column is_template boolean not null default false;
create index programs_template_idx on programs (created_at, id) where is_template and deleted_at is null;
comment on column programs.is_template is 'Offered to every user as a starting point. Owned and edited by an admin; using one copies it (forked_from_id).';

-- The starter templates, owned by the first admin if there is one. Without an admin nothing is added: admins
-- make templates themselves.
-- +goose StatementBegin
do $$
declare
    owner_id uuid;
    t record;
    d record;
    program_id uuid;
    day_id uuid;
    x record;
    exercise_id uuid;
    de_id uuid;
begin
    select id into owner_id from users where role = 'admin' and deleted_at is null order by created_at, id limit 1;
    if owner_id is null then
        return;
    end if;
    create temporary table seed (tpl text, descr text, tpl_pos int, day text, day_pos int, pos int, slug text, tags text[], sets int, rep_min int, rep_max int) on commit drop;
    insert into seed values
    ('Push Pull Legs', 'Three days to run in a loop: push, pull, legs, then repeat.', 1, 'Push', 1, 1, 'bench-press', array['barbell','flat']::text[], 4, 5, 8),
    ('Push Pull Legs', 'Three days to run in a loop: push, pull, legs, then repeat.', 1, 'Push', 1, 2, 'overhead-press', array['dumbbell','seated']::text[], 3, 8, 12),
    ('Push Pull Legs', 'Three days to run in a loop: push, pull, legs, then repeat.', 1, 'Push', 1, 3, 'bench-press', array['dumbbell','incline']::text[], 3, 8, 12),
    ('Push Pull Legs', 'Three days to run in a loop: push, pull, legs, then repeat.', 1, 'Push', 1, 4, 'lateral-raise', array['cable']::text[], 3, 12, 15),
    ('Push Pull Legs', 'Three days to run in a loop: push, pull, legs, then repeat.', 1, 'Push', 1, 5, 'tricep-pushdown', array['rope']::text[], 3, 10, 12),
    ('Push Pull Legs', 'Three days to run in a loop: push, pull, legs, then repeat.', 1, 'Pull', 2, 1, 'lat-pulldown', array['wide-grip']::text[], 4, 8, 12),
    ('Push Pull Legs', 'Three days to run in a loop: push, pull, legs, then repeat.', 1, 'Pull', 2, 2, 'row', array['cable','seated']::text[], 3, 8, 12),
    ('Push Pull Legs', 'Three days to run in a loop: push, pull, legs, then repeat.', 1, 'Pull', 2, 3, 'rear-delt-fly', array['dumbbell']::text[], 3, 12, 15),
    ('Push Pull Legs', 'Three days to run in a loop: push, pull, legs, then repeat.', 1, 'Pull', 2, 4, 'bicep-curl', array['dumbbell','hammer']::text[], 3, 10, 12),
    ('Push Pull Legs', 'Three days to run in a loop: push, pull, legs, then repeat.', 1, 'Pull', 2, 5, 'bicep-curl', array['ez-bar']::text[], 3, 8, 12),
    ('Push Pull Legs', 'Three days to run in a loop: push, pull, legs, then repeat.', 1, 'Legs', 3, 1, 'squat', array['barbell']::text[], 4, 5, 8),
    ('Push Pull Legs', 'Three days to run in a loop: push, pull, legs, then repeat.', 1, 'Legs', 3, 2, 'romanian-deadlift', array['barbell']::text[], 3, 8, 10),
    ('Push Pull Legs', 'Three days to run in a loop: push, pull, legs, then repeat.', 1, 'Legs', 3, 3, 'leg-press', array['machine']::text[], 3, 10, 12),
    ('Push Pull Legs', 'Three days to run in a loop: push, pull, legs, then repeat.', 1, 'Legs', 3, 4, 'leg-curl', array['machine']::text[], 3, 10, 12),
    ('Push Pull Legs', 'Three days to run in a loop: push, pull, legs, then repeat.', 1, 'Legs', 3, 5, 'calf-raise', array['machine']::text[], 4, 12, 15),
    ('Upper / Lower', 'Four days: two upper-body days and two lower-body days, alternating.', 2, 'Upper A', 1, 1, 'bench-press', array['barbell','flat']::text[], 4, 5, 8),
    ('Upper / Lower', 'Four days: two upper-body days and two lower-body days, alternating.', 2, 'Upper A', 1, 2, 'row', array['barbell']::text[], 4, 6, 10),
    ('Upper / Lower', 'Four days: two upper-body days and two lower-body days, alternating.', 2, 'Upper A', 1, 3, 'overhead-press', array['dumbbell','seated']::text[], 3, 8, 12),
    ('Upper / Lower', 'Four days: two upper-body days and two lower-body days, alternating.', 2, 'Upper A', 1, 4, 'lat-pulldown', array['close-grip']::text[], 3, 8, 12),
    ('Upper / Lower', 'Four days: two upper-body days and two lower-body days, alternating.', 2, 'Upper A', 1, 5, 'tricep-pushdown', array['rope']::text[], 3, 10, 12),
    ('Upper / Lower', 'Four days: two upper-body days and two lower-body days, alternating.', 2, 'Lower A', 2, 1, 'squat', array['barbell']::text[], 4, 5, 8),
    ('Upper / Lower', 'Four days: two upper-body days and two lower-body days, alternating.', 2, 'Lower A', 2, 2, 'romanian-deadlift', array['barbell']::text[], 3, 8, 10),
    ('Upper / Lower', 'Four days: two upper-body days and two lower-body days, alternating.', 2, 'Lower A', 2, 3, 'leg-extension', array['machine']::text[], 3, 10, 12),
    ('Upper / Lower', 'Four days: two upper-body days and two lower-body days, alternating.', 2, 'Lower A', 2, 4, 'calf-raise', array['machine']::text[], 4, 12, 15),
    ('Upper / Lower', 'Four days: two upper-body days and two lower-body days, alternating.', 2, 'Upper B', 3, 1, 'bench-press', array['dumbbell','incline']::text[], 4, 8, 12),
    ('Upper / Lower', 'Four days: two upper-body days and two lower-body days, alternating.', 2, 'Upper B', 3, 2, 'row', array['cable','seated']::text[], 3, 8, 12),
    ('Upper / Lower', 'Four days: two upper-body days and two lower-body days, alternating.', 2, 'Upper B', 3, 3, 'lateral-raise', array['cable']::text[], 3, 12, 15),
    ('Upper / Lower', 'Four days: two upper-body days and two lower-body days, alternating.', 2, 'Upper B', 3, 4, 'bicep-curl', array['dumbbell','hammer']::text[], 3, 10, 12),
    ('Upper / Lower', 'Four days: two upper-body days and two lower-body days, alternating.', 2, 'Upper B', 3, 5, 'rear-delt-fly', array['dumbbell']::text[], 3, 12, 15),
    ('Upper / Lower', 'Four days: two upper-body days and two lower-body days, alternating.', 2, 'Lower B', 4, 1, 'deadlift', array['barbell']::text[], 3, 4, 6),
    ('Upper / Lower', 'Four days: two upper-body days and two lower-body days, alternating.', 2, 'Lower B', 4, 2, 'bulgarian-split-squat', array['dumbbell']::text[], 3, 8, 10),
    ('Upper / Lower', 'Four days: two upper-body days and two lower-body days, alternating.', 2, 'Lower B', 4, 3, 'leg-curl', array['machine']::text[], 3, 10, 12),
    ('Upper / Lower', 'Four days: two upper-body days and two lower-body days, alternating.', 2, 'Lower B', 4, 4, 'hip-thrust', array['barbell']::text[], 3, 8, 12),
    ('Full Body', 'Three days that each train the whole body, with a different emphasis.', 3, 'Day A', 1, 1, 'squat', array['barbell']::text[], 3, 5, 8),
    ('Full Body', 'Three days that each train the whole body, with a different emphasis.', 3, 'Day A', 1, 2, 'bench-press', array['barbell','flat']::text[], 3, 5, 8),
    ('Full Body', 'Three days that each train the whole body, with a different emphasis.', 3, 'Day A', 1, 3, 'row', array['barbell']::text[], 3, 6, 10),
    ('Full Body', 'Three days that each train the whole body, with a different emphasis.', 3, 'Day A', 1, 4, 'plank', array[]::text[], 3, null, null),
    ('Full Body', 'Three days that each train the whole body, with a different emphasis.', 3, 'Day B', 2, 1, 'deadlift', array['barbell']::text[], 3, 4, 6),
    ('Full Body', 'Three days that each train the whole body, with a different emphasis.', 3, 'Day B', 2, 2, 'overhead-press', array['barbell','standing']::text[], 3, 5, 8),
    ('Full Body', 'Three days that each train the whole body, with a different emphasis.', 3, 'Day B', 2, 3, 'lat-pulldown', array['wide-grip']::text[], 3, 8, 12),
    ('Full Body', 'Three days that each train the whole body, with a different emphasis.', 3, 'Day B', 2, 4, 'leg-raise', array[]::text[], 3, 10, 15),
    ('Full Body', 'Three days that each train the whole body, with a different emphasis.', 3, 'Day C', 3, 1, 'goblet-squat', array['dumbbell']::text[], 3, 8, 12),
    ('Full Body', 'Three days that each train the whole body, with a different emphasis.', 3, 'Day C', 3, 2, 'bench-press', array['dumbbell','incline']::text[], 3, 8, 12),
    ('Full Body', 'Three days that each train the whole body, with a different emphasis.', 3, 'Day C', 3, 3, 'row', array['cable','seated']::text[], 3, 8, 12),
    ('Full Body', 'Three days that each train the whole body, with a different emphasis.', 3, 'Day C', 3, 4, 'bicep-curl', array['dumbbell','hammer']::text[], 2, 10, 12),
    ('Body-part split', 'Five days, one main muscle group on each.', 4, 'Chest', 1, 1, 'bench-press', array['barbell','flat']::text[], 4, 6, 10),
    ('Body-part split', 'Five days, one main muscle group on each.', 4, 'Chest', 1, 2, 'bench-press', array['dumbbell','incline']::text[], 3, 8, 12),
    ('Body-part split', 'Five days, one main muscle group on each.', 4, 'Chest', 1, 3, 'chest-fly', array['cable']::text[], 3, 12, 15),
    ('Body-part split', 'Five days, one main muscle group on each.', 4, 'Back', 2, 1, 'lat-pulldown', array['wide-grip']::text[], 4, 8, 12),
    ('Body-part split', 'Five days, one main muscle group on each.', 4, 'Back', 2, 2, 'row', array['barbell']::text[], 3, 6, 10),
    ('Body-part split', 'Five days, one main muscle group on each.', 4, 'Back', 2, 3, 'row', array['cable','seated']::text[], 3, 10, 12),
    ('Body-part split', 'Five days, one main muscle group on each.', 4, 'Shoulders', 3, 1, 'overhead-press', array['dumbbell','seated']::text[], 4, 8, 12),
    ('Body-part split', 'Five days, one main muscle group on each.', 4, 'Shoulders', 3, 2, 'lateral-raise', array['cable']::text[], 4, 12, 15),
    ('Body-part split', 'Five days, one main muscle group on each.', 4, 'Shoulders', 3, 3, 'rear-delt-fly', array['dumbbell']::text[], 3, 12, 15),
    ('Body-part split', 'Five days, one main muscle group on each.', 4, 'Legs', 4, 1, 'squat', array['barbell']::text[], 4, 5, 8),
    ('Body-part split', 'Five days, one main muscle group on each.', 4, 'Legs', 4, 2, 'leg-press', array['machine']::text[], 3, 10, 12),
    ('Body-part split', 'Five days, one main muscle group on each.', 4, 'Legs', 4, 3, 'leg-curl', array['machine']::text[], 3, 10, 12),
    ('Body-part split', 'Five days, one main muscle group on each.', 4, 'Legs', 4, 4, 'calf-raise', array['machine']::text[], 4, 12, 15),
    ('Body-part split', 'Five days, one main muscle group on each.', 4, 'Arms', 5, 1, 'bicep-curl', array['ez-bar']::text[], 3, 8, 12),
    ('Body-part split', 'Five days, one main muscle group on each.', 4, 'Arms', 5, 2, 'bicep-curl', array['dumbbell','hammer']::text[], 3, 10, 12),
    ('Body-part split', 'Five days, one main muscle group on each.', 4, 'Arms', 5, 3, 'tricep-pushdown', array['rope']::text[], 3, 10, 12),
    ('Body-part split', 'Five days, one main muscle group on each.', 4, 'Arms', 5, 4, 'tricep-extension', array['cable','overhead']::text[], 3, 10, 12);
    for t in select distinct tpl, descr, tpl_pos from seed order by tpl_pos loop
        insert into programs (user_id, name, description, is_template) values (owner_id, t.tpl, t.descr, true) returning id into program_id;
        for d in select distinct day, day_pos from seed where tpl = t.tpl order by day_pos loop
            insert into program_days (program_id, name, position) values (program_id, d.day, d.day_pos) returning id into day_id;
            for x in select * from seed where tpl = t.tpl and day = d.day order by pos loop
                select e.id into exercise_id from exercises e where e.slug = x.slug and e.status = 'official';
                if exercise_id is null then
                    raise exception 'template exercise % is not in the catalog', x.slug;
                end if;
                insert into program_day_exercises (program_day_id, exercise_id, position, target_sets, rep_min, rep_max)
                values (day_id, exercise_id, x.pos, x.sets, x.rep_min, x.rep_max) returning id into de_id;
                insert into program_day_exercise_tags (program_day_exercise_id, tag_id)
                select de_id, v.id from variation_tags v where v.slug = any (x.tags);
            end loop;
        end loop;
    end loop;
end $$;
-- +goose StatementEnd

-- +goose Down
alter table programs drop column is_template;
