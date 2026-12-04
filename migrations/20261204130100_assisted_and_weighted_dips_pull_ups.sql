-- +goose Up
-- Dip and Pull-Up each get an Assisted and a Weighted exercise of their own. Assisted records the assistance (the
-- machine's counterweight or a band's rating); Weighted records the weight added to the body, like Dip itself.
insert into exercises (slug, name, kind, status) values
    ('assisted-dip', 'Assisted Dip', 'assisted_reps', 'official'),
    ('weighted-dip', 'Weighted Dip', 'bodyweight_reps', 'official'),
    ('assisted-pull-up', 'Assisted Pull-Up', 'assisted_reps', 'official'),
    ('weighted-pull-up', 'Weighted Pull-Up', 'bodyweight_reps', 'official')
on conflict (slug) do nothing;

-- Same muscles as the movement they come from.
insert into exercise_muscles (exercise_id, muscle_group_id, role)
select e.id, m.muscle_group_id, m.role
  from (values
    ('assisted-dip', 'dip'), ('weighted-dip', 'dip'),
    ('assisted-pull-up', 'pull-up'), ('weighted-pull-up', 'pull-up')
  ) as v (exercise_slug, base_slug)
  join exercises e on e.slug = v.exercise_slug
  join exercises b on b.slug = v.base_slug
  join exercise_muscles m on m.exercise_id = b.id
on conflict do nothing;

insert into exercise_aliases (exercise_id, alias)
select e.id, v.alias
  from (values
    ('assisted-dip', 'Assisted Dips'), ('assisted-dip', 'Dip Assist'), ('assisted-dip', 'Machine Assisted Dip'),
    ('assisted-dip', 'Band Assisted Dip'),
    ('weighted-dip', 'Weighted Dips'),
    ('assisted-pull-up', 'Assisted Pull Ups'), ('assisted-pull-up', 'Assisted Pullup'), ('assisted-pull-up', 'Assisted Pullups'),
    ('assisted-pull-up', 'Assisted Chin Up'), ('assisted-pull-up', 'Assisted Chin Ups'), ('assisted-pull-up', 'Band Assisted Pull Up'),
    ('assisted-pull-up', 'Machine Assisted Pull Up'),
    ('weighted-pull-up', 'Weighted Pull Ups'), ('weighted-pull-up', 'Weighted Pullup'), ('weighted-pull-up', 'Weighted Pullups'),
    ('weighted-pull-up', 'Weighted Chin Up'), ('weighted-pull-up', 'Weighted Chin Ups')
  ) as v (exercise_slug, alias)
  join exercises e on e.slug = v.exercise_slug
on conflict do nothing;

insert into exercise_variation_tags (exercise_id, tag_id)
select e.id, t.id
  from (values
    ('assisted-dip', 'machine'), ('assisted-dip', 'resistance-band'),
    ('assisted-pull-up', 'machine'), ('assisted-pull-up', 'resistance-band'),
    ('assisted-pull-up', 'wide-grip'), ('assisted-pull-up', 'close-grip'), ('assisted-pull-up', 'neutral-grip'),
    ('assisted-pull-up', 'underhand-grip'),
    ('weighted-pull-up', 'wide-grip'), ('weighted-pull-up', 'close-grip'), ('weighted-pull-up', 'neutral-grip'),
    ('weighted-pull-up', 'underhand-grip')
  ) as v (exercise_slug, tag_slug)
  join exercises e on e.slug = v.exercise_slug
  join variation_tags t on t.slug = v.tag_slug
on conflict do nothing;

-- A dip or pull-up machine is the assisted kind, so it is no longer offered on Dip, and what was logged or planned as
-- Dip + Machine or Pull-Up + Machine moves to the assisted exercise. The tag stays, so the variant reads "Machine"
-- there, and the numbers (the counterweight) now read as assistance.
delete from exercise_variation_tags evt
 using exercises e, variation_tags t
 where e.id = evt.exercise_id and t.id = evt.tag_id
   and e.slug in ('dip', 'pull-up') and t.slug = 'machine';

update workout_exercises we
   set exercise_id = a.id
  from exercises b, exercises a
 where b.id = we.exercise_id
   and ((b.slug = 'dip' and a.slug = 'assisted-dip') or (b.slug = 'pull-up' and a.slug = 'assisted-pull-up'))
   and exists (select 1 from workout_exercise_tags wt join variation_tags t on t.id = wt.tag_id
                where wt.workout_exercise_id = we.id and t.slug = 'machine');

update program_day_exercises x
   set exercise_id = a.id
  from exercises b, exercises a
 where b.id = x.exercise_id
   and ((b.slug = 'dip' and a.slug = 'assisted-dip') or (b.slug = 'pull-up' and a.slug = 'assisted-pull-up'))
   and exists (select 1 from program_day_exercise_tags pt join variation_tags t on t.id = pt.tag_id
                where pt.program_day_exercise_id = x.id and t.slug = 'machine');

-- A Dip or Pull-Up entry where every working set added weight was weighted work, so it moves to the Weighted exercise
-- (tags and sets as they are). An entry with any bodyweight working set, or none at all, stays. Planned exercises
-- have no sets to tell by, so splits stay as they are.
update workout_exercises we
   set exercise_id = a.id
  from exercises b, exercises a
 where b.id = we.exercise_id and we.deleted_at is null
   and ((b.slug = 'dip' and a.slug = 'weighted-dip') or (b.slug = 'pull-up' and a.slug = 'weighted-pull-up'))
   and exists (select 1 from sets s
                where s.workout_exercise_id = we.id and s.deleted_at is null and s.set_type <> 'warmup')
   and not exists (select 1 from sets s
                    where s.workout_exercise_id = we.id and s.deleted_at is null and s.set_type <> 'warmup'
                      and coalesce(s.weight_kg, 0) = 0);

-- +goose Down
select 1;
