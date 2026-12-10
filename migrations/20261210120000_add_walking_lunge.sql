-- +goose Up
-- Walking lunges are a variation of Lunge, and can be combined with equipment tags.
insert into variation_tags (slug, name, category) values ('walking', 'Walking', 'stance')
on conflict (slug) do nothing;

insert into exercise_variation_tags (exercise_id, tag_id)
select e.id, t.id
  from exercises e, variation_tags t
 where e.slug = 'lunge' and t.slug = 'walking'
on conflict do nothing;
