-- +goose Up
-- Curated variations: each exercise lists the few variations that make sense for it, and the picker shows those.
-- exercise_variation_tags is a guide, never a restriction, and variant_key does not depend on a tag's category,
-- so nothing already logged changes meaning.

-- A cable attachment or bar is something you hold, so it is a grip; the preacher bench sets your angle.
-- (The picker lets you pick one piece of equipment, so these must not be equipment.)
update variation_tags set category = 'grip' where slug in ('rope', 'v-bar', 'straight-bar');
update variation_tags set category = 'angle' where slug = 'preacher';

-- Hammer curls are Bicep Curl held with a neutral grip.
insert into variation_tags (slug, name, category) values ('hammer', 'Hammer', 'grip')
on conflict (slug) do nothing;

-- Exercises whose movement is different enough to be their own: not a grip or angle of another exercise.
insert into exercises (slug, name, kind, status) values
    ('bulgarian-split-squat', 'Bulgarian Split Squat', 'weight_reps', 'official'),
    ('front-squat', 'Front Squat', 'weight_reps', 'official'),
    ('goblet-squat', 'Goblet Squat', 'weight_reps', 'official'),
    ('sumo-deadlift', 'Sumo Deadlift', 'weight_reps', 'official')
on conflict (slug) do nothing;

insert into exercise_muscles (exercise_id, muscle_group_id, role)
select e.id, m.id, v.role::muscle_role
  from (values
    ('bulgarian-split-squat', 'quads', 'primary'), ('bulgarian-split-squat', 'glutes', 'primary'), ('bulgarian-split-squat', 'hamstrings', 'secondary'),
    ('front-squat', 'quads', 'primary'), ('front-squat', 'glutes', 'primary'), ('front-squat', 'abs', 'secondary'), ('front-squat', 'lower-back', 'secondary'),
    ('goblet-squat', 'quads', 'primary'), ('goblet-squat', 'glutes', 'primary'), ('goblet-squat', 'abs', 'secondary'),
    ('sumo-deadlift', 'glutes', 'primary'), ('sumo-deadlift', 'hamstrings', 'primary'), ('sumo-deadlift', 'quads', 'secondary'),
    ('sumo-deadlift', 'lower-back', 'secondary'), ('sumo-deadlift', 'adductors', 'secondary'), ('sumo-deadlift', 'traps', 'secondary')
  ) as v (exercise_slug, muscle_slug, role)
  join exercises e on e.slug = v.exercise_slug
  join muscle_groups m on m.slug = v.muscle_slug
on conflict do nothing;

insert into exercise_aliases (exercise_id, alias)
select e.id, v.alias
  from (values
    ('bulgarian-split-squat', 'Bulgarian Split Squats'), ('bulgarian-split-squat', 'Rear Foot Elevated Split Squat'),
    ('bulgarian-split-squat', 'Split Squat'), ('bulgarian-split-squat', 'BSS'),
    ('front-squat', 'Front Squats'),
    ('goblet-squat', 'Goblet Squats'),
    ('sumo-deadlift', 'Sumo Deadlifts'), ('sumo-deadlift', 'Sumo Pull')
  ) as v (exercise_slug, alias)
  join exercises e on e.slug = v.exercise_slug
on conflict do nothing;

-- The curated lists. Existing ones stay; this fills the gaps and adds the new exercises.
insert into exercise_variation_tags (exercise_id, tag_id)
select e.id, t.id
  from (values
    ('bicep-curl', 'preacher'), ('bicep-curl', 'hammer'), ('bicep-curl', 'underhand-grip'), ('bicep-curl', 'overhand-grip'),
    ('bicep-curl', 'single-arm'),
    ('rear-delt-fly', 'dumbbell'), ('rear-delt-fly', 'cable'), ('rear-delt-fly', 'machine'), ('rear-delt-fly', 'seated'),
    ('rear-delt-fly', 'single-arm'),
    ('face-pull', 'cable'), ('face-pull', 'rope'), ('face-pull', 'resistance-band'),
    ('shrug', 'barbell'), ('shrug', 'dumbbell'), ('shrug', 'smith-machine'), ('shrug', 'machine'),
    ('push-up', 'incline'), ('push-up', 'decline'), ('push-up', 'wide-grip'), ('push-up', 'close-grip'),
    ('dip', 'machine'),
    ('hip-thrust', 'barbell'), ('hip-thrust', 'dumbbell'), ('hip-thrust', 'machine'), ('hip-thrust', 'smith-machine'),
    ('hip-thrust', 'single-leg'),
    ('leg-extension', 'machine'), ('leg-extension', 'single-leg'),
    ('wrist-curl', 'barbell'), ('wrist-curl', 'dumbbell'), ('wrist-curl', 'overhand-grip'), ('wrist-curl', 'underhand-grip'),
    ('chest-fly', 'seated'),
    ('leg-press', 'close-grip'), ('leg-press', 'wide-grip'),
    ('crunch', 'cable'), ('crunch', 'machine'),
    ('bulgarian-split-squat', 'dumbbell'), ('bulgarian-split-squat', 'barbell'), ('bulgarian-split-squat', 'smith-machine'),
    ('front-squat', 'barbell'), ('front-squat', 'smith-machine'), ('front-squat', 'paused'),
    ('goblet-squat', 'dumbbell'), ('goblet-squat', 'kettlebell'),
    ('sumo-deadlift', 'barbell'), ('sumo-deadlift', 'dumbbell'), ('sumo-deadlift', 'kettlebell')
  ) as v (exercise_slug, tag_slug)
  join exercises e on e.slug = v.exercise_slug
  join variation_tags t on t.slug = v.tag_slug
on conflict do nothing;

-- Hammer Curl becomes Bicep Curl + Hammer. Every workout and program row that used it gets the tag first, so its
-- variant_key (maintained by trigger) reads "hammer" and history stays under the right name; then it points at
-- Bicep Curl, and the old exercise is retired behind merged_into_id.
insert into workout_exercise_tags (workout_exercise_id, tag_id)
select we.id, t.id
  from workout_exercises we
  join exercises e on e.id = we.exercise_id and e.slug = 'hammer-curl'
  join variation_tags t on t.slug = 'hammer'
on conflict do nothing;

insert into program_day_exercise_tags (program_day_exercise_id, tag_id)
select pde.id, t.id
  from program_day_exercises pde
  join exercises e on e.id = pde.exercise_id and e.slug = 'hammer-curl'
  join variation_tags t on t.slug = 'hammer'
on conflict do nothing;

update workout_exercises
   set exercise_id = (select id from exercises where slug = 'bicep-curl')
 where exercise_id = (select id from exercises where slug = 'hammer-curl');

update program_day_exercises
   set exercise_id = (select id from exercises where slug = 'bicep-curl')
 where exercise_id = (select id from exercises where slug = 'hammer-curl');

update exercises
   set merged_into_id = (select id from exercises where slug = 'bicep-curl')
 where slug = 'hammer-curl' and merged_into_id is null;

comment on table exercise_variation_tags is 'The curated variations for an exercise: what the picker offers first. A guide for the UI, not a restriction: any tag may still be logged on any exercise.';

-- +goose Down
select 1;
