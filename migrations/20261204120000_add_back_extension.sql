-- +goose Up
-- Back Extension: the hyperextension bench (45° or horizontal) and the seated machine. On the bench it is bodyweight with
-- optional added weight, so a plate held to the chest logs as added weight; on the machine the weight is the stack, so
-- that variation logs as weight_reps.
insert into exercises (slug, name, kind, status) values
    ('back-extension', 'Back Extension', 'bodyweight_reps', 'official')
on conflict (slug) do nothing;

insert into exercise_muscles (exercise_id, muscle_group_id, role)
select e.id, m.id, v.role::muscle_role
  from (values
    ('back-extension', 'lower-back', 'primary'), ('back-extension', 'glutes', 'primary'),
    ('back-extension', 'hamstrings', 'secondary')
  ) as v (exercise_slug, muscle_slug, role)
  join exercises e on e.slug = v.exercise_slug
  join muscle_groups m on m.slug = v.muscle_slug
on conflict do nothing;

insert into exercise_aliases (exercise_id, alias)
select e.id, v.alias
  from (values
    ('back-extension', 'Back Extensions'), ('back-extension', 'Back Ext'),
    ('back-extension', 'Hyperextension'), ('back-extension', 'Hyperextensions'),
    ('back-extension', 'Hyper Extension'), ('back-extension', 'Hyper Extensions'), ('back-extension', 'Hypers'),
    ('back-extension', 'Lower Back Extension'), ('back-extension', '45 Degree Back Extension'),
    ('back-extension', 'Roman Chair Back Extension'),
    ('back-extension', 'Seated Back Extension'), ('back-extension', 'Lower Back Machine'),
    ('back-extension', 'Back Extension Machine')
  ) as v (exercise_slug, alias)
  join exercises e on e.slug = v.exercise_slug
on conflict do nothing;

-- Incline is the 45° bench, flat the horizontal one; machine is the seated weight-stack version.
insert into exercise_variation_tags (exercise_id, tag_id)
select e.id, t.id
  from (values
    ('back-extension', 'incline'), ('back-extension', 'flat'), ('back-extension', 'machine'),
    ('back-extension', 'seated'), ('back-extension', 'single-leg')
  ) as v (exercise_slug, tag_slug)
  join exercises e on e.slug = v.exercise_slug
  join variation_tags t on t.slug = v.tag_slug
on conflict do nothing;

update exercise_variation_tags evt set kind = 'weight_reps'
  from exercises e, variation_tags t
 where e.id = evt.exercise_id and t.id = evt.tag_id
   and e.slug = 'back-extension' and t.slug = 'machine';

-- +goose Down
select 1;
